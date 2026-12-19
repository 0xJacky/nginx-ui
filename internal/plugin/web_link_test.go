package plugin

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebLinkKeepsOnlyHTTPLinks(t *testing.T) {
	kept := []string{
		"https://example.com",
		"https://example.com/plugin?tab=readme#install",
		"http://example.com:8080/",
		"HTTPS://Example.com/",
	}
	for _, link := range kept {
		assert.Equal(t, link, webLink(link), link)
	}
	assert.Equal(t, "https://example.com/", webLink("  https://example.com/\n"))

	dropped := []string{
		"",
		"javascript:alert(document.cookie)",
		"JavaScript:alert(1)",
		" javascript:alert(1)",
		"java\tscript:alert(1)",
		"javascript://example.com/%0aalert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"//example.com/",
		"/plugins",
		"example.com",
		"https:///missing-host",
		"https://exa mple.com/",
	}
	for _, link := range dropped {
		assert.Empty(t, webLink(link), link)
	}
}

func TestMarketplaceCatalogDropsLinksABrowserMustNotOpen(t *testing.T) {
	manager := newTestManager(t)
	server := newCatalogServer(t)
	useMarketplace(t, server.catalogURL())

	server.publish(t, marketplaceManifest("com.example.alpha", "1.0.0"), nil, func(entry *CatalogEntry, release *CatalogRelease) {
		entry.HomepageURL = "javascript:alert(document.cookie)"
		entry.RepositoryURL = "data:text/html,<script>alert(1)</script>"
		release.ReleaseNotesURL = "JavaScript:alert(1)"
	})
	server.publish(t, marketplaceManifest("com.example.beta", "1.0.0"), nil, func(entry *CatalogEntry, release *CatalogRelease) {
		entry.HomepageURL = "https://example.com/beta"
		entry.RepositoryURL = "https://github.com/example/beta"
		release.ReleaseNotesURL = "https://example.com/beta/releases/1.0.0"
	})

	entries, err := manager.Marketplace().Catalog(context.Background(), true)
	require.NoError(t, err)

	alpha := findEntry(entries, "com.example.alpha", "")
	require.NotNil(t, alpha)
	assert.Empty(t, alpha.HomepageURL)
	assert.Empty(t, alpha.RepositoryURL)
	require.Len(t, alpha.Releases, 1)
	assert.Empty(t, alpha.Releases[0].ReleaseNotesURL)
	require.NotNil(t, alpha.InstallableRelease)
	assert.Empty(t, alpha.InstallableRelease.ReleaseNotesURL)

	beta := findEntry(entries, "com.example.beta", "")
	require.NotNil(t, beta)
	assert.Equal(t, "https://example.com/beta", beta.HomepageURL)
	assert.Equal(t, "https://github.com/example/beta", beta.RepositoryURL)
	assert.Equal(t, "https://example.com/beta/releases/1.0.0", beta.Releases[0].ReleaseNotesURL)
}

func TestInfoDropsAHomepageABrowserMustNotOpen(t *testing.T) {
	m := newTestManager(t)

	unsafe := pluginManifest("official.alpha")
	unsafe.HomepageURL = "javascript:alert(document.cookie)"
	writePluginDir(t, filepath.Join(m.Dir(), "official.alpha"), unsafe)
	safe := pluginManifest("official.beta")
	safe.HomepageURL = "https://example.com/beta"
	writePluginDir(t, filepath.Join(m.Dir(), "official.beta"), safe)
	require.NoError(t, m.LoadOffline(context.Background()))

	infos := m.List()
	alpha, ok := infoOfID(infos, "official.alpha")
	require.True(t, ok)
	assert.Empty(t, alpha.HomepageURL)
	beta, ok := infoOfID(infos, "official.beta")
	require.True(t, ok)
	assert.Equal(t, "https://example.com/beta", beta.HomepageURL)
}
