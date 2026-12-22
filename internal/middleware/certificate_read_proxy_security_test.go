package middleware_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

const certificateFileNote = "note-next-to-the-certificate"

// privateKeyForms returns one private key in every form a PEM file keeps it.
func privateKeyForms(t *testing.T) map[string]string {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(ecKey)
	require.NoError(t, err)
	sec1, err := x509.MarshalECPrivateKey(ecKey)
	require.NoError(t, err)
	openSSH, err := ssh.MarshalPrivateKey(ecKey, "")
	require.NoError(t, err)
	encryptedOpenSSH, err := ssh.MarshalPrivateKeyWithPassphrase(ecKey, "", []byte("passphrase"))
	require.NoError(t, err)

	encode := func(label string, headers map[string]string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: label, Headers: headers, Bytes: der}))
	}
	plain := encode("PRIVATE KEY", nil, pkcs8)
	return map[string]string{
		"PKCS#1": encode("RSA PRIVATE KEY", nil, x509.MarshalPKCS1PrivateKey(rsaKey)),
		"PKCS#8": plain,
		// openssl ecparam -genkey writes the curve in front of the key.
		"EC": encode("EC PARAMETERS", nil, []byte{6, 8, 42, 134, 72, 206, 61, 3, 1, 7}) +
			encode("EC PRIVATE KEY", nil, sec1),
		"encrypted PKCS#8": encode("ENCRYPTED PRIVATE KEY", nil, pkcs8),
		"encrypted PKCS#1": encode("RSA PRIVATE KEY", map[string]string{
			"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-256-CBC,00112233445566778899AABBCCDDEEFF",
		}, x509.MarshalPKCS1PrivateKey(rsaKey)),
		"OpenSSH":               string(pem.EncodeToMemory(openSSH)),
		"encrypted OpenSSH":     string(pem.EncodeToMemory(encryptedOpenSSH)),
		"CRLF line ends":        strings.ReplaceAll(plain, "\n", "\r\n"),
		"no end line":           strings.Split(plain, "-----END")[0],
		"labeled a certificate": strings.ReplaceAll(plain, "PRIVATE KEY", "CERTIFICATE"),
	}
}

// requireNoKeyMaterial checks every line of the key's body, whatever its form.
func requireNoKeyMaterial(t *testing.T, body, key string) {
	t.Helper()
	require.NotContains(t, body, "PRIVATE KEY")
	for _, line := range strings.Split(strings.ReplaceAll(key, "\r", ""), "\n") {
		if len(line) > 8 && !strings.HasPrefix(line, "-----") {
			require.NotContains(t, body, line)
		}
	}
}

// A certificate file may hold the private key as well. A read-only service
// token gets the certificates of such a file, on this node and on a child,
// while administrators and api:write tokens get the file as it is.
func TestReadOnlyCertificateDetailHoldsOnlyCertificates(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	issuerPEM, _ := newStoredSecretTestPair(t)
	leaf, issuer := state.certPEM, string(issuerPEM)
	sslDir := filepath.Join(nginx.GetConfPath(), "ssl")

	// The answer of a child that predates the rule, for any file.
	older := startListSearchChild(t, "older-certificate-child", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var certificate model.Cert
		if err := model.UseDB().First(&certificate, filepath.Base(r.URL.Path)).Error; err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		content, _ := os.ReadFile(certificate.SSLCertificatePath)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": certificate.ID, "name": certificate.Name,
			"ssl_certificate": string(content), "ssl_certificate_key": state.keyPEM,
			"certificate_info": map[string]any{"subject_name": "example.com"},
		})
	}))

	targets := []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", state.local, 0},
		{"relayed", state.controller, state.nodeID},
		{"older child", state.controller, older},
	}

	for form, key := range privateKeyForms(t) {
		for _, order := range []struct {
			name, content string
			certFirst     bool
		}{
			{"certificate first", leaf + issuer + key, true},
			{"key between certificates", leaf + key + issuer, true},
			{"key first", key + leaf + issuer, false},
			{"text around", certificateFileNote + "\n" + leaf + certificateFileNote + "\n" + issuer + key + certificateFileNote, true},
		} {
			path := filepath.Join(sslDir, "combined.pem")
			require.NoError(t, os.WriteFile(path, []byte(order.content), 0o600))
			link := filepath.Join(sslDir, "linked.crt")
			_ = os.Remove(link)
			require.NoError(t, os.Symlink(path, link))

			for name, certificatePath := range map[string]string{"file": path, "symlink": link} {
				certificate := &model.Cert{Name: "combined", SSLCertificatePath: certificatePath, SSLCertificateKeyPath: path}
				require.NoError(t, model.UseDB().Create(certificate).Error)
				route := "/api/certs/" + strconv.FormatUint(certificate.ID, 10)

				for _, target := range targets {
					t.Run(target.name+"/"+form+"/"+order.name+"/"+name, func(t *testing.T) {
						recorder := storedSecretRequest(target.router, route, state.readToken, target.nodeID)
						require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
						requireNoKeyMaterial(t, recorder.Body.String(), key)
						require.NotContains(t, recorder.Body.String(), certificateFileNote)
						body := decodeJSONBody(t, recorder)
						if value, ok := body["ssl_certificate_key"]; ok {
							require.Equal(t, appsettings.RedactedSensitiveValue, value)
						}
						if order.certFirst {
							require.Equal(t, leaf+issuer, body["ssl_certificate"])
							require.Equal(t, "example.com", jsonAt(t, body, "certificate_info", "subject_name"))
						}

						for _, token := range []string{state.writeToken, state.adminToken} {
							recorder = storedSecretRequest(target.router, route, token, target.nodeID)
							require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
							if order.certFirst {
								require.Equal(t, order.content, decodeJSONBody(t, recorder)["ssl_certificate"])
							}
						}

						list := storedSecretRequest(target.router, "/api/certs", state.readToken, target.nodeID)
						if target.nodeID != older {
							require.Equal(t, http.StatusOK, list.Code, list.Body.String())
						}
						requireNoKeyMaterial(t, list.Body.String(), key)
					})
				}
			}
		}
	}
}
