# MCP Nginx 服务管理

## 简介

这些工具让 AI 代理和自动化工具查询 Nginx 的状态、重载配置和重启 Nginx。它们都没有参数。

## 功能列表

| 工具 | 权限范围 | 用途 |
|---|---|---|
| `nginx_status` | `mcp:read` | Nginx 是否在运行，以及上一条命令的结果 |
| `reload_nginx` | `mcp:write` | 加载修改后的配置，不中断连接 |
| `restart_nginx` | `mcp:write` | 停止并启动 Nginx |

### 获取 Nginx 状态

`nginx_status` 返回 `running`，以及 Nginx UI 上一次执行的 Nginx 命令的输出（`message`）和 `level`：

```json
{
  "running": true,
  "message": "",
  "level": -1
}
```

如果上一条命令失败（例如重载被拒绝），工具会以错误的形式返回它的输出。

### 重新加载 Nginx

`reload_nginx` 使配置更改生效。如果 Nginx 没有运行，则会启动它。

[配置文件工具](./mcp-config)会自行重载 Nginx，因此在它们之后通常不需要再调用此工具。

### 重启 Nginx 服务

`restart_nginx` 重启 Nginx。修改配置后请优先使用 `reload_nginx`。

::: warning 注意
重启会断开现有连接。
:::
