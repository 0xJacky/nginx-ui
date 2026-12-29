# Site Check

The Site Checker probes every `server_name` Nginx serves to keep the Dashboard
status indicators current. This section controls how aggressively it runs. You can
also change these settings under **Preference** > **Health Check**, without a
restart. For the settings of a single site and its alerts, see
[Check your sites](./dashboard#check-your-sites).

If your `server_name` entries resolve to ingress services that return many A
records (ngrok, AWS load balancers, Cloudflare), the historical defaults could
open enough concurrent outbound TCP flows to exhaust conntrack tables on
consumer routers (UniFi etc.). See
[issue #1608](https://github.com/0xJacky/nginx-ui/issues/1608).

## Monitors for other URLs

Next to the sites Nginx UI serves, the Dashboard can watch any other URL, such
as a service on another host (Nginx UI 3.3.0 or later). Choose **Add Monitor** on the Dashboard's Sites
tab and enter an `http`, `https`, `grpc` or `grpcs` URL. The name is optional
and defaults to the host.

A monitor is checked in the same sweep as the sites and has the same check
settings, alerts and [probe kinds from plugins](/plugin/capabilities/probe). To
change its name, URL or settings, or to delete it, open the settings mode of the
page and the settings of its card.

- Monitors are independent of the site configurations. Removing or renaming a
  site never changes or removes one.
- They belong to the node they were added on and are not synchronized to other
  nodes.
- The checks run from the Nginx UI host, so a URL can point into its private
  network. Adding, changing and deleting monitors needs the same rights as
  changing a site.
- User information and query values of the URLs are hidden from read-only users
  and tokens. Site alerts leave them out for everyone, in the notification list
  as well as in the messages sent to external notifiers. Update every node of a
  cluster, so that this also holds for the live notifications of all of them.
- Nothing is checked while `Enabled` below is `false`.

The API is `POST /api/site_navigation/monitors` with `name` and `url`, and
`DELETE /api/site_navigation/monitors/:id`. Settings are changed through
`POST /api/site_navigation/health_check/:id`, where an additional
`"monitor": {"name": …, "url": …}` renames or moves a monitor. A monitor whose
plugin probe stores values can only be moved when the request carries all of
them.

## Enabled

- Type: `bool`
- Default: `true`
- Version: `>= v2.3.6`

When `false`, no site or monitor is checked and no outbound connections are
opened for checks. The Dashboard still lists the sites and monitors and marks
them as **Paused**; no alerts are sent. Disable this when
you do not need automated health checks, or when the checker is causing
upstream / network problems.

## Concurrency

- Type: `int`
- Default: `5`
- Range: `[1, 20]`
- Version: `>= v2.3.6`

The maximum number of concurrent health checks during a single sweep. Lower
values reduce burstiness; higher values complete a full sweep faster. The
checker also bounds connections per host (`MaxConnsPerHost = 2`), so even
hostnames with many A records will not open more than two concurrent flows
each.

## IntervalSeconds

- Type: `int`
- Default: `300`
- Minimum: `30`
- Version: `>= v2.3.6`

How often, in seconds, the Site Checker looks for sites that are due for a
check. The default of 5 minutes balances freshness against load. Values below 30
are clamped back to the default.

Each site also has a **Check Interval (seconds)** of its own, 300 by default. A
sweep skips a site that was checked more recently than that. To check a site
every minute, set both values to `60`.

## Example

```ini
[site_check]
Enabled         = true
Concurrency     = 5
IntervalSeconds = 300
```
