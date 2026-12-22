package settings

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LDAP group names contain commas, so an escaped comma must not split a name,
// neither in a file written by hand nor after Nginx UI saved it again.
func TestOIDCAllowedGroupsKeepEscapedCommas(t *testing.T) {
	confPath := useIsolatedSettings(t)
	require.NoError(t, os.WriteFile(confPath, []byte(
		"[oidc]\nAutoCreateUser = true\nAllowedGroups = nginx-admins, cn=nginx\\,ou=groups\\,dc=example\\,dc=com\n"), 0o600))
	want := []string{"nginx-admins", "cn=nginx,ou=groups,dc=example,dc=com"}

	Init(confPath)
	assert.Equal(t, want, OIDCSettings.GetAllowedGroups())

	require.NoError(t, Update(func() { NodeSettings.Name = "node-1" }))
	OIDCSettings.AllowedGroups = nil
	Init(confPath)
	assert.Equal(t, want, OIDCSettings.GetAllowedGroups())
}

func TestOIDCAutoCreateNeedsAnAllowedGroup(t *testing.T) {
	assert.False(t, (&OIDC{}).AutoCreateEnabled())
	assert.False(t, (&OIDC{AllowedGroups: []string{"a"}}).AutoCreateEnabled())
	assert.False(t, (&OIDC{AutoCreateUser: true}).AutoCreateEnabled())
	assert.False(t, (&OIDC{AutoCreateUser: true, AllowedGroups: []string{"", " "}}).AutoCreateEnabled())
	assert.True(t, (&OIDC{AutoCreateUser: true, AllowedGroups: []string{" a "}}).AutoCreateEnabled())
	assert.True(t, (&OIDC{AutoCreateUser: true, AdminGroups: []string{"a"}}).AutoCreateEnabled())
	assert.False(t, (&OIDC{AdminGroups: []string{" "}}).ManagesRoles())
	assert.Equal(t, "groups", (&OIDC{GroupsClaim: " "}).GetGroupsClaim())
}
