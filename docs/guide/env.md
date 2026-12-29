# Environment Variables

Applicable for version v2.0.0-beta.37 and above.

Every key of `app.ini` in the tables below can also be set with an environment variable. The name is
`NGINX_UI_`, the section and the key in capitals with underscores.

- Nginx UI reads the variables on every start, and they override `app.ini`. A variable with an empty value is ignored.
- Separate the entries of a list with commas, for example `NGINX_UI_AUTH_IP_WHITE_LIST=192.0.2.10,198.51.100.0/24`.
- Boolean settings take `true` or `false`.
- The section `[database]` uses the prefix `NGINX_UI_DB_`.
- While a variable is set, a change of the same setting in the web interface lasts only until the next restart.

## App

Reference: [App](./config-app).

| Configuration Setting | Environment Variable |
|---|---|
| PageSize | `NGINX_UI_APP_PAGE_SIZE` |
| MaxPageSize | `NGINX_UI_APP_MAX_PAGE_SIZE` |
| JwtSecret | `NGINX_UI_APP_JWT_SECRET` |

## Server

Reference: [Server](./config-server).

| Configuration Setting | Environment Variable |
|---|---|
| Host | `NGINX_UI_SERVER_HOST` |
| Port | `NGINX_UI_SERVER_PORT` |
| RunMode | `NGINX_UI_SERVER_RUN_MODE` |
| EnableHTTPS | `NGINX_UI_SERVER_ENABLE_HTTPS` |
| SSLCert | `NGINX_UI_SERVER_SSL_CERT` |
| SSLKey | `NGINX_UI_SERVER_SSL_KEY` |
| EnableH2 | `NGINX_UI_SERVER_ENABLE_H2` |
| EnableH3 | `NGINX_UI_SERVER_ENABLE_H3` |
| PayloadMaxBytes | `NGINX_UI_SERVER_PAYLOAD_MAX_BYTES` |
| DisablePayloadTrim | `NGINX_UI_SERVER_DISABLE_PAYLOAD_TRIM` |
| ShutdownTimeoutSeconds | `NGINX_UI_SERVER_SHUTDOWN_TIMEOUT_SECONDS` |
| TrustedProxies | `NGINX_UI_SERVER_TRUSTED_PROXIES` |
| ReadHeaderTimeoutSeconds | `NGINX_UI_SERVER_READ_HEADER_TIMEOUT_SECONDS` |
| IdleTimeoutSeconds | `NGINX_UI_SERVER_IDLE_TIMEOUT_SECONDS` |
| ReadTimeoutSeconds | `NGINX_UI_SERVER_READ_TIMEOUT_SECONDS` |
| WriteTimeoutSeconds | `NGINX_UI_SERVER_WRITE_TIMEOUT_SECONDS` |

## Listener

