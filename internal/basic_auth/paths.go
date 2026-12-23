// Package basic_auth manages password files for the basic authentication of
// Nginx and the directives of sites that use them. It only ever writes the
// files it created itself, below nginx-ui/auth in the configuration directory.
package basic_auth

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

const (
	// FileDir holds the managed password files, relative to the Nginx
	// configuration directory.
	FileDir = "nginx-ui/auth"
	// FileExt marks the files as secrets, see config.IsSecretFileContent.
	FileExt = ".htpasswd"
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	// textPattern finds the path of a managed file in text that cannot be parsed.
	textPattern = regexp.MustCompile(`nginx-ui[/\\]+auth[/\\]+([a-z0-9][a-z0-9-]{0,62})\.htpasswd`)
)

// FilePath returns the absolute path of a managed password file.
func FilePath(slug string) string {
	return nginx.GetConfPath(FileDir, slug+FileExt)
}

// DirectivePath returns the path written into auth_basic_user_file. Nginx
// resolves it against its configuration directory, as it does for includes.
func DirectivePath(slug string) string {
	return FileDir + "/" + slug + FileExt
}

// SlugFromPath returns the managed file an auth_basic_user_file parameter
// points at. It accepts the relative form and the absolute path below the
// configuration directory. The same names below any other directory belong to
// somebody else.
func SlugFromPath(param string) (string, bool) {
	clean := path.Clean(strings.ReplaceAll(param, `\`, "/"))
	dir, name := path.Split(clean)
	slug, ok := strings.CutSuffix(name, FileExt)
	if !ok || !ValidSlug(slug) {
		return "", false
	}
	if dir == FileDir+"/" {
		return slug, true
	}
	confDir, ok := strings.CutSuffix(dir, "/"+FileDir+"/")
	if !ok || !isConfDir(confDir) {
		return "", false
	}
	return slug, true
}

// isConfDir reports whether dir, written with slashes, is the configuration
// directory of Nginx, also when a symbolic link leads to it.
func isConfDir(dir string) bool {
	matchesNginx := nginx.TargetFilesystemMatchesNginx()
	candidates := []string{nginx.GetConfPath()}
	if !matchesNginx {
		// Nginx may see the shared directory at another path than Nginx UI.
		if settings.NginxSettings.ControlMode() == settings.ControlModeHostViaSSH {
			candidates = append(candidates, settings.NginxSettings.HostConfigDir)
		} else if entry := nginx.GetConfigureArg("--conf-path"); entry != "" {
			candidates = append(candidates, path.Dir(entry))
		}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		candidate = path.Clean(filepath.ToSlash(candidate))
		if candidate == dir || nginx.TargetGOOS() == "windows" && strings.EqualFold(candidate, dir) {
			return true
		}
	}
	dir = filepath.FromSlash(dir)
	if !matchesNginx || !filepath.IsAbs(dir) {
		return false
	}
	resolved, err := nginx.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	confDir, err := nginx.EvalSymlinks(nginx.GetConfPath())
	return err == nil && resolved == confDir
}

// ValidSlug reports whether slug can name a password file.
func ValidSlug(slug string) bool {
	return slugPattern.MatchString(slug)
}
