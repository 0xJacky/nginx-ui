# Streams

A stream forwards TCP or UDP connections, for example to a database, a mail server
or a DNS server. Nginx passes the traffic on without looking at HTTP. For
websites and HTTP APIs, use [Sites](./sites).

Changing a stream needs an administrator. [Read-only users](./user-roles) can open
the list and the editor.

## Before you begin

- Your Nginx needs the stream module.
- `nginx.conf` needs a `stream` block that includes `streams-enabled`:

  ```nginx
  stream {
      include /etc/nginx/streams-enabled/*;
  }
  ```

  **System** > **Self Check** checks this, and **Attempt to fix** adds it.
- The port must be free and open in your firewall. If Nginx runs in a container,
  publish the port as well.

## Add a stream

1. Open **Manage Streams** and click **Add**.
2. Enter a name, such as `postgres.conf`, and click **OK**. The new stream is
   disabled and has one empty server.
3. Click **Edit** next to the stream.
4. Under **Server**, click **Add Directive Below** and add `listen` with the port,
   for example `5432`.
5. Add `proxy_pass` with the target, for example `192.0.2.10:5432`.
6. Click **Save**.
7. In the **Basic** tab on the right, turn on **Enabled** and confirm.

Nginx UI tests the configuration and reloads Nginx. If the test fails, the stream
stays disabled and the error is shown.

The result looks like this:

```nginx
server {
    listen 5432;
    proxy_pass 192.0.2.10:5432;
}
```

For UDP, add `udp` to `listen`:

```nginx
server {
    listen 53 udp;
    proxy_pass 192.0.2.53:53;
}
```

## Balance connections across servers

```mermaid
flowchart LR
  accTitle: A stream with a backup server
  accDescr: Clients connect to Nginx on TCP port 5432. Nginx passes the connections to 192.0.2.10 port 5432. The server 192.0.2.11 is a backup that is used only when the first one is not available.
  C["Clients"] -->|"TCP :5432"| N["Nginx"]
  subgraph G["upstream postgres"]
    A["192.0.2.10:5432"]
    B["192.0.2.11:5432"]
  end
  N --> A
  N -.->|"backup"| B
```

1. Open the stream in **Basic Mode** and expand **Upstream**.
2. Click **Add Upstream** and enter a name, such as `postgres`.
3. Add a `server` directive for each target.
4. In the server tab, set `proxy_pass` to the name of the upstream.
5. Click **Save**.

```nginx
upstream postgres {
    server 192.0.2.10:5432;
    server 192.0.2.11:5432 backup;
}
server {
    listen 5432;
    proxy_pass postgres;
}
```

The switch next to a `server` takes it out of the upstream without deleting it.
Shared [upstream groups](./upstreams) are for sites only.

## Edit a stream

The switch at the top right of the editor changes between **Basic Mode**, with
forms, and **Advance Mode**, with the whole file as text. Save before you switch
back to **Basic Mode**, because the switch loads the saved file.

When you save an enabled stream, Nginx UI writes the file, tests the whole Nginx
configuration and reloads Nginx. If the test or the reload fails, it puts the
previous file back. A disabled stream is only written, and tested when you enable
it.

::: warning
After a failed save, **Saved successfully** can appear next to the error message.
The error counts: the change was not saved. In **Advance Mode** the editor also
loads the saved file again and your changes are gone, so copy the text before you
save a larger change.
:::

Some directives need an extra confirmation. See
[Restricted directives](./configs#restricted-directives).

## Limit who can connect

In the server tab, choose an [access list](./access-lists) under
**Access Control**. To set one for several streams, select them in the list and
click **Access**. Password protection is an HTTP feature and does not exist for
streams.

## Disable, duplicate, rename or delete a stream

| Action | Where | What it does |
| --- | --- | --- |
| Disable | The switch in the **Status** column, or **Basic** in the editor | Removes the stream from `streams-enabled` and reloads Nginx |
| **Duplicate** | List | Copies the file under a new name. The copy is disabled. Change its port before you enable it |
| **Rename** | **Basic** in the editor | Renames the file and keeps its history. The new name stays, even when the configuration test then fails |
| **Delete** | List | Deletes the file. Disable the stream first, or Nginx UI refuses |

Streams have no maintenance mode.

## Restore an earlier version

1. Switch the editor to **Advance Mode**.
2. Click **History**, select a version and click **Compare with Current**.
3. Click **Restore this version**.
4. Click **Save**.

## Deploy a stream to other nodes

In the **Basic** tab, choose a **Namespace**, select nodes under
**Synchronization**, or both, then save. Later changes are repeated on these
nodes. The access lists, snippets and certificates the stream uses are sent
along. See
[Sites and streams synced to other nodes](./manage-multi-host-nginx-with-cluster#sites-and-streams-synced-to-other-nodes).

A stream can be moved to another namespace, but not taken out of all namespaces
again.

## Troubleshooting

| Problem | Cause and solution |
| --- | --- |
| Enabling fails with `unknown directive "stream"` | Nginx has no stream module. Install the module package of your distribution, or load the dynamic module in `nginx.conf`. |
| The stream is enabled but does not answer | `nginx.conf` does not include `streams-enabled`. Open **System** > **Self Check**. |
| The same, and the error log of Nginx shows `Address already in use` | Another program uses the port. The configuration test does not detect this. Stop that program or choose another port. |

## Related

- [Sites](./sites)
- [Configuration files](./configs)
- [Access Lists](./access-lists)
- [Nodes and namespaces](./nodes-and-namespaces)
