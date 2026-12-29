# MCP 证书管理

## 简介 {#introduction}

这些工具让 AI 代理和自动化工具可以查看 Nginx UI 管理的证书，并通过其 ACME 支持签发新证书。任何工具都不会返回私钥或 DNS 凭证的内容。

## 功能列表 {#feature-list}

| 工具 | 权限范围 | 用途 |
|---|---|---|
| `certificate_list` | `mcp:read` | 列出证书，可按域名筛选 |
| `certificate_get` | `mcp:read` | 获取一张证书，并跟踪仍在进行的签发 |
| `certificate_issue` | `mcp:write` | 签发证书并开启其自动续期 |

## 列出证书 {#list-certificates}

```json
{
  "tool": "certificate_list",
  "parameters": { "filter_by_domain": "example.com" }
}
```

响应示例：

```json
{
  "certificates": [
    {
      "id": 3,
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "key_type": "EC384",
      "challenge_method": "http01",
      "state": "valid",
      "renewal_method": "http01",
      "auto_renewal": true,
      "issuer": "E7",
      "not_before": "2026-12-01T00:00:00Z",
      "not_after": "2027-03-01T00:00:00Z",
      "days_left": 68,
      "renew_at": "2027-01-30T00:00:00Z",
      "ssl_certificate_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/fullchain.cer",
      "ssl_certificate_key_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/private.key"
    }
  ]
}
```

`state` 的取值为 `valid`、`expiring`、`expired`、`failed`、`issuing`、`not_issued`，没有自动续期的证书为 `manual`。

## 签发证书 {#issue-a-certificate}

| 参数 | 说明 |
|---|---|
| `domains` | 必填。证书覆盖的域名或 IP 地址。 |
| `name` | 证书所属的站点配置。默认为第一个域名。 |
| `challenge_method` | `http01`（默认）或 `dns01`。通配符域名需要 `dns01`。 |
| `dns_credential_id` | `dns01` 使用的 DNS 凭证。未提供有效凭证时，错误信息会按 ID 和名称列出已保存的凭证。 |
| `key_type` | `EC256`、`EC384`（默认）、`RSA2048`、`RSA3072` 或 `RSA4096`。 |
| `acme_user_id` | 代替默认账户使用的 ACME 账户。ID 不存在时会被拒绝，错误信息会按 ID 和名称列出已保存的账户。 |
| `replace_existing` | 即使已有名称和密钥类型相同且可用的证书，或另一个名称的证书以该密钥类型覆盖相同的域名、使用相同的文件，仍重新签发。 |

```json
{
  "tool": "certificate_issue",
  "parameters": { "domains": ["example.com"], "name": "example.com" }
}
```

调用最多等待 20 秒，并以上述格式返回证书。如果 CA 需要更长时间，`state` 为 `issuing`，签发会在后台继续，客户端断开连接后也是如此。用返回的 `id` 调用 `certificate_get` 可读取结果：`last_error` 说明 `failed` 的签发为何没有成功。

```json
{
  "tool": "certificate_get",
  "parameters": { "id": 3 }
}
```

要重新签发证书，请传入签发时使用的 `name`。如果为相同的域名（不区分顺序和大小写）指定了其他名称，调用会被拒绝，错误信息会指出已有的证书。设置 `replace_existing` 后，会将其签发为第二张证书，它可能写入与第一张相同的文件。

如果签发因内部错误中断，调用会报告错误，证书变为 `failed`。重试前请先用 `certificate_list` 检查，因为 CA 可能已经计入该订单。如果 `last_error` 说明证书已签发并保存，则无需重新签发：自动续期会在大约 12 小时后将其加载到 Nginx 并发送到节点，不会产生新订单。

新证书会被保存，但不会被任何站点使用。请用 `nginx_config_modify` 在站点配置中引用其路径。

::: warning 速率限制
每次签发都会向 CA 提交订单，失败的也会计入。为避免触及速率限制，通过 MCP 发起的签发同一时间只能运行一个。除非设置 `replace_existing`，否则仍然可用的证书，或以其他名称覆盖相同域名的证书会被保留。
:::
