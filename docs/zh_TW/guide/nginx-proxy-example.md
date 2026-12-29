# Nginx 反向代理範例

本範例將執行在 `http://127.0.0.1:9000/` 上的 Nginx UI 透過 HTTPS 發佈到一個網域上，HTTP 請求會被重新導向。

```mermaid
flowchart LR
  accTitle: Nginx 位於 Nginx UI 之前
  accDescr: 瀏覽器透過 HTTPS 存取 Nginx 的 443 連接埠，Nginx 把請求轉送到同一台伺服器上 127.0.0.1:9000 的 Nginx UI。
  B["瀏覽器"] -->|"HTTPS :443"| N
  subgraph S["伺服器"]
    N["Nginx"] -->|"HTTP 127.0.0.1:9000"| U["Nginx UI"]:::ui
  end
```

如果 Nginx UI 不是執行在官方 Docker 映像檔中，請把反向代理的位址加入 `app.ini` 並重新啟動 Nginx UI：

```ini
[auth]
TrustedProxies = 127.0.0.1
```

沒有此設定時，Nginx UI 會忽略轉發的用戶端位址，所有訪客在登入限制和 `IPWhiteList` 中都視為 `127.0.0.1`。請只填寫您能控制的代理位址。

如果只能透過該代理存取 Nginx UI，建議同時將 [`Host`](./config-server#host) 設為 `127.0.0.1`。

請替換 `<your_server_name>` 以及憑證和私鑰的路徑：

```nginx
server {
    listen          80;
    listen          [::]:80;

    server_name     <your_server_name>;
    return 301 https://$host$request_uri;
}

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen  443       ssl;
    listen  [::]:443  ssl;
    http2   on;

    server_name         <your_server_name>;

    ssl_certificate     /path/to/ssl_cert;
    ssl_certificate_key /path/to/ssl_cert_key;

    location / {
        proxy_set_header    Host                $host;
        proxy_set_header    X-Real-IP           $remote_addr;
        proxy_set_header    X-Forwarded-For     $proxy_add_x_forwarded_for;
        proxy_set_header    X-Forwarded-Proto   $scheme;
        proxy_set_header    X-Forwarded-Host    $http_host;
        proxy_http_version  1.1;
        proxy_set_header    Upgrade             $http_upgrade;
        proxy_set_header    Connection          $connection_upgrade;
        proxy_pass          http://127.0.0.1:9000/;
    }
}
```

第一個 `server` 區塊將 HTTP 重新導向到 HTTPS。第二個 `server` 區塊提供 HTTPS，並把請求轉發到連接埠 `9000`。

以下請求標頭對 Nginx UI 很重要：

| 請求標頭 | 用途 |
|---|---|
| `X-Real-IP`、`X-Forwarded-For` | 訪客的位址 |
| `Host`、`X-Forwarded-Host`、`X-Forwarded-Proto` | 公開存取位址。Nginx UI 會將其與 WebSocket 連線的來源比較 |
| `Upgrade`、`Connection` | WebSocket 連線。僅當瀏覽器請求升級時，`map` 區塊才會將 `Connection` 設為 `upgrade` |

如需檢查結果，請開啟 **系統** > **自我檢查**，其中 **WebSocket** 一項應為綠色。

## 限制對 Nginx UI 的存取 {#restrict-access-to-nginx-ui}

如果不想讓陌生人看到登入頁，請使用下面的方法，而不是設定一個隱藏路徑。路徑會留在瀏覽器歷史、日誌和書籤裡，
Nginx UI 也沒有提供這樣的設定。

- **只允許自己的網路存取。** 在 [`IPWhiteList`](./config-auth.md#ipwhitelist) 中填寫 IP 位址或 CIDR 網段，
  或者為 Nginx UI 所在的網站套用[存取清單](./access-lists)，由 Nginx 直接拒絕其他用戶端。
- **透過 VPN 存取**，不對外發布這個網站。
- **要求用戶端憑證**，適合沒有固定位址的使用者。沒有您的 CA 所簽憑證的瀏覽器只會看到 Nginx 的錯誤頁：

```nginx
server {
    # ...
    ssl_client_certificate /etc/nginx/ssl/admin-ca.crt;
    ssl_verify_client      on;
}
```

::: warning 注意
不要在 Nginx UI 前面加 HTTP Basic 驗證。兩者都使用 `Authorization` 請求標頭：Nginx UI 用它傳送工作階段，
Nginx 會把它當成錯誤的 Basic 密碼並回傳 `401`。
:::

## 存取日誌 {#access-log}

瀏覽器無法為 WebSocket 連線設定請求標頭，因此部分發往 `/api/` 的請求會在查詢字串中攜帶憑證。預設的 `combined` 格式會把查詢字串寫入存取日誌。建議為 Nginx UI 網站使用不含查詢字串的日誌格式：

```nginx
# 與 server 區塊同層
log_format nginx_ui '$remote_addr - $remote_user [$time_local] '
                    '"$request_method $uri $server_protocol" '
                    '$status $body_bytes_sent "-" "$http_user_agent"';

# 在 Nginx UI 的 server 區塊中
access_log /var/log/nginx/nginx-ui.access.log nginx_ui;
```

`$uri` 是不含查詢字串的路徑。Referer 也可能包含查詢字串，因此不記錄。如果不需要 Nginx UI 的存取日誌，可以改用 `access_log off;`。

網站編輯器中內建的「Nginx UI」範本會自動加入這樣的日誌格式，使用唯一的名稱，並寫入 Nginx 的預設存取日誌。如果複製該網站，請在副本中重新命名日誌格式。

既有的存取日誌如果包含查詢字串，請視為機密資料處理，包括其備份以及傳送到其他系統的副本。請求失敗時，錯誤日誌仍可能記錄完整的請求行。

### 官方 Docker 映像檔 {#official-docker-image}

從 v3.3.1 起，官方 Docker 映像檔中的 `conf.d/nginx-ui.conf` 以同樣的方式不再把查詢字串寫入存取日誌。日誌仍寫入 `/var/log/nginx/access.log`。

如果您在更早的版本中掛載了 `/etc/nginx`，則以您目錄中的檔案為準：

- 如果它是 v1.4.2 或更高版本自帶且未修改過的 `conf.d/nginx-ui.conf`，使用新映像檔啟動容器時會取代該檔案，舊檔案以 `.bak.<時間>` 為副檔名保留在同一目錄。設定了 `NGINX_UI_PRESERVE_BUNDLED_CONF=true` 時不會取代。
- 如果修改過該檔案，它會保持不變。除非您已自行設定該網站的存取日誌，否則它會繼續記錄查詢字串。

要確認是否已更新，請在 `conf.d/nginx-ui.conf` 中尋找 `nginx_ui_docker`。如果沒有，且 server 區塊中沒有自己的 `access_log`，請自行加入日誌格式，然後測試並重新載入 Nginx：

```nginx
# 在 server 區塊上方
log_format nginx_ui_docker '$remote_addr - $remote_user [$time_local] '
                           '"$request_method $uri $server_protocol" '
                           '$status $body_bytes_sent "-" '
                           '"$http_user_agent" "$http_x_forwarded_for"';

# 在 server 區塊中
access_log /var/log/nginx/access.log nginx_ui_docker;
```

新檔案會為該網站單獨設定日誌。如果您的 `nginx.conf` 關閉了存取日誌、將其寫入其他位置或使用了其他格式，請在 server 區塊中設定，並使用不含查詢字串的格式。此後該檔案視為已修改，不會再被取代。如果複製該檔案用於其他網站，請在副本中重新命名日誌格式，因為 Nginx 不允許兩個同名的格式。

## 路徑前綴後的配對節點 {#paired-nodes-behind-a-path-prefix}

如果節點發佈在 `/nui/` 下，請在主控節點上將其 URL 設為 `https://node.example.com/nui`。請使用 `location /nui/`，並在 `proxy_pass http://127.0.0.1:9000/` 末尾保留斜線，這樣後端收到的是 `/api/...`，而不是 `/nui/api/...`。

配對節點之間的 HTTP 請求和 WebSocket 交握會對去掉節點 URL 前綴後的後端路徑簽章，發出的 URL 仍包含該前綴。其餘路徑、查詢字串、請求方法和請求主體都受簽章保護，轉發請求標頭不影響簽章的路徑。如果代理進一步改寫其餘路徑或查詢字串，簽章將失效。
