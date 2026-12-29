# 配置模板

Nginx UI 自带一组配置模板，您可以在站点编辑器的 **配置模板** 标签页中把它们插入站点。本页介绍模板的文件格式。

内置模板存放在源代码的 `template/block` 目录中。欢迎提交 [PR](https://github.com/0xJacky/nginx-ui/pulls) 分享您编写的模板。

::: tip 提示
内置模板会编译到 Nginx UI 中，因此修改或添加模板后需要重新编译后端。要为正在运行的实例添加模板，请改为创建[片段](./snippets)。片段使用相同的格式，只是文件头写成注释。
:::

## 文件格式 {#file-format}

模板是一个 `.conf` 文件，由文件头部、可选的[自定义部分](#custom-section)和 Nginx 配置组成。

下面的示例是内置反向代理模板的精简版本。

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

## 文件头部 {#file-header}

文件的第一行必须是 `# Nginx UI Template Start`。文件头部到 `# Nginx UI Template End` 结束，使用 TOML 语法。

文件头部包含以下字段：

|           字段           |                    描述                    |             类型              | 必要 |
|:----------------------:|:----------------------------------------:|:---------------------------:|:--:|
|         `name`         |                  配置的名称                   |           string            | 是  |
|        `author`        |                    作者                    |           string            | 是  |
|     `description`      |         描述，使用 toml 格式的字典来实现多语言描述         |           toml 字典           | 是  |
| `variables.变量名称.type`  | 变量类型，目前支持 `boolean`, `string` 和 `select` |           string            | 是  |
| `variables.变量名称.name`  |      变量显示的名称，是一个 toml 格式的字典，用于支持多语言      |           toml 字典           | 是  |
| `variables.变量名称.value` |                  变量的默认值                  | boolean/string (根据 type 定义) | 否  |
| `variables.变量名称.mask`  |                  选择框的选项                  |           toml 字典           | 否  |

示例如下：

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

模板列表会显示名称、作者和描述。

![配置列表](/assets/nginx-ui-template/zh_CN/config-template-list.png)

点击 **查看** 会打开包含变量的对话框：

<img src="/assets/nginx-ui-template/zh_CN/config-ui.png" width="350px" title="配置 Modal" />

下表展示了变量类型与用户界面元素的关系：

|    类型     | 用户界面元素 |
|:---------:|:------:|
| `boolean` |   开关   |
| `string`  |  输入框   |
| `select`  |  选择框   |

## 自定义部分 {#custom-section}

`# Nginx UI Custom Start` 和 `# Nginx UI Custom End` 之间的内容位于 `server` 块之外，例如 `map`。Nginx UI 会把它们加入站点编辑器的 **自定义** 中。这一部分是可选的，可以使用文件头部中的变量。

## Nginx 配置 {#nginx-configuration}

Nginx 配置应该在文件头部之后提供，这部分将使用 Go 的 `text/template` 库进行解析。这个库提供了强大的模板生成能力，包括条件判断、循环以及复杂的文本处理等。
具体语法可以参考 [Go 文档](https://pkg.go.dev/text/template)。

在头部中定义的变量可以在这部分中使用，如 `.scheme`、`.host` 和 `.port`。使用变量之前，需要先在头部中定义。

这些配置会插入 `server` 块。其中的 `location` 块进入 **Locations**，其他指令进入 **指令**。

示例如下：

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

在对话框中修改变量的值时，Nginx UI 会重新渲染模板。

所有模板还可以使用以下变量，无需在头部中定义：

|    变量名     |           描述            |
|:----------:|:-----------------------:|
|  HTTPPORT  |     Nginx UI 配置的 TCP 端口      |
| UNIXSOCKET | Nginx UI 的 Unix 套接字路径，使用 TCP 时为空 |
| NGINXUIUPSTREAM | 指向本机 Nginx UI 的完整 `proxy_pass` 目标，例如 `http://127.0.0.1:9000` 或 `https://unix:/run/nginx-ui/nginx-ui.sock:` |
| HTTP01PORT | 用于 HTTP01 Challenge 的端口 |
| ACCESSLOG | Nginx 的默认访问日志，例如 `/var/log/nginx/access.log` |
| UNIQUEID | 每次渲染模板时都不同的八位十六进制数，用于必须唯一的名称，例如 `log_format` |

## 相关内容 {#related}

- [片段](./snippets)
- [站点](./sites#templates-and-snippets)
