# Nginx Logs

Nginx UI shows the access and error logs of Nginx in the browser. You can follow a log live without any setup. With indexing turned on, you can also search logs, filter them, and see traffic charts and visitor maps.

## Find a log

1. Open **Nginx Log** > **Log List**.
2. Choose the **Access Logs** or **Error Logs** tab.
3. Search by **Name** or **Path** if the list is long.
4. Choose **View** in the row of the log.

The list contains the logs named by `access_log` and `error_log` in your configuration, and the default logs of Nginx. **Nginx Log** > **Access Logs** and **Nginx Log** > **Error Logs** open the default log directly. On the log page, use the selector at the top to change to another file.

## Follow a log live

1. Open the log. If it has several views, choose **Raw**.
2. Keep **Auto Refresh** on. New lines appear at the bottom.
3. Scroll up to load older lines. While you are not at the bottom, the page does not jump to new lines.
4. Enter text in **Filter** to show only matching lines. The filter is a regular expression, matches upper and lower case separately, and applies to the lines already loaded.

[Read-only users](./user-roles) see the lines written while the page is open. Older lines, the structured view and the dashboard are for administrators only.

## Turn on indexing

Indexing uses CPU, memory and disk space. The index takes up to about a quarter of the size of the logs.

1. Open **Nginx Log** > **Log List** and choose **Enable Advanced Indexing**.
2. If the dialog asks for the database, choose **Download GeoLite2 Database** and wait until it is installed. **Enable Indexing** stays disabled without it.
3. Choose **Enable Indexing**.

Nginx UI starts to index all logs of the list, including their rotated and compressed files. **Index Status** shows the progress. After that, it reads new lines every 15 minutes, see [IncrementalIndexInterval](./config-nginx-log#incrementalindexinterval).

If the server cannot download the database, copy `GeoLite2-City.mmdb` to the directory of `app.ini`, or set [IndexingEnabled](./config-nginx-log#indexingenabled) in `app.ini`, which does not need it.

## Search an access log

1. Open an access log. The **Structured** view is the default once indexing is on.
2. Set the **Time Range**, or choose one under **Quick Select**.
3. Enter a search in **Full Text Search**, or fill in single fields such as **IP Address**, **Status** or **Request Path**.
4. Choose **Search**.

All conditions must match. These searches answer common questions:

| Search | Finds |
|---|---|
| `status:5xx` | Requests that ended with a server error |
| `ip:203.0.113.0/24 -status:200` | Unsuccessful requests of one network |
| `path:/api/ rt:>1` | API requests that took longer than one second |
| `"GET /login" -ua:curl` | A phrase, without requests by curl |

See [Search syntax](./config-nginx-log#search-syntax) for every filter. If part of a search is not a valid filter, it is searched as text and a message names it.

The figures above the table, such as **PV**, **UV** and **Traffic**, cover all results of the search. Click a column header to sort.

## Search an error log

1. Open an error log and choose **Structured**. Error logs open in the **Raw** view.
2. Choose one or more levels under **Level**.
3. Set the time range, enter a search such as `upstream timed out`, and choose **Search**.

Open a row to see the original line. Error logs have no dashboard.

## See traffic charts and maps

1. Open an access log and choose **Dashboard**.
2. Choose a **Date Range**. The page starts with the latest day in the index.

The dashboard shows visits, visitors, traffic and requests per second, charts by hour and day, the ten most visited URLs, and browsers, operating systems and devices.

The map shows visitors by country. In the Chinese interface, you can change to a map of China with provinces and cities. The locations come from the database that was installed when a line was indexed. After you change the database, choose **Rebuild** for the log. See [IP location](./config-nginx-log#ip-location).

To see requests, errors and response times per upstream server, open **Upstream** > **Upstream Traffic**. This needs a log format that records the server, see [Upstream traffic](./config-nginx-log#upstream-traffic).

## See the traffic of one site

Give each site a log of its own, or its requests mix with those of other sites in the default log:

```nginx
server {
    server_name example.com;
    access_log /var/log/nginx/example.com.access.log;
    error_log  /var/log/nginx/example.com.error.log;
}
```

Then open the site list and choose **Analytics** in the row of the site. The button appears when indexing is on, and opens the dashboard of the access log of the site.

The log must be in a directory Nginx UI may read: the directories of the default logs, the Nginx prefix and those in [LogDirWhiteList](./config-nginx#logdirwhitelist).

## Rebuild or turn off the index

- To index one log again, choose **Rebuild** in its row.
- To start over with all logs, choose **Rebuild All Index**. This deletes the whole index first, so searches are incomplete until it has finished.
- To stop indexing, choose **Disable Advanced Indexing**. The index files are kept. To free the space, delete the directory of [IndexPath](./config-nginx-log#indexpath) after that.

## Troubleshooting

| Problem | Solution |
|---|---|
| A log is not in the list, or the page says `the log path is not under the paths in settings.NginxSettings.LogDirWhiteList` | The log must be in an allowed directory, see [LogDirWhiteList](./config-nginx#logdirwhitelist), and must be a regular file. A link to `/dev/stdout`, as in the official Nginx container image, does not work, see [Logs in containers](./config-nginx-log#logs-in-containers). |
| **Index Status** is **Error** | Hover over the status for the reason, then choose **Rebuild**. |
| New lines are missing in a search | They are indexed at the next run. Use the **Raw** view for current lines. |
| **No valid access log path found for this site** | The site has turned its log off, or its log is not a regular file in an allowed directory. |
| Indexing uses too much memory | Set [MaxConcurrentIndexTasks](./config-nginx-log#maxconcurrentindextasks) to `1`. |

## Related

- [Nginx Log settings](./config-nginx-log)
- [Traffic intelligence](./traffic-inspection), which records requests without log files
- [Logrotate](./config-logrotate)
- [Upstream groups](./upstreams)
