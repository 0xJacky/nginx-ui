package sso

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoginResumesWithItsSecret(t *testing.T) {
	started := NewLogin(OIDCStatePrefix)
	resumed := ResumeLogin(OIDCStatePrefix, started.Secret())

	assert.True(t, strings.HasPrefix(started.State(), OIDCStatePrefix))
	assert.True(t, resumed.StateMatches(started.State()))
	assert.True(t, resumed.NonceMatches(started.Nonce()))
	assert.Equal(t, started.CodeVerifier(), resumed.CodeVerifier())
	// RFC 7636 asks for 43 to 128 unreserved characters.
	assert.Regexp(t, `^[A-Za-z0-9_-]{43}$`, started.CodeVerifier())
}

func TestLoginRefusesValuesOfAnotherLogin(t *testing.T) {
	login, other := NewLogin(OIDCStatePrefix), NewLogin(OIDCStatePrefix)
	assert.NotEqual(t, login.Secret(), other.Secret())
	assert.False(t, login.StateMatches(other.State()))
	assert.False(t, login.NonceMatches(other.Nonce()))
	assert.False(t, login.StateMatches(""))
	assert.False(t, login.NonceMatches(""))

	// The same secret is another login at the other provider.
	casdoor := ResumeLogin(CasdoorStatePrefix, login.Secret())
	assert.False(t, casdoor.StateMatches(login.State()))
	assert.False(t, casdoor.NonceMatches(login.Nonce()))
}

func TestLoginWithoutSecretMatchesNothing(t *testing.T) {
	login := ResumeLogin(OIDCStatePrefix, "")
	assert.False(t, login.StateMatches(login.State()))
	assert.False(t, login.NonceMatches(login.Nonce()))
}

// What leaves the browser must differ from the secret and from each other.
func TestLoginValuesAreDistinct(t *testing.T) {
	login := NewLogin(CasdoorStatePrefix)
	values := []string{login.Secret(), strings.TrimPrefix(login.State(), CasdoorStatePrefix), login.Nonce(), login.CodeVerifier()}
	for i, value := range values {
		assert.GreaterOrEqual(t, len(value), 26)
		for _, other := range values[i+1:] {
			assert.NotContains(t, other, value)
			assert.NotContains(t, value, other)
		}
	}
}
