# High Availability with Keepalived

Two Nginx servers can share one virtual IP address (VIP). [Keepalived](https://www.keepalived.org/) moves the VIP to
the second server when Nginx or the whole first server fails, and clients keep using the same address.

Nginx UI and Keepalived have separate tasks: Nginx UI keeps the configuration of both servers the same, Keepalived
decides which one answers. Nginx UI does not manage `keepalived.conf`, since a mistake there cuts off the address you
manage it through.

```mermaid
flowchart TB
  accTitle: Keepalived moves the address, Nginx UI copies the configuration
  accDescr: Clients use the virtual address 192.0.2.100. It leads to server 1, and to server 2 after a failure. Keepalived on both servers talks over VRRP. Nginx UI on server 1 sends the configuration to server 2.
  C["Clients"] --> V["VIP 192.0.2.100"]
  V -->|"normally"| N1
  V -.->|"after a failure"| N2
  subgraph A["Server 1 192.0.2.11"]
    N1["Nginx + Keepalived"]
    U1["Nginx UI"]:::ui
  end
  subgraph B["Server 2 192.0.2.12"]
    N2["Nginx + Keepalived"]
    U2["Nginx UI"]:::ui
  end
  N1 <-->|"VRRP"| N2
  U1 -->|"configuration"| U2
```

## Before you start

- Install Nginx UI on both servers and connect them as nodes, see
  [Manage multiple hosts](./manage-multi-host-nginx-with-cluster). Choose the other server as a sync node of every
  site, upstream group and certificate it should be able to serve.
- Both servers need an address in the same network segment, and the VIP must be a free address of it. Most cloud
  providers do not allow this. Use their floating IP or load balancer there.
- Allow VRRP (IP protocol 112) between the two servers in the firewall.

The example uses `192.0.2.11` and `192.0.2.12` for the servers, `192.0.2.100` for the VIP and `eth0` as the interface.

## Check script

Install Keepalived and curl, then create `/etc/keepalived/check-nginx.sh` on both servers, owned by root, and make it
executable with `chmod 755`:

```sh
#!/bin/sh
# Any HTTP answer counts, also 404: it shows that Nginx accepts connections.
exec curl -s -o /dev/null --max-time 1 http://127.0.0.1/
```

Check Nginx here and not Nginx UI. Sites keep working while Nginx UI is stopped or updated, so that is no reason to
move the VIP.

## Keepalived configuration

`/etc/keepalived/keepalived.conf` on the first server:

```text
global_defs {
    enable_script_security
    script_user root
}

vrrp_script chk_nginx {
    script "/etc/keepalived/check-nginx.sh"
    interval 2
    timeout 2
    fall 2
    rise 2
    weight -20
}

vrrp_instance VI_1 {
    state MASTER
    interface eth0
    virtual_router_id 51
    priority 110
    advert_int 1

    unicast_src_ip 192.0.2.11
    unicast_peer {
        192.0.2.12
    }

    virtual_ipaddress {
        192.0.2.100/24
    }

    track_script {
        chk_nginx
    }
}
```

On the second server change four values:

| Setting | First server | Second server |
| --- | --- | --- |
| `state` | `MASTER` | `BACKUP` |
| `priority` | `110` | `100` |
| `unicast_src_ip` | `192.0.2.11` | `192.0.2.12` |
| `unicast_peer` | `192.0.2.12` | `192.0.2.11` |

The absolute value of `weight` must be larger than the difference of the priorities, so that a server without a working Nginx falls behind the
other one. `virtual_router_id` must not be used by another VRRP group in the same network.

Test the file with `keepalived -t`, then start the service on both servers.

## Test the switch

Request a page through the VIP again and again while you stop Nginx on the first server, then start it again. In our
test with this configuration the second server took over about 6 seconds after Nginx stopped, and about 4 seconds after
the whole server went down. The VIP returns to the first server when its Nginx answers again. Add `nopreempt` and set
`state BACKUP` on both servers to leave it where it is.

Open connections are lost when the VIP moves. Clients have to connect again.

## Certificates

An HTTP-01 challenge always arrives at the server that holds the VIP, which may not be the one that asked for the
certificate. Use a DNS-01 challenge, and synchronize the certificate to the other node.
