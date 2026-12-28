package audit

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

const (
	loginReturnCode  = "4x0AY0eQWERTYUIOPlkjh"
	loginReturnState = "nginx-ui-oidc_ZXCVBNMasdf"
	// loginReturnResponse has the shape of a signed response. It is not signed.
	loginReturnResponse = "eyJhbGciOiJSUzI1NiJ9.eyJjb2RlIjoiUVdFUlRZVUlPUGxramhnZmRzYSJ9.c2lnbmF0dXJl"
)

// The identity provider returns to the address the operator registered, which is
// the root of the UI in the documented setup.
func TestRedactLogLineCoversLoginReturnAtAnyPath(t *testing.T) {
	query := "code=" + loginReturnCode + "&state=" + loginReturnState
	escaped := url.QueryEscape(query)
	for name, line := range map[string]string{
		"root":                    `203.0.113.8 - - [24/Dec/2026:10:00:00 +0000] "GET /?` + query + ` HTTP/1.1" 200 5 "-" "Mozilla/5.0"`,
		"sub-path":                `"GET /nginx-ui/?` + query + ` HTTP/1.1" 200`,
		"casdoor":                 `"GET /?` + strings.ReplaceAll(query, "nginx-ui-oidc_", "nginx-ui-casdoor_") + ` HTTP/1.1" 200`,
		"state first":             `"GET /?state=` + loginReturnState + `&scope=openid&code=` + loginReturnCode + ` HTTP/1.1" 200`,
		"referer":                 `"GET /assets/a.js HTTP/1.1" 200 5 "https://ui.example.com/?` + query + `" "Mozilla/5.0"`,
		"other letter case":       `"GET /?CODE=` + loginReturnCode + `&State=` + loginReturnState + ` HTTP/1.1" 200`,
		"encoded names":           `"GET /?c%6Fde=` + loginReturnCode + `&st%61te=` + loginReturnState + ` HTTP/1.1" 200`,
		"encoded state":           `"GET /?code=` + loginReturnCode + `&state=` + strings.ReplaceAll(loginReturnState, "-", "%2D") + ` HTTP/1.1" 200`,
		"inside a parameter":      `"GET /login?next=%2F%3F` + escaped + `&lang=en HTTP/1.1" 200`,
		"encoded twice":           `"GET /login?next=%252F%253F` + url.QueryEscape(escaped) + ` HTTP/1.1" 200`,
		"json":                    `{"uri":"/?` + query + `","referer":"-","status":200}`,
		"json with \\u0026":       `{"uri":"\/?` + strings.ReplaceAll(query, "&", `\u0026`) + `","status":200}`,
		"json members":            `{"code":"` + loginReturnCode + `","state":"` + loginReturnState + `","status":200}`,
		"nginx default escaping":  `"{\x22code\x22:\x22` + loginReturnCode + `\x22,\x22state\x22:\x22` + loginReturnState + `\x22}" 200`,
		"arguments alone":         `/ [` + query + `] 200`,
		"cut off before state":    `[error] 7#7: *1 connect() failed, request: "GET /?code=` + loginReturnCode,
		"code alone":              `"GET /?code=` + loginReturnCode + ` HTTP/1.1" 200`,
		"login of an application": `"GET /oauth2/callback?code=` + loginReturnCode + `&state=ZXCVBNMasdf0123456789 HTTP/1.1" 302`,
		"code of letters only":    `"GET /?code=qwertyzxcvbnmasdfghjklpqw&state=foo HTTP/1.1" 200`,
		"signed response":         `"GET /?response=` + loginReturnResponse + ` HTTP/1.1" 200`,
		"signed response cut off": `"GET /?response=` + loginReturnResponse[:60],
		"signed response, json":   `{"args":"response=` + loginReturnResponse + `","status":200}`,
		"space after the code":    `"GET /?code=` + loginReturnCode + `%20x HTTP/1.1" 200`,
		"long code":               `"GET /?code=` + strings.Repeat(loginReturnCode, 100) + ` HTTP/1.1" 200`,
		"cookies of the login":    `"GET / HTTP/1.1" 200 "theme=dark; oidc_state=` + loginReturnCode + `; casdoor_state=` + loginReturnCode + `"`,
	} {
		t.Run(name, func(t *testing.T) {
			redacted := RedactLogLine(line)
			assert.NotContains(t, redacted, "QWERTY")
			assert.NotContains(t, redacted, "ZXCVBN")
			assert.NotContains(t, redacted, "zxcvbn")
			assert.NotContains(t, redacted, "eyJ")
			assert.Contains(t, redacted, redactedValue)
		})
	}

	// Even a short code goes when the state tells what the line is about.
	assert.Equal(t, `"GET /?code=[REDACTED]&state=[REDACTED]&session_state=up HTTP/1.1" 200`,
		RedactLogLine(`"GET /?code=c0de&state=nginx-ui-oidc_1&session_state=up HTTP/1.1" 200`))
}

