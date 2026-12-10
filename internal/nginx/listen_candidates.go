package nginx

import (
	"net"
	"sort"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/settings"
)

// ListenCandidate is an address of a local network interface that the
// ListenIPv4 or ListenIPv6 setting can be set to.
type ListenCandidate struct {
	Address   string `json:"address"`
	Interface string `json:"interface"`
	Family    string `json:"family"`
}

// ListenCandidates describes the addresses offered for the listen settings.
type ListenCandidates struct {
	// Detected reports whether Addresses can be trusted to be the addresses
	// of the machine nginx runs on. Nginx UI only sees its own interfaces, so
	// with nginx in another container or on an SSH host they belong to a
	// different machine and none are offered.
	Detected bool `json:"detected"`
	// InContainer reports that Nginx UI runs in a container, where the
	// interfaces are only the host's with host networking.
	InContainer bool              `json:"in_container"`
	Addresses   []ListenCandidate `json:"addresses"`
}

const (
	ListenFamilyIPv4 = "ipv4"
	ListenFamilyIPv6 = "ipv6"
)

type interfaceAddresses struct {
	name  string
	addrs []net.Addr
}

// interfaceAddrs lists the interfaces that are up and their addresses, in the
// order of the system. It is a variable so tests do not depend on the network
// of the machine running them.
var interfaceAddrs = func() ([]interfaceAddresses, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	result := make([]interfaceAddresses, 0, len(interfaces))
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		result = append(result, interfaceAddresses{name: iface.Name, addrs: addrs})
	}
	return result, nil
}

// inContainer is a variable for tests.
var inContainer = func() bool {
	return helper.IsOfficialDockerImage() || helper.FileExists("/.dockerenv")
}

// GetListenCandidates returns the unicast addresses of the local interfaces,
// IPv4 first. Loopback, link-local and multicast addresses are left out:
// a site bound to them is unreachable from other hosts.
func GetListenCandidates() (*ListenCandidates, error) {
	result := &ListenCandidates{
		InContainer: inContainer(),
		Addresses:   make([]ListenCandidate, 0),
	}
	if settings.NginxSettings.ControlMode() != settings.ControlModeLocal {
		return result, nil
	}

	interfaces, err := interfaceAddrs()
	if err != nil {
		return nil, err
	}
	result.Detected = true

	// An address assigned to several interfaces is offered once, with the
	// first of them.
	seen := make(map[string]struct{})
	for _, iface := range interfaces {
		for _, addr := range iface.addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || !ip.IsGlobalUnicast() {
				continue
			}
			candidate := ListenCandidate{Interface: iface.name, Family: ListenFamilyIPv6}
			if ip4 := ip.To4(); ip4 != nil {
				candidate.Address = ip4.String()
				candidate.Family = ListenFamilyIPv4
			} else {
				candidate.Address = ip.String()
			}
			if _, ok := seen[candidate.Address]; ok {
				continue
			}
			seen[candidate.Address] = struct{}{}
			result.Addresses = append(result.Addresses, candidate)
		}
	}

	sort.SliceStable(result.Addresses, func(i, j int) bool {
		a, b := result.Addresses[i], result.Addresses[j]
		if a.Family != b.Family {
			return a.Family == ListenFamilyIPv4
		}
		if a.Interface != b.Interface {
			return a.Interface < b.Interface
		}
		return a.Address < b.Address
	})
	return result, nil
}
