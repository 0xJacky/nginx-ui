# Access Lists

An access list is a named, ordered set of `allow` and `deny` rules. Nginx UI writes each list to
`nginx-ui/access/<identifier>.conf` below the Nginx configuration directory, and sites, streams and locations use it
through a single `include`. Changing the list updates every site that uses it.

Manage lists on the **Access Lists** page, and choose one for a server or a location in the site editor.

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
