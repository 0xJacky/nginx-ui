package certificate

import (
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/acmetest"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var (
	otherEABKeyID   = "made-up-key-id-of-the-other-ca"
	otherEABHMACKey = base64.RawURLEncoding.EncodeToString([]byte("made-up-hmac-key-of-the-other-ca"))
)

// requireUnchanged checks that a refused request left the stored user alone.
func (env *acmeUserAPITest) requireUnchanged(t *testing.T, before *model.AcmeUser) {
	t.Helper()
	after := env.row(t, before.ID)
	assert.Equal(t, before.Name, after.Name)
	assert.Equal(t, before.CADir, after.CADir)
	assert.Equal(t, before.EABKeyID, after.EABKeyID)
	assert.Equal(t, before.EABHMACKey, after.EABHMACKey)
	assert.Equal(t, before.Registration, after.Registration)
	assert.Equal(t, acmeUserKey(before), acmeUserKey(after))
}

// Stored EAB credentials belong to the CA they were entered for. A request
// that changes the CA directory without entering or clearing both of them is
// refused before anything is sent to the new CA.
func TestChangingTheCADirectoryNeedsTheEABCredentialsAgain(t *testing.T) {
	redacted := settings.RedactedSensitiveValue
	for name, credentials := range map[string]map[string]any{
		"left out":                         {},
		"null":                             {"eab_key_id": nil, "eab_hmac_key": nil},
		"placeholder":                      {"eab_key_id": redacted, "eab_hmac_key": redacted},
		"placeholder in blanks":            {"eab_key_id": " " + redacted + "\u00a0", "eab_hmac_key": "\t" + redacted},
		"only the key ID":                  {"eab_key_id": otherEABKeyID},
		"only the HMAC key":                {"eab_hmac_key": otherEABHMACKey},
		"placeholder for the HMAC key":     {"eab_key_id": otherEABKeyID, "eab_hmac_key": redacted},
		"placeholder for the key ID":       {"eab_key_id": redacted, "eab_hmac_key": otherEABHMACKey},
		"empty HMAC key":                   {"eab_key_id": otherEABKeyID, "eab_hmac_key": ""},
		"empty key ID":                     {"eab_key_id": "", "eab_hmac_key": otherEABHMACKey},
		"one cleared, one left out":        {"eab_key_id": ""},
		"one cleared, one the placeholder": {"eab_key_id": redacted, "eab_hmac_key": ""},
		"numbers":                          {"eab_key_id": 1, "eab_hmac_key": 2},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupAcmeUserAPITest(t)
			before := env.createWithEAB(t)
			other := acmetest.New(t)

			body := map[string]any{"name": "renamed", "ca_dir": other.DirectoryURL()}
			for field, value := range credentials {
				body[field] = value
			}
			code, answer, raw := env.request(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), body, nil)

			assert.Equal(t, http.StatusBadRequest, code, raw)
			assert.Equal(t, "cert", answer["scope"], raw)
			assert.EqualValues(t, 40001, answer["code"], raw)
			assert.NotContains(t, raw, testEABKeyID)
			assert.Zero(t, other.NewAccountRequests(), "nothing reaches the new CA")
			env.requireUnchanged(t, before)
		})
	}

	t.Run("the record the edit form read", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		other := acmetest.New(t)

		assert.Equal(t, http.StatusBadRequest, env.edit(t, before.ID, map[string]any{"ca_dir": other.DirectoryURL()}))
		assert.Zero(t, other.NewAccountRequests())
		env.requireUnchanged(t, before)
	})

	t.Run("a user with only one stored credential", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		require.NoError(t, env.db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).Update("EABKeyID", "").Error)
		other := acmetest.New(t)

		assert.Equal(t, http.StatusBadRequest, env.edit(t, before.ID, map[string]any{"ca_dir": other.DirectoryURL(), "eab_key_id": otherEABKeyID}))
		assert.Zero(t, other.NewAccountRequests())
	})
}

func TestChangingTheCADirectoryUsesTheEnteredEABCredentials(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	other := acmetest.New(t)

	require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{
		"ca_dir": other.DirectoryURL(), "eab_key_id": otherEABKeyID, "eab_hmac_key": otherEABHMACKey,
	}))

	after := env.row(t, before.ID)
	assert.Equal(t, other.DirectoryURL(), after.CADir)
	assert.Equal(t, otherEABKeyID, after.EABKeyID)
	assert.Equal(t, otherEABHMACKey, after.EABHMACKey)
	assert.Equal(t, 1, other.NewAccountRequests())
	assert.Equal(t, otherEABKeyID, other.ExternalAccountKeyID(after.Registration.URI))
	assert.True(t, other.BoundWithHMACKey(after.Registration.URI, otherEABHMACKey))
	assert.False(t, other.BoundWithHMACKey(after.Registration.URI, testEABHMACKey))
	assert.Equal(t, other.AccountKey(after.Registration.URI), acmeUserKey(after))
}

