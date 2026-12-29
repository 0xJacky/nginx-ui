# 流量检测

- 版本：`>= v3.5.0`

流量检测（菜单中的 **流量情报**）会检查所选站点的请求和所选 Stream 的会话中是否存在攻击，并将它们保存在独立的数据库
`inspect.db` 中。Nginx 通过 syslog 将请求发送给 Nginx UI，因此不会读取或写入访问日志文件。此功能默认关闭。请在
**偏好设置** > **流量情报** 中开启，然后在 **流量情报** > **覆盖情况** 中选择要检测的站点和 Stream。操作步骤请参阅[流量情报](./traffic-inspection)。

在设置中关闭检测时，Nginx UI 会从所有已检测的站点和 Stream 中移除用于检测的 syslog `access_log`，并从 `nginx.conf` 中移除日志格式；
重新开启时会将它们恢复。如果您自己的文件中使用了该日志格式，则会保留。这样 Nginx 就不会向无人监听的端口发送数据。Nginx UI 自身重启期间，Nginx 可能会记录几行
`send() failed (111: Connection refused)`，Nginx UI 恢复运行后便会停止。

卸载 Nginx UI 或回退到不含此功能的版本之前，请先关闭检测：没有其他途径会移除这些 `access_log`，否则 Nginx 会为每个请求记录一次上述错误。

[只读用户](./user-roles)和不含写入权限的访问令牌可以查看总量、趋势、客户端、封锁，以及主机、国家、状态码等排行。单个请求、检测结果、导出，
以及所有与路径和 User-Agent 有关的内容（包括排行和筛选），仅限管理员查看。

```ini
[inspect]
Enabled              = true
ListenAddress        = 127.0.0.1:51400
DatabasePath         =
RetentionHours       = 72
FindingRetentionDays = 30
MaxDatabaseMB        = 512
MaxEventsPerSecond   = 50
CaptureHeaders       = X-Request-Id
CaptureRequestBody   = false
MaxBodyBytes         = 4096
CountryLookup        = true
Mode                 = observe
AutoBlockScore       = 60
AutoBlockMinutes     = 60
```

## Enabled

- 类型：`bool`
- 默认值：`false`

启动 syslog 接收器和检测。设为 `false` 时不会记录任何内容。

## ListenAddress

- 类型：`string`
- 默认值：`127.0.0.1:51400`

接收器监听的 UDP 地址。Nginx 会向该地址发送数据，因此必须保证 Nginx 能够访问它，而其他人不能访问：任何能向该地址发送数据的人都可以
伪造从未发生过的请求。如果 Nginx 运行在另一台主机或另一个容器中，请监听仅该网络可达的地址，并对其他来源关闭此端口。Nginx UI 在容器中
运行并管理宿主机 Nginx 时也是如此：此时 `127.0.0.1` 对 Nginx 而言是宿主机，对 Nginx UI 而言则是容器自身。

在 `app.ini` 中修改该地址后，Nginx UI 会在下次启动时将已检测的站点和 Stream 指向新地址。您手动指向其他地址（例如容器名称）的配置会保持不变。

## DatabasePath

- 类型：`string`
- 默认值：与 `app.ini` 同目录的 `inspect.db`

检测数据的 SQLite 文件。它与主数据库分开存放，因此可以单独清理、压缩或删除，不会影响 Nginx UI 保存的配置。

## RetentionHours

- 类型：`int`
- 默认值：`72`

单个请求和 Stream 会话的保留时长（小时）。

## FindingRetentionDays

- 类型：`int`
- 默认值：`30`

检测结果以及图表所用的每分钟汇总数据的保留天数。它们占用空间较小，因此保留时间比请求更长。

## MaxDatabaseMB

- 类型：`int`
- 默认值：`512`
- 最小值：`16`

`inspect.db` 的容量上限（MB）。数据超出上限时会删除最旧的记录，直到只占用上限的 80%：先删除请求，再删除每分钟汇总数据，最后才删除检测
结果。在此之前，汇总数据和检测结果会各自先裁减到上限的 30%，并优先删除严重程度最低的检测结果，避免它们挤掉所有请求。汇总数据每分钟最多保留 500 个主机名，其余主机名（例如发送到默认站点的随机 `Host` 请求头）计入 `(other)`。

## MaxEventsPerSecond

- 类型：`int`
- 默认值：`50`

每秒保存的普通请求数量。超出部分仍会被检测，也会计入图表。存在 info 级别以上检测结果或状态码为 5xx 的请求，保存上限为该值的十倍。

Nginx 不会等待 Nginx UI。当请求速率极高（例如遭受洪泛攻击）时，Nginx UI 可能来不及读取 Nginx 发送的全部数据。在 Linux 上，流量情报页面会提示
统计数据中缺少了多少请求。

## CaptureHeaders

- 类型：`string`，每个请求头重复一次该配置项

除每个请求默认记录的请求头之外，还需要记录的请求头。默认记录的包括 `Host`、`User-Agent`、`Referer`、`Content-Length`、
`Authorization`，以及 `Accept`、`Content-Type`、`Cookie`、`Origin`、`Sec-Fetch` 系列和 `X-Forwarded` 系列等常见请求头。