Reference: [Listener](./config-server#unix-domain-socket).

| Configuration Setting | Environment Variable |
|---|---|
| UnixSocket | `NGINX_UI_LISTENER_UNIX_SOCKET` |
| SocketMode | `NGINX_UI_LISTENER_SOCKET_MODE` |

## Database

Reference: [Database](./config-database).

| Configuration Setting | Environment Variable |
|---|---|
| Name | `NGINX_UI_DB_NAME` |

## Analytic

Reference: [Analytic](./config-analytic).

| Configuration Setting | Environment Variable |
|---|---|
| HistoryDays | `NGINX_UI_ANALYTIC_HISTORY_DAYS` |
| NetworkInterfaces | `NGINX_UI_ANALYTIC_NETWORK_INTERFACES` |

## Auth

Reference: [Auth](./config-auth).

| Configuration Setting | Environment Variable |
|---|---|
| IPWhiteList | `NGINX_UI_AUTH_IP_WHITE_LIST` |
| TrustedProxies | `NGINX_UI_AUTH_TRUSTED_PROXIES` |
| BanThresholdMinutes | `NGINX_UI_AUTH_BAN_THRESHOLD_MINUTES` |
| MaxAttempts | `NGINX_UI_AUTH_MAX_ATTEMPTS` |
| SecureSessionTimeoutMinutes | `NGINX_UI_AUTH_SECURE_SESSION_TIMEOUT_MINUTES` |
| MFARequired | `NGINX_UI_AUTH_MFA_REQUIRED` |
| MFARequiredForSSO | `NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO` |

New installations require MFA for all users. Set `NGINX_UI_AUTH_MFA_REQUIRED=false`
before the first start to opt out. Like every variable here, it is read on every start and
overrides `app.ini`, so remove it later if you want to manage the policy in Preference.
See [MFA policy and recovery](./mfa#new-installations).

## Backup

Reference: [Backup](./config-backup).

| Configuration Setting | Environment Variable |
|---|---|
| GrantedAccessPath | `NGINX_UI_BACKUP_GRANTED_ACCESS_PATH` |

## Casdoor

Reference: [Casdoor](./config-casdoor).

| Configuration Setting | Environment Variable |
|---|---|
| Endpoint | `NGINX_UI_CASDOOR_ENDPOINT` |
| ExternalUrl | `NGINX_UI_CASDOOR_EXTERNAL_URL` |
| ClientId | `NGINX_UI_CASDOOR_CLIENT_ID` |
| ClientSecret | `NGINX_UI_CASDOOR_CLIENT_SECRET` |
| CertificatePath | `NGINX_UI_CASDOOR_CERTIFICATE_PATH` |
| Organization | `NGINX_UI_CASDOOR_ORGANIZATION` |
| Application | `NGINX_UI_CASDOOR_APPLICATION` |
| RedirectUri | `NGINX_UI_CASDOOR_REDIRECT_URI` |

## Oidc

Reference: [Oidc](./config-oidc).

| Configuration Setting | Environment Variable |
|---|---|
| Endpoint | `NGINX_UI_OIDC_ENDPOINT` |
| ClientId | `NGINX_UI_OIDC_CLIENT_ID` |
| ClientSecret | `NGINX_UI_OIDC_CLIENT_SECRET` |
| RedirectUri | `NGINX_UI_OIDC_REDIRECT_URI` |
| Scopes | `NGINX_UI_OIDC_SCOPES` |
| Identifier | `NGINX_UI_OIDC_IDENTIFIER` |
| TrustUnverifiedEmail | `NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL` |
| AutoCreateUser | `NGINX_UI_OIDC_AUTO_CREATE_USER` |
| GroupsClaim | `NGINX_UI_OIDC_GROUPS_CLAIM` |
| AllowedGroups | `NGINX_UI_OIDC_ALLOWED_GROUPS` |
| AdminGroups | `NGINX_UI_OIDC_ADMIN_GROUPS` |

Separate several groups in `NGINX_UI_OIDC_ALLOWED_GROUPS` and
`NGINX_UI_OIDC_ADMIN_GROUPS` with commas. A group whose
name contains a comma can only be set in `app.ini`, see
[AllowedGroups](./config-oidc#allowedgroups).

## Cert

Reference: [Cert](./config-cert).

| Configuration Setting | Environment Variable |
|---|---|
| Email | `NGINX_UI_CERT_EMAIL` |
| CADir | `NGINX_UI_CERT_CA_DIR` |
| RenewalInterval | `NGINX_UI_CERT_RENEWAL_INTERVAL` |
| RenewAfterIssuanceDays | `NGINX_UI_CERT_RENEW_AFTER_ISSUANCE_DAYS` |
| RecursiveNameservers | `NGINX_UI_CERT_RECURSIVE_NAMESERVERS` |
| HTTPChallengePort | `NGINX_UI_CERT_HTTP_CHALLENGE_PORT` |

## Cluster

Reference: [Cluster](./config-cluster).

| Configuration Setting | Environment Variable |
|---|---|
| Node | `NGINX_UI_CLUSTER_NODE` |

## Crypto

Reference: [Crypto](./config-crypto).

| Configuration Setting | Environment Variable |
|---|---|
| Secret | `NGINX_UI_CRYPTO_SECRET` |

## Http

Reference: [Http](./config-http).

| Configuration Setting | Environment Variable |
|---|---|
| GithubProxy | `NGINX_UI_HTTP_GITHUB_PROXY` |
| HTTPProxy | `NGINX_UI_HTTP_HTTP_PROXY` |
| InsecureSkipVerify | `NGINX_UI_HTTP_INSECURE_SKIP_VERIFY` |
| WebSocketTrustedOrigins | `NGINX_UI_HTTP_WEBSOCKET_TRUSTED_ORIGINS` |

## Ingress

Reference: [Ingress](./config-ingress).

| Configuration Setting | Environment Variable |
|---|---|
| AllowedBackends | `NGINX_UI_INGRESS_ALLOWED_BACKENDS` |
| ReconcileIntervalMinutes | `NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES` |

## Inspect

Reference: [Inspect](./config-inspect).

| Configuration Setting | Environment Variable |
|---|---|
| Enabled | `NGINX_UI_INSPECT_ENABLED` |
| ListenAddress | `NGINX_UI_INSPECT_LISTEN_ADDRESS` |
| DatabasePath | `NGINX_UI_INSPECT_DATABASE_PATH` |
| RetentionHours | `NGINX_UI_INSPECT_RETENTION_HOURS` |
| FindingRetentionDays | `NGINX_UI_INSPECT_FINDING_RETENTION_DAYS` |
| MaxDatabaseMB | `NGINX_UI_INSPECT_MAX_DATABASE_MB` |
| MaxEventsPerSecond | `NGINX_UI_INSPECT_MAX_EVENTS_PER_SECOND` |
| CaptureHeaders | `NGINX_UI_INSPECT_CAPTURE_HEADERS` |
| CaptureRequestBody | `NGINX_UI_INSPECT_CAPTURE_REQUEST_BODY` |
| MaxBodyBytes | `NGINX_UI_INSPECT_MAX_BODY_BYTES` |
| CountryLookup | `NGINX_UI_INSPECT_COUNTRY_LOOKUP` |
| Mode | `NGINX_UI_INSPECT_MODE` |
| AutoBlockScore | `NGINX_UI_INSPECT_AUTO_BLOCK_SCORE` |
| AutoBlockMinutes | `NGINX_UI_INSPECT_AUTO_BLOCK_MINUTES` |

Separate several headers in `NGINX_UI_INSPECT_CAPTURE_HEADERS` with commas.

## Logrotate

Reference: [Logrotate](./config-logrotate).

| Configuration Setting | Environment Variable |
|---|---|
| Enabled | `NGINX_UI_LOGROTATE_ENABLED` |
| CMD | `NGINX_UI_LOGROTATE_CMD` |
| Interval | `NGINX_UI_LOGROTATE_INTERVAL` |

## Nginx

Reference: [Nginx](./config-nginx).

| Configuration Setting | Environment Variable |
|---|---|
| AccessLogPath | `NGINX_UI_NGINX_ACCESS_LOG_PATH` |
| ErrorLogPath | `NGINX_UI_NGINX_ERROR_LOG_PATH` |
| LogDirWhiteList | `NGINX_UI_NGINX_LOG_DIR_WHITE_LIST` |
| ConfigDir | `NGINX_UI_NGINX_CONFIG_DIR` |
| ConfigPath | `NGINX_UI_NGINX_CONFIG_PATH` |
| PIDPath | `NGINX_UI_NGINX_PID_PATH` |
| SbinPath | `NGINX_UI_NGINX_SBIN_PATH` |
| TestConfigCmd | `NGINX_UI_NGINX_TEST_CONFIG_CMD` |
| ReloadCmd | `NGINX_UI_NGINX_RELOAD_CMD` |
| RestartCmd | `NGINX_UI_NGINX_RESTART_CMD` |
| StubStatusPort | `NGINX_UI_NGINX_STUB_STATUS_PORT` |
| ContainerName | `NGINX_UI_NGINX_CONTAINER_NAME` |
| MaintenanceDir | `NGINX_UI_NGINX_MAINTENANCE_DIR` |
| MaintenanceTemplate | `NGINX_UI_NGINX_MAINTENANCE_TEMPLATE` |
| MaintenanceHost | `NGINX_UI_NGINX_MAINTENANCE_HOST` |
| MaintenanceBypassIP | `NGINX_UI_NGINX_MAINTENANCE_BYPASS_IP` |
| ListenIPv4 | `NGINX_UI_NGINX_LISTEN_IPV4` |
| ListenIPv6 | `NGINX_UI_NGINX_LISTEN_IPV6` |

The keys that control Nginx on the host over SSH are listed under [Host SSH Control](#host-ssh-control).

## Nginx Log

Reference: [Nginx Log](./config-nginx-log).

| Configuration Setting | Environment Variable |
|---|---|
| IndexingEnabled | `NGINX_UI_NGINX_LOG_INDEXING_ENABLED` |
| IndexPath | `NGINX_UI_NGINX_LOG_INDEX_PATH` |
| IncrementalIndexInterval | `NGINX_UI_NGINX_LOG_INCREMENTAL_INDEX_INTERVAL` |
| MaxConcurrentIndexTasks | `NGINX_UI_NGINX_LOG_MAX_CONCURRENT_INDEX_TASKS` |
| IndexCustomMMDB | `NGINX_UI_NGINX_LOG_INDEX_CUSTOM_MMDB` |
| GeoMapPath | `NGINX_UI_NGINX_LOG_GEO_MAP_PATH` |

## Node

Reference: [Node](./config-node).

| Configuration Setting | Environment Variable |
|---|---|
| Name | `NGINX_UI_NODE_NAME` |
| Secret | `NGINX_UI_NODE_SECRET` |
| InstanceID | `NGINX_UI_NODE_INSTANCE_ID` |
| SkipInstallation | `NGINX_UI_NODE_SKIP_INSTALLATION` |
| Demo | `NGINX_UI_NODE_DEMO` |
| UpgradeChannel | `NGINX_UI_NODE_UPGRADE_CHANNEL` |
| ICPNumber | `NGINX_UI_NODE_ICP_NUMBER` |
| PublicSecurityNumber | `NGINX_UI_NODE_PUBLIC_SECURITY_NUMBER` |

## OpenAI

Reference: [OpenAI](./config-openai).

| Configuration Setting | Environment Variable |
|---|---|
| Provider | `NGINX_UI_OPENAI_PROVIDER` |
| BaseUrl | `NGINX_UI_OPENAI_BASE_URL` |
| Token | `NGINX_UI_OPENAI_TOKEN` |
| Proxy | `NGINX_UI_OPENAI_PROXY` |
| Model | `NGINX_UI_OPENAI_MODEL` |
| APIType | `NGINX_UI_OPENAI_API_TYPE` |
| EnableCodeCompletion | `NGINX_UI_OPENAI_ENABLE_CODE_COMPLETION` |
| CodeCompletionModel | `NGINX_UI_OPENAI_CODE_COMPLETION_MODEL` |

## Plugin

Reference: [Plugin](./config-plugin).

| Configuration Setting | Environment Variable |
|---|---|
| Enabled | `NGINX_UI_PLUGIN_ENABLED` |
| Dir | `NGINX_UI_PLUGIN_DIR` |
| BundledDir | `NGINX_UI_PLUGIN_BUNDLED_DIR` |
| DefaultSyncPolicy | `NGINX_UI_PLUGIN_DEFAULT_SYNC_POLICY` |
| MarketplaceEnabled | `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED` |
| MarketplaceConsent | `NGINX_UI_PLUGIN_MARKETPLACE_CONSENT` |
| MarketplaceSources | `NGINX_UI_PLUGIN_MARKETPLACE_SOURCES` |
| TrustedPublicKeys | `NGINX_UI_PLUGIN_TRUSTED_PUBLIC_KEYS` |
| AllowCommunityPlugins | `NGINX_UI_PLUGIN_ALLOW_COMMUNITY_PLUGINS` |
| AllowUploads | `NGINX_UI_PLUGIN_ALLOW_UPLOADS` |
| AutoUpdate | `NGINX_UI_PLUGIN_AUTO_UPDATE` |
| AllowInsecureDownloadURL | `NGINX_UI_PLUGIN_ALLOW_INSECURE_DOWNLOAD_URL` |
| DeveloperMode | `NGINX_UI_PLUGIN_DEVELOPER_MODE` |
| MemoryLimitMB | `NGINX_UI_PLUGIN_MEMORY_LIMIT_MB` |
| CPUPercent | `NGINX_UI_PLUGIN_CPU_PERCENT` |
| CgroupRoot | `NGINX_UI_PLUGIN_CGROUP_ROOT` |

## Site Check

Reference: [Site Check](./config-sitecheck).

| Configuration Setting | Environment Variable |
|---|---|
| Enabled | `NGINX_UI_SITE_CHECK_ENABLED` |
| Concurrency | `NGINX_UI_SITE_CHECK_CONCURRENCY` |
| IntervalSeconds | `NGINX_UI_SITE_CHECK_INTERVAL_SECONDS` |

## Terminal

Reference: [Terminal](./config-terminal).

| Configuration Setting | Environment Variable |
|---|---|
| StartCmd | `NGINX_UI_TERMINAL_START_CMD` |

## Upstream Check

| Configuration Setting | Environment Variable |
|---|---|
| Enabled | `NGINX_UI_UPSTREAM_CHECK_ENABLED` |
| IntervalSeconds | `NGINX_UI_UPSTREAM_CHECK_INTERVAL_SECONDS` |

## Webauthn

Reference: [Webauthn](./config-webauthn).

| Configuration Setting | Environment Variable |
|---|---|
| RPDisplayName | `NGINX_UI_WEBAUTHN_RP_DISPLAY_NAME` |
| RPID | `NGINX_UI_WEBAUTHN_RPID` |
| RPOrigins | `NGINX_UI_WEBAUTHN_RP_ORIGINS` |

## Predefined User

In skip installation mode, you can set the following environment variables to create a predefined user:

- `NGINX_UI_PREDEFINED_USER_NAME`
- `NGINX_UI_PREDEFINED_USER_PASSWORD`

Turn on skip installation mode with `NGINX_UI_NODE_SKIP_INSTALLATION=true`. The user is only created while the initial
account has no password, so later changes of these variables have no effect.

When Nginx UI creates this user on the first start of a new installation (a
database nobody has used yet), it also turns on **Require MFA for all users**,
so the first sign-in enrolls a second factor. Set
`NGINX_UI_AUTH_MFA_REQUIRED=false` to opt out. Later starts, and existing
databases, leave the setting alone.

## Host SSH Control

::: info
These variables are used when Nginx UI controls a host-installed nginx service from a Docker container via SSH.
:::

| Variable | Description |
|---|---|
| `NGINX_UI_NGINX_HOST_MODE` | Set to `ssh` to enable host SSH control |
| `NGINX_UI_NGINX_HOST_ACCESS_MODE` | `sftp` or `mounted`. Required in SSH mode: whether the container reaches the host nginx files over SFTP or through bind mounts |
| `NGINX_UI_NGINX_HOST_KEY_SOURCE` | `generated`, `existing` or `provided`: where the SSH private key comes from. When empty, `generated` for the default key path and `existing` for any other |
| `NGINX_UI_NGINX_HOST_ADDRESS` | Remote `host:port`, e.g. `host.docker.internal:22` |
| `NGINX_UI_NGINX_HOST_USER` | SSH user on the host |
| `NGINX_UI_NGINX_HOST_PRIVATE_KEY_PATH` | Private key path inside the container. Default `/etc/nginx-ui/host_key` |
| `NGINX_UI_NGINX_HOST_KNOWN_HOSTS_PATH` | known_hosts allow-list path inside the container. Default `/etc/nginx-ui/known_hosts` |
| `NGINX_UI_NGINX_HOST_SUDO_PREFIX` | Default `sudo -n`. Not used with launchd |
| `NGINX_UI_NGINX_HOST_SERVICE_MANAGER` | `systemd` (default) or `launchd` |
| `NGINX_UI_NGINX_HOST_SYSTEMD_UNIT_NAME` | Default `nginx.service` |
| `NGINX_UI_NGINX_HOST_SYSTEMCTL_PATH` | Absolute path to systemctl on the host. Default `/bin/systemctl` |
| `NGINX_UI_NGINX_HOST_LAUNCHD_SERVICE` | launchd label. Default `homebrew.mxcl.nginx` |
| `NGINX_UI_NGINX_HOST_LAUNCHCTL_PATH` | Absolute path to launchctl. Default `/bin/launchctl` |
| `NGINX_UI_NGINX_HOST_CONFIG_DIR` | Host-side nginx config dir |
| `NGINX_UI_NGINX_HOST_LOG_DIR` | Host-side nginx log dir |
| `NGINX_UI_NGINX_SBIN_PATH` | Optional in SSH mode: the absolute path of the nginx binary on the host. When empty, Nginx UI resolves the service manager default (`/usr/sbin/nginx` for systemd, `/opt/homebrew/opt/nginx/bin/nginx` for launchd). The generated sudoers allow-list matches the resolved path exactly |
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | Set to `true` to disable the container's bundled nginx (required in SSH mode) |

## Docker image and command line

These variables have no key in `app.ini`.

| Variable | Description |
|---|---|
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | Official image. `true` keeps the bundled Nginx idle and skips the initialization of `/etc/nginx` |
| `NGINX_UI_PRESERVE_BUNDLED_CONF` | Official image. `true` stops the container from replacing an unchanged `conf.d/nginx-ui.conf` with the version of a newer image. See [Docker WebSocket fix](./docker-websocket-fix#opt-out) |
| `NGINX_UI_IGNORE_DOCKER_SOCKET` | Official image. `true` turns off the features that need `/var/run/docker.sock`, such as the upgrade from the web interface, and removes the Docker socket entry from Self Check |
| `TZ` | Official image. Time zone of the container, for example `Europe/Berlin` |
| `NGINX_UI_CTL_ENDPOINT` | Address of the instance `nginx-ui ctl` connects to. See [Command line interface](./cli) |
| `NGINX_UI_CTL_TOKEN` | Access token `nginx-ui ctl` uses |
