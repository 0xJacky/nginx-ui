package certificate

import (
	"encoding/base64"
	"net/http"
	"testing"

	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Made-up EAB credentials. CAs hand the HMAC key out base64url encoded.
var (
	testEABKeyID   = "made-up-eab-key-id"
	testEABHMACKey = base64.RawURLEncoding.EncodeToString([]byte("made-up-eab-hmac-key-of-32-bytes"))
)

// createWithEAB adds a user with EAB credentials through the API and checks
// that its account is bound to them.
func (env *acmeUserAPITest) createWithEAB(t *testing.T) *model.AcmeUser {
	t.Helper()
	code, body := env.call(t, http.MethodPost, "/acme_users", map[string]any{
		"name": "eab-user", "email": "eab@example.com", "ca_dir": "",
		"eab_key_id": testEABKeyID, "eab_hmac_key": testEABHMACKey,
	})
	require.Equal(t, http.StatusOK, code, body)
	user := env.row(t, uint64(body["id"].(float64)))
	require.Equal(t, testEABKeyID, user.EABKeyID)
	require.Equal(t, testEABHMACKey, user.EABHMACKey)
	env.requireBoundToTheTestCredentials(t, user.Registration.URI)
	require.NotEmpty(t, user.Registration.Body.ExternalAccountBinding, "the stand-in CA repeats the binding in the account")
	return user
}

func (env *acmeUserAPITest) requireBoundToTheTestCredentials(t *testing.T, uri string) {
	t.Helper()
	require.Equal(t, testEABKeyID, env.ca.ExternalAccountKeyID(uri), "the account is bound with the stored key ID")
	require.True(t, env.ca.BoundWithHMACKey(uri, testEABHMACKey), "the binding is signed with the stored HMAC key")
}

// requireRedactedEAB checks an ACME user as an answer carries it: the stored
// EAB credentials are the redaction placeholder and appear nowhere in the
// body, and the binding a CA repeated in the account, whose header names the
// key ID, is left out.
func requireRedactedEAB(t *testing.T, record map[string]any, raw string) {
	t.Helper()
	assert.Equal(t, settings.RedactedSensitiveValue, record["eab_key_id"], raw)
	assert.Equal(t, settings.RedactedSensitiveValue, record["eab_hmac_key"], raw)
	assert.NotContains(t, raw, testEABKeyID)
	assert.NotContains(t, raw, testEABHMACKey)
	assert.NotContains(t, raw, "externalAccountBinding")
	registration, ok := record["registration"].(map[string]any)
	require.True(t, ok, raw)
	assert.NotEmpty(t, registration["uri"], "the rest of the account is still answered")
}

func listRecord(t *testing.T, list map[string]any, id uint64) map[string]any {
	t.Helper()
	data, ok := list["data"].([]any)
	require.True(t, ok, list)
	for _, item := range data {
		record, ok := item.(map[string]any)
		require.True(t, ok, list)
		if uint64(record["id"].(float64)) == id {
			return record
		}
	}
	require.FailNow(t, "the list does not hold the user", "%v", list)
	return nil
}

// Every answer that carries an ACME user carries its stored EAB credentials
// only as the redaction placeholder, whoever asks: an interactive
// administrator, a service token, or a controller relaying a request to this
// node. The reveal endpoint is the only way back to them.
func TestAcmeUserAnswersCarryTheEABCredentialsOnlyAsThePlaceholder(t *testing.T) {
	env := setupAcmeUserAPITest(t)

	code, created, raw := env.request(t, http.MethodPost, "/acme_users", map[string]any{
		"name": "eab-user", "email": "eab@example.com", "ca_dir": "",
		"eab_key_id": testEABKeyID, "eab_hmac_key": testEABHMACKey,
	}, nil)
	require.Equal(t, http.StatusOK, code, raw)
	requireRedactedEAB(t, created, raw)
	id := uint64(created["id"].(float64))
	target := "/acme_users/" + jsonID(id)

	for name, caller := range map[string]string{
		"administrator":            callerAdmin,
		"two-factor administrator": callerTwoFactorAdmin,
		"service token":            callerServiceToken,
		"node principal":           callerNode,
	} {
		t.Run("read by "+name, func(t *testing.T) {
			headers := map[string]string{testCallerHeader: caller}

			code, detail, raw := env.request(t, http.MethodGet, target, nil, headers)
			require.Equal(t, http.StatusOK, code, raw)
			assert.Equal(t, "eab-user", detail["name"])
			requireRedactedEAB(t, detail, raw)

			code, list, raw := env.request(t, http.MethodGet, "/acme_users", nil, headers)
			require.Equal(t, http.StatusOK, code, raw)
			requireRedactedEAB(t, listRecord(t, list, id), raw)
		})
	}

	t.Run("modify", func(t *testing.T) {
		code, modified, raw := env.request(t, http.MethodPost, target, map[string]any{"name": "renamed"}, nil)
		require.Equal(t, http.StatusOK, code, raw)
		assert.Equal(t, "renamed", modified["name"])
		requireRedactedEAB(t, modified, raw)
	})

	t.Run("register", func(t *testing.T) {
		code, registered, raw := env.request(t, http.MethodPost, target+"/register", nil, nil)
		require.Equal(t, http.StatusOK, code, raw)
		requireRedactedEAB(t, registered, raw)
	})

	t.Run("a user without EAB credentials", func(t *testing.T) {
		plain := env.create(t)
		code, detail, raw := env.request(t, http.MethodGet, "/acme_users/"+jsonID(plain.ID), nil, nil)
		require.Equal(t, http.StatusOK, code, raw)
		assert.Equal(t, "", detail["eab_key_id"], "nothing stored, nothing to reveal")
		assert.Equal(t, "", detail["eab_hmac_key"])
	})
}

// The reveal hands the stored EAB credentials back on the terms the node
// secret is revealed on: an interactive administrator with a verified secure
// session. A service token and a node principal are refused outright, and an
// administrator without a second factor has no session to verify.
func TestRevealAcmeUserEABRequiresAVerifiedSecureSession(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	user := env.createWithEAB(t)
	target := "/acme_users/" + jsonID(user.ID) + "/eab"
	sessionID := internaluser.SetSecureSessionID(env.twoFactorAdmin.ID)

	t.Run("verified secure session", func(t *testing.T) {
		code, revealed, raw := env.request(t, http.MethodGet, target, nil, map[string]string{
			testCallerHeader: callerTwoFactorAdmin, "X-Secure-Session-ID": sessionID,
		})
		require.Equal(t, http.StatusOK, code, raw)
		assert.Equal(t, testEABKeyID, revealed["eab_key_id"])
		assert.Equal(t, testEABHMACKey, revealed["eab_hmac_key"])
	})

	refusals := []struct {
		name    string
		headers map[string]string
		status  int
	}{
		{"no secure session", map[string]string{testCallerHeader: callerTwoFactorAdmin}, http.StatusUnauthorized},
		{"invalid secure session", map[string]string{testCallerHeader: callerTwoFactorAdmin, "X-Secure-Session-ID": "not-a-session"}, http.StatusUnauthorized},
		{"no second factor", map[string]string{testCallerHeader: callerAdmin}, http.StatusUnauthorized},
		{"service token", map[string]string{testCallerHeader: callerServiceToken}, http.StatusForbidden},
		{"node principal", map[string]string{testCallerHeader: callerNode}, http.StatusForbidden},
	}
	for _, refusal := range refusals {
		t.Run(refusal.name, func(t *testing.T) {
			code, _, raw := env.request(t, http.MethodGet, target, nil, refusal.headers)
			assert.Equal(t, refusal.status, code, raw)
			assert.NotContains(t, raw, testEABKeyID)
			assert.NotContains(t, raw, testEABHMACKey)
		})
	}

	t.Run("unknown or deleted user", func(t *testing.T) {
		verified := map[string]string{testCallerHeader: callerTwoFactorAdmin, "X-Secure-Session-ID": sessionID}
		code, _, raw := env.request(t, http.MethodGet, "/acme_users/"+jsonID(user.ID+100)+"/eab", nil, verified)
		assert.Equal(t, http.StatusNotFound, code, raw)

		require.NoError(t, env.db.Delete(&model.AcmeUser{}, user.ID).Error)
		code, _, raw = env.request(t, http.MethodGet, target, nil, verified)
		assert.Equal(t, http.StatusNotFound, code, raw)
		assert.NotContains(t, raw, testEABHMACKey)
	})
}

// The edit form sends back the placeholder it read for a credential nobody
// revealed or changed, and an empty value means no change, as for a node's
// secret. Either keeps the stored credential, and the placeholder is never
// stored as one. A new value replaces it.
func TestSavingTheRedactedEABCredentialsKeepsTheStoredOnes(t *testing.T) {
	t.Run("the record the edit form read", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"name": "renamed"}))

		after := env.row(t, before.ID)
		assert.Equal(t, "renamed", after.Name)
		assert.Equal(t, testEABKeyID, after.EABKeyID)
		assert.Equal(t, testEABHMACKey, after.EABHMACKey)
	})

	for name, value := range map[string]any{
		"placeholder":              settings.RedactedSensitiveValue,
		"placeholder in blanks":    "  " + settings.RedactedSensitiveValue + "  ",
		"empty":                    "",
		"null":                     nil,
		"placeholder from a token": settings.RedactedSensitiveValue,
	} {
		t.Run(name, func(t *testing.T) {
			env := setupAcmeUserAPITest(t)
			before := env.createWithEAB(t)
			headers := map[string]string{}
			if name == "placeholder from a token" {
				headers[testCallerHeader] = callerServiceToken
			}

			code, _, raw := env.request(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), map[string]any{
				"name": "renamed", "eab_key_id": value, "eab_hmac_key": value,
			}, headers)
			require.Equal(t, http.StatusOK, code, raw)

			after := env.row(t, before.ID)
			assert.Equal(t, "renamed", after.Name)
			assert.Equal(t, testEABKeyID, after.EABKeyID)
			assert.Equal(t, testEABHMACKey, after.EABHMACKey)
		})
	}

	t.Run("new values replace the stored ones", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)
		newHMACKey := base64.RawURLEncoding.EncodeToString([]byte("another-made-up-eab-hmac-key-val"))

		code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), map[string]any{
			"eab_key_id": "another-key-id", "eab_hmac_key": newHMACKey,
		})
		require.Equal(t, http.StatusOK, code, body)

		after := env.row(t, before.ID)
		assert.Equal(t, "another-key-id", after.EABKeyID)
		assert.Equal(t, newHMACKey, after.EABHMACKey)
	})

	t.Run("one new value keeps the other stored one", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"eab_key_id": "another-key-id"}))

		after := env.row(t, before.ID)
		assert.Equal(t, "another-key-id", after.EABKeyID)
		assert.Equal(t, testEABHMACKey, after.EABHMACKey)
	})

	t.Run("a create never stores the placeholder", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)

		code, body := env.call(t, http.MethodPost, "/acme_users", map[string]any{
			"name": "user", "email": "user@example.com", "ca_dir": "",
			"eab_key_id": settings.RedactedSensitiveValue, "eab_hmac_key": settings.RedactedSensitiveValue,
		})
		require.Equal(t, http.StatusOK, code, body)

		user := env.row(t, uint64(body["id"].(float64)))
		assert.Empty(t, user.EABKeyID)
		assert.Empty(t, user.EABHMACKey)
		assert.False(t, env.ca.BoundToExternalAccount(user.Registration.URI), "nothing to bind the account to")
	})
}

