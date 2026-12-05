package mcp

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"gorm.io/gorm"
)

const ServiceTokenPrincipalKey = "ServiceTokenPrincipal"

var errServiceTokenCreatorInactive = errors.New("service token creator is not an active user")

type ServiceTokenPrincipal struct {
	PublicID  string
	Name      string
	Scopes    []string
	CreatorID uint64
}

func (principal *ServiceTokenPrincipal) HasScope(scope string) bool {
	if principal == nil {
		return false
	}
	if slices.Contains(principal.Scopes, scope) {
		return true
	}
	switch scope {
	case model.MCPTokenScopeRead:
		return slices.Contains(principal.Scopes, model.MCPTokenScopeWrite)
	case model.APITokenScopeRead:
		return slices.Contains(principal.Scopes, model.APITokenScopeWrite)
	default:
		return false
	}
}

func CreateServiceToken(name string, scopes []string, expiresAt *time.Time, creatorID uint64) (*model.MCPServiceToken, string, error) {
	if model.UseDB() == nil {
		return nil, "", errors.New("database unavailable")
	}
	normalizedScopes, err := normalizeServiceTokenScopes(scopes)
	if err != nil {
		return nil, "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", errors.New("token name is required")
	}
	if utf8.RuneCountInString(name) > 64 {
		return nil, "", errors.New("token name must not exceed 64 characters")
	}
	if expiresAt != nil && !expiresAt.After(time.Now()) {
		return nil, "", errors.New("token expiry must be in the future")
	}

	publicID, secret, err := generateServiceTokenParts()
	if err != nil {
		return nil, "", err
	}
	verifier, err := serviceTokenVerifier(publicID, secret)
	if err != nil {
		return nil, "", err
	}
	record := &model.MCPServiceToken{
		PublicID:  publicID,
		Name:      name,
		Verifier:  verifier,
		Scopes:    normalizedScopes,
		ExpiresAt: expiresAt,
		CreatorID: creatorID,
	}
	// The token is inserted before the creator is checked, in one
	// transaction: the insert takes the write lock first, so a disable or
	// delete of the creator either commits before the check sees it or waits
	// and then revokes the new token with the others.
	err = model.UseDB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(record).Error; err != nil {
			return err
		}
		active, err := serviceTokenCreatorActive(tx, creatorID)
		if err != nil {
			return err
		}
		if !active {
			return errServiceTokenCreatorInactive
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return record, formatServiceToken(publicID, secret), nil
}

func RotateServiceToken(publicID string) (*model.MCPServiceToken, string, error) {
	database := model.UseDB()
	if database == nil {
		return nil, "", errors.New("database unavailable")
	}
	var record model.MCPServiceToken
	if err := database.Where(
		"public_id = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)",
		publicID,
		time.Now(),
	).First(&record).Error; err != nil {
		return nil, "", err
	}
	_, secret, err := generateServiceTokenParts()
	if err != nil {
		return nil, "", err
	}
	verifier, err := serviceTokenVerifier(record.PublicID, secret)
	if err != nil {
		return nil, "", err
	}
	if err := database.Model(&record).Updates(map[string]any{
		"verifier":     verifier,
		"last_used_at": nil,
	}).Error; err != nil {
		return nil, "", err
	}
	record.Verifier = verifier
	record.LastUsedAt = nil
	return &record, formatServiceToken(record.PublicID, secret), nil
}

func RevokeServiceToken(publicID string) error {
	now := time.Now()
	result := model.UseDB().Model(&model.MCPServiceToken{}).
		Where("public_id = ? AND revoked_at IS NULL", publicID).
		Update("revoked_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// RevokeServiceTokensByCreator revokes every service token a user created. A
// token carries the authority of the administrator who issued it, so it ends
// with that account: callers that disable, delete, enable or recover a user
// pass the transaction of that change, and the tokens stay revoked when the
// account becomes active again.
func RevokeServiceTokensByCreator(tx *gorm.DB, creatorID uint64) error {
	if tx == nil {
		return errors.New("database unavailable")
	}
	// A new session keeps the transaction but drops the conditions and the
	// Unscoped flag the caller's statement may carry.
	return tx.Session(&gorm.Session{NewDB: true}).Model(&model.MCPServiceToken{}).
		Where("creator_id = ? AND revoked_at IS NULL", creatorID).
		Update("revoked_at", time.Now()).Error
}

// serviceTokenCreatorActive reports whether the user who created a service
// token is enabled and has not been deleted. A disabled, soft deleted or
// permanently deleted user matches no row, and so does a token without a
// creator. Like the session check, it reads the database on every call, so a
// change made by another process is seen at once.
func serviceTokenCreatorActive(tx *gorm.DB, creatorID uint64) (bool, error) {
	if creatorID == 0 {
		return false, nil
	}
	var creator struct{ ID uint64 }
	err := tx.Model(&model.User{}).Select("id").
		Where("id = ? AND status = ?", creatorID, true).Take(&creator).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func VerifyServiceToken(rawToken string, now time.Time) (*ServiceTokenPrincipal, error) {
	publicID, secret, err := parseServiceToken(rawToken)
	if err != nil {
		return nil, err
	}
	database := model.UseDB()
	if database == nil {
		return nil, errors.New("database unavailable")
	}
	var record model.MCPServiceToken
	if err := database.Where("public_id = ? AND revoked_at IS NULL", publicID).First(&record).Error; err != nil {
		return nil, errors.New("service token is invalid")
	}
	if record.ExpiresAt != nil && !record.ExpiresAt.After(now) {
		return nil, errors.New("service token is expired")
	}
	expected, err := serviceTokenVerifier(publicID, secret)
	if err != nil {
		return nil, err
	}
	if len(record.Verifier) != len(expected) || subtle.ConstantTimeCompare(record.Verifier, expected) != 1 {
		return nil, errors.New("service token is invalid")
	}
	// The token is only as valid as the account that issued it. The check
	// follows the secret comparison, so only the holder of a real token
	// learns anything about the creator.
	active, err := serviceTokenCreatorActive(database, record.CreatorID)
	if err != nil {
		return nil, errors.New("service token creator is unavailable")
	}
	if !active {
		// Revoke the token for good, as the session check deletes the
		// sessions of a disabled user: the account may have been changed by
		// another process, and enabling it later must not revive the token.
		// It is refused whether or not this write succeeds.
		_ = database.Model(&record).Update("revoked_at", now).Error
		return nil, errServiceTokenCreatorInactive
	}
	if err := database.Model(&record).Update("last_used_at", now).Error; err != nil {
		return nil, err
	}
	return &ServiceTokenPrincipal{
		PublicID:  record.PublicID,
		Name:      record.Name,
		Scopes:    append([]string(nil), record.Scopes...),
		CreatorID: record.CreatorID,
	}, nil
}

func generateServiceTokenParts() (string, string, error) {
	publicIDBytes := make([]byte, 12)
	secretBytes := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, publicIDBytes); err != nil {
		return "", "", err
	}
	if _, err := io.ReadFull(rand.Reader, secretBytes); err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(publicIDBytes),
		base64.RawURLEncoding.EncodeToString(secretBytes), nil
}

func formatServiceToken(publicID, secret string) string {
	return "nui_pat_" + publicID + "_" + secret
}

func parseServiceToken(rawToken string) (string, string, error) {
	const prefix = "nui_pat_"
	const publicIDLength = 16

	rawToken = strings.TrimSpace(rawToken)
	separatorIndex := len(prefix) + publicIDLength
	if len(rawToken) != separatorIndex+1+43 || !strings.HasPrefix(rawToken, prefix) ||
		rawToken[separatorIndex] != '_' {
		return "", "", errors.New("service token is invalid")
	}
	publicID := rawToken[len(prefix):separatorIndex]
	secret := rawToken[separatorIndex+1:]
	if !validServiceTokenPart(publicID, publicIDLength) || !validServiceTokenPart(secret, 43) {
		return "", "", errors.New("service token is invalid")
	}
	return publicID, secret, nil
}

func validServiceTokenPart(value string, expectedLength int) bool {
	if len(value) != expectedLength {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') ||
			char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

func serviceTokenVerifier(publicID, secret string) ([]byte, error) {
	rootSecret := strings.TrimSpace(settings.CryptoSettings.Secret)
	instanceID := strings.TrimSpace(settings.NodeSettings.InstanceID)
	if rootSecret == "" || instanceID == "" {
		return nil, errors.New("service token verifier key is unavailable")
	}
	key, err := hkdf.Key(sha256.New, []byte(rootSecret), []byte(instanceID), "nginx-ui/mcp-service-token/hmac-sha256/v1", 32)
	if err != nil {
		return nil, fmt.Errorf("derive MCP service token verifier key: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("nui_pat_"))
	_, _ = mac.Write([]byte(publicID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(secret))
	return mac.Sum(nil), nil
}

func normalizeServiceTokenScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, errors.New("at least one service token scope is required")
	}
	seen := make(map[string]struct{}, len(scopes))
	result := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope != model.MCPTokenScopeRead && scope != model.MCPTokenScopeWrite &&
			scope != model.APITokenScopeRead && scope != model.APITokenScopeWrite {
			return nil, fmt.Errorf("unsupported service token scope %q", scope)
		}
		if _, exists := seen[scope]; exists {
			continue
		}
		seen[scope] = struct{}{}
		result = append(result, scope)
	}
	slices.Sort(result)
	return result, nil
}
