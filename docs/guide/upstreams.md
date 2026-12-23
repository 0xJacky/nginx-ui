# Upstream Groups

An upstream group is a set of servers that Nginx balances requests across. Each
group on **Upstream Management** lives in its own file,
`conf.d/upstream-<name>.conf`, and sites use it with `proxy_pass http://<name>;`.
Every save runs `nginx -t` and is rolled back when Nginx rejects it.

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

For maintenance without lost sessions, set the server to **Drain**, wait until its
users are done, then switch it **Off**. The access log of the server shows whether
requests still arrive.

- Drain works together with session persistence. Without it no client is bound to
  a server, and Drain does the same as Off.
- A group needs at least one server that takes new clients. Nginx UI refuses to
  drain the last one, because new clients would get `502 Bad Gateway`.

## Requirements

Session persistence and Drain need Nginx 1.29.6 or later, or an OpenResty built
on it (1.31.x). The settings are locked with an older version. They work for
sites, not for TCP and UDP streams.
