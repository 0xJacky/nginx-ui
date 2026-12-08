package kernel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"golang.org/x/crypto/bcrypt"
)

// setupMarketplaceConsentTest boots the settings from stored (the [plugin]
// section of app.ini, empty for a file without it) and an empty database that
// holds the tables the classification looks at. It returns the app.ini path.
func setupMarketplaceConsentTest(t *testing.T, stored string) string {
	t.Helper()

	previous := *appSettings.PluginSettings
	t.Cleanup(func() { *appSettings.PluginSettings = previous })
	// The package default, as a boot finds it before app.ini is read.
	appSettings.PluginSettings.MarketplaceEnabled = true
	appSettings.PluginSettings.MarketplaceConsent = ""
	t.Setenv(appSettings.MarketplaceEnabledEnv, "")

	setupRegisterPredefinedUserTest(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Plugin{}))

	confPath := cSettings.ConfPath
	if stored != "" {
		require.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n[plugin]\n"+stored+"\n"), 0o600))
		reloadPluginSettings(t, confPath)
	}
	return confPath
}

// reloadPluginSettings reads app.ini again, the way the next boot does.
func reloadPluginSettings(t *testing.T, confPath string) {
	t.Helper()
	appSettings.PluginSettings.MarketplaceEnabled = true
	appSettings.PluginSettings.MarketplaceConsent = ""
	appSettings.Init(confPath)
	appSettings.NodeSettings.SkipInstallation = true
}

// createInitialUser stores the account InitUser creates, with a password when
// the installation was completed.
func createInitialUser(t *testing.T, password string) {
	t.Helper()
	user := &model.User{Model: model.Model{ID: 1}, Name: "admin"}
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		require.NoError(t, err)
		user.Password = string(hash)
	}
	require.NoError(t, query.User.Create(user))
}

// A new installation is not asked for by anyone yet: nothing may be sent.
func TestNewInstallationWaitsForMarketplaceConsent(t *testing.T) {
	confPath := setupMarketplaceConsentTest(t, "")
	createInitialUser(t, "")

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
	assert.True(t, appSettings.PluginSettings.MarketplaceEnabled)
	assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())

	// The install wizard or the predefined user gives the account its
	// password, and the next boot must not take the installation for an
	// existing one: the stored answer is kept.
	t.Setenv("NGINX_UI_PREDEFINED_USER_NAME", "admin")
	t.Setenv("NGINX_UI_PREDEFINED_USER_PASSWORD", "my-secret-password")
	registerPredefinedUser(context.Background())
	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.NotEmpty(t, user.Password)

	reloadPluginSettings(t, confPath)
	classifyMarketplaceConsent(context.Background())
	assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
	assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
}

// A database without any account is a new installation too.
func TestEmptyDatabaseWaitsForMarketplaceConsent(t *testing.T) {
	setupMarketplaceConsentTest(t, "")

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
}

// Whatever shows that an installation was used before the upgrade makes it
// come out as consented with the notice pending, never as not asked.
func TestExistingInstallationKeepsMarketplaceRequests(t *testing.T) {
	for name, seed := range map[string]func(t *testing.T){
		"completed installation": func(t *testing.T) {
			createInitialUser(t, "my-secret-password")
		},
		"single sign-on admin with a certificate": func(t *testing.T) {
			createInitialUser(t, "")
			require.NoError(t, model.UseDB().Create(&model.Cert{
				Name: "example.com", ChallengeMethod: model.CertChallengeMethodDNS01,
			}).Error)
		},
		"single sign-on admin with a site": func(t *testing.T) {
			createInitialUser(t, "")
			require.NoError(t, model.UseDB().Create(&model.Site{Path: "/etc/nginx/sites-available/example"}).Error)
		},
		"an installed plugin": func(t *testing.T) {
			createInitialUser(t, "")
			require.NoError(t, model.UseDB().Create(&model.Plugin{PluginID: "com.nginxui.dns01", Version: "1.0.0"}).Error)
		},
		"an uninstalled plugin": func(t *testing.T) {
			createInitialUser(t, "")
			row := &model.Plugin{PluginID: "com.nginxui.dns01", Version: "1.0.0"}
			require.NoError(t, model.UseDB().Create(row).Error)
			require.NoError(t, model.UseDB().Delete(row).Error)
		},
		"a second account": func(t *testing.T) {
			createInitialUser(t, "")
			require.NoError(t, query.User.Create(&model.User{Name: "operator"}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			confPath := setupMarketplaceConsentTest(t, "")
			seed(t)

			classifyMarketplaceConsent(context.Background())

			assert.Equal(t, appSettings.MarketplaceConsentImplied, appSettings.PluginSettings.MarketplaceConsent)
			assert.True(t, appSettings.PluginSettings.MarketplaceAllowed(), "nothing the installation relies on stops")

			// The answer is in app.ini for the next boot.
			reloadPluginSettings(t, confPath)
			assert.Equal(t, appSettings.MarketplaceConsentImplied, appSettings.PluginSettings.MarketplaceConsent)
		})
	}
}

// A database that cannot be read is in doubt, and doubt keeps an installation
// working.
func TestUnreadableDatabaseKeepsMarketplaceRequests(t *testing.T) {
	setupMarketplaceConsentTest(t, "")
	createInitialUser(t, "")
	require.NoError(t, model.UseDB().Migrator().DropTable(&model.Plugin{}))

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentImplied, appSettings.PluginSettings.MarketplaceConsent)
}

