# Manage Multi-Host Nginx with Cluster

::: tip Recommended approach
When you want to manage nginx on multiple hosts from a single Nginx UI dashboard, use the **cluster Node** feature instead of host SSH mode.
:::

## When to use what

| Need | host_via_ssh | cluster Node |
|---|---|---|
| Container on host A managing nginx on host A | ✓ | ✓ (overkill) |
| Container on host A managing nginx on host B | ✗ | ✓ |
| One Web UI viewing configs/logs across hosts | No | ✓ |
| Per-host autonomy if peer unreachable | No | ✓ |

## Recommended topology

```mermaid
flowchart TB
  accTitle: One lead node, and a Nginx UI on every host
  accDescr: The browser opens the lead node. The lead node forwards requests over HTTP or HTTPS to the Nginx UI of each peer. Every Nginx UI manages only the Nginx on its own host.
  B["Browser"] --> L
  subgraph H1["Host A: lead node"]
    L["Nginx UI"]:::ui --> N1["Nginx"]
  end
  L -->|"HTTP(S)"| P1
  L -->|"HTTP(S)"| P2
  subgraph H2["Host B: peer"]
    P1["Nginx UI"]:::ui --> N2["Nginx"]
  end
  subgraph H3["Host C: peer"]
    P2["Nginx UI"]:::ui --> N3["Nginx"]
  end
```

| Layer | Role | Notes |
|---|---|---|
| Browser | Opens the lead Nginx UI instance | Use one dashboard for daily operation |
| Lead node | Registers peer nodes and provides the node switcher | Can also manage its own local nginx |
| Peer nodes | Run their own Nginx UI instance | Each peer manages nginx on the same host |
| Cluster federation | Connects the lead node to peers | Requests run on the selected node |

The lead node does not SSH into other hosts. It forwards operations through the cluster node connection. If a node runs Nginx UI in Docker and manages nginx installed on the same host, configure [Manage Host Nginx from Docker](./manage-host-nginx-from-docker) on that node only.

## Setup

### 1. Install nginx-ui on every host

Use the same deployment type on every node when possible. For a native Linux installation, run:

```bash
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

Docker deployments are also supported. See [Install Script](./install-script-linux) and [Getting Started](./getting-started#install-with-docker) for the available installation methods.

### 2. Copy the Node Secret of each peer

Log into the peer's Web UI, go to **Preference** > **Node** and copy the **Node Secret**.

### 3. Register peers on the lead node

Add each peer on the **Nodes** page, see [Add a node](./nodes-and-namespaces#add-a-node). For an unattended deployment, configure the peers in `app.ini` or with Docker environment variables:

::: code-group

```ini [app.ini]
[cluster]
Node = http://10.0.0.2:9000?name=host-b&node_secret=<host-b-secret>&enabled=true
Node = http://10.0.0.3:9000?name=host-c&node_secret=<host-c-secret>&enabled=true
```

```yaml [docker-compose.yml]
services:
  nginx-ui:
    environment:
      - NGINX_UI_CLUSTER_NODE=http://10.0.0.2:9000?name=host-b&node_secret=...&enabled=true,http://10.0.0.3:9000?name=host-c&node_secret=...&enabled=true
```

:::

### 4. Switch nodes from the Web UI

The node switcher at the top of the sidebar routes all subsequent operations to the selected node. Each operation happens **locally on that node**. There is no SSH connection between hosts. A peer must run the same Nginx UI version as the lead node to be selected, see [Switch to a node](./nodes-and-namespaces#switch-to-a-node).

## Sites and streams synced to other nodes

To group sites, copy them on a schedule or send them all at once, use [namespaces](./nodes-and-namespaces#create-a-namespace).

When you save, delete, rename, enable or disable a site or stream, the change is
also sent to its sync nodes and to those of its namespace. The same goes for the
maintenance mode of a site. Nginx UI reports the result of each node as a
notification.

- A disabled node is skipped without a notification. Changes made while it was
  disabled are not sent later. Once you enable the node, save the site or stream
  again, and repeat any other change, such as a deletion or a rename, on the node
  itself.
- A disabled node stays a sync node. The node list shows it with the tag
  **Disabled** as long as it is selected. Clear its checkbox to remove it. To
  select a disabled node, enable it first.
- A name may contain spaces, `+`, `?`, `#`, `%` and non-ASCII letters. A name
  with a complete escape sequence, such as `a%20b.conf`, is not synced, because
  the node would read it as `a b.conf`. A notification reports the error. To sync
  the file, rename it and then save it once more, because the rename itself is
  not sent either.

## Configuration files and certificates synced to other nodes

Saving a configuration file also sends it to its sync nodes and to those set for
its directory. A rename is sent to the sync nodes of the file itself, a deletion
to the nodes selected in the dialog. A certificate is sent to its own sync nodes
and to those of the sites and streams that load it, whenever you save it or it
is issued or renewed. Nginx UI reports the result of each node as a
notification.

A disabled node is skipped without a notification. Changes made while it was
disabled are not sent later. It stays selected as a sync node, with the tag
**Disabled**. Once you enable the node:

- Save the configuration file again. Repeat a deletion or a rename on the node
  itself.
- Save or renew the certificate again. Otherwise the node receives it with the
  next automatic renewal.

## DNS-01 certificates for peers

The DNS-01 plugin only needs to be installed on the lead node. With a peer
selected in the node switcher, the certificate dialog of the site editor offers
**DNS Validation**: **On the main node**, which is the default. The lead node then:

- validates the domain with its own DNS credentials, which never leave it;
- sends the certificate to the peer, where the site loads it;
- renews the certificate and sends every renewal to the peer, unless the peer is
  disabled at that time. Renew the certificate again after you enable the peer.

On the lead node these certificates appear in the certificate list tagged
**For &lt;node&gt;**. Deleting one stops its renewal. The files on the peer stay
unless you choose to remove them as well, and they are kept when a
configuration of the peer still loads them.

Choose **On this node** to validate with the plugin and the DNS credentials of
the peer itself. Signed in on a peer directly, only that is available, and the
dialog asks to install the plugin when it is missing. The peer has to run a
release that can receive these certificates.

## Combining cluster + host_via_ssh

You can have each cluster peer run host_via_ssh internally. In that layout, the container manages nginx on its own host, and cluster federation handles cross-host coordination.

See also:

- [Cluster configuration reference](./config-cluster)
- [Manage Host Nginx from Docker](./manage-host-nginx-from-docker)
