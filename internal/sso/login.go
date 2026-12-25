// Package sso ties a login through an identity provider to the browser that
// started it.
package sso

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
)

// The state of a login starts with one of these. The login page tells the two
// providers apart by it (app/src/views/other/Login.vue).
const (
	OIDCStatePrefix    = "nginx-ui-oidc_"
	CasdoorStatePrefix = "nginx-ui-casdoor_"
)

// The cookies that hold the secret of a login.
const (
	OIDCCookieName    = "oidc_state"
	CasdoorCookieName = "casdoor_state"
)

// Login is one login through an identity provider. Only the browser that
// started it holds its secret, in an HttpOnly cookie. The provider gets values
// derived from the secret, which do not lead back to it, and ties the
// authorization code to them. Such a value may therefore show up in a log or in
// the address bar: a code of this login is worth nothing without the cookie.
//
// That does not cover a login that was started in one browser and completed in
// another. Its code belongs to the first browser, so the logs must not show codes
// either, see audit.RedactLogLine.
type Login struct {
	statePrefix string
	secret      string
}

// NewLogin starts a login.
func NewLogin(statePrefix string) Login {
	return Login{statePrefix: statePrefix, secret: rand.Text()}
}

// ResumeLogin continues the login whose secret a browser sent back.
func ResumeLogin(statePrefix, secret string) Login {
	return Login{statePrefix: statePrefix, secret: secret}
}

// Secret is the value of the cookie. It must not go anywhere else.
func (l Login) Secret() string {
	return l.secret
}

// State ties the answer of the provider to the browser. It does not cover the
// code: whoever has a code can put it next to a state of their own.
func (l Login) State() string {
	return l.statePrefix + l.derive("state")
}

// Nonce is copied by the provider into the token it issues for the code.
func (l Login) Nonce() string {
	return l.derive("nonce")
}

// CodeVerifier is the PKCE verifier (RFC 7636), which a provider that supports
// it asks for in exchange for the code.
func (l Login) CodeVerifier() string {
	return l.derive("code_verifier")
}

// StateMatches reports whether state belongs to this login.
func (l Login) StateMatches(state string) bool {
	return l.secret != "" && equal(l.State(), state)
}

// NonceMatches reports whether a token with this nonce was issued for a code of
// this login. A token without a nonce never matches: its code may come from an
// authorization request that Nginx UI did not make.
func (l Login) NonceMatches(nonce string) bool {
	return l.secret != "" && equal(l.Nonce(), nonce)
}

// derive returns 43 characters that are valid in a URL and as a PKCE verifier.
// The prefix keeps the values of the two providers apart.
func (l Login) derive(purpose string) string {
	mac := hmac.New(sha256.New, []byte(l.secret))
	mac.Write([]byte(l.statePrefix + purpose))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func equal(expected, actual string) bool {
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}
