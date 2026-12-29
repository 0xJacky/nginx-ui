# Config Template

Nginx UI comes with configuration templates that you can insert into a site from the **Config Template** tab of the site editor.
This page describes the file format of a template.

The built-in templates are stored in `template/block` of the source code. To share your own, open a [pull request](https://github.com/0xJacky/nginx-ui/pulls).

::: tip
Built-in templates are compiled into Nginx UI, so rebuild the backend after you change or add one. To add a template to a running instance, create a [snippet](./snippets) instead. It uses the same format, with the header written as comments.
:::

## File Format

A template is a `.conf` file with a file header, an optional [custom section](#custom-section) and the Nginx configuration.

The example below is a shortened version of the built-in reverse proxy template.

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

## File Header

The first line of the file must be `# Nginx UI Template Start`. The header ends at `# Nginx UI Template End` and uses TOML syntax.

The file header includes the following fields:

|             Field              |                              Description                              |                     Type                      | Required |
|:------------------------------:|:---------------------------------------------------------------------:|:---------------------------------------------:|:--------:|
|             `name`             |                       Name of the configuration                       |                    string                     |   Yes    |
|            `author`            |                                Author                                 |                    string                     |   Yes    |
|         `description`          |     Description, uses a toml dictionary for multi-language support     |                toml dictionary                |   Yes    |
| `variables.VariableName.type`  |  Variable type, currently supports `boolean`, `string` and `select`   |                    string                     |   Yes    |
| `variables.VariableName.name`  | Variable display name, is a toml dictionary to support multi-language |                toml dictionary                |   Yes    |
| `variables.VariableName.value` |                     Default value of the variable                     | boolean/string (according to type definition) |    No    |
| `variables.VariableName.mask`  |                         The options of select                         |                toml dictionary                |    No    |

Example:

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

The template list shows the name, the author and the description.

![Config template list](/assets/nginx-ui-template/en/config-template-list.png)

**View** opens a dialog with the variables:

<img src="/assets/nginx-ui-template/en/config-ui.png" width="350px" title="Config Modal" />

The following table shows the relationship between the variable type and the UI element:

| Variable Type | UI Element |
|:-------------:|:----------:|
| `boolean`     | switcher   |
| `string`      | input      |
| `select`      | select     |

## Custom section

Lines between `# Nginx UI Custom Start` and `# Nginx UI Custom End` belong outside the `server` block, for example a `map`. Nginx UI adds them to **Custom** in the site editor. The section is optional and can use the variables of the header.

## Nginx Configuration

The Nginx configuration should be provided after the file header. This part will be parsed using the Go `text/template` library. This library provides powerful template generation capabilities, including conditional judgment, looping, and complex text processing, etc.
For more information, please check [Go Documentation](https://pkg.go.dev/text/template).

The variables defined in the header can be used in this part, such as `.scheme`, `.host` and `.port`.
Define a variable in the header before you use it here.

The configuration is inserted into a `server` block. Its `location` blocks go to **Locations**, and all other directives go to **Directives**.

Here is an example:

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

When you change a value in the dialog, Nginx UI renders the template again.

Every template can also use these variables, without defining them in the header:

| Variable Name |        Description        |
|:-------------:|:-------------------------:|
|   HTTPPORT    |  Nginx UI configured TCP port  |
| UNIXSOCKET | Nginx UI Unix socket path, or empty when using TCP |
| NGINXUIUPSTREAM | Full `proxy_pass` target for the local Nginx UI, e.g. `http://127.0.0.1:9000` or `https://unix:/run/nginx-ui/nginx-ui.sock:` |
|  HTTP01PORT   | Port for HTTP01 Challenge |
| ACCESSLOG | Default access log of Nginx, e.g. `/var/log/nginx/access.log` |
| UNIQUEID | Eight hexadecimal digits that differ each time the template is rendered, for names that must be unique, such as a `log_format` |

## Related

- [Snippets](./snippets)
- [Sites](./sites#templates-and-snippets)
