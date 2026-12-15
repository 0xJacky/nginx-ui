package cert_deploy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/api/certificate"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

const (
	apiTestKind = "plugin:api-cdn"
	// altTestKind is a second served kind a modify may switch to.
	altTestKind = "plugin:api-cdn-alt"
	// multiSecretTestKind has two secret fields, so a test can keep one
	// stored while typing the other.
	multiSecretTestKind = "plugin:api-cdn-multi"
)

// apiSource serves the API test kinds, can replace them while a test
// simulates a plugin update, and remembers the pushes.
type apiSource struct {
	mu                 sync.Mutex
	kinds              []deploy.TargetKind
	validated          int
	pushes             []bool
	lastConfig         map[string]string
	lastCert           *deploy.CertificateContext
	lastValidateLocale string
	lastPushLocale     string
}

// defaultAPITestKinds is the form the API tests start from.
func defaultAPITestKinds() []deploy.TargetKind {
	return []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "cdn_domain", DisplayName: "CDN domain"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
		{Kind: altTestKind, Name: "API CDN Alt", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
		{Kind: multiSecretTestKind, Name: "API CDN Multi", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "api_token", DisplayName: "API token", Secret: true},
			{Key: "api_secret", DisplayName: "API secret", Secret: true},
		}},
	}
}

func (s *apiSource) Kinds() []deploy.TargetKind {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := s.kinds
	if kinds == nil {
		kinds = defaultAPITestKinds()
	}
	return append([]deploy.TargetKind(nil), kinds...)
}

// setKinds overrides the offered kinds, nil restores the default form.
func (s *apiSource) setKinds(kinds []deploy.TargetKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kinds = kinds
}

func (s *apiSource) Validate(ctx context.Context, _ string, config map[string]string, cert *deploy.CertificateContext) error {
	s.mu.Lock()
	s.validated++
	s.lastCert = cert
	s.lastValidateLocale = deploy.LocaleFromContext(ctx)
	s.mu.Unlock()
	if config["zone_id"] == "missing" {
		return cosy.WrapErrorWithParams(plugin.ErrDeployConfigInvalid, "zone_id", "no such zone")
	}
	if domain := config["cdn_domain"]; domain != "" && cert != nil && !slices.Contains(cert.Domains, domain) {
		return cosy.WrapErrorWithParams(plugin.ErrDeployConfigInvalid, "cdn_domain",
			"the certificate does not cover it")
	}
	return nil
}

func (s *apiSource) Push(ctx context.Context, _ string, config map[string]string, cert deploy.Certificate, dryRun bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushes = append(s.pushes, dryRun)
	s.lastPushLocale = deploy.LocaleFromContext(ctx)
	s.lastConfig = make(map[string]string, len(config))
	for key, value := range config {
		s.lastConfig[key] = value
	}
	if config["zone_id"] == "down" {
		return "", errors.New("cdn is down")
	}
	if dryRun {
		return "would push " + cert.Name, nil
	}
	return "pushed " + cert.Name, nil
}

func (s *apiSource) validations() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.validated
}

func (s *apiSource) pushedConfig() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastConfig
}

func (s *apiSource) pushCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pushes)
}

func (s *apiSource) lastCertificate() *deploy.CertificateContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastCert
}

func (s *apiSource) validateLocale() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastValidateLocale
}

func (s *apiSource) pushLocale() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPushLocale
}

var registerAPISource = sync.OnceValue(func() *apiSource {
	source := &apiSource{}
	deploy.RegisterSource(source)
	return source
})

func setupDB(t *testing.T) {
	t.Helper()
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	cosyModel.ClearCollection()
	cosy.RegisterModels(model.User{}, model.Passkey{}, model.Cert{}, model.CertDeployTarget{}, model.CertDeployment{})
	db := cosy.InitDB(sqlite.Open(filepath.Join(t.TempDir(), "cert-deploy.db")))
	model.Use(db)
	t.Cleanup(func() {
		// Release the handles before the temporary directory is removed:
		// Windows cannot unlink a database file the pool still has open.
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.Use(nil)
	})
	query.SetDefault(db)
}

// createCert stores a certificate whose files nginx could serve.
func createCert(t *testing.T, name string) *model.Cert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	dir := t.TempDir()
	certPath := filepath.Join(dir, "fullchain.cer")
	keyPath := filepath.Join(dir, "private.key")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))

	certModel := &model.Cert{Name: name, SSLCertificatePath: certPath, SSLCertificateKeyPath: keyPath}
	require.NoError(t, query.Cert.Create(certModel))
	return certModel
}

func newRouter(serviceToken *internalmcp.ServiceTokenPrincipal, user *model.User) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if serviceToken != nil {
			c.Set(internalmcp.ServiceTokenPrincipalKey, serviceToken)
		}
		if user != nil {
			c.Set("user", user)
		}
		c.Next()
	})
	g := router.Group("/")
	// Registered next to the certificate routes, as in the real router, so
	// a conflicting path panics here.
	certificate.InitCertificateRouter(g)
	InitRouter(g)
	return router
}

func request(router http.Handler, method, path, body, session string) *httptest.ResponseRecorder {
	return requestWithLocale(router, method, path, body, session, "")
}

