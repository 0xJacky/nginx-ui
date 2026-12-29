# Analytic

Nginx UI records the CPU usage, network traffic and disk I/O of the server, so
the charts under [**Dashboard** > **Server**](./dashboard#view-the-history) can show the last hour, 12 hours, day or
7 days next to the live view.

One average per minute is recorded. The charts combine several minutes in one
point for the longer ranges, so short peaks appear lower there than in the live
view. Times when Nginx UI was not running stay empty.

To keep writes low on SD cards and routers, the averages are collected in memory
and written every 30 minutes and on shutdown. With the default settings this
is 48 small transactions and about 1.3 MB a day, and the table stays below 1 MB.
A crash or power failure loses up to 30 minutes of history.

## HistoryDays

- Type: `int`
- Default: `7`
- Range: `[0, 30]`
- Environment Variable: `NGINX_UI_ANALYTIC_HISTORY_DAYS`
- Version: `>= v3.3.0`

How many days of history are kept. `0` turns it off: nothing is written, the
recorded history is deleted, and the dashboard only offers the live view. Ranges
longer than this value are hidden.

## NetworkInterfaces

- Type: `[]string`
- Default: empty
- Environment Variable: `NGINX_UI_ANALYTIC_NETWORK_INTERFACES`
- Version: `>= v3.3.0`

The network interfaces counted in the network statistics and charts, separated
by commas. When empty, every active physical interface that has a public or
private address is counted. Set it when the server has several
interfaces and only some of them matter. Virtual interfaces such as `br-lan` or
`wg0` can be named as well.

## Example

```ini
[analytic]
HistoryDays       = 7
NetworkInterfaces = eth0,wg0
```

Restart Nginx UI after changing these settings.
