package certificate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/acmetest"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type acmeUserAPITest struct {
	db     *gorm.DB
	router *gin.Engine
	ca     *acmetest.CA
	// twoFactorAdmin has a second factor enrolled, so the routes that need a
	// secure session ask it for one.
	twoFactorAdmin *model.User
}

// testCallerHeader picks who the test router authenticates a request as.
const testCallerHeader = "X-Test-Caller"

const (
	// callerAdmin is an interactive administrator without a second factor.
	callerAdmin          = ""
	callerTwoFactorAdmin = "two-factor-admin"
	callerServiceToken   = "service-token"
	callerNode           = "node"
)

func setupAcmeUserAPITest(t *testing.T) *acmeUserAPITest {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	cosyModel.ClearCollection()
	cosy.RegisterModels(model.AcmeUser{}, model.User{}, model.Passkey{})
	previousCrypto, previousCert := *settings.CryptoSettings, *settings.CertSettings
	settings.CryptoSettings.Secret = "acme-user-api-made-up-secret"
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		*settings.CryptoSettings, *settings.CertSettings = previousCrypto, previousCert
		model.Use(nil)
	})

	ca := acmetest.New(t)
	settings.CertSettings.CADir = ca.DirectoryURL()

	admin := &model.User{Model: model.Model{ID: 9}, Name: "admin", Status: true}
	twoFactorAdmin := &model.User{Model: model.Model{ID: 10}, Name: "two-factor-admin", Status: true, OTPSecret: []byte("made-up-otp-secret")}
	require.NoError(t, db.Create(admin).Error)
	require.NoError(t, db.Create(twoFactorAdmin).Error)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		switch c.GetHeader(testCallerHeader) {
		case callerServiceToken:
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{model.APITokenScopeWrite}})
		case callerNode:
			c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "controller", AuthMethod: model.NodeAuthMethodPaired})
		case callerTwoFactorAdmin:
			c.Set("user", twoFactorAdmin)
		default:
			c.Set("user", admin)
		}
	})
	InitAcmeUserRouter(router.Group("/"))
	return &acmeUserAPITest{db: db, router: router, ca: ca, twoFactorAdmin: twoFactorAdmin}
}

func (env *acmeUserAPITest) call(t *testing.T, method, target string, body any) (int, map[string]any) {
	t.Helper()
	code, decoded, _ := env.request(t, method, target, body, nil)
	return code, decoded
}

// request sends a request with the given headers and returns the status, the
// decoded JSON object and the raw body.
func (env *acmeUserAPITest) request(t *testing.T, method, target string, body any, headers map[string]string) (int, map[string]any, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, target, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	var decoded map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	return rec.Code, decoded, rec.Body.String()
}

// edit posts the whole record the edit form has read, with the changes.
func (env *acmeUserAPITest) edit(t *testing.T, id uint64, changes map[string]any) int {
	t.Helper()
	target := "/acme_users/" + jsonID(id)
	code, record := env.call(t, http.MethodGet, target, nil)
	require.Equal(t, http.StatusOK, code)
	for key, value := range changes {
		record[key] = value
	}
	code, _ = env.call(t, http.MethodPost, target, record)
	return code
}

func jsonID(id uint64) string {
	raw, _ := json.Marshal(id)
	return string(raw)
}

func (env *acmeUserAPITest) row(t *testing.T, id uint64) *model.AcmeUser {
	t.Helper()
	var user model.AcmeUser
	require.NoError(t, env.db.Session(&gorm.Session{NewDB: true}).First(&user, id).Error)
	return &user
}

// create adds a user through the API and checks the account it registered.
func (env *acmeUserAPITest) create(t *testing.T) *model.AcmeUser {
	t.Helper()
	code, body := env.call(t, http.MethodPost, "/acme_users", map[string]any{
		"name": "user", "email": "user@example.com", "ca_dir": "", "register_on_startup": false,
	})
	require.Equal(t, http.StatusOK, code, body)
	user := env.row(t, uint64(body["id"].(float64)))
	require.Equal(t, env.ca.DirectoryURL(), user.CADir)
	require.Equal(t, env.ca.AccountKey(user.Registration.URI), acmeUserKey(user), "the key belongs to the account")
	return user
}

func acmeUserKey(u *model.AcmeUser) string {
	return acmetest.PublicKey(u.Key.X, u.Key.Y)
}