func requestWithLocale(router http.Handler, method, path, body, session, locale string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("X-Secure-Session-ID", session)
	}
	if locale != "" {
		req.Header.Set("X-Locale", locale)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

// storedTarget reads one target back through the model, bypassing the API.
func storedTarget(t *testing.T, id uint64) *model.CertDeployTarget {
	t.Helper()
	target, err := query.CertDeployTarget.Where(query.CertDeployTarget.ID.Eq(id)).First()
	require.NoError(t, err)
	return target
}

// recordedSecretKeys returns the keys the target records as secret, and
// whether a save recorded any keys at all.
func recordedSecretKeys(t *testing.T, id uint64) ([]string, bool) {
	t.Helper()
	return deploy.DecodeConfigSecretKeys(storedTarget(t, id).ConfigSecretKeys)
}

// readTarget returns the configuration a read answers.
func readTarget(t *testing.T, router http.Handler, path string) map[string]string {
	t.Helper()
	recorder := request(router, http.MethodGet, path, "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var target model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &target))
	return target.Config
}

func makeAdmin(t *testing.T, id uint64) (*model.User, string) {
	t.Helper()
	admin := &model.User{Model: model.Model{ID: id}, Name: "admin", Status: true, OTPSecret: []byte("enabled")}
	require.NoError(t, model.UseDB().Create(admin).Error)
	return admin, internaluser.SetSecureSessionID(admin.ID)
}

func TestTargetsAreValidatedAndStoredEncrypted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")

	admin, session := makeAdmin(t, 201)
	router := newRouter(nil, admin)

	recorder := request(router, http.MethodGet, "/cert_deploy_targets/kinds", "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), apiTestKind)

	// A required field left empty is rejected before the plugin is asked.
	before := source.validations()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"api_token":"t"},"enabled":true}`, session)
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), `"code":55218`)
	require.NotContains(t, recorder.Body.String(), "it is required")
	require.Equal(t, before, source.validations())

	// The plugin rejects a value.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"missing"},"enabled":true}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55204`)

	// A kind nobody serves and a certificate that does not exist are refused.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"plugin:gone","config":{"zone_id":"z"},"enabled":true}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55203`)
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":999,"enabled":true}`, session)
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	count, err := query.CertDeployTarget.Count()
	require.NoError(t, err)
	require.Zero(t, count)

	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"stored-token"},"cert_id":`+
			strconv.FormatUint(certModel.ID, 10)+`,"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "stored-token", "a read never returns a stored credential")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	require.True(t, created.Enabled)

	var raw string
	require.NoError(t, model.UseDB().Raw("SELECT config FROM cert_deploy_targets WHERE id = ?", created.ID).Scan(&raw).Error)
	require.NotContains(t, raw, "stored-token", "the configuration is encrypted at rest")

	keys, recorded := recordedSecretKeys(t, created.ID)
	require.True(t, recorded)
	require.Equal(t, []string{"api_token"}, keys, "a create records the declared secret keys")

	// Toggling the switch is not validated again; a disabled target stays so.
	validated := source.validations()
	path := "/cert_deploy_targets/" + strconv.FormatUint(created.ID, 10)
	recorder = request(router, http.MethodPost, path, `{"enabled":false}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, validated, source.validations())
	stored := storedTarget(t, created.ID)
	require.False(t, stored.Enabled)
	require.Equal(t, "stored-token", stored.Config["api_token"])
	require.Equal(t, `["api_token"]`, stored.ConfigSecretKeys, "an enabled-only change keeps the metadata")

	// Changes need a secure session.
	recorder = request(router, http.MethodPost, path, `{"enabled":true}`, "")
	require.NotEqual(t, http.StatusOK, recorder.Code)

	// An MCP service token reads targets without their values.
	tokenRouter := newRouter(&internalmcp.ServiceTokenPrincipal{PublicID: "t", Scopes: []string{"read"}}, nil)
	for _, readPath := range []string{"/cert_deploy_targets", path} {
		recorder = request(tokenRouter, http.MethodGet, readPath, "", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "stored-token")
		require.NotContains(t, recorder.Body.String(), `"config"`)
	}
}

func TestDeployEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")
	certID := strconv.FormatUint(certModel.ID, 10)

	up := &model.CertDeployTarget{Name: "up", Kind: apiTestKind, Config: map[string]string{"zone_id": "z"}, Enabled: true}
	down := &model.CertDeployTarget{Name: "down", Kind: apiTestKind, Config: map[string]string{"zone_id": "down"}, CertID: certModel.ID, Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(up, down))

	admin, session := makeAdmin(t, 202)
	router := newRouter(nil, admin)

	// Pushing needs a secure session.
	recorder := request(router, http.MethodPost, "/certs/"+certID+"/deploy", "", "")
	require.NotEqual(t, http.StatusOK, recorder.Code)

	recorder = request(router, http.MethodPost, "/certs/"+certID+"/deploy", "", session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var results struct {
		Data []deploy.Result `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &results))
	require.Len(t, results.Data, 2)
	assert.Equal(t, model.CertDeploymentOK, results.Data[0].Status)
	assert.Equal(t, "pushed example.com", results.Data[0].Message)
	assert.Equal(t, model.CertDeploymentFailed, results.Data[1].Status)
	assert.Contains(t, results.Data[1].Message, "cdn is down")

	recorder = request(router, http.MethodGet, "/certs/"+certID+"/deploy_targets", "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var targets struct {
		Data []certificateTarget `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &targets))
	require.Len(t, targets.Data, 2)
	assert.Equal(t, "API CDN", targets.Data[0].KindName)
	require.NotNil(t, targets.Data[1].Last)
	assert.Equal(t, model.CertDeploymentFailed, targets.Data[1].Last.Status)
	assert.NotContains(t, recorder.Body.String(), `"config"`)

	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(up.ID, 10)+"/deploy", "", session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	recorder = request(router, http.MethodGet, "/cert_deploy_targets/"+strconv.FormatUint(up.ID, 10)+"/deployments", "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var deployments struct {
		Data []model.CertDeployment `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &deployments))
	require.Len(t, deployments.Data, 2)

	// A dry run tests a configuration and records nothing.
	pushes := source.pushCount()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "would push example.com")
	require.Equal(t, pushes+1, source.pushCount())
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{}}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55218`)
	count, err := query.CertDeployment.Count()
	require.NoError(t, err)
	require.Equal(t, int64(3), count)
}

func TestTargetCredentialsAreRedacted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	admin, session := makeAdmin(t, 203)
	router := newRouter(nil, admin)

	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"stored-token"},"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.Contains(t, recorder.Body.String(), `"zone_id":"z"`)

	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	require.Equal(t, settings.RedactedSensitiveValue, created.Config["api_token"])
	path := "/cert_deploy_targets/" + strconv.FormatUint(created.ID, 10)

	for _, readPath := range []string{"/cert_deploy_targets", path} {
		recorder = request(router, http.MethodGet, readPath, "", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
		require.NotContains(t, recorder.Body.String(), "stored-token")
		require.Contains(t, recorder.Body.String(), `"zone_id":"z"`)
	}

	// The placeholder of a redacted read keeps the stored credential when it
	// is echoed back with every other value unchanged.
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	stored := storedTarget(t, created.ID)
	require.Equal(t, "stored-token", stored.Config["api_token"])
	keys, recorded := deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	require.Equal(t, []string{"api_token"}, keys)

	// Changing a non-secret value while echoing the placeholder keeps the
	// stored credential, and the changed value is written.
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"changed","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	require.Contains(t, recorder.Body.String(), `"zone_id":"changed"`)
	stored = storedTarget(t, created.ID)
	require.Equal(t, "changed", stored.Config["zone_id"])
	require.Equal(t, "stored-token", stored.Config["api_token"])

	// A create has no stored value the placeholder could stand for.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"second","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"},"enabled":true}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55215`)
	require.Contains(t, recorder.Body.String(), "redaction placeholder")
	count, err := query.CertDeployTarget.Count()
	require.NoError(t, err)
	require.Equal(t, int64(1), count)

	// A stored kind the sources no longer offer, a key the current schema no
	// longer declares and a row saved before the metadata existed all fail
	// closed.
	gone := &model.CertDeployTarget{Name: "gone", Kind: "plugin:gone", Config: map[string]string{"api_secret": "gone-secret", "empty": ""}}
	legacy := &model.CertDeployTarget{Name: "legacy", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "legacy-token", "old_field": "old-secret",
	}}
	require.NoError(t, query.CertDeployTarget.Create(gone, legacy))

	recorder = request(router, http.MethodGet, "/cert_deploy_targets/"+strconv.FormatUint(gone.ID, 10), "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "gone-secret")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	require.Contains(t, recorder.Body.String(), `"empty":""`)

	recorder = request(router, http.MethodGet, "/cert_deploy_targets/"+strconv.FormatUint(legacy.ID, 10), "", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "legacy-token")
	require.NotContains(t, recorder.Body.String(), "old-secret")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	// A row saved before metadata existed hides every value, non-secret ones
	// included, until a save records the keys.
	require.Contains(t, recorder.Body.String(), `"zone_id":"`+settings.RedactedSensitiveValue+`"`)
}

