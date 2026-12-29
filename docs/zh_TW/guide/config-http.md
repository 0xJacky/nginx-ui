# Http

## GithubProxy

- 類型：`string`
- 版本：`>= v2.0.0-beta.37`
- 預設值：空，此時使用 `https://cloud.nginxui.com/`

此選項用於設定 Nginx UI 下載自身發行版和外掛套件時加在 GitHub URL 前面的位址。如果您有自己的 GitHub 鏡像，可以在這裡設定。

## HTTPProxy

- 類型：`string`
- 版本：`>= v2.6.0`
- 預設值：空
- 範例：`http://proxy.example.com:8080`

此選項用於設定 Nginx UI 對外請求所用的 HTTP 代理，包括檢查新版本、下載 GeoLite2 資料庫、OIDC 登入、Microsoft Teams 通知以及外掛。助手使用單獨的設定，參見 [Proxy](./config-openai#proxy)。

您可以在 **偏好設定** > **HTTP** 中設定 `GithubProxy` 和 `HTTPProxy`。

## InsecureSkipVerify

- 版本：`>= v2.0.0-beta.37`
- 類型：`bool`
- 預設值：`false`

啟用此選項後，Nginx UI 向其他伺服器（例如節點和被監控的網站）傳送請求時不再驗證 TLS 憑證。

::: warning 警告
不驗證憑證時，網路路徑上的第三方可以讀取和竄改這些請求。條件允許時，請改為在主機上安裝這些伺服器的 CA 憑證。
:::

## WebSocketTrustedOrigins

- 類型：`[]string`
- 版本：`>= v2.3.4`
- 預設值：空
- 範例：`http://localhost:5173,https://admin.example.com`

此選項用於列出額外允許建立 WebSocket 連線的瀏覽器來源。

當瀏覽器的 `Origin` 請求標頭與請求位址一致時，Nginx UI 接受 WebSocket 連線。請求位址取自 `Host`、`X-Forwarded-Host` 和 `X-Forwarded-Proto` 請求標頭。如果反向代理像 [Nginx 代理範例](./nginx-proxy-example)那樣轉發了這些請求標頭，則無需在這裡新增。

當代理無法轉發公開存取位址，或開發時前端與後端執行在不同連接埠時，請新增相應的來源。每一項由協定、主機名稱和連接埠（非預設連接埠時）組成。請盡量保持清單最小。

來源檢查是兩層保護之一。每個連線還需要一個短期權杖，該權杖只有與簽發時所用瀏覽器的 Cookie 一起使用才有效。
