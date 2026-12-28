---
outline: [2, 3]
---

# DNS 记录管理

`dns.records` 能力让插件可以在 DNS 域名和站点编辑器中列出、创建、更新和删除普通的 DNS 记录。它与 [`dns01`](./dns01.md) 相互独立：只实现记录管理并不会提供 ACME DNS-01 验证。

::: warning 需要 Nginx UI v3.5.0
Nginx UI v3.4.0 及更早版本不认识这个能力，会以 `unknown capability "dns.records"` 拒绝整个插件。请把 [`min_nginx_ui_version`](../versioning.md#the-minimum-nginx-ui-version) 设为 `3.5.0`，写明插件需要的版本。
:::

## 声明服务商 {#declaring-a-provider}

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

服务商 `code` 和凭据表单遵循 [DNS-01 的服务商规则](./dns01.md#declaring-providers)。同一个插件为两种能力声明同一个 `code` 时，两处声明必须使用相同的表单。服务商名称和表单标签通过 [`content.locales`](./content.md#translations) 翻译。

对于每个 `dns01` 服务商 `code`，由 ID 按字典序最小的已启用插件提供；例外是 `com.nginxui.dns01`，它始终拥有自己的 `dns01` `code`。如果拥有某个 `code` 的已启用 `dns01` 插件也为它声明了 `dns.records`，那么该 `code` 的 DNS 记录同样归这个插件，即使另一个 ID 更小的插件也为同一个 `code` 声明了 `dns.records`。如果该 `dns01` 插件没有为这个 `code` 声明 `dns.records`，其他插件都不能用这个 `code` 管理记录；只管理记录的插件必须选用别的 `code`。官方 DNS-01 插件拥有其 200 多个服务商 `code`。没有已启用的 `dns01` 插件拥有某个 `code` 时，由 ID 最小的已启用 `dns.records` 插件提供。对于内置 DNS 记录服务商的 `code`，内置服务商优先于插件。

凭据会记录它所属的插件。如果另一个插件接管了该 `code`，用户需要编辑凭据并明确确认新的所属插件，之后该插件才能收到已保存的值。请仔细核对所属插件：确认后，该插件就可以使用这个凭据。没有记录所属插件的凭据同样需要先确认，插件才能用它管理记录。把凭据改为另一个服务商时，只保留新服务商的表单声明过的值，参见[更换服务商](./dns01.md#switching-the-provider)。

## 方法 {#methods}

每个请求都包含：服务商 `code`（字段名为 `provider`）、DNS 区域 `domain`，以及 `config`，即包含凭据值和设置值的映射。绝不要在日志或错误消息中包含凭据的值。

| 方法 | 其他参数 | 结果 |
| --- | --- | --- |
| `dns.records.list` | 可选的 `type` 和 `name` 筛选条件 | `{ "records": [...] }` |
| `dns.records.create` | `record` | `{ "record": { ... } }` |
| `dns.records.update` | 服务商分配的 `id` 和 `record` | `{ "record": { ... } }` |
| `dns.records.delete` | 服务商分配的 `id` | `{}` |

记录包含 `type`、`name`、`content` 和 `ttl`，还可以包含 `line`、`priority`、`weight`、`proxied` 和 `comment`。名称相对于 `domain`；区域顶点使用 `@`，不要使用完全限定域名。响应中包含服务商分配的 `id`。`line` 是服务商自己的线路代码；列出可用线路目前还不属于这个能力。

对于列表的 `name` 筛选条件，以及创建和更新时的记录名称，宿主会先把其中的国际化标签转换为小写 ASCII（punycode），再发送给插件。插件应以同样的形式返回相对名称。

列表的 `name` 筛选条件按相对名称的子串匹配，不区分大小写。空的筛选条件匹配所有名称。插件必须获取服务商的每一页结果；任何一页获取失败时，应返回错误，而不是返回看似成功的部分结果。

创建时，未设置的可选值使用服务商的默认值。更新时，提供的可选值会替换当前值；未设置的可选值保持当前值，包括 `line`。明确提供的 `false` 和 `0` 是有意义的值。更新时，`comment` 为空或省略会清除备注。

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

服务商操作失败时，请返回错误，而不是空结果。凭据字段无效时使用 `-32003` 和 `data.field`，其他失败使用 `-32000`。[plugin-spec](https://github.com/nginxui/plugin-spec) 中的 DNS 记录 JSON-RPC 示例数据展示了这四个方法和一个配置无效的响应。