func TestRedactLogLineKeepsOtherCodesAndStates(t *testing.T) {
	for _, line := range []string{
		`"GET /certs?code=404&state=up HTTP/1.1" 200`,
		`"GET /shop?code=SUMMER24&state=CA HTTP/1.1" 200`,
		`"GET /errors?code=ERR_CONNECTION_REFUSED&state=waiting_for_approval HTTP/1.1" 200`,
		`status_code=12345678901234567890 upstream_state=1234567890abcdef1234`,
		`{"status_code":"12345678901234567890","postcode":"abcdefgh12345678ijkl","state":"running"}`,
		`{"state":{"name":"up","since":"2026-12-24T10:00:00Z"},"code":[200,301,302,404,500]}`,
		`{"state":"waiting for 3 more nodes to join"}`,
		`{"response":"accepted by the upstream server","code":"ERR_CONNECTION_REFUSED"}`,
		`"GET /poll?response=200&response_time=0.123 HTTP/1.1" 200`,
	} {
		assert.Equal(t, line, RedactLogLine(line))
	}
	// Next to a login, other names still stay.
	line := `"GET /?code=c0de&state=nginx-ui-oidc_1 HTTP/1.1" status_code=302 upstream_state=ok zipcode=12345`
	assert.Equal(t, `"GET /?code=[REDACTED]&state=[REDACTED] HTTP/1.1" status_code=302 upstream_state=ok zipcode=12345`, RedactLogLine(line))
}

func TestRequestLogCoversLoginReturnAtAnyPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, target := range []string{
		"/?code=" + loginReturnCode + "&state=" + loginReturnState,
		"/nginx-ui/?state=" + loginReturnState + "&code=c0de",
		"/?c%6Fde=" + loginReturnCode + "&st%61te=nginx%2Dui%2Doidc_ZXCVBN",
		"/?code=" + loginReturnCode,
		"/?response=" + loginReturnResponse,
		"/login?next=%2F%3F" + url.QueryEscape("code=c0de&state="+loginReturnState) + "&lang=en",
	} {
		var output bytes.Buffer
		engine := gin.New()
		engine.Use(AccessLogger(&output))
		engine.NoRoute(func(c *gin.Context) { c.Status(http.StatusOK) })
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
		for _, logged := range []string{output.String(), RedactRequestURI(target)} {
			assert.Contains(t, logged, redactedValue)
			for _, value := range []string{"QWERTY", "ZXCVBN", "c0de", "eyJ"} {
				assert.NotContains(t, logged, value, target)
			}
		}
	}
	assert.Equal(t, "/api/certs?code=404&state=up&status_code=12345678901234567890",
		RedactRequestURI("/api/certs?code=404&state=up&status_code=12345678901234567890"))
}

// The login page sends its first requests while its address still holds the
// answer of the provider, which the browser then names as the Referer.
func TestAuditLogCoversLoginReturn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	query := "code=" + loginReturnCode + "&state=" + loginReturnState
	context.Request = httptest.NewRequest(http.MethodGet, "/api/settings/server/name?"+query+"&page=2&next="+url.QueryEscape("/?"+query), nil)
	context.Request.Header.Set("Referer", "https://ui.example.com/nginx-ui/?"+query+"&lang=en")
	logMap := map[string]string{"req_url": context.Request.URL.String()}

	sanitizeAuditLog(newRequestSnapshot(context), logMap)

	for _, field := range []string{"req_url", "req_header"} {
		assert.NotContains(t, logMap[field], "QWERTY", field)
		assert.NotContains(t, logMap[field], "ZXCVBN", field)
	}
	assert.Contains(t, logMap["req_url"], "page=2")
	assert.Contains(t, logMap["req_header"], "https://ui.example.com/nginx-ui/?code=[REDACTED]")
	assert.Contains(t, logMap["req_header"], "lang=en")
}

// Without a sign of a login, hiding too much is the safe side: these are no
// codes, but nothing in the line tells.
func TestRedactLogLineHidesValuesThatLookRandom(t *testing.T) {
	for _, line := range []string{
		`{"code":"SignatureDoesNotMatch"}`,
		`"GET /events?state=2026-12-24T10:00:00Z HTTP/1.1" 200`,
	} {
		assert.Contains(t, RedactLogLine(line), redactedValue)
	}
}
