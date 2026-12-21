// Package acmetest serves a local stand-in for an ACME CA in tests. It answers
// the directory, nonces and requests for new accounts, and remembers which
// public key it registered under which account URL. Nothing else of ACME is
// served, and no real CA is ever contacted.
package acmetest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

// Answer may answer a request for a new account in place of the CA, the
// attempt-th since the last Refuse. It returns false to let the CA register
// the account.
type Answer func(attempt int, w http.ResponseWriter) bool

// CA is a running stand-in. It is closed when the test ends.
type CA struct {
	*httptest.Server
	arrived chan struct{}

	mu       sync.Mutex
	answer   Answer
	hold     chan struct{}
	attempts int
	total    int
	accounts map[string]account
}

type account struct {
	key string
	eab *externalAccountBinding
}

// externalAccountBinding is the binding a new account was requested with.
type externalAccountBinding struct {
	keyID        string
	signingInput string
	signature    []byte
}

// parseExternalAccountBinding reads the binding of a request for a new
// account, or returns nil when the request carries none.
func parseExternalAccountBinding(raw json.RawMessage) *externalAccountBinding {
	if len(raw) == 0 {
		return nil
	}
	var jws struct{ Protected, Payload, Signature string }
	_ = json.Unmarshal(raw, &jws)
	header, _ := base64.RawURLEncoding.DecodeString(jws.Protected)
	var protected struct {
		KID string `json:"kid"`
	}
	_ = json.Unmarshal(header, &protected)
	signature, _ := base64.RawURLEncoding.DecodeString(jws.Signature)
	return &externalAccountBinding{
		keyID:        protected.KID,
		signingInput: jws.Protected + "." + jws.Payload,
		signature:    signature,
	}
}

// New starts a stand-in CA. Certificate verification is off while the test
// runs, so the ACME clients of Nginx UI accept its self-signed certificate.
func New(t testing.TB) *CA {
	t.Helper()
	previous := settings.HTTPSettings.InsecureSkipVerify
	settings.HTTPSettings.InsecureSkipVerify = true
	t.Cleanup(func() { settings.HTTPSettings.InsecureSkipVerify = previous })

	ca := &CA{arrived: make(chan struct{}, 100), accounts: map[string]account{}}
	var nonce int
	ca.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ca.mu.Lock()
		nonce++
		w.Header().Set("Replay-Nonce", fmt.Sprintf("nonce-%d", nonce))
		ca.mu.Unlock()
		switch r.URL.Path {
		case "/directory":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"newNonce":   ca.URL + "/nonce",
				"newAccount": ca.URL + "/new-account",
				"newOrder":   ca.URL + "/new-order",
			})
		case "/nonce":
		case "/new-account":
			ca.newAccount(w, r)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(func() {
		ca.release()
		ca.Close()
	})
	return ca
}

// DirectoryURL is the URL of the directory of the CA.
func (ca *CA) DirectoryURL() string {
	return ca.URL + "/directory"
}

// Refuse lets answer handle the following requests for new accounts, or none
// when it is nil, and counts the attempts from zero again. Arrived only
// reports the requests that follow.
func (ca *CA) Refuse(answer Answer) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	ca.answer = answer
	ca.attempts = 0
	ca.drain()
}

// Hold keeps the following requests for new accounts waiting until the
// returned function is called or the client gives up. Arrived only reports
// the requests that follow.
func (ca *CA) Hold() (release func()) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	ca.hold = make(chan struct{})
	ca.drain()
	return ca.release
}

func (ca *CA) drain() {
	for len(ca.arrived) > 0 {
		<-ca.arrived
	}
}

func (ca *CA) release() {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.hold != nil {
		close(ca.hold)
		ca.hold = nil
	}
}

// Arrived receives a value for every request for a new account.
func (ca *CA) Arrived() <-chan struct{} {
	return ca.arrived
}

// NewAccountRequests is the number of requests for new accounts so far.
func (ca *CA) NewAccountRequests() int {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	return ca.total
}

// AccountKey is the public key the CA registered under the account URL, in the
// form of PublicKey, or "" for an account it does not know.
func (ca *CA) AccountKey(uri string) string {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	return ca.accounts[uri].key
}

