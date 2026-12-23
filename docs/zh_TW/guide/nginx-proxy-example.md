# Nginx 反向代理範例

在本指南中，我們將引導您設定 Nginx 伺服器以將 HTTP 流量重導向到 HTTPS，併為監聽在 `http://127.0.0.1:9000/` 上的 Nginx UI
設定反向代理。

```nginx
server {
    listen          80;
    listen          [::]:80;

    server_name     <your_server_name>;
    rewrite ^(.*)$  https://$host$1 permanent;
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

設定檔案包括兩個 Nginx 伺服器區塊。第一個伺服器區塊偵聽 80 連接埠（HTTP），並將所有傳入的 HTTP 請求重導向到 HTTPS。它還監聽 IPv6
地址。將 `<your_server_name>` 替換為您的伺服器名稱。

第二個伺服器區塊監聽 443 連接埠（HTTPS）以及 HTTP/2 協議。同樣，它也監聽 IPv6 地址。將 `<your_server_name>` 替換為您的伺服器名稱，並將
SSL 證書和金鑰的路徑替換為 `/path/to/ssl_cert` 和 `/path/to/ssl_cert_key`。

此外，設定包括一個 `map` 指令，用於根據 `$http_upgrade` 變數設定 `$connection_upgrade` 變數的值，該變數用於 WebSocket 連線。

在第二個伺服器區塊中，`location /` 部分包含代理設定，將請求轉發到本機連接埠 `9000`
。代理設定還包括一些用於正確處理轉發請求的信頭，如 `Host`、`X-Real-IP`、`X-Forwarded-For`、`X-Forwarded-Proto`、`X-Forwarded-Host`、`Upgrade`
和 `Connection`。

## 限制對 Nginx UI 的存取

如果不想讓陌生人看到登入頁，請使用下面的方法，而不是設定一個隱藏路徑。路徑會留在瀏覽器歷史、日誌和書籤裡，
Nginx UI 也沒有提供這樣的設定。

- **只允許自己的網路存取。** 在 [`IPWhiteList`](./config-auth.md#ipwhitelist) 中填寫 IP 位址或 CIDR 網段，
  或者為 Nginx UI 所在的網站套用存取控制清單，由 Nginx 直接拒絕其他用戶端。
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

## 存取日誌

瀏覽器無法為 WebSocket 連線設定請求標頭，因此部分發往 `/api/` 的請求會在查詢字串中攜帶憑證。預設的 `combined` 格式會把查詢字串寫入存取日誌。建議為 Nginx UI 站點使用不含查詢字串的日誌格式：

```nginx
# 與 server 區塊同層
log_format nginx_ui '$remote_addr - $remote_user [$time_local] '
                    '"$request_method $uri $server_protocol" '
                    '$status $body_bytes_sent "-" "$http_user_agent"';

# 在 Nginx UI 的 server 區塊中
access_log /var/log/nginx/nginx-ui.access.log nginx_ui;
```

`$uri` 是不含查詢字串的路徑。Referer 也可能包含查詢字串，因此不記錄。如果不需要 Nginx UI 的存取日誌，可以改用 `access_log off;`。

站點編輯器中內建的「Nginx UI」範本會自動加入這樣的日誌格式，使用唯一的名稱，並寫入 Nginx 的預設存取日誌。如果複製該站點，請在副本中重新命名日誌格式。

既有的存取日誌如果包含查詢字串，請視為機密資料處理，包括其備份以及傳送到其他系統的副本。請求失敗時，錯誤日誌仍可能記錄完整的請求行。

### 官方 Docker 映像

從 v3.3.1 起，官方 Docker 映像中的 `conf.d/nginx-ui.conf` 以同樣的方式不再把查詢字串寫入存取日誌。日誌仍寫入 `/var/log/nginx/access.log`。

如果您在更早的版本中掛載了 `/etc/nginx`，則以您目錄中的檔案為準：

- 如果它是 v1.4.2 或更高版本自帶且未修改過的 `conf.d/nginx-ui.conf`，使用新映像啟動容器時會取代該檔案，舊檔案以 `.bak.<時間>` 為副檔名保留在同一目錄。設定了 `NGINX_UI_PRESERVE_BUNDLED_CONF=true` 時不會取代。
- 如果修改過該檔案，它會保持不變。除非您已自行設定該站點的存取日誌，否則它會繼續記錄查詢字串。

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

新檔案會為該站點單獨設定日誌。如果您的 `nginx.conf` 關閉了存取日誌、將其寫入其他位置或使用了其他格式，請在 server 區塊中設定，並使用不含查詢字串的格式。此後該檔案視為已修改，不會再被取代。如果複製該檔案用於其他站點，請在副本中重新命名日誌格式，因為 Nginx 不允許兩個同名的格式。
