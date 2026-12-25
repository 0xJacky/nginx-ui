---
outline: [2, 3]
---

# DNS Record Management

The `dns.records` capability lets a plugin list, create, update and delete
ordinary DNS records in DNS Domains and the site editor. It is independent of
[`dns01`](./dns01.md): implementing record management alone does not provide
ACME DNS-01 challenges.

## Declaring a Provider

```json [plugin.json]
"capabilities": ["dns.records"],
"permissions": ["network"],
"dns_records": {
  "providers": [{
    "name": "MyDNS",
    "code": "mydns",
    "links": { "api": "https://mydns.example/docs/api" },
    "form": {
      "fields": [{
        "key": "MYDNS_API_TOKEN",
        "label": "API token",
        "group": "credential",
        "secret": true
      }]
    }
  }]
}
```

The provider code and credential form follow the
[DNS-01 provider rules](./dns01.md#declaring-providers). When the same plugin
declares the same code for both capabilities, both declarations must use the
same form. Translate provider names and form labels using
[`content.locales`](./content.md#translations).

Provider codes are owned by the enabled plugin that registers them. The
built-in DNS record implementations take precedence over plugin record
providers using the same code. A credential records its plugin owner; if a
different plugin takes over the code, edit the credential and explicitly
confirm the new owner before it can receive the stored values. Review the
owner carefully: confirmation permits that plugin to use the credential.

## Methods

Every request contains the provider `code` as `provider`, the DNS zone as
`domain`, and `config`, a map containing the credential and setting values.
Never include credential values in logs or error messages.

| Method | Additional parameters | Result |
| --- | --- | --- |
| `dns.records.list` | Optional `type` and `name` filters | `{ "records": [...] }` |
| `dns.records.create` | `record` | `{ "record": { ... } }` |
| `dns.records.update` | Provider-assigned `id` and `record` | `{ "record": { ... } }` |
| `dns.records.delete` | Provider-assigned `id` | `{}` |

A record contains `type`, `name`, `content` and `ttl`, and can contain `line`,
`priority`, `weight`, `proxied` and `comment`. Responses include the
provider-assigned `id`. Optional values may be absent; `false` and `0` are
meaningful values when supplied.

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "dns.records.create",
  "params": {
    "provider": "mydns",
    "config": { "MYDNS_API_TOKEN": "example-token" },
    "domain": "example.com",
    "record": { "type": "A", "name": "www", "content": "192.0.2.1", "ttl": 300 }
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "record": { "id": "record-1", "type": "A", "name": "www", "content": "192.0.2.1", "ttl": 300 }
  }
}
```

Return an error instead of an empty result when the provider operation fails.
Use `-32003` and `data.field` for an invalid credential field, and `-32000`
for other failures. The DNS-record JSON-RPC vectors in
[plugin-spec](https://github.com/nginxui/plugin-spec) show the four methods and
an invalid-configuration response.