// TestDryRunResolvesStoredTargetSecrets covers the dry run of a redacted form.
func TestDryRunResolvesStoredTargetSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")
	certID := strconv.FormatUint(certModel.ID, 10)

	target := &model.CertDeployTarget{Name: "with-token", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(target))
	targetID := strconv.FormatUint(target.ID, 10)

	admin, session := makeAdmin(t, 204)
	router := newRouter(nil, admin)

	// A saved target plus an echoed placeholder resolves to the stored values.
	pushes := source.pushCount()
	recorder := request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","target_id":`+targetID+`,"config":{"zone_id":"z","api_token":"`+
			settings.RedactedSensitiveValue+`"},"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "would push example.com")
	require.Equal(t, pushes+1, source.pushCount())
	require.Equal(t, "stored-token", source.pushedConfig()["api_token"])

	// A saved target without a form value uses the stored configuration.
	pushes = source.pushCount()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","target_id":`+targetID+`,"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, pushes+1, source.pushCount())
	require.Equal(t, "stored-token", source.pushedConfig()["api_token"])

	// Without a saved target a placeholder is refused.
	pushes = source.pushCount()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55215`)
	require.Contains(t, recorder.Body.String(), "redaction placeholder")
	require.Equal(t, pushes, source.pushCount())

	// A changed non-secret value follows the stored credential; the dry run
	// sends both to the plugin.
	pushes = source.pushCount()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","target_id":`+targetID+`,"config":{"zone_id":"changed","api_token":"`+
			settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, pushes+1, source.pushCount())
	require.Equal(t, "stored-token", source.pushedConfig()["api_token"])
	require.Equal(t, "changed", source.pushedConfig()["zone_id"])

	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"plugin:other","target_id":`+targetID+`,"config":{"zone_id":"z","api_token":"`+
			settings.RedactedSensitiveValue+`"}}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55217`)
	require.Equal(t, pushes+1, source.pushCount())

	// A saved target without a form value must keep its kind.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"plugin:other","target_id":`+targetID+`}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55217`)
	require.Equal(t, pushes+1, source.pushCount())
}

