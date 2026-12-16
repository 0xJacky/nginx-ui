---
outline: [2, 3]
---

# 证书部署

`cert.deploy` 插件把 Nginx UI 签发或续期的证书推送到在 Nginx UI 之外终结 TLS 的地方：CDN、云负载均衡、邮件服务器、NAS。它声明目标类型；用户配置目标并把它们绑定到证书，每当绑定的证书签发或续期，以及用户手动触发时，Nginx UI 都会调用插件，并传入证书、私钥和证书链。

| 方法 | 必需 | 用途 |
| --- | --- | --- |
| `deploy.push` | 是 | 把一个证书推送到一个目标，或检查能否推送。 |
| `deploy.validate` | 否 | 在不访问目标的情况下检查目标配置。 |

插件会收到私钥，因此必须请求 `cert.deploy` 权限，它会如实告诉批准插件的人这一点。插件还应请求 `network`。

## 声明目标类型 {#declaring-target-kinds}

```json [plugin.json]
"capabilities": ["cert.deploy"],
"permissions": ["cert.deploy", "network"],
"deploy": {
  "targets": [
    {
      "code": "mycdn",
      "name": "MyCDN",
      "configuration": {
        "fields": [
          { "key": "api_token", "display_name": "API token", "required": true, "secret": true },
          { "key": "zone_id", "display_name": "Zone ID", "help_text": "Zone the certificate is bound to", "required": true }
        ]
      }
    }
  ]
}
```

