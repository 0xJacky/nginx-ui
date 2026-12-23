package basic_auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSlugFromPath(t *testing.T) {
	dir := useConfDir(t)
	link := filepath.Join(t.TempDir(), "nginx")
	require.NoError(t, os.Symlink(dir, link))
	other := t.TempDir()

	for param, want := range map[string]string{
		"nginx-ui/auth/staff.htpasswd":            "staff",
		"./nginx-ui/auth/staff.htpasswd":          "staff",
		`nginx-ui\auth\staff.htpasswd`:            "staff",
		dir + "/nginx-ui/auth/staff.htpasswd":     "staff",
		dir + "/nginx-ui//auth/staff.htpasswd":    "staff",
		link + "/nginx-ui/auth/staff.htpasswd":    "staff",
		other + "/nginx-ui/auth/staff.htpasswd":   "",
		dir + "/sub/nginx-ui/auth/staff.htpasswd": "",
		"/srv/other/nginx-ui/auth/staff.htpasswd": "",
		"/nginx-ui/auth/staff.htpasswd":           "",
		"sub/nginx-ui/auth/staff.htpasswd":        "",
		"../nginx-ui/auth/staff.htpasswd":         "",
		"nginx-ui/auth/../staff.htpasswd":         "",
		"nginx-ui/auth/sub/staff.htpasswd":        "",
		"nginx-ui/auth/Staff.htpasswd":            "",
		"nginx-ui/auth/staff.htpasswd.bak":        "",
		"nginx-ui/auth/$host.htpasswd":            "",
		"":                                        "",
	} {
		slug, ok := SlugFromPath(param)
		assert.Equal(t, want, slug, param)
		assert.Equal(t, want != "", ok, param)
	}
}

func TestSlugFromPathKnowsTheDirectoryOfTheHost(t *testing.T) {
	useConfDir(t)
	previous := *settings.NginxSettings
	t.Cleanup(func() {
		*settings.NginxSettings = previous
		nginx.ResetHostNginxState()
	})
	settings.NginxSettings.HostKnownHostsPath = filepath.Join(t.TempDir(), "known_hosts")
	const param = "/opt/homebrew/etc/nginx/nginx-ui/auth/staff.htpasswd"

	settings.NginxSettings.HostConfigDir = "/opt/homebrew/etc/nginx"
	_, ok := SlugFromPath(param)
	assert.False(t, ok, "the setting has no meaning for a local Nginx")

	settings.NginxSettings.HostMode = settings.HostModeSSH
	settings.NginxSettings.HostAccessMode = settings.HostAccessModeMounted
	slug, _ := SlugFromPath(param)
	assert.Equal(t, "staff", slug)
}
