package settings

import (
	"os"
	"strings"
)

type Auth struct {
	MFARequired                 bool     `json:"mfa_required"`
	MFARequiredForSSO           bool     `json:"mfa_required_for_sso"`
	IPWhiteList                 []string `json:"ip_white_list" binding:"omitempty,dive,ip|cidr|redacted" ini:",,allowshadow" protected:"true"`
	TrustedProxies              []string `json:"trusted_proxies" binding:"omitempty,dive,ip|cidr|redacted" ini:",,allowshadow" protected:"true"`
	BanThresholdMinutes         int      `json:"ban_threshold_minutes" binding:"min=1"`
	MaxAttempts                 int      `json:"max_attempts" binding:"min=1"`
	SecureSessionTimeoutMinutes int      `json:"secure_session_timeout_minutes" binding:"min=1"`
}

const DefaultSecureSessionTimeoutMinutes = 10

// MFARequiredEnv is the environment variable parsed into Auth.MFARequired.
var MFARequiredEnv = EnvPrefix + "AUTH_MFA_REQUIRED"

var AuthSettings = &Auth{
	BanThresholdMinutes:         10,
	MaxAttempts:                 10,
	SecureSessionTimeoutMinutes: DefaultSecureSessionTimeoutMinutes,
}

// MFARequiredSetByEnv reports whether the environment decides
// Auth.MFARequired. It is parsed on every boot and overrides app.ini. Both
// NGINX_UI_AUTH_MFA_REQUIRED and the unprefixed AUTH_MFA_REQUIRED that cosy
// also reads count; an empty value is ignored by the parser, so here too.
func MFARequiredSetByEnv() bool {
	for _, name := range settingEnvVars("auth", "MFARequired") {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return true
		}
	}
	return false
}

// NewInstallMFARequired is the "Require MFA for all users" policy a new
// installation starts with. It is on unless the environment sets it, so an
// existing app.ini, which is never passed through here, keeps its value.
func NewInstallMFARequired() bool {
	if MFARequiredSetByEnv() {
		return AuthSettings.MFARequired
	}
	return true
}
