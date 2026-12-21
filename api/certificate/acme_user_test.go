package certificate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/acmetest"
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
}

func setupAcmeUserAPITest(t *testing.T) *acmeUserAPITest {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cosyModel.ClearCollection()
	cosy.RegisterModels(model.AcmeUser{})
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

	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user", &model.User{Model: model.Model{ID: 9}}) })
	router.GET("/acme_users/:id", GetAcmeUser)
	router.POST("/acme_users", CreateAcmeUser)
	router.POST("/acme_users/:id", ModifyAcmeUser)
	router.POST("/acme_users/:id/register", RegisterAcmeUser)
	return &acmeUserAPITest{db: db, router: router, ca: ca}
}

func (env *acmeUserAPITest) call(t *testing.T, method, target string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, target, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	var decoded map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	return rec.Code, decoded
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
