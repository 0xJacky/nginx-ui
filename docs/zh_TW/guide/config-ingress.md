# Ingress

- 版本：`>= v2.9.0`

這些設定用於 [Ingress API](./ingress)，外部控制器透過它發布反向代理入口。它們不在 **偏好設定** 頁面中，請在 `app.ini`
或環境變數中修改，然後重新啟動 Nginx UI。

```ini
[ingress]
AllowedBackends          = 127.0.0.1/32
AllowedBackends          = ::1/128
ReconcileIntervalMinutes = 5
```

## AllowedBackends

- 類型：`string`，可重複
- 預設值：`127.0.0.1/32`、`::1/128`
- 版本：`>= v2.9.0`
- 環境變數：`NGINX_UI_INGRESS_ALLOWED_BACKENDS`

Ingress 的 backend server 可以指向的網段（CIDR）或單一位址，這些位址上的任何連接埠都允許。如果 Ingress 中有 server
不在此清單內，API 會拒絕並回傳錯誤 `40005`。

Ingress 讓遠端控制器決定 Nginx 把請求送往哪裡。這個清單可以防止出錯或遭入侵的控制器把 Nginx 指向其他主機，因此請只加入
backend 所在的網段：

```ini
[ingress]
AllowedBackends = 127.0.0.1/32
AllowedBackends = 192.0.2.0/24
```

您填寫的項目會取代預設值。不寫這個鍵或留空時使用預設值。不是位址或網段的項目會被忽略，並記錄到日誌。

在環境變數中，以逗號分隔多個項目：

```bash
NGINX_UI_INGRESS_ALLOWED_BACKENDS=127.0.0.1/32,192.0.2.0/24
```

## ReconcileIntervalMinutes

- 類型：`int`
- 預設值：`5`
- 最小值：`1`
- 版本：`>= v2.9.0`
- 環境變數：`NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES`

Nginx UI 每隔多少分鐘將產生的檔案與 Ingress 比較一次。每次調和都會重寫被手動修改的檔案，更新憑證到期時間與 server
健康狀態，並恢復憑證簽發。無論間隔是多少，第一次調和都在 Nginx UI 啟動一分鐘後執行。小於 `1` 的值以預設值處理。
