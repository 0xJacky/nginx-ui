package inspect

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// Turning inspection on writes access_log directives the site did not hold: the
// syslog log, which names no path and is accepted, and a copy of the log the
// server inherits. Only turning inspection on accepts that copy: any other
// save still refuses it, and the message names its path, not the syslog log or
// the directive as such.
func TestOtherSavesRefuseTheInheritedCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths are those of a POSIX host")
	}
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

// Turning inspection on accepts the log of nginx.conf and no other. The message
// names the path that is refused, not the one that was copied.
func TestRefusedInspectionNamesThePath(t *testing.T) {
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			h := newApplyHost(t)
			h.nginxConf("access_log logs/access.log main;", "access_log logs/access.log main;")
			other := filepath.Join(h.dir, "logs", "other.log")
			own := "server {\n    listen 8080;\n    location / {\n        access_log " + other + " main;\n    }\n}\n"
			h.write(k.file, own)
			err := k.apply(context.Background(), "app", true)
			require.EqualError(t, err, strings.NewReplacer("{0}", "access_log", "{1}", other).Replace(config.ErrConfigLogPathProtected.Error()))
			require.Equal(t, own, h.read(k.file))

			snippet := filepath.Join(h.dir, "conf.d", "extra.inc")
			h.write("conf.d/extra.inc", "access_log "+other+" main;\n")
			h.write(k.file, "server {\n    listen 8080;\n    include conf.d/extra.inc;\n}\n")
			err = k.apply(context.Background(), "app", true)
			require.EqualError(t, err, strings.NewReplacer("{0}", snippet, "{1}", "access_log").Replace(config.ErrIncludedLogPathNotAllowed.Error()))

			h.write(k.file, plainServer)
			require.NoError(t, k.apply(context.Background(), "app", true))
		})
	}
}
