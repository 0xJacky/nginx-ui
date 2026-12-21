package cache

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withholdKeyFiles stands in for the config package's secret file rule.
func withholdKeyFiles(t *testing.T) {
	t.Helper()
	SetContentWithheldRule(func(path string, _ []byte) bool {
		return filepath.Ext(path) == ".key"
	})
	t.Cleanup(func() { SetContentWithheldRule(nil) })
}

func searchResults(t *testing.T, indexer *SearchIndexer, query string) map[string]SearchResult {
	t.Helper()
	results, err := indexer.Search(context.Background(), query, 100)
	require.NoError(t, err)
	byName := make(map[string]SearchResult, len(results))
	for _, result := range results {
		byName[result.Document.Name] = result
	}
	return byName
}

// A file the rule withholds is found by its name and path, never by its text
// or the ports its text lists, and the index does not keep that text.
func TestSearchIndexKeepsWithheldFilesByNameAndPathOnly(t *testing.T) {
	withholdKeyFiles(t)
	indexer := newTestSearchIndexer(t, 1<<20)
	indexTestDocs(t, indexer,
		SearchDocument{Name: "site.key", Path: "/etc/nginx/ssl/site.key", Type: "config", Content: "withheld-text;\nlisten 8443;\n"},
		SearchDocument{Name: "app.conf", Path: "/etc/nginx/conf.d/app.conf", Type: "config", Content: "ordinary-text;\nlisten 8081;\n"},
	)

	assert.Empty(t, searchResults(t, indexer, "withheld-text"))
	assert.Empty(t, searchResults(t, indexer, "8443"))
	assert.Empty(t, searchResults(t, indexer, "withheld-text listen"))
	assert.Contains(t, searchResults(t, indexer, "site.key"), "site.key")
	assert.Contains(t, searchResults(t, indexer, "ssl"), "site.key")
	assert.Contains(t, searchResults(t, indexer, "ordinary-text"), "app.conf")
	assert.Contains(t, searchResults(t, indexer, "8081"), "app.conf")

	indexer.indexMutex.RLock()
	defer indexer.indexMutex.RUnlock()
	assert.Empty(t, indexer.docs["/etc/nginx/ssl/site.key"].lowerContent)
	assert.Zero(t, indexer.docs["/etc/nginx/ssl/site.key"].contentSize)
}

// Re-indexing follows the file: content that turns secret is dropped, even
// when the text itself is unchanged, and content that stops being secret is
// indexed again.
func TestSearchIndexFollowsWithheldContentChanges(t *testing.T) {
	held := map[string]bool{}
	SetContentWithheldRule(func(path string, _ []byte) bool { return held[path] })
	t.Cleanup(func() { SetContentWithheldRule(nil) })
	indexer := newTestSearchIndexer(t, 1<<20)
	doc := SearchDocument{Name: "app.conf", Path: "/etc/nginx/conf.d/app.conf", Type: "config", Content: "first-text"}

	indexTestDocs(t, indexer, doc)
	assert.Contains(t, searchResults(t, indexer, "first-text"), "app.conf")

	held[doc.Path] = true
	indexTestDocs(t, indexer, doc)
	assert.Empty(t, searchResults(t, indexer, "first-text"))

	held[doc.Path] = false
	doc.Content = "second-text"
	indexTestDocs(t, indexer, doc)
	assert.Contains(t, searchResults(t, indexer, "second-text"), "app.conf")
}

// A port both the name and the content hold is a match on the name.
func TestSearchResultsTellPortInNameFromContent(t *testing.T) {
	indexer := newTestSearchIndexer(t, 1<<20)
	indexTestDocs(t, indexer,
		SearchDocument{Name: "app-8443.conf", Path: "/etc/nginx/sites-available/app-8443.conf", Content: "server { listen 8443; }"},
	)
	results := searchResults(t, indexer, "8443")
	require.Contains(t, results, "app-8443.conf")
	assert.False(t, results["app-8443.conf"].MatchedContent)
}

// Results tell a match on the content, its text or listen ports, from a match
// on the name or path, so a caller can leave out content it may not read.
func TestSearchResultsTellContentMatches(t *testing.T) {
	indexer := newTestSearchIndexer(t, 1<<20)
	indexTestDocs(t, indexer,
		SearchDocument{Name: "shop.conf", Path: "/etc/nginx/sites-available/shop.conf", Content: "server { listen 8443; proxy_pass http://backend.internal; }"},
	)

	for _, tt := range []struct {
		query   string
		content bool
	}{
		{"shop.conf", false},
		{"shop", false},
		{"shpo", false},
		{"sites-available", false},
		{"sites-available shop", false},
		{"backend.internal", true},
		{"8443", true},
		{"port:8443", true},
		{"proxy_pass backend", true},
		{"sites-available backend", true},
	} {
		t.Run(tt.query, func(t *testing.T) {
			results := searchResults(t, indexer, tt.query)
			require.Contains(t, results, "shop.conf")
			assert.Equal(t, tt.content, results["shop.conf"].MatchedContent)
		})
	}
}
