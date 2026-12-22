---
outline: [2, 3]
---

# Health Checks

A `probe` plugin adds ways to check whether a site or an upstream server is
healthy, beyond the built-in checks: a TCP banner, a database login, a status
API. Its kinds appear as choices in a site's health check and as the check
method of an upstream server, and Nginx UI runs the chosen kind on the check's
schedule.

| Method | Required | Purpose |
| --- | --- | --- |
| `probe.check` | yes | Check one target once. |

A `probe` plugin needs no permission to receive calls, but should request
`network` since it reaches out to the target.

## Declaring Kinds

```json [plugin.json]
"capabilities": ["probe"],
"permissions": ["network"],
"probe": {
  "kinds": [
    {
      "code": "tcp-banner",
      "name": "TCP banner",
      "configuration": {
        "fields": [
          { "key": "port", "type": "number", "display_name": "Port", "required": true },
          { "key": "expect", "display_name": "Expected banner prefix", "help_text": "For example SSH-2.0" }
        ]
      }
    }
  ]
}
```

| Field | Required | Meaning |
| --- | --- | --- |
| `code` | yes | Identifier of the kind, see [Naming](../naming.md#provider-and-kind-codes). Unique in the manifest. |
| `name` | yes | Name of the kind, an English source string translated by the interface gettext. |
| `configuration.fields` | no | The fields of the check form, see [Configuration Form](./notify.md#configuration-form). |

The `name` and the labels of the check form are translated by the interface
gettext from the plugin's [`content.locales`](./content.md#translations) or
from `registerTranslations` in its browser bundle, and shown in English when a
translation is missing.

## Checking

```json
{
  "jsonrpc": "2.0", "id": 34, "method": "probe.check",
  "params": { "kind": "tcp-banner", "target": "https://example.com", "config": { "port": "22", "expect": "SSH-2.0" }, "timeout_seconds": 10 }
}
```

| Field | Meaning |
| --- | --- |
| `kind` | The `code` of the kind. |
| `target` | What to check, see [Targets](#targets). |
| `config` | The values of the check form. Treat them as secret. |
| `timeout_seconds` | How long Nginx UI waits. Finish within it. |

### Targets

| Checked | `target` |
| --- | --- |
| A site | The site URL, or the custom target of the health check. |
| An upstream server | `<scheme>://<host>:<port>`. The scheme is the one of the pass directive that uses the server (`http`, `https`, `grpc` or `grpcs`), or `tcp` when there is none, as in a stream. A unix socket is passed as `unix:<path>`. |

A kind uses the parts it needs, a TCP check only the host name. One that asks
for the port in its form should fall back to the port of the target when the
field is empty, so the same form works for an upstream server.

```json
{ "jsonrpc": "2.0", "id": 34, "result": { "status": "down", "latency_ms": 10000, "message": "no banner within 10s" } }
```

| Field | Meaning |
| --- | --- |
| `status` | `up`, `down` or `degraded`. |
| `latency_ms` | How long the check took, not negative. |
| `message` | Detail shown to the person, expected whenever `status` is not `up`. Never a credential. |

`degraded` means the target answers, but not as well as it should: slowly,
partly failing, or with a warning. A target that is down or does not answer
in time is a **result**: report `down` with a message. Answer an error only
when the check itself cannot run: `-32003` with `data.field` for a
configuration it cannot use, `-32000` otherwise.

Nginx UI shows a failed call (an error, a timeout, a missing plugin)
differently from `down`, so the person can tell a down target from a check
that did not run. It counts `degraded` as online with a message and allows
five seconds beyond `timeout_seconds`.

## Upstream Servers

On **Upstream → Upstream Sockets**, the check method of a server can be changed
from the built-in TCP or TLS connect to a plugin kind, with an interval (60
seconds by default) and a timeout (5 seconds by default) of its own. A new
interval takes effect with the next sweep of the upstream check, so it is never
shorter than the interval of that check.

The result is only shown. Nginx UI does not mark a server `down`, change its
configuration or influence how nginx balances requests.
