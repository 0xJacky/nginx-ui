package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy"
)

// nginxPathLayout reports the prefix nginx resolves relative paths in its
// configuration against, and the directory its dynamic modules are installed
// in. modulesDir is "" when it cannot be determined. Tests replace it.
var nginxPathLayout = func() (prefix, modulesDir string) {
	modulesDir = nginx.GetInstalledModulesPath()
	if modulesDir == "" {
		return "", ""
	}
	return nginx.GetPrefix(), modulesDir
}

// maxPathSymlinks bounds symlink expansion the way the kernel's ELOOP does.
const maxPathSymlinks = 40

// nginxPathPolicy decides which paths of a configuration point into the
// nginx modules directory. load_module hands its file to dlopen while
// `nginx -t` and the master process run as root, so the only module files a
// caller that cannot pass the two-factor step-up may load are the ones the
// system installed there. For that to mean anything, nothing the
// configuration controls may place files in that directory either.
//
// The layout is looked up on first use and kept for one validation, so a
// configuration without such statements never asks nginx for it.
type nginxPathPolicy struct {
	loaded     bool
	prefix     string
	modulesDir string
}

func (policy *nginxPathPolicy) load() {
	if policy.loaded {
		return
	}
	policy.loaded = true

	prefix, modulesDir := nginxPathLayout()
	if modulesDir == "" {
		return
	}
	resolved, err := resolveNginxTargetPath(modulesDir)
	if err != nil {
		return
	}
	policy.prefix = prefix
	policy.modulesDir = resolved
}

// fullName mirrors ngx_conf_full_name with conf_prefix unset, which is how
// load_module, the temp and cache paths, the log files and the pid and lock
// files are resolved: a relative name is taken relative to the nginx prefix,
// not to the configuration directory. The result is not cleaned, so ".."
// keeps the meaning the kernel gives it after a symlink.
func (policy *nginxPathPolicy) fullName(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return policy.prefix + string(filepath.Separator) + name
}

// loadsInstalledModule reports whether a load_module argument names a regular
// file inside the modules directory once symlinks and ".." are resolved. It
// is false whenever the modules directory is unknown, so a caller that
// cannot step up fails closed.
func (policy *nginxPathPolicy) loadsInstalledModule(name string) bool {
	policy.load()
	if policy.modulesDir == "" || name == "" {
		return false
	}

	resolved, err := resolveNginxTargetPath(policy.fullName(name))
	if err != nil || resolved == policy.modulesDir || !isPathWithin(resolved, policy.modulesDir) {
		return false
	}

	info, err := nginx.Lstat(resolved)
	return err == nil && info.Mode().IsRegular()
}

// writesIntoModulesDir reports whether a path nginx creates files at, or in,
// resolves into the modules directory.
//
// Only the part before the first variable is known. Directives that take no
// variables treat '$' literally, so the file lands in that directory; the
// ones that do (access_log, *_store) are opened per request by a worker
// process, which cannot create files in the root owned modules directory.
// An unknown modules directory blocks nothing here, since load_module then
// accepts nothing without the step-up.
func (policy *nginxPathPolicy) writesIntoModulesDir(name string) bool {
	if i := strings.IndexByte(name, '$'); i >= 0 {
		name = name[:strings.LastIndexAny(name[:i], `/\`)+1]
	}
	if name == "" {
		return false
	}

	policy.load()
	if policy.modulesDir == "" {
		return false
	}

	resolved, err := resolveNginxTargetPath(policy.fullName(name))
	if err != nil {
		// A path that cannot be resolved, such as a symlink loop, cannot be
		// shown to stay outside.
		return true
	}
	return isPathWithin(resolved, policy.modulesDir)
}

// errNginxPathTooManySymlinks is returned for a path whose symlinks do not
// resolve within maxPathSymlinks steps.
var errNginxPathTooManySymlinks = errors.New("too many levels of symbolic links")

// resolveNginxTargetPath resolves symlinks and ".." component by component on
// the nginx target filesystem, the way the kernel walks a path. A component
// that does not exist, or cannot be inspected, is kept as written, as is
// everything after it, since nginx would create it as a plain directory or
// file. A dangling symlink is followed, because open(O_CREAT) through it
// creates its target.
func resolveNginxTargetPath(path string) (string, error) {
	volume := filepath.VolumeName(path)
	resolved := volume + string(filepath.Separator)
	pending := splitPathComponents(path[len(volume):])
	links := 0

	for len(pending) > 0 {
		component := pending[0]
		pending = pending[1:]

		switch component {
		case ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}

		next := filepath.Join(resolved, component)
		info, err := nginx.Lstat(next)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			resolved = next
			continue
		}

		links++
		if links > maxPathSymlinks {
			return "", errNginxPathTooManySymlinks
		}
		target, err := nginx.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			targetVolume := filepath.VolumeName(target)
			resolved = targetVolume + string(filepath.Separator)
			target = target[len(targetVolume):]
		}
		pending = append(splitPathComponents(target), pending...)
	}

	return filepath.Clean(resolved), nil
}

func splitPathComponents(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == filepath.Separator })
}

// isPathWithin reports whether path is dir or lies below it. The comparison
// ignores case: on the case-insensitive filesystems of macOS and Windows a
// differently cased spelling reaches the same directory, and on other systems
// treating it as the same only makes the check stricter.
func isPathWithin(path, dir string) bool {
	path = strings.ToLower(filepath.Clean(path))
	dir = strings.ToLower(filepath.Clean(dir))
	if path == dir {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(path, dir)
}

// ValidateConfigWritePath rejects a file or directory that nginx-ui itself is
// asked to create, change or rename to when it resolves into the nginx
// modules directory. Configuration never belongs there, and keeping every
// writer out is what lets load_module trust the files that are.
func ValidateConfigWritePath(path string) error {
	policy := nginxPathPolicy{}
	policy.load()
	if policy.modulesDir == "" {
		return nil
	}

	resolved, err := resolveNginxTargetPath(filepath.Clean(path))
	if err != nil || isPathWithin(resolved, policy.modulesDir) {
		return cosy.WrapErrorWithParams(ErrPathInNginxModulesDir, filepath.Clean(path))
	}
	return nil
}

// SetNginxPathLayoutForTesting makes validation use prefix as the nginx
// prefix and modulesDir as its modules directory until restore is called.
// Only tests may call it; production reads the layout from `nginx -V`.
func SetNginxPathLayoutForTesting(prefix, modulesDir string) (restore func()) {
	previous := nginxPathLayout
	nginxPathLayout = func() (string, string) { return prefix, modulesDir }
	return func() { nginxPathLayout = previous }
}