// A new email or CA directory registers a new account, which must be stored:
// keeping the old one wasted the new account, and with a new CA directory the
// user pointed at a CA that does not know its account.
func TestModifyAcmeUserStoresTheAccountItRegisters(t *testing.T) {
	t.Run("new email", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.create(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"email": "changed@example.com"}))

		after := env.row(t, before.ID)
		assert.Equal(t, "changed@example.com", after.Email)
		assert.NotEqual(t, before.Registration.URI, after.Registration.URI)
		assert.Equal(t, env.ca.AccountKey(after.Registration.URI), acmeUserKey(after), "the stored key belongs to the stored account")
		assert.Equal(t, []string{"mailto:changed@example.com"}, after.Registration.Body.Contact)
	})

	t.Run("new CA directory", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.create(t)
		other := acmetest.New(t)

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"ca_dir": other.DirectoryURL()}))

		after := env.row(t, before.ID)
		assert.Equal(t, other.DirectoryURL(), after.CADir)
		assert.True(t, strings.HasPrefix(after.Registration.URI, other.URL+"/"), "the account is at the new CA: %s", after.Registration.URI)
		assert.Equal(t, other.AccountKey(after.Registration.URI), acmeUserKey(after))
	})
}

// A request that leaves the email or CA directory out does not change them, so
// it neither registers a new account nor touches the stored one.
func TestModifyAcmeUserWithoutANewEmailOrCADirectoryKeepsTheAccount(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"name only":                {"name": "renamed"},
		"register on startup only": {"register_on_startup": true},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupAcmeUserAPITest(t)
			before := env.create(t)
			requests := env.ca.NewAccountRequests()

			code, response := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID), body)
			require.Equal(t, http.StatusOK, code, response)

			after := env.row(t, before.ID)
			assert.Equal(t, requests, env.ca.NewAccountRequests(), "no new account")
			assert.Equal(t, before.Email, after.Email)
			assert.Equal(t, before.CADir, after.CADir)
			assert.Equal(t, before.Registration, after.Registration)
			assert.Equal(t, acmeUserKey(before), acmeUserKey(after))
		})
	}

	t.Run("the whole record unchanged", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.create(t)
		requests := env.ca.NewAccountRequests()

		require.Equal(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"register_on_startup": true}))

		after := env.row(t, before.ID)
		assert.Equal(t, requests, env.ca.NewAccountRequests(), "no new account")
		assert.True(t, after.RegisterOnStartup)
		assert.Equal(t, before.Registration, after.Registration)
		assert.Equal(t, acmeUserKey(before), acmeUserKey(after))
	})
}

func TestModifyAcmeUserKeepsTheUserWhenTheRegistrationFails(t *testing.T) {
	env := setupAcmeUserAPITest(t)
	before := env.create(t)
	env.ca.Refuse(acmetest.Unauthorized())

	assert.NotEqual(t, http.StatusOK, env.edit(t, before.ID, map[string]any{"email": "changed@example.com", "name": "renamed"}))

	after := env.row(t, before.ID)
	assert.Equal(t, before.Email, after.Email)
	assert.Equal(t, before.Name, after.Name)
	assert.Equal(t, before.Registration, after.Registration)
	assert.Equal(t, acmeUserKey(before), acmeUserKey(after))
}

func TestRegisterAcmeUserButton(t *testing.T) {
	t.Run("stores the new account", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.create(t)

		code, body := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID)+"/register", nil)
		require.Equal(t, http.StatusOK, code, body)

		after := env.row(t, before.ID)
		assert.NotEqual(t, before.Registration.URI, after.Registration.URI)
		assert.Equal(t, env.ca.AccountKey(after.Registration.URI), acmeUserKey(after))
	})

	t.Run("keeps the account when the CA refuses", func(t *testing.T) {
		env := setupAcmeUserAPITest(t)
		before := env.create(t)
		env.ca.Refuse(acmetest.RateLimited("120960"))

		code, _ := env.call(t, http.MethodPost, "/acme_users/"+jsonID(before.ID)+"/register", nil)
		assert.NotEqual(t, http.StatusOK, code)

		after := env.row(t, before.ID)
		assert.Equal(t, before.Registration, after.Registration)
		assert.Equal(t, acmeUserKey(before), acmeUserKey(after))
	})
}
