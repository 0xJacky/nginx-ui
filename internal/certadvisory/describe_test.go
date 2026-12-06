package certadvisory

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEveryRuleHasADescription(t *testing.T) {
	for _, rule := range Rules() {
		description, ok := Describe(rule.ID)
		require.True(t, ok, "%s has no description", rule.ID)
		assert.NotEmpty(t, description.Title, rule.ID)
		assert.NotEmpty(t, description.Summary, rule.ID)
		assert.NotEmpty(t, description.Action, rule.ID)
	}
	assert.Len(t, descriptions, len(registry), "descriptions of rules that are not registered")

	_, ok := Describe("unknown")
	assert.False(t, ok)
}

func TestDocsURL(t *testing.T) {
	assert.Equal(t, "must-staple-unsupported", DocsAnchor(RuleMustStapleUnsupported))
	assert.Equal(t, "https://nginxui.com/guide/cert-migration#renewal-interval-too-long", DocsURL(RuleRenewalIntervalTooLong))
}

// TestMigrationGuideHasASectionPerRule keeps the documentation in step with
// the registry: the web interface and the command line link every rule to
// its section by anchor, in every language.
func TestMigrationGuideHasASectionPerRule(t *testing.T) {
	for _, page := range []string{
		"docs/guide/cert-migration.md",
		"docs/zh_CN/guide/cert-migration.md",
		"docs/zh_TW/guide/cert-migration.md",
	} {
		content, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(page)))
		require.NoError(t, err, page)
		for _, rule := range Rules() {
			heading := regexp.MustCompile(`(?m)^#{2,6} .*\{#` + regexp.QuoteMeta(DocsAnchor(rule.ID)) + `\}\s*$`)
			assert.True(t, heading.Match(content), "%s has no heading with the anchor {#%s}", page, DocsAnchor(rule.ID))
		}
	}
}