// BoundToExternalAccount tells whether the account was created with an
// external account binding.
func (ca *CA) BoundToExternalAccount(uri string) bool {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	return ca.accounts[uri].eab != nil
}

// ExternalAccountKeyID is the key ID of the external account the account was
// bound to, or "" for an account created without a binding.
func (ca *CA) ExternalAccountKeyID(uri string) string {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if binding := ca.accounts[uri].eab; binding != nil {
		return binding.keyID
	}
	return ""
}

// BoundWithHMACKey tells whether the binding of the account was signed, with
// HS256, by the base64url encoded HMAC key.
func (ca *CA) BoundWithHMACKey(uri, hmacEncoded string) bool {
	ca.mu.Lock()
	binding := ca.accounts[uri].eab
	ca.mu.Unlock()
	key, err := base64.RawURLEncoding.DecodeString(hmacEncoded)
	if binding == nil || err != nil {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(binding.signingInput))
	return hmac.Equal(mac.Sum(nil), binding.signature)
}

func (ca *CA) newAccount(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	ca.mu.Lock()
	ca.attempts++
	ca.total++
	attempt, answer, hold := ca.attempts, ca.answer, ca.hold
	ca.mu.Unlock()
	ca.arrived <- struct{}{}

	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	if answer != nil && answer(attempt, w) {
		return
	}

	var jws struct{ Protected, Payload string }
	_ = json.Unmarshal(body, &jws)
	header, _ := base64.RawURLEncoding.DecodeString(jws.Protected)
	var protected struct {
		JWK *struct{ X, Y string }
		KID string
	}
	_ = json.Unmarshal(header, &protected)
	if protected.JWK == nil || protected.KID != "" {
		// RFC 8555 7.3: a new account is requested with the key, not a key ID.
		Problem(w, http.StatusBadRequest, "malformed", "newAccount must be signed with a JWK", "")
		return
	}
	payload, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
	var request struct {
		Contact                []string        `json:"contact"`
		ExternalAccountBinding json.RawMessage `json:"externalAccountBinding"`
	}
	_ = json.Unmarshal(payload, &request)

	ca.mu.Lock()
	uri := fmt.Sprintf("%s/account/%d", ca.URL, len(ca.accounts)+1)
	ca.accounts[uri] = account{key: protected.JWK.X + "." + protected.JWK.Y, eab: parseExternalAccountBinding(request.ExternalAccountBinding)}
	ca.mu.Unlock()
	w.Header().Set("Location", uri)
	w.WriteHeader(http.StatusCreated)
	created := map[string]any{"status": "valid", "contact": request.Contact}
	if len(request.ExternalAccountBinding) > 0 {
		// Some CAs, step-ca among them, repeat the binding in the account.
		created["externalAccountBinding"] = request.ExternalAccountBinding
	}
	_ = json.NewEncoder(w).Encode(created)
}

// PublicKey formats a P-256 public key the way AccountKey returns it.
func PublicKey(x, y *big.Int) string {
	if x == nil || y == nil {
		return ""
	}
	encode := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.FillBytes(make([]byte, 32))) }
	return encode(x) + "." + encode(y)
}

// Problem answers with an ACME problem document.
func Problem(w http.ResponseWriter, status int, kind, detail, retryAfter string) {
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "urn:ietf:params:acme:error:" + kind, "detail": detail, "status": status,
	})
}

// RateLimited answers every request for a new account the way Let's Encrypt
// does once its limit of new accounts is reached.
func RateLimited(retryAfter string) Answer {
	return func(_ int, w http.ResponseWriter) bool {
		Problem(w, http.StatusTooManyRequests, "rateLimited", "too many new registrations (10) from this IP address", retryAfter)
		return true
	}
}

// Unauthorized refuses every request for a new account.
func Unauthorized() Answer {
	return func(_ int, w http.ResponseWriter) bool {
		Problem(w, http.StatusForbidden, "unauthorized", "no new accounts", "")
		return true
	}
}

// UnreachableDirectoryURL is the URL of a directory nothing answers at, as for
// a host whose network is not up yet.
func UnreachableDirectoryURL(t testing.TB) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	return "https://" + addr + "/directory"
}
