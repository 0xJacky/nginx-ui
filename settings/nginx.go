package settings

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	ControlModeLocal             = "local"
	ControlModeExternalContainer = "external_container"
	ControlModeHostViaSSH        = "host_via_ssh"

	HostModeSSH           = "ssh"
	HostAccessModeMounted = "mounted"
	HostAccessModeSFTP    = "sftp"

	HostServiceManagerSystemd = "systemd"
	HostServiceManagerLaunchd = "launchd"
	HostKeySourceGenerated    = "generated"
	HostKeySourceExisting     = "existing"
	HostKeySourceProvided     = "provided"

	DefaultHostPrivateKeyPath = "/etc/nginx-ui/host_key"
	DefaultHostKnownHostsPath = "/etc/nginx-ui/known_hosts"

	// Default nginx binaries on an SSH host, per service manager. The setup
	// wizard verifies against these, so runtime control must resolve to the
	// same paths when SbinPath is left empty.
	DefaultHostSbinPathSystemd = "/usr/sbin/nginx"
	DefaultHostSbinPathLaunchd = "/opt/homebrew/opt/nginx/bin/nginx"

	// Default systemd control paths on an SSH host, used whenever the
	// corresponding setting is left empty.
	DefaultHostSystemctlPath   = "/bin/systemctl"
	DefaultHostSystemdUnitName = "nginx.service"
)

const DefaultMaintenanceDir = "/etc/nginx/maintenance"

type Nginx struct {
	AccessLogPath       string   `json:"access_log_path" protected:"true"`
	ErrorLogPath        string   `json:"error_log_path" protected:"true"`
	LogDirWhiteList     []string `json:"log_dir_white_list" protected:"true"`
	ConfigDir           string   `json:"config_dir" protected:"true"`
	ConfigPath          string   `json:"config_path" protected:"true"`
	PIDPath             string   `json:"pid_path" protected:"true"`
	SbinPath            string   `json:"sbin_path" protected:"true"`
	TestConfigCmd       string   `json:"test_config_cmd" protected:"true"`
	ReloadCmd           string   `json:"reload_cmd" protected:"true"`
	RestartCmd          string   `json:"restart_cmd" protected:"true"`
	StubStatusPort      uint     `json:"stub_status_port" binding:"omitempty,min=1,max=65535"`
	ContainerName       string   `json:"container_name" protected:"true"`
	MaintenanceDir      string   `json:"maintenance_dir" protected:"true"`
	MaintenanceTemplate string   `json:"maintenance_template"`
	MaintenanceHost     string   `json:"maintenance_host" binding:"omitempty,maintenance_host"`
	MaintenanceBypassIP string   `json:"maintenance_bypass_ip"`

	// ListenIPv4 and ListenIPv6 are the addresses the listen directives of
	// generated servers bind to. Empty means every address of the family,
	// i.e. "listen 80;" and "listen [::]:80;".
	ListenIPv4 string `json:"listen_ipv4" env:"LISTEN_IPV4" binding:"omitempty,ipv4"`
	ListenIPv6 string `json:"listen_ipv6" env:"LISTEN_IPV6" binding:"omitempty,ipv6"`

	// Host SSH mode fields enable nginx-ui (running in Docker) to control
	// nginx installed natively on the same host via an SSH tunnel.
	HostMode            string `json:"host_mode" protected:"true"`
	HostAccessMode      string `json:"host_access_mode" protected:"true"`
	HostAddress         string `json:"host_address" protected:"true"`
	HostUser            string `json:"host_user" protected:"true"`
	HostKeySource       string `json:"host_key_source" protected:"true"`
	HostPrivateKeyPath  string `json:"host_private_key_path" protected:"true"`
	HostKnownHostsPath  string `json:"host_known_hosts_path" protected:"true"`
	HostSudoPrefix      string `json:"host_sudo_prefix" protected:"true"`
	HostServiceManager  string `json:"host_service_manager" protected:"true"`
	HostSystemdUnitName string `json:"host_systemd_unit_name" protected:"true"`
	HostSystemctlPath   string `json:"host_systemctl_path" protected:"true"`
	HostLaunchdService  string `json:"host_launchd_service" protected:"true"`
	HostLaunchctlPath   string `json:"host_launchctl_path" protected:"true"`
	HostConfigDir       string `json:"host_config_dir" protected:"true"`
	HostLogDir          string `json:"host_log_dir" protected:"true"`
}

var NginxSettings = &Nginx{}

func (n *Nginx) GetStubStatusPort() uint {
	if n.StubStatusPort == 0 {
		return 51820
	}
	return n.StubStatusPort
}

func (n *Nginx) GetMaintenanceDir() string {
	if n.MaintenanceDir == "" {
		return DefaultMaintenanceDir
	}
	return n.MaintenanceDir
}

// GetMaintenanceHost returns the upstream used by generated maintenance
// configurations. Invalid values fall back to defaultHost so persisted
// configuration can never inject arbitrary Nginx directives.
func (n *Nginx) GetMaintenanceHost(defaultHost string) string {
	if host, ok := NormalizeMaintenanceHost(n.MaintenanceHost); ok && host != "" {
		return host
	}
	return defaultHost
}

