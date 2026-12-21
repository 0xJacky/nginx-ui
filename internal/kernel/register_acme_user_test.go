package kernel

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/acmetest"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// setupStartupACMETest opens a database with the ACME users table. A file is
// used, because the registration runs in its own goroutine in some tests.
func setupStartupACMETest(t *testing.T) *gorm.DB {
	t.Helper()
	previousSecret := appSettings.CryptoSettings.Secret
	appSettings.CryptoSettings.Secret = "startup-acme-made-up-secret"
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "acme.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AcmeUser{}))
	previousDB := model.UseDB()
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		appSettings.CryptoSettings.Secret = previousSecret
		model.Use(previousDB)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// storeRegisteredUser stores a user to register on startup with an account the
// stand-in CA has registered.
func storeRegisteredUser(t *testing.T, db *gorm.DB, ca *acmetest.CA, name string) *model.AcmeUser {
	t.Helper()
	ca.Refuse(nil)
	user := &model.AcmeUser{Name: name, Email: name + "@example.com", CADir: ca.DirectoryURL(), RegisterOnStartup: true}
	require.NoError(t, user.Register())
	require.NoError(t, db.Create(user).Error)
	stored := readAcmeUser(t, db, user.ID)
	require.Equal(t, ca.AccountKey(stored.Registration.URI), accountKey(stored), "the key belongs to the account")
	return stored
}

func readAcmeUser(t *testing.T, db *gorm.DB, id uint64) *model.AcmeUser {
	t.Helper()
	var user model.AcmeUser
	require.NoError(t, db.Session(&gorm.Session{NewDB: true}).First(&user, id).Error)
	return &user
}

func accountKey(u *model.AcmeUser) string {
	return acmetest.PublicKey(u.Key.X, u.Key.Y)
}

// startRegisterAcmeUser runs RegisterAcmeUser in the background and returns a
// channel that is closed when it returns.
func startRegisterAcmeUser(ctx context.Context) <-chan struct{} {
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		RegisterAcmeUser(ctx)
	}()
	return returned
}

func waitFor(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatalf("%s did not happen within a minute", what)
	}
}

// A failed registration on startup must keep the stored account. Storing the
// new key with the old account URL makes issuing and renewing fail with "JWS
// verification error" while the user is still shown as valid (issue #2255).
func TestRegisterAcmeUserKeepsTheAccountWhenTheRegistrationFails(t *testing.T) {
	failures := []struct {
		name   string
		answer acmetest.Answer
		caDir  func(t testing.TB) string
	}{
		{name: "rate limited for hours", answer: acmetest.RateLimited("120960")},
		{name: "rate limited without Retry-After", answer: acmetest.RateLimited("")},
		{name: "refused by the CA", answer: acmetest.Unauthorized()},
		{name: "CA unreachable", caDir: acmetest.UnreachableDirectoryURL},
	}
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			db := setupStartupACMETest(t)
			ca := acmetest.New(t)
			before := storeRegisteredUser(t, db, ca, "user")
			ca.Refuse(failure.answer)
			if failure.caDir != nil {
				before.CADir = failure.caDir(t)
				require.NoError(t, db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).Update("ca_dir", before.CADir).Error)
			}

			waitFor(t, startRegisterAcmeUser(context.Background()), "the return of RegisterAcmeUser")

			after := readAcmeUser(t, db, before.ID)
			assert.Equal(t, before.Registration, after.Registration)
			assert.Equal(t, accountKey(before), accountKey(after), "the stored key must still be the one of the account")
			assert.Equal(t, before.CADir, after.CADir)
			assert.True(t, after.RegisterOnStartup)
		})
	}
}

func TestRegisterAcmeUserStoresTheNewAccounts(t *testing.T) {
	db := setupStartupACMETest(t)
	ca := acmetest.New(t)
	first := storeRegisteredUser(t, db, ca, "first")
	second := storeRegisteredUser(t, db, ca, "second")
	other := &model.AcmeUser{Name: "other", Email: "other@example.com", CADir: ca.DirectoryURL()}
	require.NoError(t, other.Register())
	require.NoError(t, db.Create(other).Error)
	other = readAcmeUser(t, db, other.ID)

	RegisterAcmeUser(context.Background())

	for _, before := range []*model.AcmeUser{first, second} {
		after := readAcmeUser(t, db, before.ID)
		assert.NotEqual(t, before.Registration.URI, after.Registration.URI, before.Name)
		assert.Equal(t, ca.AccountKey(after.Registration.URI), accountKey(after), before.Name)
		assert.Equal(t, before.Name, after.Name)
		assert.Equal(t, before.Email, after.Email)
	}
	assert.Equal(t, other.Registration, readAcmeUser(t, db, other.ID).Registration, "a user not registered on startup")
}

