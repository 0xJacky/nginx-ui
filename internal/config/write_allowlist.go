package config

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// The nginx master process runs as root, opens every log file whose path
// holds no variable, writes the pid file and creates the temp and cache
// directories, which it then hands to the worker user. A write directive is
// therefore a root file write whose content the configuration largely
// chooses: log_format text is written verbatim whatever its escape= mode.
// Keeping the writes out of the configuration and modules directories is not
// enough, since /etc/cron.d, /etc/profile.d, systemd unit directories or
// /root/.ssh would do as well. So without the two-factor step-up a write
// directive may only name a place nginx writes to by design, taken from how
// nginx was built and from settings only an administrator can change, never
// from the configuration being validated.
//
// Writes a worker process makes are not held to this: stored responses,
// profiles, core dumps in working_directory, and an access log whose path
// holds variables, which a worker opens per request. Workers never run as
// root ("user root" is refused for everyone), and the configuration can run
// code in them anyway through the Lua directives kept for OpenResty, so the
// worker user's own permissions bound those writes.

// configuredLogFileArgs are the `nginx -V` arguments naming a log file.
// The directory each lies in is a log directory.
var configuredLogFileArgs = []string{"--error-log-path", "--http-log-path"}

// configuredTempPathArgs are the `nginx -V` arguments naming a temp
// directory. The directory each lies in holds nginx's temp files, and cache
// paths are usually created next to them.
var configuredTempPathArgs = []string{
	"--http-client-body-temp-path",
	"--http-proxy-temp-path",
	"--http-fastcgi-temp-path",
	"--http-uwsgi-temp-path",
	"--http-scgi-temp-path",
}

// configuredRuntimeFileArgs are the `nginx -V` arguments naming the pid and
// lock files, which are allowed as exact files: their directory, such as
// /run, holds files of other services.
var configuredRuntimeFileArgs = []string{"--pid-path", "--lock-path"}

// prefixWriteDirs are where nginx writes below its prefix when it was built
// without the arguments above: logs/ for the logs and the pid and lock files,
// and one directory per temp path. The prefix itself is not allowed, since
// builds such as Gentoo's use /usr.
var prefixWriteDirs = []string{"logs", "client_body_temp", "proxy_temp", "fastcgi_temp", "uwsgi_temp", "scgi_temp"}

// conventionalWriteDirs are the log and cache directories distribution
// packages and the official images use, allowed even where `nginx -V` cannot
// be read or names others.
var conventionalWriteDirs = []string{"/var/log/nginx", "/var/cache/nginx"}

// conventionalRuntimeFiles are the pid files distribution packages use.
var conventionalRuntimeFiles = []string{"/run/nginx.pid", "/var/run/nginx.pid"}

// runtimeFileDirectives may also name one of writeAllowedFiles.
var runtimeFileDirectives = map[string]struct{}{"pid": {}, "lock_file": {}}

// workerWriteDirectives name paths only worker processes write to.
var workerWriteDirectives = map[string]struct{}{
	"proxy_store":               {},
	"fastcgi_store":             {},
	"uwsgi_store":               {},
	"scgi_store":                {},
	"working_directory":         {},
	"google_perftools_profiles": {},
}

// writtenByMaster reports whether the master process, as root, opens or
// creates the path a write statement names; see the comment at the top of
// this file.
func writtenByMaster(directive, name string) bool {
	if _, ok := workerWriteDirectives[directive]; ok {
		return false
	}
	if _, ok := variablePathDirectives[directive]; ok && strings.Contains(name, "$") {
		return false
	}
	return true
}

// writeAllowlistCandidates lists the directories and files nginx writes to by
// design, as written: from `nginx -V`, the prefix, the conventional places
// and the log settings an administrator configured (the log directory
// whitelist, the access and error log paths, the pid path, and the host log
// directory in SSH mode). A relative configure argument is taken relative to
// the prefix, as nginx's installer does. A filesystem root is never a
// candidate.
func (policy *nginxPathPolicy) writeAllowlistCandidates() (dirs, files []string) {
	policy.loadLayout()
	full := func(name string) string {
		if name == "" || filepath.IsAbs(name) || isTargetAbs(name) || policy.prefix == "" {
			return name
		}
		return filepath.Join(policy.prefix, name)
	}

	// A directory taken from a configure argument is never the prefix or
	// one holding it: --error-log-path=error.log or a temp path climbing out
	// with ".." would otherwise allow everything below the prefix, which is
	// /usr in builds such as Gentoo's.
	addConfiguredDir := func(dir string) {
		if policy.prefix == "" || !isPathWithin(policy.prefix, dir) {
			dirs = append(dirs, dir)
		}
	}
	for _, arg := range configuredLogFileArgs {
		if name := full(currentNginxConfigureArg(arg)); name != "" {
			addConfiguredDir(filepath.Dir(filepath.Clean(name)))
		}
	}
	for _, arg := range configuredTempPathArgs {
		if name := full(currentNginxConfigureArg(arg)); name != "" {
			addConfiguredDir(filepath.Dir(filepath.Clean(name)))
		}
	}
	for _, arg := range configuredRuntimeFileArgs {
		if name := full(currentNginxConfigureArg(arg)); name != "" {
			files = append(files, name)
		}
	}
	if policy.prefix != "" {
		for _, dir := range prefixWriteDirs {
			dirs = append(dirs, filepath.Join(policy.prefix, dir))
		}
	}
	dirs = append(dirs, conventionalWriteDirs...)
	files = append(files, conventionalRuntimeFiles...)

	nginxSettings := settings.NginxSettings
	dirs = append(dirs, nginxSettings.LogDirWhiteList...)
	for _, name := range []string{nginxSettings.AccessLogPath, nginxSettings.ErrorLogPath} {
		if name != "" {
			dirs = append(dirs, filepath.Dir(name))
		}
	}
	if nginxSettings.ControlMode() == settings.ControlModeHostViaSSH && nginxSettings.HostLogDir != "" {
		dirs = append(dirs, nginxSettings.HostLogDir)
	}
	if nginxSettings.PIDPath != "" {
		files = append(files, nginxSettings.PIDPath)
	}

	return slices.DeleteFunc(dirs, isUnusableWriteRoot), slices.DeleteFunc(files, isUnusableWriteRoot)
}

