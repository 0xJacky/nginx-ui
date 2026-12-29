# Nodes and namespaces

Manage several servers from one Nginx UI. A **node** is another Nginx UI instance that this one, the main node, controls. A **namespace** groups sites and streams and names the nodes they are copied to.

For the layout of a cluster and per-content sync rules, see [Manage multi-host Nginx with cluster](./manage-multi-host-nginx-with-cluster).

## Before you start

- Install Nginx UI on every server, in the same version where possible. You can only switch to a node that runs exactly the version of the main node.
- The main node must reach the address of each node over HTTP or HTTPS.
- Keep the system clocks synchronized. Requests between nodes are signed and expire.
- Sign in as an administrator. [Read-only users](./user-roles) can look at nodes and namespaces but not change them.

If your account uses two-factor authentication, Nginx UI asks for it before most of the actions below.

## Add a node

1. Sign in to the server you want to add, open **Preference** > **Node** and copy the **Node Secret**.
2. On the main node, open **Nodes** and add a node.
3. Fill in the form:

   | Field | Value |
   | --- | --- |
   | **Name** | The name shown in the node switcher and in notifications |
   | **URL** | The final address of the node, such as `https://node1.example.com:9000`, without credentials or query parameters |
   | **Node Secret** | The secret from step 1 |
   | **Enabled** | Turn it on to connect to the node |
   | **Accept plugin sync** | Turn it off to keep the plugins of this node out of [plugin sync](./plugins#sync-plugins-to-nodes) |

4. Save. The **Status** of the node changes to **Online**.

Nodes can also come from `app.ini` or an environment variable, see [Cluster](./config-cluster). After changing the file, select **Load from settings** on the **Nodes** page.

### Authentication status

The Node Secret only starts the relationship. In the background, the main node exchanges it for a key pair of its own and signs its requests with that. The **Authentication** column shows the progress:

| Status | Meaning |
| --- | --- |
| **Paired signature** | Done, requests are signed with the key pair |
| **Upgrade pending**, **Upgrading** | The exchange is queued or running. The node already works with the secret |
| **Waiting for target** | The node runs a version without paired signatures. Upgrade it, Nginx UI tries again on its own |
| **Upgrade failed** | Select the status to see the reason, then **Retry authentication upgrade** |
| **Upgrade paused** | The node is disabled. Enable it to continue |
| **Unpaired** | No secret is stored, for example after restoring a backup from another server. Edit the node and enter its Node Secret |

## Switch to a node

1. Select the node name at the top of the sidebar.
2. Choose a node. The pages now show and change that node, until you switch back to **Local**.

To see two nodes side by side, select **Open in split view** next to a node.

A node you cannot choose shows the reason: **Offline**, **Unknown** when it has not reported its version, or its version number when that differs from the main node.

## Bring a new node up to date

A new node starts without your configuration. Push it once:

1. Open **Nodes** and select the nodes.
2. Select **Sync Configs**.
3. Choose what to send: **Configurations**, **Sites**, **Streams**. Clear **Overwrite exist file** to leave files alone that the node already has.
4. Confirm. The sync runs in the background and reports the result when it finishes.

::: warning
With **Overwrite exist file** on, files of the same name on the node are replaced.
:::

What travels and what does not:

| Content | Sent |
| --- | --- |
| Configuration files below the Nginx configuration directory | Yes, except `nginx.conf`, files over 5 MB, and files that are not text or not a supported configuration file. These are listed as skipped |
| Sites and streams | Yes, with their enabled or disabled state and namespace |
| Certificates that these sites and streams load | Yes |
| Access lists, password files and snippets that they use | Yes. A snippet the node already has is not replaced when you sync without **Configurations** |
| Files that exist only on the node | Left alone, nothing is deleted |

The same page also offers **Reload Nginx**, **Restart Nginx** and **Upgrade** for the selected nodes. For the last one, see [Upgrade several nodes](./upgrade#upgrade-several-nodes).

## Create a namespace

1. Open **Namespaces** and add one.
2. Set the options:

   | Option | Choices |
   | --- | --- |
   | **Post-sync Action** | **Reload Nginx** (default) applies a synced site at once. **No Action** only writes the file, and it goes live with the next reload of Nginx on the node |
   | **Upstream Test Type** | Where the availability of proxy targets is tested: **Local** on this server, **Remote** on the sync nodes, **Mirror** on both |
   | **Deploy Mode** | **Local** (default) serves the sites here and on the sync nodes. **Remote** serves them on the sync nodes only, the local Nginx neither tests nor loads them |
   | **Sync Strategy** | **Manual** (default) or **Automatic**, which repeats the full namespace sync |
   | **Sync Interval (minutes)** | For **Automatic**, 30 by default |

3. Under **Sync Nodes**, select the nodes, then save.
4. Open a site or stream and choose the **Namespace** in the side panel, then save it.

::: warning
When you save an enabled site into a namespace with **Deploy Mode** **Remote**, it is taken out of the local Nginx and is no longer served here.
:::

## How changes reach the nodes

```mermaid
flowchart LR
  accTitle: A site goes to the sync nodes of its namespace and to its own
  accDescr: On the main node, a site in a namespace goes to node 1 and node 2, the sync nodes of the namespace. A site without a namespace goes to node 2 and node 3, which are selected on the site itself.
  subgraph M["Main node"]
    S1["Site in a namespace"]
    S2["Site without a namespace"]
  end
  S1 -->|"namespace"| A["Node 1"]:::ui
  S1 -->|"namespace"| B["Node 2"]:::ui
  S2 -->|"own selection"| B
  S2 -->|"own selection"| C["Node 3"]:::ui
```

- **When you save.** Saving, enabling, disabling, renaming or deleting a site or stream sends the change to the sync nodes of its namespace and to the nodes selected on the site or stream itself.
- **When you select Sync.** **Sync** on the **Namespaces** page sends the namespace with all of its sites and streams, and overwrites those files on the nodes.
- **On a schedule.** **Automatic** does the same as **Sync** at every interval. Changes made directly on a node are overwritten. You get a notification only when something fails.

The name, **Post-sync Action** and **Upstream Test Type** of a namespace are copied. The list of sync nodes and the **Deploy Mode** stay on the main node.

Disabled nodes are skipped, and changes made in the meantime are not sent later. After you enable a node, select **Sync** on its namespaces.

## Check that a change is live

After you save a site, one notification per node tells what happened there (since v3.3.0):

| Notification | State on the node |
| --- | --- |
| **Save Remote Site Success**: saved and applied | The site is live |
| **Remote Site Reload Pending**: saved but not live yet | Nginx was not reloaded, because the **Post-sync Action** is **No Action** or the site has no namespace. Select the node on the **Nodes** page and then **Reload Nginx** |
| **Save Remote Site Success**: saved successfully | The site was not enabled on the node when it was saved, or the node runs an older version that does not report its state |

Streams have the same notifications.

## Troubleshooting

| Problem | What to do |
| --- | --- |
| The node is **Offline** | Hover over the icon next to the status to see the error. Check the URL, the network and the TLS certificate |
| **System clocks are out of sync** | Synchronize the time on both servers, for example with `sudo timedatectl set-ntp true`. For Docker, correct the clock of the host |
| **Upgrade failed**: the node rejected the Node Secret | Copy the secret from the node again and save it in the node's form |
| **Upgrade failed**: the node redirects | Save the final address of the node, usually the one with `https` |
| The node is online but cannot be chosen in the switcher | Its version differs. [Upgrade](./upgrade#upgrade-several-nodes) the node or the main node |
| **This namespace has no sync node** | Edit the namespace and select nodes under **Sync Nodes** |
| A site fails with a configuration test error on the node | The site includes a file the node does not have. Send it with **Sync Configs** first |

## Related

- [Manage multi-host Nginx with cluster](./manage-multi-host-nginx-with-cluster)
- [Cluster reference](./config-cluster) and [Node reference](./config-node)
- [High availability](./high-availability)
- [Upgrade](./upgrade)
