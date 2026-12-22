package user

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/passkey"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const passkeyTestOrigin = "https://nginx-ui.example"

// passkeyLogin registers a passkey for u and signs in with it the way a
// browser does from the login page.
func passkeyLogin(t *testing.T, u *model.User) *httptest.ResponseRecorder {
	t.Helper()
	previous := *settings.WebAuthnSettings
	t.Cleanup(func() { *settings.WebAuthnSettings = previous })
	*settings.WebAuthnSettings = settings.WebAuthn{
		RPDisplayName: "Nginx UI", RPID: "nginx-ui.example", RPOrigins: []string{passkeyTestOrigin},
	}
	passkey.Init(context.Background())

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	point, err := key.PublicKey.Bytes()
	require.NoError(t, err)
	// COSE_Key of an ES256 public key: {1: 2, 3: -7, -1: 1, -2: x, -3: y}.
	cose := append([]byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, point[1:33]...)
	cose = append(append(cose, 0x22, 0x58, 0x20), point[33:]...)
	credentialID := []byte("test-credential-of-" + u.Name)
	require.NoError(t, model.UseDB().Create(&model.Passkey{
		UserID:     u.ID,
		RawID:      base64.RawStdEncoding.EncodeToString(credentialID),
		Credential: &webauthn.Credential{ID: credentialID, PublicKey: cose},
	}).Error)

	router := gin.New()
	router.GET("/begin", BeginPasskeyLogin)
	router.POST("/finish", FinishPasskeyLogin)

	begin := httptest.NewRecorder()
	router.ServeHTTP(begin, httptest.NewRequest(http.MethodGet, "/begin", nil))
	require.Equal(t, http.StatusOK, begin.Code, begin.Body.String())
	var started struct {
		SessionID string `json:"session_id"`
		Options   struct {
			PublicKey struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		} `json:"options"`
	}
	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &started))

	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": started.Options.PublicKey.Challenge, "origin": passkeyTestOrigin,
	})
	require.NoError(t, err)
	rpIDHash := sha256.Sum256([]byte("nginx-ui.example"))
	authenticatorData := append(rpIDHash[:], 0x05, 0, 0, 0, 0) // user present and verified
	clientDataHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(bytes.Clone(authenticatorData), clientDataHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	require.NoError(t, err)

	encode := base64.RawURLEncoding.EncodeToString
	body, err := json.Marshal(map[string]any{
		"id": encode(credentialID), "rawId": encode(credentialID), "type": "public-key",
		"response": map[string]any{
			"authenticatorData": encode(authenticatorData),
			"clientDataJSON":    encode(clientData),
			"signature":         encode(signature),
			"userHandle":        encode([]byte(strconv.FormatUint(u.ID, 10))),
		},
	})
	require.NoError(t, err)

	finish := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/finish", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Passkey-Session-ID", started.SessionID)
	router.ServeHTTP(finish, request)
	return finish
}

// A user created by OIDC can enroll a passkey as second factor. Signing in
// with it alone would skip the provider and with it the group check.
func TestPasskeyLoginDoesNotReplaceProviderLogin(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "nginx-admins"), &model.User{Name: "admin", Status: true})
	require.NoError(t, model.UseDB().AutoMigrate(&model.BanIP{}))
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	users := storedUsers(t)

	refused := passkeyLogin(t, &users[1])
	assert.NotEqual(t, http.StatusOK, refused.Code, refused.Body.String())
	assert.Contains(t, refused.Body.String(), "single sign-on")
	assert.NotContains(t, refused.Body.String(), `"token"`)

	// The same login works for a user that does not depend on the provider.
	requireOIDCLoginAs(t, passkeyLogin(t, &users[0]), "admin")
}