已知的凭据不会被保存：`Authorization`、`Cookie`、API 密钥和令牌类请求头的值，以及 URL 和请求体中凭据参数的值，都会在写入前被替换。
凭据是根据请求头或参数的名称识别的，因此名称无法体现其用途的密钥，或直接写在路径中的密钥，会按原样保存。

## CaptureRequestBody

- 类型：`bool`
- 默认值：`false`

记录请求体。Nginx 只能提供其读入内存的请求体，例如大小不超过 `client_body_buffer_size` 的代理请求。表单、JSON 和 XML 请求体中的密码和
令牌字段会被隐去，但其他个人数据会按原样保存，请仅在允许留存这些数据的场景下开启。

## MaxBodyBytes

- 类型：`int`
- 默认值：`4096`

请求体中被保存部分的字节数。`0` 表示使用默认值，负数表示不保存。

## CountryLookup

- 类型：`bool`
- 默认值：`true`

使用 Nginx UI 内置的国家数据库，为每个请求添加客户端所在的国家。

## Mode

- 类型：`string`，`observe` 或 `enforce`
- 默认值：`observe`

::: warning `enforce` 是实验性功能
普通访客可能会被误封：

- 其他网站可以让访客的浏览器向您的站点发送看起来像攻击的请求，例如通过隐藏的图片。每分钟最多增加 30 分的限制只能延缓误封，无法避免。
- 使用同一地址的所有人（例如同一办公室、移动网络或代理）会被一起封锁。
- 搜索内容或表单中可能包含看起来像攻击的文本。

要解除封锁，请打开 **流量情报** > **封锁** 并移除对应的封锁，Nginx 会在几秒内重新放行该客户端。风险分数不会清零，在被移除的封锁原定到期之后，如果再次出现检测结果，
该客户端可能会再次被封锁；如需避免，请在同一页面将其地址加入 **例外**。切换回 `observe` 后不会再产生新的封锁，已有的封锁会持续到到期或被移除。站点未应用
流量检测类型的封锁列表来源时，不会拦截任何人。

请先使用 `observe` 模式运行一段时间，并在 **流量情报** > **客户端** 中查看哪些客户端会被封锁。
:::

`observe` 只记录请求并为客户端评分。`enforce` 还会封锁风险分数达到 `AutoBlockScore` 的客户端，时长为 `AutoBlockMinutes`。封锁通过
流量检测类型的封锁列表来源传递给 Nginx，站点应用它的方式与其他封锁列表来源相同；在您创建该来源并应用到站点之前，不会拦截任何请求。

每个含有检测结果的请求会按其中最严重的一项增加客户端的风险分数，每分钟最多增加 30 分，分数每小时减半：

| 检测结果 | 增加分数 |
|---|---|
| 严重（critical），例如命令注入或 Log4Shell | 20 |
| 高（high），例如 SQL 注入、路径穿越或请求洪泛 | 10 |
| 中（medium），例如跨站脚本或扫描器 User-Agent | 5 |
| 低（low），例如探测管理后台或异常方法，且服务器返回 4xx 或 5xx | 2 |
| 低（low），且服务器正常响应 | 0 |
| 信息（info），例如缺少 User-Agent | 0 |

因此，在 `/wp-admin/` 中工作的编辑人员和没有 User-Agent 的脚本不会因为正常请求而被封锁，WebDAV 客户端也不会因其使用的方法而被封锁，
无论响应结果如何。对未携带凭据的请求返回的 401，以及由 Nginx 自身返回的 403，不计为登录失败。但是，一分钟内出现大量 404 响应仍会被视为
路径扫描，WebDAV 客户端也不例外。UDP 会话不计分，因为其来源地址可以伪造。通过 PROXY 协议获得的地址，仅当发送它的对端是本机地址、私有地址或
属于 `TrustedProxies` 时才会被封锁。

回环地址、私有地址、[auth](./config-auth) 部分的 `IPWhiteList` 和 `TrustedProxies`，以及 **流量情报** > **封锁** 中的例外，永远不会被
自动封锁。封锁到期后，最多可能还会在 Nginx 中保留两分钟。过期超过一天的封锁会被删除。

::: warning 位于 CDN 或负载均衡之后
流量检测使用 Nginx 写入 `$remote_addr` 的地址。位于 CDN（如 Cloudflare）或负载均衡之后时，该地址是代理的地址而不是访客的地址，除非
Nginx 通过 [realip 模块](https://nginx.org/en/docs/http/ngx_http_realip_module.html) 还原访客地址：

```nginx
set_real_ip_from 173.245.48.0/20;  # CDN 的所有地址段
real_ip_header   CF-Connecting-IP; # 或 X-Forwarded-For
```

否则，一个攻击者就能抬高所有访客共用的代理地址的分数，`enforce` 模式会封锁该代理，导致所有经由它访问的用户都无法打开站点。请先配置
realip 模块，或将 CDN 的地址段加入例外，并在 **客户端** 页面显示访客的真实地址之前保持 `observe` 模式。
:::

## AutoBlockScore

- 类型：`int`
- 默认值：`60`

实验性的 `enforce` 模式封锁客户端的风险分数。

## AutoBlockMinutes

- 类型：`int`
- 默认值：`60`

自动封锁持续的分钟数。