// Clearing both credentials moves the user to a CA that needs none, and they
// stay gone: registering there again has nothing to send either.
func TestChangingTheCADirectoryCanClearTheEABCredentials(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	other := acmetest.New(t)

	require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{
		"ca_dir": other.DirectoryURL(), "eab_key_id": "", "eab_hmac_key": " ",
	}))
	after := env.row(t, before.ID)
	assert.Equal(t, other.DirectoryURL(), after.CADir)
	assert.Empty(t, after.EABKeyID)
	assert.Empty(t, after.EABHMACKey)
	assert.False(t, other.BoundToExternalAccount(after.Registration.URI))

	code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID)+"/register", nil)
	require.Equal(t, http.StatusOK, code, body)
	again := env.row(t, before.ID)
	assert.NotEqual(t, after.Registration.URI, again.Registration.URI)
	assert.False(t, other.BoundToExternalAccount(again.Registration.URI))
}

// Another spelling of the stored CA is no new CA.
func TestAnotherSpellingOfTheCADirectoryKeepsTheEABCredentials(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	spelled := strings.Replace(before.CADir, "https://", "HTTPS://", 1)

	require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"ca_dir": spelled}))

	after := env.row(t, before.ID)
	assert.Equal(t, spelled, after.CADir)
	env.requireBoundToTheTestCredentials(t, after.Registration.URI)
	assert.Equal(t, testEABHMACKey, after.EABHMACKey)
}

// An empty CA directory stands for the default CA of the settings, which may
// have changed since the credentials were entered.
func TestTheDefaultCAIsCheckedAsTheCAItStandsFor(t *testing.T) {
	t.Run("still the stored CA", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"ca_dir": "", "name": "renamed"}))

		after := env.row(t, before.ID)
		assert.Equal(t, "renamed", after.Name)
		assert.Equal(t, before.CADir, after.CADir)
		assert.Equal(t, testEABHMACKey, after.EABHMACKey)
	})

	t.Run("clearing the credentials along with the CA directory", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"ca_dir": "", "eab_key_id": "", "eab_hmac_key": ""}))

		after := env.row(t, before.ID)
		assert.Equal(t, before.CADir, after.CADir)
		assert.Empty(t, after.EABKeyID, "the form said they are cleared")
		assert.Empty(t, after.EABHMACKey)
	})

	t.Run("another CA by now", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		other := acmetest.New(t)
		settings.CertSettings.CADir = other.DirectoryURL()

		assert.Equal(t, http.StatusBadRequest, env.edit(t, before.ID, map[string]any{"ca_dir": ""}))
		assert.Zero(t, other.NewAccountRequests())
		env.requireUnchanged(t, before)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"email": "changed@example.com"}))
		assert.Zero(t, other.NewAccountRequests(), "a user keeps its own CA")
		env.requireBoundToTheTestCredentials(t, env.row(t, before.ID).Registration.URI)
	})

	t.Run("null leaves the CA as it is", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		other := acmetest.New(t)
		settings.CertSettings.CADir = other.DirectoryURL()

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"ca_dir": nil, "name": "renamed"}))

		after := env.row(t, before.ID)
		assert.Equal(t, before.CADir, after.CADir)
		assert.Equal(t, before.Registration, after.Registration)
		assert.Zero(t, other.NewAccountRequests())
	})

	t.Run("a stored user without a CA directory", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		require.NoError(t, env.db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).Update("ca_dir", "").Error)
		other := acmetest.New(t)
		settings.CertSettings.CADir = other.DirectoryURL()

		assert.Equal(t, http.StatusBadRequest, env.edit(t, before.ID, map[string]any{"email": "changed@example.com"}))
		assert.Zero(t, other.NewAccountRequests())

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"name": "renamed"}))
		assert.Zero(t, other.NewAccountRequests())
		after := env.row(t, before.ID)
		assert.Equal(t, "renamed", after.Name)
		assert.Empty(t, after.CADir)
		assert.Equal(t, testEABHMACKey, after.EABHMACKey)
	})
}

