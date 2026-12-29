# Cluster
From v2.0.0-beta.23, you can define the nodes of a cluster in the `cluster` section of the configuration file. To add nodes in the web interface instead, see [Nodes and namespaces](./nodes-and-namespaces#add-a-node).

## Node
- Type: `string`, can be repeated
- Structure: `Scheme://Host(:Port)?name=NODE_NAME&node_secret=NODE_SECRET&enabled=(true/false)`
- Example: `http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true`

`name` and `node_secret` are required, an entry without them is skipped. Without `enabled=true` the node is added but disabled.

Use the final address of the node. Nginx UI follows a redirect of a node only when it leads to `https` on the same host and path, on any port. For a write, the status must also be `307` or `308`. When a site, stream, configuration file or certificate sync meets any other redirect, it fails with a notification.

To configure several nodes, repeat the key:
```ini
[cluster]
Node = http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true
Node = http://10.0.0.2:9000?name=node2&node_secret=my-node-secret&enabled=false
Node = http://10.0.0.3?name=node3&node_secret=my-node-secret&enabled=true
```

Nginx UI creates these nodes when it starts. To read the file again without a restart, select **Load from settings** on the **Nodes** page.

To avoid conflicts with nodes that already exist in the database, Nginx UI compares the address, which is the part before the `?`. If the address is new, the node is created. Otherwise nothing changes, also when the name, the secret or `enabled` differ. Edit such a node on the **Nodes** page.

If you delete a node from the configuration file, Nginx UI does not delete the record from the database.
