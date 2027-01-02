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
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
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
	// nginxConfigureArg reads one `nginx -V` configure argument, "" when
	// nginx does not report it. The write allowlist is built from it; see
	// nginxPathPolicy.loadWriteAllowlist. Tests replace it.
	nginxConfigureArg = nginx.GetConfigureArg
)

// Seams for the control modes whose target filesystem is not the one nginx
// sees; see nginx.TargetFilesystemMatchesNginx. Tests replace them.
var (
	targetFilesystemMatchesNginx = nginx.TargetFilesystemMatchesNginx
	inspectTargetModules         = nginx.InspectModulesDir
	resolveTargetPaths           = nginx.ResolveTargetPaths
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

func currentNginxConfigureArg(flag string) string {
	nginxPathLayoutMutex.RLock()
	configureArg := nginxConfigureArg
	nginxPathLayoutMutex.RUnlock()
	return configureArg(flag)
}

// SetNginxPathLayoutForTesting makes validation use prefix as the nginx
// prefix and modulesDir as its modules directory until restore is called.
// The user running the test, who owns the fake modules directory, stands in
// for root as its owner, and nginx is taken to report no other configure
// argument, so its log and temp directories are the ones under prefix. Only
// tests may call it; production reads the layout from `nginx -V`.
func SetNginxPathLayoutForTesting(prefix, modulesDir string) (restore func()) {
	nginxPathLayoutMutex.Lock()
	previous, previousOwnerUID, previousConfigureArg := nginxPathLayout, nginxModulesOwnerUID, nginxConfigureArg
	nginxPathLayout = func() (string, string) { return prefix, modulesDir }
	nginxModulesOwnerUID = os.Getuid()
	nginxConfigureArg = func(string) string { return "" }
	nginxPathLayoutMutex.Unlock()

	return func() {
		nginxPathLayoutMutex.Lock()
		nginxPathLayout, nginxModulesOwnerUID, nginxConfigureArg = previous, previousOwnerUID, previousConfigureArg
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
	layoutLoaded bool
	loaded       bool
	prefix       string
	// installedModulesDir is the modules directory `nginx -V` reports, as
	// written, "" when it is unknown.
	installedModulesDir string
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
	// paths and the target reported its modules directory. Modules are then
	// judged by that report.
	remote *nginx.ModulesInspection
	// local is set when paths are resolved on the target filesystem. Where
	// it is not, the target resolves them itself; see resolveTarget.
	local bool
	// targetPaths holds what the target reported for every path asked about
	// during this validation, an entry with ok unset for one it could not
	// resolve. It lives as long as the policy, which is one validation, so
	// a symlink changed on the target is seen by the next one.
	targetPaths map[string]targetPathResolution
	// pending are paths a validation is about to ask about, collected before
	// the policy loads so they go to the target in the same report as the
	// directories they are compared with.
	pending []string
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
	// writeAllowedDirs and writeAllowedFiles are the only places an nginx
	// write directive may name without the step-up: nginx's log and temp
	// directories, and its pid and lock files. See loadWriteAllowlist.
	writeAllowedDirs  []string
	writeAllowedFiles []string
	// dataDirs are the directories holding Nginx UI's own data files (app.ini,
	// database.db, inspect.db, local auto-backup storage directories). Service
	// tokens may not save root or alias directives that serve them or an
	// ancestor of them.
	dataDirs []string
	// dataFiles are specific private files (such as managed SSH host keys)
	// that may live outside dataDirs. Service tokens may not serve them or any
	// directory containing them.
	dataFiles []string
}

// targetPathResolution is one path as the target resolved it.
type targetPathResolution struct {
	path       string
	leafHidden bool
	ok         bool
}

// loadLayout reads what the policy needs before it can name the paths a
// configuration writes or includes: the prefix and the control mode.
func (policy *nginxPathPolicy) loadLayout() {
	if policy.layoutLoaded {
		return
	}
	policy.layoutLoaded = true

	prefix, modulesDir, modulesOwnerUID := currentNginxPathLayout()
	policy.prefix = prefix
	policy.installedModulesDir = modulesDir
	policy.modulesOwnerUID = modulesOwnerUID
	policy.local = targetFilesystemMatchesNginx()
}

func (policy *nginxPathPolicy) load() {
	if policy.loaded {
		return
	}
	policy.loadLayout()
	policy.loaded = true

	if policy.local {
		policy.loadLocal(policy.installedModulesDir)
	} else {
		// One report covers the directories paths are compared with and
		// every path collected so far.
		pending := policy.pending
		policy.pending = nil
		policy.resolveOnTarget(append(policy.remoteRootCandidates(), pending...)...)
		policy.loadRemote(policy.installedModulesDir)
	}
	policy.loadIncludeRoots()
	policy.loadWriteAllowlist()
	policy.loadDataDirs()
}

// remoteRootCandidates are the directories that protected, includeRoots and
// dataDirs are built from, for resolving them on the target.
func (policy *nginxPathPolicy) remoteRootCandidates() []string {
	dirs := append(policy.conventionalDirs(), nginx.GetConfPath(), includeBasePath())
	dirs = append(dirs, trustedIncludeDirs...)
	dirs = append(dirs, policy.dataDirCandidates()...)
	dirs = append(dirs, policy.dataFileCandidates()...)
	allowedDirs, allowedFiles := policy.writeAllowlistCandidates()
	return append(append(dirs, allowedDirs...), allowedFiles...)
}

// targetResolvesPaths reports whether paths are resolved by the target's
// report, loading the layout only then, so a local validation without
// statements that need it still never asks nginx for it.
func (policy *nginxPathPolicy) targetResolvesPaths() bool {
	if !policy.layoutLoaded && targetFilesystemMatchesNginx() {
		return false
	}
	policy.loadLayout()
	return !policy.local
}

// prefetch registers paths the validation will ask about. Where the target
// resolves paths, they join the first report; once the policy has loaded
// they are resolved together right away. Elsewhere it does nothing.
func (policy *nginxPathPolicy) prefetch(paths ...string) {
	if len(paths) == 0 || !policy.targetResolvesPaths() {
		return
	}
	if !policy.loaded {
		policy.pending = append(policy.pending, paths...)
		return
	}
	policy.resolveOnTarget(paths...)
}

// prefetchStatements registers the paths the write and include statements
// of content name, and with includes, those of every file it includes.
func (policy *nginxPathPolicy) prefetchStatements(path string, content []byte, includes bool) {
	if !policy.targetResolvesPaths() {
		return
	}

	var paths []string
	collect := func(statement []string) {
		if len(statement) < 2 {
			return
		}
		directive := strings.ToLower(statement[0])
		switch {
		case directive == "include":
			if argument, ok := parseIncludeArgument(statement[1]); ok && len(statement) == 2 {
				paths = append(paths, argument.literalDir)
			}
		case directive == "root" || directive == "alias":
			if strings.Contains(statement[1], "$") {
				if prefixDir, ok := parseSafeVariablePath(statement[1]); ok {
					paths = append(paths, policy.fullName(prefixDir))
				}
			} else {
				paths = append(paths, policy.fullName(statement[1]))
			}
		default:
			for _, name := range nginxWritePathArguments(statement) {
				paths = append(paths, policy.writeCandidates(directive, name)...)
			}
		}
	}
	if includes {
		VisitStatementsWithIncludes(path, content, func(statement []string, _ int) { collect(statement) })
	} else {
		_ = visitConfigStatementsAsNginx(content, func(statement []string) error {
			collect(statement)
			return nil
		})
	}
	policy.prefetch(paths...)
}

// isTargetAbs reports a path the target, a Linux container or an SSH host,
// reads as absolute, whatever separator nginx-ui's own system uses.
func isTargetAbs(path string) bool {
	return strings.HasPrefix(filepath.ToSlash(path), "/")
}

// resolveOnTarget asks the target, in one report, about each path not
// asked about yet. A path the report leaves out, or every path when it
// fails, is recorded as unresolvable.
func (policy *nginxPathPolicy) resolveOnTarget(paths ...string) {
	if policy.targetPaths == nil {
		policy.targetPaths = map[string]targetPathResolution{}
	}

	var ask []string
	for _, path := range paths {
		if !isTargetAbs(path) || slices.Contains(splitPathComponents(path), "..") {
			continue
		}
		key := filepath.Clean(path)
		if _, ok := policy.targetPaths[key]; ok || slices.Contains(ask, key) {
			continue
		}
		ask = append(ask, key)
	}
	if len(ask) == 0 {
		return
	}

	slashed := make([]string, len(ask))
	for i, key := range ask {
		slashed[i] = filepath.ToSlash(key)
	}
	resolved, err := resolveTargetPaths(slashed)
	for i, key := range ask {
		result, ok := resolved[slashed[i]]
		if err != nil || !ok {
			policy.targetPaths[key] = targetPathResolution{}
			continue
		}
		policy.targetPaths[key] = targetPathResolution{
			path:       filepath.Clean(filepath.FromSlash(result.Path)),
			leafHidden: result.LeafHidden,
			ok:         true,
		}
	}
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
		if resolved, ok := policy.resolveTarget(dir, false); ok {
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

// loadDataDirs collects the directories and files holding Nginx UI's own data,
// both as written and with symlinks resolved.
func (policy *nginxPathPolicy) loadDataDirs() {
	for _, dir := range policy.dataDirCandidates() {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		clean := filepath.Clean(dir)
		if !slices.Contains(policy.dataDirs, clean) {
			policy.dataDirs = append(policy.dataDirs, clean)
		}
		if resolved, ok := policy.resolveTarget(clean, true); ok && !slices.Contains(policy.dataDirs, resolved) {
			policy.dataDirs = append(policy.dataDirs, resolved)
		}
	}
	for _, file := range policy.dataFileCandidates() {
		if file == "" || !filepath.IsAbs(file) {
			continue
		}
		clean := filepath.Clean(file)
		if !slices.Contains(policy.dataFiles, clean) {
			policy.dataFiles = append(policy.dataFiles, clean)
		}
		if resolved, ok := policy.resolveTarget(clean, true); ok && !slices.Contains(policy.dataFiles, resolved) {
			policy.dataFiles = append(policy.dataFiles, resolved)
		}
	}
}

func (policy *nginxPathPolicy) dataDirCandidates() []string {
	var dirs []string
	addExactDir := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		if !filepath.IsAbs(dir) {
			absDir, err := filepath.Abs(dir)
			if err != nil {
				return
			}
			dir = absDir
		}
		dir = filepath.Clean(dir)
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
			resolvedDir = filepath.Clean(resolvedDir)
			if !slices.Contains(dirs, resolvedDir) {
				dirs = append(dirs, resolvedDir)
			}
		}
	}
	addDirOfFile := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if !filepath.IsAbs(path) {
			absPath, err := filepath.Abs(path)
			if err != nil {
				return
			}
			path = absPath
		}
		addExactDir(filepath.Dir(path))
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			addExactDir(filepath.Dir(resolved))
		}
	}
	if cosysettings.ConfPath != "" {
		addDirOfFile(cosysettings.ConfPath)
		addDirOfFile(filepath.Join(filepath.Dir(cosysettings.ConfPath), settings.DatabaseSettings.GetName()+".db"))
	}
	if inspectDB := settings.InspectSettings.GetDatabasePath(); inspectDB != "" && !strings.HasPrefix(inspectDB, "file:") && inspectDB != ":memory:" {
		addDirOfFile(inspectDB)
	}
	for _, backupDir := range localAutoBackupStorageDirs() {
		addExactDir(backupDir)
	}
	return dirs
}

