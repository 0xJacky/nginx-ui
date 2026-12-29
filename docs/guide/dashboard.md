# Dashboard

The dashboard shows the load of the server, the connections and settings of Nginx, and whether your sites answer. Use it to spot a problem, and to get a message when a site or another URL stops working.

| Page | Shows |
|---|---|
| **Dashboard** > **Server** | CPU, memory, storage, network and disk I/O of the server, and the other nodes |
| **Dashboard** > **Nginx** | Connections, requests, processes and modules of Nginx |
| **Dashboard** > **Sites** | The state of every site and of the URLs you add |

[Read-only users](./user-roles) can open all three pages, but cannot change anything on them.

## Watch the server

Open **Dashboard** > **Server**. The upper cards show system information, the use of **Memory**, **Swap** and **Storage**, and the bytes received and sent in total. The charts below show CPU, network and disk I/O. When nodes are configured, a **Nodes** card lists each one with its state and load.

**Storage** adds up the local file systems. Network file systems such as NFS and SMB are not counted.

## View the history

1. Open **Dashboard** > **Server**.
2. Above the charts, switch from **Live** to **1 hour**, **12 hours**, **1 day** or **7 days**.

The charts then show recorded averages and are refreshed every minute. Longer ranges combine several minutes in one point, so short peaks look lower than in the live view. A gap means that Nginx UI was not running.

The history is kept for 7 days by default. A range longer than that setting is hidden, and with `HistoryDays = 0` only the live view is left. To change this, or to choose the network interfaces that count, see [Analytic](./config-analytic).

## Watch Nginx

The figures on this page come from the `stub_status` module of Nginx.

1. Open **Dashboard** > **Nginx**.
2. Turn on **Enable stub_status module**.

