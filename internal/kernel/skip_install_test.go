package kernel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupRegisterPredefinedUserTest(t *testing.T) {
	t.Helper()

	confDir := t.TempDir()
	confPath := filepath.Join(confDir, "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n"), 0644))

	t.Setenv(appSettings.MFARequiredEnv, "")
	appSettings.Init(confPath)
	cSettings.ConfPath = confPath
	appSettings.NodeSettings.SkipInstallation = true
	appSettings.NodeSettings.Demo = false
	appSettings.AuthSettings.MFARequired = false

	dbPath := filepath.Join(confDir, "test.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}, &model.AuthToken{}, &model.MCPServiceToken{},
		&model.Site{}, &model.Cert{}, &model.Node{}, &model.ConfigBackup{}, &model.Notification{},
		&model.Stream{}, &model.Namespace{}, &model.DnsCredential{}, &model.AutoBackup{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	t.Cleanup(func() {
		appSettings.NodeSettings.SkipInstallation = false
		appSettings.NodeSettings.Demo = false
		appSettings.AuthSettings.MFARequired = false
	})
}

func TestRegisterPredefinedUserCreatesUserWhenDatabaseIsEmpty(t *testing.T) {
	setupRegisterPredefinedUserTest(t)

	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.Equal(t, "admin", user.Name)
	require.NotEmpty(t, user.Password)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.Password), []byte("my-secret-password")))
}

func TestRegisterPredefinedUserUpdatesEmptyPassword(t *testing.T) {
	setupRegisterPredefinedUserTest(t)

	// Simulate InitUser creating an empty-password admin user first
	require.NoError(t, query.User.Create(&model.User{
		Model: model.Model{
			ID: 1,
		},
		Name: "admin",
	}))

	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.Equal(t, "admin", user.Name)
	require.NotEmpty(t, user.Password)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.Password), []byte("my-secret-password")))
}

func TestRegisterPredefinedUserDoesNotOverwriteExistingPassword(t *testing.T) {
	setupRegisterPredefinedUserTest(t)

	existingHash, err := bcrypt.GenerateFromPassword([]byte("existing-password"), bcrypt.DefaultCost)
	require.NoError(t, err)

	require.NoError(t, query.User.Create(&model.User{
		Model: model.Model{
			ID: 1,
		},
		Name:     "admin",
		Password: string(existingHash),
	}))

	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.Equal(t, string(existingHash), user.Password)
}

func TestRegisterPredefinedUserRequiresMFAOnFirstProvisioning(t *testing.T) {
	for name, existing := range map[string]*model.User{
		"empty database":     nil,
		"empty initial user": {Model: model.Model{ID: 1}, Name: "admin"},
	} {
		t.Run(name, func(t *testing.T) {
			setupRegisterPredefinedUserTest(t)
			if existing != nil {
				require.NoError(t, query.User.Create(existing))
			}
			t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
			t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

			registerPredefinedUser(context.Background())

			require.True(t, appSettings.AuthSettings.MFARequired)
			// Saved, so it survives the next boot.
			appSettings.AuthSettings.MFARequired = false
			require.NoError(t, cSettings.Reload())
			require.NoError(t, cSettings.MapTo("auth", appSettings.AuthSettings))
			require.True(t, appSettings.AuthSettings.MFARequired)
		})
	}
}

// An existing deployment can still have an initial account without a password,
// for example one whose admin signs in through SSO. Adding the predefined
// credentials later sets the password but must not change the MFA policy.
func TestRegisterPredefinedUserLeavesMFAPolicyOnUsedDatabase(t *testing.T) {
	for name, seed := range map[string]func(t *testing.T){
		"another user": func(t *testing.T) {
			require.NoError(t, query.User.Create(&model.User{Model: model.Model{ID: 2}, Name: "operator"}))
		},
		"enrolled factor": func(t *testing.T) {
			_, err := query.User.Where(query.User.ID.Eq(1)).Update(query.User.OTPSecret, []byte("otp-enabled"))
			require.NoError(t, err)
		},
		"passkey": func(t *testing.T) {
			require.NoError(t, model.UseDB().Create(&model.Passkey{UserID: 1, Name: "key", RawID: "raw"}).Error)
		},
		"sign-in session": func(t *testing.T) {
			require.NoError(t, model.UseDB().Create(&model.AuthToken{UserID: 1, Token: "token"}).Error)
		},
		"managed site": func(t *testing.T) {
			require.NoError(t, model.UseDB().Create(&model.Site{Path: "/etc/nginx/sites-available/example"}).Error)
		},
		"service token": func(t *testing.T) {
			require.NoError(t, model.UseDB().Create(&model.MCPServiceToken{PublicID: "ci", Name: "ci", Verifier: []byte("v"), Scopes: []string{"api:read"}, CreatorID: 1}).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			setupRegisterPredefinedUserTest(t)
			require.NoError(t, query.User.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin"}))
			seed(t)
			t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
			t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

			registerPredefinedUser(context.Background())

			user, err := query.User.Where(query.User.ID.Eq(1)).First()
			require.NoError(t, err)
			require.NotEmpty(t, user.Password, "the credentials are still applied")
			require.False(t, appSettings.AuthSettings.MFARequired)
		})
	}
}

func TestRegisterPredefinedUserHonorsMFAOptOutEnv(t *testing.T) {
	setupRegisterPredefinedUserTest(t)
	t.Setenv(appSettings.MFARequiredEnv, "false")
	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	_, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.False(t, appSettings.AuthSettings.MFARequired)
}

// Upgrading, or any boot after the first, finds the account provisioned and
// must leave the stored policy alone.
func TestRegisterPredefinedUserLeavesMFAPolicyOnLaterBoots(t *testing.T) {
	setupRegisterPredefinedUserTest(t)

	existingHash, err := bcrypt.GenerateFromPassword([]byte("existing-password"), bcrypt.DefaultCost)
	require.NoError(t, err)
	require.NoError(t, query.User.Create(&model.User{
		Model:    model.Model{ID: 1},
		Name:     "admin",
		Password: string(existingHash),
	}))
	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())
	require.False(t, appSettings.AuthSettings.MFARequired)

	// Credentials only exist after the first boot; without them nothing runs.
	os.Unsetenv("NGINX_UI_PREDEFINED_USER_PASSWORD")
	registerPredefinedUser(context.Background())
	require.False(t, appSettings.AuthSettings.MFARequired)
}

func TestRegisterPredefinedUserKeepsMFAOffInDemo(t *testing.T) {
	setupRegisterPredefinedUserTest(t)
	appSettings.NodeSettings.Demo = true
	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	require.False(t, appSettings.AuthSettings.MFARequired)
}

// The policy is saved before the credentials. When writing the credentials
// failed on the first boot, the next boot applies them and keeps the policy.
func TestRegisterPredefinedUserRetriesCredentialsAfterPolicySaved(t *testing.T) {
	setupRegisterPredefinedUserTest(t)
	appSettings.AuthSettings.MFARequired = true
	require.NoError(t, query.User.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin"}))
	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")

	registerPredefinedUser(context.Background())

	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.Password), []byte("my-secret-password")))
	require.True(t, appSettings.AuthSettings.MFARequired)
}