// TestTargetUpdateReusesStoredSecrets covers the update policy: a masked
// stored credential follows a changed non-secret value when the editor left
// its placeholder, a typed value replaces it only when the editor typed one,
// and both paths reject invalid submissions without echoing any value.
func TestTargetUpdateReusesStoredSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")
	certID := strconv.FormatUint(certModel.ID, 10)

	target := &model.CertDeployTarget{Name: "multi", Kind: multiSecretTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token", "api_secret": "stored-secret",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_secret", "api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(target))
	path := "/cert_deploy_targets/" + strconv.FormatUint(target.ID, 10)

	admin, session := makeAdmin(t, 210)
	router := newRouter(nil, admin)

	// A changed non-secret value with one placeholder keeps the stored secret
	// and a typed value replaces the other secret.
	recorder := request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z2","api_token":"`+settings.RedactedSensitiveValue+`","api_secret":"new-secret"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.NotContains(t, recorder.Body.String(), "stored-secret")
	require.NotContains(t, recorder.Body.String(), "new-secret")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	require.Contains(t, recorder.Body.String(), `"zone_id":"z2"`)
	stored := storedTarget(t, target.ID)
	require.Equal(t, map[string]string{
		"zone_id": "z2", "api_token": "stored-token", "api_secret": "new-secret",
	}, stored.Config)
	keys, recorded := deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	require.Equal(t, []string{"api_secret", "api_token"}, keys)

	// The same resolution applies to the dry run, which records nothing.
	pushes := source.pushCount()
	deployments, err := query.CertDeployment.Count()
	require.NoError(t, err)
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+multiSecretTestKind+`","target_id":`+strconv.FormatUint(target.ID, 10)+`,"config":{"zone_id":"z3","api_token":"`+
			settings.RedactedSensitiveValue+`","api_secret":"typed-secret"},"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, pushes+1, source.pushCount())
	require.Equal(t, map[string]string{
		"zone_id": "z3", "api_token": "stored-token", "api_secret": "typed-secret",
	}, source.pushedConfig())
	afterDeployments, err := query.CertDeployment.Count()
	require.NoError(t, err)
	require.Equal(t, deployments, afterDeployments, "a dry run records nothing")

	// A placeholder on a readable non-secret field is rejected without echoing
	// any submitted or stored value.
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"`+settings.RedactedSensitiveValue+`","api_token":"typed-token","api_secret":"typed-secret"}}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55215`)
	require.NotContains(t, recorder.Body.String(), "typed-token")
	require.NotContains(t, recorder.Body.String(), "typed-secret")
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.NotContains(t, recorder.Body.String(), "stored-secret")
	require.Equal(t, "z2", storedTarget(t, target.ID).Config["zone_id"])

	// A key the kind does not declare is rejected without comparing the
	// submitted guess with the stored value.
	legacy := &model.CertDeployTarget{Name: "legacy", Kind: multiSecretTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token", "api_secret": "stored-secret", "legacy_secret": "old-value",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_secret", "api_token", "legacy_secret"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(legacy))
	for _, guess := range []string{"old-value", "wrong-value"} {
		recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(legacy.ID, 10),
			`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`","api_secret":"`+
				settings.RedactedSensitiveValue+`","legacy_secret":"`+guess+`"}}`, session)
		require.Contains(t, recorder.Body.String(), `"code":55216`)
		require.NotContains(t, recorder.Body.String(), guess)
	}

	// An editor posts the whole redacted read back. A placeholder the read
	// returned for a key the kind does not declare is a legacy echo, so it
	// keeps the stored value and does not block the save.
	readBack := readTarget(t, router, "/cert_deploy_targets/"+strconv.FormatUint(legacy.ID, 10))
	require.Equal(t, settings.RedactedSensitiveValue, readBack["legacy_secret"])
	body, err := json.Marshal(map[string]any{"config": readBack})
	require.NoError(t, err)
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(legacy.ID, 10), string(body), session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "old-value")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	stored = storedTarget(t, legacy.ID)
	require.Equal(t, map[string]string{
		"zone_id": "z", "api_token": "stored-token", "api_secret": "stored-secret", "legacy_secret": "old-value",
	}, stored.Config)
	keys, _ = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.Equal(t, []string{"api_secret", "api_token", "legacy_secret"}, keys)
}

