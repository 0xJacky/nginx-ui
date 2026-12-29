package middleware

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/crypto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// encryptLikeTheBrowser encrypts params with the public key the server hands
// out, as the login form does.
func encryptLikeTheBrowser(t *testing.T, params any) string {
	t.Helper()
	keys, err := crypto.GetCryptoParams()
	require.NoError(t, err)
	block, _ := pem.Decode([]byte(keys.PublicKey))
	require.NotNil(t, block)
	publicKey, err := x509.ParsePKCS1PublicKey(block.Bytes)
	require.NoError(t, err)
	payload, err := json.Marshal(params)
	require.NoError(t, err)
	encrypted, err := rsa.EncryptPKCS1v15(rand.Reader, publicKey, payload)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(encrypted)
}

func setupEncryptedRequests(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
}

func postEncryptedJSON(t *testing.T, body string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	received := ""
	router := gin.New()
	router.POST("/login", EncryptedParams(), func(c *gin.Context) {
		content, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		assert.EqualValues(t, len(content), c.Request.ContentLength)
		received = string(content)
	})
	request := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response, received
}

func TestEncryptedParamsHandsOnTheDecryptedBody(t *testing.T) {
	setupEncryptedRequests(t)
	body, err := json.Marshal(gin.H{"encrypted_params": encryptLikeTheBrowser(t, gin.H{"name": "admin", "password": " pässword "})})
	require.NoError(t, err)

	response, received := postEncryptedJSON(t, string(body))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"name":"admin","password":" pässword "}`, received)
}

func TestEncryptedParamsStopsWhatItCannotDecrypt(t *testing.T) {
	setupEncryptedRequests(t)
	stale := encryptLikeTheBrowser(t, gin.H{"name": "admin"})
	// The key pair expires, so the browser may still use an earlier one.
	cache.Del(crypto.CacheKey)
	_, err := crypto.GetCryptoParams()
	require.NoError(t, err)

	for name, body := range map[string]string{
		"no JSON":        `name=admin`,
		"plain text":     `{"name":"admin","password":"secret"}`,
		"no base64":      `{"encrypted_params":"%%%"}`,
		"no ciphertext":  `{"encrypted_params":"YWRtaW4="}`,
		"an expired key": `{"encrypted_params":"` + stale + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			response, received := postEncryptedJSON(t, body)
			assert.Equal(t, http.StatusBadRequest, response.Code)
			assert.Empty(t, received, "the handler must not run")
		})
	}
}

func postEncryptedForm(t *testing.T, fields map[string]string) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		require.NoError(t, writer.WriteField(name, value))
	}
	file, err := writer.CreateFormFile("backup_file", "backup.zip")
	require.NoError(t, err)
	_, err = file.Write([]byte("archive"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	received := map[string]string{}
	router := gin.New()
	router.POST("/restore", EncryptedForm(), func(c *gin.Context) {
		for _, name := range []string{"security_token", "restore_nginx", "note"} {
			if value, ok := c.GetPostForm(name); ok {
				received[name] = value
			}
		}
		header, err := c.FormFile("backup_file")
		require.NoError(t, err)
		upload, err := header.Open()
		require.NoError(t, err)
		defer upload.Close()
		content, err := io.ReadAll(upload)
		require.NoError(t, err)
		received["backup_file"] = string(content)
	})
	request := httptest.NewRequest(http.MethodPost, "/restore", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response, received
}

func TestEncryptedFormDecryptsFieldsAndKeepsTheUpload(t *testing.T) {
	setupEncryptedRequests(t)

	response, received := postEncryptedForm(t, map[string]string{
		"encrypted_params": encryptLikeTheBrowser(t, gin.H{"security_token": "key:iv", "restore_nginx": true}),
		"note":             "plain",
		// The encrypted value wins over a plain one of the same name.
		"security_token": "forged",
	})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, map[string]string{
		"security_token": "key:iv", "restore_nginx": "true", "note": "plain", "backup_file": "archive",
	}, received)
}

func TestEncryptedFormWithoutEncryptedFieldsPassesThrough(t *testing.T) {
	setupEncryptedRequests(t)

	response, received := postEncryptedForm(t, map[string]string{"note": "plain"})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, map[string]string{"note": "plain", "backup_file": "archive"}, received)
}

func TestEncryptedFormRefusesABrokenCiphertext(t *testing.T) {
	setupEncryptedRequests(t)
	_, err := crypto.GetCryptoParams()
	require.NoError(t, err)

	response, received := postEncryptedForm(t, map[string]string{"encrypted_params": "YWRtaW4="})

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.Empty(t, received)
}
