# Inspect

- Version: `>= v3.5.0`

Traffic inspection, the **Intelligence** menu, checks the requests of chosen sites and the sessions of chosen streams for
attacks, and keeps them in a database of its own, `inspect.db`. Nginx sends them to Nginx UI over syslog, so no access
log file is read or written. Choose the sites and streams to inspect in **Intelligence > Coverage**.

Turning inspection off in the settings takes the syslog `access_log` out of every inspected site and stream, and the log
formats out of `nginx.conf`. Turning it on puts them back, so that nginx never sends to a port nobody listens on. An
access log format you use in a file of your own stays. While Nginx UI itself restarts, nginx can log
a few `send() failed (111: Connection refused)` lines; they stop once it is running again.

Turn inspection off before you uninstall Nginx UI or go back to a version without it: nothing else removes the
`access_log` lines, and Nginx would log such an error for every request.

## Cluster forwarding

Sites and streams synchronized to nodes can be inspected on the controller. Before synchronizing an inspected
configuration, the controller prepares an inspection receiver and the appropriate log format on each node.
Nodes buffer redacted events in a local SQLite queue; the controller pulls and acknowledges batches and ignores
retries already committed to its database. When the controller is offline, nodes retain the queue and send it
after it returns.

All nodes must run a version supporting cluster inspection. The controller's inspection listen address must
resolve to a fixed loopback IP and port, and that same address must be available to Nginx UI and Nginx on every
node. Local inspection must be disabled on a forwarding node; a node can forward to only one controller and
receiver address. The node uses its own inspection capture settings and performs detection before redacting
and buffering events. Its client scores are therefore node-local.

Before adding synchronization to an already inspected local site or stream, turn inspection off, configure the
nodes, and then turn inspection on again. This replaces its copied local access logs with an include generated
separately on each node.

Forwarding ownership and the receiver address remain configured on a node after inspection is disabled. A node
cannot currently be reassigned to another controller or receiver address through the interface.

The queue has a 512 MiB payload limit. If it fills or cannot be written, new events are dropped and the node
logs the error; UDP can also lose events before they reach the queue. Recent forwarded events update the
controller's live client profiles; events delayed by more than a minute do not trigger automatic blocking.

[Read-only users](./user-roles) and access tokens without a write scope see totals, trends, clients, blocks and the rankings
of hosts, countries, status codes and the like. Single requests, findings, exports, and everything about paths and user
agents, as a ranking or as a filter, are for administrators only.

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

- Type: `bool`
- Default: `false`

Starts the syslog receiver and the detection. Nothing is recorded while it is `false`.

## ListenAddress

- Type: `string`
- Default: `127.0.0.1:51400`

The UDP address the receiver listens on. Nginx sends to it, so nginx must reach it and nobody else should: anyone who can
send to it can add requests that never happened. When nginx runs on another host or in another container, listen on an
address only that network reaches and keep the port closed to everything else. This also applies when Nginx UI runs in a
container and manages the Nginx of the host: `127.0.0.1` is then the host for Nginx and the container for Nginx UI.

After a change of the address in `app.ini`, the next start of Nginx UI points the inspected sites and streams to it. Lines
you pointed to another address by hand, such as the name of a container, stay as they are.

## DatabasePath

- Type: `string`
- Default: `inspect.db` next to `app.ini`

The SQLite file of the inspection data. It is kept apart from the main database, so it can be pruned, vacuumed and
deleted without touching the configuration Nginx UI keeps.

## RetentionHours

- Type: `int`
- Default: `72`

How long single requests and stream sessions are kept.

## FindingRetentionDays

- Type: `int`
- Default: `30`

How long findings and the per-minute summaries behind the charts are kept. They are small, so they outlive the requests.

## MaxDatabaseMB

- Type: `int`
- Default: `512`
- Minimum: `16`

The size budget of `inspect.db`. When the data exceeds it, the oldest rows are removed until it uses 80% of the budget:
the requests first, then the per-minute summaries, and the findings last. Before that, summaries and findings are cut to
30% of the budget each, findings of the least severity first, so that they cannot push out every request. The summaries
keep at most 500 hosts per minute; further hosts, such as random `Host` headers sent to a catch-all server, count as
`(other)`.

## MaxEventsPerSecond

- Type: `int`
- Default: `50`

How many ordinary requests a second are stored. Requests above it are still checked and still count in the charts.
Requests with a finding above info or a 5xx status are stored up to ten times that rate.

Nginx never waits for Nginx UI. At a very high rate, such as during a flood, Nginx UI cannot read everything nginx sends.
On Linux the pages of the menu then say how many requests are missing from the figures.

## CaptureHeaders

