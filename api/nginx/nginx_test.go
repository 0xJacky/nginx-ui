package nginx

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func postJSON(t *testing.T, handler gin.HandlerFunc, body []byte) []byte {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	handler(c)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	return recorder.Body.Bytes()
}

// TestTokenizeAndBuildNginxConfig saves a config twice the way the block
// editor does: the tokenized config goes to the browser and back unchanged.
func TestTokenizeAndBuildNginxConfig(t *testing.T) {
	const want = `# main site
server {
    listen 80;
    stub_status;
    # app
    location / {
        return 204;
    }
    # end of main site
}`
	content := `server { # main site
    listen 80;
    stub_status;
    location / { # app
        return 204;
    }
} # end of main site
`
	for save := 1; save <= 2; save++ {
		body, err := json.Marshal(gin.H{"content": content})
		require.NoError(t, err)
		tokenized := postJSON(t, TokenizeNginxConfig, body)

		var built struct {
			Content string `json:"content"`
		}
		require.NoError(t, json.Unmarshal(postJSON(t, BuildNginxConfig, tokenized), &built))
		require.Equal(t, want, built.Content, "save %d", save)
		content = built.Content
	}
}

func TestBuildNginxConfigAcceptsTerminatedStatements(t *testing.T) {
	body := []byte(`{"name":"example.com","servers":[{"directives":[{"directive":"listen","params":"80"},` +
		`{"directive":"","params":"gzip on;\ngzip_types text/plain;"},{"directive":"index","params":"a"}]}]}`)

	var built struct {
		Content string `json:"content"`
	}
	require.NoError(t, json.Unmarshal(postJSON(t, BuildNginxConfig, body), &built))
	require.Equal(t, "server {\n    listen 80;\n    gzip on;\n    gzip_types text/plain;\n    index a;\n}", built.Content)
}