// TestTargetUpdateAppliesFieldPresence covers edits of stored target
// configurations: the form may add or clear declared non-secret fields and
// omit a stored secret only when it is empty, but it may not omit a masked
// non-empty stored value with or without a placeholder.
func TestTargetUpdateAppliesFieldPresence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")
	certID := strconv.FormatUint(certModel.ID, 10)

	// The stored configuration omits the optional cdn_domain field.
	target := &model.CertDeployTarget{Name: "optional", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(target))
	path := "/cert_deploy_targets/" + strconv.FormatUint(target.ID, 10)

	admin, session := makeAdmin(t, 211)
	router := newRouter(nil, admin)

	// The form adds the optional field while the secret stays a placeholder;
	// the stored credential is unchanged.
	recorder := request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","cdn_domain":"cdn.example.com","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "stored-token")
	require.Contains(t, recorder.Body.String(), `"cdn_domain":"cdn.example.com"`)
	stored := storedTarget(t, target.ID)
	require.Equal(t, map[string]string{
		"zone_id": "z", "cdn_domain": "cdn.example.com", "api_token": "stored-token",
	}, stored.Config)

	// The dry run resolves the same submission and records nothing.
	pushes := source.pushCount()
	deployments, err := query.CertDeployment.Count()
	require.NoError(t, err)
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","target_id":`+strconv.FormatUint(target.ID, 10)+`,"config":{"zone_id":"z","cdn_domain":"example.com","api_token":"`+
			settings.RedactedSensitiveValue+`"},"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, pushes+1, source.pushCount())
	require.Equal(t, map[string]string{
		"zone_id": "z", "cdn_domain": "example.com", "api_token": "stored-token",
	}, source.pushedConfig())
	afterDeployments, err := query.CertDeployment.Count()
	require.NoError(t, err)
	require.Equal(t, deployments, afterDeployments, "a dry run records nothing")

	// Clearing the optional non-secret field drops it while the placeholder
	// still keeps the stored credential.
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, target.ID)
	require.Equal(t, map[string]string{"zone_id": "z", "api_token": "stored-token"}, stored.Config)

	// A same-kind patch that omits the masked stored secret without a
	// placeholder is refused instead of deleting the credential.
	recorder = request(router, http.MethodPost, path, `{"config":{"zone_id":"changed"}}`, session)
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), `"code":55214`)
	require.Contains(t, recorder.Body.String(), "holds a stored value")
	require.NotContains(t, recorder.Body.String(), "stored-token")
	stored = storedTarget(t, target.ID)
	require.Equal(t, map[string]string{"zone_id": "z", "api_token": "stored-token"}, stored.Config)

	// The dry run applies the same presence check and pushes nothing.
	pushes = source.pushCount()
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","target_id":`+strconv.FormatUint(target.ID, 10)+`,"config":{"zone_id":"changed"},"cert_id":`+certID+`}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55214`)
	require.Equal(t, pushes, source.pushCount(), "a refused dry run does not push")

	// A submission that omits a stored secret instead of echoing its
	// placeholder is refused, and the stored credential stays.
	multi := &model.CertDeployTarget{Name: "multi", Kind: multiSecretTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token", "api_secret": "stored-secret",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_secret", "api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(multi))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(multi.ID, 10),
		`{"config":{"zone_id":"z2","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), `"code":55214`)
	require.NotContains(t, recorder.Body.String(), "stored-secret")
	storedMulti := storedTarget(t, multi.ID)
	require.Equal(t, "stored-secret", storedMulti.Config["api_secret"])
	require.Equal(t, "z", storedMulti.Config["zone_id"])

	// A stored secret the saved form left empty holds no credential to keep,
	// so the form may omit it while another secret stays a placeholder.
	emptySecret := &model.CertDeployTarget{Name: "empty-secret", Kind: multiSecretTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "", "api_secret": "stored-secret",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_secret"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(emptySecret))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(emptySecret.ID, 10),
		`{"config":{"zone_id":"z2","api_secret":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	storedEmpty := storedTarget(t, emptySecret.ID)
	require.Equal(t, map[string]string{"zone_id": "z2", "api_secret": "stored-secret"}, storedEmpty.Config)
	require.NotContains(t, storedEmpty.Config, "api_token")

	// A target saved without any configuration accepts a first same-kind save
	// without a placeholder; a nil stored map must not panic the restore.
	noConfig := &model.CertDeployTarget{Name: "no-config", Kind: apiTestKind, Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(noConfig))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(noConfig.ID, 10),
		`{"config":{"zone_id":"z","api_token":"new-token"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	storedNoConfig := storedTarget(t, noConfig.ID)
	require.Equal(t, map[string]string{"zone_id": "z", "api_token": "new-token"}, storedNoConfig.Config)
}

// TestTargetExplicitClearDeletesKeyAndMetadata covers the explicit clear the
// editor sends as a key present with an empty string, distinct from an
// untouched echo that keeps the placeholder.
func TestTargetExplicitClearDeletesKeyAndMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	target := &model.CertDeployTarget{Name: "clear", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(target))
	path := "/cert_deploy_targets/" + strconv.FormatUint(target.ID, 10)

	admin, session := makeAdmin(t, 212)
	router := newRouter(nil, admin)

	// The key present with an empty string clears the stored credential.
	recorder := request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":""}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored := storedTarget(t, target.ID)
	require.NotContains(t, stored.Config, "api_token")
	require.Equal(t, "z", stored.Config["zone_id"])
	keys, recorded := deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	require.Empty(t, keys)

	// A clear beside an echoed placeholder keeps the other credential.
	multi := &model.CertDeployTarget{Name: "clear-pair", Kind: multiSecretTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token", "api_secret": "stored-secret",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_secret", "api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(multi))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(multi.ID, 10),
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`","api_secret":""}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	storedMulti := storedTarget(t, multi.ID)
	require.Equal(t, "stored-token", storedMulti.Config["api_token"])
	require.NotContains(t, storedMulti.Config, "api_secret")
	keys, _ = deploy.DecodeConfigSecretKeys(storedMulti.ConfigSecretKeys)
	require.Equal(t, []string{"api_token"}, keys)
}

// TestKindChangeRequiresNewValues covers a modify that switches the kind
// without the values of the new kind: the stored configuration must not be
// checked against, or carried over to, the new kind.
func TestKindChangeRequiresNewValues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	admin, session := makeAdmin(t, 206)
	router := newRouter(nil, admin)

	const storedToken = "stored-credential"
	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"`+storedToken+`"},"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), storedToken)
	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	path := "/cert_deploy_targets/" + strconv.FormatUint(created.ID, 10)

	// A kind change alone or with a null configuration would hand the stored
	// values to the new kind and keep them, so both are refused.
	for _, body := range []string{
		`{"kind":"` + altTestKind + `"}`,
		`{"kind":"` + altTestKind + `","config":null}`,
	} {
		recorder = request(router, http.MethodPost, path, body, session)
		require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.Contains(t, recorder.Body.String(), `"code":55217`)
		require.NotContains(t, recorder.Body.String(), storedToken)
		stored := storedTarget(t, created.ID)
		require.Equal(t, apiTestKind, stored.Kind)
		require.Equal(t, map[string]string{"zone_id": "z", "api_token": storedToken}, stored.Config)
	}

	// With every value of the new kind the switch is stored.
	const newToken = "replacement-credential"
	recorder = request(router, http.MethodPost, path,
		`{"kind":"`+altTestKind+`","config":{"zone_id":"z2","api_token":"`+newToken+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), newToken)
	require.Contains(t, recorder.Body.String(), `"kind":"`+altTestKind+`"`)
	stored := storedTarget(t, created.ID)
	require.Equal(t, altTestKind, stored.Kind)
	require.Equal(t, map[string]string{"zone_id": "z2", "api_token": newToken}, stored.Config)
	keys, recorded := deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	require.Equal(t, []string{"api_token"}, keys)

	// An explicit clear in a kind change deletes the key instead of storing an
	// empty value, while a non-empty value beside it is still saved.
	recorder = request(router, http.MethodPost, path,
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z3","api_token":""}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	require.Equal(t, apiTestKind, stored.Kind)
	require.Equal(t, map[string]string{"zone_id": "z3"}, stored.Config)
	keys, recorded = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	require.Empty(t, keys)
}

