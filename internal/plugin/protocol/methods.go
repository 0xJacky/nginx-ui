package protocol

// Lifecycle methods (host -> plugin).
const (
	MethodInitialize  = "plugin.initialize"  // request
	MethodInitialized = "plugin.initialized" // notification
	MethodConfigure   = "plugin.configure"   // request
	// MethodSettingsTest asks a plugin whose manifest declares
	// settings_schema.test to test candidate settings without applying them.
	MethodSettingsTest = "plugin.settings.test" // request
	MethodPing         = "plugin.ping"          // request
	MethodShutdown     = "plugin.shutdown"      // request
	MethodExit         = "plugin.exit"          // notification
)

// Capability dns01 methods (host -> plugin).
const (
	MethodDNS01Present  = "dns01.present"
	MethodDNS01Cleanup  = "dns01.cleanup"
	MethodDNS01Options  = "dns01.options"
	MethodDNS01Check    = "dns01.check"
	MethodDNS01Validate = "dns01.validate"
)

// Capability dns.records methods (host -> plugin).
const (
	MethodDNSRecordsList   = "dns.records.list"
	MethodDNSRecordsCreate = "dns.records.create"
	MethodDNSRecordsUpdate = "dns.records.update"
	MethodDNSRecordsDelete = "dns.records.delete"
)

// Capability http methods (host -> plugin).
const (
	MethodHTTPHandle = "http.handle"
)

// Capability notify methods (host -> plugin).
const (
	MethodNotifySend     = "notify.send"
	MethodNotifyValidate = "notify.validate"
)

// Capability probe methods (host -> plugin).
const (
	MethodProbeCheck = "probe.check"
)

// Capability mcp methods (host -> plugin).
const (
	MethodMCPCall = "mcp.call"
)

// Capability storage methods (host -> plugin).
const (
	MethodStorageValidate = "storage.validate"
	MethodStoragePut      = "storage.put"
	MethodStorageGet      = "storage.get"
	MethodStorageList     = "storage.list"
	MethodStorageDelete   = "storage.delete"
)

// Capability cert.deploy methods (host -> plugin).
const (
	MethodDeployValidate = "deploy.validate"
	MethodDeployPush     = "deploy.push"
)

// Capability security.blocklist methods (host -> plugin).
const (
	MethodBlocklistFetch = "blocklist.fetch"
)

// Capability upstream.discovery methods (host -> plugin).
const (
	MethodDiscoveryResolve = "discovery.resolve"
)

// Capability log.sink methods (host -> plugin). log.push is a client stream
// on the gRPC transport only: it has no JSON-RPC form and stdio answers
// -32601 for it.
const (
	MethodLogPush = "log.push"
)

// Event and cron delivery (host -> plugin).
const (
	MethodEventsOn = "events.on" // notification
)

// Host API methods (plugin -> host).
const (
	MethodHostLog                = "host.log"
	MethodHostKVGet              = "host.kv.get"
	MethodHostKVSet              = "host.kv.set"
	MethodHostKVDelete           = "host.kv.delete"
	MethodHostKVList             = "host.kv.list"
	MethodHostSettingsGet        = "host.settings.get"
	MethodHostI18nLocale         = "host.i18n.locale"
	MethodHostCredentialsGet     = "host.credentials.get"
	MethodHostCronRegister       = "host.cron.register"
	MethodHostCronUnregister     = "host.cron.unregister"
	MethodHostNotify             = "host.notify"
	MethodHostMetricsSnapshot    = "host.metrics.snapshot"
	MethodHostLogsList           = "host.logs.list"
	MethodHostActivitySet        = "host.activity.set"
	MethodHostNginxSnippetPut    = "host.nginx.snippet.put"
	MethodHostNginxSnippetDelete = "host.nginx.snippet.delete"
	MethodHostNginxSnippetList   = "host.nginx.snippet.list"
	MethodHostNginxConfigList    = "host.nginx.config.list"
	MethodHostNginxConfigGet     = "host.nginx.config.get"
	MethodHostSitesList          = "host.sites.list"
	MethodHostCertsList          = "host.certs.list"
)

// Capability names a plugin may declare in its manifest.
const (
	CapabilityDNS01      = "dns01"
	CapabilityDNSRecords = "dns.records"
	CapabilityHTTP       = "http"
	CapabilityNotify     = "notify"
	CapabilityProbe      = "probe"
	CapabilityMCP        = "mcp"
	// CapabilityStorage keeps host files in the backends of the manifest.
	CapabilityStorage = "storage"
	// CapabilityCertDeploy pushes certificates to external targets.
	CapabilityCertDeploy = "cert.deploy"
	// CapabilitySecurityBlocklist fetches lists of addresses to deny.
	CapabilitySecurityBlocklist = "security.blocklist"
	// CapabilityUpstreamDiscovery resolves services into upstream servers.
	CapabilityUpstreamDiscovery = "upstream.discovery"
	// CapabilityLogSink receives the nginx access log lines as they are
	// written.
	CapabilityLogSink = "log.sink"
)

// Permission names a plugin may request in its manifest.
const (
	PermissionKV          = "kv"
	PermissionNetwork     = "network"
	PermissionCron        = "cron"
	PermissionNotify      = "notify"
	PermissionMetricsRead = "metrics.read"
	PermissionCoreAPI     = "core_api"
	// PermissionMCP lets the host publish the tools of the mcp capability.
	PermissionMCP = "mcp"
	// PermissionCertDeploy lets the host send certificates and their private
	// keys to the cert.deploy capability.
	PermissionCertDeploy = "cert.deploy"
	// PermissionLogRead lets the host stream the access log lines to the
	// log.sink capability.
	PermissionLogRead = "log.read"
	// PermissionLogFiles lets a plugin list the nginx log files with
	// host.logs.list, read them itself and receive log.paths_changed.
	PermissionLogFiles = "log.files"
	// PermissionNginxSnippet lets a plugin write nginx configuration snippets
	// that the host tests and reloads, with host.nginx.snippet.*.
	PermissionNginxSnippet = "nginx.snippet"
	// PermissionNginxConfigRead lets a plugin read the nginx configuration
	// files with host.nginx.config.*.
	PermissionNginxConfigRead = "nginx.config.read"
	// PermissionSitesRead lets a plugin list the sites with host.sites.list.
	PermissionSitesRead = "sites.read"
	// PermissionCertsRead lets a plugin list the certificates, without their
	// private keys, with host.certs.list.
	PermissionCertsRead = "certs.read"
	// PermissionCredentialsReadPrefix is followed by the credential kind, e.g. "credentials.read:dns".
	PermissionCredentialsReadPrefix = "credentials.read:"
)

// Transport names a plugin may advertise in InitializeResult.Transports.
const (
	TransportStdio = "stdio"
	TransportGRPC  = "grpc"
)

// Lifecycle values for Manifest.Server.Lifecycle.
const (
	LifecycleResident = "resident"
	LifecycleOnDemand = "on_demand"
)