func TestAUserWithoutEABCredentialsChangesTheCAFreely(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.create(t)
	other := acmetest.New(t)

	code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), map[string]any{"ca_dir": other.DirectoryURL()})
	require.Equal(t, http.StatusOK, code, body)
	assert.False(t, other.BoundToExternalAccount(env.row(t, before.ID).Registration.URI))
}

// A new account is only stored while the user is still the one it was
// registered for, so a slow registration neither undoes a change saved in the
// meantime nor puts its CA next to credentials entered for another one.
func TestAnAccountIsNotStoredForAUserThatChanged(t *testing.T) {
	for name, slow := range map[string]struct {
		target string
		body   map[string]any
	}{
		"register button": {"/register", nil},
		"new email":       {"", map[string]any{"email": "slow@example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupAcmeUserAPITest(t)
			user := env.create(t)
			other := acmetest.New(t)
			status := env.whileRegistering(t, user.ID, slow.target, slow.body, func() {
				require.Equal(t, http.StatusOK, env.edit(t, user.ID, map[string]any{
					"ca_dir": other.DirectoryURL(), "eab_key_id": testEABKeyID, "eab_hmac_key": testEABHMACKey,
				}))
			})
			assert.Equal(t, http.StatusConflict, status)

			after := env.row(t, user.ID)
			assert.Equal(t, user.Email, after.Email)
			assert.Equal(t, other.DirectoryURL(), after.CADir)
			assert.Equal(t, testEABHMACKey, after.EABHMACKey)
			assert.Equal(t, other.AccountKey(after.Registration.URI), acmeUserKey(after))
		})
	}

	t.Run("other fields the form posts", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		user := env.create(t)
		status := env.whileRegistering(t, user.ID, "", map[string]any{"name": user.Name, "email": "slow@example.com", "proxy": ""}, func() {
			require.Equal(t, http.StatusOK, env.edit(t, user.ID, map[string]any{"name": "renamed"}))
		})
		assert.Equal(t, http.StatusConflict, status)
		assert.Equal(t, "renamed", env.row(t, user.ID).Name)
	})

	t.Run("new credentials for the same CA", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		user := env.createWithEAB(t)
		status := env.whileRegistering(t, user.ID, "", map[string]any{"email": "slow@example.com"}, func() {
			require.Equal(t, http.StatusOK, env.edit(t, user.ID, map[string]any{
				"eab_key_id": otherEABKeyID, "eab_hmac_key": otherEABHMACKey,
			}))
		})
		assert.Equal(t, http.StatusConflict, status)
		after := env.row(t, user.ID)
		assert.Equal(t, otherEABKeyID, after.EABKeyID)
		assert.Equal(t, otherEABHMACKey, after.EABHMACKey)
	})
}

// The edit form posts the stored CA directory with every change. A rename does
// not write it, or the account that belongs to it, over a newer one.
func TestARenameDoesNotWriteTheAccount(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	_, record := env.call(t, http.MethodGet, "/acme_users/"+jsonID(before.ID), nil)
	record["name"] = "renamed"

	var once sync.Once
	require.NoError(t, env.db.Callback().Update().Before("gorm:begin_transaction").Register("test:concurrent", func(*gorm.DB) {
		once.Do(func() {
			require.NoError(t, env.db.Session(&gorm.Session{NewDB: true}).
				Exec("UPDATE acme_users SET ca_dir = ? WHERE id = ?", "https://newer.example.com/directory", before.ID).Error)
		})
	}))
	code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), record)
	require.Equal(t, http.StatusOK, code, body)

	after := env.row(t, before.ID)
	assert.Equal(t, "renamed", after.Name)
	assert.Equal(t, "https://newer.example.com/directory", after.CADir)
}

func TestPostingOnlyTheStoredCAAndCredentialsChangesNothing(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	for _, value := range []string{"", settings.RedactedSensitiveValue} {
		code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), map[string]any{
			"ca_dir": before.CADir, "eab_key_id": value, "eab_hmac_key": value,
		})
		require.Equal(t, http.StatusOK, code, body)
		env.requireUnchanged(t, before)
	}
}

// Blanks around a stored directory do not make it another CA.
func TestAStoredCADirectoryWithBlanksKeepsTheEABCredentials(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.createWithEAB(t)
	require.NoError(t, env.db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).Update("ca_dir", before.CADir+" ").Error)

	require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"name": "renamed"}))

	after := env.row(t, before.ID)
	assert.Equal(t, "renamed", after.Name)
	assert.Equal(t, before.CADir, after.CADir)
	env.requireBoundToTheTestCredentials(t, after.Registration.URI)
}

