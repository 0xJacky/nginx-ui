# inspect: traffic inspection without log indexing

## Why

Log analytics reads the access log files. That needs advanced indexing, and
indexing every site costs memory and disk in proportion to the traffic and the
history. The combined format also records little about a request: no query
string apart from the path, no headers, no TLS, no upstream timing.

Inspection takes the other way round. For the sites and streams a person
chooses, nginx sends one JSON object per request or session over syslog to
Nginx UI when the request completes. Nginx UI checks it, keeps what is worth
keeping in a database of its own, and sums up the rest.

## Data flow

```
nginx ──access_log syslog:server=127.0.0.1:51400 nginx_ui_inspect──▶ UDP
  receiver ── bounded queue (drops and counts when full) ──▶
  detector (signatures on raw values, per-client and per-host windows) ──▶
  redaction ──▶ storage policy ──▶ batched writer (1 s / 500 rows) ──▶ inspect.db
                                └──▶ live subscribers (bounded, lossy)
```

- **No disk on the nginx side.** The formats only ever go to syslog.
- **Nginx is never slowed down.** UDP sends do not wait for the receiver.
  When Nginx UI falls behind, the queue drops events and counts them, and so
  does the kernel when the buffer of the socket is full (counted on Linux).
- **Nothing sends to a closed port.** Nginx logs an error for every request
  it cannot send. Turning inspection off takes the inspection log out of
  every site and stream and remembers them, and the log formats out of
  nginx.conf unless a file of a person still names them. Turning it on again puts it
  back, and sites cannot be inspected while it is off. A site that fails to
  come back stays on the list, and every start of Nginx UI pauses or resumes
  by the settings, since app.ini can change them without the page. A restart of the
  receiver for a change of the settings keeps its socket open; only while
  Nginx UI itself restarts is nothing listening. When a new process takes
  over, after an upgrade, the old one gives up the socket although it lives
  on as the connection proxy, and the new one tries again every 5 seconds
  until it has it. A changed listen address reaches the inspected files on
  the next start; `inspect-address` next to the database lists the ones written.
- **Bounded memory.** The queue holds 8192 events, the detector a fixed
  number of client profiles (least recently seen out first), every live
  subscriber 256 events.

## What is captured

`format.go` builds both formats from the modules nginx has, since naming an
unknown variable fails the configuration test.

- HTTP: connection and client, host, method, path and query apart, status,
  sizes, timing, every upstream server tried with its status and timings, the
  TLS nginx terminated (protocol, cipher, SNI, ALPN, session reuse, client
  certificate), a set of request headers plus configured ones, a few response
  headers and optionally the request body.
- Stream: transport, bytes both ways, duration, upstream with timings, TLS
  when terminated, and with `ssl_preread on` the SNI and ALPN of TLS that is
  passed through.

Nginx has no variable that holds all request headers; the configured list is
how more are added. `$request_body` is only set for bodies nginx reads into
memory, which also keeps the datagram small: with `client_body_buffer_size`
near 64 KiB a line can exceed the UDP limit, and nginx drops it.

## Clients behind the PROXY protocol

A deployment can give 80 and 443 to a stream server, which reads the SNI
with `ssl_preread` and passes HTTP traffic to an http server with
`proxy_protocol on`. That http server sees the stream server as its peer.
Both formats record `$proxy_protocol_addr`; when it is set and differs from
`$remote_addr`, it becomes the client and the peer is kept as `peer_addr`.
It is only set on a listener with `proxy_protocol`, so a request cannot
forge it, unlike `X-Forwarded-For`.
Every request records `proxy_protocol` when the header carried an address,
also when the realip module already made it `$remote_addr`.

Blocks are `deny` rules, which nginx matches against `$remote_addr`. For
them to stop such a client at the http server, that server needs
`set_real_ip_from` for the stream server and `real_ip_header proxy_protocol`.

## Credentials

Detection reads the values as nginx sent them, so a payload in a `password`
parameter is still found. Before anything is stored or shown, `Redact`
replaces the values of credential parameters (path, query, and form,
multipart, JSON and XML bodies), credential request and response headers,
cookie values (names and lengths stay; of `Set-Cookie` the attributes too),
and the user, path parameters, query and fragment of URLs in headers, such as
`Referer` and `Location`, where a redirect carries an authorization code or a
token. A parameter whose value is itself a URL or a JSON document with a
credential is replaced as a whole. The format of a body is told by how it
starts, since clients declare the wrong type, and a body cut by the capture
limit inside a credential is redacted up to its end. It keeps only the scheme
of `Authorization`. A finding keeps an excerpt of where it matched, cut from
the redacted event, so it never shows more than what is stored.

