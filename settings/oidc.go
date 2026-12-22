package settings

import (
	"slices"
	"strings"
)

// DefaultOIDCGroupsClaim is the claim AllowedGroups is matched against when
// GroupsClaim is empty.
const DefaultOIDCGroupsClaim = "groups"

type OIDC struct {
	ClientId     string `json:"client_id" protected:"true"`
	ClientSecret string `json:"client_secret" protected:"true" sensitive:"true"`
	Endpoint     string `json:"endpoint" protected:"true"`
	RedirectUri  string `json:"redirect_uri" protected:"true"`
	Scopes       string `json:"scopes" protected:"true"`
	Identifier   string `json:"identifier" protected:"true"`
	// TrustUnverifiedEmail accepts the email claim as an account identifier
	// even when the provider does not assert email_verified=true. Only enable
	// it for providers that never emit email_verified but control the address.
	TrustUnverifiedEmail bool `json:"trust_unverified_email" protected:"true"`
	// AutoCreateUser creates a local user on the first login of a provider
	// account that has none. It has no effect while both group lists are empty.
	AutoCreateUser bool `json:"auto_create_user" protected:"true"`
	// GroupsClaim is the ID token claim that lists the groups of the account.
	GroupsClaim string `json:"groups_claim" protected:"true"`
	// AllowedGroups are the groups whose members get a local user.
	AllowedGroups []string `json:"allowed_groups" protected:"true"`
	// AdminGroups are the groups whose members are administrators. They need
	// not be repeated in AllowedGroups. Other created users are read-only.
	AdminGroups []string `json:"admin_groups" protected:"true"`
}

var OIDCSettings = &OIDC{}

// GetGroupsClaim returns the claim that lists the groups of an account.
func (o *OIDC) GetGroupsClaim() string {
	if claim := strings.TrimSpace(o.GroupsClaim); claim != "" {
		return claim
	}
	return DefaultOIDCGroupsClaim
}

// GetAllowedGroups returns the configured groups without blank entries, so a
// stray separator cannot match an account whose claim holds an empty string.
func (o *OIDC) GetAllowedGroups() []string {
	return configuredGroups(o.AllowedGroups)
}

// GetAdminGroups returns the groups whose members are administrators.
func (o *OIDC) GetAdminGroups() []string {
	return configuredGroups(o.AdminGroups)
}

// ManagesRoles reports whether the groups of an account decide the role of
// the user created for it, instead of an administrator.
func (o *OIDC) ManagesRoles() bool {
	return len(o.GetAdminGroups()) > 0
}

func configuredGroups(groups []string) []string {
	configured := make([]string, 0, len(groups))
	for _, group := range groups {
		if group = strings.TrimSpace(group); group != "" && !slices.Contains(configured, group) {
			configured = append(configured, group)
		}
	}
	return configured
}

// AutoCreateEnabled reports whether a first login may create a user. Without
// a group everyone the provider knows would get one, so the option stays off
// then.
func (o *OIDC) AutoCreateEnabled() bool {
	return o.AutoCreateUser && (len(o.GetAllowedGroups()) > 0 || o.ManagesRoles())
}