`code`、`name` 和 `configuration.fields` 的用法与[通知渠道](./notify.md#configuration-form)相同。`code` 以 `kind` 的形式传入。

`deploy.targets` 按显示顺序排列：Nginx UI 按声明顺序列出一个插件的目标类型，跨插件时按插件 id 排列。

## 推送 {#pushing}

```json
{
  "jsonrpc": "2.0", "id": 47, "method": "deploy.push",
  "params": {
    "kind": "mycdn",
    "config": { "api_token": "tok_live_xxx", "zone_id": "zone_123" },
    "certificate": {
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "certificate_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "private_key_pem": "-----BEGIN EC PRIVATE KEY-----\n...\n-----END EC PRIVATE KEY-----\n",
      "chain_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "not_after": "2026-12-20T08:15:00Z"
    },
    "dry_run": false
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `kind`、`config` | 目标类型及其表单的值。 |
| `certificate.name` | 证书在 Nginx UI 中的名称。 |
| `certificate.domains` | 证书覆盖的域名和 IP 地址。 |
| `certificate.certificate_pem` | 叶证书。 |
| `certificate.private_key_pem` | 叶证书的私钥（PKCS #1、SEC 1 或 PKCS #8）。 |
| `certificate.chain_pem` | 中间证书，叶证书的签发者在前。没有时为空。 |
| `certificate.not_after` | 叶证书的过期时间，RFC 3339。 |
| `dry_run` | 只检查，参见下文。 |
| `locale` | 可选，触发推送的人使用的界面语言，参见下文“语言”。 |

目标需要完整证书链时，把 `certificate_pem` 和 `chain_pem` 拼接起来。

目标接受证书后回复 `{ "message": "..." }`，附上一段变更摘要，例如创建或替换了哪个资源。推送必须是幂等的：推送目标已经在使用的证书也要成功，因为 Nginx UI 会重试，用户也可能再次推送。原因在于配置（令牌已吊销、区域不存在）时回复带 `data.field` 的 `-32003`，其他情况回复 `-32000`。

### 试运行 {#dry-run}

`dry_run: true` 时，不要修改目标上的任何内容。用只读调用检查真正推送所需的条件（目标可访问、凭据有效、资源存在），对必填字段为空的配置回复 `-32003`，并在 `message` 中说明真正推送时会做什么。

### 保护私钥 {#protecting-the-key}

::: danger 警告
- 私钥和 `config` 中的每个值都是机密：绝不能出现在日志、错误或 `message` 中。
- 不要把私钥写入磁盘，除非目标本身需要文件（通过 SSH 推送的插件把它写到目标上，而不是自己的数据目录中）。
- 回复之后不要保留私钥，并且只推送到本次调用的 `config` 指定的地方。
:::

## 校验 {#validating}

`deploy.validate` 包含 `kind`、`config`、可选的 `certificate` 和可选的 `locale`（参见下文“语言”）。在不访问目标的情况下检查配置：对第一个问题回复带 `data.field` 的 `-32003`，否则回复 `{}`。Nginx UI 在保存目标前调用它，并且不会保存被它拒绝的目标。

```json
{
  "jsonrpc": "2.0", "id": 48, "method": "deploy.validate",
  "params": {
    "kind": "mycdn",
    "config": { "cdn_domain": "cdn.example.com" },
    "certificate": {
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "certificate_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "not_after": "2026-12-20T08:15:00Z"
    }
  }
}
```

`certificate` 描述目标将要提供的证书，不含私钥。当目标绑定到一个证书时，Nginx UI 会在保存目标和测试配置时发送它。当目标服务所有证书、Nginx UI 无法读取证书文件，或旧版 Nginx UI 调用插件时，该字段缺省。

在配置依赖证书的地方对照证书检查这些值，例如目标提供的域名：配置中的域名不被证书覆盖时，回复 `-32003`，并在 `data.field` 中给出字段名。配置的通配符应与 DNS SAN 精确比较，普通域名应使用主机名校验，因为证书只覆盖它列出的通配符。未实现 `deploy.validate` 的插件，或只读取 `kind` 和 `config` 的旧插件仍可正常工作：Nginx UI 会退回到只检查配置。

这个检查只是建议性的。Nginx UI 在每次推送前都会重新读取证书文件，因此保存与推送之间被替换的证书会在推送时接受检查。

## 语言 {#locale}

`deploy.push` 和 `deploy.validate` 接受可选的 `locale`：Nginx UI 内置的界面语言代码之一，例如 `zh_CN`、`zh_TW` 或 `fr_FR`。Nginx UI 在知道触发保存、测试或推送的人的语言时发送它，证书签发或续期后的后台推送不携带该字段。空值或未知值表示英语。

只本地化 `-32003` 配置错误的详细文本（Nginx UI 以错误 `55204` 显示它）：`data.field` 仍使用配置字段键，其他消息一律使用英语。忽略该字段的插件仍可正常工作。

## 存储的值 {#stored-values}

目标配置在存储时加密，但任何读取都不会返回已存储的值。只有上一次保存把某个键记录为非机密，且当前表单仍将该键声明为非机密时，读取才会显示该值。其他所有非空值都会显示为脱敏占位符 `__NGINX_UI_REDACTED__`：保存时记录为机密的键、插件不再声明的键、当前没有任何来源提供其目标类型的键，以及在 Nginx UI 记录键之前保存的目标的所有值。空值保持为空。没有任何接口会返回已存储的值；要更换凭据，请输入新的值。

保存时会记录哪些存储键是机密或敏感度未知，因此某个字段不再声明为机密后也不会暴露它的值。读取由记录的键决定，所以插件更新新增、删除或更改字段类型都不需要重新输入：已存储的键保持原有分类，新增的键没有需要隐藏的存储值，删除的键在表单不再提交时被丢弃，更改类型的字段保留其存储值。曾经是机密、现在声明为非机密的字段仍会保持遮罩，直到有人输入新值。

编辑可以对每个被遮罩的存储值回显占位符；宿主会把它解析回存储的明文，并再次把该键记录为机密。用户输入的值会替换存储值，并遵循当前声明。表单省略了被遮罩的非空存储值又没有回显占位符时，会以错误 `55214` 拒绝，因此编辑无法删除它没有看到的凭据。表单按往常方式提交或省略值，即可新增已声明的字段，或清空可读、为空的字段。

有意删除存储值时，提交该键并带上空字符串。宿主会把这种显式清空与未改动的回显区分开，删除该键及其记录。在部署目标编辑器中，机密字段的“清空”按钮发送空字符串；未改动的字段回显占位符，输入后再清空文本会恢复占位符，而不是删除存储值。

在 Nginx UI 记录键之前保存的目标，读取时所有非空值都会显示为占位符。把整个脱敏配置回显一次即可无需重新输入地再次保存，并把每个回显的非空键记录为机密，读取仍保持遮罩。

对已保存目标进行试运行时会发送目标 id（`target_id`），宿主据此解析脱敏表单携带的占位符，客户端无需重新提交凭据。

::: warning 警告
存储凭据会跟随编辑所更改的非机密目标字段：在更改区域、端点或地域时保留占位符，会保留同一个机密并将其指向新的目标。只有有人显式输入新值时凭据才会被替换，因此当目标换主时请为该目标输入它自己的凭据，而不要保留占位符。
:::

## Nginx UI 如何使用它 {#how-nginx-ui-uses-it}

- 只有在插件已启用并持有 `cert.deploy` 权限时才提供它的目标类型。
- 目标可以绑定到一个证书或所有证书。绑定的证书签发或续期时，Nginx UI 把它推送到每个已启用的目标，推送失败时在 30 秒、2 分钟和 10 分钟后重试。每次尝试都会重新读取证书。
- 用户可以手动推送（尝试一次，不重试），也可以用试运行测试目标。
- 每次推送都会连同消息或错误以及尝试次数一起记录，并显示在证书旁边。

`deploy.push` 最多等待 5 分钟，`deploy.validate` 最多等待 30 秒。
