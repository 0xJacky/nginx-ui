package plugin

import (
	"context"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A catalog entry's author key makes its package community trust, which a
// service token may not install even from the marketplace.
func TestDelegatedMarketplaceInstallRefusesTheCatalogKey(t *testing.T) {
	manager := newTestManager(t)
	server := newCatalogServer(t)
	useMarketplace(t, server.catalogURL())
	settings.PluginSettings.DeveloperMode = false

	public, private := newSigningKey(t)
	server.publish(t, marketplaceManifest("com.example.alpha", "1.0.0"), &private, func(entry *CatalogEntry, _ *CatalogRelease) {
		entry.AuthorPublicKey = encodeKey(t, public)
	})

	_, err := manager.Marketplace().Install(context.Background(), "com.example.alpha", "", "",
		InstallOptions{Enable: true, Delegated: true})
	assertPluginError(t, err, ErrDelegatedTrust)
	_, err = manager.Get("com.example.alpha")
	assert.Error(t, err)

	// An administrator installs the same release as community trust.
	info, err := manager.Marketplace().Install(context.Background(), "com.example.alpha", "", "",
		InstallOptions{Enable: true})
	require.NoError(t, err)
	assert.Equal(t, TrustCommunity, info.Trust)
}

// A dependency the marketplace pulls in for a service token is held to the
// same limits: an official package installs, its permissions wait.
func TestDelegatedMarketplaceInstallWithholdsDependencyApproval(t *testing.T) {
	manager := newTestManager(t)
	server := newCatalogServer(t)
	useMarketplace(t, server.catalogURL())
	settings.PluginSettings.DeveloperMode = false
	signer := useOfficialKey(t)

	base := marketplaceManifest("com.example.base", "1.2.0")
	base.Permissions = []string{protocol.PermissionKV}
	dependent := marketplaceManifest("com.example.dependent", "1.0.0")
	dependent.Requires = []protocol.ManifestRequirement{{ID: "com.example.base", Version: "^1.0.0"}}
	server.publish(t, base, signer, nil)
	server.publish(t, dependent, signer, nil)

	info, err := manager.Marketplace().Install(context.Background(), "com.example.dependent", "", "",
		InstallOptions{Enable: true, Delegated: true})
	require.NoError(t, err)
	assert.Equal(t, TrustOfficial, info.Trust)
	assert.True(t, info.Enabled)

	dependency, err := manager.Get("com.example.base")
	require.NoError(t, err)
	assert.False(t, dependency.Enabled, "the dependency's permissions wait for an administrator")
	assert.Equal(t, StatusNeedsApproval, dependency.Status)

	// The implicit first-enable approval does not apply to it either.
	_, err = manager.EnableWith(context.Background(), "com.example.base", EnableOptions{Delegated: true})
	assertPluginError(t, err, ErrPermissionApprovalRequired)
	_, err = manager.EnableWith(context.Background(), "com.example.base", EnableOptions{Delegated: true, ApprovePermissions: true})
	assertPluginError(t, err, ErrPermissionApprovalRequired)

	// An administrator approves it.
	enabled, err := manager.EnableWith(context.Background(), "com.example.base", EnableOptions{ApprovePermissions: true})
	require.NoError(t, err)
	assert.True(t, enabled.Enabled)
}
