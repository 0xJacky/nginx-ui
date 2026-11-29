package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy"
)

var (
	nginxPathLayoutMutex sync.RWMutex
	// nginxPathLayout reports the prefix nginx resolves relative paths in its
	// configuration against, and the directory its dynamic modules are
	// installed in, "" when that cannot be determined. Tests replace it.
	nginxPathLayout = func() (prefix, modulesDir string) {
		return nginx.GetPrefix(), nginx.GetInstalledModulesPath()
	}
)

// Seams for the control modes whose target filesystem is not the one nginx
// sees; see nginx.TargetFilesystemMatchesNginx. Tests replace them.
var (
	targetFilesystemMatchesNginx = nginx.TargetFilesystemMatchesNginx
	inspectTargetModules         = nginx.InspectModulesDir
)

// targetModulesCacheTTL is how long a target's report about its modules
// directory is reused. Asking costs a `docker exec` or an SSH round trip, and
// one save validates several files. Nothing a configuration controls can
// change that directory, so a short reuse trusts nothing new.
const targetModulesCacheTTL = 10 * time.Second

type targetModulesCacheEntry struct {
	at         time.Time
	inspection nginx.ModulesInspection
	err        error
}

var (
	targetModulesCacheMutex sync.Mutex
	targetModulesCache      = map[string]targetModulesCacheEntry{}
)

// inspectTargetModulesCached is inspectTargetModules, reusing a report of the
// same question for targetModulesCacheTTL. Failures are reused as well, so an
// unreachable target is not asked once per file.
func inspectTargetModulesCached(dir string, aliases []string) (nginx.ModulesInspection, error) {
	key := strings.Join(append([]string{dir}, aliases...), "\x00")

	targetModulesCacheMutex.Lock()
	defer targetModulesCacheMutex.Unlock()
	if entry, ok := targetModulesCache[key]; ok && time.Since(entry.at) < targetModulesCacheTTL {
		return entry.inspection, entry.err
	}
	inspection, err := inspectTargetModules(dir, aliases)
	targetModulesCache[key] = targetModulesCacheEntry{at: time.Now(), inspection: inspection, err: err}
	return inspection, err
}

// resetTargetModulesCache drops every reused report.
func resetTargetModulesCache() {
	targetModulesCacheMutex.Lock()
	clear(targetModulesCache)
	targetModulesCacheMutex.Unlock()
}

func currentNginxPathLayout() (prefix, modulesDir string) {
	nginxPathLayoutMutex.RLock()
	layout := nginxPathLayout
	nginxPathLayoutMutex.RUnlock()
	return layout()
}

// SetNginxPathLayoutForTesting makes validation use prefix as the nginx
// prefix and modulesDir as its modules directory until restore is called.
// Only tests may call it; production reads the layout from `nginx -V`.
func SetNginxPathLayoutForTesting(prefix, modulesDir string) (restore func()) {
	nginxPathLayoutMutex.Lock()
	previous := nginxPathLayout
	nginxPathLayout = func() (string, string) { return prefix, modulesDir }
	nginxPathLayoutMutex.Unlock()

	return func() {
		nginxPathLayoutMutex.Lock()
		nginxPathLayout = previous
		nginxPathLayoutMutex.Unlock()
	}
}

// conventionalModulesDirs are where distributions and the nginx.org and
// OpenResty packages install dynamic modules. While `nginx -V` cannot be
// read, writes into any of them are restricted, so files placed during an
// outage cannot become trusted modules once it is over. /etc/nginx/modules
// is left out on purpose: Alpine keeps configuration snippets there, and
// where it is a symlink to the real directory the symlink is resolved.
var conventionalModulesDirs = []string{
	"/usr/lib/nginx/modules",
	"/usr/lib64/nginx/modules",
	"/usr/share/nginx/modules",
	"/usr/local/nginx/modules",
	"/usr/local/openresty/nginx/modules",
	"/usr/local/libexec/nginx",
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
	loaded bool
	prefix string
	// modulesDir is the real path of the modules directory, "" when it is
	// unknown. load_module trusts nothing then.
	modulesDir string
	// protected are the directories nothing may be written into: the
	// modules directory, or the conventional ones while it is unknown.
	protected []string
	// remote is set when the target filesystem does not show nginx's
	// paths. Modules are then judged by what the target reports, and write
	// targets lexically against aliases it confirmed.
	remote *nginx.ModulesInspection
}

func (policy *nginxPathPolicy) load() {
	if policy.loaded {
		return
	}
	policy.loaded = true

	prefix, modulesDir := currentNginxPathLayout()
	policy.prefix = prefix

	if !targetFilesystemMatchesNginx() {
		policy.loadRemote(modulesDir)
		return
	}

	if modulesDir != "" {
		if resolved, err := resolveNginxTargetPath(modulesDir, false); err == nil {
			policy.modulesDir = resolved
			policy.protected = []string{resolved}
			return
		}
	}

	// Unknown: protect the usual places, resolved where they can be.
	for _, dir := range policy.conventionalDirs() {
		if resolved, err := resolveNginxTargetPath(dir, true); err == nil {
			dir = resolved
		}
		policy.protected = append(policy.protected, dir)
	}
}

