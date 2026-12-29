# MCP Configuration File Management

## Introduction

These tools let AI agents and automation tools read, create, change and organize the Nginx configuration files.

Reading needs the scope `mcp:read`, changing needs `mcp:write`. See [Authentication](./mcp#authentication).

## Feature List

| Tool | Scope | Purpose |
|---|---|---|
| `nginx_config_base_path` | `mcp:read` | Get the Nginx configuration directory |
| `nginx_config_list` | `mcp:read` | List the files and directories of a directory |
| `nginx_config_get` | `mcp:read` | Read a file |
| `nginx_config_history` | `mcp:read` | Get the earlier versions of a file |
| `nginx_config_add` | `mcp:write` | Create a file |
| `nginx_config_modify` | `mcp:write` | Change a file |
| `nginx_config_rename` | `mcp:write` | Rename a file or directory |
| `nginx_config_mkdir` | `mcp:write` | Create a directory |
| `nginx_config_enable` | `mcp:write` | Enable a site by linking it in `sites-enabled` |

Paths are relative to the Nginx configuration directory unless the table of a tool says otherwise. No tool reaches a
file outside it.

### Get Nginx Configuration File Base Path

`nginx_config_base_path` has no parameters.

### List Configuration Files

`nginx_config_list`

| Parameter | Required | Description |
|---|---|---|
| `relative_path` | No | The directory to list. The configuration directory by default. An absolute path does not work. |
| `filter_by_name` | No | Only list names that contain this text. |

### Get Configuration File Content

`nginx_config_get`

| Parameter | Required | Description |
|---|---|---|
| `relative_path` | Yes | The file to read, relative or absolute. |

With `mcp:read`, secret files such as private keys and password files, and logs, are refused.

### Add New Configuration File

`nginx_config_add`

| Parameter | Required | Description |
|---|---|---|
| `name` | Yes | The name of the file. |
| `content` | Yes | The content of the file. |
| `base_dir` | No | The directory of the file. It is created when it does not exist. |
| `overwrite` | No | `true` replaces an existing file. Otherwise the call fails when the file exists. |
| `sync_node_ids` | No | IDs of the nodes to copy the file to. |

### Modify Existing Configuration File

`nginx_config_modify`

| Parameter | Required | Description |
|---|---|---|
| `relative_path` | Yes | The file to change, relative or absolute. |
| `content` | Yes | The complete new content. |
| `sync_node_ids` | No | IDs of the nodes to copy the file to. The list replaces the stored one. |
| `sync_overwrite` | No | `true` replaces the file on the nodes when it exists there. |

::: warning
Send `sync_node_ids` with every change of a file that is synchronized to nodes. `nginx_config_get` returns the present
list. A call without it stores an empty list, and the nodes no longer receive the file.
:::

### Rename Configuration File

`nginx_config_rename`

| Parameter | Required | Description |
|---|---|---|
| `orig_name` | Yes | The present name. |
| `new_name` | Yes | The new name. |
| `base_path` | No | The directory that contains it. |
| `sync_node_ids` | No | For a directory, IDs of the nodes to rename it on. A file uses its stored nodes. |

### Create Configuration Directory

`nginx_config_mkdir`

| Parameter | Required | Description |
|---|---|---|
| `folder_name` | Yes | The name of the new directory. |
| `base_path` | No | The directory to create it in. |

### History

`nginx_config_history`

| Parameter | Required | Description |
|---|---|---|
| `filepath` | Yes | The absolute path of the file. |

It returns the earlier versions, newest first. To restore one, send its content to `nginx_config_modify`.

### Enable Configuration File

`nginx_config_enable`

| Parameter | Required | Description |
|---|---|---|
| `name` | Yes | The name of the file to enable. |
| `base_dir` | No | The directory of the file, `sites-available` by default. |
| `overwrite` | No | `true` replaces an existing link in `sites-enabled`. |

## Usage Examples

### Get Base Path

```json
{
  "tool": "nginx_config_base_path",
  "parameters": {}
}
```

Example response:

```json
{
  "base_path": "/etc/nginx"
}
```

### List Configuration Files

```json
{
  "tool": "nginx_config_list",
  "parameters": {
    "relative_path": "conf.d"
  }
}
```

The response is an array with one entry per file or directory. These are the fields that matter:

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

### Get Configuration File Content

```json
{
  "tool": "nginx_config_get",
  "parameters": {
    "relative_path": "conf.d/default.conf"
  }
}
```

### Modify Configuration File

```json
{
  "tool": "nginx_config_modify",
  "parameters": {
    "relative_path": "conf.d/default.conf",
    "content": "server {\n    listen 80;\n    server_name example.com;\n    location / {\n        root /usr/share/nginx/html;\n        index index.html;\n    }\n}"
  }
}
```

### Enable Configuration File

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

Example response:

```json
{
  "status": "success",
  "message": "Site enabled and Nginx reloaded successfully",
  "source": "/etc/nginx/sites-available/my-site.conf",
  "destination": "/etc/nginx/sites-enabled/my-site.conf"
}
```

## Important Notes

- `nginx_config_add`, `nginx_config_modify` and `nginx_config_enable` test the configuration and reload Nginx. When Nginx
  rejects it, the change is undone and the call fails.
- `nginx_config_rename` and `nginx_config_mkdir` neither test nor reload.
- `nginx_config_modify` keeps the previous content in the history. `nginx_config_add` with `overwrite` does not.
- Files an [ingress](./ingress) generates cannot be changed.
- Directives that load code into Nginx, such as `load_module`, `js_*` and `perl*`, are refused.
