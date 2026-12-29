---
outline: [2, 3]
---

# Blocklists

A blocklist source fetches a list of addresses, and Nginx denies them on the sites you choose. Use it for lists that
change on their own, such as a public feed of bad addresses. For a few addresses you maintain yourself, use an
[access list](./access-lists).

Nginx UI writes each source to a file of its own, `blocklists/<id>.conf` in the Nginx configuration directory, with one
`deny` rule per address or network. A source does nothing until a site includes that file.

## Before you start

- You need a source type. Traffic inspection offers one, **Traffic inspection blocks**. All others come from plugins:
  install and enable a plugin that offers blocklist sources under **Plugins** > **Marketplace**.
- Only a signed-in administrator can change sources and apply them. Read-only users can view the page. Access tokens
  cannot change anything here.
- If your sites are behind a proxy or CDN, [configure the real client address](./protect-sites#behind-a-proxy-or-cdn)
  first.

## Add a source

1. Open **Blocklists** and add an entry.
2. Enter a **Name**.
3. Choose a **Source Type** and fill in the fields it asks for, such as an API key.
4. Set the **Refresh Interval** in seconds, at least `60`. Each source type suggests its own value.
5. Keep **Status** on and save.

Nginx UI fetches the list within about 30 seconds. **Last Result** then shows **Success**, and **Entries** the number of
`deny` rules. Hover over the result to read the details.

## Apply a source to sites

1. In the row of the source, click **Apply to Sites**.
2. Select the sites that should deny the listed addresses. Clear a site to remove the blocklist from it.
3. Click **Apply**.

Nginx UI adds the include line to every server block of each selected site, tests the configuration and reloads Nginx.
Sites are changed one by one: when one fails, the dialog names it with the reason and the others keep their change.

The line is placed before the `allow` and `deny` rules and the access list of the server. Nginx stops at the first rule
that matches, so a blocklist behind them might never be reached.

### Sites you cannot select

| Label | Reason |
| --- | --- |
| **Ingress** | An [ingress](./ingress) generates the site and would overwrite the change. |
| **Remote** | The namespace of the site deploys to other nodes only. |
| **Synced** | The site is synchronized to other nodes, which do not have the blocklist file. |

Do not add the include line to **Remote** and **Synced** sites by hand either. Nginx on the other nodes refuses a
configuration that includes a missing file.

### Apply it to a location

A location with its own `allow` or `deny` rules or its own access list does not inherit the rules of the server, so the
blocklist does not apply there. Add it yourself:

1. Copy the line in the **Include** column, for example `include blocklists/3.conf;`.
2. Open the site and paste the line into the location, before its other access rules.
3. Save the site.

## Refresh a source

Every source is fetched again on its interval. A source can ask for an earlier refresh. Nginx is reloaded only when the
list changed.

Click **Refresh Now** to fetch the list at once. This also works for a disabled source.

When a refresh fails, the previous list stays in use. Nginx UI tries again after 5 minutes, or sooner when the interval
is shorter.

Nginx UI skips entries that are not an IP address or network, and any network that covers every address. It removes
duplicates and writes at most 100,000 rules per source.

## Disable or delete a source

- **Disable** a source to stop the automatic refresh. The sites keep denying the addresses of the last list. To lift
  the block, remove the source from the sites.
- **Delete** a source after you removed it from every site. Nginx UI refuses while the running configuration includes
  the file.

::: warning
The check covers only what Nginx loads. Remove the blocklist from disabled sites too, or they fail the configuration
test when you enable them again.
:::

## Use the blocks of traffic inspection

Clients you block under **Intelligence** > **Blocks** are only recorded until a blocklist source of the type
**Traffic inspection blocks** is applied to a site.

1. Open **Intelligence** > **Blocks**.
2. Click **Enforce on sites**. Nginx UI creates the source.
3. Select the sites and click **Apply**.

See [Traffic inspection](./traffic-inspection).

## Troubleshooting

| Problem | Cause and solution |
| --- | --- |
| No source type to choose | No enabled plugin offers one. Install and enable a plugin first. |
| "The plugin that provides this source type is not enabled" | The plugin was disabled or removed. The last list stays in use but is no longer refreshed. Enable the plugin again. |
| **Last Result** is **Failed** | Hover over it for the reason. Either the source did not answer or Nginx rejected the configuration. The previous list stays in use. |
| A listed address still reaches the site | Check that the site is in **Used By**, that the location has no access rules of its own, and that Nginx sees the [real client address](./protect-sites#behind-a-proxy-or-cdn). |
| The source cannot be deleted | A site still includes the file. Click **Apply to Sites** and clear every site. Remove lines you added to other files yourself. |

## Related

- [Choose a protection](./protect-sites)
- [Access lists](./access-lists)
- [Plugins](./plugins)
- [Traffic inspection](./traffic-inspection)
