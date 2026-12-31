# Nginx

本節介紹 Nginx UI 所管理的 Nginx 實例的路徑、日誌檔案和控制命令。

監聽位址、stub status 連接埠和維護頁面可以在 **偏好設定** > **Nginx** 中修改。路徑和命令在那裡是唯讀的：請在 `app.ini` 的 `[nginx]` 區段或透過[環境變數](./env#nginx)設定，然後重新啟動 Nginx UI。

```ini
[nginx]
ConfigDir       = /etc/nginx
LogDirWhiteList = /var/log/nginx,/var/log/sites
RestartCmd      = systemctl restart nginx
```

::: tip 提示
自 v2.0.0-beta.3 版本起，我們將 `nginx_log` 設定項改名為 `nginx`。
:::

## 日誌 {#logs}

### AccessLogPath

- 類型：`string`

此選項用於設定預設存取日誌的路徑，您可以在日誌檢視器中查看該日誌。

留空時，Nginx UI 從 `nginx -V` 的輸出中取得路徑。如果該路徑不是一般檔案，則改為從 `nginx -T` 的輸出中取得。

### ErrorLogPath

- 類型：`string`

此選項用於設定預設錯誤日誌的路徑。留空時，尋找方式與 `AccessLogPath` 相同。

### LogDirWhiteList

- 類型：`[]string`
- 版本：`>= v2.0.0-beta.36`
- 範例：`/var/log/nginx,/var/log/sites`

此選項用於列出額外允許讀取日誌的目錄。

`AccessLogPath` 和 `ErrorLogPath` 所在的目錄以及 Nginx 的 prefix 目錄始終允許讀取。Nginx UI 拒絕開啟其他位置的日誌，因此如果網站把日誌寫到別處，請在這裡新增相應目錄。

## 服務監控與控制 {#service-monitoring-and-control}

在本節中，我們將會介紹 Nginx UI 中關於 Nginx 服務的監控和控制命令的設定選項。

### ConfigDir
- 類型：`string`

此選項用於設定 Nginx 設定目錄的路徑，`sites-available`、`sites-enabled` 和 `conf.d` 都位於該目錄中。

留空時，Nginx UI 從 `nginx -V` 的輸出中取得該目錄；輸出中沒有時使用 `/etc/nginx`。

### ConfigPath
- 類型：`string`
- 環境變數：`NGINX_UI_NGINX_CONFIG_PATH`
- 範例：`/etc/nginx/nginx.conf`

此選項用於設定主設定檔的路徑。留空時，Nginx UI 從 `nginx -V` 的輸出中取得該路徑；輸出中沒有時使用設定目錄下的 `nginx.conf`。

### PIDPath
- 類型：`string`

此選項用於設定 Nginx PID 檔案的路徑。Nginx UI 透過該檔案判斷 Nginx 是否正在執行。

留空時，Nginx UI 從 `nginx -V` 或 `nginx -T` 的輸出中取得該路徑，然後依序尋找 `/var/run/nginx.pid`、`/run/nginx.pid` 和 `/tmp/nginx.pid`。

### SbinPath
- 類型：`string`
- 版本：`>= v2.1.10`

此選項用於設定 Nginx 執行檔的路徑。留空時，Nginx UI 在 `$PATH` 中尋找 `nginx`。

### TestConfigCmd
- 類型：`string`
- 預設值：`nginx -t`

此選項用於設定 Nginx 測試設定的命令。

### ReloadCmd
- 類型：`string`
- 預設值：`nginx -s reload`

此選項用於設定 Nginx 重新載入設定的命令。

### RestartCmd
- 類型：`string`

此選項用於設定重新啟動 Nginx 的命令。當 Nginx 未執行而您進行重新載入時，Nginx UI 也會使用此命令。

::: tip 提示
在 Debian、Ubuntu 等有 `start-stop-daemon` 的系統上，如果 Nginx 由 systemd 管理，請將此選項設為 `nginx -t && systemctl restart nginx`。
否則在 Nginx UI 中重新啟動 Nginx 後，systemd 無法得知 Nginx 的真實狀態。在其他使用 systemd 的系統上，請將其留空。
:::

若此選項為空，Nginx UI 使用以下命令停止正在執行的 Nginx：

```bash
start-stop-daemon --stop --quiet --oknodo --retry=TERM/30/KILL/5 --pidfile $PID
```

然後使用以下命令啟動 Nginx：

```bash
start-stop-daemon --start --quiet --pidfile $PID --exec $SBIN_PATH
```

如果找不到 Nginx 執行檔，則改為執行 `nginx`。

AlmaLinux、Rocky Linux、RHEL 和 Fedora 等系統沒有 `start-stop-daemon`。在這些系統上，如果同時符合以下條件，Nginx UI 會先測試設定，再用 `systemctl restart` 重新啟動 Nginx 的 systemd 單元：

- 系統由 systemd 執行。
- 該單元啟動的正是 Nginx UI 使用的 Nginx 執行檔，參見 [`SbinPath`](#sbinpath)。
- Nginx 已停止，或其 PID 檔案記錄的是該單元的主處理程序，參見 [`PIDPath`](#pidpath)。

正在執行的 Nginx 可以屬於任意名稱的單元；Nginx 已停止時，只使用 `nginx.service`。Nginx UI 需要有重新啟動該單元的權限，因此請以 `root` 執行。如果該單元使用其他設定檔啟動 Nginx，請設定 [`TestConfigCmd`](#testconfigcmd)，以便測試同一個檔案。以上僅適用於同一系統中的 Nginx，不適用於其他容器中的 Nginx。

在沒有 `start-stop-daemon` 的其他情況下（例如 macOS 和 Windows），重新啟動會失敗，Nginx 維持原狀，直到您設定此選項。對於同一系統中的 Nginx，此時 **偏好設定** > **Nginx** 中的重新啟動命令顯示為 **未設定**。

在官方 Docker 映像檔中，此選項為空時等同於 `nginx -s stop`：映像檔內的處理程序管理器會重新啟動 Nginx。請勿在那裡設定會自行啟動 Nginx 的命令。

::: tip 透過 SSH 管理宿主機模式
在透過 SSH 管理宿主機模式下，非空的 `TestConfigCmd`、`ReloadCmd` 或 `RestartCmd` 會以 SSH 使用者身分透過 `/bin/sh -c` 在宿主機上執行。留空時，Nginx UI 會使用宿主機的 nginx 執行檔進行測試，並透過 systemd 或 launchd 重新載入或重新啟動。參見 [在 Docker 中管理宿主機 Nginx](manage-host-nginx-from-docker.md)。
:::

### StubStatusPort
- 類型：`uint`
- 預設值：`51820`
- 版本：`>= v2.0.0-rc.6`

此選項用於設定 Nginx stub status 模組的連接埠。stub status 模組提供了 Nginx 的基本狀態資訊，Nginx UI 使用這些資訊來監控伺服器的效能。

::: tip 提示
請確保您設定的連接埠未被其他服務佔用。
:::

## 監聽位址 {#listen-address}

這些選項用於設定 Nginx UI 產生的 `listen` 指令所綁定的位址，適用於預設網站範本、快速設定、啟用 HTTPS 時新增的 server、「啟用 TLS」開關以及 Ingress。您可以在 **偏好設定** > **Nginx** 中進行設定；當 Nginx 與 Nginx UI 執行在同一台機器上時，介面會列出網路介面的位址供選擇。

當主機有多個位址，且其他服務在其中一個位址上佔用了 80 或 443 連接埠時，這些選項非常有用。此時萬用的 `listen 443 ssl;` 會因 `Address already in use` 而綁定失敗，而 `listen 192.0.2.10:443 ssl;` 只佔用 Nginx 自己位址上的連接埠。

既有網站不會被修改：這些設定只作用於之後由 Nginx UI 產生的 server。

::: warning 警告
只要某個連接埠上仍有任一 server 監聽某一位址族的萬用位址（IPv4 為 `listen 443 ssl;`，IPv6 為 `listen [::]:443 ssl;`），Nginx 就只會為該連接埠和該位址族綁定萬用通訊端，並透過它處理該位址族的所有具體位址（參見 [`listen`](https://nginx.org/en/docs/http/ngx_http_core_module.html#listen) 的 `bind` 參數）。IPv4 與 IPv6 分別處理：殘留的 `listen 443 ssl;` 會繼續造成 IPv4 衝突，但不影響 `ListenIPv6`。因此，既有網站以及發行版內建的預設 server 也需要改用所設定的位址，例如 `listen 192.0.2.10:80;`。
:::

::: tip 提示
如果同一連接埠之前綁定在萬用位址上，Nginx 需要重新啟動（而非重新載入）才能套用新的綁定位址。
:::

### ListenIPv4
- 類型：`string`
- 預設值：空
- 環境變數：`NGINX_UI_NGINX_LISTEN_IPV4`
- 範例：`192.0.2.10`

產生的 `listen` 指令使用的 IPv4 位址，例如 `listen 192.0.2.10:80;` 和 `listen 192.0.2.10:443 ssl;`。留空時監聽所有 IPv4 位址：`listen 80;` 和 `listen 443 ssl;`。

### ListenIPv6
- 類型：`string`
- 預設值：空
- 環境變數：`NGINX_UI_NGINX_LISTEN_IPV6`
- 範例：`2001:db8::10`

產生的 `listen` 指令使用的 IPv6 位址，例如 `listen [2001:db8::10]:80;`。留空時監聽所有 IPv6 位址：`listen [::]:80;` 和 `listen [::]:443 ssl;`。

## 維護頁面 {#maintenance-page}

### MaintenanceDir
- 類型：`string`
- 預設值：`/etc/nginx/maintenance`
- 環境變數：`NGINX_UI_NGINX_MAINTENANCE_DIR`

此選項用於設定 Nginx UI 讀取自訂維護頁面模板的目錄。若留空，則使用 `/etc/nginx/maintenance`。

### MaintenanceTemplate
- 類型：`string`
- 環境變數：`NGINX_UI_NGINX_MAINTENANCE_TEMPLATE`
- 範例：`maintenance.html`

此選項用於為 Nginx UI 維護頁面選擇自訂 HTML 模板。您可以透過環境變數設定，也可以在 **偏好設定** > **Nginx** 中設定。

此設定只使用檔案名稱，設定值中的路徑部分會被忽略。Nginx UI 會依下列順序從維護目錄載入模板：

1. `<MaintenanceDir>/<網站名稱>.<檔案名稱>`，即該網站專屬的模板；
2. `<MaintenanceDir>/<檔案名稱>`，即所有網站共用的通用模板。

例如當 `MaintenanceTemplate=maintenance.html` 時，網站 `example.com` 會優先嘗試 `/etc/nginx/maintenance/example.com.maintenance.html`，找不到時降級為 `/etc/nginx/maintenance/maintenance.html`。

如果此選項為空、檔案不可讀或檔案內容為空，Nginx UI 將回退到內建維護頁面模板。

對於 Docker 部署，請將主機目錄掛載到維護目錄，並將模板檔案放在該目錄中：

```yaml
services:
  nginx-ui:
    image: uozi/nginx-ui:latest
    volumes:
      - ./maintenance:/etc/nginx/maintenance
    environment:
      - NGINX_UI_NGINX_MAINTENANCE_TEMPLATE=maintenance.html
```

### MaintenanceHost
- 類型：`string`
- 預設值：空
- 版本：`>= v2.6.0`
- 環境變數：`NGINX_UI_NGINX_MAINTENANCE_HOST`
- 範例：`http://192.0.2.20:9000`

此選項用於設定提供維護頁面的伺服器。留空時，Nginx 從本機上的這個 Nginx UI 實例取得頁面。如果 Nginx 需要透過其他位址存取 Nginx UI，例如兩者位於不同的容器中，請設定此選項。

取值由 `http://` 或 `https://`、主機名稱或 IP 位址以及選填的連接埠組成，不能包含路徑。

### MaintenanceBypassIP
- 類型：`string`
- 預設值：空
- 版本：`>= v2.6.0`
- 環境變數：`NGINX_UI_NGINX_MAINTENANCE_BYPASS_IP`
- 範例：`203.0.113.10`

網站處於維護模式時，來自該 IPv4 或 IPv6 位址的請求仍會存取原網站，方便您測試變更。僅支援單一位址。

## 容器控制 {#container-control}

在本節中，我們將會介紹 Nginx UI 中關於控制運行在另一個 Docker 容器中的 Nginx 服務的設定選項。

<Diagram name="two-containers" />

### ContainerName
- 類型：`string`
- 版本：`>= v2.0.0-rc.6`

此選項用於指定執行 Nginx 的 Docker 容器名稱。

如果此選項為空，Nginx UI 將控制本機或當前容器內的 Nginx 服務。

如果此選項不為空，Nginx UI 將控制執行在指定容器中的 Nginx 服務。

::: tip 提示
如果使用 Nginx UI 官方容器，想要控制另外一個容器裡的 Nginx，務必將宿主機內的 docker.sock 映射到 Nginx UI 官方容器中。

例如：`-v /var/run/docker.sock:/var/run/docker.sock`

Nginx UI 透過自身的檔案系統讀寫 Nginx 設定和日誌檔案。請將相同的設定和日誌目錄以相同路徑掛載到兩個容器中。設定目錄在 Nginx UI 容器中必須可寫，在 Nginx 容器中可以保持唯讀。對映 `docker.sock` 和設定 `ContainerName` 只會將狀態檢查和控制命令轉發到另一個容器，不會自動共用檔案或轉發業務流量。
:::

## 透過 SSH 控制宿主機 Nginx {#host-ssh-control}

對於 Nginx UI 執行在 Docker 容器中、而 Nginx 以原生方式安裝在宿主機上的部署場景，Nginx UI 提供了第三種控制模式，透過 SSH 執行命令，並使用 SFTP 或綁定掛載進行檔案 I/O。此模式支援 Linux systemd 服務與 macOS Homebrew launchd 服務。

### 限制 {#constraints}

::: warning 限制
- **僅限同一宿主機**：Nginx UI 容器與目標 nginx 程序必須在同一台實體機或虛擬機上。如需多主機管理，請參閱 [使用叢集節點管理多主機 Nginx](manage-multi-host-nginx-with-cluster.md)。
- Linux 上的 nginx 必須由 systemd 管理，並允許 SSH 使用者透過免密碼 `sudo -n` 呼叫一組受限指令。
- macOS 上的 nginx 必須作為 Homebrew 使用者服務執行；SSH 使用者必須是擁有 `homebrew.mxcl.nginx` 的登入使用者，且不會使用 sudo。
:::

### 快速開始 {#quick-start}

1. 在 Web 介面中，前往 **偏好設定** > **Nginx**，將 **Nginx 控制模式** 設為 **透過 SSH 連線的主機**，並開啟設定精靈。
2. 按照五步設定精靈操作（**SSH 目標**、**信任與測試**、**偵測平台**、**存取與安裝**、**驗證**）：選擇或產生金鑰對、信任主機金鑰並測試連線、偵測服務管理器和 nginx 路徑、選擇檔案存取模式並套用產生的容器與宿主機片段，然後執行驗證。
3. 所有檢查通過後，儲存設定。

也可以使用命令列：

```bash
nginx-ui host-setup print --host-address host.docker.internal:22 --host-user nginxui --access-mode sftp
nginx-ui host-setup test
```

### 設定欄位 {#configuration-fields}

這些設定項位於 `app.ini` 的 `[nginx]` 區段。`SbinPath` 自 v2.1.10 起可用，其餘自 v2.6.0 起可用。

| 設定項 | 描述 |
|---|---|
| `HostMode` | 設定為 `ssh` 以啟用此模式 |
| `HostAccessMode` | `sftp` 或 `mounted`。SSH 模式下必填：容器透過 SFTP 還是透過 bind mount 存取宿主機 nginx 檔案 |
| `HostKeySource` | `generated`、`existing` 或 `provided`：SSH 私鑰的來源。留空時，使用預設私鑰路徑視為 `generated`，其他路徑視為 `existing` |
| `HostAddress` | 遠端 `host:port` |
| `HostUser` | 宿主機上的 SSH 使用者 |
| `HostPrivateKeyPath` | 容器內的私鑰路徑。預設為 `/etc/nginx-ui/host_key` |
| `HostKnownHostsPath` | 容器內的 known_hosts 允許清單路徑。預設為 `/etc/nginx-ui/known_hosts` |
| `HostSudoPrefix` | 特權指令前綴。預設值為 `sudo -n`。使用 launchd 時不生效 |
| `HostServiceManager` | `systemd`（預設）或 `launchd` |
| `HostSystemdUnitName` | 預設為 `nginx.service` |
| `HostSystemctlPath` | 預設為 `/bin/systemctl` |
| `HostLaunchdService` | 預設為 `homebrew.mxcl.nginx` |
| `HostLaunchctlPath` | 預設為 `/bin/launchctl` |
| `HostConfigDir` | 宿主機側 nginx 設定目錄 |
| `HostLogDir` | 宿主機側 nginx 日誌目錄 |
| `SbinPath` | SSH 模式下選填：宿主機上的 nginx 執行檔。留空時，Nginx UI 會解析服務管理器的預設值（systemd 為 `/usr/sbin/nginx`，launchd 為 `/opt/homebrew/opt/nginx/bin/nginx`），並在儲存控制設定時寫入。產生的 sudoers 允許清單會精確比對解析後的路徑 |

另請參閱：[在 Docker 中管理宿主機 Nginx](manage-host-nginx-from-docker.md) 和 [使用叢集節點管理多主機 Nginx](manage-multi-host-nginx-with-cluster.md)。