## Detection

- **Signatures** (`rules.go`): SQL, command and JNDI injection, XSS, path
  traversal, request forgery, sensitive file and admin probes, known
  scanners, unusual methods. Values are URL decoded twice.
- **Behaviour** (`detect.go`), per client and minute: request and connection
  floods, 404 path scanning, repeated 401/403, many hosts from one client,
  stream sessions without data. Each fires once a minute.
- **Country**: with `country_lookup` on (the default), every event gets the
  ISO code of its client from the country database Nginx UI embeds, behind a
  bounded cache. It is a filter and a breakdown like any other field.
- **Server insights**: bursts of 5xx per host and slow requests. They do not
  count against the client.

A client's risk score is the sum over its requests of the weight of the worst
finding, at most 30 points a minute, halved every hour. UDP sessions add nothing, since their source can
be forged, and an address from the PROXY protocol is only blocked
automatically when its peer is local, private or a trusted proxy. A 401 to a
request without credentials and a 403 of nginx itself are no failed logins.
Ordinary clients cause info and low findings too: a WebDAV client sends
PROPFIND, an editor opens `/wp-admin/`, a script sends no User-Agent. So info
findings add nothing to the score, and low ones only when the server answered
4xx or 5xx, as it does to a probe; payloads, from medium up, always count.
WebDAV methods are info, since such clients get 401 and 404 in normal use.
Detection only reports. Acting on a finding, such as adding the client to a
deny list, is a separate, explicit step.

## Storage

`inspect.db` is a SQLite file of its own, next to `app.ini` by default. It
holds no configuration, so it can be deleted at any time, it is left out of
backups, and its maintenance never touches the main database.

| Table | Row | Lifetime |
|---|---|---|
| events | one stored request or session; filter and group columns plus the whole event as zstd JSON | `retention_hours` (72) and the size budget |
| findings | one finding, with the event id while that exists | `finding_retention_days` (30) |
| rollups | one minute × kind × host: counts by status class, bytes, duration sum and max, a 15-bucket latency histogram (10 ms to 30 min) | `finding_retention_days` |

The **storage policy** stores ordinary events up to `max_events_per_second`
(50) a second, and events with a finding above info or a 5xx before them, up
to ten times that rate. Only stored events keep their findings. Every event
counts in the rollups, so totals and percentiles over any range are exact
while the stored events are a sample; overview responses say which they are.

Percentiles interpolate inside their histogram bucket. The open bucket above
30 minutes is bounded only by the slowest request, so there the estimate
moves on a log scale up to it, and one long download cannot drag p95 or p99
with it.

**Bytes over time.** Nginx logs a request when it ends, so a download that
ran for 40 minutes would put all its bytes in its last minute. A request or
session of a second or more instead shares its bytes among the minutes it
lasted, in proportion to the time it spent in each (`spread.go`); the
request itself, its status and its latency count in the minute it ended.
The rollups, the time series and the per-value series all spread the same
way, and over at most the last day of a longer session, so one event never
touches more than 1440 rollup rows. A transfer still running is not seen:
nginx has not logged it yet.

Every rollup also keeps the whole size of the requests that ended in its
minute (`completed_sent`, `completed_received`), so the total a download
reached stays visible: the overview reports both, and the data charts switch
between what was transferring and what completed.

**No unbounded growth.** The write rate is bounded by the two limits above
whatever nginx sends, and the size is checked every minute (two pragmas);
when the data exceeds the budget, maintenance runs at once instead of
waiting for its next turn.
The rollups are keyed by `$host`, which the client sends, so random Host
headers on a catch-all server would add a row for each request: a minute
keeps rollups for at most 500 hosts per kind, and further hosts count under
`(other)`.

**Maintenance** runs at start and every 10 minutes: expire by age in chunks
of 5000 rows, evict down to 80% of `max_database_mb` when the data exceeds
it (rollups and findings beyond 30% of the budget each first, findings of the
least severity before others, then the oldest events, the oldest rollups, and
the oldest findings last, so that neither pushes out the others),
`PRAGMA incremental_vacuum` (the file is created with
`auto_vacuum=INCREMENTAL`, so no full VACUUM copy is needed),
`wal_checkpoint(TRUNCATE)` and `PRAGMA optimize`. It also deletes the blocks
that expired more than a day ago from the main database.

