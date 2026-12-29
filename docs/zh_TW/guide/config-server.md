# Server

`app.ini` 的 `[server]` 區段用於設定 Nginx UI 伺服器的位址、協定和各項限制。

**偏好設定** > **伺服器** 會顯示這些設定，您可以在那裡修改 HTTPS、HTTP/2、HTTP/3 和憑證。其他選項請在 `app.ini` 中或透過[環境變數](./env#server)設定，然後重新啟動 Nginx UI。

## Host
- 類型：`string`
- 版本：`>= v2.0.0-beta.37`
- 預設值：空，表示監聽所有網路介面
- 範例：`127.0.0.1`

Nginx UI 監聽的位址。如果只允許同一台機器上的反向代理存取 Nginx UI，請設為 `127.0.0.1`。

## Port
- 類型：`uint`
- 版本：`>= v2.0.0-beta.37`
- 預設值：`9000`

Nginx UI 監聽的連接埠。如果連接埠已被其他服務佔用，請修改此選項。

## Unix 網域通訊端 {#unix-domain-socket}

如需只監聽 Unix 網域通訊端而不監聽 TCP，請在 **`[listener]` 區段**中設定 `UnixSocket`。此選項自 v2.7.0 起可用。

```ini
[listener]
UnixSocket = /run/nginx-ui/nginx-ui.sock
```

對應的環境變數為 `NGINX_UI_LISTENER_UNIX_SOCKET`。

- 留空（預設）時，繼續使用 `[server]` 區段的 `Host` 和 `Port`。
- 設定其他值時會取代 TCP 監聽。該值必須是絕對路徑，且只能包含字母、數字和 `/ . _ - + @ ~`，因為 Nginx UI 會把它寫入產生的 Nginx 設定。
- Windows 不支援 Unix 通訊端，`EnableH3` 需要 UDP，也不能與它同時使用。設定了通訊端時，設定頁面會拒絕啟用 HTTP/3。
- `EnableHTTPS` 對通訊端同樣有效。此時內建的 Nginx UI 範本和維護設定會使用 `https://unix:`。

### SocketMode

- 類型：`string`
- 預設值：`0666`

通訊端的八進位權限（環境變數 `NGINX_UI_LISTENER_SOCKET_MODE`）。用戶端需要寫入權限才能連線，而反向代理通常以其他使用者（例如 `nginx`）執行，因此預設允許所有使用者連線。如需限制存取，請設定更嚴格的權限，例如 `0660`，並限制上層目錄的擁有者和權限。

啟動 Nginx UI 之前請先建立上層目錄。使用 systemd 時，可以由 `RuntimeDirectory=nginx-ui` 管理。啟動時，Nginx UI 會刪除異常結束後殘留的通訊端檔案；如果通訊端仍在使用中，或該路徑是一般檔案，Nginx UI 將無法啟動。

平滑重新啟動期間通訊端保持開啟。如需修改通訊端路徑，或在 TCP 與通訊端之間切換，請完全停止 Nginx UI 後再啟動：平滑重新啟動後它會繼續使用原來的監聽方式，並記錄一則警告日誌。

反向代理的 location 可以這樣寫：

```nginx
location / {
    proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;
}
```

請求標頭和 WebSocket 的設定請參考 [Nginx 代理範例](./nginx-proxy-example)。Nginx UI 信任所有連線到該通訊端的處理程序所轉發的用戶端 IP 請求標頭，因此只應允許可信任的本機處理程序存取，並讓反向代理覆寫這些請求標頭。沒有攜帶轉發請求標頭的用戶端視為 `127.0.0.1`。

## RunMode

- 類型：`string`
- 支援的值：`release`、`debug`
- 預設值：`release`（v3.2.0 及更早版本為 `debug`）

執行模式決定 Nginx UI 記錄多少日誌，以及遇到意外錯誤時回傳什麼內容。升級不會改變 `app.ini` 中已有的值。

| 模式 | 日誌 | 遇到意外錯誤時的回應 |
|---|---|---|
| `release` | `Info` 及以上級別 | `Server Error`，詳細資訊見日誌 |
| `debug` | 所有級別，以及每條 SQL 及其執行時間和呼叫者 | 錯誤原文 |

日誌級別按嚴重程度遞增依序為 `Debug`、`Info`、`Warn`、`Error`、`Panic` 和 `Fatal`。

## EnableHTTPS

- 類型：`bool`
- 預設值：`false`

啟用後，Nginx UI 在其連接埠上提供 HTTPS，不再提供 HTTP。此選項需要同時設定 `SSLCert` 和 `SSLKey`。在 **偏好設定** 中修改後，Nginx UI 會重新啟動。

如果 Nginx UI 前面的反向代理已經終止 TLS，則不需要啟用此選項。

## SSLCert

- 類型：`string`
- 範例：`/etc/nginx/ssl/nginx-ui.example.com/fullchain.cer`

`EnableHTTPS` 所用憑證檔案的路徑。您可以在 **偏好設定** > **伺服器** 中選擇一個已管理的憑證。設定頁面只接受 Nginx 設定目錄中的檔案。

## SSLKey

- 類型：`string`
- 範例：`/etc/nginx/ssl/nginx-ui.example.com/private.key`

與 `SSLCert` 對應的私鑰檔案路徑。

## EnableH2

- 類型：`bool`
- 預設值：`false`

此選項用於啟用 HTTP/2，需要先啟用 `EnableHTTPS`：未啟用 HTTPS 時，設定頁面會拒絕啟用 HTTP/2，在 `app.ini` 中設定也不會生效。

## EnableH3

- 類型：`bool`
- 預設值：`false`

此選項用於啟用 HTTP/3，與 `EnableH2` 一樣需要先啟用 `EnableHTTPS`。

HTTP/3 監聽與 `Port` 相同編號的 UDP 連接埠。連接埠無法使用時，Nginx UI 會記錄一則錯誤日誌，並在沒有 HTTP/3 的情況下繼續提供其他協定。平滑重新啟動後也是如此，直到下一次完全停止再啟動。

## PayloadMaxBytes

- 類型：`int`
- 預設值：`0`，即 10 MiB
- 版本：`>= v2.6.0`

Nginx UI 接受的最大請求主體，單位為位元組。負數表示不限制。上傳外掛套件使用單獨的限制。

## DisablePayloadTrim

- 類型：`bool`
- 預設值：`false`
- 版本：`>= v3.1.0`

Nginx UI 會刪除提交文字首尾的空格和不可見字元。啟用此選項可關閉該行為。

## ShutdownTimeoutSeconds

- 類型：`int`
- 預設值：`0`，即 15 秒
- 版本：`>= v2.6.0`

Nginx UI 停止時等待進行中請求完成的時間，單位為秒。

## TrustedProxies

- 類型：`[]string`
- 預設值：空
- 版本：`>= v3.3.0`

反向代理的位址和網段。Nginx UI 會將此清單與 [`[auth]` 區段的 `TrustedProxies`](./config-auth#trustedproxies) 合併，因此只需設定其中一個，建議使用 `[auth]` 中的選項。

## ReadHeaderTimeoutSeconds

- 類型：`int`
- 預設值：`10`
- 版本：`>= v3.3.0`

用戶端送完請求標頭的時限，單位為秒。負數表示不限制。

## IdleTimeoutSeconds

- 類型：`int`
- 預設值：`120`
- 版本：`>= v3.3.0`

沒有進行中請求的連線的保留時間，單位為秒。不影響 WebSocket 連線和耗時較長的回應。Nginx UI 前面的反向代理應當更早關閉閒置連線。負數表示不限制。

## ReadTimeoutSeconds

- 類型：`int`
- 預設值：`0`，表示不限制
- 版本：`>= v3.3.0`

用戶端送完整個請求的時限，單位為秒。設定後也會中斷較慢的上傳。

## WriteTimeoutSeconds

- 類型：`int`
- 預設值：`0`，表示不限制
- 版本：`>= v3.3.0`

Nginx UI 回應請求的時限，單位為秒。設定後也會中斷下載和其他耗時較長的回應，例如助手的回答。

## 已廢棄的設定項 {#deprecated-keys}

在 v2.0.0-beta.36 及更早版本中，以下設定項屬於 `[server]` 區段。使用更新的版本首次啟動時，如果 `app.ini` 的該區段中有 `JwtSecret`，Nginx UI 會把這些值遷移到新的設定項。新的設定請直接使用新設定項。

### HttpHost

- 類型：`string`
- 替代選項：[`Host`](#host)

### HttpPort

- 類型：`int`
- 替代選項：[`Port`](#port)

### JwtSecret

- 類型：`string`
- 替代選項：[`App.JwtSecret`](./config-app#jwtsecret)

### NodeSecret

- 類型：`string`
- 替代選項：[`Node.Secret`](./config-node#secret)

### HTTPChallengePort

- 類型：`int`
- 替代選項：[`Cert.HTTPChallengePort`](./config-cert#httpchallengeport)

### Email

- 類型：`string`
- 替代選項：[`Cert.Email`](./config-cert#email)

### Database

- 類型：`string`
- 替代選項：[`Database.Name`](./config-database#name)

### StartCmd

- 類型：`string`
- 替代選項：[`Terminal.StartCmd`](./config-terminal#startcmd)

### PageSize

- 類型：`int`
- 替代選項：[`App.PageSize`](./config-app#pagesize)

### CADir

- 類型：`string`
- 替代選項：[`Cert.CADir`](./config-cert#cadir)

### GithubProxy

- 類型：`string`
- 替代選項：[`Http.GithubProxy`](./config-http#githubproxy)

### CertRenewalInterval

- 類型：`int`
- 替代選項：[`Cert.RenewalInterval`](./config-cert#certrenewalinterval)

### RecursiveNameservers

- 類型：`[]string`
- 替代選項：[`Cert.RecursiveNameservers`](./config-cert#recursivenameservers)

### SkipInstallation

- 類型：`bool`
- 替代選項：[`Node.SkipInstallation`](./config-node#skipinstallation)

### Name

- 類型：`string`
- 替代選項：[`Node.Name`](./config-node#name)

### InsecureSkipVerify

- 類型：`bool`
- 替代選項：[`Http.InsecureSkipVerify`](./config-http#insecureskipverify)