// Registering again, after a new email from the edit form or with the
// register button, binds the new account with the stored credentials, not
// with the placeholder the form sent back.
func TestRegisteringAgainUsesTheStoredEABCredentials(t *testing.T) {
	t.Run("new email from the edit form", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"email": "changed@example.com"}))

		after := env.row(t, before.ID)
		require.NotEqual(t, before.Registration.URI, after.Registration.URI, "a new account")
		env.requireBoundToTheTestCredentials(t, after.Registration.URI)
		assert.Equal(t, testEABKeyID, after.EABKeyID)
		assert.Equal(t, testEABHMACKey, after.EABHMACKey)
	})

	t.Run("register button", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.createWithEAB(t)

		code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID)+"/register", nil)
		require.Equal(t, http.StatusOK, code, body)

		after := env.row(t, before.ID)
		require.NotEqual(t, before.Registration.URI, after.Registration.URI, "a new account")
		env.requireBoundToTheTestCredentials(t, after.Registration.URI)
	})
}

// Sorting the list by a stored EAB credential would let a caller that may
// not reveal it binary-search it: save a guess in a user of its own, then see
// on which side of the stored value it lands. Such a list keeps the default
// order, newest first, whichever name it gives the credential.
func TestAcmeUserListDoesNotSortByTheEABCredentials(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	for _, credentials := range [][2]string{{"b", "c"}, {"c", "a"}, {"a", "b"}} {
		require.NoError(t, env.db.Create(&model.AcmeUser{
			Name: "user-" + credentials[1], Email: "user@example.com",
			EABKeyID: credentials[0], EABHMACKey: credentials[1],
		}).Error)
	}
	order := func(t *testing.T, query string) []string {
		t.Helper()
		code, list, raw := env.request(t, http.MethodGet, "/acme_users?"+query, nil,
			map[string]string{testCallerHeader: callerServiceToken})
		require.Equal(t, http.StatusOK, code, raw)
		names := []string{}
		for _, item := range list["data"].([]any) {
			names = append(names, item.(map[string]any)["name"].(string))
		}
		return names
	}
	newestFirst := []string{"user-b", "user-a", "user-c"}

	// The sort itself works, so the cases below are not passing by accident.
	require.Equal(t, []string{"user-a", "user-b", "user-c"}, order(t, "sort_by=name&order=asc"))

	for _, sortBy := range []string{"eab_key_id", "eab_hmac_key", "eabhmac_key", "EAB_HMAC_KEY"} {
		for _, direction := range []string{"asc", "desc"} {
			assert.Equal(t, newestFirst, order(t, "sort_by="+sortBy+"&order="+direction), sortBy+" "+direction)
		}
	}
}
