# MCP Nginx Service Management

## Introduction

These tools let AI agents and automation tools query the status of Nginx, reload its configuration and restart it. None
of them has parameters.

## Feature List

| Tool | Scope | Purpose |
|---|---|---|
| `nginx_status` | `mcp:read` | Whether Nginx runs, and the result of the last command |
| `reload_nginx` | `mcp:write` | Load the changed configuration without dropping connections |
| `restart_nginx` | `mcp:write` | Stop and start Nginx |

### Get Nginx Status

`nginx_status` returns `running`, and the output (`message`) and `level` of the last Nginx command that Nginx UI ran:

```json
{
  "running": true,
  "message": "",
  "level": -1
}
```

When the last command failed, for example a rejected reload, the tool returns its output as an error instead.

### Reload Nginx

`reload_nginx` applies changes to the configuration. When Nginx is not running, it is started.

The [configuration tools](./mcp-config) reload Nginx themselves, so you rarely need this one after them.

### Restart Nginx Service

`restart_nginx` restarts Nginx. Prefer `reload_nginx` for configuration changes.

::: warning
A restart ends open connections.
:::
