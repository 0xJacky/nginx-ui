# 環境變數

適用於 v2.0.0-beta.37 及以上版本。

## App

| 設定        | 環境變數                    |
|-----------|-------------------------|
| PageSize  | NGINX_UI_APP_PAGE_SIZE  |
| JwtSecret | NGINX_UI_APP_JWT_SECRET |

## Server

| 設定        | 環境變數                         |
|-----------|------------------------------|
| Host      | NGINX_UI_SERVER_HOST         |
| Port      | NGINX_UI_SERVER_PORT         |
| RunMode   | NGINX_UI_SERVER_RUN_MODE     |
| EnableHTTPS | NGINX_UI_SERVER_ENABLE_HTTPS |
| EnableH2  | NGINX_UI_SERVER_ENABLE_H2    |
| EnableH3  | NGINX_UI_SERVER_ENABLE_H3    |
| ReadHeaderTimeoutSeconds | NGINX_UI_SERVER_READ_HEADER_TIMEOUT_SECONDS |
| IdleTimeoutSeconds | NGINX_UI_SERVER_IDLE_TIMEOUT_SECONDS |

## Database

| 設定   | 環境變數             |
|------|------------------|
| Name | NGINX_UI_DB_NAME |

## Auth

| 設定                  | 環境變數                                |
|---------------------|-------------------------------------|
| IPWhiteList         | NGINX_UI_AUTH_IP_WHITE_LIST         |
| BanThresholdMinutes | NGINX_UI_AUTH_BAN_THRESHOLD_MINUTES |
| MaxAttempts         | NGINX_UI_AUTH_MAX_ATTEMPTS          |
| MFARequired         | NGINX_UI_AUTH_MFA_REQUIRED          |
| MFARequiredForSSO   | NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO  |

