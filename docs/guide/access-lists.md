---
outline: [2, 3]
---

# Access Lists

An access list is a named, ordered set of `allow` and `deny` rules. Use one to open a site only to known addresses, or to
keep some addresses out. Sites, streams and locations share a list, and changing it updates all of them.

Nginx UI writes each list to `nginx-ui/access/<identifier>.conf` in the Nginx configuration directory. Sites use it
through a single `include`.

If your sites are behind a proxy or CDN, [configure the real client address](./protect-sites#behind-a-proxy-or-cdn)
first. Otherwise Nginx compares the rules with the address of the proxy.

## Create a list

1. Open **Access Lists** and click **Create Access List**.
2. Enter a **Name**. The **Identifier** is derived from it and names the file. You cannot change it later.
3. Add **Rules** with **Allow**, **Deny** or **Use list**, and enter an address for each. Drag a rule to change its
   place.
4. Choose what happens to **Everything else**: **Deny (403)** or **Allow**.
5. Check the **File Preview** and click **Save**.

Nginx checks the rules from top to bottom, and the first match decides.

| Rule | Value |
| --- | --- |
| **Allow**, **Deny** | An IPv4 or IPv6 address, a network such as `192.0.2.0/24`, `all`, or `unix:` for connections over a Unix socket. |
| **Use list** | Another access list. Its rules are inserted at this place. Its own **Everything else** is not used. |

A list has at most 1000 rules. Lists cannot refer to each other in a circle.

For example, to let only an office network in, add **Allow** `203.0.113.0/24` and set **Everything else** to
**Deny (403)**. To block a single network, add **Deny** `198.51.100.0/24` and set **Everything else** to **Allow**.

## Use a list for a site or stream

1. Open the site or stream in the editor.
2. In the basic mode, find **Access Control** in the server and choose the list. In the advanced mode, use
   **Access Control** in the **Basic** tab of the side panel, which sets every server of the file.
3. Save the site or stream.

**Public** removes the list again.

A location of a site has its own **Access** setting:

| Choice | Effect |
| --- | --- |
| **Inherit from server** | The list of the server applies. |
| **Public** | Everyone can reach the location, whatever the server says. |
| A list | Only this list applies. It replaces the list of the server. |

When a server uses a list, the location of the ACME challenge (`/.well-known/acme-challenge`) stays public, so that
certificates can still be renewed. **Restrict anyway** removes this exception. Renewals over HTTP-01 then fail.
Enabling HTTPS for the site with the HTTP-01 challenge adds the exception again.

### Set access for several sites at once

1. Open **Sites List** or **Manage Streams** and select the entries.
2. Click **Access**.
3. Choose a list or **Public** and click **Apply**.

The choice applies to every server block of the selected entries. Locations with their own setting keep it. Entries that
could not be changed are listed with the reason.

## Change or delete a list

**Edit** opens the list. **Used By** in the editor shows the lists, sites and streams that use it. When you save a list
that is in use, Nginx UI tests the configuration and reloads Nginx. If Nginx rejects it, the previous rules stay in
place.

A list can only be deleted when nothing uses it. Switch the sites, streams and lists under **Used By** to another list
first.

When a site or stream is synchronized to other nodes, the lists it uses are copied along. Later changes to a list are
sent to the same nodes.

The other nodes receive only the rule file, so the list does not appear under **Access Lists** there. To see its rules,
open `nginx-ui/access/<identifier>.conf` in **Manage Configs**. Nginx UI does not let you create a list on such a node
with the same identifier, because that would replace the synchronized rules.

## Warnings

A warning does not keep you from saving, but the list may not do what you want:

| Warning | Meaning |
| --- | --- |
| Rule *n* matches every address | The rules below it never apply. Move it to the end or remove it. |
| Rule *n* sets bits below the prefix | `192.0.2.1/24` is read as `192.0.2.0/24`. |
| This list allows every address | It has no **Deny** rule, and **Everything else** is **Allow**. |
| This list has no rules | Only **Everything else** applies. |

## Update a list through the API

A client can update a list with an access token that has the `api:write` scope:

```bash
curl -X POST https://nginx-ui.example.com/api/access_lists/1 \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Office",
    "fallback": "deny",
    "rules": [{ "type": "allow", "value": "203.0.113.0/24" }],
    "min_reload_interval": 30
  }'
```

The request replaces all rules. They go through the same steps as in the editor: validation, `nginx -t`, a rollback when
Nginx rejects them, a reload, and the synchronization to the nodes of the sites that use the list.

### Share one reload between frequent updates

By default every update reloads Nginx at once. A client that updates lists often sets `min_reload_interval`, in seconds
from 0 to 3600:

- When Nginx UI last reloaded Nginx longer ago than that, the update is applied at once.
- Otherwise the update is validated, tested with `nginx -t` and stored, and Nginx is reloaded once the interval has
  passed. All updates until then share this reload. The nodes receive the list after the reload.
- A save without `min_reload_interval`, such as one in the editor, still reloads at once. It also applies the updates that
  were waiting, and so does every other reload made by Nginx UI.

`apply_state` in the response says what happened:

| `apply_state` | Meaning |
|---|---|
| `applied` | Nginx was reloaded and uses the new rules. |
| `reload_pending` | The rules are stored and passed the test. Nginx uses them after the reload at `reload_at`. |
| `not_enabled` | The rules are stored. No site or stream uses the list, so there was nothing to reload. |

A rejected update answers with an error and leaves the previous rules in place.

`GET /api/access_lists/1` shows later whether the update is live: `reload_pending` turns `false` after the reload. If the
reload fails because another part of the configuration was broken in the meantime, the list stays stored,
`reload_error` holds the reason, Nginx UI sends a notification, and it tries again every minute. Pending updates survive a
restart of Nginx UI.

## Troubleshooting

| Problem | Cause and solution |
| --- | --- |
| The editor shows **Custom rules** and the choice is locked | The server or location has `allow` or `deny` directives that Nginx UI did not write. Remove them from the directives first. |
| Everyone gets `403`, or nobody is blocked | Nginx sees the address of a proxy. See [Behind a proxy or CDN](./protect-sites#behind-a-proxy-or-cdn). |
| Saving fails with an Nginx test error | Nginx rejected the whole configuration, possibly because of another file. The message contains the output of `nginx -t`. |
| Creating a list fails because the rule file already exists | The file was synchronized from another node, or is left over from earlier. Use another identifier. If nothing uses the file, delete `nginx-ui/access/<identifier>.conf` in **Manage Configs** and create the list again. |
| A list is marked **Reload pending** | An API client asked to [share reloads](#share-one-reload-between-frequent-updates). Hover over the mark for the time of the reload. |

## Related

- [Choose a protection](./protect-sites)
- [Blocklists](./blocklists)
- [Password files](./basic-auth)
