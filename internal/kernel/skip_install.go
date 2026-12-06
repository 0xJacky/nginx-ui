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

	provisioned := false
	if errors.Is(err, gorm.ErrRecordNotFound) {
		provisioned = true
		// Create the initial user when the database is empty
		err = u.Create(&model.User{
			Model: model.Model{
				ID: 1,
			},
			Name:     pUser.Name,
			Password: string(pwd),
		})
	} else if user.Password == "" {
		provisioned = true
		// The initial user already exists but has no password, apply the
		// predefined credentials. This happens when InitUser created the empty
		// admin user before registerPredefinedUser runs.
		_, err = u.Where(u.ID.Eq(1)).Updates(&model.User{
			Name:     pUser.Name,
			Password: string(pwd),
		})
	}

	if err != nil {
		logger.Error(err)
		return
	}

	if provisioned {
		requireMFAForNewInstall()
	}
}

// requireMFAForNewInstall turns on "Require MFA for all users" when skip
// install provisions the first account, the same default the install wizard
// gives. Later boots find the account provisioned and never get here, so an
// operator's later choice stays. The environment variable opts out, and the
// demo keeps it off because enrolment is refused there.
func requireMFAForNewInstall() {
	if demo.Enabled() || settings.MFARequiredSetByEnv() || settings.AuthSettings.MFARequired {
		return
	}
	err := settings.Update(func() {
		settings.AuthSettings.MFARequired = settings.NewInstallMFARequired()
	})
	if err != nil {
		logger.Error("Failed to require MFA for the new installation:", err)
		return
	}
	logger.Info("Require MFA for all users is on for this new installation; set " +
		settings.MFARequiredEnv + "=false to opt out")
}
