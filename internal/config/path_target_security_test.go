package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteEscapeLayout plants, on the target only, a symlinked file and a
// symlinked directory in the configuration directory that lead out of it,
// next to the in-root links an ordinary installation has.
func remoteEscapeLayout(t *testing.T) (outsideFile string) {
	t.Helper()
	outsideFile = filepath.Join(remoteTargetBase, "etc", "cron.d", "marker")
	mustTargetWrite(t, outsideFile, "ORIGINAL\n")
	mustTargetSymlink(t, outsideFile, filepath.Join(remoteTargetConfDir, "sites-enabled", "escape"))
	mustTargetSymlink(t, filepath.Dir(outsideFile), filepath.Join(remoteTargetConfDir, "conf.d", "outside"))

	site := filepath.Join(remoteTargetConfDir, "sites-available", "site")
	mustTargetWrite(t, site, "server { listen 80; }\n")
	mustTargetSymlink(t, site, filepath.Join(remoteTargetConfDir, "sites-enabled", "site"))
	mustTargetSymlink(t, "../sites-available/site", filepath.Join(remoteTargetConfDir, "sites-enabled", "relative"))
	return outsideFile
}

// The configuration path resolvers follow the target's symlinks: a path that
// leads out of the configuration directory on the SSH host is refused, so
// neither a read nor a write reaches the file it points to.
func TestConfigPathResolversRefuseRemoteSymlinkEscape(t *testing.T) {
	useRemoteConfigTarget(t)
	outside := remoteEscapeLayout(t)

	refused := map[string]func() (string, error){
		"ResolveConfPath file":     func() (string, error) { return ResolveConfPath("sites-enabled", "escape") },
		"ResolveConfPath dir":      func() (string, error) { return ResolveConfPath("conf.d/outside", "new.conf") },
		"ResolveConfPath base":     func() (string, error) { return ResolveConfPath("conf.d/outside") },
		"ResolveConfPathInDir":     func() (string, error) { return ResolveConfPathInDir("conf.d", "outside/marker") },
		"PreserveLeaf parent link": func() (string, error) { return ResolveConfPathInDirPreserveLeaf("conf.d", "outside/marker") },
		"relative read path":       func() (string, error) { return ResolveAbsoluteOrRelativeConfPath("sites-enabled/escape") },
		"absolute read path": func() (string, error) {
			return ResolveAbsoluteOrRelativeConfPath(filepath.Join(remoteTargetConfDir, "conf.d", "outside", "marker"))
		},
	}
	for name, resolve := range refused {
		path, err := resolve()
		requireCosyError(t, err, ErrPathIsNotUnderTheNginxConfDir)
		if path != "" {
			t.Fatalf("%s: returned %q with the error", name, path)
		}
	}
	if err := ValidateDeletePath(filepath.Join(remoteTargetConfDir, "conf.d", "outside", "marker")); err == nil {
		t.Fatal("delete through a remote directory symlink was accepted")
	}
	if got := mustTargetRead(t, outside); got != "ORIGINAL\n" {
		t.Fatalf("outside file changed: %q", got)
	}
}

// Symlinks that stay in the configuration directory, such as enabled sites
// pointing into sites-available, keep resolving on the target.
func TestConfigPathResolversAllowRemoteInRootSymlinks(t *testing.T) {
	useRemoteConfigTarget(t)
	remoteEscapeLayout(t)

	for name, resolve := range map[string]func() (string, error){
		"absolute link":  func() (string, error) { return ResolveConfPath("sites-enabled", "site") },
		"relative link":  func() (string, error) { return ResolveAbsoluteOrRelativeConfPath("sites-enabled/relative") },
		"enabled entry":  func() (string, error) { return ResolveConfPathInDirPreserveLeaf("sites-enabled", "escape") },
		"new file":       func() (string, error) { return ResolveConfPathInDir("sites-available", "new-site") },
		"new nested dir": func() (string, error) { return ResolveConfPath("conf.d/new/dir", "app.conf") },
		"absolute in root": func() (string, error) {
			return ResolveAbsoluteOrRelativeConfPath(filepath.Join(remoteTargetConfDir, "nginx.conf"))
		},
		"configuration dir": func() (string, error) { return ResolveConfPath("") },
	} {
		if _, err := resolve(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := ValidateConfigFilename(filepath.Join(remoteTargetConfDir, "sites-enabled", "site")); err != nil {
		t.Fatalf("enabled site: %v", err)
	}
}

// On the local file system, for a local or a mounted host directory target,
// the same layout is judged as before: out-of-root links are refused and
// in-root links resolve.
func TestConfigPathResolversOnLocalAndMountedTargets(t *testing.T) {
	for name, mode := range map[string]struct{ hostMode, accessMode string }{
		"local":   {},
		"mounted": {settings.HostModeSSH, settings.HostAccessModeMounted},
	} {
		t.Run(name, func(t *testing.T) {
			setNginxControlModeForTest(t, "", mode.hostMode, mode.accessMode)
			base := t.TempDir()
			confDir := filepath.Join(base, "etc", "nginx")
			outside := filepath.Join(base, "etc", "cron.d", "marker")
			for _, dir := range []string{filepath.Join(confDir, "sites-available"), filepath.Join(confDir, "sites-enabled"), filepath.Dir(outside)} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(outside, []byte("ORIGINAL\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			site := filepath.Join(confDir, "sites-available", "site")
			if err := os.WriteFile(site, []byte("server {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(confDir, "sites-enabled", "escape")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../sites-available/site", filepath.Join(confDir, "sites-enabled", "site")); err != nil {
				t.Fatal(err)
			}
			settings.NginxSettings.ConfigDir = confDir

			_, err := ResolveConfPath("sites-enabled", "escape")
			requireCosyError(t, err, ErrPathIsNotUnderTheNginxConfDir)
			if _, err := ResolveAbsoluteOrRelativeConfPath("sites-enabled/site"); err != nil {
				t.Fatalf("in-root link: %v", err)
			}
		})
	}
}

// A write that passed the resolver goes to the file the resolver judged.
func TestConfigWriteThroughRemoteInRootLink(t *testing.T) {
	useRemoteConfigTarget(t)
	remoteEscapeLayout(t)

	path, err := ResolveConfPath("sites-enabled", "site")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("server { listen 8080; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mustTargetRead(t, filepath.Join(remoteTargetConfDir, "sites-available", "site")); got != "server { listen 8080; }\n" {
		t.Fatalf("linked site holds %q", got)
	}
}
