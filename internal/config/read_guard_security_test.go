package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// The guard of a caller that may not read secret files refuses what
// IsSecretFile counts as secret, by extension, content or a directive that
// names the file, and allows ordinary configuration. A caller that may read
// every file gets no guard, which allows everything.
func TestSecretFileGuardFollowsTheSecretFileRule(t *testing.T) {
	root := t.TempDir()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = root
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	write := func(name, content string) (string, []byte) {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		return path, []byte(content)
	}
	write("nginx.conf", "events {}\nhttp {\n    auth_basic_user_file sites-available/shop.users;\n    include sites-enabled/*;\n}\n")

	for _, tt := range []struct {
		name    string
		file    string
		content string
		secret  bool
	}{
		{"password list a directive names", "sites-available/shop.users", "shop:$apr1$abc$def\n", true},
		{"password file", "sites-available/shop.htpasswd", "shop:$apr1$abc$def\n", true},
		{"inline private key", "snippets/tls.conf", "ssl_certificate_key \"data:-----BEGIN PRIVATE KEY-----\nAA==\n-----END PRIVATE KEY-----\";\n", true},
		{"ordinary site", "sites-available/shop.conf", "server {\n    listen 80;\n}\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path, content := write(tt.file, tt.content)
			err := SecretFileGuard(true).Check(path, content)
			if tt.secret {
				require.ErrorIs(t, err, ErrSecretFileHiddenFromReadOnly)
			} else {
				require.NoError(t, err)
			}
			require.Nil(t, SecretFileGuard(false))
			require.NoError(t, SecretFileGuard(false).Check(path, content))
		})
	}
}

// A symlink with an ordinary name is judged by the file it leads to: a secret
// extension there counts as it does when the file is read by its own name. A
// symlink to ordinary configuration stays readable.
func TestSecretFileGuardFollowsSymlinkToSecretExtension(t *testing.T) {
	root := t.TempDir()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = root
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	dir := filepath.Join(root, "sites-available")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "nginx.conf"), []byte("events {}\nhttp {}\n"), 0o600))
	for name, content := range map[string]string{
		"shop.htpasswd": "shop:$apr1$abc$def\n",
		"shop.key":      "not a PEM key\n",
		"shop.conf":     "server {}\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	for _, tt := range []struct {
		link, target string
		secret       bool
	}{
		{"password-link", "shop.htpasswd", true},
		{"key-link.conf", "shop.key", true},
		{"chained-link", "password-link", true},
		{"site-link", "shop.conf", false},
	} {
		t.Run(tt.link, func(t *testing.T) {
			path := filepath.Join(dir, tt.link)
			require.NoError(t, os.Symlink(tt.target, path))
			content, err := os.ReadFile(path)
			require.NoError(t, err)
			err = SecretFileGuard(true).Check(path, content)
			if tt.secret {
				require.ErrorIs(t, err, ErrSecretFileHiddenFromReadOnly)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