The writer and maintenance share one connection, since SQLite writes one at a
time. The dashboards read on up to four of their own, for 30 seconds at most.
Exports read on connections of their own (two at most, query only): a
download lasts as long as its client takes to receive it, and in WAL mode a
reader does not hold up the writer, whose batches would otherwise time out.
The log can not be truncated while one reads, so a download ends after 10
minutes.

## Queries and drill-down

Every query takes the same `Filter`: time range, kind, host, client, method,
path, status or status class, upstream, SNI, TLS protocol, user agent, server
port, rule, category, severity, flagged, minimum duration. `Top` groups by a
dimension, and every dimension is also a filter field, so a row of any
breakdown narrows every other view. Overview and time series read the rollups
when the filter is only time, kind and host, and the stored events otherwise.

`/inspect/export` streams the stored requests or findings a filter matches
as CSV, TSV, JSON or NDJSON, rows straight from the database to the
response, so memory stays flat. A download holds 10,000 rows unless it asks
for more, and never more than 100,000, which bounds how long it takes and
how large the file gets. CSV and TSV cells that start like a spreadsheet
formula (`=`, `+`, `-`, `@`, a tab or a carriage return) and are no number
get a leading quote, since clients choose their user agent and path. The table to export is the `table` parameter, not
`kind`, which is the filter on the kind of request. A JSON export is an
object: the export time, the filters with the time window as applied, the
sort and the limit, then `records`, then `count`. An NDJSON export starts
with that head under `export` on a line of its own. A CSV export starts with
a UTF-8 byte order mark, so that Excel opens it with non-ASCII text intact.

The stored requests, the findings and their exports need `api:write`, as do
the MCP tools that return them (`mcp:write`): requests carry paths, user
agents and other personal data. The summaries stay readable with `api:read`,
but not by path or user agent: a ranking of paths in a narrow time range,
next to the last request of a client, tells what that client asked for. A
filter on them is refused too, since the counts of guessed prefixes add up to
the ranking (`readonly.go`). The REST handlers, the MCP tools and the node
proxy, which refuses before it relays, use the same check.

## Blocking

Inspection observes by default. Blocks are rows of `inspect_blocks` in the
main database, served to nginx as a blocklist source of the kind `inspect`:
nothing is denied until a person creates a source of that kind and applies it
to sites, the same way as any other blocklist. A timed block makes the source
come back when it ends, so it leaves the deny file on time.

- Manual blocks (`POST /api/inspect/blocks`) take an address or a network and
  an optional duration. A network that contains the loopback address or the
  address of the person adding it is refused.
- The `enforce` mode is experimental and says so where it is turned on: other
  websites can make a browser send what looks like an attack, so ordinary
  visitors can be blocked. In it a client whose risk score reaches `AutoBlockScore` is
  blocked for `AutoBlockMinutes`. The pipeline only offers the client to a
  worker of its own, which writes the block and gathers the blocks of a burst
  into one refresh of the sources, so one reload of nginx. Loopback, private
  and link-local addresses, the IP whitelist and the trusted proxies are never
  blocked automatically. Behind a CDN or a load balancer, nginx must restore
  the visitor's address with the realip module first, or the score of the
  proxy rises and blocking it takes the site down for everyone behind it;
  `docs/guide/config-inspect.md` says so.
- Country blocks take a two-letter code. At each refresh the source turns
  every blocked country into its networks from the GeoLite database Nginx UI
  downloads, merges adjacent networks into as few prefixes as cover them, and
  keeps the result until the database file changes. Without the database a
  country block cannot be added, and a refresh fails, so the deny file keeps
  its last content instead of letting the country in. The country of the
  person adding the block is refused.
- Exceptions (`POST /api/inspect/exceptions`, rows of `inspect_exceptions`)
  are addresses and networks that are never blocked, such as a monitor or a
  proxy that checks many endpoints. An automatic block skips them, a manual
  block inside one is refused, and the source cuts them out of the networks
  it serves, so a blocked network or country around an exception still lets
  the exception in. Adding one removes the blocks inside it.
