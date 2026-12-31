package managed

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setResolveSupport(t *testing.T, supported bool) {
	t.Helper()
	original := supportsResolve
	supportsResolve = func() bool { return supported }
	t.Cleanup(func() { supportsResolve = original })
}

func TestResolveIsRenderedForDomainsOnly(t *testing.T) {
	u := &Upstream{
		Name:     "app",
		Resolve:  true,
		Resolver: " 127.0.0.11   valid=10s ",
		Servers: []Server{
			{Address: "backend:8080", Params: "max_conns=5"},
			{Address: "api.internal", Backup: true},
			{Address: "10.0.0.1:80"},
			{Address: "[::1]:80"},
			{Address: "unix:/run/app.sock"},
		},
	}
	content, err := Prepare(u)
	require.NoError(t, err)
	assert.Contains(t, content, "upstream app {\n"+
		"    zone app 64k;\n"+
		"    resolver 127.0.0.11 valid=10s;\n"+
		"    server backend:8080 max_conns=5 resolve;\n"+
		"    server api.internal resolve backup;\n"+
		"    server 10.0.0.1:80;\n"+
		"    server [::1]:80;\n"+
		"    server unix:/run/app.sock;\n"+
		"}\n")

	parsed, err := Parse("app", content)
	require.NoError(t, err)
	assert.True(t, parsed.Resolve)
	assert.Equal(t, "127.0.0.11 valid=10s", parsed.Resolver)
	assert.Equal(t, "max_conns=5", parsed.Servers[0].Params)
	assert.Empty(t, parsed.Servers[1].Params)
	assert.Empty(t, parsed.ExtraDirectives)

	again, err := Prepare(parsed)
	require.NoError(t, err)
	assert.Equal(t, content, again)
}

// The form has one switch for the group, so anything it cannot express stays
// as it is written.
func TestPartialResolveIsKeptVerbatim(t *testing.T) {
	for name, servers := range map[string][2]string{
		"one domain without it": {"a.internal:80 resolve", "b.internal:80"},
		"on an address":         {"a.internal:80 resolve", "10.0.0.1:80 resolve"},
		"no domain at all":      {"10.0.0.1:80", "10.0.0.2:80"},
	} {
		t.Run(name, func(t *testing.T) {
			u := FromDirectives("app", []Directive{
				{Name: "zone", Params: "app 64k"},
				{Name: "resolver", Params: "127.0.0.11"},
				{Name: "server", Params: servers[0]},
				{Name: "server", Params: servers[1]},
			})
			assert.False(t, u.Resolve)
			assert.Equal(t, "resolver 127.0.0.11;", u.ExtraDirectives)

			content, err := Prepare(u)
			require.NoError(t, err)
			assert.Contains(t, content, "    server "+servers[0]+";\n    server "+servers[1]+";\n    resolver 127.0.0.11;\n")
		})
	}
}

func TestResolveNeedsDNSServers(t *testing.T) {
	for _, resolver := range []string{"127.0.0.11; return 200", "$host", "127.0.0.11 {"} {
		_, err := Prepare(&Upstream{
			Name: "app", Resolve: true, Resolver: resolver, Servers: []Server{{Address: "backend:80"}},
		})
		require.ErrorContains(t, err, "invalid DNS servers", resolver)
	}
	for _, resolver := range []string{"", "  ", "valid=10s"} {
		_, err := Prepare(&Upstream{
			Name: "app", Resolve: true, Resolver: resolver, Servers: []Server{{Address: "backend:80"}},
		})
		require.ErrorIs(t, err, ErrResolverRequired, resolver)
	}
}

func TestResolveIsRefusedByOldNginx(t *testing.T) {
	setResolveSupport(t, false)
	u := &Upstream{Name: "app", Resolve: true, Resolver: "127.0.0.11", Servers: []Server{{Address: "backend:80"}}}
	require.ErrorContains(t, u.CheckSubmitted(), "1.27.3")

	setResolveSupport(t, true)
	require.NoError(t, u.CheckSubmitted())
}

func TestParseNameservers(t *testing.T) {
	assert.Equal(t, "127.0.0.11 [2001:db8::1]", parseNameservers(
		"# generated\nsearch lan\nnameserver 127.0.0.11\nnameserver 2001:db8::1\nnameserver fe80::1%eth0\noptions ndots:0"))
	assert.Empty(t, parseNameservers(""))
}

// The DNS servers are only offered when the file that was read belongs to the
// machine or container nginx runs on.
func TestSystemResolver(t *testing.T) {
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })

	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "etc"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "etc", "resolv.conf"), []byte("nameserver 192.0.2.53\n"), 0o644))
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(root))

	modes := []struct {
		name                                string
		containerName, hostMode, accessMode string
		want                                string
	}{
		{"local", "", "", "", "192.0.2.53"},
		{"ssh over sftp", "", settings.HostModeSSH, settings.HostAccessModeSFTP, "192.0.2.53"},
		{"external container", "nginx", "", "", ""},
		{"ssh mounted", "", settings.HostModeSSH, settings.HostAccessModeMounted, ""},
	}
	use := func(containerName, hostMode, accessMode string) {
		settings.NginxSettings.ContainerName = containerName
		settings.NginxSettings.HostMode = hostMode
		settings.NginxSettings.HostAccessMode = accessMode
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			use(mode.containerName, mode.hostMode, mode.accessMode)
			assert.Equal(t, mode.want, SystemResolver())
		})
	}

	t.Run("unreadable file", func(t *testing.T) {
		t.Cleanup(nginx.FailTargetFilesystemForTesting(func(string, string) error { return fs.ErrPermission }))
		for _, mode := range modes {
			use(mode.containerName, mode.hostMode, mode.accessMode)
			assert.Empty(t, SystemResolver(), mode.name)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		require.NoError(t, os.Remove(filepath.Join(root, "etc", "resolv.conf")))
		use("", "", "")
		assert.Empty(t, SystemResolver())
	})
}
