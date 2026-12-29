# 環境變數

適用於 v2.0.0-beta.37 及以上版本。

下表中 `app.ini` 的每個設定項都可以用環境變數設定。變數名稱由 `NGINX_UI_`、區段名稱和設定項名稱組成，全部大寫並以底線分隔。

- Nginx UI 每次啟動時都會讀取這些變數，並覆寫 `app.ini` 中的值。值為空的變數會被忽略。
- 清單類設定項的多個值以逗號分隔，例如 `NGINX_UI_AUTH_IP_WHITE_LIST=192.0.2.10,198.51.100.0/24`。
- 布林類設定項填寫 `true` 或 `false`。
- `[database]` 區段使用前綴 `NGINX_UI_DB_`。
- 設定了某個變數後，在網頁介面中對同一設定項的修改只會保留到下次重新啟動。

## App

參考：[App](./config-app)。

| 設定項 | 環境變數 |
|---|---|
| PageSize | `NGINX_UI_APP_PAGE_SIZE` |
| MaxPageSize | `NGINX_UI_APP_MAX_PAGE_SIZE` |
| JwtSecret | `NGINX_UI_APP_JWT_SECRET` |

## Server

參考：[Server](./config-server)。

| 設定項 | 環境變數 |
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

參考：[Listener](./config-server#unix-domain-socket)。

| 設定項 | 環境變數 |
|---|---|
| UnixSocket | `NGINX_UI_LISTENER_UNIX_SOCKET` |
| SocketMode | `NGINX_UI_LISTENER_SOCKET_MODE` |

## Database

參考：[Database](./config-database)。

| 設定項 | 環境變數 |
|---|---|
| Name | `NGINX_UI_DB_NAME` |

## Analytic

參考：[Analytic](./config-analytic)。

| 設定項 | 環境變數 |
|---|---|
| HistoryDays | `NGINX_UI_ANALYTIC_HISTORY_DAYS` |
| NetworkInterfaces | `NGINX_UI_ANALYTIC_NETWORK_INTERFACES` |

## Auth

參考：[Auth](./config-auth)。

| 設定項 | 環境變數 |
|---|---|
| IPWhiteList | `NGINX_UI_AUTH_IP_WHITE_LIST` |
| TrustedProxies | `NGINX_UI_AUTH_TRUSTED_PROXIES` |
| BanThresholdMinutes | `NGINX_UI_AUTH_BAN_THRESHOLD_MINUTES` |
| MaxAttempts | `NGINX_UI_AUTH_MAX_ATTEMPTS` |
| SecureSessionTimeoutMinutes | `NGINX_UI_AUTH_SECURE_SESSION_TIMEOUT_MINUTES` |
| MFARequired | `NGINX_UI_AUTH_MFA_REQUIRED` |
| MFARequiredForSSO | `NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO` |

新安裝的實例預設開啟**要求所有使用者啟用 MFA**。如需關閉，請在首次啟動前設定
`NGINX_UI_AUTH_MFA_REQUIRED=false`。與其他環境變數一樣，它在每次啟動時都會覆寫 `app.ini`，
如果之後想在偏好設定中管理此政策，請移除此變數。詳見 [MFA 政策與復原](./mfa#new-installations)。

## Backup

參考：[Backup](./config-backup)。

| 設定項 | 環境變數 |
|---|---|
| GrantedAccessPath | `NGINX_UI_BACKUP_GRANTED_ACCESS_PATH` |

## Casdoor

參考：[Casdoor](./config-casdoor)。

| 設定項 | 環境變數 |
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

參考：[Oidc](./config-oidc)。

| 設定項 | 環境變數 |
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

`NGINX_UI_OIDC_ALLOWED_GROUPS` 和 `NGINX_UI_OIDC_ADMIN_GROUPS` 中的多個群組以逗號分隔。名稱中包含逗號的群組只能在 `app.ini` 中設定，參見 [AllowedGroups](./config-oidc#allowedgroups)。

## Cert

參考：[Cert](./config-cert)。

| 設定項 | 環境變數 |
|---|---|
| Email | `NGINX_UI_CERT_EMAIL` |
| CADir | `NGINX_UI_CERT_CA_DIR` |
| RenewalInterval | `NGINX_UI_CERT_RENEWAL_INTERVAL` |
| RenewAfterIssuanceDays | `NGINX_UI_CERT_RENEW_AFTER_ISSUANCE_DAYS` |
| RecursiveNameservers | `NGINX_UI_CERT_RECURSIVE_NAMESERVERS` |
| HTTPChallengePort | `NGINX_UI_CERT_HTTP_CHALLENGE_PORT` |

## Cluster

參考：[Cluster](./config-cluster)。

| 設定項 | 環境變數 |
|---|---|
| Node | `NGINX_UI_CLUSTER_NODE` |

## Crypto

參考：[Crypto](./config-crypto)。

| 設定項 | 環境變數 |
|---|---|
| Secret | `NGINX_UI_CRYPTO_SECRET` |

## Http

參考：[Http](./config-http)。

| 設定項 | 環境變數 |
|---|---|
| GithubProxy | `NGINX_UI_HTTP_GITHUB_PROXY` |
| HTTPProxy | `NGINX_UI_HTTP_HTTP_PROXY` |
| InsecureSkipVerify | `NGINX_UI_HTTP_INSECURE_SKIP_VERIFY` |
| WebSocketTrustedOrigins | `NGINX_UI_HTTP_WEBSOCKET_TRUSTED_ORIGINS` |

## Ingress

參考：[Ingress](./config-ingress)。

| 設定項 | 環境變數 |
|---|---|
| AllowedBackends | `NGINX_UI_INGRESS_ALLOWED_BACKENDS` |
| ReconcileIntervalMinutes | `NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES` |

## Inspect

參考：[Inspect](./config-inspect)。

| 設定項 | 環境變數 |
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

`NGINX_UI_INSPECT_CAPTURE_HEADERS` 中的多個請求標頭以逗號分隔。

## Logrotate

參考：[Logrotate](./config-logrotate)。

| 設定項 | 環境變數 |
|---|---|
| Enabled | `NGINX_UI_LOGROTATE_ENABLED` |
| CMD | `NGINX_UI_LOGROTATE_CMD` |
| Interval | `NGINX_UI_LOGROTATE_INTERVAL` |

## Nginx

參考：[Nginx](./config-nginx)。

| 設定項 | 環境變數 |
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

透過 SSH 控制宿主機 Nginx 的設定項見 [透過 SSH 控制宿主機](#host-ssh-control)。

## Nginx Log

參考：[Nginx Log](./config-nginx-log)。

| 設定項 | 環境變數 |
|---|---|
| IndexingEnabled | `NGINX_UI_NGINX_LOG_INDEXING_ENABLED` |
| IndexPath | `NGINX_UI_NGINX_LOG_INDEX_PATH` |
| IncrementalIndexInterval | `NGINX_UI_NGINX_LOG_INCREMENTAL_INDEX_INTERVAL` |
| MaxConcurrentIndexTasks | `NGINX_UI_NGINX_LOG_MAX_CONCURRENT_INDEX_TASKS` |
| IndexCustomMMDB | `NGINX_UI_NGINX_LOG_INDEX_CUSTOM_MMDB` |
| GeoMapPath | `NGINX_UI_NGINX_LOG_GEO_MAP_PATH` |

## Node

參考：[Node](./config-node)。

| 設定項 | 環境變數 |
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

參考：[OpenAI](./config-openai)。

| 設定項 | 環境變數 |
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

參考：[Plugin](./config-plugin)。

| 設定項 | 環境變數 |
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

參考：[Site Check](./config-sitecheck)。

| 設定項 | 環境變數 |
|---|---|
| Enabled | `NGINX_UI_SITE_CHECK_ENABLED` |
| Concurrency | `NGINX_UI_SITE_CHECK_CONCURRENCY` |
| IntervalSeconds | `NGINX_UI_SITE_CHECK_INTERVAL_SECONDS` |

## Terminal

參考：[Terminal](./config-terminal)。

| 設定項 | 環境變數 |
|---|---|
| StartCmd | `NGINX_UI_TERMINAL_START_CMD` |

## Upstream Check

| 設定項 | 環境變數 |
|---|---|
| Enabled | `NGINX_UI_UPSTREAM_CHECK_ENABLED` |
| IntervalSeconds | `NGINX_UI_UPSTREAM_CHECK_INTERVAL_SECONDS` |

## Webauthn

參考：[Webauthn](./config-webauthn)。

| 設定項 | 環境變數 |
|---|---|
| RPDisplayName | `NGINX_UI_WEBAUTHN_RP_DISPLAY_NAME` |
| RPID | `NGINX_UI_WEBAUTHN_RPID` |
| RPOrigins | `NGINX_UI_WEBAUTHN_RP_ORIGINS` |

## 預定義使用者 {#predefined-user}

在跳過安裝模式下，您可以設定以下環境變數以建立預定義使用者：

- `NGINX_UI_PREDEFINED_USER_NAME`
- `NGINX_UI_PREDEFINED_USER_PASSWORD`

設定 `NGINX_UI_NODE_SKIP_INSTALLATION=true` 可開啟跳過安裝模式。只有初始帳戶還沒有密碼時才會建立此使用者，因此之後再修改這些變數不會生效。

新安裝的實例（尚未使用過的資料庫）在首次啟動建立此使用者時，Nginx UI 會同時開啟**要求所有使用者啟用 MFA**，
首次登入時需要先綁定第二因素。設定 `NGINX_UI_AUTH_MFA_REQUIRED=false` 可以關閉。之後的啟動以及既有資料庫不會修改此設定。

## 透過 SSH 控制宿主機 {#host-ssh-control}

::: info
這些變數用於 Nginx UI 在 Docker 容器中透過 SSH 控制宿主機上原生安裝的 nginx 服務。
:::

| 變數 | 描述 |
|---|---|
| `NGINX_UI_NGINX_HOST_MODE` | 設定為 `ssh` 以啟用宿主機 SSH 控制 |
| `NGINX_UI_NGINX_HOST_ACCESS_MODE` | `sftp` 或 `mounted`。SSH 模式下必填：容器透過 SFTP 還是透過 bind mount 存取宿主機 nginx 檔案 |
| `NGINX_UI_NGINX_HOST_KEY_SOURCE` | `generated`、`existing` 或 `provided`：SSH 私鑰的來源。留空時，使用預設私鑰路徑視為 `generated`，其他路徑視為 `existing` |
| `NGINX_UI_NGINX_HOST_ADDRESS` | 遠端 `host:port`，例如 `host.docker.internal:22` |
| `NGINX_UI_NGINX_HOST_USER` | 宿主機上的 SSH 使用者 |
| `NGINX_UI_NGINX_HOST_PRIVATE_KEY_PATH` | 容器內的私鑰路徑。預設為 `/etc/nginx-ui/host_key` |
| `NGINX_UI_NGINX_HOST_KNOWN_HOSTS_PATH` | 容器內的 known_hosts 允許清單路徑。預設為 `/etc/nginx-ui/known_hosts` |
| `NGINX_UI_NGINX_HOST_SUDO_PREFIX` | 預設為 `sudo -n`。使用 launchd 時不生效 |
| `NGINX_UI_NGINX_HOST_SERVICE_MANAGER` | `systemd`（預設）或 `launchd` |
| `NGINX_UI_NGINX_HOST_SYSTEMD_UNIT_NAME` | 預設為 `nginx.service` |
| `NGINX_UI_NGINX_HOST_SYSTEMCTL_PATH` | 宿主機上 systemctl 的絕對路徑，預設為 `/bin/systemctl` |
| `NGINX_UI_NGINX_HOST_LAUNCHD_SERVICE` | launchd 標籤，預設為 `homebrew.mxcl.nginx` |
| `NGINX_UI_NGINX_HOST_LAUNCHCTL_PATH` | launchctl 的絕對路徑，預設為 `/bin/launchctl` |
| `NGINX_UI_NGINX_HOST_CONFIG_DIR` | 宿主機側的 nginx 設定目錄 |
| `NGINX_UI_NGINX_HOST_LOG_DIR` | 宿主機側的 nginx 日誌目錄 |
| `NGINX_UI_NGINX_SBIN_PATH` | SSH 模式下選填：宿主機上 nginx 執行檔的絕對路徑。留空時，Nginx UI 會解析服務管理器的預設值（systemd 為 `/usr/sbin/nginx`，launchd 為 `/opt/homebrew/opt/nginx/bin/nginx`）。產生的 sudoers 允許清單會精確比對解析後的路徑 |
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | 設定為 `true` 以停用容器內建的 nginx（SSH 模式下必需） |

## Docker 映像檔與命令列 {#docker-image-and-command-line}

這些變數在 `app.ini` 中沒有對應的設定項。

| 變數 | 描述 |
|---|---|
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | 官方映像檔。設為 `true` 時內建 Nginx 保持閒置，並略過 `/etc/nginx` 的初始化 |
| `NGINX_UI_PRESERVE_BUNDLED_CONF` | 官方映像檔。設為 `true` 時，容器不會用新映像檔中的版本取代未修改過的 `conf.d/nginx-ui.conf`。參見 [Docker WebSocket 修復](./docker-websocket-fix#opt-out) |
| `NGINX_UI_IGNORE_DOCKER_SOCKET` | 官方映像檔。設為 `true` 時關閉依賴 `/var/run/docker.sock` 的功能，例如在網頁介面中升級，並從自我檢查中移除 Docker Socket 檢查項 |
| `TZ` | 官方映像檔。容器的時區，例如 `Europe/Berlin` |
| `NGINX_UI_CTL_ENDPOINT` | `nginx-ui ctl` 連線的實例位址。參見 [命令列工具](./cli) |
| `NGINX_UI_CTL_TOKEN` | `nginx-ui ctl` 使用的存取權杖 |
