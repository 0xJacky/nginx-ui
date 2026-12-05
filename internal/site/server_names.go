package site

import (
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// MaxServerNames bounds the names ServerNames returns for one configuration.
const MaxServerNames = 1024

// ReadServerNames returns ServerNames of the site file at path. The file is
// checked to lie inside the nginx configuration directory first and then
// read by the path that check resolved, so a file outside that directory is
// never opened, and only when it is a regular file of at most limit bytes.
// Any other file has no names. The result is never nil.
func ReadServerNames(path string, limit int64) []string {
	resolved, ok := openConfDir().file(path)
	if !ok {
		return []string{}
	}
	content, err := nginx.ReadRegularFile(resolved, limit)
	if err != nil {
		return []string{}
	}
	return ServerNames(resolved, content)
}

// ServerNames returns the names of the server_name directives in the server
// blocks of a site configuration, as written: wildcard names, regular
// expressions, "_" and the empty name are kept. A name appears once, where
// the configuration first has it. The result is never nil and holds at most
// MaxServerNames names.
//
// content is the configuration at path. A path outside the nginx
// configuration directory, once symbolic links are resolved, has no names.
// The includes of the main context and of http and server blocks, the only
// places a server_name of a server block can come from, are followed when
// the files they name lie inside that directory, within the limits of
// config.VisitStatementsWithIncludes. Nothing outside that directory is
// read, whatever an include names, nor listed for a glob, except on Windows,
// where Go's matcher lists directories on its own.
func ServerNames(path string, content []byte) []string {
	names := []string{}
	confDir := openConfDir()
	if _, ok := confDir.file(path); !ok {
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
		Follow: func(block string) bool {
			return block == "" || block == nginx.Http || block == nginx.Server
		},
		Allow:    confDir.file,
		AllowDir: confDir.dir,
	}.Run(path, content)
	return names
}

// confDir is the nginx configuration directory with symbolic links
// resolved, or "" when it cannot be resolved or resolves to the file system
// root. As in host.nginx.config.get, such a directory holds nothing.
type confDir string

func openConfDir() confDir {
	root, err := nginx.EvalSymlinks(nginx.GetConfPath())
	if err != nil || filepath.Dir(root) == root {
		return ""
	}
	return confDir(root)
}

// file returns path with symbolic links resolved when it lies inside the
// directory. The path is resolved as written, the way the file is opened,
// so a ".." after a linked directory is followed from where the link
// points.
func (root confDir) file(path string) (string, bool) {
	if root == "" {
		return "", false
	}
	resolved, err := nginx.EvalSymlinks(path)
	if err != nil || !strings.HasPrefix(resolved, string(root)+string(filepath.Separator)) {
		return "", false
	}
	return resolved, true
}

// dir reports whether path is the directory itself or a directory inside
// it. A path that is not a directory, such as a FIFO a glob matched, is
// refused, since listing it would open it.
func (root confDir) dir(path string) bool {
	if root == "" {
		return false
	}
	resolved, err := nginx.EvalSymlinks(path)
	if err != nil || (resolved != string(root) && !strings.HasPrefix(resolved, string(root)+string(filepath.Separator))) {
		return false
	}
	info, err := nginx.Stat(resolved)
	return err == nil && info.IsDir()
}
