# Traffic Intelligence

The **Intelligence** menu shows what your sites serve, which requests fail or are slow, and who attacks them. Nginx sends each request of the sites you choose straight to Nginx UI, so this works without log files and without [log indexing](./logs#turn-on-indexing). It needs Nginx UI 3.5.0 or later.

| Page | Use it to |
|---|---|
| **Overview** | See requests, errors, latency, data and findings over time, with the top hosts, clients, paths and countries |
| **Traffic** | See which sites, clients and routes cause the most requests or data |
| **Events** | Look at single requests, stored or live |
| **Findings** | Look at what the detection found, with the evidence |
| **Clients** | See the clients with the highest risk score |
| **Coverage** | Choose the sites and streams to inspect |
| **Blocks** | Block clients, and list those that are never blocked |

**Events**, **Findings** and exports are for administrators. [Read-only users](./user-roles) see the other pages, without paths and user agents.

<Diagram name="inspection" />

## Turn it on

1. Open **Preference** > **Intelligence**.
2. Turn on **Enable Traffic Inspection** and save.
3. Open **Intelligence** > **Coverage**.
4. On the **Sites** tab, turn on the switch in the row of a site, or select several sites and choose **Inspect selected**. Use the **Streams** tab for streams.

The site is now marked **Inspected**, and its requests appear on **Overview** as soon as Nginx serves them. The existing logs of the site are kept.

A site or stream that is synchronized to other nodes, or served only by them, cannot be inspected from this page. Turn inspection on in the Nginx UI of the node.

Nginx UI adds an `access_log` line to every server block of the file, and the log format to `nginx.conf`. It tests the configuration first and undoes the change if the test fails. For configuration that Nginx UI does not manage, copy the lines under **Configure nginx by hand**.

A server block without an `access_log` of its own uses the one from `nginx.conf`, or, for a site, the default log of Nginx. Nginx UI copies that line into the block, because a block with any `access_log` no longer uses the one from `nginx.conf`. The copy is accepted wherever `nginx.conf` points it, since Nginx writes that log already. This needs Nginx UI to read every file that `nginx.conf` includes. With Nginx on Windows, in another container or on a host with mounted folders, a restricted path is still refused: use a path in the Nginx log directory there. If its path is a [restricted](./configs#restricted-directives) one, such as a path inside the Nginx configuration directory, saving the file in the editor asks for the usual confirmation, which needs two-factor authentication, while inspection is on. Applying a blocklist or an access list, switching an upstream server on or off, converting an upstream and duplicating the site or stream keep the copy and need no confirmation, as long as `nginx.conf` still uses that log. After you change the log in `nginx.conf`, they are refused. If the copy is the restricted default log of Nginx, saving the performance settings is refused while inspection is on. In each of these cases, turn inspection off, which removes the copy, and turn it on again afterwards.

::: warning Nginx in another container or on another host
Nginx sends the requests over UDP to `127.0.0.1:51400` by default. If Nginx does not run in the same container or on the same host as Nginx UI, set [ListenAddress](./config-inspect#listenaddress) in `app.ini` first. Only Nginx may reach that address: anyone who can send to it can add requests that never happened.
:::

::: warning Before you uninstall or downgrade
Turn off **Enable Traffic Inspection** first. This removes the added lines from the Nginx configuration. Otherwise Nginx logs an error for every request.
:::

## Find the cause of a problem

1. Open **Intelligence** > **Overview** and choose a time range, from **15m** to **30d**.
2. Click a value to narrow every figure on the page: **5xx Rate** for failed requests, or a host, client or country in a list. The active filters are shown above the page.
3. Choose **Show these requests** to open the matching requests in **Events**. **p95 Latency** opens the slowest requests first.
4. Click a request to see its headers, TLS details, upstream servers with their response times, and findings.

For a combination that one click cannot express, such as two hosts or an excluded path, choose **Filter conditions** and build groups with **All (and)** or **Any (or)**.

To see which site or client uses the most bandwidth, open **Intelligence** > **Traffic** and set **Rank the busiest by** to **Traffic**.

::: tip
The figures without a filter, or filtered by time and host, count every request. Other filters count the stored requests. On a busy site only a part of them is stored, and the page says that the figures are lower than the traffic.
:::

## Watch requests live

1. Open **Intelligence** > **Events**.
2. Turn on **Live**. New requests appear at the top.

Only the filters for host, client and **With findings only** apply while **Live** is on.

## Export requests or findings

1. Set the filters in **Events** or **Findings**.
2. Choose **Export**, then the format (CSV, TSV, JSON or NDJSON) and the number of rows, up to 100,000.
3. Choose **Download**.

## Review attacks

1. Open **Intelligence** > **Findings**. Set the minimum severity to **High** to start with the serious ones.
2. Read the **Evidence** column. It shows the part of the request that matched.
3. Click a finding to open the request. The status tells whether your site answered it.
4. Open **Intelligence** > **Clients** to see the client in total. **Risk Score** sums up its findings and halves every hour.

| Severity | Examples |
|---|---|
| **Critical** | Command injection, Log4Shell |
| **High** | SQL injection, path traversal, request floods, repeated failed logins |
| **Medium** | Cross-site scripting, probes for sensitive files, scanners, many 404 answers, bursts of server errors |
| **Low** | Probes for admin pages, unusual methods |
| **Info** | No user agent, slow requests |

A finding is a hint, not proof: a search text can look like an attack. A finding does not stop the request.

## Block a client

Blocks take effect only on sites that use them. Set this up once:

1. Open **Intelligence** > **Blocks**.
2. Choose **Enforce on sites**. Nginx UI creates a [blocklist source](./blocklists#use-the-blocks-of-traffic-inspection) with your blocks.
3. Select the sites and apply it.

The warning **Blocks are recorded but not enforced** disappears. Then block a client:

1. Choose **Block** on **Intelligence** > **Clients**, or **Block client** in the details of a request. To enter an address yourself, choose **Block** on **Intelligence** > **Blocks**.
2. Enter an address, a network such as `203.0.113.0/24`, or a country.
3. Choose the **Duration**, from **1 hour** to **Until removed**, and confirm.

Blocking a country needs the GeoLite2 City database, which you download under **Preference** > **GeoLite**. You cannot block your own address or country.

To let a client in again, choose **Remove** in the row of its block.

## Never block a client

1. Open **Intelligence** > **Blocks**.
2. Under **Exceptions**, choose **Add exception**.
3. Enter the address or network, for example of your office or a monitoring service.

Blocks inside the exception are removed, and a block of a network or country around it no longer covers it.

## Observe or block automatically

| Mode | What happens |
|---|---|
| **Observe** (default) | Requests are recorded and clients get a risk score. You decide about blocks. |
| **Enforce (experimental)** | A client whose risk score reaches 60 is also blocked for 60 minutes. |

::: warning
**Enforce** can block ordinary visitors by mistake. Behind a CDN or load balancer, it can block the proxy and take the site down for everybody, unless Nginx restores the address of the visitor. Read [Mode](./config-inspect#mode) before you turn it on.
:::

1. Stay in **Observe** for some days, and check on **Intelligence** > **Clients** who reaches a score of 60.
2. Check that this page shows the addresses of visitors, not of a proxy.
3. Add exceptions for clients that must never be blocked.
4. Open **Preference** > **Intelligence**, set **Mode** to **Enforce (experimental)** and save.

Private and loopback addresses, your IP whitelist and trusted proxies are never blocked automatically.

## Protect the privacy of visitors

Nginx UI stores addresses, paths, user agents and headers of requests, which can be personal data.

- **Credentials** such as `Authorization`, cookies, and password or token parameters are replaced before a request is stored. They are recognized by name: a secret in a path, or under an unusual name, is stored as sent.
- **Request bodies** are not recorded unless you turn on **Request Body**.
- **Retention**: requests are kept for 72 hours, findings and summaries for 30 days. Change this with **Keep Requests** and **Keep Findings and Summaries**.
- **Access**: only administrators see single requests.

All of these settings are under **Preference** > **Intelligence**, see [Inspect](./config-inspect). The data is stored in `inspect.db`, which is not part of a backup.

## Troubleshooting

| Problem | Solution |
|---|---|
| **No traffic received yet** although the site has visitors | Check that the site is marked **Inspected**, and that Nginx can reach the [ListenAddress](./config-inspect#listenaddress). |
| **Traffic inspection is not running** | Read the reason in the message. Often another program uses the port. |
| `files synced to other nodes or deployed remotely cannot be inspected from here` | A site or stream that is synchronized to other nodes cannot be inspected. |
| **Some traffic was not counted** | Nginx sent more than Nginx UI could read. Your sites were not slowed down. |
| **This request is no longer stored** | It is older than the retention, or was removed to stay below the maximum size of the database. |
| All clients have the same address | Nginx sees a proxy. Restore the address of the visitor with the [realip module](./config-inspect#mode). |
| `send() failed (111: Connection refused)` in the error log of Nginx | Nginx UI is not listening. This is normal for a moment while it restarts. |

## Related

- [Inspect settings](./config-inspect)
- [Blocklists](./blocklists)
- [Traffic inspection with MCP](./mcp-inspect)
- [Protect sites](./protect-sites)
- [Nginx logs](./logs)
