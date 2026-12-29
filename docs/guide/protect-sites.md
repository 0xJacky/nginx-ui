# Protect Sites

Nginx UI offers several ways to control who reaches a site. This page helps you pick one. You can combine them.

| Goal | Use |
| --- | --- |
| Open a site only to known addresses, or keep some out | [Access lists](./access-lists) |
| Ask visitors for a username and password | [Password files](./basic-auth) |
| Deny a list of addresses that is updated automatically | [Blocklists](./blocklists) |
| Slow down clients that send too many requests | [Rate limiting](#rate-limiting) |
| See attacks on your sites and block the clients behind them | [Traffic inspection](./traffic-inspection) |
| Check every request before it reaches your application | [Web application firewall](#web-application-firewall) |

## Choose a protection

- **An internal tool or admin page:** use an access list when all users come from fixed addresses. Use a password file
  when they do not. With both, a visitor needs an allowed address and a password.
- **A public site:** start with rate limiting. Add a blocklist to keep known bad addresses out.
- **A site under attack:** turn on traffic inspection to see who attacks and how. Then block the clients.

What each one can and cannot do:

| Protection | Decides by | Updated | Keep in mind |
| --- | --- | --- | --- |
| Access list | Client address | By you or an API client | Does not suit visitors whose address changes. |
| Password file | Username and password | By you | Use it over HTTPS only. |
| Blocklist | Client address | Automatically, from a plugin or traffic inspection | An address can be shared by many people. |
| Rate limiting | Number of requests and connections per address | – | Too low a limit slows down ordinary visitors. |
| Traffic inspection | Content of the requests | – | Records requests and does not stop them. Blocks need a blocklist source that is applied to the site. |

Plugins add more blocklist sources. For example, Fail2ban Guard and CrowdSec Blocklist ban addresses that attack your
sites, and IP List Feeds blocks public lists of bad addresses. Install them under **Plugins** > **Marketplace**.

::: warning
None of this stops a large DDoS attack. Traffic that fills your connection has to be stopped before it reaches your
server, by your provider or a CDN.
:::

## Rate limiting

1. Open the site in the basic mode of the editor.
2. In the side panel, open **Config Template** and view the **Rate Limiting** template.
3. Set the values and click **Add**.
4. Save the site.

The template sets these limits per client address:

| Setting | Default | Meaning |
| --- | --- | --- |
| Requests per second | `10` | The steady rate. |
| Extra requests allowed in a burst | `40` | Requests above the rate that are still answered at once. A page that loads 60 files needs a burst of about 60. Leave it empty to allow none. |
| Connections at the same time | `50` | Leave it empty to set no limit. |

Requests over the limit are answered with `429 Too Many Requests`. The error log names them, so start with generous
values, look at the log, then lower them.

To limit only a sign-in page, move the `limit_req` line from the server to the location of that page.

## Behind a proxy or CDN

```mermaid
flowchart LR
  accTitle: Nginx sees the address of the proxy, not of the visitors
  accDescr: Two visitors, 203.0.113.7 and 203.0.113.8, reach Nginx through a proxy or CDN. Without further configuration, Nginx sees 192.0.2.80, the address of the proxy, for both.
  A["Visitor<br/>203.0.113.7"] --> P["Proxy or CDN<br/>192.0.2.80"]
  B["Visitor<br/>203.0.113.8"] --> P
  P -->|"source 192.0.2.80"| N["Nginx"]
```

Access lists, blocklists, rate limits and traffic inspection look at the address of the client. Behind a proxy or CDN
that is the address of the proxy, so one limit would hit everybody and an allowed or blocked address would never match.
Tell Nginx which proxies to believe:

```nginx
set_real_ip_from 192.0.2.0/24;     # the addresses of your proxy
real_ip_header   X-Forwarded-For;
real_ip_recursive on;
```

List only proxies you control or trust. Otherwise anyone can send a header with a different address.

## Web application firewall

Nginx UI does not include a web application firewall (WAF). Traffic inspection finds attacks in requests that Nginx has
already answered. A WAF checks a request first and can refuse it.

CrowdSec provides components that check requests inside Nginx, can show a captcha and include a WAF. They need the Lua
module of Nginx, or OpenResty, and are set up outside Nginx UI:

- [Nginx](https://docs.crowdsec.net/u/bouncers/nginx/)
- [OpenResty](https://docs.crowdsec.net/u/bouncers/openresty/)

The official Docker image of Nginx UI contains Nginx without the Lua module. With such a component you do not need the
CrowdSec Blocklist plugin.

## Related

- [Users](./users) and [user roles](./user-roles), to control who can use Nginx UI itself
- [Plugins](./plugins)
