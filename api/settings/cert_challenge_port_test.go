package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// challengePortWithStatements is a value that would add statements to the
// configuration the port is written into.
const challengePortWithStatements = "9180;\n}\n}\nserver {\nlisten 8081;\naccess_log /etc/nginx-ui-settings.log;\nlocation /keep {\n#"

func useCertSettings(t *testing.T) string {
	t.Helper()
	confPath := useTempSettingsFile(t)
	original := *appsettings.CertSettings
	t.Cleanup(func() { *appsettings.CertSettings = original })
	appsettings.CertSettings.HTTPChallengePort = "9180"
	appsettings.CertSettings.RenewalInterval = 30
	return confPath
}

// requireChallengePortRefused checks the field error of the port: at the top
// level for a section save, under "cert" for the combined save.
func requireChallengePortRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusNotAcceptable, w.Code, w.Body.String())
	var response struct {
		Errors map[string]any `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response), w.Body.String())
	errors := response.Errors
	if nested, ok := errors["cert"].(map[string]any); ok {
		errors = nested
	}
	assert.Equal(t, "http_challenge_port", errors["http_challenge_port"], w.Body.String())
}

// Only a TCP port is stored, through the section route and the combined one.
func TestSaveSettingsRefusesChallengePortThatIsNotATCPPort(t *testing.T) {
	for _, value := range []string{challengePortWithStatements, "9180; return 200", "0", "65536", "port", "$server_port"} {
		t.Run(value, func(t *testing.T) {
			confPath := useCertSettings(t)

			requireChallengePortRefused(t, postSection(t, "cert", jsonBody(t, map[string]string{"http_challenge_port": value})))
			requireChallengePortRefused(t, postSettings(t, jsonBody(t, map[string]any{
				"cert": map[string]string{"http_challenge_port": value},
			})))

			assert.Equal(t, "9180", appsettings.CertSettings.HTTPChallengePort)
			written, err := os.ReadFile(confPath)
			require.NoError(t, err)
			assert.NotContains(t, string(written), "8081")
		})
	}
}

// An api:write service token passes the route guards of the settings save,
// so the port check must hold for it as well.
func TestSaveSettingsRefusesChallengePortFromServiceToken(t *testing.T) {
	useCertSettings(t)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{
			PublicID: "w",
			Scopes:   []string{model.APITokenScopeRead, model.APITokenScopeWrite},
		})
	})
	r.POST("/api/settings/:section", middleware.RequireSecureSession(), middleware.RejectInDemo(), SaveSettingsSection)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/settings/cert",
		bytes.NewBufferString(jsonBody(t, map[string]string{"http_challenge_port": challengePortWithStatements})))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	requireChallengePortRefused(t, w)
	assert.Equal(t, "9180", appsettings.CertSettings.HTTPChallengePort)
}

// A custom port saves and is stored in its canonical form; an empty value
// stores the default.
func TestSaveSettingsStoresChallengePort(t *testing.T) {
	for value, want := range map[string]string{
		"9180":   "9180",
		"9181":   "9181",
		"09182":  "9182",
		" 8443 ": "8443",
		"":       "9180",
	} {
		t.Run(value, func(t *testing.T) {
			confPath := useCertSettings(t)

			w := postSection(t, "cert", jsonBody(t, map[string]string{"http_challenge_port": value}))
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())

			assert.Equal(t, want, appsettings.CertSettings.HTTPChallengePort)
			assert.Equal(t, want, loadWrittenSettings(t, confPath).Section("cert").Key("HTTPChallengePort").String())

			var response map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			assert.Equal(t, want, response["http_challenge_port"], w.Body.String())
		})
	}
}

// A stored port that is not a TCP port, as an older version kept it, does not
// block fixing it, and a save that leaves it out keeps the other fields.
func TestSaveSettingsReplacesStoredInvalidChallengePort(t *testing.T) {
	useCertSettings(t)
	appsettings.CertSettings.HTTPChallengePort = challengePortWithStatements

	w := postSection(t, "cert", `{"renewal_interval":14}`)
	requireChallengePortRefused(t, w)
	// The combined save starts from the stored values as well.
	requireChallengePortRefused(t, postSettings(t, `{"cert":{"renewal_interval":14}}`))
	assert.Equal(t, challengePortWithStatements, appsettings.CertSettings.HTTPChallengePort)

	w = postSettings(t, `{"cert":{"renewal_interval":14,"http_challenge_port":"9181"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "9181", appsettings.CertSettings.HTTPChallengePort)
	assert.Equal(t, 14, appsettings.CertSettings.RenewalInterval)

	appsettings.CertSettings.HTTPChallengePort = challengePortWithStatements
	w = postSection(t, "cert", `{"renewal_interval":21,"http_challenge_port":"9182"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "9182", appsettings.CertSettings.HTTPChallengePort)
	assert.Equal(t, 21, appsettings.CertSettings.RenewalInterval)
}

// The section's own check refuses the value even where the binding did not
// run, with an error that names the setting.
func TestCertSectionValidateRefusesChallengePort(t *testing.T) {
	payload := appsettings.Cert{RenewalInterval: 30, HTTPChallengePort: challengePortWithStatements}
	err := certSection.bind(&payload).validate()
	require.ErrorIs(t, err, ErrInvalidHTTPChallengePort)

	payload.HTTPChallengePort = " 9181"
	require.NoError(t, certSection.bind(&payload).validate())
	assert.Equal(t, "9181", payload.HTTPChallengePort)
}
