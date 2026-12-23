package basic_auth

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func usePlatform(t *testing.T, name string) {
	t.Helper()
	previous := platform
	platform = func() string { return name }
	t.Cleanup(func() { platform = previous })
	useTargetPaths(t, "/etc")
}

// useTargetPaths lets only the given paths exist on the system of Nginx.
func useTargetPaths(t *testing.T, paths ...string) {
	t.Helper()
	previous := statOnTarget
	statOnTarget = func(path string) bool { return slices.Contains(paths, path) }
	t.Cleanup(func() { statOnTarget = previous })
}

func TestCryptMatchesOpenSSL(t *testing.T) {
	long := strings.Repeat("0123456789abcdef", 8)
	for _, c := range vectors {
		password := c.password
		if password == "<long>" {
			password = long
		}
		got := apr1Crypt([]byte(password), []byte(c.salt))
		if strings.HasPrefix(c.want, sha512Prefix) {
			got = sha512Crypt([]byte(password), []byte(c.salt))
		}
		assert.Equal(t, c.want, got, "password %q", c.password)
	}
}

func TestHashFormatFollowsThePlatform(t *testing.T) {
	for goos, want := range map[string]string{
		"linux":   sha512Prefix,
		"darwin":  apr1Prefix,
		"freebsd": apr1Prefix,
		"windows": apr1Prefix,
	} {
		usePlatform(t, goos)
		hash, err := hashPassword("secret", model.BasicAuthHashAuto)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(hash, want), "%s: %s", goos, hash)
	}
}

func TestWindowsRefusesCryptHashes(t *testing.T) {
	usePlatform(t, "windows")
	_, err := hashPassword("secret", model.BasicAuthHashSHA512)
	assertErrCode(t, err, ErrHashFormatUnsupported)
}

func TestHashesAreSalted(t *testing.T) {
	first, err := hashPassword("secret", model.BasicAuthHashAPR1)
	require.NoError(t, err)
	second, err := hashPassword("secret", model.BasicAuthHashAPR1)
	require.NoError(t, err)
	assert.NotEqual(t, first, second)
}

func TestOpenWrtIsLookedUpOnTheSystemOfNginx(t *testing.T) {
	usePlatform(t, "linux")
	assert.Equal(t, model.BasicAuthHashSHA512, defaultHashFormat())

	useTargetPaths(t, "/etc", openWrtRelease)
	assert.Equal(t, model.BasicAuthHashAPR1, defaultHashFormat())

	// Nothing exists on a system that does not answer.
	useTargetPaths(t)
	assert.Equal(t, model.BasicAuthHashAPR1, defaultHashFormat())
}

func TestPlatformIsTheSystemOfNginx(t *testing.T) {
	previous := *settings.NginxSettings
	t.Cleanup(func() {
		*settings.NginxSettings = previous
		nginx.ResetHostNginxState()
	})
	settings.NginxSettings.HostKnownHostsPath = filepath.Join(t.TempDir(), "known_hosts")

	settings.NginxSettings.ContainerName = "nginx"
	assert.Equal(t, "linux", platform())

	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.HostMode = settings.HostModeSSH
	settings.NginxSettings.HostServiceManager = "launchd"
	require.Equal(t, settings.ControlModeHostViaSSH, settings.NginxSettings.ControlMode())
	assert.Equal(t, "darwin", platform())
}
