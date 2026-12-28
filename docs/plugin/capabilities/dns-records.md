---
outline: [2, 3]
---

# DNS Record Management

The `dns.records` capability lets a plugin list, create, update and delete
ordinary DNS records in DNS Domains and the site editor. It is independent of
[`dns01`](./dns01.md): implementing record management alone does not provide
ACME DNS-01 challenges.

::: warning Requires Nginx UI v3.5.0
Nginx UI v3.4.0 and earlier do not know this capability and reject the whole
plugin with `unknown capability "dns.records"`. Set
[`min_nginx_ui_version`](../versioning.md#the-minimum-nginx-ui-version) to
`3.5.0`, so that the plugin states which release it needs.
:::

## Declaring a Provider

```json [plugin.json]
"min_nginx_ui_version": "3.5.0",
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

For each `dns01` provider code, the enabled plugin with the lexicographically
lowest ID wins, except that `com.nginxui.dns01` always wins its `dns01` codes.
When an enabled `dns01` plugin owns a code and also declares `dns.records` for
it, that plugin owns the DNS-record code even if another plugin with a lower
ID declares `dns.records` for the same code. If the `dns01` owner does not
declare `dns.records` for the code, no other plugin can use that code for
records; a records-only plugin must choose a different code. The official
DNS-01 plugin owns its more than 200 provider codes. When no enabled `dns01`
plugin owns a code, the enabled `dns.records` plugin with the lowest ID wins.
Built-in DNS record providers take precedence over plugins for their codes.

A credential records its plugin owner; if a different plugin takes over the
code, edit the credential and explicitly confirm the new owner before it can
receive the stored values. Review the owner carefully: confirmation permits
that plugin to use the credential. A credential without a recorded owner needs
this confirmation too before a plugin can manage records with it. When a
credential is switched to another provider, only the values named by the form
of the new provider are kept, see [Switching the Provider](./dns01.md#switching-the-provider).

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
`priority`, `weight`, `proxied` and `comment`. Names are relative to `domain`;
use `@` for the zone apex, not a fully qualified name. Responses include the
provider-assigned `id`. `line` is the vendor's own line code; listing available
lines is not part of this capability yet.

The host converts internationalized labels in the list `name` filter and in
create and update record names to lowercase ASCII (punycode) before sending
them to the plugin. Plugins should return relative names in the same form.

The `name` list filter is a case-insensitive substring of the relative name.
An empty filter matches all names. Plugins must fetch every vendor page and
return an error rather than a successful partial result if fetching any page
fails.

For create, unset optional values use the vendor's defaults. For update,
present optional values replace the current values; an unset optional value
keeps its current value, including `line`. `false` and `0` are meaningful when
explicitly supplied.
An empty or omitted `comment` clears the comment on update.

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
