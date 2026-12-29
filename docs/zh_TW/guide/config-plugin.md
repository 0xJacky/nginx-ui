# Plugin

- 版本：`>= v3.0.0`

外掛為 Nginx UI 增加功能，例如 DNS-01 憑證所需的 DNS 服務商。外掛在 **系統 > 外掛** 中管理，本節的選項顯示在 **偏好設定 > 外掛** 中。安裝和管理外掛的步驟，請參閱[外掛](./plugins)。如何撰寫外掛，請參閱[外掛開發指南](/zh_TW/plugin/overview)。

<span id="installing-plugins"></span>

## 安裝外掛

外掛可以透過以下方式安裝：

- 從外掛頁面的 **市集** 分頁安裝；
- 透過 **從檔案安裝** 上傳安裝套件（`.tar.gz`），或執行 `nginx-ui plugin install <安裝套件>`；
- 離線安裝：把安裝套件複製到外掛目錄下的 `packages` 目錄（預設為 `<設定目錄>/plugins/packages`）。Nginx UI 下次啟動時，如果安裝套件的版本比已安裝的版本新，就會安裝它，然後把安裝套件移到 `packages/installed`。

要為無法連上網際網路的節點準備安裝套件，可以在能連上外掛市集的機器上執行 `nginx-ui plugin fetch <外掛 ID> --platform <os>-<arch>`，例如 `--platform linux-amd64`。使用 `--platform all` 會下載所有平台的安裝套件。

每個安裝套件都帶有簽章，簽署者決定了它的信任等級：