func (policy *nginxPathPolicy) dataFileCandidates() []string {
	var files []string
	addFile := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if !filepath.IsAbs(path) {
			absPath, err := filepath.Abs(path)
			if err != nil {
				return
			}
			path = absPath
		}
		clean := filepath.Clean(path)
		if !slices.Contains(files, clean) {
			files = append(files, clean)
		}
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			resolved = filepath.Clean(resolved)
			if !slices.Contains(files, resolved) {
				files = append(files, resolved)
			}
		}
	}
	addFile(settings.DefaultHostPrivateKeyPath)
	if hostKey := settings.NginxSettings.GetHostPrivateKeyPath(); hostKey != settings.DefaultHostPrivateKeyPath {
		addFile(hostKey)
	}
	return files
}

func localAutoBackupStorageDirs() []string {
	if query.AutoBackup == nil {
		return nil
	}
	tasks, err := query.AutoBackup.Where(query.AutoBackup.StorageType.Eq(string(model.StorageTypeLocal))).Find()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, task := range tasks {
		dir := strings.TrimSpace(task.StoragePath)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			absDir, absErr := filepath.Abs(dir)
			if absErr != nil {
				continue
			}
			dir = absDir
		}
		dir = filepath.Clean(dir)
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func (policy *nginxPathPolicy) reachesProtectedData(path string) bool {
	resolved, ok := policy.resolveTarget(path, true)
	if !ok {
		return true
	}
	return policy.reachesResolvedProtectedData(resolved)
}

func (policy *nginxPathPolicy) reachesResolvedProtectedData(resolved string) bool {
	for _, dir := range policy.dataDirs {
		if isPathWithin(resolved, dir) || isPathWithin(dir, resolved) {
			return true
		}
	}
	for _, file := range policy.dataFiles {
		if isPathWithin(resolved, file) || isPathWithin(file, resolved) {
			return true
		}
	}
	return false
}

// safeDataDirPathVariables lists Nginx built-in variables whose values cannot
// contain path separators or ".." (provided non-regex server_name values also
// exclude them), so a root or alias with a fixed directory prefix outside the
// data directory stays inside that prefix when using only these variables.
var safeDataDirPathVariables = map[string]struct{}{
	"host":        {},
	"http_host":   {},
	"server_name": {},
	"scheme":      {},
	"server_port": {},
	"hostname":    {},
	"server_addr": {},
	"remote_addr": {},
}

func isNginxVarChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

// parseSafeVariablePath inspects a root or alias argument that contains '$'.
// It returns the fixed literal directory prefix before the first variable when:
//  1. there is a directory separator before the first '$',
//  2. every variable reference uses only safeDataDirPathVariables, and
//  3. the suffix cannot form a ".." path component whether variables expand to
//     empty strings or single dots.
func parseSafeVariablePath(name string) (string, bool) {
	firstVar := strings.IndexByte(name, '$')
	if firstVar < 0 {
		return "", false
	}
	before := name[:firstVar]
	sep := strings.LastIndexAny(before, `/\`)
	if sep < 0 {
		return "", false
	}
	prefixDir := before[:sep+1]

	var withEmpty, withDot strings.Builder
	withEmpty.WriteString(before[sep+1:])
	withDot.WriteString(before[sep+1:])

	for i := firstVar; i < len(name); {
		if name[i] != '$' {
			withEmpty.WriteByte(name[i])
			withDot.WriteByte(name[i])
			i++
			continue
		}
		i++
		if i >= len(name) {
			return "", false
		}
		var varName string
		if name[i] == '{' {
			i++
			start := i
			for i < len(name) && isNginxVarChar(name[i]) {
				i++
			}
			if i == start || i >= len(name) || name[i] != '}' {
				return "", false
			}
			varName = name[start:i]
			i++
		} else {
			start := i
			for i < len(name) && isNginxVarChar(name[i]) {
				i++
			}
			if i == start {
				return "", false
			}
			varName = name[start:i]
		}
		if _, allowed := safeDataDirPathVariables[varName]; !allowed {
			return "", false
		}
		withDot.WriteByte('.')
	}

	if slices.Contains(splitPathComponents(withEmpty.String()), "..") ||
		slices.Contains(splitPathComponents(withDot.String()), "..") {
		return "", false
	}
	return prefixDir, true
}

// isUnsafeServerNameForDataDir reports whether a server_name argument can
// inject ".." (or path separators in a non-regex name), which would let $host
// or $server_name traverse out of a fixed root/alias prefix.
func isUnsafeServerNameForDataDir(name string) bool {
	if strings.Contains(name, "..") {
		return true
	}
	if strings.HasPrefix(name, "~") {
		return false
	}
	return strings.ContainsAny(name, `/\`)
}

// locationContext describes the enclosing Nginx location block for an alias
// statement so off-by-slash prefix traversal can be checked.
type locationContext struct {
	modifier string // "", "=", "^~", "~", "~*"
	pattern  string
}

func (loc *locationContext) aliasNeedsParentCheck(aliasArg string, isWindows bool) bool {
	if loc == nil {
		// Unknown enclosing location (for example, inside a standalone snippet
		// or included file): conservatively check the parent directory too.
		return true
	}
	switch loc.modifier {
	case "=", "~", "~*":
		// Exact and regex locations do not perform prefix subtraction +
		// raw remainder concatenation onto alias.
		return false
	default:
		// Prefix location ("", "^~"): safe against sibling/parent off-by-slash
		// traversal only when both the location prefix and the alias target end
		// with a path separator. On POSIX systems, "\" is a normal filename
		// character, not a path separator.
		hasTrailingSep := strings.HasSuffix(aliasArg, "/") || (isWindows && strings.HasSuffix(aliasArg, `\`))
		return !strings.HasSuffix(loc.pattern, "/") || !hasTrailingSep
	}
}

func isSlashOrBackslash(c byte) bool {
	return c == '/' || c == '\\'
}

func windowsVolumeName(path string) string {
	if len(path) >= 2 && ((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) && path[1] == ':' {
		return path[:2]
	}
	return ""
}

func isWindowsDriveRelative(path string) bool {
	if windowsVolumeName(path) == "" {
		return false
	}
	return len(path) == 2 || !isSlashOrBackslash(path[2])
}

func hasWindowsDrivePrefix(path string) bool {
	return windowsVolumeName(path) != "" && !isWindowsDriveRelative(path)
}

// resolveDataDirCandidate resolves target against prefix for servesDataDirTarget.
// On Windows, double-slash/UNC/device paths ("\\", "//", "/\", "\/") and
// drive-relative paths ("C:foo") fail closed; single leading "/" or "\" paths
// resolve against prefix's drive root, and relative targets require prefix to
// carry a non-drive-relative drive prefix.
func resolveDataDirCandidate(target, prefix string, isWindows bool) (string, bool) {
	if !isWindows {
		if !filepath.IsAbs(target) && prefix == "" {
			return "", false
		}
		if filepath.IsAbs(target) {
			return target, true
		}
		return prefix + string(filepath.Separator) + target, true
	}

	if len(target) >= 2 && isSlashOrBackslash(target[0]) && isSlashOrBackslash(target[1]) {
		return "", false
	}
	if isWindowsDriveRelative(target) {
		return "", false
	}
	if windowsVolumeName(target) != "" {
		return target, true
	}
	if len(target) > 0 && isSlashOrBackslash(target[0]) {
		if !hasWindowsDrivePrefix(prefix) {
			return "", false
		}
		return windowsVolumeName(prefix) + target, true
	}
	if !hasWindowsDrivePrefix(prefix) {
		return "", false
	}
	return strings.TrimRight(prefix, `/\`) + `\` + target, true
}

// servesDataDir reports whether a root or alias argument can make Nginx serve
// Nginx UI's data directory, a file inside it, an ancestor of it, or a symlink
// leading to it. Variable paths are allowed only when they have a fixed
// directory prefix outside the data directory, reference only safe built-in
// variables, and cannot form ".." components.
func (policy *nginxPathPolicy) servesDataDir(name string) bool {
	return policy.servesDataDirTarget(name, false)
}

// servesDataDirAlias checks an alias directive together with its enclosing
// location block so off-by-slash prefix mismatches cannot reach sibling or
// parent directories containing Nginx UI's data directory.
func (policy *nginxPathPolicy) servesDataDirAlias(name string, loc *locationContext) bool {
	trimmed := strings.TrimSpace(name)
	return policy.servesDataDirTarget(trimmed, loc.aliasNeedsParentCheck(trimmed, runtime.GOOS == "windows"))
}

func (policy *nginxPathPolicy) servesDataDirTarget(name string, checkParent bool) bool {
	policy.load()
	if len(policy.dataDirs) == 0 && len(policy.dataFiles) == 0 {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	target := name
	if strings.Contains(name, "$") {
		prefixDir, ok := parseSafeVariablePath(name)
		if !ok {
			return true
		}
		target = prefixDir
	}
	candidate, ok := resolveDataDirCandidate(target, policy.prefix, runtime.GOOS == "windows")
	if !ok {
		return true
	}
	if !filepath.IsAbs(candidate) {
		return true
	}
	if isWrittenProcessRelativePath(candidate) {
		return true
	}
	policy.prefetch(candidate)
	if policy.reachesProtectedData(candidate) {
		return true
	}
	if checkParent {
		// Check both the lexical parent (before symlink resolution) and the
		// resolved parent (after symlink resolution) so an off-by-slash alias
		// cannot reach a sibling or parent holding protected data.
		lexicalParent := filepath.Dir(filepath.Clean(candidate))
		if lexicalParent != filepath.Clean(candidate) {
			policy.prefetch(lexicalParent)
			if policy.reachesProtectedData(lexicalParent) {
				return true
			}
		}
		resolved, ok := policy.resolveTarget(candidate, true)
		if !ok {
			return true
		}
		resolvedParent := filepath.Dir(resolved)
		if resolvedParent != resolved && policy.reachesResolvedProtectedData(resolvedParent) {
			return true
		}
	}
	return false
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
// packages. Paths compared with it are resolved on the target, so the
// aliases only make the comparison stricter. While the directory is
// unknown, the conventional directories are protected both as written and
// as the target resolves them.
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
		if resolved, ok := policy.resolveTarget(dir, true); ok {
			policy.protected = append(policy.protected, resolved)
		}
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
	if policy.modulesDir == "" || name == "" || isWrittenProcessRelativePath(policy.fullName(name)) {
		return false
	}
	if policy.remote != nil {
		return policy.remoteLoadsInstalledModule(name)
	}

	resolved, err := resolveNginxTargetPath(policy.fullName(name), false)
	if err != nil || isResolvedProcessRelativePath(resolved) || !isPathWithin(resolved, policy.modulesDir) {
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
	candidates := policy.writeCandidates(directive, name)
	policy.prefetch(candidates...)
	for i, candidate := range candidates {
		if isWrittenProcessRelativePath(candidate) {
			return true
		}
		// The first candidate is the path read literally, the second the
		// directory before the first variable.
		if policy.reachesDirs(candidate, policy.writeProtected, i == 0) {
			return true
		}
	}
	return false
}

// writeCandidates are the paths writesIntoProtectedDir checks for one write
// statement: the path read literally and, for a directive that evaluates
// variables, the directory before the first one. A keyword names none.
func (policy *nginxPathPolicy) writeCandidates(directive, name string) []string {
	if namesNoFile(directive, name) {
		return nil
	}
	candidates := []string{policy.fullName(name)}
	if _, ok := variablePathDirectives[directive]; ok {
		if i := strings.IndexByte(name, '$'); i >= 0 {
			if dir := name[:strings.LastIndexAny(name[:i], `/\`)+1]; dir != "" {
				candidates = append(candidates, policy.fullName(dir))
			}
		}
	}
	return candidates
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
	case "state_path":
		return name == "off"
	}
	return false
}

// resolveTarget resolves path the way the kernel would when it is created.
// Where the target filesystem is not nginx's own (external container and
// mounted SSH mode), the target resolves it: the real path of its longest
// existing ancestor, followed by the components that do not exist yet. A
// merged /usr, where /lib leads to /usr/lib, or a symlink into the
// configuration directory is therefore seen for what it is. The directories
// it is compared with are resolved the same way.
//
// A path holding ".." is still refused there, as defence in depth: the
// target is asked about cleaned paths only, and after a symlink to a
// shallower directory, such as /var/run -> /run, ".." climbs out of the
// symlink's target rather than out of the path as written.
//
// A resolution that ends in /proc or /sys, or locally passes through either,
// fails with errProcessRelativePath: the resolving process is not nginx, so
// what it found there is not what nginx opens. So does one that ends in /dev
// other than allowedDevicePaths, a device no configuration has reason to
// name.
//
// ok is false for a path that cannot be resolved, which includes every
// path while the target cannot be asked.
func (policy *nginxPathPolicy) resolveTarget(path string, leafMayBeHidden bool) (string, bool) {
	resolved, err := policy.resolveTargetPath(path, leafMayBeHidden)
	return resolved, err == nil
}

// errTargetPathUnresolved fails a path the target did not resolve.
var errTargetPathUnresolved = errors.New("path could not be resolved on the nginx target")

// resolveTargetPath is resolveTarget, saying why a path was not resolved.
func (policy *nginxPathPolicy) resolveTargetPath(path string, leafMayBeHidden bool) (string, error) {
	var resolved string
	if !policy.local {
		if !isTargetAbs(path) || slices.Contains(splitPathComponents(path), "..") {
			return "", errTargetPathUnresolved
		}
		key := filepath.Clean(path)
		policy.resolveOnTarget(key)
		result := policy.targetPaths[key]
		if !result.ok || (result.leafHidden && !leafMayBeHidden) {
			return "", errTargetPathUnresolved
		}
		resolved = result.path
	} else {
		var err error
		if resolved, err = resolveNginxTargetPath(path, leafMayBeHidden); err != nil {
			return "", err
		}
	}
	if isResolvedProcessRelativePath(resolved) {
		return "", errProcessRelativePath
	}
	return resolved, nil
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

	if isWrittenProcessRelativePath(includeFullPath(includeBasePath(), argument)) {
		return false
	}
	include, ok := parseIncludeArgument(argument)
	if !ok || !policy.withinIncludeRoots(include.literalDir) {
		return false
	}

	// Where the target resolves paths, the wildcard expansions are the ones
	// the shared configuration directory shows, each resolved on the target
	// in one report. Wildcards below a directory only the target has expand
	// to nothing here; such directories are system ones nothing the
	// configuration controls writes into.
	var matches []string
	for i := include.firstWildcard; i < len(include.dirs); i++ {
		expanded, err := resolveIncludePattern(include.root + strings.Join(include.dirs[:i+1], "/"))
		if err != nil {
			return false
		}
		matches = append(matches, expanded...)
	}
	policy.prefetch(matches...)
	for _, match := range matches {
		if !policy.withinIncludeRoots(match) {
			return false
		}
	}
	return true
}

// includeArgument is an include argument split the way
// includeStaysInTrustedDirs checks it.
type includeArgument struct {
	// root is the volume and separator the full path starts with.
	root string
	// dirs are the components before the last one.
	dirs []string
	// firstWildcard is the index of the first component of dirs holding a
	// wildcard, len(dirs) when none does.
	firstWildcard int
	// literalDir is the directory before firstWildcard, unescaped.
	literalDir string
}

// parseIncludeArgument splits an include argument into the directory before
// its first wildcard and the components after it. It is false for an
// argument whose files cannot be told without resolving more than that:
// one that is not absolute once the include base is applied, ends in "." or
// "..", or holds ".." or a wildcard matching "." or ".." after a wildcard.
func parseIncludeArgument(argument string) (includeArgument, bool) {
	full := includeFullPath(includeBasePath(), argument)
	if !filepath.IsAbs(full) {
		return includeArgument{}, false
	}
	volume := filepath.VolumeName(full)
	root := volume + string(filepath.Separator)
	components := splitPathComponents(full[len(volume):])
	if len(components) == 0 {
		return includeArgument{}, false
	}
	if last := components[len(components)-1]; last == "." || last == ".." {
		return includeArgument{}, false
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
			return includeArgument{}, false
		}
	}

	literal := make([]string, firstWildcard)
	for i, component := range dirs[:firstWildcard] {
		if globbing {
			component = unescapeGlob(component)
		}
		literal[i] = component
	}
	return includeArgument{
		root:          root,
		dirs:          dirs,
		firstWildcard: firstWildcard,
		literalDir:    root + strings.Join(literal, string(filepath.Separator)),
	}, true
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
//
// The walk runs in nginx-ui's process, or in an SFTP server's, not in nginx,
// so it never enters /proc or /sys, whose magic links lead to the walking
// process's own working directory, root and open files; it fails with
// errProcessRelativePath there instead. It stops at a final component that
// is one of allowedDevicePaths, which each process opens as its own stream,
// rather than following /dev/stdout into /proc/self/fd. That is what keeps a
// log symlinked to /dev/stdout, as in the official nginx image, resolvable.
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
		if len(pending) == 0 && isAllowedDevicePath(next) {
			resolved = next
			continue
		}
		if entersProcessRelativeRoot(next) {
			return "", errProcessRelativePath
		}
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
//
// The path is judged as given, so a ".." in it is resolved after the
// symlinks before it, or refused where the target resolves paths, and also
// cleaned, since a caller may write to the cleaned spelling. A path that
// cannot be resolved is refused with ErrPathNotResolvedOnNginxTarget, unless
// the target cannot resolve paths at all; see lexicalWritePathError.
//
// A path in /proc, /sys or /dev as written, other than allowedDevicePaths,
// or one whose resolution ends in or passes through /proc or /sys, or ends
// in /dev other than allowedDevicePaths, is refused with ErrPathIsProcessRelative: where it leads depends on the
// process that opens it.
func ValidateConfigWritePath(path string) error {
	policy := nginxPathPolicy{}
	return policy.validateConfigWritePath(path)
}

func (policy *nginxPathPolicy) validateConfigWritePath(path string) error {
	spellings := []string{path}
	if cleaned := filepath.Clean(path); cleaned != path {
		spellings = append(spellings, cleaned)
	}
	for _, spelling := range spellings {
		if isWrittenProcessRelativePath(spelling) {
			return cosy.WrapErrorWithParams(ErrPathIsProcessRelative, filepath.Clean(path))
		}
	}
	policy.prefetch(spellings...)
	policy.load()
	for _, spelling := range spellings {
		resolved, err := policy.resolveTargetPath(spelling, true)
		if errors.Is(err, errProcessRelativePath) {
			return cosy.WrapErrorWithParams(ErrPathIsProcessRelative, filepath.Clean(path))
		}
		if err != nil {
			if policy.targetReportUnavailable() {
				if err := policy.lexicalWritePathError(path, spelling); err != nil {
					return err
				}
				continue
			}
			return cosy.WrapErrorWithParams(ErrPathNotResolvedOnNginxTarget, filepath.Clean(path))
		}
		if err := writePathInDirsError(path, resolved, policy.protected); err != nil {
			return err
		}
	}
	return nil
}

// writePathInDirsError refuses resolved, the resolution of path, when it
// lies in one of dirs or holds one of them.
func writePathInDirsError(path, resolved string, dirs []string) error {
	for _, dir := range dirs {
		if isPathWithin(resolved, dir) {
			return cosy.WrapErrorWithParams(ErrPathInNginxModulesDir, filepath.Clean(path))
		}
	}
	for _, dir := range dirs {
		if isPathWithin(dir, resolved) {
			return cosy.WrapErrorWithParams(ErrPathHoldsNginxModulesDir, filepath.Clean(path))
		}
	}
	return nil
}

// targetReportUnavailable reports that the target resolves paths but its
// report resolved not even the configuration directory, which always exists
// there: the target has no /bin/sh, as in distroless images, its readlink
// lacks -f, or it cannot be reached. A report that resolves the
// configuration directory but not some other path is available, and that
// path stays unresolved.
func (policy *nginxPathPolicy) targetReportUnavailable() bool {
	if policy.local {
		return false
	}
	confDir := nginx.GetConfPath()
	if !isTargetAbs(confDir) {
		return true
	}
	policy.resolveOnTarget(confDir)
	return !policy.targetPaths[filepath.Clean(confDir)].ok
}

// lexicalWritePathError judges spelling, one spelling of path that nginx-ui
// itself writes, while the target report is unavailable. Every caller
// already confines these writes to the configuration directory, and
// refusing them all would lock out every remote save, rename, mkdir and
// certificate write even after the step-up. So the path is compared as
// written, after refusing "..", which only a resolution could place, with
// the protected directories and the aliases that commonly reach the modules
// directory through a symlink: the configuration directory's and the
// prefix's "modules" entries. Write and include directives are not judged
// this way: a path in them the target cannot resolve stays restricted.
func (policy *nginxPathPolicy) lexicalWritePathError(path, spelling string) error {
	if !isTargetAbs(spelling) || slices.Contains(splitPathComponents(spelling), "..") {
		return cosy.WrapErrorWithParams(ErrPathNotResolvedOnNginxTarget, filepath.Clean(path))
	}
	dirs := slices.Clone(policy.protected)
	dirs = append(dirs, filepath.Join(nginx.GetConfPath(), "modules"))
	if policy.prefix != "" {
		dirs = append(dirs, filepath.Join(policy.prefix, "modules"))
	}
	if policy.installedModulesDir != "" {
		dirs = append(dirs, filepath.Clean(policy.installedModulesDir))
	}
	return writePathInDirsError(path, filepath.Clean(spelling), dirs)
}