// The registration runs in the background, so the user can be edited while it
// waits for the CA. The new account is stored only with the email and CA
// directory it was registered with, and never overwrites other edits.
func TestRegisterAcmeUserKeepsEditsMadeWhileItRegisters(t *testing.T) {
	t.Run("new email", func(t *testing.T) {
		db := setupStartupACMETest(t)
		ca := acmetest.New(t)
		before := storeRegisteredUser(t, db, ca, "user")
		release := ca.Hold()
		returned := startRegisterAcmeUser(context.Background())
		waitFor(t, ca.Arrived(), "the request for a new account")

		require.NoError(t, db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).
			Updates(map[string]any{"email": "changed@example.com", "name": "changed"}).Error)
		release()
		waitFor(t, returned, "the return of RegisterAcmeUser")

		after := readAcmeUser(t, db, before.ID)
		assert.Equal(t, "changed@example.com", after.Email)
		assert.Equal(t, "changed", after.Name)
		assert.Equal(t, before.Registration, after.Registration, "the account of the old email is not stored")
		assert.Equal(t, accountKey(before), accountKey(after))
	})

	t.Run("other fields", func(t *testing.T) {
		db := setupStartupACMETest(t)
		ca := acmetest.New(t)
		before := storeRegisteredUser(t, db, ca, "user")
		release := ca.Hold()
		returned := startRegisterAcmeUser(context.Background())
		waitFor(t, ca.Arrived(), "the request for a new account")

		require.NoError(t, db.Model(&model.AcmeUser{}).Where("id = ?", before.ID).
			Updates(map[string]any{"name": "changed", "register_on_startup": false}).Error)
		release()
		waitFor(t, returned, "the return of RegisterAcmeUser")

		after := readAcmeUser(t, db, before.ID)
		assert.Equal(t, "changed", after.Name)
		assert.False(t, after.RegisterOnStartup)
		assert.NotEqual(t, before.Registration.URI, after.Registration.URI)
		assert.Equal(t, ca.AccountKey(after.Registration.URI), accountKey(after))
	})
}

// Stopping Nginx UI ends the wait for a CA that does not answer.
func TestRegisterAcmeUserStopsWhenTheContextEnds(t *testing.T) {
	db := setupStartupACMETest(t)
	ca := acmetest.New(t)
	first := storeRegisteredUser(t, db, ca, "first")
	second := storeRegisteredUser(t, db, ca, "second")
	requests := ca.NewAccountRequests()
	release := ca.Hold()
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	returned := startRegisterAcmeUser(ctx)
	waitFor(t, ca.Arrived(), "the request for a new account")
	cancel()
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		t.Fatal("RegisterAcmeUser still waits for the CA")
	}

	assert.Equal(t, requests+1, ca.NewAccountRequests(), "the second user is not registered after the stop")
	for _, before := range []*model.AcmeUser{first, second} {
		after := readAcmeUser(t, db, before.ID)
		assert.Equal(t, before.Registration, after.Registration, before.Name)
		assert.Equal(t, accountKey(before), accountKey(after), before.Name)
	}
}

// A CA that rate limits or does not answer kept the web interface from
// starting for minutes, or until the limit reset (issue #2255). The
// registration must be started in the background with the other jobs.
func TestInitAfterDatabaseRegistersAcmeUsersInTheBackground(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "boot.go", nil, 0)
	require.NoError(t, err)

	lists := map[string][]string{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "InitAfterDatabase" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			assignment, ok := node.(*ast.AssignStmt)
			if !ok || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
				return true
			}
			name, ok := assignment.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			list, ok := assignment.Rhs[0].(*ast.CompositeLit)
			if !ok {
				return true
			}
			lists[name.Name] = []string{}
			for _, element := range list.Elts {
				switch element := element.(type) {
				case *ast.Ident:
					lists[name.Name] = append(lists[name.Name], element.Name)
				case *ast.SelectorExpr:
					if pkg, ok := element.X.(*ast.Ident); ok {
						lists[name.Name] = append(lists[name.Name], pkg.Name+"."+element.Sel.Name)
					}
				}
			}
			return true
		})
	}

	require.Contains(t, lists, "syncs")
	require.Contains(t, lists, "asyncs")
	assert.NotContains(t, lists["syncs"], "RegisterAcmeUser", "the web interface waits for the steps run in order")
	assert.Contains(t, lists["asyncs"], "RegisterAcmeUser")
	assert.Contains(t, lists["asyncs"], "cert.InitRegister", "the list of background jobs was found")
}
