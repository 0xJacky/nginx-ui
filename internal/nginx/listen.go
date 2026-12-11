package nginx

import (
	"net"
	"strings"

	"github.com/0xJacky/Nginx-UI/settings"
)

// ListenParams returns the params of the listen directives a generated server
// uses for port: the IPv4 one first, then the IPv6 one. extra is appended to
// both, e.g. ListenParams("443", "ssl").
//
// The addresses come from the ListenIPv4 and ListenIPv6 settings. An empty
// setting binds every address of its family, which keeps the historical
// output: "80" and "[::]:80". A specific address lets nginx share a port with
// another service that holds the same port on a different address of the host.
func ListenParams(port string, extra ...string) []string {
	ipv4 := port
	if address := settings.NginxSettings.GetListenIPv4(); address != "" {
		ipv4 = net.JoinHostPort(address, port)
	}

	ipv6Address := settings.NginxSettings.GetListenIPv6()
	if ipv6Address == "" {
		ipv6Address = "::"
	}
	ipv6 := net.JoinHostPort(ipv6Address, port)

	suffix := ""
	if len(extra) > 0 {
		suffix = " " + strings.Join(extra, " ")
	}
	return []string{ipv4 + suffix, ipv6 + suffix}
}

// ListenDirectives returns the listen directives of ListenParams.
func ListenDirectives(port string, extra ...string) []*NgxDirective {
	params := ListenParams(port, extra...)
	directives := make([]*NgxDirective, 0, len(params))
	for _, p := range params {
		directives = append(directives, &NgxDirective{Directive: "listen", Params: p})
	}
	return directives
}
