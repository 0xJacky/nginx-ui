package nginx_log

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
)

func init() {
	config.SetLogFileMatcher(newLogFileMatcher)
}

// newLogFileMatcher returns a function that reports whether a path is a log or
// a rotated part of one, by its name or because the Nginx configuration writes
// a log there. A symlink counts as the file it leads to.
func newLogFileMatcher() config.LogFileMatcher {
	// Looked up once a name does not tell, as each lookup is a round trip when
	// the files are on another host. SFTP reports no file identity, so the
	// files themselves are compared on the local file system only.
	registered := sync.OnceValues(func() (map[string]struct{}, []os.FileInfo) {
		known := make(map[string]struct{})
		var infos []os.FileInfo
		local, err := nginx.UsesLocalFilesystem()
		local = local && err == nil
		for _, log := range registryEntriesSnapshot() {
			known[filepath.Clean(log.Path)] = struct{}{}
			if resolved, err := nginx.EvalSymlinks(log.Path); err == nil {
				known[resolved] = struct{}{}
			}
			if !local {
				continue
			}
			if info, err := nginx.Stat(log.Path); err == nil {
				infos = append(infos, info)
			}
		}
		return known, infos
	})
	return func(path string) bool {
		if utils.HasLogFileName(path) {
			return true
		}
		names := []string{filepath.Clean(path)}
		if resolved, err := nginx.EvalSymlinks(path); err == nil && resolved != names[0] {
			names = append(names, resolved)
		}
		if utils.HasLogFileName(names[len(names)-1]) {
			return true
		}
		known, infos := registered()
		for _, name := range names {
			for _, candidate := range []string{name, utils.MainLogPathFromFile(name)} {
				if _, ok := known[candidate]; ok {
					return true
				}
			}
		}
		// Another spelling of the name can open the same file.
		if len(infos) == 0 {
			return false
		}
		info, err := nginx.Stat(path)
		if err != nil {
			return false
		}
		for _, log := range infos {
			if os.SameFile(info, log) {
				return true
			}
		}
		return false
	}
}
