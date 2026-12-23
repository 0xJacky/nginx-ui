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

既有的存取日誌如果包含查詢字串，請視為機密資料處理，包括其備份以及傳送到其他系統的副本。請求失敗時，錯誤日誌仍可能記錄完整的請求行。