- Type: `string`, repeat the key for each header

Request headers to record in addition to the ones every request carries: `Host`, `User-Agent`, `Referer`,
`Content-Length`, `Authorization`, and common ones such as `Accept`, `Content-Type`, `Cookie`, `Origin`, the `Sec-Fetch`
headers and the `X-Forwarded` headers. Known credentials are not stored: the values of `Authorization`, `Cookie`, API key
and token headers, and of credential parameters in URLs and bodies, are replaced before a request is written. They are
recognized by the name of the header or parameter, so a secret under a name that does not tell, or in the path itself,
is stored as sent.

## CaptureRequestBody

- Type: `bool`
- Default: `false`

Records the request body. Nginx only has the body of requests it reads into memory, such as proxied requests up to
`client_body_buffer_size`. Form, JSON and XML bodies have their password and token fields redacted, but other personal
data in a body is stored as sent: turn this on only where you may keep it.

## MaxBodyBytes

- Type: `int`
- Default: `4096`

The part of a request body that is stored. `0` means the default; a negative value stores none.

## CountryLookup

- Type: `bool`
- Default: `true`

Adds the country of the client to every request, from the country database Nginx UI embeds.

## Mode

- Type: `string`, `observe` or `enforce`
- Default: `observe`

::: warning `enforce` is experimental
Ordinary visitors can be blocked by mistake:

- Another website can make the browser of a visitor send requests to your site that look like attacks, for example with
  hidden images. The limit of 30 points a minute slows this down, but does not prevent it.
- Everybody behind the same address, such as an office, a mobile network or a proxy, is blocked together.
- A search or a form can contain text that looks like an attack.

To unblock somebody, open **Intelligence > Blocks** and remove the block. Nginx lets the client in again within seconds.
The risk score stays, and once the removed block would have ended, a further finding can block the client again: add its
address to the **Exceptions** on the same page to keep that from happening. Going back to `observe` stops new blocks; the present ones last until they end or you
remove them. Without a blocklist source of the inspection kind on a site, nobody is denied there.

Run `observe` for a while first, and look at **Intelligence > Clients** to see who would have been blocked.
:::

`observe` records and scores clients. `enforce` also blocks a client whose risk score reaches `AutoBlockScore`, for
`AutoBlockMinutes`. Blocks reach nginx through a blocklist source of the inspection kind, which sites apply like any
other blocklist source.

Each request with findings adds to the risk score of its client, by its most severe finding, up to 30
points a minute. The score halves every hour:

| Finding | Adds |
|---|---|
| Critical, such as command injection or Log4Shell | 20 |
| High, such as SQL injection, path traversal or a request flood | 10 |
| Medium, such as cross-site scripting or a scanner user agent | 5 |
| Low, such as an admin probe or an unusual method, when the server answered 4xx or 5xx | 2 |
| Low, when the server answered the request | 0 |
| Info, such as a missing user agent | 0 |

So editors in `/wp-admin/` and scripts without a user agent are not blocked for their ordinary requests, nor are WebDAV
clients for their methods, whatever the answer. A 401 to a request that brought no credentials and a 403 of Nginx itself
are no failed logins. Many 404 answers within a minute still count as a path scan, for a WebDAV client too. UDP sessions
add nothing, since their source address can be forged. An address from the PROXY protocol is only blocked when the peer
that sent it is a local or private address or one of the `TrustedProxies`. Loopback and private addresses, the `IPWhiteList` and `TrustedProxies` of the [auth](./config-auth) section,
and the exceptions of **Intelligence > Blocks** are never blocked automatically. A block that ends can stay in nginx for up to two minutes. Blocks that expired more than a day ago are deleted.

::: warning Behind a CDN or a load balancer
Inspection sees the address nginx puts in `$remote_addr`. Behind a CDN, such as Cloudflare, or a load balancer, that is
the address of the proxy, not of the visitor, unless nginx restores the visitor's address with the
[realip module](https://nginx.org/en/docs/http/ngx_http_realip_module.html):

```nginx
set_real_ip_from 173.245.48.0/20;  # every address range of the CDN
real_ip_header   CF-Connecting-IP; # or X-Forwarded-For
```

Without it, one attacker raises the score of a proxy address that all visitors share, and the enforce mode blocks the
proxy: the site goes down for everybody who comes through it. Configure the realip module first, or add the address
ranges of the CDN to the exceptions, and stay in `observe` until the **Clients** page shows the addresses of visitors.
:::

## AutoBlockScore

- Type: `int`
- Default: `60`

The risk score at which the experimental `enforce` mode blocks a client.

## AutoBlockMinutes

- Type: `int`
- Default: `60`

How long an automatic block lasts.
