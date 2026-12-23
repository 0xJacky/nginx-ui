# Protect Sites

Nginx UI does not include a web application firewall. It offers these layers, and plugins add more.

| Goal | Use |
| --- | --- |
| Allow or block known addresses | [Access lists](./access-lists.md) |
| Slow down clients that send too many requests | The **Rate Limiting** template |
| Ban addresses that attack your sites | The Fail2ban Guard or CrowdSec Blocklist plugin |
| Block a public list of bad addresses | The IP List Feeds plugin |
| Inspect requests for attacks (WAF) | CrowdSec with its own Nginx or OpenResty component |

Plugins are on **Plugins > Marketplace**.

::: warning
None of this stops a large DDoS attack. Traffic that fills your connection has to be stopped before it reaches your
server, by your provider or a CDN.
:::

## Rate limiting

Open a site in the basic editor, choose the **Rate Limiting** template and add it. It sets, per client address:

- **Requests per second**, with a number of extra requests that a burst may use. A page that loads 60 files needs a
  burst of about 60.
- **Connections at the same time**. Leave it empty to set no limit.

Requests over the limit are answered with `429 Too Many Requests`. The error log names them, so start with generous
values, look at the log, then lower them.

To limit only a sign in page, move the `limit_req` line from the server to the location of that page.

## Behind a proxy or CDN

Every rule here looks at the address of the client. Behind a proxy or CDN that is the address of the proxy, so one
limit would hit everybody and an allowed or blocked address would never match. Tell Nginx which proxies to believe:

```nginx
set_real_ip_from 10.0.0.0/8;       # the addresses of your proxy
real_ip_header   X-Forwarded-For;
real_ip_recursive on;
```

List only proxies you control or trust. Otherwise anyone can send a header with a different address.

## Web application firewall

CrowdSec provides components that check requests inside Nginx, can show a captcha and include a WAF. They need the Lua
module of Nginx, or OpenResty, and are set up outside Nginx UI:

- [Nginx](https://docs.crowdsec.net/u/bouncers/nginx/)
- [OpenResty](https://docs.crowdsec.net/u/bouncers/openresty/)

The official Docker image of Nginx UI contains Nginx without the Lua module. With such a component you do not need the
CrowdSec Blocklist plugin.
