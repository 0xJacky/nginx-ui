package inspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// Turning inspection on writes access_log directives the site did not hold: the
// syslog log, which names no path and is accepted, and a copy of the log the
// server inherits. When that copy is refused, the message names its path, not
// the syslog log or the directive as such.
func TestRefusedInspectionLogIsTheInheritedCopy(t *testing.T) {
	prefix := t.TempDir()
	previous := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = previous })
	settings.NginxSettings.ConfigDir = prefix
	settings.NginxSettings.ConfigPath = filepath.Join(prefix, "nginx.conf")
	t.Cleanup(config.SetNginxPathLayoutForTesting(prefix, filepath.Join(prefix, "modules")))

	site := "server {\n    listen 80;\n    # access_log /var/log/nginx/site.log;\n}\n"
	path := filepath.Join(prefix, "sites-available", "site")
	directive := AccessLogDirective("127.0.0.1:51400", HTTPFormatName)
	apply := func(inherited ...string) string {
		content, changed, err := ApplyToContent(site, directive, inherited, true)
		require.NoError(t, err)
		require.True(t, changed)
		return content
	}

	require.NoError(t, config.ValidateConfigFile(path, apply()), "the syslog log alone")
	require.NoError(t, config.ValidateConfigFile(path, apply("access_log /var/log/nginx/access.log combined;")))

	inherited := filepath.Join(prefix, "logs", "access.log")
	err := config.ValidateConfigFile(path, apply("access_log "+inherited+" combined;"))
	require.EqualError(t, err, strings.NewReplacer("{0}", "access_log", "{1}", inherited).Replace(config.ErrConfigLogPathProtected.Error()))

	// The same logs in a file the site includes.
	snippet := filepath.Join(prefix, "includes", "site-common.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(snippet), 0o755))
	including := "server {\n    include includes/site-common.conf;\n}\n"
	require.NoError(t, os.WriteFile(snippet, []byte(directive+"\n"), 0o644))
	require.NoError(t, config.ValidateConfigFile(path, including), "an included syslog log")
	require.NoError(t, os.WriteFile(snippet, []byte("access_log "+inherited+";\n"), 0o644))
	err = config.ValidateConfigFile(path, including)
	require.EqualError(t, err, strings.NewReplacer("{0}", snippet, "{1}", "access_log").Replace(config.ErrIncludedLogPathNotAllowed.Error()))
}
