# 保护站点

Nginx UI 不内置 Web 应用防火墙（WAF）。它提供下面几层防护，插件可以增加更多。

| 目标 | 方法 |
| --- | --- |
| 允许或禁止已知地址 | 访问控制列表 |
| 限制请求过多的客户端 | **请求限流（Rate Limiting）** 模板 |
| 封禁攻击站点的地址 | Fail2ban Guard 或 CrowdSec Blocklist 插件 |
| 拦截公开名单中的恶意地址 | IP List Feeds 插件 |
| 检查请求内容中的攻击（WAF） | CrowdSec 自己的 Nginx 或 OpenResty 组件 |

插件在**插件 > 插件市场**中安装。

::: warning 注意
以上方法都无法抵御大规模 DDoS 攻击。能占满带宽的流量必须在到达服务器之前拦下，由您的服务商或 CDN 处理。
:::

## 限流

在基础模式编辑器中打开站点，选择 **Rate Limiting** 模板并添加。它按客户端地址设置：

- **每秒请求数**，以及突发时可以额外使用的请求数。一个会加载 60 个文件的页面，大约需要 60 的突发值。
- **同时连接数**。留空则不限制。

超出限制的请求会收到 `429 Too Many Requests`，并记录在错误日志中。建议先设得宽松一些，观察日志后再收紧。

如果只想限制登录页，把 `limit_req` 这一行从 server 移到登录页所在的 location。

## 位于代理或 CDN 之后

这里的所有规则都依据客户端地址。位于代理或 CDN 之后时，Nginx 看到的是代理的地址，限流会影响所有人，
允许或禁止的地址也永远匹配不上。请告诉 Nginx 可以相信哪些代理：

```nginx
set_real_ip_from 10.0.0.0/8;       # 您的代理的地址
real_ip_header   X-Forwarded-For;
real_ip_recursive on;
```

只填写您自己控制或信任的代理，否则任何人都可以用请求头伪造地址。

## Web 应用防火墙

CrowdSec 提供在 Nginx 内部检查请求的组件，可以显示验证码，也包含 WAF。它们需要 Nginx 的 Lua 模块或 OpenResty，
在 Nginx UI 之外安装：

- [Nginx](https://docs.crowdsec.net/u/bouncers/nginx/)
- [OpenResty](https://docs.crowdsec.net/u/bouncers/openresty/)

Nginx UI 官方 Docker 镜像中的 Nginx 不带 Lua 模块。使用了这类组件后，就不再需要 CrowdSec Blocklist 插件。
