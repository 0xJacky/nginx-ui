package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/acme/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newFakeCA starts an ACME server that serves the directory and nonces, plus
// the given handlers by path. Certificate verification is off during the test,
// so the transport of the ACME client accepts its self-signed certificate.
func newFakeCA(t *testing.T, handlers map[string]http.HandlerFunc) string {
	t.Helper()
	previous := settings.HTTPSettings.InsecureSkipVerify
	settings.HTTPSettings.InsecureSkipVerify = true
	t.Cleanup(func() { settings.HTTPSettings.InsecureSkipVerify = previous })

	var nonce atomic.Int64
	mux := http.NewServeMux()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", fmt.Sprintf("nonce-%d", nonce.Add(1)))
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	mux.HandleFunc("/nonce", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/directory", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"newNonce":   server.URL + "/nonce",
			"newAccount": server.URL + "/account",
			"newOrder":   server.URL + "/order",
			"revokeCert": server.URL + "/revoke",
		})
	})
	for path, handler := range handlers {
		mux.HandleFunc(path, handler)
	}
	return server.URL
}

func writeACMEProblem(w http.ResponseWriter, status int, problem, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "urn:ietf:params:acme:error:" + problem, "detail": detail, "status": status,
	})
}

// Let's Encrypt answers the download of a certificate it has just issued with
// 404 until the certificate reaches the replica that serves the request.
func TestCertificateDownloadRetriesNotFound(t *testing.T) {
	t.Setenv(envDisableCNAMESupport, "")
	t.Setenv(envNotFoundRetry, "true")

	var downloads atomic.Int32
	caURL := newFakeCA(t, map[string]http.HandlerFunc{
		"/cert": func(w http.ResponseWriter, _ *http.Request) {
			if downloads.Add(1) < 3 {
				writeACMEProblem(w, http.StatusNotFound, "malformed", "Certificate not found")
				return
			}
			_, _ = w.Write(selfSignedPEM(t, "example.com"))
		},
	})

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	rt, err := transport.NewACMETransport("")
	require.NoError(t, err)
	core, err := api.New(&http.Client{Transport: rt}, "test", caURL+"/directory", caURL+"/account/1", key)
	require.NoError(t, err)

	certs, err := core.Certificates.GetAll(context.Background(), caURL+"/cert", true)

	require.NoError(t, err)
	assert.Contains(t, string(certs[caURL+"/cert"].Cert), "BEGIN CERTIFICATE")
	assert.EqualValues(t, 3, downloads.Load())
}

// A rate limit that resets in hours must fail the issuance at once. lego would
// wait for the reset while IssueCert holds the lock every issuance needs.
func TestIssueCertDoesNotWaitForARateLimitReset(t *testing.T) {
	db, _, _ := setupDefaultACMEUserTest(t, "", "")

	var orders atomic.Int32
	caURL := newFakeCA(t, map[string]http.HandlerFunc{
		"/order": func(w http.ResponseWriter, _ *http.Request) {
			orders.Add(1)
			w.Header().Set("Retry-After", "120960")
			writeACMEProblem(w, http.StatusTooManyRequests, "rateLimited",
				"too many certificates (5) already issued for this exact set of identifiers")
		},
	})

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	user := &model.AcmeUser{
		Name:         "test",
		Email:        "admin@example.com",
		CADir:        caURL + "/directory",
		Key:          model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
		Registration: model.AcmeRegistration{URI: caURL + "/account/1", Body: acme.Account{Status: acme.StatusValid}},
	}
	require.NoError(t, query.Use(db).AcmeUser.Create(user))

	log := NewLogger()
	defer log.Close()
	result := make(chan error, 1)
	go func() {
		result <- IssueCert(&ConfigPayload{
			ServerName:      []string{"example.com"},
			ChallengeMethod: HTTP01,
			ACMEUserID:      user.ID,
		}, log)
	}()

	select {
	case err = <-result:
	case <-time.After(20 * time.Second):
		t.Fatal("the issuance still waits for the rate limit to reset")
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "acme: error: 429")
	assert.Contains(t, err.Error(), "too many certificates (5)")
	assert.EqualValues(t, 1, orders.Load())
	assert.False(t, IsProcessing(), "the issuance lock is released")
}
