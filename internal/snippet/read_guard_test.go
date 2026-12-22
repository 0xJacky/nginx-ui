package snippet

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A guard judges the file as it is now, so the lists neither show the header
// the scanner recorded for a refused snippet nor drop the snippet.
func TestGuardedListsDoNotUseTheRecordedHeader(t *testing.T) {
	confDir := setupSnippetTest(t)
	useScannerIndex(t)
	for _, file := range []string{"open.conf", "refused.conf"} {
		path := filepath.Join(confDir, "snippets", file)
		content := "# Nginx UI Template Start\n# name = \"Name of " + file + "\"\n# Nginx UI Template End\ngzip on;\n"
		writeFile(t, path, content)
		require.NoError(t, scanIncludes(path, []byte(content)))
	}

	errRefused := errors.New("refused")
	guard := config.ReadGuard(func(path string, _ []byte) error {
		if filepath.Base(path) == "refused.conf" {
			return errRefused
		}
		return nil
	})
	names := func(guard config.ReadGuard) (listed, templates []string) {
		snippets, err := List(guard)
		require.NoError(t, err)
		for _, s := range snippets {
			listed = append(listed, s.Name)
		}
		for _, info := range TemplateInfo(guard) {
			templates = append(templates, info.Name)
		}
		return listed, templates
	}

	listed, templates := names(guard)
	assert.Equal(t, []string{"Name of open.conf", "refused"}, listed)
	assert.Equal(t, listed, templates)
	listed, templates = names(nil)
	assert.Equal(t, []string{"Name of open.conf", "Name of refused.conf"}, listed)
	assert.Equal(t, listed, templates)

	_, err := Get("refused.conf", guard)
	require.ErrorIs(t, err, errRefused)
	_, err = Render("refused.conf", nil, guard)
	require.ErrorIs(t, err, errRefused)
	_, err = Get("open.conf", guard)
	require.NoError(t, err)
}
