# 持久化 Docker 部署的 WebSocket 修復

::: tip 適用範圍
使用官方 Docker 映像檔，`/etc/nginx` 儲存在由舊版本 Nginx UI 建立的磁碟區上，並且容器前面還有另一層反向代理（宿主機 Nginx、Cloudflare、Traefik 等）終止 TLS。
:::

## 症狀 {#symptoms}

終端、即時日誌等 WebSocket 連線失敗，但網頁介面的其他部分正常。

原因是容器內的 Nginx 把 `X-Forwarded-Proto` 取代為自己的 `$scheme`（`http`）。Nginx UI 用 `https://` 的來源與 `http://` 的位址比較，因此拒絕連線。

## 自動修復（建議） {#automatic-fix-recommended}

1. 開啟 **系統** > **自我檢查**。
2. 找到 **綑綁的 nginx-ui.conf 包含 WebSocket 反向代理修正**。
3. 點擊 **嘗試修復**。Nginx UI 會把原檔案儲存為同目錄下的 `nginx-ui.conf.bak.<時間>`，修改檔案，測試設定並重新載入 Nginx。

::: warning 修復失敗時
Nginx UI 會從備份還原原檔案，錯誤訊息中包含備份的路徑。請使用下面的手動修復。
:::

更新容器時，未修改過的舊版本檔案會被自動取代，因此自我檢查只會發現您修改過的檔案。

## 手動修復 {#manual-fix}

編輯容器中的 `/etc/nginx/conf.d/nginx-ui.conf`：

::: code-group

```nginx [conf.d/nginx-ui.conf 頂部新增]
map $http_x_forwarded_proto $forwarded_proto {
    default $http_x_forwarded_proto;
    ''      $scheme;
}
map $http_x_forwarded_host $forwarded_host {
    default $http_x_forwarded_host;
    ''      $http_host;
}
```

```diff [location / 內部替換]
-        proxy_set_header   X-Forwarded-Proto    $scheme;
-        proxy_set_header   X-Forwarded-Host     $http_host;
+        proxy_set_header   X-Forwarded-Proto    $forwarded_proto;
+        proxy_set_header   X-Forwarded-Host     $forwarded_host;
```

:::

如果 `location /` 區塊中沒有 `X-Forwarded-Host` 這一行，請直接加入新的一行。

然後測試並重新載入 Nginx：

```bash
docker exec <container> nginx -t
docker exec <container> nginx -s reload
```

## 停用自動升級 {#opt-out}

::: info
在容器上設定 `NGINX_UI_PRESERVE_BUNDLED_CONF=true` 可以關閉啟動時的自動取代。自我檢查中的修復功能仍然可用。
:::

如果您刪除了 `/etc/nginx/conf.d/nginx-ui.conf`，它不會再被建立。只有 `/etc/nginx` 為空時，容器才會複製內建的檔案。

如果完全不需要 Nginx UI 執行內建的 Nginx，請設定 `NGINX_UI_DISABLE_BUNDLED_NGINX=true`。此時容器不會初始化 `/etc/nginx`，內建 Nginx 保持閒置，自我檢查也不再包含此檢查項。