// maintenanceHostNamePattern matches a DNS name or a container service name.
var maintenanceHostNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?$`)

// NormalizeMaintenanceHost returns raw as scheme://host[:port], "" for an
// empty value, and false when raw is not an http or https URL of a plain
// host. The host is an IP address without a zone or a name of letters,
// digits, dots, hyphens and underscores, and the result is built from the
// checked parts, so it holds nothing Nginx reads as syntax or as a variable.
func NormalizeMaintenanceHost(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}

	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Opaque != "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}

	host := parsed.Hostname()
	if net.ParseIP(host) == nil && !maintenanceHostNamePattern.MatchString(host) {
		return "", false
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}

	port := parsed.Port()
	if port == "" {
		return parsed.Scheme + "://" + host, true
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return "", false
	}
	return parsed.Scheme + "://" + host + ":" + port, true
}

func (n *Nginx) GetMaintenanceBypassIP() string {
	address := net.ParseIP(strings.TrimSpace(n.MaintenanceBypassIP))
	if address == nil {
		return ""
	}
	return address.String()
}

// GetListenIPv4 returns the configured IPv4 listen address, or "" to listen on
// every IPv4 address. An invalid value is ignored, so a persisted setting can
// never inject Nginx syntax into generated listen directives.
func (n *Nginx) GetListenIPv4() string {
	address := net.ParseIP(strings.TrimSpace(n.ListenIPv4))
	if address == nil || address.To4() == nil {
		return ""
	}
	return address.To4().String()
}

// GetListenIPv6 returns the configured IPv6 listen address, or "" to listen on
// every IPv6 address. IPv4 and IPv4-mapped addresses are ignored.
func (n *Nginx) GetListenIPv6() string {
	address := net.ParseIP(strings.TrimSpace(n.ListenIPv6))
	if address == nil || address.To4() != nil {
		return ""
	}
	return address.String()
}

func (n *Nginx) GetHostKnownHostsPath() string {
	if n.HostKnownHostsPath == "" {
		return DefaultHostKnownHostsPath
	}
	return n.HostKnownHostsPath
}

func (n *Nginx) GetHostPrivateKeyPath() string {
	if n.HostPrivateKeyPath == "" {
		return DefaultHostPrivateKeyPath
	}
	return n.HostPrivateKeyPath
}

// NormalizeHostKeySource fills an empty key source from the private key path:
// the managed default path means a generated key, anything else an existing
// one. A non-empty value is returned unchanged, even when it is unknown, so a
// validator downstream can still reject it. This is the single rule shared by
// the persisted settings and the settings API payload.
func NormalizeHostKeySource(source, privateKeyPath string) string {
	if source != "" {
		return source
	}
	if privateKeyPath == DefaultHostPrivateKeyPath {
		return HostKeySourceGenerated
	}
	return HostKeySourceExisting
}

// GetHostKeySource returns the configured key source. Unlike the API payload,
// a persisted setting is never validated again, so an unknown value is
// coerced through the same fallback as an empty one.
func (n *Nginx) GetHostKeySource() string {
	if n.HostKeySource == HostKeySourceGenerated ||
		n.HostKeySource == HostKeySourceExisting ||
		n.HostKeySource == HostKeySourceProvided {
		return n.HostKeySource
	}
	return NormalizeHostKeySource("", n.GetHostPrivateKeyPath())
}

func (n *Nginx) GetHostServiceManager() string {
	if n.HostServiceManager == HostServiceManagerLaunchd {
		return HostServiceManagerLaunchd
	}
	return HostServiceManagerSystemd
}

// GetHostSbinPath returns the nginx binary to run on the SSH host: the
// configured SbinPath, or the service manager's default when it is empty.
// A container-local lookup would name a binary the host may not have and
// would never match the sudo whitelist.
func (n *Nginx) GetHostSbinPath() string {
	if n.SbinPath != "" {
		return n.SbinPath
	}
	if n.GetHostServiceManager() == HostServiceManagerLaunchd {
		return DefaultHostSbinPathLaunchd
	}
	return DefaultHostSbinPathSystemd
}

func (n *Nginx) UsesSFTP() bool {
	return n.ControlMode() == ControlModeHostViaSSH && n.HostAccessMode == HostAccessModeSFTP
}

func (n *Nginx) GetHostSudoPrefix() string {
	if n.GetHostServiceManager() == HostServiceManagerLaunchd {
		return ""
	}
	if n.HostSudoPrefix == "" {
		return "sudo -n"
	}
	return n.HostSudoPrefix
}

// GetHostSystemctlPath returns the systemctl binary to run on the SSH host.
func (n *Nginx) GetHostSystemctlPath() string {
	if n.HostSystemctlPath == "" {
		return DefaultHostSystemctlPath
	}
	return n.HostSystemctlPath
}

// GetHostSystemdUnitName returns the systemd unit that manages nginx on the
// SSH host.
func (n *Nginx) GetHostSystemdUnitName() string {
	if n.HostSystemdUnitName == "" {
		return DefaultHostSystemdUnitName
	}
	return n.HostSystemdUnitName
}

func (n *Nginx) GetHostLaunchdService() string {
	if n.HostLaunchdService == "" {
		return "homebrew.mxcl.nginx"
	}
	return n.HostLaunchdService
}

func (n *Nginx) GetHostLaunchctlPath() string {
	if n.HostLaunchctlPath == "" {
		return "/bin/launchctl"
	}
	return n.HostLaunchctlPath
}

// RunningInAnotherContainer reports whether nginx-ui should control nginx
// in a separate Docker container via the docker.sock channel.
// This stays semantically narrow: SSH mode does NOT count.
func (n *Nginx) RunningInAnotherContainer() bool {
	return n.ControlMode() == ControlModeExternalContainer
}

// ControlMode resolves which nginx control channel to use.
// Priority: host_via_ssh > external_container > local.
func (n *Nginx) ControlMode() string {
	if n.HostMode == HostModeSSH {
		return ControlModeHostViaSSH
	}
	if n.ContainerName != "" {
		return ControlModeExternalContainer
	}
	return ControlModeLocal
}
