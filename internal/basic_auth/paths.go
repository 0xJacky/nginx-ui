// Package basic_auth manages password files for the basic authentication of
// Nginx and the directives of sites that use them. It only ever writes the
// files it created itself, below nginx-ui/auth in the configuration directory.
package basic_auth

import (
	"regexp"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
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
	pathPattern = regexp.MustCompile(`(?:^|/)nginx-ui/auth/([a-z0-9][a-z0-9-]{0,62})\.htpasswd$`)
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
// points at, accepting relative and absolute spellings.
func SlugFromPath(param string) (string, bool) {
	match := pathPattern.FindStringSubmatch(strings.ReplaceAll(param, `\`, "/"))
	if match == nil {
		return "", false
	}
	return match[1], true
}

// ValidSlug reports whether slug can name a password file.
func ValidSlug(slug string) bool {
	return slugPattern.MatchString(slug)
}
