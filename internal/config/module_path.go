package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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
	// nginxModulesOwnerUID is the owner the modules directory must have
	// before its files are trusted by ownership: root, which installs them.
	// nginx hands a temp or cache path it is pointed at to the worker user,
	// and the files a worker creates there carry that user too, so matching
	// the directory's owner alone would trust them. Tests replace it with
	// the user running them, who owns their fake modules directories.
	nginxModulesOwnerUID = 0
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

func currentNginxPathLayout() (prefix, modulesDir string, modulesOwnerUID int) {
	nginxPathLayoutMutex.RLock()
	layout, ownerUID := nginxPathLayout, nginxModulesOwnerUID
	nginxPathLayoutMutex.RUnlock()
	prefix, modulesDir = layout()
	return prefix, modulesDir, ownerUID
}

// SetNginxPathLayoutForTesting makes validation use prefix as the nginx
// prefix and modulesDir as its modules directory until restore is called.
// The user running the test, who owns the fake modules directory, stands in
// for root as its owner. Only tests may call it; production reads the layout
// from `nginx -V`.
func SetNginxPathLayoutForTesting(prefix, modulesDir string) (restore func()) {
	nginxPathLayoutMutex.Lock()
	previous, previousOwnerUID := nginxPathLayout, nginxModulesOwnerUID
	nginxPathLayout = func() (string, string) { return prefix, modulesDir }
	nginxModulesOwnerUID = os.Getuid()
	nginxPathLayoutMutex.Unlock()

	return func() {
		nginxPathLayoutMutex.Lock()
		nginxPathLayout, nginxModulesOwnerUID = previous, previousOwnerUID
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

// trustedIncludeDirs are system directories that distributions and tools
// ship configuration snippets in and that nginx never writes to: Debian's
// modules-available, which /etc/nginx/modules-enabled links into, the
// directory of module snippets RHEL's nginx.conf includes, and Certbot's
// /etc/letsencrypt, whose options-ssl-nginx.conf every site it manages
// includes. An include may read them without the step-up, and every nginx
// write into them is restricted, as for the configuration directory itself.
// Tests replace it.
var trustedIncludeDirs = []string{
	"/usr/share/nginx/modules-available",
	"/usr/share/nginx/modules",
	"/etc/letsencrypt",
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
	// modulesOwnerUID is the owner modulesDir must have for load_module to
	// trust its files; see nginxModulesOwnerUID.
	modulesOwnerUID int
	// protected are the directories nothing may be written into: the
	// modules directory, or the conventional ones while it is unknown.
	protected []string
	// remote is set when the target filesystem does not show nginx's
	// paths. Modules are then judged by what the target reports, and write
	// targets lexically against aliases it confirmed.
	remote *nginx.ModulesInspection
	// local is set when paths are resolved on the target filesystem rather
	// than compared lexically.
	local bool
	// includeRoots are the directories an include may read without the
	// step-up: the configuration directory, the directory relative includes
	// resolve against, the trusted system directories and the modules
	// directory once it is known.
	includeRoots []string
	// writeProtected are the directories no nginx write directive may
	// reach without the step-up: protected and includeRoots. nginx-ui's own
	// writes are held to protected only, since configuration belongs in the
	// configuration directory.
	writeProtected []string
}

func (policy *nginxPathPolicy) load() {
	if policy.loaded {
		return
	}
	policy.loaded = true

	prefix, modulesDir, modulesOwnerUID := currentNginxPathLayout()
	policy.prefix = prefix
	policy.modulesOwnerUID = modulesOwnerUID
	policy.local = targetFilesystemMatchesNginx()

	if policy.local {
		policy.loadLocal(modulesDir)
	} else {
		policy.loadRemote(modulesDir)
	}
	policy.loadIncludeRoots()
}

// loadIncludeRoots collects includeRoots and writeProtected. Each directory
// is kept as written and, on the target filesystem, also with its symlinks
// resolved, since a path is compared after resolving it. A directory that
// cannot be resolved is kept only as written, which trusts no include
// through it.
func (policy *nginxPathPolicy) loadIncludeRoots() {
	dirs := append([]string{nginx.GetConfPath(), includeBasePath()}, trustedIncludeDirs...)
	for _, dir := range dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		policy.includeRoots = append(policy.includeRoots, filepath.Clean(dir))
		if !policy.local {
			continue
		}
		if resolved, err := resolveNginxTargetPath(dir, false); err == nil {
			policy.includeRoots = append(policy.includeRoots, resolved)
		}
	}
	// The modules directory and the aliases confirmed for it. While it is
	// unknown, protected holds the conventional directories instead, which
	// an include has no reason to read.
	if policy.modulesDir != "" {
		policy.includeRoots = append(policy.includeRoots, policy.protected...)
	}

	policy.writeProtected = append(slices.Clone(policy.protected), policy.includeRoots...)
}

func (policy *nginxPathPolicy) loadLocal(modulesDir string) {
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
//
// The prefix is the --prefix `nginx -V` reports. A custom test or reload
// command that starts nginx with another prefix through -p is not modelled:
// relative paths are judged as if it were not there.
func (policy *nginxPathPolicy) fullName(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return policy.prefix + string(filepath.Separator) + name
}

// loadsInstalledModule reports whether a load_module argument names a module
// the system installed: a regular file inside the modules directory once
// symlinks and ".." are resolved, in a chain of directories up to the
// modules directory that belongs to root and only root can write to. It is
// false whenever the modules directory is unknown, so a caller that cannot
// step up fails closed.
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

// ownedLikeModulesDir checks the modules directory, the module file and
// every directory between them: each must belong to root (modulesOwnerUID)
// and be writable by nobody else. A file nginx created, such as a temp file
// of a worker, fails it, and so does every file of a modules directory that
// nginx chowned to the worker because a temp or cache path pointed at it.
// An owner the target does not report fails it too. Windows reports neither
// owners nor Unix modes, so it is skipped there.
func (policy *nginxPathPolicy) ownedLikeModulesDir(path string) bool {
	if nginx.TargetGOOS() == "windows" {
		return true
	}

	dirInfo, err := nginx.Lstat(policy.modulesDir)
	if err != nil {
		return false
	}
	owner, ok := nginx.Ownership(dirInfo)
	if !ok || owner.UID != policy.modulesOwnerUID || dirInfo.Mode().Perm()&0o022 != 0 {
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
// report, held to the same owners as ownedLikeModulesDir. The path is mapped onto the modules directory through the aliases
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
	if !ok || root.Kind != nginx.ModulesEntryDir || root.UID != policy.modulesOwnerUID || root.Perm&0o022 != 0 {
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

// writesIntoProtectedDir reports whether a path that directive makes nginx
// create files at, or in, reaches a directory in writeProtected: the modules
// directory, whose files load_module trusts, or a directory that includes
// read without the step-up, whose files nginx would parse as configuration.
// The master process opens a log path without variables, and creates the
// temp and cache paths, as root, so either would let request data become
// configuration at the next reload.
//
// For a directive that evaluates variables both the directory before the
// first variable and the whole path read literally are checked; what a
// variable expands to at request time is opened by a worker process, which
// cannot create files in the root owned modules or configuration
// directories, and a file it does create in the modules directory fails
// ownedLikeModulesDir. Any other directive treats '$' as an ordinary
// character, so the path is checked exactly as written.
//
// The path read literally is also refused when it is an ancestor of a
// protected directory: nginx creates a temp or cache path and hands it to
// the worker user, and a directory above the protected one handed over that
// way would let the protected one be replaced.
func (policy *nginxPathPolicy) writesIntoProtectedDir(directive, name string) bool {
	policy.load()
	if namesNoFile(directive, name) {
		return false
	}

	if policy.reachesDirs(policy.fullName(name), policy.writeProtected, true) {
		return true
	}
	if _, ok := variablePathDirectives[directive]; ok {
		if i := strings.IndexByte(name, '$'); i >= 0 {
			dir := name[:strings.LastIndexAny(name[:i], `/\`)+1]
			if dir != "" && policy.reachesDirs(policy.fullName(dir), policy.writeProtected, false) {
				return true
			}
		}
	}
	return false
}

// namesNoFile reports an argument of a write directive that nginx reads as
// a keyword rather than a path, compared case-sensitively as nginx does.
// With a prefix inside the configuration directory, as in the nginx.org
// packages, "off" would otherwise read as a file there.
func namesNoFile(directive, name string) bool {
	switch directive {
	case "access_log":
		return name == "off" || strings.HasPrefix(name, "syslog:")
	case "error_log":
		return name == "stderr" || strings.HasPrefix(name, "syslog:") || strings.HasPrefix(name, "memory:")
	case "proxy_store", "fastcgi_store", "uwsgi_store", "scgi_store":
		return name == "on" || name == "off"
	}
	return false
}

// resolveTarget resolves path the way the kernel would when it is created.
// Where the target filesystem is not nginx's own (external container and
// mounted SSH mode), the path is only cleaned and compared lexically,
// against the protected directories and the aliases of the modules
// directory the target confirmed. A lexical comparison agrees with the
// kernel only while no component is "..": after a symlink to a shallower
// directory, such as /var/run -> /run on most distributions, ".." climbs
// out of the symlink's target rather than out of the path as written, so
// /var/run/../etc/nginx is /etc/nginx. A path holding ".." therefore cannot
// be resolved there.
//
// ok is false for a path that cannot be resolved.
func (policy *nginxPathPolicy) resolveTarget(path string, leafMayBeHidden bool) (string, bool) {
	if !policy.local {
		if slices.Contains(splitPathComponents(path), "..") {
			return "", false
		}
		return filepath.Clean(path), true
	}
	resolved, err := resolveNginxTargetPath(path, leafMayBeHidden)
	return resolved, err == nil
}

// reachesDirs reports whether path, once resolved, lands in one of dirs or,
// with ancestors, is a directory one of them lies in. A path that cannot be
// resolved is treated as reaching one.
func (policy *nginxPathPolicy) reachesDirs(path string, dirs []string, ancestors bool) bool {
	resolved, ok := policy.resolveTarget(path, true)
	if !ok {
		return true
	}

	for _, dir := range dirs {
		if isPathWithin(resolved, dir) || (ancestors && isPathWithin(dir, resolved)) {
			return true
		}
	}
	return false
}

// includeStaysInTrustedDirs reports whether every file an include argument
// can make nginx read, now or once more files exist, lies in includeRoots.
// nginx writes into none of them without the step-up, so whatever such an
// include reads was written by a validated save or by the system. An include
// reaching anywhere else may read a file nginx itself fills with request
// data, such as a log, and is restricted.
//
// The directory part is resolved up to the first wildcard. A wildcard
// component and the components after it can only name entries that exist in
// a directory already checked, so each of their existing expansions is
// resolved and checked as well; ".." and wildcards that match "." or ".."
// are refused there, since they would leave a checked directory. The final
// component names files, not directories: one that does not exist yet can
// only be created in its directory, which is checked, and a symlink there
// was placed by the system, since no configuration creates one. Every error
// fails closed.
func (policy *nginxPathPolicy) includeStaysInTrustedDirs(argument string) bool {
	policy.load()

	full := includeFullPath(includeBasePath(), argument)
	if !filepath.IsAbs(full) {
		return false
	}
	volume := filepath.VolumeName(full)
	root := volume + string(filepath.Separator)
	components := splitPathComponents(full[len(volume):])
	if len(components) == 0 {
		return false
	}
	if last := components[len(components)-1]; last == "." || last == ".." {
		return false
	}
	dirs := components[:len(components)-1]

	// nginx hands the argument to glob(3), which reads backslash escapes,
	// only when it holds a wildcard character; otherwise it opens it as is.
	globbing := strings.ContainsAny(full, "*?[") && runtime.GOOS != "windows"
	firstWildcard := len(dirs)
	if globbing {
		for i, component := range dirs {
			if hasGlobMeta(component) {
				firstWildcard = i
				break
			}
		}
	}
	for _, component := range dirs[firstWildcard:] {
		if component == ".." || (hasGlobMeta(component) && (strings.HasPrefix(component, ".") || strings.HasPrefix(component, `\.`))) {
			return false
		}
	}

	literal := make([]string, firstWildcard)
	for i, component := range dirs[:firstWildcard] {
		if globbing {
			component = unescapeGlob(component)
		}
		literal[i] = component
	}
	// Where paths are compared lexically, resolveTarget refuses one holding
	// "..", since it cannot tell where ".." leads after a symlink.
	if !policy.withinIncludeRoots(root + strings.Join(literal, string(filepath.Separator))) {
		return false
	}
	if !policy.local {
		return true
	}

	for i := firstWildcard; i < len(dirs); i++ {
		matches, err := resolveIncludePattern(root + strings.Join(dirs[:i+1], "/"))
		if err != nil {
			return false
		}
		for _, match := range matches {
			if !policy.withinIncludeRoots(match) {
				return false
			}
		}
	}
	return true
}

// withinIncludeRoots reports whether dir resolves into includeRoots.
func (policy *nginxPathPolicy) withinIncludeRoots(dir string) bool {
	resolved, ok := policy.resolveTarget(dir, false)
	if !ok {
		return false
	}
	for _, root := range policy.includeRoots {
		if isPathWithin(resolved, root) {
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
// asked to create, change, rename or rename to when it resolves into the
// nginx modules directory, or into a conventional one while that is unknown,
// or when that directory lies inside it: renaming an ancestor away would
// let another directory take the modules directory's place. Configuration
// never belongs there, and keeping every writer out is what lets load_module
// trust the files that are. The configuration directory itself is not
// protected here, since nginx-ui writes configuration into it.
func ValidateConfigWritePath(path string) error {
	path = filepath.Clean(path)
	policy := nginxPathPolicy{}
	policy.load()
	if policy.reachesDirs(path, policy.protected, false) {
		return cosy.WrapErrorWithParams(ErrPathInNginxModulesDir, path)
	}
	if policy.reachesDirs(path, policy.protected, true) {
		return cosy.WrapErrorWithParams(ErrPathHoldsNginxModulesDir, path)
	}
	return nil
}