| 等級 | 簽署者 | 安裝條件 |
| --- | --- | --- |
| `official` | Nginx UI 專案 | 直接安裝 |
| `verified` | 專案認可的合作夥伴 | 直接安裝 |
| `community` | 外掛作者 | 開啟 [AllowCommunityPlugins](#allowcommunityplugins) 時，確認後安裝 |
| `unsigned` | 無簽章或未知金鑰 | 僅在 [DeveloperMode](#developermode) 下可以安裝 |

安裝對話框會列出外掛要求的權限，安裝即表示核准。之後的版本如果要求更多權限，會保持停用，直到您核准。詳見 [簽章與信任](/zh_TW/plugin/signing)。

<span id="marketplace-requests"></span>

## 外掛市集請求

外掛市集是一個線上目錄，使用它代表 Nginx UI 會向網際網路送出請求，其中一部分在背景進行。新安裝的實例在管理員閱讀說明並允許之前，不會送出其中任何請求。

### 連線到哪些位址

- 外掛目錄：官方目錄 `https://plugins.nginxui.com/v1/index.json`，以及 [MarketplaceSources](#marketplacesources) 中的每個目錄。Nginx UI 還會讀取官方目錄旁的 `partners.json` 及其簽章，也就是合作夥伴簽署金鑰清單。
- 目錄中列出的外掛說明（readme）和安裝套件位址。官方目錄的這些檔案託管在 GitHub 上。Nginx UI 透過 [GithubProxy](./config-http.md#githubproxy) 取得 GitHub 上的檔案，該選項為空時使用 `https://cloud.nginxui.com/`；代理拒絕請求時改為直接連線到 GitHub。
- 開啟外掛市集時，您的瀏覽器會直接從目錄所在的主機、`plugin-media.nginxui.com`、外掛安裝套件所在的主機和 GitHub 載入外掛圖示和螢幕截圖。外掛的說明和版本說明還可能顯示來自作者所選任意主機的圖片。這些載入由您的瀏覽器發起，因此對方能看到瀏覽器的 IP 位址，並透過 Referer 看到此 Nginx UI 的位址。

### 何時送出

- Nginx UI 啟動約 5 分鐘後，以及此後每天一次：重新整理目錄、檢查已安裝外掛的更新；開啟 [AutoUpdate](#autoupdate) 時還會安裝這些更新。
- Nginx UI 啟動時以及每天一次：重新整理合作夥伴金鑰清單；有憑證使用 DNS-01 而 [DNS-01 外掛](#dns-01-外掛) 缺少時安裝該外掛；更新在 Nginx UI 升級後無法執行的 `official` 外掛。
- 當您開啟外掛頁面或其中的市集分頁、檢視外掛、安裝或更新外掛、測試目錄位址，或把外掛同步到叢集節點時。
- 外掛的同步策略為 `auto` 時，每當有節點落後（每 10 分鐘檢查一次）：節點會從外掛市集安裝該外掛；安裝失敗時，主控節點會讀取目錄，並可能下載適用於該節點平台的安裝套件。

### 請求帶有什麼

這些請求只是一般的檔案下載：透過 HTTPS 送出的 GET 請求。只有當您用 `http://` 設定了目錄或 [GithubProxy](./config-http.md#githubproxy) 位址，或開啟了 [AllowInsecureDownloadURL](#allowinsecuredownloadurl) 後下載時，才會使用明文 HTTP。Nginx UI 不會附加實例 ID、帳號或已安裝外掛的清單。與任何請求一樣，伺服器能看到您的公用 IP 位址；下載安裝套件時，伺服器還能看到請求的是哪個外掛的哪個版本。

### 您的選擇

在新安裝的實例上，第一位登入的管理員會被詢問一次。在此之前不會送出任何請求，背景工作也不會。

- **允許**：外掛市集依照上面的說明運作。
- **不允許**：這會關閉 [MarketplaceEnabled](#marketplaceenabled)。Nginx UI 不再送出上述任何請求，讀取目錄的 API 端點會回傳錯誤 `plugin marketplace is disabled`。仍然可以透過安裝套件檔案和離線 `packages` 目錄安裝外掛。使用 DNS-01 的憑證需要 DNS-01 外掛：官方 Docker 映像檔已內建該外掛，其他安裝方式需要透過檔案安裝。

答覆儲存在 [MarketplaceConsent](#marketplaceconsent) 中。您可以隨時在 **偏好設定 > 外掛** 中變更。允許請求時，關閉 **啟用市集** 開關會立即停止這些請求。不允許請求時，該開關為唯讀：開關下方 **市集請求** 一列中的 **檢視並決定** 會顯示這份說明，在其中允許請求後開關隨之開啟。儲存設定永遠不會變更該開關或答覆，無論請求中送出了什麼，因此在其他管理員答覆之前載入的頁面無法撤銷該答覆。只有登入 Web 介面的管理員可以答覆。服務權杖不能答覆，也不能變更該開關。

在 Nginx UI 開始詢問之前就已在執行的實例會維持原有行為，它所依賴的功能不會中斷。這類實例會把這份說明顯示一次，作為一則可以關閉的提示。

外掛市集已關閉的實例維持關閉，也不會被詢問。在更早的版本中，即使外掛市集已關閉，開啟市集分頁、檢視外掛、檢查更新或測試目錄位址時仍會讀取目錄；現在該開關也會阻止這些請求，市集分頁會提示市集已關閉。外掛市集已關閉的主控節點在向節點推送外掛前，無法透過目錄檢查該版本是否已被撤回。

對於無人值守的部署，可以設定 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true`，不經詢問即允許這些請求；或設定 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=false` 關閉外掛市集。只要還沒有管理員答覆，該變數就算作答覆，即使它先前為 `false`。管理員已在 Web 介面中選擇不允許時，它不會推翻這個選擇：外掛市集會維持關閉，直到管理員在 **偏好設定 > 外掛** 中允許這些請求。只有環境變數算作答覆。`app.ini` 中的 `MarketplaceEnabled = true` 不算，因為這個預設值是 Nginx UI 自己寫入檔案的。

在叢集中，每個節點都有自己的答覆，因為每個節點各自送出請求。尚未答覆的節點，在您選取它後，會在其外掛頁面的市集分頁顯示這個問題。只要主控節點擁有適用於該節點平台的安裝套件，向這類節點同步外掛仍然可用：主控節點會直接推送安裝套件，而不是讓節點自行下載。

`nginx-ui plugin fetch` 和 `nginx-ui plugin marketplace list` 指令在每次執行時都會連線到目錄，與答覆無關：執行指令本身就是發起請求。

<span id="dns-01-plugin"></span>

## DNS-01 外掛

從 v3.0.0 起，DNS-01 憑證使用的 DNS 服務商不再內建在 Nginx UI 中，而是由官方外掛 `com.nginxui.dns01` 提供，安裝後約佔用 60 MB。

當有憑證使用 DNS-01 驗證而該外掛尚未安裝時，Nginx UI 會在啟動時以及每天自動安裝它。安裝套件依序從離線 `packages` 目錄、[BundledDir](#bundleddir) 和外掛市集取得，且只接受 `official` 等級的安裝套件。官方 Docker 映像檔內建了該外掛，容器首次啟動時會自動安裝並啟用。

只有在[允許外掛市集請求](#外掛市集請求)時才會使用外掛市集。在尚無人答覆的新安裝實例上，或外掛市集已關閉時，不會下載該外掛：憑證頁面會提示缺少 DNS-01 外掛，從那裡安裝時會先詢問是否允許。

解除安裝該外掛後，除非仍有憑證需要 DNS-01，否則不會被重新安裝。

<span id="recursive-dns-servers"></span>

### 遞迴 DNS 伺服器

該外掛有自己的設定項 **遞迴 DNS 伺服器**，位於 系統 → 外掛 中該外掛的「設定」分頁。它取代了已棄用的 [RecursiveNameservers](./config-cert.md#recursivenameservers) 選項，外掛首次安裝時會把該選項的值複製過來。

外掛在兩處使用這些伺服器：

- 建立驗證記錄之前，尋找網域所在的 DNS 區域（自外掛 1.0.2 起）；
- 憑證開啟「檢查公共解析伺服器」時，檢查記錄是否可見。

留空時，外掛使用作業系統的解析伺服器。區域的判定方式是：從 `_acme-challenge.<網域>` 逐級向上查詢，第一個由解析伺服器回傳 SOA 記錄的名稱即為區域。如果內部網路存在內部（分離解析）DNS 區域，例如 `sub.example.com`，系統解析伺服器會對該區域作出回應，外掛隨後就會向 DNS 服務商請求一個它並未代管的區域，並回報類似「zone could not be found」或「This service does not exist」的錯誤。

遇到這種情況，請填寫公共解析伺服器，例如 `1.1.1.1:53` 和 `8.8.8.8:53`，這樣區域查找得到的就是 DNS 服務商代管的區域。

## Enabled

- 類型：`boolean`
- 預設值：`true`

整個外掛系統的開關。關閉後會停止所有外掛，並隱藏外掛相關頁面。

## Dir

- 類型：`string`
- 預設值：`app.ini` 所在目錄下的 `plugins`

已安裝外掛以及離線安裝用的 `packages` 目錄所在的目錄。在官方 Docker 映像檔中為 `/etc/nginx-ui/plugins`，位於 `/etc/nginx-ui` 磁碟區內。此選項只能在 `app.ini` 中或透過環境變數設定。

## BundledDir

- 類型：`string`
- 預設值：空

發行版隨程式附帶的唯讀外掛安裝套件目錄。每個節點會安裝並啟用其中的外掛一次，並在附帶的安裝套件較新時升級。被解除安裝的附帶外掛不會再次出現。此目錄只會安裝 `official` 等級的安裝套件。官方 Docker 映像檔將其設定為 `/usr/local/share/nginx-ui/plugins`。此選項只能在 `app.ini` 中或透過環境變數設定。

## DefaultSyncPolicy

- 類型：`string`
- 預設值：`manual`
- 可選值：`manual`、`auto`

新安裝外掛的叢集同步策略。`auto` 會讓子節點保持安裝該外掛，並保持版本和啟用狀態一致。

自動同步和手動 **同步至節點** 都會略過已停用的節點。如果為外掛選取的節點全部已停用，則不會同步到任何節點，也不會改為同步到所有節點。使用 `auto` 時，節點啟用後會在 10 分鐘內補齊；使用 `manual` 時，請重新同步該外掛。

## MarketplaceEnabled

- 類型：`boolean`
- 預設值：`true`

開啟外掛市集。關閉後 Nginx UI 不送出任何[外掛市集請求](#外掛市集請求)，只能透過檔案和離線目錄安裝外掛。

外掛市集還需要一個允許其請求的答覆，見 [MarketplaceConsent](#marketplaceconsent)。在 **偏好設定 > 外掛** 中，此開關跟隨該答覆：允許請求會開啟它，不允許會關閉它，儲存設定不會改變它。`app.ini` 和環境變數仍然可以設定它。

## MarketplaceConsent

- 類型：`string`
- 預設值：空
- 可選值：`pending`、`accepted`、`declined`、`implied`、`acknowledged`

對[外掛市集請求](#外掛市集請求)這個問題的答覆。它由 Nginx UI 儲存，通常不需要自行設定：

| 值 | 意義 | 是否送出請求 |
| --- | --- | --- |
| `pending` | 尚無人答覆：新安裝的實例，或外掛市集原本就已關閉的實例。 | 否 |
| `accepted` | 管理員已允許，或在無人答覆時設定了 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true`。 | 是 |
| `declined` | 管理員不允許：在詢問時選擇不允許，或關閉了開關。 | 否 |
| `implied` | 實例在 Nginx UI 開始詢問之前就已在執行，提示尚未關閉。 | 是 |
| `acknowledged` | 與 `implied` 相同，提示已關閉。 | 是 |

只有同時開啟 [MarketplaceEnabled](#marketplaceenabled) 時才會送出請求。缺少此項時，Nginx UI 會在下次啟動時決定它的值：外掛市集已關閉或實例為新安裝時為 `pending`，已使用過的實例為 `implied`，設定了 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true` 的新安裝實例為 `accepted`。公開展示站為 `acknowledged`。其他任何值都視為 `pending`。

此選項只能在 `app.ini` 中或透過對應的環境變數設定。環境變數在每次啟動時都會覆寫 `app.ini`，包括管理員在 Web 介面中給出的答覆。還原備份時會保留本節點已儲存的值，完整還原也是如此，因此對於尚未允許這些請求的節點，還原不會允許它們。尚未答覆的節點仍會等待答覆；已選擇不允許的節點在備份開啟 [MarketplaceEnabled](#marketplaceenabled) 時會再次被詢問。只有本節點沒有儲存值時，完整還原才會採用備份中的值。

## MarketplaceSources

- 類型：`[]string`
- 預設值：空

額外外掛目錄的 URL，依合併順序排列。官方目錄 `https://plugins.nginxui.com/v1/index.json` 一律會被讀取，並排在其他目錄之前。目錄來源在外掛頁面的市集分頁中管理。

## TrustedPublicKeys

- 類型：`[]string`
- 預設值：空

可信發布者的 minisign 公鑰，每一項後面可以加上一個空格和發布者名稱。使用這些金鑰簽署的安裝套件以 `community` 等級安裝，上傳或複製到離線目錄的安裝套件也是如此。在偏好設定中顯示為 **可信發布者**。

## AllowCommunityPlugins

- 類型：`boolean`
- 預設值：`true`

允許安裝 `community` 等級的外掛，每次安裝前都需要確認。

## AllowUploads

- 類型：`boolean`
- 預設值：`true`

允許安裝透過瀏覽器或命令列上傳的安裝套件。

## AutoUpdate

- 類型：`boolean`
- 預設值：`false`

在要求的權限不變時，自動更新 `official` 和 `verified` 等級的外掛。

## AllowInsecureDownloadURL

- 類型：`boolean`
- 預設值：`false`

接受明文 `http` 的目錄位址和下載位址。僅用於可信網路中的私有目錄。

## DeveloperMode

- 類型：`boolean`
- 預設值：`false`

允許從任何來源安裝未簽章的外掛。僅在開發外掛時開啟，切勿在正式環境節點上使用。

## MemoryLimitMB

- 類型：`int`
- 預設值：`0`（不限制）

每個外掛程序的記憶體上限，單位 MiB。外掛自身要求的上限較小時，以外掛的為準。僅在使用 cgroup v2 的 Linux 上生效。

## CPUPercent

- 類型：`int`
- 預設值：`0`（不限制）

每個外掛程序的 CPU 上限，以單一核心的百分比表示：`100` 即一個核心。外掛自身要求的上限較小時，以外掛的為準。僅在使用 cgroup v2 的 Linux 上生效。

## CgroupRoot

- 類型：`string`
- 預設值：`/sys/fs/cgroup`

執行資源限制所用的 cgroup v2 掛載點。每個外掛對應 `<CgroupRoot>/nginx-ui/plugins/<id>`。此選項只能在 `app.ini` 中或透過環境變數設定。