// isUnusableWriteRoot reports a candidate that cannot be compared with, or
// that would allow the whole filesystem: one that is not absolute, or is a
// filesystem root.
func isUnusableWriteRoot(path string) bool {
	if !filepath.IsAbs(path) && !isTargetAbs(path) {
		return true
	}
	clean := filepath.Clean(path)
	return clean == filepath.VolumeName(clean)+string(filepath.Separator) || slashPath(path) == "/"
}

// loadWriteAllowlist collects writeAllowedDirs and writeAllowedFiles. Like
// includeRoots, each is kept as written and, on the target, with its
// symlinks resolved, and a write path is compared after resolving it. A
// candidate the target cannot resolve is kept as written only, which allows
// no path reaching it through a symlink.
func (policy *nginxPathPolicy) loadWriteAllowlist() {
	dirs, files := policy.writeAllowlistCandidates()
	resolveAll := func(paths []string) []string {
		var allowed []string
		for _, path := range paths {
			allowed = append(allowed, filepath.Clean(path))
			if resolved, ok := policy.resolveTarget(path, true); ok {
				allowed = append(allowed, resolved)
			}
		}
		return allowed
	}
	policy.writeAllowedDirs = resolveAll(dirs)
	policy.writeAllowedFiles = resolveAll(files)
}

// writesOutsideAllowedDirs reports whether a path the master process
// creates or writes, once resolved, leaves writeAllowedDirs. /dev/stdout,
// /dev/stderr and /dev/null are allowed, and the pid and lock file may also
// be one of writeAllowedFiles. A path that cannot be resolved is outside.
// Paths only workers write are left to writesIntoProtectedDir.
//
// writesIntoProtectedDir runs first: an allowed directory may hold a
// protected one, such as a prefix holding the configuration directory, and
// writes there stay restricted.
func (policy *nginxPathPolicy) writesOutsideAllowedDirs(directive, name string) bool {
	if !writtenByMaster(directive, name) {
		return false
	}
	policy.load()
	_, runtimeFile := runtimeFileDirectives[directive]
	// isPathWithin ignores case, which only makes a check against protected
	// directories stricter. Against an allowlist it would loosen it: on a
	// case-sensitive filesystem /var/log/NGINX is another directory than
	// /var/log/nginx. Case is ignored only where the target's filesystem
	// does so itself; the target report always comes from a Linux container
	// or a POSIX SSH host.
	foldCase := policy.local && targetFoldsCase()
	for _, candidate := range policy.writeCandidates(directive, name) {
		resolved, ok := policy.resolveTarget(candidate, true)
		if !ok {
			return true
		}
		if isAllowedDevicePath(resolved) {
			continue
		}
		if runtimeFile && slices.ContainsFunc(policy.writeAllowedFiles, func(file string) bool {
			if foldCase {
				return strings.EqualFold(filepath.Clean(resolved), file)
			}
			return filepath.Clean(resolved) == file
		}) {
			continue
		}
		if !slices.ContainsFunc(policy.writeAllowedDirs, func(dir string) bool {
			return isAllowedPathWithin(resolved, dir, foldCase)
		}) {
			return true
		}
	}
	return false
}

// isAllowedPathWithin is isPathWithin for an allowlist: case is compared
// exactly unless foldCase is set.
func isAllowedPathWithin(path, dir string, foldCase bool) bool {
	if foldCase {
		return isPathWithin(path, dir)
	}
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	if path == dir {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(path, dir)
}

// targetFoldsCase reports a target whose filesystem treats differently cased
// spellings as one name, as macOS and Windows do by default.
func targetFoldsCase() bool {
	goos := nginx.TargetGOOS()
	return goos == "darwin" || goos == "windows"
}