Nginx UI writes `conf.d/stub_status_nginx-ui.conf`, a server that only answers `127.0.0.1`, and reloads Nginx. It listens on port `51820`; change it with [StubStatusPort](./config-nginx#stubstatusport). Turning the switch off removes the file and reloads Nginx again.

The page then updates about every 5 seconds:

| Card | Shows |
|---|---|
| **Performance Metrics** | The theoretical maximum of requests and connections, requests per connection and the number of processes |
| **Process Distribution** | Worker, master, cache and other processes |
| **Request statistics**, **Process information**, **Configuration information** | The single values as tables |
| **Modules** | Built-in and dynamic modules, and whether they are loaded |

**Max Requests Per Second** and **Max Concurrent Connections** are `worker_processes` × `worker_connections`, not a measurement. After you install a module, choose **Refresh Modules Cache** on the **Modules** tab.

## Change performance settings

1. Open **Dashboard** > **Nginx** and choose **Params Optimization**.
2. Change the values on the **Performance** tab, such as **Worker Connections**, **Keepalive Timeout**, **GZIP Compression** or **Client Max Body Size**.
3. To define a proxy cache, turn on **Enable Proxy Cache** on the **Cache** tab and set **Cache Path** and **Shared Memory Zone**.
4. Choose **OK**.

Nginx UI writes the values to `nginx.conf`, tests the configuration and reloads Nginx. If the test fails, the file is put back.

::: warning
Saving writes every value of the **Performance** tab to `nginx.conf`, also those the file did not set before. Check the values you did not change as well.
:::

The switch for **Worker Processes** always starts as **Auto**, also when `nginx.conf` sets a number. The number next to it is the current value.

The **Cache** tab only adds the `proxy_cache_path` directive. A site uses the cache once its configuration contains `proxy_cache` with the name of the zone.

## Check your sites

**Dashboard** > **Sites** shows a card for every `server_name` of the enabled sites, except `localhost` and `_`. Click a card to open the site.

| Card shows | Meaning |
|---|---|
| Green dot | The last check passed |
| Red or yellow dot | The last check failed. Hover over the reason on the card for the full error |
| Blue dot | A check is running |
| Gray dot | There is no result yet |
| **Disabled** | The check of this site is turned off |
| **Paused** | All site checks are turned off |

The card also shows the response time, the status code and the days left on the certificate. The refresh button at the top checks every site at once.

### Change how a site is checked

1. Choose the gear button at the top of the page.
2. Choose the gear button on the card of the site.
3. Change the settings:

   | Setting | Use it to |
   |---|---|
   | **Enable Health Check** | Stop checking this site |
   | **Protocol** | Check with HTTP, HTTPS, gRPC or gRPCS |
   | **Custom Health Check Target** | Check another address, for example when the public one is not reachable from the server |
   | **Site Card Click URL** | Open another address from the card |
   | **Expected Status Codes** | Accept other codes than 200, for example 401 for a site with a login |
   | **Expected Text**, **Not Expected Text** | Check the content of the answer |
   | **Custom Headers** | Send a header, such as a token |
   | **Advanced Settings** > **Check Interval (seconds)** | Set the time between two checks, 30 to 3600, 300 by default |
   | **Advanced Settings** > **Validate SSL Certificate** | Report an untrusted certificate as a failure |

4. Choose **Test** to try the settings without saving them.
5. Choose **Save**.

If a plugin offers [another kind of check](./plugins), **Check Method** lets you choose it. The settings of a site are copied to the nodes it is synchronized to.

An untrusted certificate is only a failure when **Validate SSL Certificate** is on or the check sends custom headers or a body. The interval of a site cannot be shorter than the interval of all checks, see [Site Check](./config-sitecheck#intervalseconds).

To arrange the cards, drag them in the settings mode and choose **Save Order**.

## Monitor any other URL

1. On **Dashboard** > **Sites**, choose **Add Monitor**.
2. Enter the **Monitor URL**, starting with `http`, `https`, `grpc` or `grpcs`, such as `https://status.example.com/health`.
3. Enter a **Monitor Name**, or leave it empty to use the host.
4. Choose **OK**.

The monitor gets a card with the tag **Monitor** and is checked like a site. Change or delete it in the settings of its card. The checks run from the Nginx UI server, so a URL in its private network works too. Monitors belong to the node they were added on and are not synchronized.

Monitors need Nginx UI 3.3.0 or later.

## Get notified when a site fails

1. Set up a channel under [Notifications](./notifications#add-a-channel). Without one, the alerts only appear inside Nginx UI.
2. On **Dashboard** > **Sites**, choose the gear button at the top, then the one on the card.
3. Turn on **Failure Notifications** and set when to alert:

   | Setting | Default |
   |---|---|
   | **Failure Status Codes** | 502, 503, 504 |
   | **Notify on connection, DNS, and timeout errors** | On |
   | **Consecutive Failures** before the first alert | 2 |
   | **Reminder Cooldown (seconds)** between reminders while the site is down, `0` for no reminders | 900 |
   | **Notify when the site recovers** | On |

4. Choose the **Notification Channels**. Only the selected channels get the alert.
5. Choose **Save**.

To use the same rules everywhere, choose **Failure notifications for all sites** at the top in the settings mode. It applies once to the cards that exist now, not to sites you add later, and replaces the rules and channels of each.

::: tip
A failure is sent as a warning and a recovery as a success. A channel that is limited to other [levels](./notifications#choose-the-levels) does not deliver them. Channels are not synchronized: choose them on each node.
:::

## Troubleshooting

| Problem | Solution |
|---|---|
| `failed to get stub status`, and the switch goes back to off | Check that `nginx.conf` includes `conf.d/*.conf` in the `http` block, and that no other service uses the port. Nginx UI asks `127.0.0.1`, so this also fails when Nginx runs in another container or on another host. |
| `nginx process information is not available when nginx runs on an SSH host` | Nginx UI manages this Nginx over SSH, where its processes cannot be read. |
| **Health checks paused** | Turn on **Enable site health checks** under **Preference** > **Health Check**. |
| A site is missing | Enable it, and give it a `server_name` other than `localhost` or `_`. |
| **Hostname could not be resolved** although the site works | The server itself cannot resolve the name. Set **Custom Health Check Target** or **DNS Resolver**. |
| No alert arrives | Check that a channel is selected, that it is enabled and that its levels include **Warning**. |

## Related

- [Notifications](./notifications)
- [Site Check settings](./config-sitecheck)
- [Analytic settings](./config-analytic)
- [Nodes and namespaces](./nodes-and-namespaces)
- [Nginx logs](./logs)
