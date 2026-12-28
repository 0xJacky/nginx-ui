# MCP Traffic Inspection

The inspect tools let an AI agent investigate the traffic that traffic inspection (the **Intelligence** menu) records:
what a site serves, who attacks it, which requests fail or are slow, and which clients to block. They only have data
while inspection runs and for the sites and streams it is turned on for.

## Tools

| Tool | Scope | What it does |
|---|---|---|
| `inspect_status` | `mcp:read` | Whether inspection runs, what it received and dropped, the database size, the mode, and which sites and streams are inspected. |
| `inspect_overview` | `mcp:read` | Totals of the traffic a filter selects: requests, status classes, bytes, latency percentiles, findings. `series: true` adds the traffic over time. |
| `inspect_top` | `mcp:read` | The top values of a `dimension`, such as `client`, `host`, `path`, `country` or `rule`, ranked `by` requests or bytes. |
| `inspect_events` | `mcp:write` | Stored requests and stream sessions, newest first or sorted by a column such as `duration_ms` or `bytes_received`. |
| `inspect_event` | `mcp:write` | One stored request with its headers, body when captured, TLS, upstream attempts and findings. |
| `inspect_findings` | `mcp:write` | What detection found: the rule, client, field and excerpt, and the request it belongs to. |
| `inspect_clients` | `mcp:read` | The clients with the highest risk score, or the profile of one `address`. |
| `inspect_blocks` | `mcp:read` | Active blocks, exceptions, and the blocklist sources that serve the blocks to nginx. |
| `inspect_block_add` | `mcp:write` | Block an address, network or country, optionally for some `minutes`. |
| `inspect_block_remove` | `mcp:write` | Lift a block by its `id`. |
| `inspect_exception_add` | `mcp:write` | Never block an address or network. Blocks inside it are removed. |
| `inspect_exception_remove` | `mcp:write` | Remove an exception by its `id`. |

The tools that return single requests and findings need `mcp:write`, as their REST routes need `api:write`: requests
carry paths, user agents and other personal data. Read-only users and the tokens they created can not call them. For the
same reason, a read-only caller can not relate clients to what they asked for: `inspect_overview` and `inspect_top` refuse
a filter on a client together with one on a path or a user agent, and `inspect_top` also refuses to group the `path` or
`user_agent` of chosen clients, or the `client` of chosen paths or user agents.

## Filters

The tools that read traffic share these parameters, the same filter the Intelligence pages use. Every value a tool
returns, such as a host, a client or a rule, can narrow the next call.

| Parameter | Description |
|---|---|
| `since` | How far back to look, such as `15m`, `6h` or `7d`. The last hour by default. |
| `from`, `to` | A time range, RFC 3339 or Unix seconds. `from` wins over `since`. |
| `kind` | `http` or `stream`. |
| `host`, `client`, `country`, `method`, `path`, `upstream`, `sni`, `tls_protocol`, `user_agent`, `server_port` | Exact values. |
| `path_like` | Text the path contains. |
| `status` | An exact status such as `404`, or a class such as `5xx`. |
| `rule`, `category`, `min_severity`, `flagged` | Narrow to what detection found. |
| `min_duration_ms`, `min_bytes_received` | Slow requests, large requests. |
| `where` | Groups of conditions as JSON, for what the single fields cannot say. |

Lists return at most 200 rows a call; the next page continues from `next` (`before`) or `next_offset` (`offset`).

## Blocking from an agent

Blocks deny nothing until a blocklist source of the kind **inspect** is applied to sites. `inspect_blocks` returns
the sources; when the list is empty, blocks are only recorded.

The write tools keep the safeguards of the interface: a network that contains the loopback address or the address of
the MCP client is refused, so is the country of the MCP client and anything inside an exception. A block records
the token or user that made it. In the demo they are refused.

## Example

```json
{
  "tool": "inspect_top",
  "parameters": { "dimension": "client", "since": "24h", "status": "4xx" }
}
```

```json
{
  "tool": "inspect_block_add",
  "parameters": { "cidr": "203.0.113.7", "reason": "SQL injection probes", "minutes": 1440 }
}
```
