package config

import (
	"path"
	"strings"
)

// privilegedWorkerGroups are the system groups whose members reach
// root-equivalent resources on common Linux distributions: the root group,
// the sudo and administrator groups, the container and virtual machine
// runtimes, raw disks, the shadow password file and the system logs. Worker
// processes running in one of them can, for example, talk to the Docker API
// through /var/run/docker.sock or read /etc/shadow, so "user <name> <group>"
// with such a group needs the step-up. Names are compared in lower case.
//
// Only names are listed. Apart from gid 0, which configuresPrivilegedWorkerGroup
// checks on its own, the numeric gid of these groups differs between
// distributions and hosts.
var privilegedWorkerGroups = map[string]struct{}{
	"root":            {},
	"wheel":           {},
	"sudo":            {},
	"admin":           {},
	"adm":             {},
	"docker":          {},
	"podman":          {},
	"lxd":             {},
	"libvirt":         {},
	"kvm":             {},
	"disk":            {},
	"shadow":          {},
	"systemd-journal": {},
}

// upstreamPassDirectives connect a request to an upstream address given
// directly as their argument, which may be a unix: socket path.
var upstreamPassDirectives = map[string]struct{}{
	"proxy_pass":     {},
	"fastcgi_pass":   {},
	"uwsgi_pass":     {},
	"scgi_pass":      {},
	"grpc_pass":      {},
	"memcached_pass": {},
}

// containerRuntimeSocketNames are the control sockets of the container
// runtimes. Whoever can send requests to one of them can start a privileged
// container and so controls the host.
var containerRuntimeSocketNames = []string{
	"docker.sock",
	"containerd.sock",
	"podman.sock",
	"crio.sock",
}

// containerRuntimeSocketDirs hold Docker's further control and plugin
// sockets.
var containerRuntimeSocketDirs = []string{
	"/run/docker",
	"/var/run/docker",
}

// configuresRootWorkers reports "user root" and "user 0": worker processes
// running as uid 0.
func configuresRootWorkers(statement []string) bool {
	if len(statement) < 2 {
		return false
	}

	return isRootAccount(statement[1])
}

// configuresPrivilegedWorkerGroup reports a user directive whose worker
// processes would run in a privileged group, see privilegedWorkerGroups.
// Like nginx, a statement without a group uses the user name as the group
// name, so "user docker" is checked as group "docker" as well.
func configuresPrivilegedWorkerGroup(statement []string) bool {
	if len(statement) < 2 {
		return false
	}

	group := statement[1]
	if len(statement) > 2 {
		group = statement[2]
	}
	if isRootAccount(group) {
		return true
	}

	_, privileged := privilegedWorkerGroups[strings.ToLower(group)]
	return privileged
}

// isRootAccount reports the name "root" or the numeric id 0, written with any
// number of zeros.
func isRootAccount(name string) bool {
	if strings.EqualFold(name, "root") {
		return true
	}

	return name != "" && strings.Trim(name, "0") == ""
}

// reachesContainerRuntimeSocket reports a *_pass directive, or an upstream
// server, whose address is a container runtime's control socket, such as
// "proxy_pass http://unix:/var/run/docker.sock:/" or
// "server unix:/run/containerd/containerd.sock". Only the address written in
// the statement is checked: one assembled from variables at request time, or
// a socket reached through a symbolic link, cannot be seen here.
func reachesContainerRuntimeSocket(directive string, statement []string) bool {
	if len(statement) < 2 {
		return false
	}

	_, passes := upstreamPassDirectives[directive]
	if !passes && directive != "server" {
		return false
	}

	return isContainerRuntimeSocketAddress(statement[1])
}

// isContainerRuntimeSocketAddress reports an nginx address naming a
// container runtime control socket, with or without a scheme in front:
// "unix:/path", "http://unix:/path:/uri", "grpc://unix:/path" and so on.
// nginx matches both the scheme and "unix:" case-insensitively, and so does
// this check; comparing the path in lower case as well only widens it.
func isContainerRuntimeSocketAddress(address string) bool {
	address = strings.ToLower(address)
	if scheme, rest, found := strings.Cut(address, "://"); found && isURLScheme(scheme) {
		address = rest
	}

	socket, ok := strings.CutPrefix(address, "unix:")
	if !ok {
		return false
	}

	// The http forms end the path at the first ':' and pass the rest as the
	// URI, the others take the whole remainder as the path. Both are checked.
	candidates := []string{socket}
	if before, _, found := strings.Cut(socket, ":"); found {
		candidates = append(candidates, before)
	}

	for _, candidate := range candidates {
		if isContainerRuntimeSocketPath(candidate) {
			return true
		}
	}

	return false
}

func isContainerRuntimeSocketPath(socket string) bool {
	if socket == "" {
		return false
	}

	// A relative socket path is resolved against the working directory of
	// nginx, normally the root directory.
	if !strings.HasPrefix(socket, "/") {
		socket = "/" + socket
	}
	cleaned := path.Clean(socket)
	base := path.Base(cleaned)
	for _, name := range containerRuntimeSocketNames {
		if strings.Contains(base, name) {
			return true
		}
	}

	for _, dir := range containerRuntimeSocketDirs {
		if cleaned == dir || strings.HasPrefix(cleaned, dir+"/") {
			return true
		}
	}

	return false
}

// isURLScheme reports a URL scheme as RFC 3986 spells it: a letter followed
// by letters, digits, '+', '-' or '.'. It keeps a "://" inside a socket path
// from being read as the end of a scheme.
func isURLScheme(scheme string) bool {
	if scheme == "" || scheme[0] < 'a' || scheme[0] > 'z' {
		return false
	}

	for _, c := range scheme {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '-', c == '.':
		default:
			return false
		}
	}

	return true
}
