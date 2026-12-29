# 使用 Keepalived 實現高可用性

兩台 Nginx 伺服器可以共用一個虛擬 IP 位址（VIP）。當 Nginx 或整台主伺服器出現故障時，[Keepalived](https://www.keepalived.org/) 會把 VIP 移到第二台伺服器，用戶端繼續使用同一個位址。

Nginx UI 和 Keepalived 各有分工：Nginx UI 讓兩台伺服器的設定保持一致，Keepalived 決定由哪一台回應請求。Nginx UI 不管理 `keepalived.conf`，因為其中一旦出錯，您用來管理的位址也會中斷。

```mermaid
flowchart TB
  accTitle: Keepalived 切換位址，Nginx UI 複製設定
  accDescr: 用戶端使用虛擬位址 192.0.2.100。它平時指向伺服器 1，故障後指向伺服器 2。兩台伺服器上的 Keepalived 透過 VRRP 通訊。伺服器 1 上的 Nginx UI 把設定傳送到伺服器 2。
  C["用戶端"] --> V["VIP 192.0.2.100"]
  V -->|"平時"| N1
  V -.->|"故障後"| N2
  subgraph A["伺服器 1 192.0.2.11"]
    N1["Nginx + Keepalived"]
    U1["Nginx UI"]:::ui
  end
  subgraph B["伺服器 2 192.0.2.12"]
    N2["Nginx + Keepalived"]
    U2["Nginx UI"]:::ui
  end
  N1 <-->|"VRRP"| N2
  U1 -->|"設定"| U2
```

## 開始之前 {#before-you-start}

- 在兩台伺服器上安裝 Nginx UI，並把它們連接為節點，參閱[使用叢集節點管理多主機 Nginx](./manage-multi-host-nginx-with-cluster)。對於需要由另一台伺服器接管的每個網站、Upstream 群組和憑證，都把另一台伺服器選為同步節點。
- 兩台伺服器的位址必須在同一網段，VIP 必須是該網段中未使用的位址。大多數雲端服務商不允許這樣做，請改用它們的浮動 IP 或負載平衡。
- 在防火牆中放行兩台伺服器之間的 VRRP（IP 協定號 112）。

範例中，兩台伺服器為 `192.0.2.11` 和 `192.0.2.12`，VIP 為 `192.0.2.100`，網路介面為 `eth0`。

## 檢查指令碼 {#check-script}

安裝 Keepalived 和 curl，然後在兩台伺服器上建立 `/etc/keepalived/check-nginx.sh`，所有者為 root，並用 `chmod 755` 設為可執行：

```sh
#!/bin/sh
# 任何 HTTP 回應都算正常，包括 404：這說明 Nginx 能接受連線。
exec curl -s -o /dev/null --max-time 1 http://127.0.0.1/
```

這裡要檢查的是 Nginx，而不是 Nginx UI。Nginx UI 停止或更新時網站仍然正常，不需要因此移動 VIP。

## Keepalived 設定 {#keepalived-configuration}

第一台伺服器上的 `/etc/keepalived/keepalived.conf`：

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

在第二台伺服器上修改四個值：

| 設定 | 第一台伺服器 | 第二台伺服器 |
| --- | --- | --- |
| `state` | `MASTER` | `BACKUP` |
| `priority` | `110` | `100` |
| `unicast_src_ip` | `192.0.2.11` | `192.0.2.12` |
| `unicast_peer` | `192.0.2.12` | `192.0.2.11` |

`weight` 的絕對值必須大於兩個優先順序之差，這樣 Nginx 不正常的伺服器才會低於另一台。同一網路中的其他 VRRP 組不能使用相同的 `virtual_router_id`。

用 `keepalived -t` 測試檔案，然後在兩台伺服器上啟動服務。

## 測試切換 {#test-the-switch}

透過 VIP 不斷請求一個頁面，同時停止第一台伺服器上的 Nginx，然後再啟動它。在我們使用此設定的測試中，Nginx 停止後約 6 秒、整台伺服器關閉後約 4 秒，第二台伺服器完成接管。第一台伺服器的 Nginx 恢復回應後，VIP 會移回第一台。如果希望 VIP 留在原處，請新增 `nopreempt`，並在兩台伺服器上都設定 `state BACKUP`。

VIP 移動時，已建立的連線會中斷，用戶端需要重新連線。

## 憑證 {#certificates}

HTTP-01 驗證總是到達持有 VIP 的伺服器，而它不一定是申請憑證的那一台。請使用 DNS-01 驗證，並把憑證同步到另一個節點。