// A marketplace that is off stays off and nobody is asked, on a new
// installation and on an existing one. Nobody declined, so the answer stays
// open for the operator who turns it on later.
func TestMarketplaceOptOutIsNotAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		stored, env, password string
	}{
		"new installation, app.ini":      {stored: "MarketplaceEnabled = false"},
		"new installation, environment":  {env: "false"},
		"existing installation, app.ini": {stored: "MarketplaceEnabled = false", password: "my-secret-password"},
		"existing installation, env":     {env: "false", password: "my-secret-password"},
	} {
		t.Run(name, func(t *testing.T) {
			confPath := setupMarketplaceConsentTest(t, tc.stored)
			if tc.env != "" {
				t.Setenv(appSettings.MarketplaceEnabledEnv, tc.env)
				reloadPluginSettings(t, confPath)
			}
			createInitialUser(t, tc.password)
			require.False(t, appSettings.PluginSettings.MarketplaceEnabled)

			classifyMarketplaceConsent(context.Background())

			assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
			assert.False(t, appSettings.PluginSettings.MarketplaceEnabled)
			assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
			status := plugin.GetManager().GetConsentStatus()
			assert.False(t, status.Prompt, "an opted-out installation is not asked")
			assert.False(t, status.Notice)
		})
	}
}

// An operator who opted out in the environment and opts in there later is not
// held to an answer nobody gave.
func TestMarketplaceEnvOptOutThenOptIn(t *testing.T) {
	for name, password := range map[string]string{"new installation": "", "existing installation": "my-secret-password"} {
		t.Run(name, func(t *testing.T) {
			confPath := setupMarketplaceConsentTest(t, "")
			createInitialUser(t, password)

			t.Setenv(appSettings.MarketplaceEnabledEnv, "false")
			reloadPluginSettings(t, confPath)
			classifyMarketplaceConsent(context.Background())
			require.False(t, appSettings.PluginSettings.MarketplaceAllowed())

			t.Setenv(appSettings.MarketplaceEnabledEnv, "true")
			reloadPluginSettings(t, confPath)
			classifyMarketplaceConsent(context.Background())

			assert.True(t, appSettings.PluginSettings.MarketplaceEnabled)
			assert.Equal(t, appSettings.MarketplaceConsentAccepted, appSettings.PluginSettings.MarketplaceConsent)
			assert.True(t, appSettings.PluginSettings.MarketplaceAllowed())
		})
	}
}

// A new installation whose app.ini cannot be written still sends nothing in
// this run.
func TestNewInstallationWaitsWhenConsentCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	confPath := setupMarketplaceConsentTest(t, "")
	createInitialUser(t, "")
	dir := filepath.Dir(confPath)
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
	assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
}

// On a new installation only the environment variable allows the requests
// without a prompt. The same line in app.ini does not: Nginx UI writes the
// default there itself.
func TestMarketplaceEnabledInEnvironmentIsConsent(t *testing.T) {
	t.Run("environment", func(t *testing.T) {
		confPath := setupMarketplaceConsentTest(t, "")
		t.Setenv(appSettings.MarketplaceEnabledEnv, "true")
		reloadPluginSettings(t, confPath)
		createInitialUser(t, "")

		classifyMarketplaceConsent(context.Background())

		assert.Equal(t, appSettings.MarketplaceConsentAccepted, appSettings.PluginSettings.MarketplaceConsent)
		assert.True(t, appSettings.PluginSettings.MarketplaceAllowed())
	})

	t.Run("app.ini", func(t *testing.T) {
		setupMarketplaceConsentTest(t, "MarketplaceEnabled = true")
		createInitialUser(t, "")

		classifyMarketplaceConsent(context.Background())

		assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
		assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
	})
}

