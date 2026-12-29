# 使用叢集節點管理多主機 Nginx

::: tip 建議方式
當您希望透過單一 Nginx UI 控制面板管理多台主機上的 nginx 時，請使用**叢集節點**功能，而不是宿主機 SSH 模式。
:::

## 如何選擇

| 需求 | host_via_ssh | 叢集節點 |
|---|---|---|
| 主機 A 上的容器管理主機 A 上的 nginx | ✓ | ✓（過於複雜） |
| 主機 A 上的容器管理主機 B 上的 nginx | ✗ | ✓ |
| 透過單一 Web 介面檢視多台主機的設定/日誌 | 否 | ✓ |
| 對等節點無法連線時各主機保持自主執行 | 否 | ✓ |

## 建議拓撲

```mermaid
flowchart TB
  accTitle: 一個主節點，每台主機各執行一個 Nginx UI
  accDescr: 瀏覽器開啟主節點。主節點透過 HTTP 或 HTTPS 把請求轉送到各對等節點的 Nginx UI。每個 Nginx UI 只管理本機的 Nginx。
  B["瀏覽器"] --> L
  subgraph H1["主機 A：主節點"]
    L["Nginx UI"]:::ui --> N1["Nginx"]
  end
  L -->|"HTTP(S)"| P1
  L -->|"HTTP(S)"| P2
  subgraph H2["主機 B：對等節點"]
    P1["Nginx UI"]:::ui --> N2["Nginx"]
  end
  subgraph H3["主機 C：對等節點"]
    P2["Nginx UI"]:::ui --> N3["Nginx"]
  end
```

| 層級 | 作用 | 說明 |
|---|---|---|
| 瀏覽器 | 開啟主節點的 Nginx UI | 日常操作只需要進入一個控制台 |
| 主節點 | 註冊對等節點並提供節點切換器 | 也可以管理本機 nginx |
| 對等節點 | 分別執行自己的 Nginx UI 實例 | 每個節點管理同一主機上的 nginx |
| 叢集聯邦 | 連接主節點與對等節點 | 請求會在目前選取的節點上執行 |

主節點不會透過 SSH 連線到其他主機，而是透過叢集節點連線轉發操作。如果某個節點以 Docker 方式執行 Nginx UI，並管理同一宿主機上的 nginx，請只在該節點上設定 [在 Docker 中管理宿主機 Nginx](./manage-host-nginx-from-docker)。

## 設定步驟

### 1. 在每台主機上安裝 nginx-ui

建議每個節點盡量使用相同的部署方式。原生 Linux 安裝可以執行：

```bash
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

也可以使用 Docker 部署。可參考 [安裝指令碼](./install-script-linux) 和 [快速開始](./getting-started#install-with-docker) 了解可用的安裝方式。

### 2. 複製每個對等節點的節點金鑰

登入對等節點的 Web 介面，進入 **偏好設定** > **節點**，複製 **節點金鑰**。

### 3. 在主節點上註冊對等節點

在 **節點** 頁面新增每個對等節點，請參閱[新增節點](./nodes-and-namespaces#add-a-node)。對於無人值守部署，可以透過 `app.ini` 或 Docker 環境變數設定：

::: code-group

```ini [app.ini]
[cluster]
Node = http://10.0.0.2:9000?name=host-b&node_secret=<host-b-secret>&enabled=true
Node = http://10.0.0.3:9000?name=host-c&node_secret=<host-c-secret>&enabled=true
```

```yaml [docker-compose.yml]
services:
  nginx-ui:
    environment:
      - NGINX_UI_CLUSTER_NODE=http://10.0.0.2:9000?name=host-b&node_secret=...&enabled=true,http://10.0.0.3:9000?name=host-c&node_secret=...&enabled=true
```

:::

### 4. 在 Web 介面中切換節點

側邊欄頂部的節點切換器會將後續所有操作路由到所選節點。每個操作都**在該節點本地執行**。主機之間不需要 SSH 通訊。對等節點的 Nginx UI 版本必須與主節點相同才能選取，請參閱[切換到節點](./nodes-and-namespaces#switch-to-a-node)。

## 同步到其他節點的網站和 Stream {#sites-and-streams-synced-to-other-nodes}

要將網站分組、定期複製或一次全部傳送，請使用[命名空間](./nodes-and-namespaces#create-a-namespace)。

儲存、刪除、重新命名、啟用或停用網站或 Stream 時，變更也會傳送到它自己的同步節點，以及所屬命名空間的同步節點。網站的維護模式也是如此。Nginx UI 會以通知回報每個節點的結果。

- 已停用的節點會被略過，且不傳送通知。停用期間的變更之後不會補送，因此啟用節點後，請重新儲存該網站或 Stream；刪除、重新命名等其他變更，請在該節點上再執行一次。
- 已停用的節點仍是同步節點。只要它處於選取狀態，節點清單就會顯示它，並帶有 **停用** 標籤。取消勾選即可移除；要選取已停用的節點，請先啟用它。
- 名稱可以包含空格、`+`、`?`、`#`、`%` 和非 ASCII 字元。包含完整跳脫序列的名稱（例如 `a%20b.conf`）不會同步，因為節點會把它讀成 `a b.conf`，此時會有通知回報錯誤。如需同步，請重新命名該檔案後再儲存一次，因為這次重新命名本身也不會傳送。

## 同步到其他節點的設定檔和憑證 {#configuration-files-and-certificates-synced-to-other-nodes}

儲存設定檔時，也會將它傳送到它的同步節點，以及為其所在目錄設定的同步節點。重新命名會傳送到該檔案自己的同步節點，刪除會傳送到對話框中選取的節點。儲存、簽發或續期憑證時，憑證會傳送到它自己的同步節點，以及載入該憑證的網站和 Stream 的同步節點。Nginx UI 會以通知回報每個節點的結果。

已停用的節點會被略過，且不傳送通知。停用期間的變更之後不會補送。它仍會作為同步節點保持選取，並帶有 **停用** 標籤。啟用節點後：

- 重新儲存該設定檔；刪除或重新命名請在該節點上再執行一次。
- 重新儲存或續期該憑證，否則節點要到下一次自動續期時才會收到。

## 為對等節點簽發 DNS-01 憑證

DNS-01 外掛只需要安裝在主節點上。在節點切換器中選取某個對等節點後，網站編輯器的憑證對話框會提供 **DNS 驗證**：**在主節點**，這也是預設選項。此時主節點會：

- 使用自己的 DNS 認證資訊驗證網域，認證資訊不會離開主節點；
- 將憑證傳送到對等節點，由那裡的網站載入；
- 負責續期，並將每次續期後的憑證傳送到對等節點；如果當時對等節點已停用則不傳送，請在啟用後重新續期。

在主節點的憑證清單中，這些憑證帶有 **用於 &lt;節點&gt;** 標籤。刪除後主節點會停止續期；對等節點上的檔案預設保留，也可以選擇一併刪除，但如果對等節點的設定仍在載入這些檔案，則會保留。

選擇 **在本節點** 時，使用對等節點自己的外掛與 DNS 認證資訊進行驗證。直接登入對等節點時只有這一種方式，缺少外掛時對話框會提示安裝。對等節點需要執行能夠接收此類憑證的版本。

## 叢集與 host_via_ssh 組合使用

您可以讓每個叢集對等節點在內部執行 host_via_ssh。在這種佈局中，容器只管理本機 nginx，跨主機協調由叢集聯邦處理。

另請參閱：

- [Cluster 設定參考](./config-cluster)
- [在 Docker 中管理宿主機 Nginx](./manage-host-nginx-from-docker)
