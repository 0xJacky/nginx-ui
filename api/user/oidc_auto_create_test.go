package user

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupOIDCAutoCreateTest enables user creation for members of nginx-admins.
// The provider reads profile at every login, so a test may change it between
// two logins.
func setupOIDCAutoCreateTest(t *testing.T, profile map[string]any, users ...*model.User) {
	t.Helper()
	setupOIDCSecurityTest(t, "preferred_username", profile, users...)
	settings.OIDCSettings.AutoCreateUser = true
	settings.OIDCSettings.AllowedGroups = []string{"nginx-admins"}
}

func oidcProfile(username string, groups ...any) map[string]any {
	return map[string]any{"preferred_username": username, "groups": groups}
}

func oidcLogin(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	return issueOIDCCallbackJSON(t, "code", oidcTestState)
}

func requireOIDCRefusal(t *testing.T, refusal internaluser.OIDCLoginRefused) {
	t.Helper()
	assert.Equal(t, refusal.Error(), requireOIDCRejected(t, oidcLogin(t))["message"])
}

func storedUsers(t *testing.T) []model.User {
	t.Helper()
	var users []model.User
	require.NoError(t, model.UseDB().Unscoped().Order("id").Find(&users).Error)
	return users
}

func TestOIDCAutoCreateCreatesUserOnce(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "staff", "nginx-admins"), adminUser())

	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	requireOIDCLoginAs(t, oidcLogin(t), "alice")

	users := storedUsers(t)
	require.Len(t, users, 2)
	created := users[1]
	assert.Equal(t, "alice", created.Name)
	assert.True(t, created.Status)
	assert.Empty(t, created.Password)
	assert.Equal(t, settings.OIDCSettings.Endpoint, created.OIDCIssuer)
	assert.Equal(t, oidcTestSubject, created.OIDCSubject)
	assert.True(t, created.ProviderLoginOnly())
}

func TestOIDCAutoCreateConcurrentFirstLoginsShareOneUser(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), adminUser())

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := internaluser.ResolveOIDCUser(internaluser.OIDCIdentity{
				Issuer: "https://idp.example.com", Subject: "s", Username: "alice", Groups: []string{"nginx-admins"},
			})
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	assert.Len(t, storedUsers(t), 2)
}

// The option must do nothing on its own: without a group restriction everyone
// the provider knows would get an account.
func TestOIDCAutoCreateNeedsOptInAndRestriction(t *testing.T) {
	for name, configure := range map[string]func(){
		"option off":   func() { settings.OIDCSettings.AutoCreateUser = false },
		"no groups":    func() { settings.OIDCSettings.AllowedGroups = nil },
		"blank groups": func() { settings.OIDCSettings.AllowedGroups = []string{"", "  "} },
	} {
		t.Run(name, func(t *testing.T) {
			setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins", ""), adminUser())
			configure()

			body := requireOIDCRejected(t, oidcLogin(t))
			assert.Equal(t, "User not exist", body["message"])
			assert.Equal(t, "alice", body["resolved_username"])
			assert.Len(t, storedUsers(t), 1)
		})
	}
}

func TestOIDCAutoCreateRefusesOtherGroups(t *testing.T) {
	for name, groups := range map[string]any{
		"absent":         nil,
		"none":           []any{},
		"other":          []any{"staff"},
		"other case":     []any{"Nginx-Admins"},
		"part of a name": "nginx-admins-former",
		"list in string": "staff,nginx-admins",
		"not a string":   []any{42, true, map[string]any{"name": "nginx-admins"}},
		"object":         map[string]any{"nginx-admins": true},
	} {
		t.Run(name, func(t *testing.T) {
			profile := map[string]any{"preferred_username": "alice"}
			if groups != nil {
				profile["groups"] = groups
			}
			setupOIDCAutoCreateTest(t, profile, adminUser())

			requireOIDCRefusal(t, internaluser.ErrOIDCGroupNotAllowed)
			assert.Len(t, storedUsers(t), 1)
		})
	}
}

func TestOIDCAutoCreateReadsConfiguredClaim(t *testing.T) {
	setupOIDCAutoCreateTest(t, map[string]any{
		"preferred_username": "alice", "groups": []any{"staff"}, "https://example.com/roles": "nginx-admins",
	}, adminUser())
	settings.OIDCSettings.GroupsClaim = "https://example.com/roles"

	requireOIDCLoginAs(t, oidcLogin(t), "alice")
}

// The groups decide who gets a user. Users an administrator added keep
// signing in as before.
func TestOIDCAutoCreateLeavesExistingUsersAlone(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("bob", "staff"), adminUser(), &model.User{Name: "bob", Status: true, Password: "hash"})

	requireOIDCLoginAs(t, oidcLogin(t), "bob")
	bob := storedUsers(t)[1]
	assert.False(t, bob.CreatedByOIDC())
	assert.Equal(t, "hash", bob.Password)
}

func TestOIDCAutoCreateRefusesDisabledUser(t *testing.T) {
	disable := func(t *testing.T, name string) {
		require.NoError(t, model.UseDB().Model(&model.User{}).Where("name = ?", name).Update("status", false).Error)
	}
	requireBanned := func(t *testing.T) {
		recorder := oidcLogin(t)
		require.NotEqual(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "user banned")
		users := storedUsers(t)
		require.Len(t, users, 2)
		assert.False(t, users[1].Status)
	}

	t.Run("added by an administrator", func(t *testing.T) {
		setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), adminUser(), &model.User{Name: "alice", Status: true})
		disable(t, "alice")
		requireBanned(t)
	})

	t.Run("created by OIDC and renamed at the provider", func(t *testing.T) {
		profile := oidcProfile("alice", "nginx-admins")
		setupOIDCAutoCreateTest(t, profile, adminUser())
		requireOIDCLoginAs(t, oidcLogin(t), "alice")
		disable(t, "alice")
		profile["preferred_username"] = "alice2"
		requireBanned(t)
	})
}

