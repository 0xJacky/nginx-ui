# MCP 配置文件管理

## 简介

这些工具让 AI 代理和自动化工具读取、创建、修改和整理 Nginx 配置文件。

读取需要 `mcp:read` 权限范围，修改需要 `mcp:write`。参见[认证](./mcp#authentication)。

## 功能列表

| 工具 | 权限范围 | 用途 |
|---|---|---|
| `nginx_config_base_path` | `mcp:read` | 获取 Nginx 配置目录 |
| `nginx_config_list` | `mcp:read` | 列出目录中的文件和子目录 |
| `nginx_config_get` | `mcp:read` | 读取文件 |
| `nginx_config_history` | `mcp:read` | 获取文件的历史版本 |
| `nginx_config_add` | `mcp:write` | 创建文件 |
| `nginx_config_modify` | `mcp:write` | 修改文件 |
| `nginx_config_rename` | `mcp:write` | 重命名文件或目录 |
| `nginx_config_mkdir` | `mcp:write` | 创建目录 |
| `nginx_config_enable` | `mcp:write` | 在 `sites-enabled` 中创建链接以启用站点 |

除非工具的参数表另有说明，路径都相对于 Nginx 配置目录。任何工具都无法访问该目录之外的文件。

### 获取 Nginx 配置文件的根目录路径

`nginx_config_base_path` 没有参数。

### 列出配置文件

`nginx_config_list`

| 参数 | 必填 | 说明 |
|---|---|---|
| `relative_path` | 否 | 要列出的目录，默认为配置目录。不能使用绝对路径。 |
| `filter_by_name` | 否 | 只列出名称包含此文本的条目。 |

### 获取配置文件内容

`nginx_config_get`

| 参数 | 必填 | 说明 |
|---|---|---|
| `relative_path` | 是 | 要读取的文件，相对路径或绝对路径均可。 |

使用 `mcp:read` 时，拒绝读取私钥、密码文件等机密文件以及日志。

### 添加新的配置文件

`nginx_config_add`

| 参数 | 必填 | 说明 |
|---|---|---|
| `name` | 是 | 文件名。 |
| `content` | 是 | 文件内容。 |
| `base_dir` | 否 | 文件所在的目录。不存在时会自动创建。 |
| `overwrite` | 否 | `true` 表示替换已有文件。否则文件已存在时调用失败。 |
| `sync_node_ids` | 否 | 要把文件复制到的节点的 ID。 |

### 修改现有配置文件

`nginx_config_modify`

| 参数 | 必填 | 说明 |
|---|---|---|
| `relative_path` | 是 | 要修改的文件，相对路径或绝对路径均可。 |
| `content` | 是 | 完整的新内容。 |
| `sync_node_ids` | 否 | 要把文件复制到的节点的 ID。此列表会替换已保存的列表。 |
| `sync_overwrite` | 否 | `true` 表示节点上已有该文件时将其替换。 |

::: warning 注意
修改已同步到节点的文件时，每次都要传入 `sync_node_ids`。当前的列表可以通过 `nginx_config_get` 获取。不传入时会保存空列表，
节点将不再收到该文件。
:::

### 重命名配置文件

`nginx_config_rename`

| 参数 | 必填 | 说明 |
|---|---|---|
| `orig_name` | 是 | 当前名称。 |
| `new_name` | 是 | 新名称。 |
| `base_path` | 否 | 它所在的目录。 |
| `sync_node_ids` | 否 | 重命名目录时，需要同步重命名的节点的 ID。文件使用其已保存的节点。 |

### 创建配置目录

`nginx_config_mkdir`

| 参数 | 必填 | 说明 |
|---|---|---|
| `folder_name` | 是 | 新目录的名称。 |
| `base_path` | 否 | 在哪个目录中创建。 |

### 历史记录

`nginx_config_history`

| 参数 | 必填 | 说明 |
|---|---|---|
| `filepath` | 是 | 文件的绝对路径。 |

返回历史版本，最新的在前。要恢复某个版本，把它的内容传给 `nginx_config_modify`。

### 启用配置文件

`nginx_config_enable`

| 参数 | 必填 | 说明 |
|---|---|---|
| `name` | 是 | 要启用的文件的名称。 |
| `base_dir` | 否 | 文件所在的目录，默认为 `sites-available`。 |
| `overwrite` | 否 | `true` 表示替换 `sites-enabled` 中已有的链接。 |

## 使用示例

### 获取根目录路径

```json
{
  "tool": "nginx_config_base_path",
  "parameters": {}
}
```

返回结果示例：

```json
{
  "base_path": "/etc/nginx"
}
```

### 列出配置文件

```json
{
  "tool": "nginx_config_list",
  "parameters": {
    "relative_path": "conf.d"
  }
}
```

返回一个数组，每个文件或目录对应一项。其中有用的字段如下：

```json
[
  {
    "name": "default.conf",
    "modified_at": "2026-12-01T08:00:00Z",
    "size": 1093,
    "is_dir": false
  }
]
```

### 获取配置文件内容

```json
{
  "tool": "nginx_config_get",
  "parameters": {
    "relative_path": "conf.d/default.conf"
  }
}
```

### 修改配置文件

```json
{
  "tool": "nginx_config_modify",
  "parameters": {
    "relative_path": "conf.d/default.conf",
    "content": "server {\n    listen 80;\n    server_name example.com;\n    location / {\n        root /usr/share/nginx/html;\n        index index.html;\n    }\n}"
  }
}
```

### 启用配置文件

```json
{
  "tool": "nginx_config_enable",
  "parameters": {
    "name": "my-site.conf",
    "base_dir": "sites-available",
    "overwrite": false
  }
}
```

返回结果示例：

```json
{
  "status": "success",
  "message": "Site enabled and Nginx reloaded successfully",
  "source": "/etc/nginx/sites-available/my-site.conf",
  "destination": "/etc/nginx/sites-enabled/my-site.conf"
}
```

## 注意事项

- `nginx_config_add`、`nginx_config_modify` 和 `nginx_config_enable` 会测试配置并重载 Nginx。Nginx 拒绝时会撤销更改，调用失败。
- `nginx_config_rename` 和 `nginx_config_mkdir` 既不测试也不重载。
- `nginx_config_modify` 会把之前的内容保存到历史记录。带 `overwrite` 的 `nginx_config_add` 不会。
- 不能修改由 [Ingress](./ingress) 生成的文件。
- 拒绝向 Nginx 加载代码的指令，如 `load_module`、`js_*` 和 `perl*`。