新安裝的實例預設開啟「要求所有使用者啟用 MFA」。如需關閉，請在首次啟動前設定
`NGINX_UI_AUTH_MFA_REQUIRED=false`。與其他環境變數一樣，它在每次啟動時都會覆寫 `app.ini`，
如果之後想在偏好設定中管理此政策，請移除此變數。詳見 [MFA 政策與復原](/guide/mfa#new-installations)（英文）。

## Casdoor

| 設定              | 環境變數                              |
|-----------------|-----------------------------------|
| Endpoint        | NGINX_UI_CASDOOR_ENDPOINT         |
| ClientId        | NGINX_UI_CASDOOR_CLIENT_ID        |
| ClientSecret    | NGINX_UI_CASDOOR_CLIENT_SECRET    |
| CertificatePath | NGINX_UI_CASDOOR_CERTIFICATE_PATH |
| Organization    | NGINX_UI_CASDOOR_ORGANIZATION     |
| Application     | NGINX_UI_CASDOOR_APPLICATION      |
| RedirectUri     | NGINX_UI_CASDOOR_REDIRECT_URI     |

## Oidc

| 設定              | 環境變數                     |
|-----------------|-----------------------------|
| Endpoint        | NGINX_UI_OIDC_ENDPOINT      |
| ClientId        | NGINX_UI_OIDC_CLIENT_ID     |
| ClientSecret    | NGINX_UI_OIDC_CLIENT_SECRET |
| RedirectUri     | NGINX_UI_OIDC_REDIRECT_URI  |
| Scopes          | NGINX_UI_OIDC_SCOPES        |
| Identifier      | NGINX_UI_OIDC_IDENTIFIER    |
| TrustUnverifiedEmail | NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL |

登入必須在發起它的瀏覽器中完成，並且不晚於開啟登入頁後五分鐘。身分提供者必須在 ID 權杖中傳回 Nginx UI 傳送的 `nonce`（OpenID Connect 標準要求）；如果它在 `/.well-known/openid-configuration` 的 `code_challenge_methods_supported` 中列出 `S256`，還會使用 PKCE。兩者都無需設定。升級 Nginx UI 時正在進行的登入會被拒絕一次，從登入頁重新發起即可。

## Cert

| 設定                     | 環境變數                                    |
|------------------------|-----------------------------------------|
| Email                  | NGINX_UI_CERT_EMAIL                     |
| CADir                  | NGINX_UI_CERT_CA_DIR                    |
| RenewalInterval        | NGINX_UI_CERT_RENEWAL_INTERVAL          |
| RenewAfterIssuanceDays | NGINX_UI_CERT_RENEW_AFTER_ISSUANCE_DAYS |
| RecursiveNameservers   | NGINX_UI_CERT_RECURSIVE_NAMESERVERS     |
| HTTPChallengePort      | NGINX_UI_CERT_HTTP_CHALLENGE_PORT       |

## Cluster

| 設定   | 環境變數                  |
|------|-----------------------|
| Node | NGINX_UI_CLUSTER_NODE |

## Crypto

| 設定     | 環境變數                   |
|--------|------------------------|
| Secret | NGINX_UI_CRYPTO_SECRET |

## Http

| 設定                 | 環境變數                               |
|--------------------|------------------------------------|
| GithubProxy        | NGINX_UI_HTTP_GITHUB_PROXY         |
| HTTPProxy          | NGINX_UI_HTTP_HTTP_PROXY           |
| InsecureSkipVerify | NGINX_UI_HTTP_INSECURE_SKIP_VERIFY |
| WebSocketTrustedOrigins | NGINX_UI_HTTP_WEBSOCKET_TRUSTED_ORIGINS |

## Inspect

| 設定 | 環境變數 |
|---|---|
| [Enabled](./config-inspect.md#enabled) | NGINX_UI_INSPECT_ENABLED |
| [ListenAddress](./config-inspect.md#listenaddress) | NGINX_UI_INSPECT_LISTEN_ADDRESS |
| [DatabasePath](./config-inspect.md#databasepath) | NGINX_UI_INSPECT_DATABASE_PATH |
| [RetentionHours](./config-inspect.md#retentionhours) | NGINX_UI_INSPECT_RETENTION_HOURS |
| [FindingRetentionDays](./config-inspect.md#findingretentiondays) | NGINX_UI_INSPECT_FINDING_RETENTION_DAYS |
| [MaxDatabaseMB](./config-inspect.md#maxdatabasemb) | NGINX_UI_INSPECT_MAX_DATABASE_MB |
| [MaxEventsPerSecond](./config-inspect.md#maxeventspersecond) | NGINX_UI_INSPECT_MAX_EVENTS_PER_SECOND |
| [CaptureHeaders](./config-inspect.md#captureheaders) | NGINX_UI_INSPECT_CAPTURE_HEADERS |
| [CaptureRequestBody](./config-inspect.md#capturerequestbody) | NGINX_UI_INSPECT_CAPTURE_REQUEST_BODY |
| [MaxBodyBytes](./config-inspect.md#maxbodybytes) | NGINX_UI_INSPECT_MAX_BODY_BYTES |
| [CountryLookup](./config-inspect.md#countrylookup) | NGINX_UI_INSPECT_COUNTRY_LOOKUP |
| [Mode](./config-inspect.md#mode) | NGINX_UI_INSPECT_MODE |
| [AutoBlockScore](./config-inspect.md#autoblockscore) | NGINX_UI_INSPECT_AUTO_BLOCK_SCORE |
| [AutoBlockMinutes](./config-inspect.md#autoblockminutes) | NGINX_UI_INSPECT_AUTO_BLOCK_MINUTES |

`NGINX_UI_INSPECT_CAPTURE_HEADERS` 中的多個請求標頭以逗號分隔。

## Logrotate

| 設定       | 環境變數                        |
|----------|-----------------------------|
| Enabled  | NGINX_UI_LOGROTATE_ENABLED  |
| CMD      | NGINX_UI_LOGROTATE_CMD      |
| Interval | NGINX_UI_LOGROTATE_INTERVAL |

## Nginx

| 設定              | 環境變數                              |
|-----------------|-----------------------------------|
| AccessLogPath   | NGINX_UI_NGINX_ACCESS_LOG_PATH    |
| ErrorLogPath    | NGINX_UI_NGINX_ERROR_LOG_PATH     |
| ConfigDir       | NGINX_UI_NGINX_CONFIG_DIR         |
| PIDPath         | NGINX_UI_NGINX_PID_PATH           |
| SbinPath        | NGINX_UI_NGINX_SBIN_PATH          |
| TestConfigCmd   | NGINX_UI_NGINX_TEST_CONFIG_CMD    |
| ReloadCmd       | NGINX_UI_NGINX_RELOAD_CMD         |
| RestartCmd      | NGINX_UI_NGINX_RESTART_CMD        |
| LogDirWhiteList | NGINX_UI_NGINX_LOG_DIR_WHITE_LIST |
| StubStatusPort  | NGINX_UI_NGINX_STUB_STATUS_PORT   |
| ContainerName   | NGINX_UI_NGINX_CONTAINER_NAME     |
| MaintenanceDir  | NGINX_UI_NGINX_MAINTENANCE_DIR    |
| MaintenanceTemplate | NGINX_UI_NGINX_MAINTENANCE_TEMPLATE |
| ListenIPv4 | NGINX_UI_NGINX_LISTEN_IPV4 |
| ListenIPv6 | NGINX_UI_NGINX_LISTEN_IPV6 |

## Nginx Log

| 設定 | 環境變數 |
|---|---|
| [IndexingEnabled](./config-nginx-log.md#indexingenabled) | NGINX_UI_NGINX_LOG_INDEXING_ENABLED |
| [IndexPath](./config-nginx-log.md#indexpath) | NGINX_UI_NGINX_LOG_INDEX_PATH |
| [IncrementalIndexInterval](./config-nginx-log.md#incrementalindexinterval) | NGINX_UI_NGINX_LOG_INCREMENTAL_INDEX_INTERVAL |
| [MaxConcurrentIndexTasks](./config-nginx-log.md#maxconcurrentindextasks) | NGINX_UI_NGINX_LOG_MAX_CONCURRENT_INDEX_TASKS |
| [IndexCustomMMDB](./config-nginx-log.md#indexcustommmdb) | NGINX_UI_NGINX_LOG_INDEX_CUSTOM_MMDB |
| [GeoMapPath](./config-nginx-log.md#geomappath) | NGINX_UI_NGINX_LOG_GEO_MAP_PATH |

## Node

| 設定               | 環境變數                            |
|------------------|---------------------------------|
| Name             | NGINX_UI_NODE_NAME              |
| Secret           | NGINX_UI_NODE_SECRET            |
| SkipInstallation | NGINX_UI_NODE_SKIP_INSTALLATION |

## OpenAI

| 設定      | 環境變數                     |
|---------|--------------------------|
| Model   | NGINX_UI_OPENAI_MODEL    |
| BaseUrl | NGINX_UI_OPENAI_BASE_URL |
| Proxy   | NGINX_UI_OPENAI_PROXY    |
| Token   | NGINX_UI_OPENAI_TOKEN    |

## Plugin

| 設定 | 環境變數 |
|---|---|
| [Enabled](./config-plugin.md#enabled) | NGINX_UI_PLUGIN_ENABLED |
| [Dir](./config-plugin.md#dir) | NGINX_UI_PLUGIN_DIR |
| [BundledDir](./config-plugin.md#bundleddir) | NGINX_UI_PLUGIN_BUNDLED_DIR |
| [DefaultSyncPolicy](./config-plugin.md#defaultsyncpolicy) | NGINX_UI_PLUGIN_DEFAULT_SYNC_POLICY |
| [MarketplaceEnabled](./config-plugin.md#marketplaceenabled) | NGINX_UI_PLUGIN_MARKETPLACE_ENABLED |
| [MarketplaceConsent](./config-plugin.md#marketplaceconsent) | NGINX_UI_PLUGIN_MARKETPLACE_CONSENT |
| [MarketplaceSources](./config-plugin.md#marketplacesources) | NGINX_UI_PLUGIN_MARKETPLACE_SOURCES |
| [TrustedPublicKeys](./config-plugin.md#trustedpublickeys) | NGINX_UI_PLUGIN_TRUSTED_PUBLIC_KEYS |
| [AllowCommunityPlugins](./config-plugin.md#allowcommunityplugins) | NGINX_UI_PLUGIN_ALLOW_COMMUNITY_PLUGINS |
| [AllowUploads](./config-plugin.md#allowuploads) | NGINX_UI_PLUGIN_ALLOW_UPLOADS |
| [AutoUpdate](./config-plugin.md#autoupdate) | NGINX_UI_PLUGIN_AUTO_UPDATE |
| [AllowInsecureDownloadURL](./config-plugin.md#allowinsecuredownloadurl) | NGINX_UI_PLUGIN_ALLOW_INSECURE_DOWNLOAD_URL |
| [DeveloperMode](./config-plugin.md#developermode) | NGINX_UI_PLUGIN_DEVELOPER_MODE |
| [MemoryLimitMB](./config-plugin.md#memorylimitmb) | NGINX_UI_PLUGIN_MEMORY_LIMIT_MB |
| [CPUPercent](./config-plugin.md#cpupercent) | NGINX_UI_PLUGIN_CPU_PERCENT |
| [CgroupRoot](./config-plugin.md#cgrouproot) | NGINX_UI_PLUGIN_CGROUP_ROOT |

## Terminal

| 設定       | 環境變數                        |
|----------|-----------------------------|
| StartCmd | NGINX_UI_TERMINAL_START_CMD |

## Webauthn

| 設定            | 環境變數                              |
|---------------|-----------------------------------|
| RPDisplayName | NGINX_UI_WEBAUTHN_RP_DISPLAY_NAME |
| RPID          | NGINX_UI_WEBAUTHN_RPID            |
| RPOrigins     | NGINX_UI_WEBAUTHN_RP_ORIGINS      |

## 預定義使用者

在跳過安裝模式下，您可以設定以下環境變數以建立預定義使用者：

- NGINX_UI_PREDEFINED_USER_NAME
- NGINX_UI_PREDEFINED_USER_PASSWORD

新安裝的實例（尚未使用過的資料庫）在首次啟動建立此使用者時，Nginx UI 會同時開啟「要求所有使用者啟用 MFA」，
首次登入時需要先綁定第二因素。設定 `NGINX_UI_AUTH_MFA_REQUIRED=false` 可以關閉。之後的啟動以及既有資料庫不會修改此設定。

## 透過 SSH 控制宿主機

::: info
這些變數用於 Nginx UI 在 Docker 容器中透過 SSH 控制宿主機上原生安裝的 nginx 服務。
:::

| 變數 | 描述 |
|---|---|
| `NGINX_UI_NGINX_HOST_MODE` | 設定為 `ssh` 以啟用宿主機 SSH 控制 |
| `NGINX_UI_NGINX_HOST_ACCESS_MODE` | `sftp` 或 `mounted`。SSH 模式下必填：容器透過 SFTP 還是透過 bind mount 存取宿主機 nginx 檔案 |
| `NGINX_UI_NGINX_HOST_KEY_SOURCE` | `generated`（預設）、`existing` 或 `provided`：SSH 私鑰的來源 |
| `NGINX_UI_NGINX_HOST_ADDRESS` | 遠端 `host:port`，例如 `host.docker.internal:22` |
| `NGINX_UI_NGINX_HOST_USER` | 宿主機上的 SSH 使用者 |
| `NGINX_UI_NGINX_HOST_PRIVATE_KEY_PATH` | 容器內的私鑰路徑 |
| `NGINX_UI_NGINX_HOST_KNOWN_HOSTS_PATH` | 容器內的 known_hosts 允許清單路徑 |
| `NGINX_UI_NGINX_HOST_SUDO_PREFIX` | 預設為 `sudo -n` |
| `NGINX_UI_NGINX_HOST_SERVICE_MANAGER` | `systemd`（預設）或 `launchd` |
| `NGINX_UI_NGINX_HOST_SYSTEMD_UNIT_NAME` | 預設為 `nginx.service` |
| `NGINX_UI_NGINX_HOST_SYSTEMCTL_PATH` | 宿主機上 systemctl 的絕對路徑 |
| `NGINX_UI_NGINX_HOST_LAUNCHD_SERVICE` | launchd 標籤，預設為 `homebrew.mxcl.nginx` |
| `NGINX_UI_NGINX_HOST_LAUNCHCTL_PATH` | launchctl 的絕對路徑，預設為 `/bin/launchctl` |
| `NGINX_UI_NGINX_HOST_CONFIG_DIR` | 宿主機側的 nginx 設定目錄 |
| `NGINX_UI_NGINX_HOST_LOG_DIR` | 宿主機側的 nginx 日誌目錄 |
| `NGINX_UI_NGINX_SBIN_PATH` | SSH 模式下選填：宿主機上 nginx 執行檔的絕對路徑。留空時，Nginx UI 會解析服務管理器的預設值（systemd 為 `/usr/sbin/nginx`，launchd 為 `/opt/homebrew/opt/nginx/bin/nginx`）。產生的 sudoers 允許清單會精確比對解析後的路徑 |
| `NGINX_UI_DISABLE_BUNDLED_NGINX` | 設定為 `true` 以停用容器內建的 nginx（SSH 模式下必需） |
