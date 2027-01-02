# 升級 Nginx UI

可以在 Web 介面中升級，也可以使用安裝 Nginx UI 時所用的工具升級。如果從 v2 升級，請先閱讀[升級到 v3](./upgrade-v3)。

## 升級之前 {#before-you-upgrade}

1. 閱讀發行說明。**升級** 頁面會在版本下方顯示它。
2. [建立備份](./backup-restore#create-a-backup)，並儲存安全代碼。
3. 停止 Nginx UI，再複製一份存放 `app.ini` 和資料庫的目錄。[退回舊版本](#roll-back)時需要它。

   | 安裝方式 | 目錄 |
   | --- | --- |
   | Docker | 掛載到 `/etc/nginx-ui` 的磁碟區 |
   | Linux 安裝指令碼 | `/usr/local/etc/nginx-ui`，OpenWrt 上為 `/etc/nginx-ui` |
   | 其他 | `app.ini` 所在目錄 |

4. 使用叢集時，請安排升級所有節點。版本不同的節點無法[切換](./nodes-and-namespaces#switch-to-a-node)。

::: warning
官方 Docker 映像檔在同一個容器中執行 Nginx 和 Nginx UI，取代容器期間網站無法存取。使用其他方式時只會重新啟動 Nginx UI，網站不受影響。
:::

## 選擇升級方式 {#choose-a-method}

| 安裝方式 | 升級方式 |
| --- | --- |
| Linux 安裝指令碼 | [Web 介面](#upgrade-in-the-web-interface)或[指令碼](#linux-install-script) |
| Docker，已掛載 Docker socket | [Web 介面](#upgrade-in-the-web-interface)或[新映像檔](#docker) |
| Docker，未掛載 socket | 只能使用[新映像檔](#docker) |
| Kubernetes | [Helm](#other-installations) |
| Homebrew、WinGet、OpenWrt 套件 | [套件管理員](#other-installations) |

## 在 Web 介面中升級 {#upgrade-in-the-web-interface}

需要管理員帳號，並且伺服器能直接或透過 [GithubProxy](./config-http#githubproxy) 存取 GitHub。

1. 開啟 **系統** > **升級**。選取其他節點時不顯示此頁面，請先切換回 **本機**。
2. 選擇 **通道**。
3. 點選 **升級**。已是最新版本時，按鈕顯示為 **重新安裝**；在開發通道上顯示為 **安裝**。
4. 如果帳號啟用了雙重驗證，請完成驗證。
5. 等待頁面以新版本重新載入。

具體過程取決於安裝方式：

- **執行檔。** Nginx UI 下載發行版，檢查簽章和摘要，取代自己的執行檔並重新啟動。執行 Nginx UI 的使用者必須能寫入該檔案所在的目錄。
- **Docker，已掛載 socket。** Nginx UI 拉取帶有新版本標籤的 `uozi/nginx-ui` 映像檔，停止容器，再以相同的名稱、磁碟區、網路和其他選項啟動新容器。如果新容器無法啟動，會重新啟動舊容器。

::: warning 未掛載 socket 的 Docker
如果容器中沒有 `/var/run/docker.sock`，或設定了 `NGINX_UI_IGNORE_DOCKER_SOCKET=true`，Web 介面只會取代容器內的程式，重新建立容器後改動就會遺失。請改為拉取新映像檔。
:::

## 發布通道 {#release-channels}

| 通道 | 獲得的版本 |
| --- | --- |
| **穩定** | 最新正式版，正式環境請使用它 |
| **預先發布** | 最新預先發布版；如果正式版更新，則為正式版 |
| **Dev** | 開發分支的最新建置，可能不穩定 |

Nginx UI 會記住上次升級使用的通道，參閱 [UpgradeChannel](./config-node#upgradechannel)。

## 升級多個節點 {#upgrade-several-nodes}

1. 先升級主節點。
2. 開啟 **節點**，勾選節點。
3. 點選 **升級**，選擇通道，然後點選 **執行**。

節點會逐個升級。如果某個節點失敗，日誌會顯示原因，並繼續升級下一個。每個節點按自己的安裝方式升級，因此上面關於 Docker 的說明同樣適用。

## Docker

使用 Docker Compose：

```shell
docker compose pull nginx-ui
docker compose up -d nginx-ui
```

使用 `docker run` 時，拉取映像檔，刪除容器，再用相同的選項重新啟動：

```shell
docker pull uozi/nginx-ui:latest
docker stop nginx-ui
docker rm nginx-ui
docker run -dit --name=nginx-ui ... uozi/nginx-ui:latest
```

資料儲存在 `/etc/nginx` 和 `/etc/nginx-ui` 的磁碟區中。刪除容器之前，請確認兩者都已掛載。

如果使用 Compose，並且之前在 Web 介面中升級過，請在下次執行 `docker compose up` 之前先拉取映像檔。Web 介面按版本號拉取映像檔，本機的 `latest` 可能更舊。

## Linux 安裝指令碼 {#linux-install-script}

再次執行安裝指令即可。它會取代程式，並保留您的設定：

```shell
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

要使用其他通道或已下載的檔案，參閱[安裝指令碼](./install-script-linux)。

## 其他安裝方式 {#other-installations}

| 安裝方式 | 指令 |
| --- | --- |
| [Homebrew](./install-homebrew) | `brew upgrade nginx-ui`，然後 `brew services restart nginx-ui` |
| [WinGet](./install-winget) | `winget upgrade nginx-ui` |
| [OpenWrt](./install-openwrt) | `apk update`，然後 `apk upgrade nginx-ui` |
| [Kubernetes](./install-kubernetes) | `helm repo update nginx-ui`，然後 `helm upgrade nginx-ui nginx-ui/nginx-ui --namespace nginx-ui --reuse-values` |

## 外掛的舊訊息 {#old-messages-of-plugins}

在此變更之前，外掛傳回的錯誤訊息可能包含其設定中的密鑰。升級後首次啟動時，Nginx UI 會從已儲存的訊息中移除外掛傳回的文字，包括備份、憑證、DDNS、黑名單、服務探索、Ingress 和外掛的最近錯誤，以及簽發日誌、部署歷史和通知。狀態和時間會保留，Nginx UI 自身的訊息也會保留，但同一則訊息中位於外掛文字之後的內容會一併移除。如果還原舊版本的備份，下次啟動時也會清理其中的訊息。

有些訊息無法判斷來源，例如外掛自行傳送的通知，或者已重新命名、已刪除或不再使用該外掛的網站的告警。對於這些訊息，Nginx UI 只會尋找目前設定中看起來像密鑰的值，舊的密鑰可能仍會保留。如果無法單獨移除密鑰，則移除整則訊息。對於目前由外掛檢查的網站，舊告警中的失敗原因會全部移除，包括內建檢查給出的原因。

以下副本無法由 Nginx UI 清理：

- 磁碟上的日誌檔案
- 已傳送到其他服務的通知
- 既有的備份
- 與助理的對話

如果在其中發現密鑰，請先在所屬的服務中更換，再在 Nginx UI 中填寫新的密鑰。

## 服務權杖的備份 {#backups-of-service-tokens}

用服務權杖建立的備份現在不包含本安裝的認證資訊，例如節點金鑰和 `[crypto]` 中的 `Secret`。還原時保留目前值。參閱[服務權杖建立的備份](./config-backup#backups-made-with-a-service-token)。

- 如果你的自動化用權杖備份，請另外妥善儲存一份 `[crypto]` 區段。沒有它，已儲存的認證資訊無法帶到新伺服器。
- 升級前已有的備份任務保持不變。如果某個任務是服務權杖建立的，請編輯它並開啟 **省略認證資訊**。
- 已有的備份不會改變，仍然包含這些認證資訊，請繼續限制對它們的存取。
- 在叢集中請升級所有節點，先升級接收請求的節點。服務權杖無法在較舊的節點上建立或變更備份任務。

## 資料檔案權限與服務權杖設定存取 {#data-file-permissions-and-service-token-configuration-access}

Nginx UI 現在將其自身的資料檔案限制為僅執行服務的使用者可讀，並將其與服務權杖的設定操作隔離。

- 在 Linux 和 macOS 上，新建的資料庫（`database.db`、`inspect.db` 及其 WAL/SHM/journal 輔助檔案）、本機備份、金鑰檔案和 `app.ini` 均以僅擁有者可讀寫的權限（`0600`）建立，既有檔案會在啟動時自動收緊權限。如果某些檔案無法修改權限（例如唯讀掛載或歸屬其他使用者），Nginx UI 會記錄警告並繼續啟動。
- 服務權杖（`api:read`、`api:write`、`mcp:read`、`mcp:write`）無法再透過設定介面、MCP 或 Nginx 日誌檢視介面讀取 Nginx UI 的資料檔案及放置在 Nginx 設定目錄中的副本，也無法儲存或啟用透過 `root` 或 `alias` 指令指向 Nginx UI 資料目錄的設定（在資料目錄之外具有固定目錄前綴且僅使用 `$host` 等內建主機/伺服器變數的寫法仍然允許）。互動式管理員不受影響。
- 在叢集中請先升級所有節點，再使用服務權杖在遠端節點上儲存或啟用 Nginx 設定，或即時檢視遠端節點的 Nginx 日誌串流。

## 退回舊版本 {#roll-back}

新版本可能會更改資料庫，而且無法轉換回去。因此退回舊版本時，需要同時使用升級前複製的資料。

1. 停止 Nginx UI。
2. 用您的副本取代 `app.ini` 所在的目錄。升級後在 Nginx UI 中做的改動會遺失。
3. 安裝舊版本：
   - **Docker**：把映像檔改為舊版本，例如 `uozi/nginx-ui:v3.4.0`，然後重新建立容器。
   - **Linux 安裝指令碼**：從 [GitHub 發布頁面](https://github.com/0xJacky/nginx-ui/releases)下載與您的架構對應的舊版本壓縮檔，然後執行

     ```shell
     bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --local ./nginx-ui-linux-64.tar.gz
     ```

4. 啟動 Nginx UI，在 **系統** > **關於** 中檢查版本。

::: warning
不支援使用者角色的舊版本會把所有使用者都當作管理員。退回到這類版本之前，請先停用[唯讀使用者](./user-roles#things-to-know)。
:::

## 疑難排解 {#troubleshooting}

| 提示 | 處理方法 |
| --- | --- |
| update already in progress | 等待正在進行的升級結束 |
| permission denied | 執行 Nginx UI 的使用者無法寫入程式目錄。請用安裝指令碼或套件管理員升級 |
| release signature is missing 或 invalid | 下載不完整，或內容在途中被更改。檢查 GithubProxy，然後重試 |
| upgrader core platform is unsupported | 沒有適用於該系統的建置。請使用其他安裝方式 |
| 無法驗證升級 | 新版本在 5 分鐘內沒有回應。檢查服務或容器及其日誌 |
| failed to pull image | Docker 主機無法存取映像檔登錄庫。請手動拉取映像檔 |

## 相關內容 {#related}

- [升級到 v3](./upgrade-v3)
- [備份與還原](./backup-restore)
- [節點與命名空間](./nodes-and-namespaces)