func (policy *nginxPathPolicy) conventionalDirs() []string {
	dirs := slices.Clone(conventionalModulesDirs)
	if policy.prefix != "" {
		dirs = append(dirs, filepath.Join(policy.prefix, "modules"))
	}
	return dirs
}

// loadRemote asks the target about its modules directory, along with the
// paths that commonly reach it through a symlink: the prefix's and the
// config directory's "modules" entries, as on Debian and in the nginx.org
// packages.
func (policy *nginxPathPolicy) loadRemote(modulesDir string) {
	candidates := policy.conventionalDirs()
	if modulesDir != "" {
		aliases := []string{modulesDir, filepath.Join(nginx.GetConfPath(), "modules")}
		if policy.prefix != "" {
			aliases = append(aliases, filepath.Join(policy.prefix, "modules"))
		}
		if inspection, err := inspectTargetModulesCached(modulesDir, aliases); err == nil {
			policy.remote = &inspection
			policy.modulesDir = inspection.Dir
			policy.protected = []string{inspection.Dir}
			for alias, real := range inspection.Aliases {
				if isPathWithin(real, inspection.Dir) {
					policy.protected = append(policy.protected, filepath.Clean(alias))
				}
			}
			return
		}
		candidates = append(candidates, modulesDir)
	}
	for _, dir := range candidates {
		policy.protected = append(policy.protected, filepath.Clean(dir))
	}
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

// loadsInstalledModule reports whether a load_module argument names a module
// the system installed: a regular file inside the modules directory once
// symlinks and ".." are resolved, in a chain of directories up to the
// modules directory that only its owner can write to. It is false whenever
// the modules directory is unknown, so a caller that cannot step up fails
// closed.
func (policy *nginxPathPolicy) loadsInstalledModule(name string) bool {
	policy.load()
	if policy.modulesDir == "" || name == "" {
		return false
	}
	if policy.remote != nil {
		return policy.remoteLoadsInstalledModule(name)
	}

	resolved, err := resolveNginxTargetPath(policy.fullName(name), false)
	if err != nil || !isPathWithin(resolved, policy.modulesDir) {
		return false
	}

	info, err := nginx.Lstat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return policy.ownedLikeModulesDir(resolved)
}

// ownedLikeModulesDir checks the module file and every directory between it
// and the modules directory: each must belong to the owner of the modules
// directory and be writable by nobody else. A file nginx created, such as a
// temp file of a worker or a directory it chowned to the worker, fails it.
// Windows reports neither owners nor Unix modes, so it is skipped there.
func (policy *nginxPathPolicy) ownedLikeModulesDir(path string) bool {
	if nginx.TargetGOOS() == "windows" {
		return true
	}

	dirInfo, err := nginx.Lstat(policy.modulesDir)
	if err != nil {
		return false
	}
	owner, ok := nginx.Ownership(dirInfo)
	if !ok || dirInfo.Mode().Perm()&0o022 != 0 {
		return false
	}

	for current := path; !strings.EqualFold(current, policy.modulesDir); current = filepath.Dir(current) {
		if filepath.Dir(current) == current {
			return false
		}
		info, err := nginx.Lstat(current)
		if err != nil {
			return false
		}
		ownership, ok := nginx.Ownership(info)
		if !ok || ownership.UID != owner.UID || info.Mode().Perm()&0o022 != 0 {
			return false
		}
	}
	return true
}

// remoteLoadsInstalledModule is loadsInstalledModule from the target's own
// report. The path is mapped onto the modules directory through the aliases
// the target resolved, and only symlinks the report lists are followed, so
// ".." is refused outright rather than guessed at.
func (policy *nginxPathPolicy) remoteLoadsInstalledModule(name string) bool {
	full := policy.fullName(name)
	if slices.Contains(splitPathComponents(full), "..") {
		return false
	}
	candidate, ok := policy.remoteRealPath(filepath.Clean(full))
	if !ok {
		return false
	}

	entries := policy.remote.Entries
	for hops := 0; ; hops++ {
		entry, ok := entries[candidate]
		if !ok || hops > maxPathSymlinks {
			return false
		}
		if entry.Kind == nginx.ModulesEntrySymlink {
			if entry.Target == "" || !isPathWithin(entry.Target, policy.modulesDir) {
				return false
			}
			candidate = entry.Target
			continue
		}
		if entry.Kind != nginx.ModulesEntryFile {
			return false
		}
		break
	}

	root, ok := entries[policy.modulesDir]
	if !ok || root.Kind != nginx.ModulesEntryDir || root.Perm&0o022 != 0 {
		return false
	}
	for current := candidate; current != policy.modulesDir; current = filepath.Dir(current) {
		entry, ok := entries[current]
		if !ok || filepath.Dir(current) == current || entry.UID != root.UID || entry.Perm&0o022 != 0 {
			return false
		}
		if current != candidate && entry.Kind != nginx.ModulesEntryDir {
			return false
		}
	}
	return true
}

// remoteRealPath maps a cleaned path onto the real modules directory through
// the longest alias the target confirmed.
func (policy *nginxPathPolicy) remoteRealPath(path string) (string, bool) {
	aliases := map[string]string{policy.modulesDir: policy.modulesDir}
	for alias, real := range policy.remote.Aliases {
		aliases[filepath.Clean(alias)] = real
	}

	best := ""
	for alias := range aliases {
		if (path == alias || strings.HasPrefix(path, strings.TrimSuffix(alias, string(filepath.Separator))+string(filepath.Separator))) && len(alias) > len(best) {
			best = alias
		}
	}
	if best == "" {
		return "", false
	}
	relative, err := filepath.Rel(best, path)
	if err != nil {
		return "", false
	}
	return filepath.Join(aliases[best], relative), true
}

// variablePathDirectives evaluate variables in their path, per request, in a
// worker process. Every other path directive takes '$' literally.
var variablePathDirectives = map[string]struct{}{
	"access_log":    {},
	"proxy_store":   {},
	"fastcgi_store": {},
	"uwsgi_store":   {},
	"scgi_store":    {},
}

// writesIntoModulesDir reports whether a path that directive makes nginx
// create files at, or in, reaches a protected directory.
//
// For a directive that evaluates variables both the directory before the
// first variable and the whole path read literally are checked; what a
// variable expands to at request time is opened by a worker process, which
// cannot create files in the root owned modules directory, and a file it
// does create there fails ownedLikeModulesDir. Any other directive treats
// '$' as an ordinary character, so the path is checked exactly as written.
func (policy *nginxPathPolicy) writesIntoModulesDir(directive, name string) bool {
	policy.load()

	candidates := []string{name}
	if _, ok := variablePathDirectives[directive]; ok {
		if i := strings.IndexByte(name, '$'); i >= 0 {
			candidates = append(candidates, name[:strings.LastIndexAny(name[:i], `/\`)+1])
		}
	}

	for _, candidate := range candidates {
		if candidate != "" && policy.reachesProtectedDir(policy.fullName(candidate)) {
			return true
		}
	}
	return false
}

// reachesProtectedDir resolves path the way the kernel would when nginx
// creates it, and reports whether it lands in a protected directory. A path
// that cannot be resolved is treated as reaching one.
//
// Where the target filesystem is not nginx's own (external container and
// mounted SSH mode), the path is compared lexically instead, against the
// modules directory and every alias of it the target confirmed. Only a
// symlink that already exists on the target and points below the modules
// directory could make the two differ, and no configuration can create one;
// a file placed there anyway still has to pass ownedLikeModulesDir before
// load_module trusts it.
func (policy *nginxPathPolicy) reachesProtectedDir(path string) bool {
	resolved := filepath.Clean(path)
	if policy.remote == nil && targetFilesystemMatchesNginx() {
		var err error
		if resolved, err = resolveNginxTargetPath(path, true); err != nil {
			return true
		}
	}

	for _, dir := range policy.protected {
		if isPathWithin(resolved, dir) {
			return true
		}
	}
	return false
}

// errNginxPathTooManySymlinks is returned for a path whose symlinks do not
// resolve within maxPathSymlinks steps.
var errNginxPathTooManySymlinks = errors.New("too many levels of symbolic links")

// resolveNginxTargetPath resolves symlinks and ".." component by component on
// the nginx target filesystem, the way the kernel walks a path. A component
// that does not exist is kept as written, as is everything after it, since
// nginx would create it as a plain directory or file. A dangling symlink is
// followed, because open(O_CREAT) through it creates its target.
//
// Any other error fails the resolution, since an unreadable component could
// be a symlink anywhere. With leafMayBeHidden, a final component that cannot
// be inspected because its directory is not searchable, as with Debian's
// /var/log/nginx over SFTP, is kept as written instead: its directory is
// already resolved, and nginx creates the file itself.
func resolveNginxTargetPath(path string, leafMayBeHidden bool) (string, error) {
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
		if err != nil {
			if isMissingPathError(err) ||
				(leafMayBeHidden && len(pending) == 0 && errors.Is(err, fs.ErrPermission)) {
				resolved = next
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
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

// isMissingPathError reports an Lstat error that means the component is not
// there: it does not exist, or an earlier component is a file.
func isMissingPathError(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || helper.IsNonexistentPathError(err) || errors.Is(err, syscall.ENOTDIR)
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
// modules directory, or into a conventional one while that is unknown.
// Configuration never belongs there, and keeping every writer out is what
// lets load_module trust the files that are.
func ValidateConfigWritePath(path string) error {
	policy := nginxPathPolicy{}
	policy.load()
	if policy.reachesProtectedDir(filepath.Clean(path)) {
		return cosy.WrapErrorWithParams(ErrPathInNginxModulesDir, filepath.Clean(path))
	}
	return nil
}
