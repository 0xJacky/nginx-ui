# MCP Upstream Status

`upstream_status` shows the servers Nginx proxies to and whether their `host:port` answers. An AI agent can use it to
find out why a site returns `502` or `504`. It is read-only and needs the `mcp:read` scope.

It covers every `upstream` block, wherever it is defined, and the addresses that sites and streams proxy to directly.
It never checks an address that the Nginx configuration does not use, so it cannot scan your network.

## Parameters

| Parameter | Description |
|---|---|
| `filter` | Only show upstreams and addresses whose name, address or configuration file contains this text. |
| `refresh` | `true` checks every server now. This takes a few seconds when servers do not answer. Otherwise the results of the last periodic check are returned. |

## Example

```json
{
  "tool": "upstream_status",
  "parameters": { "filter": "backend", "refresh": true }
}
```

```json
{
  "check_enabled": true,
  "upstreams": [
    {
      "name": "backend",
      "config_path": "/etc/nginx/conf.d/upstream-backend.conf",
      "servers": [
        { "address": "192.0.2.1:8080", "state": "on", "weight": 2, "health": "online", "latency_ms": 1.4 },
        { "address": "192.0.2.2:8080", "state": "drain", "health": "offline" }
      ]
    }
  ],
  "direct": []
}
```

- `upstreams` holds the `upstream` blocks, `direct` the addresses that are proxied to without one.
- `state` is what the configuration says: `on`, `drain` or `down`.
- `health` is what the check found: `online`, `offline`, `check_failed` when the check itself could not run, or `unknown`
  when the server has not been checked. A server is not checked while its check is off under
  **Upstream** > **Upstream Sockets**, or `check_enabled` is `false`.

`online` means that the port accepts connections, or that the plugin check set for the server passed. It does not mean
that the application behind it works. See [Check the health of servers](./upstreams#check-the-health-of-servers).
