# 证书迁移指南

证书颁发机构（CA）和 CA/Browser Forum 的规则一直在变。有些变化会让证书直接无法续期，有些则需要在生效前改一下设置。Nginx UI
会用已知的变化逐一检查它管理的证书，每条适用的变化都会作为一条**建议**列出，并说明该怎么处理。

## 在哪里查看

- **证书列表**：**需要处理**筛选会列出至少有一条建议的证书，迁移指南会列出所有建议及其修复方式。针对节点本身的建议（例如续期阈值）也在这里显示。
- **证书编辑器**：显示该证书的建议。
- **通知**：每条新建议只通知一次，见[通知](#通知)。
- **命令行**：`nginx-ui cert audit` 和 `nginx-ui ctl certificates audit`，见[命令行](#命令行)。

每条建议都有严重程度和状态：

| 严重程度 | 含义 |
| --- | --- |
| 错误 | 证书已经无法续期。 |
| 警告 | 证书暂时还能用，但需要在变化生效前或证书过期前处理。 |

变化已经生效的建议显示为**已生效**；尚未生效的显示为**即将生效**，并附上生效日期。

## 检查范围

只检查 Nginx UI 通过 ACME 签发的证书，也就是由它自己申请和续期的证书。上传或导入的证书、自签名证书以及从其他节点同步来的证书都不检查，因为
Nginx UI 不负责续期它们。

| 建议 | 严重程度 | 修复方式 |
| --- | --- | --- |
| [不再签发 OCSP Must-Staple](#must-staple-unsupported) | 错误 | 一键修复 |
| [Buypass 已停止签发证书](#ca-discontinued) | 错误 | 引导修复 |
| [自动续期已关闭](#auto-renewal-disabled) | 警告 | 一键修复 |
| [不再签发客户端认证用途](#client-auth-eku-removed) | 警告 | 手动处理 |
| [DNS-01 验证不可用](#validation-unavailable) | 警告 | 引导修复 |
| [续期阈值对更短的有效期来说过长](#renewal-interval-too-long) | 警告 | 引导修复 |
| [证书签发后过早续期](#renew-after-issuance-too-short) | 警告 | 引导修复 |

## 不再签发 OCSP Must-Staple {#must-staple-unsupported}

**影响范围**：由 Let's Encrypt 签发、并开启了 **OCSP Must-Staple** 的证书。

**原因**：自 2025-05-07 起，Let's Encrypt 会拒绝所有要求 OCSP Must-Staple 的新订单和续期请求，报错为
`OCSP must-staple extension is no longer available`。Let's Encrypt 的 OCSP 服务已于 2025-08-06 停止。详见
[Let's Encrypt 的公告](https://letsencrypt.org/2024/12/05/ending-ocsp/)。

**处理方法**：点击**修复**（或运行 `nginx-ui cert fix --cert <证书> --rule must_staple_unsupported`），为该证书关闭 OCSP
Must-Staple。当前正在使用的证书在重新签发前仍带有该扩展，所以修复后请在证书编辑器中点击**立即续期**。

**如果忽略**：每次续期都会失败，证书最终过期。

## Buypass 已停止签发证书 {#ca-discontinued}

**影响范围**：ACME 账户使用 Buypass ACME 目录（正式或测试环境）的证书。

**原因**：Buypass 已停止签发 TLS 证书，最后一批证书于 2025-10-31 签发，其 ACME 目录现在返回 `404`。详见
[Buypass 的公告](https://www.buypass.com/products/tls-ssl-certificates/discontinues-issuance-of-tls-ssl-certificates)。

**处理方法**：为证书选择其他 CA 的 ACME 账户（如果还没有，先在**证书 > ACME 用户**中创建一个），然后重新签发证书。

**如果忽略**：每次续期都会失败，证书最终过期。

## 自动续期已关闭 {#auto-renewal-disabled}

**影响范围**：由你关闭了自动续期的证书。以下情况不会报告：

- 因所属站点配置被禁用而暂停的续期，它们会随配置重新启用而恢复；
- 由 Nginx UI 自行关闭的续期：已删除的 [Ingress](./ingress.md) 的证书、被另一种密钥类型的证书取代的 Ingress
  证书，以及被导入的现有文件覆盖的证书。重新开启这类续期，会续期一张已无人使用的证书，或覆盖导入的文件。

Nginx UI 从引入这些建议的版本开始记录续期是由谁关闭的。在此之前由它自行关闭的续期，会和你自己关闭的续期一样被报告。如果这类证书不需要续期，可以[忽略该建议](#忽略建议)或删除证书。

**原因**：证书有效期越来越短，手动续期的证书需要越来越频繁地续期：

- CA/Browser Forum 规定的证书最长有效期：自 2026-03-15 起为 200 天，自 2027-03-15 起为 100 天，自 2029-03-15 起为 47 天。
- Let's Encrypt 证书的默认有效期将于 2027-02-10 改为 64 天，2028-02-16 改为 45 天。详见 Let's Encrypt 的
  [即将推出的功能](https://letsencrypt.org/upcoming-features/)和[证书配置文件](https://letsencrypt.org/docs/profiles/)。

**处理方法**：点击**修复**（或运行 `nginx-ui cert fix --cert <证书> --rule auto_renewal_disabled`），重新开启自动续期。

**如果忽略**：每次证书到期前都需要你自己手动续期。

## 不再签发客户端认证用途 {#client-auth-eku-removed}

**影响范围**：由 ZeroSSL、Let's Encrypt 或 Google Trust Services 签发，且被站点或 Stream 配置通过 `proxy_ssl_certificate`、
`grpc_ssl_certificate` 或 `uwsgi_ssl_certificate` 作为客户端证书提供给上游的证书。建议中会列出相关配置，并说明当前证书是否仍带有客户端认证用途。

**原因**：这些 CA 已不再签发带 TLS Client Authentication 扩展密钥用途（EKU）的证书：

| CA | 起始时间 |
| --- | --- |
| ZeroSSL | 2025-10-14（[公告](https://help.zerossl.com/hc/en-us/articles/30908943042077)） |
| Let's Encrypt | 2026-02-11（[公告](https://letsencrypt.org/2025/05/14/ending-tls-client-authentication/)） |
| Google Trust Services | 自 2026-04-13 那一周起拒绝要求该用途的 CSR（[公告](https://developers.google.com/public-key-infrastructure/updates/may2025-clientauth)） |

因此下次续期拿到的证书只能用于服务器认证，会校验客户端证书的上游可能拒绝它。

**处理方法**：这需要在 Nginx UI 之外处理。申请一张专门用于客户端认证的证书，例如由上游信任的私有 CA 签发，然后把建议中列出的指令改为指向这张证书。证书不再被用作客户端证书后，这条建议就会消失。

**如果忽略**：下次续期后，到这些上游的连接可能失败。

## DNS-01 验证不可用 {#validation-unavailable}

**影响范围**：DNS 凭据已被删除或从未设置的 DNS-01 证书，以及其 DNS 服务商没有任何已安装并启用的插件提供的 DNS-01 证书（例如
[DNS-01 插件](./config-plugin.md#dns-01-插件)被禁用或卸载）。HTTP-01 证书不在检查范围内。

**原因**：每次续期都会重新验证域名，质询无法完成的证书就无法续期。CA 复用此前验证结果的期限也在缩短，详见 Let's Encrypt 的
[即将推出的功能](https://letsencrypt.org/upcoming-features/)。

**处理方法**：按引导为证书选择一个已有的 DNS 凭据。如果是服务商缺失，请安装并启用提供该服务商的插件。

**如果忽略**：下次续期会失败。

## 续期阈值对更短的有效期来说过长 {#renewal-interval-too-long}

**影响范围**：这条建议针对节点，而不是某一张证书。当节点上有使用默认配置文件的 Let's Encrypt 证书，且
[证书续期阈值](./config-cert.md#certrenewalinterval)（`RenewalInterval`）超过即将实行的 Let's Encrypt 有效期的一半时，就会报告。它会在新有效期生效前 90 天出现。

**原因**：Let's Encrypt 证书的默认有效期将于 2027-02-10 改为 64 天，2028-02-16 改为 45 天（详见 Let's Encrypt 的
[即将推出的功能](https://letsencrypt.org/upcoming-features/)和[证书配置文件](https://letsencrypt.org/docs/profiles/)）。阈值是开始续期时证书剩余的有效天数，所以阈值超过有效期的一半时，证书在有效期还没过半时就会续期。默认的 30 天适用于 64 天的证书，但不适用于 45 天的证书。

**处理方法**：在**偏好设置 > 证书**中调低**证书续签阈值**（或修改 `app.ini` 中 `[cert]` 段的 `RenewalInterval`），最多为新有效期的一半：64 天的证书为 32 天，45 天的证书为 22 天。

**如果忽略**：证书续期会比实际需要的更频繁。这条建议只能按“所有证书”的范围忽略，不能按单张证书忽略。

## 证书签发后过早续期 {#renew-after-issuance-too-short}

**影响范围**：这条建议针对节点，而不是某一张证书。当 [`RenewAfterIssuanceDays`](./config-cert.md#renewafterissuancedays) 设置为小于 7 天，且节点上有自动续期的
Let's Encrypt 证书时，就会报告。使用 `shortlived` 配置文件的证书不受该选项影响，因此不计入。

**原因**：Let's Encrypt [在 7 天内最多为同一组域名签发 5 张证书](https://letsencrypt.org/docs/rate-limits/#new-certificates-per-exact-set-of-identifiers)，之后每 34 小时才多允许一张。每天续期会超出这个限制；每隔几天续期，则几乎没有余量留给重试、手动重新签发，以及申请同一张证书的其他节点。

**处理方法**：在**偏好设置 > 证书**中把**签发后续签**（或 `app.ini` 中 `[cert]` 段的 `RenewAfterIssuanceDays`）设置为至少 7 天，或设置为 `0`，只按剩余有效期续期。

**如果忽略**：Let's Encrypt 可能拒绝续期。Nginx UI 会在 12 小时后重试，期间正在使用的证书仍然有效。这条建议只能按“所有证书”的范围忽略，不能按单张证书忽略。

## 忽略建议

如果某条建议不适用于你，可以忽略它。忽略有三种范围：

| 范围 | 覆盖内容 |
| --- | --- |
| 一张证书的一条建议 | 该证书的这条建议。 |
| 一张证书的所有建议 | 为该证书报告的所有内容。 |
| 所有证书的一条建议 | 所有证书（包括以后新增的）的这条建议。节点级建议 `renewal_interval_too_long` 和 `renew_after_issuance_too_short` 也用这种方式忽略。 |

忽略是永久的：它会一直保留到你手动恢复为止，证书续期后也不会失效，只有删除证书时才会随之删除。被忽略的建议不计入**需要处理**，不会触发通知，也不影响
`audit` 的退出状态。选择显示已忽略的建议时仍会列出它们，修复功能也照常可用。

## 通知

Nginx UI 会在启动时以及之后每六小时检查一次建议。每张证书的每条新建议只按其严重程度发送一次错误或警告通知，只要它一直存在就不会重复通知。建议消失后如果再次出现，会重新通知。被忽略的建议永远不会通知。

[DNS-01 验证](#validation-unavailable)建议中“没有已启用的插件提供该 DNS 服务商”这一情况，要在首次发现至少一小时后的检查中仍然存在才会通知，这样插件仍在安装（例如刚升级完）或正在重启时不会误报。

## 命令行

### 离线：`nginx-ui cert`

这些命令直接读取节点的数据库，因此无论 Nginx UI 是否在运行都可以使用。请在节点上运行，并指定本次安装的配置文件：

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit
```

在官方 Docker 镜像中，配置文件为 `/etc/nginx-ui/app.ini`：

```shell
docker exec nginx-ui nginx-ui --config /etc/nginx-ui/app.ini cert audit
```

`cert audit` 会打印一张表格，每条建议一行，随后列出每条建议的处理方法和本页对应章节的链接（命令输出为英文）：

```text
CERTIFICATE              RULE                       SEVERITY  STATE             FIX     SUMMARY
example.com (#1)         must_staple_unsupported    error     since 2025-05-07  auto    Let's Encrypt rejects every order that asks for OCSP Must-Staple, so this certificate cannot renew.
                         auto_renewal_disabled      warning   active            auto    Certificate lifetimes are getting shorter, so a certificate that is not renewed automatically expires sooner.
legacy.example.org (#2)  ca_discontinued            error     since 2025-10-31  guided  Buypass stopped issuing TLS certificates and its ACME directories are gone, so this certificate cannot renew.
(node)                   renewal_interval_too_long  warning   from 2027-02-10   guided  The renewal threshold is more than half of the shorter Let's Encrypt lifetime, so certificates renew before half of it has passed.
```

| 选项 | 作用 |
| --- | --- |
| `--json` | 输出与 `GET /api/cert_advisories` 相同的结构：`rules`、`findings`、`ignores` 和 `counts`。 |
| `--rule <id>` | 只报告这条建议，可重复使用以指定多条。 |
| `--include-ignored` | 同时列出已忽略的建议。 |

`cert audit` 的退出状态：

| 状态 | 含义 |
| --- | --- |
| `0` | 没有需要处理的建议，已忽略的建议不计入。 |
| `3` | 至少有一条建议需要处理。 |
| `1` | 审计无法完成，例如规则名称未知或数据库无法读取。 |

因此可以用作 cron 或 CI 中的检查：

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit --rule must_staple_unsupported
if [ $? -eq 3 ]; then
  echo "a certificate can no longer renew" >&2
fi
```

::: warning 离线时不检查 DNS 服务商
DNS 服务商由插件提供，而插件只有在服务运行时才会加载。因此 `cert audit` 无法判断 DNS-01 证书的服务商是否由某个插件提供，它会跳过
[DNS-01 验证不可用](#validation-unavailable)中的这部分检查，而不是给每张这样的证书都报一条建议，并在标准错误输出中说明。DNS 凭据缺失的情况仍会报告。需要完整检查时，请使用
`nginx-ui ctl certificates audit`。
:::

忽略和恢复建议。`--cert` 可以是 `audit` 中列出的证书 ID 或名称（请像上面一样加上 `--config`）：

```shell
# 一张证书的一条建议
nginx-ui cert ignore --cert example.com --rule auto_renewal_disabled --reason "renewed by another tool"
# 一张证书的所有建议
nginx-ui cert ignore --cert 7 --rule '*'
# 所有证书的一条建议，节点级建议也用这种形式
nginx-ui cert ignore --all-certs --rule renewal_interval_too_long

# 用相同的选择条件恢复，或者使用忽略记录的 ID
nginx-ui cert unignore --cert example.com --rule auto_renewal_disabled
nginx-ui cert unignore --id 3
```

对支持一键修复的两条建议执行修复：

```shell
nginx-ui cert fix --cert example.com --rule must_staple_unsupported
nginx-ui cert fix --cert example.com --rule auto_renewal_disabled
```

修复 Must-Staple 后，命令会提醒你证书仍需重新签发。

### 通过 API：`nginx-ui ctl certificates`

同样的操作也可以针对正在运行的实例执行，端点和令牌的配置见[命令行接口](./cli.md)。`audit` 需要 `api:read` 令牌，其他命令需要 `api:write`。

```shell
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix --cert 7 --rule must_staple_unsupported
```

这些命令以 JSON 格式输出 API 响应。`audit` 包含 DNS 服务商检查，退出状态与 `cert audit` 相同：至少有一条建议需要处理时为 `3`。与
`cert` 不同的是，这里的 `--cert` 只接受证书 ID，`audit` 也没有表格输出和 `--rule` 筛选，请自行筛选 JSON，例如使用 `jq`。