// whileRegistering posts a request that registers at the CA of env, runs
// change before the CA answers, and returns the status of the request.
func (env *acmeUserAPITest) whileRegistering(t *testing.T, id uint64, target string, body any, change func()) int {
	t.Helper()
	release := env.ca.Hold()
	done := make(chan int, 1)
	go func() {
		code, _, _ := env.request(t, http.MethodPost, "/acme_users/"+jsonID(id)+target, body, nil)
		done <- code
	}()
	<-env.ca.Arrived()
	change()
	release()
	return <-done
}

// The CA directory follows the rule of the one in the settings.
func TestAcmeUserCADirectoryMustBeAURL(t *testing.T) {
	for _, caDir := range []string{"ca.example.com/directory", "/directory", "not a url", "https://"} {
		t.Run(caDir, func(t *testing.T) {
			env := setupAcmeUserAPITest(t)
			before := env.create(t)
			requests := env.ca.NewAccountRequests()

			code, answer, raw := env.request(t, http.MethodPost, "/acme_users", map[string]any{
				"name": "user", "email": "user@example.com", "ca_dir": caDir,
			}, nil)
			assert.Equal(t, http.StatusNotAcceptable, code, raw)
			assert.Contains(t, answer["errors"], "ca_dir", raw)

			code, answer, raw = env.request(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), map[string]any{"ca_dir": caDir}, nil)
			assert.Equal(t, http.StatusNotAcceptable, code, raw)
			assert.Contains(t, answer["errors"], "ca_dir", raw)
			env.requireUnchanged(t, before)
			assert.Equal(t, requests, env.ca.NewAccountRequests())
		})
	}
}

// A directory stored before it was checked does not get in the way of other
// changes, and can be replaced.
func TestAStoredCADirectoryThatIsNoURLStaysUsable(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	user := env.createWithEAB(t)
	require.NoError(t, env.db.Model(&model.AcmeUser{}).Where("id = ?", user.ID).Update("ca_dir", "ca.example.com/directory").Error)

	require.Equal(t, http.StatusOK, env.edit(t, user.ID, map[string]any{"name": "renamed"}))
	after := env.row(t, user.ID)
	assert.Equal(t, "renamed", after.Name)
	assert.Equal(t, "ca.example.com/directory", after.CADir)
	assert.Equal(t, testEABHMACKey, after.EABHMACKey)

	require.Equal(t, http.StatusOK, env.edit(t, user.ID, map[string]any{
		"ca_dir": env.ca.DirectoryURL(), "eab_key_id": testEABKeyID, "eab_hmac_key": testEABHMACKey,
	}))
	env.requireBoundToTheTestCredentials(t, env.row(t, user.ID).Registration.URI)
}

// Creating, changing and registering an ACME user make this node send
// requests to the CA, so the demo refuses them. Its users stay readable, and
// can be deleted and recovered.
func TestDemoModeRefusesChangesOfACMEUsers(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.create(t)
	requests := env.ca.NewAccountRequests()
	previous := settings.NodeSettings.Demo
	settings.NodeSettings.Demo = true
	t.Cleanup(func() { settings.NodeSettings.Demo = previous })
	target := "/acme_users/" + jsonID(before.ID)

	for name, request := range map[string]struct {
		target string
		body   map[string]any
	}{
		"create":   {"/acme_users", map[string]any{"name": "user", "email": "user@example.com"}},
		"modify":   {target, map[string]any{"email": "changed@example.com"}},
		"rename":   {target, map[string]any{"name": "renamed"}},
		"register": {target + "/register", nil},
	} {
		t.Run(name, func(t *testing.T) {
			code, answer, raw := env.request(t, http.MethodPost, request.target, request.body, nil)
			assert.NotEqual(t, http.StatusOK, code, raw)
			assert.Equal(t, "middleware", answer["scope"], raw)
			assert.Equal(t, requests, env.ca.NewAccountRequests())
			env.requireUnchanged(t, before)
		})
	}

	code, body := env.call(t, http.MethodGet, target, nil)
	assert.Equal(t, http.StatusOK, code, body)
	code, _ = env.call(t, http.MethodDelete, target, nil)
	assert.Less(t, code, http.StatusBadRequest)
	code, _ = env.call(t, http.MethodPatch, target, nil)
	assert.Less(t, code, http.StatusBadRequest)
	env.requireUnchanged(t, before)
}