// An operator who sets the variable after the first start still answers for
// an installation nobody has answered for. Turning the marketplace off there
// stops the prompt without storing an answer.
func TestMarketplaceEnvAnswersAPendingInstallationLater(t *testing.T) {
	t.Run("turned on", func(t *testing.T) {
		confPath := setupMarketplaceConsentTest(t, "MarketplaceConsent = pending")
		createInitialUser(t, "my-secret-password")
		t.Setenv(appSettings.MarketplaceEnabledEnv, "true")
		reloadPluginSettings(t, confPath)

		classifyMarketplaceConsent(context.Background())

		assert.Equal(t, appSettings.MarketplaceConsentAccepted, appSettings.PluginSettings.MarketplaceConsent)
		assert.True(t, appSettings.PluginSettings.MarketplaceAllowed())
	})

	t.Run("turned off", func(t *testing.T) {
		confPath := setupMarketplaceConsentTest(t, "MarketplaceConsent = pending")
		createInitialUser(t, "my-secret-password")
		t.Setenv(appSettings.MarketplaceEnabledEnv, "false")
		reloadPluginSettings(t, confPath)

		classifyMarketplaceConsent(context.Background())

		assert.Equal(t, appSettings.MarketplaceConsentPending, appSettings.PluginSettings.MarketplaceConsent)
		assert.False(t, appSettings.PluginSettings.MarketplaceEnabled)
		assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
	})

	// The variable does not overrule an administrator who said no, and it
	// does not bring the prompt back at every boot either: the switch stays
	// off, so the prompt appears once.
	t.Run("declined stays declined", func(t *testing.T) {
		confPath := setupMarketplaceConsentTest(t, "MarketplaceEnabled = false\nMarketplaceConsent = declined")
		createInitialUser(t, "my-secret-password")
		t.Setenv(appSettings.MarketplaceEnabledEnv, "true")

		for range 2 {
			reloadPluginSettings(t, confPath)
			require.True(t, appSettings.PluginSettings.MarketplaceEnabled, "the environment turns the switch on")

			classifyMarketplaceConsent(context.Background())

			assert.Equal(t, appSettings.MarketplaceConsentDeclined, appSettings.PluginSettings.MarketplaceConsent)
			assert.False(t, appSettings.PluginSettings.MarketplaceEnabled, "nobody is asked again")
			assert.False(t, appSettings.PluginSettings.MarketplaceAllowed())
		}
	})
}

// A stored answer is never classified again, whatever the database looks like
// by then.
func TestStoredMarketplaceConsentIsKept(t *testing.T) {
	for _, consent := range []string{
		appSettings.MarketplaceConsentPending,
		appSettings.MarketplaceConsentAccepted,
		appSettings.MarketplaceConsentDeclined,
		appSettings.MarketplaceConsentImplied,
		appSettings.MarketplaceConsentAcknowledged,
	} {
		t.Run(consent, func(t *testing.T) {
			confPath := setupMarketplaceConsentTest(t, "MarketplaceConsent = "+consent)
			createInitialUser(t, "my-secret-password")
			before, err := os.ReadFile(confPath)
			require.NoError(t, err)

			classifyMarketplaceConsent(context.Background())

			assert.Equal(t, consent, appSettings.PluginSettings.MarketplaceConsent)
			after, err := os.ReadFile(confPath)
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after), "app.ini is not written")
		})
	}
}

// The demo refuses every write, so it is neither asked nor shown a notice
// nobody could dismiss.
func TestDemoIsNotAskedForMarketplaceConsent(t *testing.T) {
	setupMarketplaceConsentTest(t, "")
	appSettings.NodeSettings.Demo = true
	createInitialUser(t, "")

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentAcknowledged, appSettings.PluginSettings.MarketplaceConsent)
	assert.True(t, appSettings.PluginSettings.MarketplaceAllowed())
}

// When app.ini cannot be written the answer still holds for this run.
func TestMarketplaceConsentHoldsWhenItCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	confPath := setupMarketplaceConsentTest(t, "")
	createInitialUser(t, "my-secret-password")
	dir := filepath.Dir(confPath)
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	classifyMarketplaceConsent(context.Background())

	assert.Equal(t, appSettings.MarketplaceConsentImplied, appSettings.PluginSettings.MarketplaceConsent)
}
