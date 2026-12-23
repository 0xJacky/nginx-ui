package model

import (
	"errors"
	"fmt"

	"github.com/0xJacky/Nginx-UI/internal/crypto"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/spf13/cast"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func init() {
	schema.RegisterSerializer("json[aes]", crypto.JSONAesSerializer{})
}

type RecoveryCode struct {
	Code     string `json:"code"`
	UsedTime *int64 `json:"used_time,omitempty"  gorm:"type:datetime;default:null"`
}

type RecoveryCodes struct {
	Codes                    []*RecoveryCode `json:"codes"`
	LastViewed               *int64          `json:"last_viewed,omitempty" gorm:"serializer:unixtime;type:datetime;default:null"`
	LastDownloaded           *int64          `json:"last_downloaded,omitempty" gorm:"serializer:unixtime;type:datetime;default:null"`
	LegacyRecoveryCodeUsedAt *int64          `json:"legacy_recovery_code_used_at,omitempty" gorm:"serializer:unixtime;type:datetime;default:null"`
}

// The roles of a user. An administrator may do everything. Any other value
// than UserRoleAdmin counts as read-only, see internal/middleware for what
// such a user may reach.
const (
	UserRoleAdmin    = "admin"
	UserRoleReadOnly = "read_only"
)

type User struct {
	Model

	Name            string        `json:"name" cosy:"add:max=255;update:omitempty,max=255;list:fussy;db_unique"`
	Password        string        `json:"-" cosy:"json:password;add:required,max=72,notrim;update:omitempty,max=72,notrim"`
	Status          bool          `json:"status" cosy:"update:omitempty" gorm:"default:1"`
	Role            string        `json:"role" cosy:"add:omitempty,oneof=admin read_only;update:omitempty,oneof=admin read_only" gorm:"type:varchar(16);not null;default:admin"`
	RoleSource      string        `json:"role_source" gorm:"-"`
	OTPSecret       []byte        `json:"-" gorm:"type:blob"`
	RecoveryCodes   RecoveryCodes `json:"-" gorm:"serializer:json[aes]"`
	EnabledTwoFA    bool          `json:"enabled_2fa" gorm:"-"`
	MFARequired     bool          `json:"mfa_required" cosy:"add:omitempty;update:omitempty" gorm:"not null;default:false"`
	MFAVersion      uint64        `json:"-" gorm:"not null;default:0"`
	MFAPolicySource string        `json:"mfa_policy_source" gorm:"-"`
	MFAPending      bool          `json:"mfa_pending" gorm:"-"`
	Language        string        `json:"language" gorm:"default:en"`
	// OIDCIssuer and OIDCSubject name the provider account a user was created
	// for on its first OIDC login. Both are empty for every other user.
	OIDCIssuer  string `json:"-" gorm:"column:oidc_issuer"`
	OIDCSubject string `json:"-" gorm:"column:oidc_subject"`
}

type AuthToken struct {
	UserID      uint64 `json:"user_id"`
	Token       string `json:"token" gorm:"index:idx_auth_tokens_token,length:191"`
	ShortToken  string `json:"short_token" gorm:"index:idx_auth_tokens_short_token,length:16"`
	SessionHash string `json:"-" gorm:"type:varchar(64);index:idx_auth_tokens_session_hash"`
	// BrowserHash is the hash of the session-binding cookie a short token was
	// issued to. A WebSocket handshake has to carry that cookie as well.
	BrowserHash string `json:"-" gorm:"type:varchar(64)"`
	// SecureSessionID is the two-factor session a short token stands for, so
	// that a WebSocket URL does not have to carry it.
	SecureSessionID string `json:"-" gorm:"type:varchar(36)"`
	ExpiredAt       int64  `json:"expired_at" gorm:"default:0"`
}

func (u *User) TableName() string {
	return "users"
}

func (u *User) AfterFind(tx *gorm.DB) error {
	enabled, err := u.enabled2FA(tx)
	if err != nil {
		return err
	}

	u.EnabledTwoFA = enabled
	u.RoleSource = u.roleSource()
	u.MFAPolicySource = u.MFAPolicy()
	u.MFAPending = u.MFAPolicySource != "optional" && !(u.EnabledOTP() || enabled && settings.WebAuthnSettings.Configured())
	return nil
}

// MFAPolicy keeps the requirement separate from credential enrollment.
func (u *User) MFAPolicy() string {
	if settings.AuthSettings.MFARequired {
		return "global"
	}
	if u.MFARequired {
		return "user"
	}
	return "optional"
}

// IsAdmin reports whether the user is an administrator. A user without a role
// is not one; the column defaults to administrator for users that existed
// before roles did.
func (u *User) IsAdmin() bool {
	return u.Role == UserRoleAdmin
}

// roleSource names who decides the role: "oidc" when the groups at the
// provider set it at every login, otherwise "local".
func (u *User) roleSource() string {
	if u.CreatedByOIDC() && settings.OIDCSettings.ManagesRoles() {
		return "oidc"
	}
	return "local"
}

// CreatedByOIDC reports whether the user was created for a provider account.
// Only that account may sign in to it through OIDC.
func (u *User) CreatedByOIDC() bool {
	return u.OIDCSubject != ""
}

// ProviderLoginOnly reports whether the user can start a login only at the
// OIDC provider. It holds until an administrator sets a local password.
func (u *User) ProviderLoginOnly() bool {
	return u.CreatedByOIDC() && u.Password == ""
}

func (u *User) EnabledOTP() bool {
	return len(u.OTPSecret) != 0
}

func (u *User) RecoveryCodeGenerated() bool {
	return len(u.RecoveryCodes.Codes) > 0
}

func (u *User) RecoveryCodesMigrationRequired() bool {
	return u.EnabledOTP() && !u.RecoveryCodeGenerated()
}

func (u *User) RecoveryCodeViewed() bool {
	return u.RecoveryCodes.LastViewed != nil
}

func (u *User) EnabledPasskey() (bool, error) {
	return u.enabledPasskey(UseDB())
}

func (u *User) enabledPasskey(tx *gorm.DB) (bool, error) {
	if u.ID == 0 {
		return false, nil
	}
	if tx == nil {
		return false, errors.New("database is not initialized")
	}

	var passkey Passkey
	result := tx.Session(&gorm.Session{NewDB: true}).
		Select("id").
		Where("user_id = ?", u.ID).
		Limit(1).
		Find(&passkey)
	if result.Error != nil {
		return false, fmt.Errorf("check whether user %d has a passkey: %w", u.ID, result.Error)
	}

	return result.RowsAffected > 0, nil
}

func (u *User) Enabled2FA() (bool, error) {
	return u.enabled2FA(UseDB())
}

func (u *User) enabled2FA(tx *gorm.DB) (bool, error) {
	if u.EnabledOTP() {
		return true, nil
	}

	return u.enabledPasskey(tx)
}

func (u *User) WebAuthnID() []byte {
	return []byte(cast.ToString(u.ID))
}

func (u *User) WebAuthnName() string {
	return u.Name
}

func (u *User) WebAuthnDisplayName() string {
	return u.Name
}

func (u *User) WebAuthnCredentials() (credentials []webauthn.Credential) {
	var passkeys []Passkey
	db.Where("user_id", u.ID).Find(&passkeys)
	for _, passkey := range passkeys {
		credentials = append(credentials, *passkey.Credential)
	}
	return
}
