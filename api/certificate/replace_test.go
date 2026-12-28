package certificate

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/certreplace"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type replaceTestEnv struct {
	sitePath string
	content  string
	nextID   uint64
	nextPath string
	user     *model.User
}

func setupReplaceTest(t *testing.T) replaceTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	confDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.PIDPath = filepath.Join(confDir, "nginx.pid")
	settings.NginxSettings.TestConfigCmd = "true"
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
	require.NoError(t, os.WriteFile(settings.NginxSettings.PIDPath, []byte(strconv.Itoa(os.Getpid())), 0o644))

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "replace.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Cert{}, &model.Site{}, &model.Stream{}, &model.Namespace{},
		&model.ConfigBackup{}, &model.User{}, &model.Passkey{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	paths := map[string]*model.Cert{}
	for name, keyType := range map[string]certcrypto.KeyType{"old": certcrypto.EC256, "next": certcrypto.EC384} {
		certPEM, keyPEM, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
			CommonName: "example.com", DNSNames: []string{"example.com"}, KeyType: keyType,
		})
		require.NoError(t, err)
		dir := filepath.Join(confDir, "ssl", name)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		record := &model.Cert{Name: name, SSLCertificatePath: filepath.Join(dir, "fullchain.cer"),
			SSLCertificateKeyPath: filepath.Join(dir, "private.key")}
		require.NoError(t, os.WriteFile(record.SSLCertificatePath, []byte(certPEM), 0o644))
		require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, []byte(keyPEM), 0o600))
		require.NoError(t, db.Create(record).Error)
		paths[name] = record
	}

	for _, dir := range []string{"sites-available", "sites-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	env := replaceTestEnv{
		sitePath: filepath.Join(confDir, "sites-available", "example.com"),
		content: "server { server_name example.com; ssl_certificate " + paths["old"].SSLCertificatePath +
			"; ssl_certificate_key " + paths["old"].SSLCertificateKeyPath + "; }\n",
		nextID:   paths["next"].ID,
		nextPath: paths["next"].SSLCertificatePath,
		user:     &model.User{Name: "admin", Status: true},
	}
	require.NoError(t, os.WriteFile(env.sitePath, []byte(env.content), 0o644))
	require.NoError(t, os.Symlink(env.sitePath, filepath.Join(confDir, "sites-enabled", "example.com")))
	require.NoError(t, db.Create(env.user).Error)
	require.NoError(t, db.Create(&model.Passkey{UserID: env.user.ID, Name: "key"}).Error)
	return env
}

func (env replaceTestEnv) serve(t *testing.T, prepare gin.HandlerFunc, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	InitCertificateRouter(router.Group("/", prepare))
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	request := httptest.NewRequest(method, "/certs/"+strconv.FormatUint(env.nextID, 10)+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestReplaceEndpointsNeedASecureSession(t *testing.T) {
	env := setupReplaceTest(t)
	verified := func(c *gin.Context) {
		c.Set("user", env.user)
		c.Request.Header.Set("X-Secure-Session-ID", internaluser.SetSecureSessionID(env.user.ID))
	}
	list := env.serve(t, verified, http.MethodGet, "/replace_targets", nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.NotContains(t, list.Body.String(), "PRIVATE KEY")
	var preview certreplace.Preview
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &preview))
	require.Len(t, preview.Targets, 1)
	target := preview.Targets[0]
	body := gin.H{"targets": []gin.H{{
		"kind": target.Kind, "name": target.Name, "revision": target.Revision, "pairs": []int{0},
	}}}

	for name, refused := range map[string]struct {
		prepare gin.HandlerFunc
		status  int
	}{
		"without a second factor": {func(c *gin.Context) { c.Set("user", env.user) }, http.StatusUnauthorized},
		"read-only service token": {func(c *gin.Context) {
			c.Set(internalmcp.ServiceTokenPrincipalKey,
				&internalmcp.ServiceTokenPrincipal{Scopes: []string{model.APITokenScopeRead}})
		}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, refused.status, env.serve(t, refused.prepare, http.MethodGet, "/replace_targets", nil).Code)
			assert.Equal(t, refused.status, env.serve(t, refused.prepare, http.MethodPost, "/replace", body).Code)
			content, err := os.ReadFile(env.sitePath)
			require.NoError(t, err)
			assert.Equal(t, env.content, string(content))
		})
	}

	replaced := env.serve(t, verified, http.MethodPost, "/replace", body)
	require.Equal(t, http.StatusOK, replaced.Code, replaced.Body.String())
	assert.Contains(t, replaced.Body.String(), `"apply_state":"applied"`)
	content, err := os.ReadFile(env.sitePath)
	require.NoError(t, err)
	assert.Contains(t, string(content), env.nextPath)

	// The file is no longer the previewed one.
	assert.Equal(t, http.StatusConflict, env.serve(t, verified, http.MethodPost, "/replace", body).Code)
	assert.NotEqual(t, http.StatusOK, env.serve(t, verified, http.MethodPost, "/replace", gin.H{"targets": []gin.H{}}).Code)
}
