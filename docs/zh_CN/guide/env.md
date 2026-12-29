# 环境变量

适用于 v2.0.0-beta.37 及以上版本。

下表中 `app.ini` 的每个配置项都可以用环境变量设置。变量名由 `NGINX_UI_`、分区名和配置项名组成，全部大写并以下划线分隔。

- Nginx UI 每次启动时都会读取这些变量，并覆盖 `app.ini` 中的值。值为空的变量会被忽略。
- 列表类配置项的多个值以逗号分隔，例如 `NGINX_UI_AUTH_IP_WHITE_LIST=192.0.2.10,198.51.100.0/24`。
- 布尔类配置项填写 `true` 或 `false`。
- `[database]` 分区使用前缀 `NGINX_UI_DB_`。
- 设置了某个变量后，在网页界面中对同一配置项的修改只会保留到下次重启。

## App

参考：[App](./config-app)。

| 配置项 | 环境变量 |
|---|---|
| PageSize | `NGINX_UI_APP_PAGE_SIZE` |
| MaxPageSize | `NGINX_UI_APP_MAX_PAGE_SIZE` |
| JwtSecret | `NGINX_UI_APP_JWT_SECRET` |

## Server

参考：[Server](./config-server)。

| 配置项 | 环境变量 |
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

参考：[Listener](./config-server#unix-domain-socket)。

| 配置项 | 环境变量 |
|---|---|
| UnixSocket | `NGINX_UI_LISTENER_UNIX_SOCKET` |
| SocketMode | `NGINX_UI_LISTENER_SOCKET_MODE` |

## Database

参考：[Database](./config-database)。

| 配置项 | 环境变量 |
|---|---|
| Name | `NGINX_UI_DB_NAME` |

## Analytic

参考：[Analytic](./config-analytic)。

| 配置项 | 环境变量 |
|---|---|
| HistoryDays | `NGINX_UI_ANALYTIC_HISTORY_DAYS` |
| NetworkInterfaces | `NGINX_UI_ANALYTIC_NETWORK_INTERFACES` |

## Auth

参考：[Auth](./config-auth)。

| 配置项 | 环境变量 |
|---|---|
| IPWhiteList | `NGINX_UI_AUTH_IP_WHITE_LIST` |
| TrustedProxies | `NGINX_UI_AUTH_TRUSTED_PROXIES` |
| BanThresholdMinutes | `NGINX_UI_AUTH_BAN_THRESHOLD_MINUTES` |
| MaxAttempts | `NGINX_UI_AUTH_MAX_ATTEMPTS` |
| SecureSessionTimeoutMinutes | `NGINX_UI_AUTH_SECURE_SESSION_TIMEOUT_MINUTES` |
| MFARequired | `NGINX_UI_AUTH_MFA_REQUIRED` |
| MFARequiredForSSO | `NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO` |

新安装的实例默认开启**对所有用户强制启用 MFA**。如需关闭，请在首次启动前设置
`NGINX_UI_AUTH_MFA_REQUIRED=false`。与其他环境变量一样，它在每次启动时都会覆盖 `app.ini`，
如果之后想在偏好设置中管理该策略，请移除此变量。详见 [MFA 策略与恢复](./mfa#new-installations)。

## Backup

参考：[Backup](./config-backup)。

| 配置项 | 环境变量 |
|---|---|
| GrantedAccessPath | `NGINX_UI_BACKUP_GRANTED_ACCESS_PATH` |

## Casdoor

参考：[Casdoor](./config-casdoor)。

| 配置项 | 环境变量 |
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

参考：[Oidc](./config-oidc)。

| 配置项 | 环境变量 |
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

`NGINX_UI_OIDC_ALLOWED_GROUPS` 和 `NGINX_UI_OIDC_ADMIN_GROUPS` 中的多个组以逗号分隔。名称中包含逗号的组只能在 `app.ini` 中设置，参见 [AllowedGroups](./config-oidc#allowedgroups)。

## Cert

参考：[Cert](./config-cert)。

| 配置项 | 环境变量 |
|---|---|
| Email | `NGINX_UI_CERT_EMAIL` |
| CADir | `NGINX_UI_CERT_CA_DIR` |
| RenewalInterval | `NGINX_UI_CERT_RENEWAL_INTERVAL` |
| RenewAfterIssuanceDays | `NGINX_UI_CERT_RENEW_AFTER_ISSUANCE_DAYS` |
| RecursiveNameservers | `NGINX_UI_CERT_RECURSIVE_NAMESERVERS` |
| HTTPChallengePort | `NGINX_UI_CERT_HTTP_CHALLENGE_PORT` |

## Cluster

参考：[Cluster](./config-cluster)。

| 配置项 | 环境变量 |
|---|---|
| Node | `NGINX_UI_CLUSTER_NODE` |

## Crypto

参考：[Crypto](./config-crypto)。

| 配置项 | 环境变量 |
|---|---|
| Secret | `NGINX_UI_CRYPTO_SECRET` |

## Http

参考：[Http](./config-http)。

| 配置项 | 环境变量 |
|---|---|
| GithubProxy | `NGINX_UI_HTTP_GITHUB_PROXY` |
| HTTPProxy | `NGINX_UI_HTTP_HTTP_PROXY` |
| InsecureSkipVerify | `NGINX_UI_HTTP_INSECURE_SKIP_VERIFY` |
| WebSocketTrustedOrigins | `NGINX_UI_HTTP_WEBSOCKET_TRUSTED_ORIGINS` |

## Ingress

参考：[Ingress](./config-ingress)。

| 配置项 | 环境变量 |
|---|---|
| AllowedBackends | `NGINX_UI_INGRESS_ALLOWED_BACKENDS` |
| ReconcileIntervalMinutes | `NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES` |

## Inspect

参考：[Inspect](./config-inspect)。

| 配置项 | 环境变量 |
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

`NGINX_UI_INSPECT_CAPTURE_HEADERS` 中的多个请求头以逗号分隔。

## Logrotate

参考：[Logrotate](./config-logrotate)。

| 配置项 | 环境变量 |
|---|---|
| Enabled | `NGINX_UI_LOGROTATE_ENABLED` |
| CMD | `NGINX_UI_LOGROTATE_CMD` |
| Interval | `NGINX_UI_LOGROTATE_INTERVAL` |

## Nginx

参考：[Nginx](./config-nginx)。

| 配置项 | 环境变量 |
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

通过 SSH 控制宿主机 Nginx 的配置项见 [通过 SSH 控制宿主机](#host-ssh-control)。

## Nginx Log

参考：[Nginx Log](./config-nginx-log)。

| 配置项 | 环境变量 |
|---|---|
| IndexingEnabled | `NGINX_UI_NGINX_LOG_INDEXING_ENABLED` |
| IndexPath | `NGINX_UI_NGINX_LOG_INDEX_PATH` |
| IncrementalIndexInterval | `NGINX_UI_NGINX_LOG_INCREMENTAL_INDEX_INTERVAL` |
| MaxConcurrentIndexTasks | `NGINX_UI_NGINX_LOG_MAX_CONCURRENT_INDEX_TASKS` |
| IndexCustomMMDB | `NGINX_UI_NGINX_LOG_INDEX_CUSTOM_MMDB` |
| GeoMapPath | `NGINX_UI_NGINX_LOG_GEO_MAP_PATH` |

## Node

参考：[Node](./config-node)。

| 配置项 | 环境变量 |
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

参考：[OpenAI](./config-openai)。

| 配置项 | 环境变量 |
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

参考：[Plugin](./config-plugin)。

| 配置项 | 环境变量 |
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

参考：[Site Check](./config-sitecheck)。

| 配置项 | 环境变量 |
|---|---|
| Enabled | `NGINX_UI_SITE_CHECK_ENABLED` |
| Concurrency | `NGINX_UI_SITE_CHECK_CONCURRENCY` |
| IntervalSeconds | `NGINX_UI_SITE_CHECK_INTERVAL_SECONDS` |

## Terminal

参考：[Terminal](./config-terminal)。

| 配置项 | 环境变量 |
|---|---|
| StartCmd | `NGINX_UI_TERMINAL_START_CMD` |

## Upstream Check

| 配置项 | 环境变量 |
|---|---|
| Enabled | `NGINX_UI_UPSTREAM_CHECK_ENABLED` |
| IntervalSeconds | `NGINX_UI_UPSTREAM_CHECK_INTERVAL_SECONDS` |

## Webauthn

参考：[Webauthn](./config-webauthn)。

| 配置项 | 环境变量 |
|---|---|
| RPDisplayName | `NGINX_UI_WEBAUTHN_RP_DISPLAY_NAME` |
| RPID | `NGINX_UI_WEBAUTHN_RPID` |
| RPOrigins | `NGINX_UI_WEBAUTHN_RP_ORIGINS` |

## 预定义用户 {#predefined-user}

在跳过安装模式下，您可以设置以下环境变量以创建预定义用户：

- `NGINX_UI_PREDEFINED_USER_NAME`
- `NGINX_UI_PREDEFINED_USER_PASSWORD`

设置 `NGINX_UI_NODE_SKIP_INSTALLATION=true` 可开启跳过安装模式。只有初始账户还没有密码时才会创建该用户，因此之后再修改这些变量不会生效。

新安装的实例（尚未使用过的数据库）在首次启动创建该用户时，Nginx UI 会同时开启**对所有用户强制启用 MFA**，
首次登录时需要先绑定第二因素。设置 `NGINX_UI_AUTH_MFA_REQUIRED=false` 可以关闭。之后的启动以及已有数据库不会修改该设置。

## 通过 SSH 控制宿主机 {#host-ssh-control}

::: info
这些变量用于 Nginx UI 在 Docker 容器中通过 SSH 控制宿主机上原生安装的 nginx 服务。
:::

| 变量 | 描述 |
|---|---|
| `NGINX_UI_NGINX_HOST_MODE` | 设置为 `ssh` 以启用宿主机 SSH 控制 |
| `NGINX_UI_NGINX_HOST_ACCESS_MODE` | `sftp` 或 `mounted`。SSH 模式下必填：容器通过 SFTP 还是通过 bind mount 访问宿主机 nginx 文件 |
| `NGINX_UI_NGINX_HOST_KEY_SOURCE` | `generated`、`existing` 或 `provided`：SSH 私钥的来源。留空时，使用默认私钥路径视为 `generated`，其他路径视为 `existing` |
| `NGINX_UI_NGINX_HOST_ADDRESS` | 远程 `host:port`，例如 `host.docker.internal:22` |
| `NGINX_UI_NGINX_HOST_USER` | 宿主机上的 SSH 用户 |
| `NGINX_UI_NGINX_HOST_PRIVATE_KEY_PATH` | 容器内的私钥路径。默认为 `/etc/nginx-ui/host_key` |
| `NGINX_UI_NGINX_HOST_KNOWN_HOSTS_PATH` | 容器内的 known_hosts 允许列表路径。默认为 `/etc/nginx-ui/known_hosts` |
| `NGINX_UI_NGINX_HOST_SUDO_PREFIX` | 默认为 `sudo -n`。使用 launchd 时不生效 |
| `NGINX_UI_NGINX_HOST_SERVICE_MANAGER` | `systemd`（默认）或 `launchd` |
| `NGINX_UI_NGINX_HOST_SYSTEMD_UNIT_NAME` | 默认为 `nginx.service` |
| `NGINX_UI_NGINX_HOST_SYSTEMCTL_PATH` | 宿主机上 systemctl 的绝对路径，默认为 `/bin/systemctl` |
| `NGINX_UI_NGINX_HOST_LAUNCHD_SERVICE` | launchd 标签，默认为 `homebrew.mxcl.nginx` |
| `NGINX_UI_NGINX_HOST_LAUNCHCTL_PATH` | launchctl 的绝对路径，默认为 `/bin/launchctl` |
| `NGINX_UI_NGINX_HOST_CONFIG_DIR` | 宿主机侧的 nginx 配置目录 |
| `NGINX_UI_NGINX_HOST_LOG_DIR` | 宿主机侧的 nginx 日志目录 |
| `NGINX_UI_NGINX_SBIN_PATH` | SSH 模式下可选：宿主机上 nginx 可执行文件的绝对路径。留空时，Nginx UI 会解析服务管理器的默认值（systemd 为 `/usr/sbin/nginx`，launchd 为 `/opt/homebrew/opt/nginx/bin/nginx`）。生成的 sudoers 允许列表会精确匹配解析后的路径 |
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | 设置为 `true` 以禁用容器内置的 nginx（SSH 模式下必需） |

## Docker 镜像与命令行 {#docker-image-and-command-line}

这些变量在 `app.ini` 中没有对应的配置项。

| 变量 | 描述 |
|---|---|
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | 官方镜像。设为 `true` 时内置 Nginx 保持空闲，并跳过 `/etc/nginx` 的初始化 |
| `NGINX_UI_PRESERVE_BUNDLED_CONF` | 官方镜像。设为 `true` 时，容器不会用新镜像中的版本替换未修改过的 `conf.d/nginx-ui.conf`。参见 [Docker WebSocket 修复](./docker-websocket-fix#opt-out) |
| `NGINX_UI_IGNORE_DOCKER_SOCKET` | 官方镜像。设为 `true` 时关闭依赖 `/var/run/docker.sock` 的功能，例如在网页界面中升级，并从自我检查中移除 Docker Socket 检查项 |
| `TZ` | 官方镜像。容器的时区，例如 `Europe/Berlin` |
| `NGINX_UI_CTL_ENDPOINT` | `nginx-ui ctl` 连接的实例地址。参见 [命令行工具](./cli) |
| `NGINX_UI_CTL_TOKEN` | `nginx-ui ctl` 使用的访问令牌 |