// TestTargetSecretMetadataSurvivesFormChanges covers a plugin update that
// changes the target form: recorded classifications are kept, so a field that
// stopped being secret cannot expose its stored value, and an unrelated form
// change does not force every value to be entered again.
func TestTargetSecretMetadataSurvivesFormChanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	source.setKinds(nil)
	t.Cleanup(func() { source.setKinds(nil) })
	setupDB(t)

	admin, session := makeAdmin(t, 207)
	router := newRouter(nil, admin)

	baseKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "cdn_domain", DisplayName: "CDN domain"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
			{Key: "cdn_region", DisplayName: "CDN region"},
		}},
	}
	source.setKinds(baseKinds)

	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"cdn.example.com","api_token":"stored-token","cdn_region":""},"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	path := "/cert_deploy_targets/" + strconv.FormatUint(created.ID, 10)

	stored := storedTarget(t, created.ID)
	keys, recorded := deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	require.True(t, recorded)
	assert.Equal(t, []string{"api_token"}, keys, "a create records the form of the saved values")

	// While the form is unchanged, only the declared secret is hidden.
	got := readTarget(t, router, path)
	assert.Equal(t, "z", got["zone_id"])
	assert.Equal(t, "cdn.example.com", got["cdn_domain"])
	assert.Equal(t, settings.RedactedSensitiveValue, got["api_token"])
	assert.Equal(t, "", got["cdn_region"])

	// A plugin update that adds a field keeps the recorded classification;
	// the new key has no stored value and an untouched save needs no re-entry.
	addedKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "cdn_domain", DisplayName: "CDN domain"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
			{Key: "cdn_region", DisplayName: "CDN region"},
			{Key: "cdn_zone_group", DisplayName: "CDN zone group"},
		}},
	}
	source.setKinds(addedKinds)
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","cdn_domain":"cdn.example.com","api_token":"`+settings.RedactedSensitiveValue+`","cdn_region":""}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	assert.Equal(t, "stored-token", stored.Config["api_token"], "an added field forces no re-entry")

	// A plugin update that removes a field drops its stored key when the form
	// leaves it out, without a re-entry.
	removedKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
	}
	source.setKinds(removedKinds)
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	assert.NotContains(t, stored.Config, "cdn_domain")
	assert.NotContains(t, stored.Config, "cdn_region")
	assert.Equal(t, "stored-token", stored.Config["api_token"])

	// A retyped field keeps its classification; the type plays no part.
	retypedKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "api_token", DisplayName: "API token", Type: "textarea", Secret: true},
		}},
	}
	source.setKinds(retypedKinds)
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	assert.Equal(t, "stored-token", stored.Config["api_token"])

	// A field that stops being declared secret stays masked: the key is in
	// the recorded secret set, so a read keeps the placeholder and an echo
	// keeps both the plaintext and the secret marking.
	reclassifiedKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true},
			{Key: "api_token", DisplayName: "API token"},
		}},
	}
	source.setKinds(reclassifiedKinds)
	got = readTarget(t, router, path)
	assert.Equal(t, settings.RedactedSensitiveValue, got["api_token"],
		"a formerly secret value must not become readable")
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	assert.Equal(t, "stored-token", stored.Config["api_token"])
	keys, _ = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	assert.Equal(t, []string{"api_token"}, keys, "an echoed placeholder keeps the secret marking")

	// Only a typed replacement drops the marking and becomes visible.
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"z","api_token":"replacement"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	assert.Equal(t, "replacement", stored.Config["api_token"])
	keys, _ = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	assert.Empty(t, keys)
	got = readTarget(t, router, path)
	assert.Equal(t, "replacement", got["api_token"])

	// A non-secret field that becomes secret masks immediately; an echo
	// records it secret.
	newSecretKinds := []deploy.TargetKind{
		{Kind: apiTestKind, Name: "API CDN", PluginID: "io.github.example.cdn", Fields: []deploy.KindField{
			{Key: "zone_id", DisplayName: "Zone ID", Required: true, Secret: true},
			{Key: "api_token", DisplayName: "API token"},
		}},
	}
	source.setKinds(newSecretKinds)
	got = readTarget(t, router, path)
	assert.Equal(t, settings.RedactedSensitiveValue, got["zone_id"])
	recorder = request(router, http.MethodPost, path,
		`{"config":{"zone_id":"`+settings.RedactedSensitiveValue+`","api_token":"replacement"}}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, created.ID)
	keys, _ = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	assert.Equal(t, []string{"zone_id"}, keys)

	// A row saved before the metadata existed hides every value; a full
	// placeholder echo saves without re-entry and records the keys
	// conservatively.
	legacy := &model.CertDeployTarget{Name: "legacy", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "legacy-zone", "cdn_domain": "legacy.example.com", "api_token": "legacy-token", "cdn_region": "",
	}}
	require.NoError(t, query.CertDeployTarget.Create(legacy))
	legacyPath := "/cert_deploy_targets/" + strconv.FormatUint(legacy.ID, 10)
	got = readTarget(t, router, legacyPath)
	assert.Equal(t, settings.RedactedSensitiveValue, got["zone_id"])
	assert.Equal(t, settings.RedactedSensitiveValue, got["cdn_domain"])
	assert.Equal(t, settings.RedactedSensitiveValue, got["api_token"])
	assert.Equal(t, "", got["cdn_region"])

	body, err := json.Marshal(map[string]any{"config": got})
	require.NoError(t, err)
	recorder = request(router, http.MethodPost, legacyPath, string(body), session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "legacy-token")
	require.Contains(t, recorder.Body.String(), settings.RedactedSensitiveValue)
	stored = storedTarget(t, legacy.ID)
	assert.Empty(t, got["cdn_region"])
	assert.Equal(t, "legacy-token", stored.Config["api_token"])
	keys, recorded = deploy.DecodeConfigSecretKeys(stored.ConfigSecretKeys)
	assert.True(t, recorded)
	assert.Equal(t, []string{"api_token", "cdn_domain", "zone_id"}, keys,
		"the first save records every echoed value conservatively")

	// A target whose kind became unavailable masks every value and keeps the
	// metadata; only the values of a served kind can be saved again.
	unserved := &model.CertDeployTarget{Name: "unserved", Kind: "plugin:gone", Config: map[string]string{
		"zone_id": "z", "api_token": "gone-token",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(unserved))
	unservedPath := "/cert_deploy_targets/" + strconv.FormatUint(unserved.ID, 10)
	got = readTarget(t, router, unservedPath)
	assert.Equal(t, settings.RedactedSensitiveValue, got["zone_id"])
	assert.Equal(t, settings.RedactedSensitiveValue, got["api_token"])

	recorder = request(router, http.MethodPost, unservedPath, `{"enabled":false}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, unserved.ID)
	assert.Equal(t, `["api_token"]`, stored.ConfigSecretKeys, "an enabled-only change keeps the metadata")
	assert.Equal(t, "gone-token", stored.Config["api_token"])

	recorder = request(router, http.MethodPost, unservedPath,
		`{"config":{"zone_id":"`+settings.RedactedSensitiveValue+`","api_token":"`+settings.RedactedSensitiveValue+`"}}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55203`)
	stored = storedTarget(t, unserved.ID)
	assert.Equal(t, "gone-token", stored.Config["api_token"])
}

func TestTargetCreateRecordsSecretKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	admin, session := makeAdmin(t, 208)
	router := newRouter(nil, admin)

	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"secret","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"stored-token"},"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	keys, recorded := recordedSecretKeys(t, created.ID)
	require.True(t, recorded)
	require.Equal(t, []string{"api_token"}, keys)

	// A create without a configuration records that no value is secret.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"empty","kind":"`+apiTestKind+`","enabled":true}`, session)
	require.NotEqual(t, http.StatusOK, recorder.Code, "a required field is still missing")
}

func TestConfigSecretKeysNeverExposed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	admin, session := makeAdmin(t, 209)
	router := newRouter(nil, admin)

	// A forged metadata field in the payload is ignored because the column is
	// not bindable.
	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"stored-token"},"config_secret_keys":"[\"zone_id\"]","enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var created model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &created))
	path := "/cert_deploy_targets/" + strconv.FormatUint(created.ID, 10)
	keys, recorded := recordedSecretKeys(t, created.ID)
	require.True(t, recorded)
	require.Equal(t, []string{"api_token"}, keys, "the metadata is derived from the kind, not the payload")

	for _, readPath := range []string{"/cert_deploy_targets", path} {
		recorder = request(router, http.MethodGet, readPath, "", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "config_secret_keys")
	}
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn2","kind":"`+apiTestKind+`","config":{"zone_id":"z","api_token":"stored-token"},"enabled":true}`, session)
	require.NotContains(t, recorder.Body.String(), "config_secret_keys")

	// A modify that forges the metadata cannot change it either.
	recorder = request(router, http.MethodPost, path,
		`{"config_secret_keys":"[\"zone_id\"]","enabled":false}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored := storedTarget(t, created.ID)
	require.Equal(t, `["api_token"]`, stored.ConfigSecretKeys)
	require.False(t, stored.Enabled)
}

func TestEnabledOnlyUpdatePreservesSecretKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerAPISource()
	setupDB(t)

	target := &model.CertDeployTarget{Name: "keep", Kind: apiTestKind, Config: map[string]string{
		"zone_id": "z", "api_token": "stored-token",
	}, ConfigSecretKeys: deploy.EncodeConfigSecretKeys([]string{"api_token"}), Enabled: true}
	require.NoError(t, query.CertDeployTarget.Create(target))
	path := "/cert_deploy_targets/" + strconv.FormatUint(target.ID, 10)

	admin, session := makeAdmin(t, 213)
	router := newRouter(nil, admin)

	recorder := request(router, http.MethodPost, path, `{"enabled":false}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored := storedTarget(t, target.ID)
	require.False(t, stored.Enabled)
	require.Equal(t, `["api_token"]`, stored.ConfigSecretKeys)
	require.Equal(t, "stored-token", stored.Config["api_token"])

	// A certificate-only change keeps it too.
	certModel := createCert(t, "example.com")
	recorder = request(router, http.MethodPost, path,
		`{"cert_id":`+strconv.FormatUint(certModel.ID, 10)+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	stored = storedTarget(t, target.ID)
	require.Equal(t, certModel.ID, stored.CertID)
	require.Equal(t, `["api_token"]`, stored.ConfigSecretKeys)
}

func TestTargetCertificateCoverage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)

	covered := createCert(t, "example.com")
	other := createCert(t, "other.org")
	coveredID := strconv.FormatUint(covered.ID, 10)
	otherID := strconv.FormatUint(other.ID, 10)

	admin := &model.User{Model: model.Model{ID: 205}, Name: "admin", Status: true, OTPSecret: []byte("enabled")}
	require.NoError(t, model.UseDB().Create(admin).Error)
	session := internaluser.SetSecureSessionID(admin.ID)
	router := newRouter(nil, admin)

	// A configuration the bound certificate does not cover is refused, and
	// nothing is stored.
	recorder := request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"outside.example"},"cert_id":`+coveredID+`,"enabled":true}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55204`)
	require.Contains(t, recorder.Body.String(), "cdn_domain")
	count, err := query.CertDeployTarget.Count()
	require.NoError(t, err)
	require.Zero(t, count)

	// A covered configuration is stored.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"example.com"},"cert_id":`+coveredID+`,"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotNil(t, source.lastCertificate(), "a bound target validates against its certificate")
	assert.Contains(t, source.lastCertificate().Domains, "example.com")
	var target model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &target))
	path := "/cert_deploy_targets/" + strconv.FormatUint(target.ID, 10)

	// Rebinding to a certificate that does not cover the configured domain is
	// checked even though only cert_id changed.
	validated := source.validations()
	recorder = request(router, http.MethodPost, path, `{"cert_id":`+otherID+`}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55204`)
	require.Contains(t, recorder.Body.String(), "cdn_domain")
	require.Equal(t, validated+1, source.validations())

	// Unbinding to all certificates checks the configuration without a
	// certificate, so the plugin still runs.
	validated = source.validations()
	recorder = request(router, http.MethodPost, path, `{"cert_id":0}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, validated+1, source.validations())
	require.Nil(t, source.lastCertificate(), "an all-certificate target validates without one")
	stored, err := query.CertDeployTarget.Where(query.CertDeployTarget.ID.Eq(target.ID)).First()
	require.NoError(t, err)
	require.Zero(t, stored.CertID)

	// A kind no source serves keeps accepting a rebind while its plugin is
	// disabled.
	gone := &model.CertDeployTarget{Name: "gone", Kind: "plugin:gone", Config: map[string]string{"zone_id": "z"}, CertID: covered.ID}
	require.NoError(t, query.CertDeployTarget.Create(gone))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(gone.ID, 10),
		`{"cert_id":`+otherID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	// A certificate file that cannot be read does not block the save; the
	// check falls back to the configuration alone.
	missing := &model.Cert{Name: "missing", SSLCertificatePath: filepath.Join(t.TempDir(), "missing.cer")}
	require.NoError(t, query.Cert.Create(missing))
	recorder = request(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"missing-file","kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"outside.example"},"cert_id":`+
			strconv.FormatUint(missing.ID, 10)+`,"enabled":true}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	// Testing checks the chosen certificate too.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"other.org"},"cert_id":`+coveredID+`}`, session)
	require.Contains(t, recorder.Body.String(), `"code":55204`)
	require.Contains(t, recorder.Body.String(), "cdn_domain")
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z","cdn_domain":"example.com"},"cert_id":`+coveredID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "would push example.com")
}

