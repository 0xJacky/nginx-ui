package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

type ctlTestRequest struct {
	Method string
	URI    string
	Body   string
}

// setupCtlAdvisoryServer answers every request with the response of its
// method and records the requests.
func setupCtlAdvisoryServer(t *testing.T, responses map[string]string) *[]ctlTestRequest {
	t.Helper()
	requests := &[]ctlTestRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer nui_pat_test", r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		*requests = append(*requests, ctlTestRequest{Method: r.Method, URI: r.URL.RequestURI(), Body: string(body)})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responses[r.Method])
	}))
	t.Cleanup(server.Close)
	t.Setenv("NGINX_UI_CTL_ENDPOINT", server.URL)
	t.Setenv("NGINX_UI_CTL_TOKEN", "nui_pat_test")
	return requests
}

func runCtlCertificatesCLI(args ...string) (string, string, error) {
	return runTestCLI(&cli.Command{Name: "certificates", Commands: ctlCertAdvisoryCommands()}, args...)
}

// ctlAdvisoryIgnores is a GET /api/cert_advisories response with two ignores.
const ctlAdvisoryIgnores = `{"rules":[],"findings":[],"counts":{"needs_action":0,"ignored":0},
	"ignores":[{"id":8,"cert_id":3,"rule_id":"*"},{"id":9,"cert_id":0,"rule_id":"auto_renewal_disabled"}]}`

func TestCtlCertAuditExitStatus(t *testing.T) {
	responses := map[string]string{http.MethodGet: `{"rules":[],"findings":[],"ignores":[],"counts":{"needs_action":2,"ignored":1}}`}
	requests := setupCtlAdvisoryServer(t, responses)

	stdout, _, err := runCtlCertificatesCLI("audit", "--include-ignored")
	assert.Equal(t, ExitCodeAdvisoryFindings, exitCode(err))
	assert.Equal(t, "/api/cert_advisories?include_ignored=true", (*requests)[0].URI)
	var printed map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &printed), "the API response is printed as is")
	assert.Contains(t, printed, "counts")

	responses[http.MethodGet] = `{"rules":[],"findings":[],"ignores":[],"counts":{"needs_action":0,"ignored":1}}`
	_, _, err = runCtlCertificatesCLI("audit")
	require.NoError(t, err)
	assert.Equal(t, "/api/cert_advisories", (*requests)[1].URI)

	responses[http.MethodGet] = `not json`
	_, _, err = runCtlCertificatesCLI("audit")
	require.ErrorContains(t, err, "unexpected non-JSON response")
	assert.Equal(t, 1, exitCode(err))
}

func TestCtlCertIgnoreUnignoreAndFix(t *testing.T) {
	responses := map[string]string{
		http.MethodGet:    ctlAdvisoryIgnores,
		http.MethodPost:   `{"id":10,"cert_id":3,"rule_id":"ca_discontinued","reason":"moving"}`,
		http.MethodDelete: `{"message":"ok"}`,
	}
	requests := setupCtlAdvisoryServer(t, responses)

	_, _, err := runCtlCertificatesCLI("ignore", "--cert", "3", "--rule", "ca_discontinued", "--reason", "moving")
	require.NoError(t, err)
	require.Len(t, *requests, 1)
	assert.Equal(t, http.MethodPost, (*requests)[0].Method)
	assert.Equal(t, "/api/cert_advisories/ignores", (*requests)[0].URI)
	assert.JSONEq(t, `{"cert_id":3,"rule_id":"ca_discontinued","reason":"moving"}`, (*requests)[0].Body)

	_, _, err = runCtlCertificatesCLI("ignore", "--all-certs", "--rule", "auto_renewal_disabled")
	require.NoError(t, err)
	assert.JSONEq(t, `{"cert_id":0,"rule_id":"auto_renewal_disabled","reason":""}`, (*requests)[1].Body)

	_, _, err = runCtlCertificatesCLI("ignore", "--cert", "example.com", "--rule", "ca_discontinued")
	require.ErrorContains(t, err, "--cert takes a certificate id here")
	assert.Len(t, *requests, 2, "nothing is sent for invalid flags")

	// By what it covers: the ignore id is looked up first.
	_, _, err = runCtlCertificatesCLI("unignore", "--cert", "3", "--rule", "*")
	require.NoError(t, err)
	assert.Equal(t, ctlTestRequest{Method: http.MethodGet, URI: "/api/cert_advisories"}, (*requests)[2])
	assert.Equal(t, ctlTestRequest{Method: http.MethodDelete, URI: "/api/cert_advisories/ignores/8"}, (*requests)[3])

	_, _, err = runCtlCertificatesCLI("unignore", "--id", "9")
	require.NoError(t, err)
	assert.Equal(t, ctlTestRequest{Method: http.MethodDelete, URI: "/api/cert_advisories/ignores/9"}, (*requests)[4])

	_, _, err = runCtlCertificatesCLI("unignore", "--all-certs", "--rule", "ca_discontinued")
	require.ErrorContains(t, err, "ca_discontinued for every certificate is not ignored")

	responses[http.MethodPost] = `{"reissue_required":true}`
	stdout, stderr, err := runCtlCertificatesCLI("fix", "--cert", "3", "--rule", "must_staple_unsupported")
	require.NoError(t, err)
	last := (*requests)[len(*requests)-1]
	assert.Equal(t, http.MethodPost, last.Method)
	assert.Equal(t, "/api/certs/3/advisories/must_staple_unsupported/fix", last.URI)
	assert.JSONEq(t, `{"reissue_required":true}`, stdout)
	assert.Contains(t, stderr, "A reissue is still required")

	responses[http.MethodPost] = `{"reissue_required":false}`
	_, stderr, err = runCtlCertificatesCLI("fix", "--cert", "3", "--rule", "auto_renewal_disabled")
	require.NoError(t, err)
	assert.Empty(t, stderr)
}
