package nginx

import (
	"errors"
	"net"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setListenAddresses(t *testing.T, ipv4, ipv6 string) {
	t.Helper()
	originalIPv4 := settings.NginxSettings.ListenIPv4
	originalIPv6 := settings.NginxSettings.ListenIPv6
	settings.NginxSettings.ListenIPv4 = ipv4
	settings.NginxSettings.ListenIPv6 = ipv6
	t.Cleanup(func() {
		settings.NginxSettings.ListenIPv4 = originalIPv4
		settings.NginxSettings.ListenIPv6 = originalIPv6
	})
}

func TestListenParams(t *testing.T) {
	tests := []struct {
		name  string
		ipv4  string
		ipv6  string
		port  string
		extra []string
		want  []string
	}{
		{name: "unset http", port: "80", want: []string{"80", "[::]:80"}},
		{name: "unset https", port: "443", extra: []string{"ssl"}, want: []string{"443 ssl", "[::]:443 ssl"}},
		{
			name: "ipv4 only", ipv4: "203.0.113.10", port: "443", extra: []string{"ssl"},
			want: []string{"203.0.113.10:443 ssl", "[::]:443 ssl"},
		},
		{
			name: "ipv6 only", ipv6: "2001:db8::1", port: "80",
			want: []string{"80", "[2001:db8::1]:80"},
		},
		{
			name: "both with several params", ipv4: "203.0.113.10", ipv6: "2001:db8::1", port: "443", extra: []string{"ssl", "http2"},
			want: []string{"203.0.113.10:443 ssl http2", "[2001:db8::1]:443 ssl http2"},
		},
		{
			name: "invalid values fall back to all interfaces", ipv4: "203.0.113.10; return 200", ipv6: "203.0.113.10", port: "80",
			want: []string{"80", "[::]:80"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setListenAddresses(t, tt.ipv4, tt.ipv6)
			assert.Equal(t, tt.want, ListenParams(tt.port, tt.extra...))

			directives := ListenDirectives(tt.port, tt.extra...)
			require.Len(t, directives, len(tt.want))
			for i, directive := range directives {
				assert.Equal(t, "listen", directive.Directive)
				assert.Equal(t, tt.want[i], directive.Params)
			}
		})
	}
}

// A generated server must parse back with the address in place.
func TestListenDirectivesBuildConfig(t *testing.T) {
	setListenAddresses(t, "203.0.113.10", "2001:db8::1")

	server := NewNgxServer()
	server.Directives = append(ListenDirectives("443", "ssl"), &NgxDirective{Directive: "server_name", Params: "example.com"})
	content, err := (&NgxConfig{Servers: []*NgxServer{server}}).BuildConfig()
	require.NoError(t, err)
	assert.Contains(t, content, "listen 203.0.113.10:443 ssl;")
	assert.Contains(t, content, "listen [2001:db8::1]:443 ssl;")

	parsed, err := ParseNgxConfigByContent(content)
	require.NoError(t, err)
	require.Len(t, parsed.Servers, 1)
	assert.Equal(t, "203.0.113.10:443 ssl", parsed.Servers[0].Directives[0].Params)
}

func stubListenCandidates(t *testing.T, addrs []interfaceAddresses, err error, container bool) {
	t.Helper()
	originalAddrs := interfaceAddrs
	originalContainer := inContainer
	originalHostMode := settings.NginxSettings.HostMode
	originalContainerName := settings.NginxSettings.ContainerName
	interfaceAddrs = func() ([]interfaceAddresses, error) { return addrs, err }
	inContainer = func() bool { return container }
	settings.NginxSettings.HostMode = ""
	settings.NginxSettings.ContainerName = ""
	t.Cleanup(func() {
		interfaceAddrs = originalAddrs
		inContainer = originalContainer
		settings.NginxSettings.HostMode = originalHostMode
		settings.NginxSettings.ContainerName = originalContainerName
	})
}

func ipNet(s string) *net.IPNet {
	ip, network, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	network.IP = ip
	return network
}

func TestGetListenCandidates(t *testing.T) {
	stubListenCandidates(t, []interfaceAddresses{
		{name: "lo", addrs: []net.Addr{ipNet("127.0.0.1/8"), ipNet("::1/128")}},
		{name: "eth0", addrs: []net.Addr{
			ipNet("203.0.113.10/24"),
			ipNet("198.51.100.20/24"),
			ipNet("fe80::1/64"),
			ipNet("2001:db8::10/64"),
			ipNet("ff02::1/128"),
		}},
		{name: "eth1", addrs: []net.Addr{ipNet("10.0.0.2/24"), &net.IPAddr{IP: net.ParseIP("2001:db8::20")}}},
		// The address of eth0 again: it is offered once, with eth0.
		{name: "dummy0", addrs: []net.Addr{ipNet("172.17.0.1/16"), ipNet("203.0.113.10/32")}},
	}, nil, true)

	candidates, err := GetListenCandidates()
	require.NoError(t, err)
	assert.True(t, candidates.Detected)
	assert.True(t, candidates.InContainer)
	assert.Equal(t, []ListenCandidate{
		{Address: "172.17.0.1", Interface: "dummy0", Family: ListenFamilyIPv4},
		{Address: "198.51.100.20", Interface: "eth0", Family: ListenFamilyIPv4},
		{Address: "203.0.113.10", Interface: "eth0", Family: ListenFamilyIPv4},
		{Address: "10.0.0.2", Interface: "eth1", Family: ListenFamilyIPv4},
		{Address: "2001:db8::10", Interface: "eth0", Family: ListenFamilyIPv6},
		{Address: "2001:db8::20", Interface: "eth1", Family: ListenFamilyIPv6},
	}, candidates.Addresses)
}

func TestGetListenCandidatesRemoteNginx(t *testing.T) {
	stubListenCandidates(t, []interfaceAddresses{{name: "eth0", addrs: []net.Addr{ipNet("203.0.113.10/24")}}}, nil, true)

	for _, configure := range []func(){
		func() { settings.NginxSettings.HostMode = settings.HostModeSSH },
		func() { settings.NginxSettings.ContainerName = "nginx" },
	} {
		settings.NginxSettings.HostMode = ""
		settings.NginxSettings.ContainerName = ""
		configure()

		candidates, err := GetListenCandidates()
		require.NoError(t, err)
		assert.False(t, candidates.Detected)
		assert.Empty(t, candidates.Addresses)
		assert.NotNil(t, candidates.Addresses, "the list is encoded as [] rather than null")
	}
}

func TestGetListenCandidatesError(t *testing.T) {
	stubListenCandidates(t, nil, errors.New("no interfaces"), false)

	_, err := GetListenCandidates()
	assert.Error(t, err)
}
