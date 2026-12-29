# 設定範本

Nginx UI 內附一組設定範本，您可以在網站編輯器的 **配置模板** 分頁中把它們插入網站。本頁介紹範本的檔案格式。

內建範本存放在原始碼的 `template/block` 目錄中。歡迎提交 [PR](https://github.com/0xJacky/nginx-ui/pulls) 分享您撰寫的範本。

::: tip 提示
內建範本會編譯到 Nginx UI 中，因此修改或新增範本後需要重新編譯後端。要為正在執行的執行個體新增範本，請改為建立[片段](./snippets)。片段使用相同的格式，只是檔案標頭寫成註解。
:::

## 檔案格式 {#file-format}

範本是一個 `.conf` 檔案，由檔案標頭、選用的[自訂部分](#custom-section)和 Nginx 設定組成。

下面的範例是內建反向代理範本的精簡版本。

```nginx configuration
# Nginx UI Template Start
name = "Reverse Proxy"
author = "@0xJacky"
description = { en = "Reverse Proxy Config", zh_CN = "反向代理配置"}

[variables.enableWebSocket]
type = "boolean"
name = { en = "Enable WebSocket", zh_CN = "启用 WebSocket"}
value = true

[variables.clientMaxBodySize]
type = "string"
name = { en = "Client Max Body Size", zh_CN = "客户端最大请求内容大小"}
value = "1000m"

[variables.scheme]
type = "select"
name = { en = "Scheme", zh_CN = "协议"}
value = "http"
mask = { http = { en = "HTTP" }, https = { en = "HTTPS" } }

[variables.host]
type = "string"
name = { en = "Host", zh_CN = "主机"}
value = "127.0.0.1"

[variables.port]
type = "string"
name = { en = "Port", zh_CN = "端口"}
value = 9000
# Nginx UI Template End

# Nginx UI Custom Start
{{- if .enableWebSocket }}
map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
{{- end }}
# Nginx UI Custom End

if ($host != $server_name) {
    return 404;
}

location / {
        {{ if .enableWebSocket }}
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        {{ end }}

        client_max_body_size {{ .clientMaxBodySize }};

        proxy_redirect off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_pass {{ .scheme }}://{{ .host }}:{{ .port }}/;
 }
```

## 檔案標頭 {#file-header}

檔案的第一行必須是 `# Nginx UI Template Start`。檔案標頭到 `# Nginx UI Template End` 結束，使用 TOML 語法。

檔案標頭包含以下欄位：

|           欄位           |                    描述                    |             類型              | 必要 |
|:----------------------:|:----------------------------------------:|:---------------------------:|:--:|
|         `name`         |                  設定的名稱                   |           string            | 是  |
|        `author`        |                    作者                    |           string            | 是  |
|     `description`      |         描述，使用 toml 格式的字典來實現多語言描述         |           toml 字典           | 是  |
| `variables.變數名稱.type`  | 變數類型，目前支援 `boolean`, `string` 和 `select` |           string            | 是  |
| `variables.變數名稱.name`  |      變數顯示的名稱，是一個 toml 格式的字典，用於支援多語言      |           toml 字典           | 是  |
| `variables.變數名稱.value` |                  變數的預設值                  | boolean/string (根據 type 定義) | 否  |
| `variables.變數名稱.mask`  |                  選擇框的選項                  |           toml 字典           | 否  |

範例如下：

```toml
# Nginx UI Template Start
name = "Reverse Proxy"
author = "@0xJacky"
description = { en = "Reverse Proxy Config", zh_CN = "反向代理配置"}

[variables.enableWebSocket]
type = "boolean"
name = { en = "Enable WebSocket", zh_CN = "启用 WebSocket"}
value = true

[variables.clientMaxBodySize]
type = "string"
name = { en = "Client Max Body Size", zh_CN = "客户端最大请求内容大小"}
value = "1000m"

[variables.scheme]
type = "select"
name = { en = "Scheme", zh_CN = "协议"}
value = "http"
mask = { http = { en = "HTTP" }, https = { en = "HTTPS" } }

[variables.host]
type = "string"
name = { en = "Host", zh_CN = "主机"}
value = "127.0.0.1"

[variables.port]
type = "string"
name = { en = "Port", zh_CN = "端口"}
value = 9000
# Nginx UI Template End
```

範本列表會顯示名稱、作者和描述。

![設定列表](/assets/nginx-ui-template/zh_TW/config-template-list.png)

點選 **檢視** 會開啟包含變數的對話框：

<img src="/assets/nginx-ui-template/zh_TW/config-ui.png" width="350px" title="設定 Modal" />

下表展示了變數類型與使用者介面元素的關係：

|    類型     | 使用者介面元素 |
|:---------:|:------:|
| `boolean` |   開關   |
| `string`  |  輸入框   |
| `select`  |  選擇框   |

## 自訂部分 {#custom-section}

`# Nginx UI Custom Start` 和 `# Nginx UI Custom End` 之間的內容位於 `server` 區塊之外，例如 `map`。Nginx UI 會把它們加入網站編輯器的 **自訂** 中。這一部分是選用的，可以使用檔案標頭中的變數。

## Nginx 設定 {#nginx-configuration}

Nginx 設定應該在檔案標頭之後提供，這部分將使用 Go 的 `text/template` 函式庫進行解析。這個函式庫提供了強大的範本產生能力，包括條件判斷、迴圈以及複雜的文字處理等。
具體語法可以參考 [Go 文件](https://pkg.go.dev/text/template)。

在標頭中定義的變數可以在這部分中使用，如 `.scheme`、`.host` 和 `.port`。使用變數之前，需要先在標頭中定義。

這些設定會插入 `server` 區塊。其中的 `location` 區塊進入 **Locations**，其他指令進入 **指令**。

範例如下：

```nginx configuration
location / {
        {{ if .enableWebSocket }}
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        {{ end }}

        client_max_body_size {{ .clientMaxBodySize }};

        proxy_redirect off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_pass {{ .scheme }}://{{ .host }}:{{ .port }}/;
 }
```

在對話框中修改變數的值時，Nginx UI 會重新渲染範本。

所有範本還可以使用以下變數，無需在標頭中定義：

|    變數名     |           描述            |
|:----------:|:-----------------------:|
|  HTTPPORT  |     Nginx UI 設定的 TCP 連接埠      |
| UNIXSOCKET | Nginx UI 的 Unix 通訊端路徑，使用 TCP 時為空 |
| NGINXUIUPSTREAM | 指向本機 Nginx UI 的完整 `proxy_pass` 目標，例如 `http://127.0.0.1:9000` 或 `https://unix:/run/nginx-ui/nginx-ui.sock:` |
| HTTP01PORT | 用於 HTTP01 Challenge 的連接埠 |
| ACCESSLOG | Nginx 的預設存取日誌，例如 `/var/log/nginx/access.log` |
| UNIQUEID | 每次渲染範本時都不同的八位十六進位數，用於必須唯一的名稱，例如 `log_format` |

## 相關內容 {#related}

- [片段](./snippets)
- [網站](./sites#templates-and-snippets)
