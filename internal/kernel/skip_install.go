package kernel

import (
	"context"
	"errors"

	"github.com/0xJacky/Nginx-UI/internal/demo"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/caarlos0/env/v11"
	"github.com/google/uuid"
	"github.com/uozi-tech/cosy/logger"
	cSettings "github.com/uozi-tech/cosy/settings"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type predefinedUser struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func skipInstall() {
	logger.Info("Skip installation mode enabled")

	var nodeSecret string

	err := settings.Update(func() {
		if cSettings.AppSettings.JwtSecret == "" {
			cSettings.AppSettings.JwtSecret = uuid.New().String()
		}

		if settings.NodeSettings.Secret == "" {
			nodeSecret = uuid.New().String()
			settings.NodeSettings.Secret = nodeSecret
		}
	})
	if err != nil {
		stopIfUnstorable("JWT and node secrets", err)
		logger.Fatal(err)
	}

	if nodeSecret != "" {
		logger.Info("Generated legacy node API secret")
	}
}

func registerPredefinedUser(ctx context.Context) {
	// when skip installation mode is enabled, the predefined user will be created
	if !settings.NodeSettings.SkipInstallation {
		return
	}
	pUser := &predefinedUser{}

	err := env.ParseWithOptions(pUser, env.Options{
		Prefix:                "NGINX_UI_PREDEFINED_USER_",
		UseFieldNameByDefault: true,
	})

	if err != nil {
		logger.Fatal(err)
	}

	// No predefined credentials configured, nothing to do
	if pUser.Name == "" || pUser.Password == "" {
		return
	}

	u := query.User

	user, err := u.First()

	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		logger.Error(err)
		return
	}

	pwd, _ := bcrypt.GenerateFromPassword([]byte(pUser.Password), bcrypt.DefaultCost)

	notFound := errors.Is(err, gorm.ErrRecordNotFound)
	if !notFound && user.Password != "" {
		return
	}

	// InitUser always creates the empty admin first, so an empty password is
	// also how a new installation looks. An older deployment can still have
	// one (SSO-only admin, or one upgraded from before predefined users), so
	// only a database nobody has used counts as new. The policy is saved
	// before the credentials, so if writing the credentials fails, the next
	// boot still finds the empty password and the policy already on. A failed
	// policy save leaves MFA optional and is logged.
	if notFound {
		user = nil
	}
	if unusedDatabase(user) {
		requireMFAForNewInstall()
	}

	if notFound {
		// Create the initial user when the database is empty
		err = u.Create(&model.User{
			Model: model.Model{
				ID: 1,
			},
			Name:     pUser.Name,
			Password: string(pwd),
		})
	} else {
		// The initial user already exists but has no password, apply the
		// predefined credentials.
		_, err = u.Where(u.ID.Eq(1)).Updates(&model.User{
			Name:     pUser.Name,
			Password: string(pwd),
		})
	}

	if err != nil {
		logger.Error(err)
	}
}

// unusedDatabase reports whether the database holds nothing but the empty
// initial account (or no account at all): no other users, no second factor,
// no sessions or service tokens, and nothing managed yet. Any doubt answers
// false, leaving the policy as it is.
func unusedDatabase(initial *model.User) bool {
	if initial != nil && (initial.ID != 1 || initial.EnabledOTP()) {
		return false
	}
	db := model.UseDB()
	if db == nil {
		return false
	}
	for _, check := range []struct {
		model any
		where string
	}{
		{&model.User{}, "id <> 1"},
		{&model.Passkey{}, ""},
		{&model.AuthToken{}, ""},
		{&model.MCPServiceToken{}, ""},
		// Sessions expire and are deleted, so an SSO-only admin can leave
		// none behind. What it managed stays.
		{&model.Site{}, ""},
		{&model.Cert{}, ""},
		{&model.Node{}, ""},
		{&model.ConfigBackup{}, ""},
		{&model.Notification{}, ""},
		{&model.Stream{}, ""},
		{&model.Namespace{}, ""},
		{&model.DnsCredential{}, ""},
		{&model.AutoBackup{}, ""},
	} {
		var count int64
		tx := db.Unscoped().Model(check.model)
		if check.where != "" {
			tx = tx.Where(check.where)
		}
		if err := tx.Count(&count).Error; err != nil || count > 0 {
			return false
		}
	}
	return true
}

// requireMFAForNewInstall turns on "Require MFA for all users" when skip
// install provisions the first account of a new installation, the same
// default the install wizard gives. Later boots find the account provisioned
// and never get here, so an operator's later choice stays. The environment
// variable opts out, and the demo leaves the policy unchanged because
// enrolment is refused there.
func requireMFAForNewInstall() {
	if demo.Enabled() || settings.MFARequiredSetByEnv() || settings.AuthSettings.MFARequired {
		return
	}
	err := settings.Update(func() {
		settings.AuthSettings.MFARequired = settings.NewInstallMFARequired()
	})
	if err != nil {
		// Update only rolls back values app.ini cannot store. Keep the live
		// policy in line with what the next boot will load.
		settings.AuthSettings.MFARequired = false
		logger.Error("Failed to save Require MFA for all users for the new installation:", err)
		return
	}
	logger.Info("Require MFA for all users is on for this new installation; set " +
		settings.MFARequiredEnv + "=false to opt out")
}
