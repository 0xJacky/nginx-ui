# 保護網站

Nginx UI 不內建 Web 應用程式防火牆（WAF）。它提供下面幾層防護，外掛可以增加更多。

| 目標 | 方法 |
| --- | --- |
| 允許或禁止已知位址 | 存取控制清單 |
| 限制請求過多的用戶端 | **請求限流（Rate Limiting）** 範本 |
| 封鎖攻擊網站的位址 | Fail2ban Guard 或 CrowdSec Blocklist 外掛 |
| 攔截公開名單中的惡意位址 | IP List Feeds 外掛 |
| 檢查請求內容中的攻擊（WAF） | CrowdSec 自己的 Nginx 或 OpenResty 元件 |

外掛在**外掛 > 外掛市集**中安裝。

::: warning 注意
以上方法都無法抵禦大規模 DDoS 攻擊。能佔滿頻寬的流量必須在到達伺服器之前攔下，由您的服務商或 CDN 處理。
:::

## 限流

在基本模式編輯器中開啟網站，選擇 **Rate Limiting** 範本並新增。它依用戶端位址設定：

- **每秒請求數**，以及突發時可以額外使用的請求數。一個會載入 60 個檔案的頁面，大約需要 60 的突發值。
- **同時連線數**。留空則不限制。

超出限制的請求會收到 `429 Too Many Requests`，並記錄在錯誤日誌中。建議先設得寬鬆一些，觀察日誌後再收緊。

如果只想限制登入頁，把 `limit_req` 這一行從 server 移到登入頁所在的 location。

## 位於代理或 CDN 之後

這裡的所有規則都依據用戶端位址。位於代理或 CDN 之後時，Nginx 看到的是代理的位址，限流會影響所有人，
允許或禁止的位址也永遠比對不上。請告訴 Nginx 可以相信哪些代理：

```nginx
set_real_ip_from 10.0.0.0/8;       # 您的代理的位址
real_ip_header   X-Forwarded-For;
real_ip_recursive on;
```

只填寫您自己控制或信任的代理，否則任何人都可以用請求標頭偽造位址。

## Web 應用程式防火牆

CrowdSec 提供在 Nginx 內部檢查請求的元件，可以顯示驗證碼，也包含 WAF。它們需要 Nginx 的 Lua 模組或 OpenResty，
在 Nginx UI 之外安裝：

- [Nginx](https://docs.crowdsec.net/u/bouncers/nginx/)
- [OpenResty](https://docs.crowdsec.net/u/bouncers/openresty/)

Nginx UI 官方 Docker 映像中的 Nginx 不帶 Lua 模組。使用了這類元件後，就不再需要 CrowdSec Blocklist 外掛。
