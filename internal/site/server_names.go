package site

import (
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// MaxServerNames bounds the names ServerNames returns for one configuration.
const MaxServerNames = 1024

// ServerNames returns the names of the server_name directives in the server
// blocks of a site configuration, as written: wildcard names, regular
// expressions, "_" and the empty name are kept. A name appears once, where
// the configuration first has it. The result is never nil and holds at most
// MaxServerNames names.
//
// content is the configuration at path. A path outside the nginx
// configuration directory, once symbolic links are resolved, has no names.
// Files it includes are followed when they lie inside that directory, within
// the limits of config.VisitStatementsWithIncludes. Nothing is read outside
// that directory, whatever an include names.
func ServerNames(path string, content []byte) []string {
	names := []string{}
	inConfDir := confDirFilter()
	if !inConfDir(path) {
		return names
	}
	seen := make(map[string]struct{})
	config.IncludeWalk{
		Visit: func(statement []string, block string, _ int) {
			if block != nginx.Server || statement[0] != "server_name" {
				return
			}
			for _, name := range statement[1:] {
				if len(names) >= MaxServerNames {
					return
				}
				if _, ok := seen[name]; ok {
					continue
				}
				seen[name] = struct{}{}
				names = append(names, name)
			}
		},
		Allow: inConfDir,
	}.Run(path, content)
	return names
}

// confDirFilter returns a function that reports whether a file lies inside
// the nginx configuration directory once symbolic links are resolved. The
// path is resolved as written, the way the file is opened, so a ".." after a
// linked directory is followed from where the link points. As in
// host.nginx.config.get, a directory that resolves to the file system root
// holds no file.
func confDirFilter() func(path string) bool {
	root, err := nginx.EvalSymlinks(nginx.GetConfPath())
	if err != nil {
		return func(string) bool { return false }
	}
	prefix := root + string(filepath.Separator)
	return func(path string) bool {
		resolved, err := nginx.EvalSymlinks(path)
		return err == nil && strings.HasPrefix(resolved, prefix)
	}
}
