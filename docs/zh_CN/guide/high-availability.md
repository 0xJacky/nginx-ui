# 使用 Keepalived 实现高可用

两台 Nginx 服务器可以共用一个虚拟 IP 地址（VIP）。当 Nginx 或整台主服务器出现故障时，[Keepalived](https://www.keepalived.org/) 会把 VIP 移到第二台服务器，客户端继续使用同一个地址。

Nginx UI 和 Keepalived 各有分工：Nginx UI 让两台服务器的配置保持一致，Keepalived 决定由哪一台响应请求。Nginx UI 不管理 `keepalived.conf`，因为其中一旦出错，您用来管理的地址也会断开。

```mermaid
flowchart TB
  accTitle: Keepalived 切换地址，Nginx UI 复制配置
  accDescr: 客户端使用虚拟地址 192.0.2.100。它平时指向服务器 1，故障后指向服务器 2。两台服务器上的 Keepalived 通过 VRRP 通信。服务器 1 上的 Nginx UI 把配置发送到服务器 2。
  C["客户端"] --> V["VIP 192.0.2.100"]
  V -->|"平时"| N1
  V -.->|"故障后"| N2
  subgraph A["服务器 1 192.0.2.11"]
    N1["Nginx + Keepalived"]
    U1["Nginx UI"]:::ui
  end
  subgraph B["服务器 2 192.0.2.12"]
    N2["Nginx + Keepalived"]
    U2["Nginx UI"]:::ui
  end
  N1 <-->|"VRRP"| N2
  U1 -->|"配置"| U2
```

## 开始之前 {#before-you-start}

- 在两台服务器上安装 Nginx UI，并把它们连接为节点，参阅[使用集群节点管理多主机 Nginx](./manage-multi-host-nginx-with-cluster)。对于需要由另一台服务器接管的每个站点、Upstream 分组和证书，都把另一台服务器选为同步节点。
- 两台服务器的地址必须在同一网段，VIP 必须是该网段中未使用的地址。大多数云服务商不允许这样做，请改用它们的浮动 IP 或负载均衡。
- 在防火墙中放行两台服务器之间的 VRRP（IP 协议号 112）。

示例中，两台服务器为 `192.0.2.11` 和 `192.0.2.12`，VIP 为 `192.0.2.100`，网络接口为 `eth0`。

## 检查脚本 {#check-script}

安装 Keepalived 和 curl，然后在两台服务器上创建 `/etc/keepalived/check-nginx.sh`，所有者为 root，并用 `chmod 755` 设为可执行：

```sh
#!/bin/sh
# 任何 HTTP 响应都算正常，包括 404：这说明 Nginx 能接受连接。
exec curl -s -o /dev/null --max-time 1 http://127.0.0.1/
```

这里要检查的是 Nginx，而不是 Nginx UI。Nginx UI 停止或更新时站点仍然正常，不需要因此移动 VIP。

## Keepalived 配置 {#keepalived-configuration}

第一台服务器上的 `/etc/keepalived/keepalived.conf`：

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

在第二台服务器上修改四个值：

| 设置 | 第一台服务器 | 第二台服务器 |
| --- | --- | --- |
| `state` | `MASTER` | `BACKUP` |
| `priority` | `110` | `100` |
| `unicast_src_ip` | `192.0.2.11` | `192.0.2.12` |
| `unicast_peer` | `192.0.2.12` | `192.0.2.11` |

`weight` 的绝对值必须大于两个优先级之差，这样 Nginx 不正常的服务器才会低于另一台。同一网络中的其他 VRRP 组不能使用相同的 `virtual_router_id`。

用 `keepalived -t` 测试文件，然后在两台服务器上启动服务。

## 测试切换 {#test-the-switch}

通过 VIP 不断请求一个页面，同时停止第一台服务器上的 Nginx，然后再启动它。在我们使用此配置的测试中，Nginx 停止后约 6 秒、整台服务器关闭后约 4 秒，第二台服务器完成接管。第一台服务器的 Nginx 恢复响应后，VIP 会移回第一台。如果希望 VIP 留在原处，请添加 `nopreempt`，并在两台服务器上都设置 `state BACKUP`。

VIP 移动时，已建立的连接会断开，客户端需要重新连接。

## 证书 {#certificates}

HTTP-01 验证总是到达持有 VIP 的服务器，而它不一定是申请证书的那一台。请使用 DNS-01 验证，并把证书同步到另一个节点。
