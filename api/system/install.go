package system

import (
	"context"
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/demo"
	internalSystem "github.com/0xJacky/Nginx-UI/internal/system"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uozi-tech/cosy"
	cSettings "github.com/uozi-tech/cosy/settings"
	"golang.org/x/crypto/bcrypt"
)

func InstallLockCheck(c *gin.Context) {
	locked := internalSystem.InstallLockStatus()
	timeout := false

	if !locked {
		timeout = internalSystem.IsInstallTimeoutExceeded()
	}

	response := gin.H{
		"lock":    locked,
		"timeout": timeout,
	}
	// The wizard starts its "Require MFA for all users" switch from this.
	// Only shown before installation, never to anonymous callers afterwards.
	if !locked {
		response["mfa_required"] = installMFARequired(nil)
		response["mfa_required_env"] = settings.MFARequiredSetByEnv()
	}

	c.JSON(http.StatusOK, response)
}

// registerDefaultACMEUser registers the ACME account for the email entered
// during installation. Boot only registers it when nginx-ui starts, so without
// this the first issuance after installation would find no default user.
// Test seam.
var registerDefaultACMEUser = cert.InitRegister

type InstallJson struct {
	Email    string `json:"email" binding:"required,email"`
	Username string `json:"username" binding:"required,max=255"`
	Password string `json:"password" binding:"required,max=72,notrim"`
	// MFARequired turns on "Require MFA for all users". Omitted means on.
	MFARequired *bool `json:"mfa_required"`
}

// installMFARequired is the global MFA policy an installation saves. New
// installations require MFA unless the wizard switch or the environment
// turns it off. The environment wins, as it overrides app.ini on every boot.
// The demo leaves the value unchanged: enrolment is refused there and nobody
// could sign in.
func installMFARequired(requested *bool) bool {
	if demo.Enabled() || settings.MFARequiredSetByEnv() {
		return settings.AuthSettings.MFARequired
	}
	if requested != nil {
		return *requested
	}
	return settings.NewInstallMFARequired()
}

func InstallNginxUI(c *gin.Context) {
	// Visit this api after installed is forbidden
	if internalSystem.InstallLockStatus() {
		cosy.ErrHandler(c, internalSystem.ErrInstalled)
		return
	}

	// Check if installation time limit (10 minutes) is exceeded
	if internalSystem.IsInstallTimeoutExceeded() {
		cosy.ErrHandler(c, internalSystem.ErrInstallTimeout)
		return
	}

	var json InstallJson
	ok := cosy.BindAndValid(c, &json)
	if !ok {
		return
	}

	err := settings.Update(func() {
		cSettings.AppSettings.JwtSecret = uuid.New().String()
		settings.NodeSettings.Secret = uuid.New().String()
		settings.CertSettings.Email = json.Email
		settings.AuthSettings.MFARequired = installMFARequired(json.MFARequired)
	})
	if err != nil {
		api.SettingsSaveError(c, err)
		return
	}

	pwd, err := bcrypt.GenerateFromPassword([]byte(json.Password), bcrypt.DefaultCost)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	u := query.User
	_, err = u.Where(u.ID.Eq(1)).Updates(&model.User{
		Name:     json.Username,
		Password: string(pwd),
	})

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if err := internalSystem.ConsumeInstallSecret(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Registration talks to the CA, which may be slow or unreachable: run it
	// in the background so it never delays the install response. Failures
	// are logged, and issuance registers the user lazily if it is missing.
	go registerDefaultACMEUser(context.Background())

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}