func TestOIDCAutoCreateRefusesDeletedUser(t *testing.T) {
	remove := func(t *testing.T) {
		require.NoError(t, model.UseDB().Where("name = ?", "alice").Delete(&model.User{}).Error)
	}

	t.Run("added by an administrator", func(t *testing.T) {
		setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), adminUser(), &model.User{Name: "alice", Status: true})
		remove(t)
		requireOIDCRefusal(t, internaluser.ErrOIDCUserDeleted)
		assert.Len(t, storedUsers(t), 2)
	})

	t.Run("created by OIDC and renamed at the provider", func(t *testing.T) {
		profile := oidcProfile("alice", "nginx-admins")
		setupOIDCAutoCreateTest(t, profile, adminUser())
		requireOIDCLoginAs(t, oidcLogin(t), "alice")
		remove(t)
		profile["preferred_username"] = "alice2"
		requireOIDCRefusal(t, internaluser.ErrOIDCUserDeleted)
		users := storedUsers(t)
		require.Len(t, users, 2)
		assert.True(t, users[1].DeletedAt.Valid)
	})
}

func TestOIDCAutoCreatedUserFollowsItsProviderAccount(t *testing.T) {
	profile := oidcProfile("alice", "nginx-admins")
	setupOIDCAutoCreateTest(t, profile, adminUser())
	requireOIDCLoginAs(t, oidcLogin(t), "alice")

	// Renaming the account at the provider neither creates a second user nor
	// reaches the user that has the new name.
	profile["preferred_username"] = "admin"
	requireOIDCLoginAs(t, oidcLogin(t), "alice")

	// The username was given to someone else.
	profile["preferred_username"] = "alice"
	profile["sub"] = "idp-subject-0002"
	requireOIDCRefusal(t, internaluser.ErrOIDCAccountMismatch)

	// So it is without the option, which only controls creation.
	settings.OIDCSettings.AutoCreateUser = false
	requireOIDCRefusal(t, internaluser.ErrOIDCAccountMismatch)
	assert.Len(t, storedUsers(t), 2)
}

func TestOIDCAutoCreatedUserLosesAccessWithItsGroup(t *testing.T) {
	profile := oidcProfile("alice", "nginx-admins")
	setupOIDCAutoCreateTest(t, profile, adminUser())
	requireOIDCLoginAs(t, oidcLogin(t), "alice")

	profile["groups"] = []any{"staff"}
	requireOIDCRefusal(t, internaluser.ErrOIDCGroupNotAllowed)

	settings.OIDCSettings.AutoCreateUser = false
	requireOIDCRefusal(t, internaluser.ErrOIDCGroupNotAllowed)

	profile["groups"] = []any{"nginx-admins"}
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
}

func TestOIDCAutoCreateRefusesUnverifiedEmail(t *testing.T) {
	profile := map[string]any{"email": "alice@example.com", "groups": []any{"nginx-admins"}}
	setupOIDCAutoCreateTest(t, profile, adminUser())
	settings.OIDCSettings.Identifier = "email"
	settings.OIDCSettings.TrustUnverifiedEmail = true

	requireOIDCRefusal(t, internaluser.ErrOIDCEmailUnverified)
	assert.Len(t, storedUsers(t), 1)

	profile["email_verified"] = true
	requireOIDCLoginAs(t, oidcLogin(t), "alice@example.com")
}

func TestOIDCAutoCreateRefusesConfusableNames(t *testing.T) {
	for username, refusal := range map[string]internaluser.OIDCLoginRefused{
		"Admin":        internaluser.ErrOIDCUsernameConflict,
		"admin ":       internaluser.ErrOIDCUsernameInvalid,
		"admin\u200b":  internaluser.ErrOIDCUsernameInvalid,
		"admin\u0000x": internaluser.ErrOIDCUsernameInvalid,
	} {
		t.Run(username, func(t *testing.T) {
			setupOIDCAutoCreateTest(t, oidcProfile(username, "nginx-admins"), adminUser())
			requireOIDCRefusal(t, refusal)
			assert.Len(t, storedUsers(t), 1)
		})
	}
}

// A new user has no second factor, so with MFA required for SSO its first
// login only opens the enrollment and hands out no session.
func TestOIDCAutoCreatedUserEnrollsRequiredMFA(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), adminUser())
	settings.AuthSettings.MFARequired = true
	settings.AuthSettings.MFARequiredForSSO = true

	recorder := oidcLogin(t)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	body := decodeOIDCResponse(t, recorder)
	assert.Equal(t, "setup", body["mfa_stage"])
	assert.NotEmpty(t, body["pre_auth_id"])
	assert.Empty(t, body["token"])
}

func TestOIDCAutoCreatedUserHasNoPasswordLogin(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), adminUser())
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	alice := storedUsers(t)[1]

	for _, password := range []string{"", "alice", " "} {
		_, err := internaluser.Login("alice", password)
		assert.ErrorIs(t, err, internaluser.ErrPasswordIncorrect)
	}

	// The current password cannot be confirmed, so the user cannot choose one.
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Set("user", &alice)
	assert.False(t, verifyCurrentPassword(c, ""))
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}
