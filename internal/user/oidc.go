package user

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

const maxUsernameLength = 255

// OIDCIdentity is what a verified ID token says about the account signing in.
type OIDCIdentity struct {
	Issuer  string
	Subject string
	// Username is the value of the identifier claim.
	Username string
	// UnverifiedEmail reports that Username is an email address the provider
	// did not verify, which only TrustUnverifiedEmail lets through.
	UnverifiedEmail bool
	Groups          []string
}

// OIDCLoginRefused is a refusal the person signing in is told about.
type OIDCLoginRefused string

func (r OIDCLoginRefused) Error() string {
	return string(r)
}

const (
	ErrOIDCGroupNotAllowed  OIDCLoginRefused = "Your account is not in a group that may use Nginx UI"
	ErrOIDCUserDeleted      OIDCLoginRefused = "This Nginx UI user was deleted"
	ErrOIDCAccountMismatch  OIDCLoginRefused = "This Nginx UI user belongs to a different provider account"
	ErrOIDCNotCasdoor       OIDCLoginRefused = "This Nginx UI user was created by OIDC and cannot sign in through Casdoor"
	ErrOIDCUsernameConflict OIDCLoginRefused = "An Nginx UI user with a similar name already exists"
	ErrOIDCUsernameInvalid  OIDCLoginRefused = "The provider sent a username that cannot be used in Nginx UI"
	ErrOIDCEmailUnverified  OIDCLoginRefused = "No Nginx UI user can be created from an unverified email address"
)

// ResolveOIDCUser returns the local user an OIDC login signs in to, creating
// it when the operator allowed that. gorm.ErrRecordNotFound means there is no
// such user and none may be created.
//
// A user created here is bound to the issuer and subject of the token. That
// account finds it again whatever its username has become, so renaming the
// account does not get around a disabled or deleted user, and no other
// account gets in by taking over the username. Every other user is matched
// by name only. Whether the user is disabled is left to IssueLoginToken.
func ResolveOIDCUser(identity OIDCIdentity) (*model.User, error) {
	db := model.UseDB()
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	loginRecordMutex.Lock()
	defer loginRecordMutex.Unlock()

	var u *model.User
	previousRole := ""
	err := db.Transaction(func(tx *gorm.DB) (err error) {
		u, err = resolveOIDCUser(tx, identity)
		if err != nil {
			return err
		}
		previousRole = u.Role
		return updateOIDCRole(tx, u, identity)
	})
	if err != nil {
		return nil, err
	}
	if u.Role != previousRole {
		logger.Info("[OIDC] changed the role of user", u.ID, u.Name, "to", u.Role)
		InvalidateUserCache(u.ID)
		// Open WebSockets were authorized with the previous role.
		CloseMFAConnections(u.ID)
	}
	return u, nil
}

// updateOIDCRole gives a user created by OIDC the role its groups stand for.
// It does so at every login while AdminGroups is set; without it, and for
// users an administrator added, the role is managed in Nginx UI.
func updateOIDCRole(tx *gorm.DB, u *model.User, identity OIDCIdentity) error {
	if !u.CreatedByOIDC() || !settings.OIDCSettings.ManagesRoles() || !u.Status {
		return nil
	}
	err := tx.Transaction(func(tx *gorm.DB) error {
		return SetRole(tx, u, oidcRole(identity.Groups))
	})
	if errors.Is(err, ErrLastAdmin) {
		logger.Warn("[OIDC] user", u.ID, u.Name, "left the admin groups but stays an administrator, because no other enabled one exists")
		return nil
	}
	return err
}

func oidcRole(groups []string) string {
	if anyGroup(groups, settings.OIDCSettings.GetAdminGroups()) {
		return model.UserRoleAdmin
	}
	return model.UserRoleReadOnly
}

func resolveOIDCUser(tx *gorm.DB, identity OIDCIdentity) (*model.User, error) {
	allowed := oidcGroupAllowed(identity.Groups)

	if identity.Subject != "" {
		bound, err := findOIDCUser(tx.Unscoped().
			Where("oidc_issuer = ? AND oidc_subject = ?", identity.Issuer, identity.Subject))
		if err != nil {
			return nil, err
		}
		if bound != nil {
			if isDeleted(bound) {
				return nil, ErrOIDCUserDeleted
			}
			// The group is what gave the account its user, so leaving the
			// group ends the access as well.
			if !allowed {
				return nil, ErrOIDCGroupNotAllowed
			}
			return bound, nil
		}
	}

	named, err := findOIDCUser(tx.Where("name = ?", identity.Username))
	if err != nil {
		return nil, err
	}
	if named != nil {
		if named.CreatedByOIDC() {
			return nil, ErrOIDCAccountMismatch
		}
		return named, nil
	}

	if !settings.OIDCSettings.AutoCreateEnabled() {
		return nil, gorm.ErrRecordNotFound
	}
	if !allowed {
		return nil, ErrOIDCGroupNotAllowed
	}
	return createOIDCUser(tx, identity)
}

func createOIDCUser(tx *gorm.DB, identity OIDCIdentity) (*model.User, error) {
	// Whoever can enter any address at the provider could otherwise occupy
	// the user of its owner and add a passkey to it before the owner signs in.
	if identity.UnverifiedEmail {
		return nil, ErrOIDCEmailUnverified
	}
	if identity.Subject == "" || !validOIDCUsername(identity.Username) {
		return nil, ErrOIDCUsernameInvalid
	}

	// The exact name is only taken by a deleted user here. Names that differ
	// in case alone are refused, since administrators could not tell the
	// users apart.
	similar, err := findOIDCUser(tx.Unscoped().Where("LOWER(name) = LOWER(?)", identity.Username))
	if err != nil {
		return nil, err
	}
	if similar != nil {
		if isDeleted(similar) {
			return nil, ErrOIDCUserDeleted
		}
		return nil, ErrOIDCUsernameConflict
	}

	// No password: user.Login refuses an account without one.
	created := &model.User{
		Name:        identity.Username,
		Status:      true,
		Role:        oidcRole(identity.Groups),
		OIDCIssuer:  identity.Issuer,
		OIDCSubject: identity.Subject,
	}
	if err := tx.Create(created).Error; err != nil {
		return nil, err
	}
	logger.Info("[OIDC] created user", created.ID, created.Name, "with role", created.Role)

	// Read it back for the column defaults and the MFA policy.
	u := &model.User{}
	if err := tx.First(u, created.ID).Error; err != nil {
		return nil, err
	}
	return u, nil
}

// findOIDCUser returns the first user the query matches, or nil.
func findOIDCUser(tx *gorm.DB) (*model.User, error) {
	u := &model.User{}
	err := tx.First(u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func isDeleted(u *model.User) bool {
	return u.DeletedAt != nil && u.DeletedAt.Valid
}

// oidcGroupAllowed reports whether the groups give access at all. Being an
// administrator includes that.
func oidcGroupAllowed(groups []string) bool {
	return anyGroup(groups, settings.OIDCSettings.GetAllowedGroups()) ||
		anyGroup(groups, settings.OIDCSettings.GetAdminGroups())
}

func anyGroup(groups, wanted []string) bool {
	return slices.ContainsFunc(groups, func(group string) bool {
		return slices.Contains(wanted, group)
	})
}

// validOIDCUsername refuses names that would look like another one in the
// user list or that the user form could not save.
func validOIDCUsername(name string) bool {
	return name != "" &&
		utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= maxUsernameLength &&
		strings.TrimSpace(name) == name &&
		!strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}