func TestRequestLocaleReachesTheDeploySource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	source := registerAPISource()
	setupDB(t)
	certModel := createCert(t, "example.com")
	certID := strconv.FormatUint(certModel.ID, 10)

	admin := &model.User{Model: model.Model{ID: 208}, Name: "admin", Status: true, OTPSecret: []byte("enabled"), Language: "zh_TW"}
	require.NoError(t, model.UseDB().Create(admin).Error)
	session := internaluser.SetSecureSessionID(admin.ID)
	router := newRouter(nil, admin)

	// A save validates with the language of the requesting page.
	recorder := requestWithLocale(router, http.MethodPost, "/cert_deploy_targets",
		`{"name":"cdn","kind":"`+apiTestKind+`","config":{"zone_id":"z"},"enabled":true}`, session, "zh_CN")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_CN", source.validateLocale())
	var target model.CertDeployTarget
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &target))

	// A test validates and dry-runs with it too.
	recorder = requestWithLocale(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session, "zh_CN")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_CN", source.validateLocale())
	assert.Equal(t, "zh_CN", source.pushLocale())

	// An unknown header falls back to the user's language.
	recorder = requestWithLocale(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session, "xx_YY")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_TW", source.validateLocale())
	assert.Equal(t, "zh_TW", source.pushLocale())

	// Without the header the user's language is used.
	recorder = request(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_TW", source.validateLocale())
	assert.Equal(t, "zh_TW", source.pushLocale())

	// A push on demand carries the language too, through both endpoints.
	recorder = requestWithLocale(router, http.MethodPost, "/certs/"+certID+"/deploy", "", session, "zh_CN")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_CN", source.pushLocale())
	recorder = requestWithLocale(router, http.MethodPost, "/cert_deploy_targets/"+strconv.FormatUint(target.ID, 10)+"/deploy", "", session, "fr_FR")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "fr_FR", source.pushLocale())

	// A client may send the locale in another case or with another
	// separator, and the plugin receives the exact catalog code.
	for _, header := range []string{"zh-CN", "zh-cn", "zh_cn", "zh-Hans"} {
		recorder = requestWithLocale(router, http.MethodPost, "/cert_deploy_targets/test",
			`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session, header)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.Equal(t, "zh_CN", source.validateLocale(), header)
		assert.Equal(t, "zh_CN", source.pushLocale(), header)
	}

	// Whitespace around the header value is ignored.
	recorder = requestWithLocale(router, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, session, " zh_CN ")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_CN", source.validateLocale())
	assert.Equal(t, "zh_CN", source.pushLocale())

	// The signed in user's language is normalized too.
	plain := &model.User{Model: model.Model{ID: 209}, Name: "plain", Status: true, OTPSecret: []byte("enabled"), Language: "zh-CN"}
	require.NoError(t, model.UseDB().Create(plain).Error)
	plainRouter := newRouter(nil, plain)
	recorder = request(plainRouter, http.MethodPost, "/cert_deploy_targets/test",
		`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, internaluser.SetSecureSessionID(plain.ID))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "zh_CN", source.validateLocale())
	assert.Equal(t, "zh_CN", source.pushLocale())

	// A user without a usable language leaves the locale empty, with or
	// without a usable header, and the request still succeeds.
	unknown := &model.User{Model: model.Model{ID: 212}, Name: "unknown", Status: true, OTPSecret: []byte("enabled"), Language: "not-a-language"}
	require.NoError(t, model.UseDB().Create(unknown).Error)
	unknownRouter := newRouter(nil, unknown)
	for _, header := range []string{"", "xx_YY"} {
		recorder = requestWithLocale(unknownRouter, http.MethodPost, "/cert_deploy_targets/test",
			`{"kind":"`+apiTestKind+`","config":{"zone_id":"z"},"cert_id":`+certID+`}`, internaluser.SetSecureSessionID(unknown.ID), header)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.Empty(t, source.validateLocale(), header)
		assert.Empty(t, source.pushLocale(), header)
	}
}
