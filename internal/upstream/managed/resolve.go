package managed

import (
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy"
)

// resolveSince is the first nginx version whose open source build looks up
// upstream servers while it runs.
const resolveSince = "1.27.3"

// reResolverToken matches an address or an option such as valid=10s of the
// resolver directive.
var reResolverToken = regexp.MustCompile(`^[A-Za-z0-9_.:\[\]=-]+$`)

// supportsResolve reports whether the target nginx looks up upstream servers
// while it runs. Unknown versions count as supported, like in supportsSticky.
var supportsResolve = func() bool {
	supported := func() bool {
		atLeast, ok := nginx.CoreVersionAtLeast(1, 27, 3)
		return !ok || atLeast || nginx.IsPlus()
	}
	return supported() || nginx.RefreshVersion() && supported()
}

// SupportsResolve reports whether the target nginx looks up upstream servers
// while it runs, as far as its version tells.
func SupportsResolve() bool { return supportsResolve() }

// hasDomain reports whether nginx has to look the address of the server up.
func (s Server) hasDomain() bool {
	if s.Address == "" || strings.HasPrefix(s.Address, "unix:") || strings.HasPrefix(s.Address, "[") {
		return false
	}
	host, _, _ := strings.Cut(s.Address, ":")
	return net.ParseIP(host) == nil
}

func (u *Upstream) normalizeResolve() {
	u.Resolver = strings.Join(strings.Fields(u.Resolver), " ")
	if !u.Resolve {
		u.Resolver = ""
		return
	}
	// The addresses that were found are kept in the zone. One the additional
	// directives join does as well.
	if !u.Zone && !HasZoneDirective(u.ExtraDirectives) {
		u.Zone = true
	}
	for i := range u.Servers {
		u.Servers[i].dropResolveParam()
	}
}

// dropResolveParam removes resolve from the free parameters and reports whether
// it was there.
func (s *Server) dropResolveParam() bool {
	params := strings.Fields(s.Params)
	kept := slices.DeleteFunc(slices.Clone(params), func(param string) bool { return param == "resolve" })
	s.Params = strings.Join(kept, " ")
	return len(kept) != len(params)
}

func (u *Upstream) validateResolve() error {
	if !u.Resolve {
		return nil
	}
	tokens := strings.Fields(u.Resolver)
	hasAddress := false
	for _, token := range tokens {
		if !reResolverToken.MatchString(token) {
			return cosy.WrapErrorWithParams(ErrInvalidResolver, u.Resolver)
		}
		hasAddress = hasAddress || !strings.Contains(token, "=")
	}
	if !hasAddress {
		return ErrResolverRequired
	}
	return nil
}

// liftResolve moves a resolver directive and the resolve parameters into the
// form. The form has one switch for the group, so a group that looks up only
// some of its domains is kept as it is written.
func (u *Upstream) liftResolve(resolver string) (lifted bool) {
	domains := 0
	for _, s := range u.Servers {
		if !s.hasDomain() {
			if slices.Contains(strings.Fields(s.Params), "resolve") {
				return false
			}
			continue
		}
		domains++
		if !slices.Contains(strings.Fields(s.Params), "resolve") {
			return false
		}
	}
	if domains == 0 {
		return false
	}
	u.Resolve, u.Resolver = true, resolver
	if u.validateResolve() != nil {
		u.Resolve, u.Resolver = false, ""
		return false
	}
	for i := range u.Servers {
		u.Servers[i].dropResolveParam()
	}
	return true
}

// SystemResolver returns the DNS servers of the machine or container nginx runs
// on, in the form the resolver directive takes. In a Docker network this is the
// server that knows the container names. It is empty when they are not known, so
// that the user fills them in: the file cannot be read, or it belongs to the
// machine of nginx-ui rather than to that of nginx. The target is not asked with
// a command then, because every request for the list of upstreams calls this.
func SystemResolver() string {
	if !nginx.TargetFilesystemMatchesNginx() {
		return ""
	}
	content, err := nginx.ReadFile("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	return parseNameservers(string(content))
}

func parseNameservers(content string) string {
	var servers []string
	for line := range strings.Lines(content) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		// nginx does not take the zone of a link-local address.
		ip := net.ParseIP(fields[1])
		switch {
		case ip == nil:
		case ip.To4() == nil:
			servers = append(servers, "["+fields[1]+"]")
		default:
			servers = append(servers, fields[1])
		}
	}
	return strings.Join(servers, " ")
}
