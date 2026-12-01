package config

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

// issueConfigServiceToken mints a real api:write service token, which the
// authentication middleware resolves to a token principal and no user.
func issueConfigServiceToken(t *testing.T) map[string]string {
	t.Helper()

	originalCryptoSecret := appsettings.CryptoSettings.Secret
	originalInstanceID := appsettings.NodeSettings.InstanceID
	appsettings.CryptoSettings.Secret = "test-crypto-secret"
	appsettings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		appsettings.CryptoSettings.Secret = originalCryptoSecret
		appsettings.NodeSettings.InstanceID = originalInstanceID
	})

	if err := model.UseDB().AutoMigrate(&model.MCPServiceToken{}); err != nil {
		t.Fatalf("failed to migrate service tokens: %v", err)
	}
	_, token, err := internalmcp.CreateServiceToken("ci", []string{model.APITokenScopeWrite}, nil, 2)
	if err != nil {
		t.Fatalf("failed to create service token: %v", err)
	}
	return map[string]string{"Authorization": "Bearer " + token}
}

func TestServiceTokenEditsConfig(t *testing.T) {
	confDir, _ := setupConfigSecurityTest(t)
	headers := issueConfigServiceToken(t)

	path := filepath.Join(confDir, "app.conf")
	if err := os.WriteFile(path, []byte("server {\n}\n"), 0o644); err != nil {
		t.Fatalf("failed to seed config file: %v", err)
	}

	content := "server {\n    listen 8080;\n}\n"
	recorder := performJSONRequest(t, newConfigMutationRouter(), http.MethodPost, "/config", gin.H{
		"path":    "app.conf",
		"content": content,
	}, headers)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	written, err := os.ReadFile(path)
	if err != nil || string(written) != content {
		t.Fatalf("expected the configuration to be saved, got %q (%v)", written, err)
	}
}

func TestServiceTokenAddsConfig(t *testing.T) {
	confDir, _ := setupConfigSecurityTest(t)
	headers := issueConfigServiceToken(t)

	content := "server {\n}\n"
	recorder := performJSONRequest(t, newConfigMutationRouter(), http.MethodPost, "/configs", gin.H{
		"name":    "app.conf",
		"content": content,
	}, headers)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	path := filepath.Join(confDir, "app.conf")
	written, err := os.ReadFile(path)
	if err != nil || string(written) != content {
		t.Fatalf("expected the configuration to be written, got %q (%v)", written, err)
	}
	q := query.Config
	if _, err := q.Where(q.Filepath.Eq(path)).First(); err != nil {
		t.Fatalf("expected a configuration record: %v", err)
	}
}
