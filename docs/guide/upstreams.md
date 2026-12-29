---
outline: [2, 3]
---

# Upstream Groups

An upstream group is a set of servers that Nginx balances requests across. Define it once and let several sites use it.
Later changes to the group apply to all of them.

Each group on **Upstream** > **Upstream Groups** lives in its own file, `conf.d/upstream-<name>.conf`, and sites use it
with `proxy_pass http://<name>;`. Every save runs `nginx -t`, reloads Nginx, and is rolled back when Nginx rejects it.

Groups work for sites, not for TCP and UDP streams.

```mermaid
flowchart LR
  accTitle: Several sites share one upstream group
  accDescr: Two sites, shop.example.com and api.example.com, proxy to the upstream group backend. The group spreads the requests across three servers.
  S1["shop.example.com"] --> G
  S2["api.example.com"] --> G
  G["Upstream group<br/>backend"] --> A["192.0.2.21:8080"]
  G --> B["192.0.2.22:8080"]
  G --> C["192.0.2.23:8080"]
```

## Create a group

1. Open **Upstream** > **Upstream Groups** and click **Create Upstream**.
2. Enter a **Name** with letters, digits, `_` and `-`. It starts with a letter or `_`. You cannot rename a group later,
   because sites use it by name. Names that start with `ig-` are reserved for [ingresses](./ingress).
3. Choose a **Load Balancing Method**.
4. Add the **Servers**. Enter each **Address** as `host:port`, without `http://`.
5. Check the **Configuration Preview** and click **Save**.

| Method | How it picks a server |
| --- | --- |
| **Round Robin (default)** | In turn, by weight. |
| **Least Connections (least_conn)** | The server with the fewest active connections. |
| **IP Hash (ip_hash)** | By the address of the client. |
| **Hash (hash)** | By the **Hash Key** you enter, such as `$request_uri`. **Consistent Hashing** moves fewer keys when servers change. |
| **Random (random)** | At random, by weight. |

Settings of a server:

| Setting | Meaning |
| --- | --- |
| **Weight** | The share of requests compared with the other servers. `1` by default. |
| **Max Fails**, **Fail Timeout** | After this many failures within the time, Nginx skips the server for the same time. `1` and `10s` by default. |
| **Backup** | Used only when the other servers are not available. Not possible with IP Hash, Hash and Random. |
| **State** | See [Take a server out of service](#take-a-server-out-of-service). |

Settings of the group:

| Setting | Meaning |
| --- | --- |
| **Session Persistence** | See [Session persistence](#session-persistence). |
| **Look Up Domains While Running** | See [Servers with a domain name](#servers-with-a-domain-name). |
| **Shared Memory Zone** | Lets all worker processes share the state of the group. On by default with 64 KB. The minimum is 32 KB. |
| **Keepalive** | Idle connections each worker keeps open to the servers. `0` leaves the setting out. |
| **Additional Directives** | Other directives for the upstream block, one per line. |

## Use a group in a site

For a new site, use the quick setup under **Add Site**: choose **Reverse Proxy**, set **Proxy Target** to **Upstream**
and choose the group.

For an existing site, in the basic mode of the editor:

1. Click **Use Existing Group** in the upstream section.
2. Choose the group and the locations that should proxy to it, then click **Apply**.
3. Save the site.

For a single location, you can choose the group under **Proxy to upstream** instead.

**Referenced By** in the list shows which sites use a group. A group can only be deleted when nothing uses it.

### Convert the upstream block of a site

An upstream block inside a site can become a group of the same name, so that other sites can use it too.

1. Open **Upstream** > **Upstream Groups** and find the block under **Upstreams Defined in Other Files**.
2. Click **Convert to Shared Group**.
3. Choose whether the group gets a **Shared Memory Zone** and click **Convert**.

The site keeps using the upstream by name. Nginx is tested once, and both files are restored when the test fails. The
same action is in the site editor, where you have to save or discard your changes first.

## Session persistence

Some applications keep the session of a user in the memory of one server. Session
persistence sends a client back to the server its first request went to: Nginx sets
a cookie that names the server.

Leave it off for applications that share their sessions, for example through a
database or Redis. It makes the load less even, and the clients of a server that
fails lose their session anyway.

| Setting | Meaning |
| --- | --- |
| Cookie Name | The name of the cookie Nginx sets, `srv_<group>` by default. Pick one your application does not use. Groups used by the same site need different names, or they overwrite each other's cookie. |
| Cookie Lifetime | An Nginx time such as `1h`, or `max`. Empty ends the cookie with the browser session. |
| Cookie Path, Cookie Domain | Where the browser sends the cookie. An empty domain limits it to the host of the request. |
| SameSite, HttpOnly | On by default (`Lax`), since scripts and other sites have no use for the cookie. |
| Secure | Turn it on when every site using the group is served over HTTPS only. `SameSite=None` requires it. |

If the server a client is bound to fails or is switched off, Nginx picks another
one and updates the cookie.

IP Hash also keeps clients on a server, but by address: clients behind one gateway
share a server, and a client that changes its address moves.

::: tip
In a file you write yourself, put `sticky` after the balancing method
(`least_conn`, `ip_hash`, ...). Written before it, the method replaces it and
session persistence is off. Nginx only prints the warning
`load balancing method redefined`. Upstream groups always use the right order.
:::

## Take a server out of service

| State | Clients bound to the server | New clients |
| --- | --- | --- |
| On | stay | are sent to it |
| Drain | stay | go to other servers |
| Off | move to another server at once | go to other servers |

Set the state in the editor of the group. The switch next to a server in the list
turns it on or off directly, also for upstream blocks in other files.

For maintenance without lost sessions, set the server to **Drain**, wait until its
users are done, then switch it **Off**. The access log of the server shows whether
requests still arrive.

- Drain works together with session persistence. Without it no client is bound to
  a server, and Drain does the same as Off.
- A group needs at least one server that takes new clients. Nginx UI refuses to
  drain the last one, because new clients would get `502 Bad Gateway`.

## Servers with a domain name

By default Nginx looks up the domain of a server once, when it loads its configuration. If it cannot resolve the name
at that moment, for example because a container is stopped, Nginx does not start, and every other site is down too.

Turn on **Look Up Domains While Running** to avoid this. Nginx then:

- starts even when the domain is unknown;
- follows address changes without a reload;
- answers `502 Bad Gateway` only for the sites of this group while the domain is unknown.

**DNS Servers** is filled in with the ones the machine or container of Nginx uses, `127.0.0.11` in a Docker network.
Add `valid=10s` to look names up more often than their DNS records ask for. The group needs its **Shared Memory Zone**
for this, so that switch stays on.

### When a site keeps Nginx from starting

**Manage Sites**, **Manage Streams** and **Manage Configs** test the configuration when you open them. When an enabled
site or stream causes the error, the message names it and offers two actions: **Open** it to correct it, or **Disable**
it, which also reloads Nginx.

In Docker, the bundled Nginx also serves the panel on port 80. Publish port 9000 as well, so that you can reach the
panel while Nginx is down.

## Check the health of servers

Nginx UI regularly connects to every server that your configuration proxies to. The color of a server in the list shows
the result. Point to it to see the response time.

The check only reports a status. It does not change where Nginx sends requests, and an open port does not prove that the
application works.

**Upstream** > **Upstream Sockets** lists every address with its **Health Status** and **Last Check**, also those that a
site proxies to directly.

- Turn the check of one address off with the switch in the **Health Check** column.
- Turn all checks off, or change the interval, under **Preference** > **Health Check** > **Proxy Targets**. The interval
  is 30 seconds by default and at least 5.
- When a plugin offers other checks, a **Check Method** column appears. Click its value to choose a check for the address,
  its interval (10 to 3600 seconds) and its timeout (1 to 60 seconds). **Built-in** is a TCP connection, or TLS for
  `https` and `grpcs` targets.

| Status | Meaning |
| --- | --- |
| **Online** | The server answered. |
| **Offline** | The server did not answer. |
| **Check failed** | The check itself could not run, for example because its plugin is disabled. |
| **No Data** | The address has not been checked yet, or its check is off. |
| **Paused** | All checks are turned off. |

## Compare the traffic of servers

**Upstream** > **Upstream Traffic** shows requests, 4xx and 5xx errors, traffic and response times for each server over
the last hour, day, 7 days or 30 days. It needs two things:

- indexing of the access logs, which you enable in the log list;
- a log format that records the upstream server. The page shows the format to add and the logs that lack it.

See [Upstream traffic](./config-nginx-log#upstream-traffic) for the format and how requests are counted.

## Share a group with other nodes

Synchronizing a site to other nodes does not copy the groups it uses. Sync the group to the same nodes, and do so before
you sync the site: Nginx on a node refuses a site whose upstream is missing.

1. Open the group and select the nodes under **Sync to other nodes**.
2. Keep **Overwrite the file if it already exists on the node** on. Without it, a node keeps the first version it got.
3. Click **Save**.

Later changes follow to these nodes, including a server you switch off. Deleting the group deletes it there too. When
you remove a node from the selection, the file stays on that node.

**Inherited from a directory deploy:** lists nodes that receive the group because `conf.d` or a directory above it is
deployed to them. When you convert the block of a synchronized site, its nodes convert it as well and become sync targets
of the group.

## Discover servers with a plugin

A plugin with service discovery can keep the servers of an upstream up to date, for example from a service registry. You
find it under **Upstream** > **Upstream Sockets** > **Service Discovery**.

1. Install and enable a plugin that offers service discovery.
2. Add an entry. Enter the name of the **Upstream**, choose the **Provider** and enter the **Service**.
3. Set the **Refresh Interval**, `60` seconds by default and at least `10`, and save.
4. Copy the line in the **Include** column into the `http` block, for example at the top of one site configuration.
5. Use the upstream by its name in `proxy_pass`.

Nginx is reloaded only when the servers changed.

## Requirements

Session persistence and Drain need Nginx 1.29.6 or later, or an OpenResty built
on it (1.31.x). **Look Up Domains While Running** needs Nginx 1.27.3 or later. The
settings are locked with an older version.

## Troubleshooting

| Problem | Cause and solution |
| --- | --- |
| "an upstream with this name is already defined" | Another file has an upstream block of this name. Convert that block, or choose another name. |
| "the shared memory zone … is already used" | Another directive, such as `limit_req_zone`, uses the name of the group for its zone. Rename one of them. |
| The group is locked and shows **Ingress** | An [ingress](./ingress) generates it. Change the ingress, because its next apply overwrites your changes. |
| **Session Persistence** and **Drain** are locked | Nginx is too old. See [Requirements](#requirements). |
| A server is **Online**, but the site answers `502` | The port is open, but the application does not answer as Nginx expects. Check the error log of the site and the scheme in `proxy_pass`. |

## Related

- [Sites](./sites)
- [Nodes and namespaces](./nodes-and-namespaces)
- [MCP upstream status](./mcp-upstream)
