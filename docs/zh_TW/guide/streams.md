# Stream

Stream 用於轉送 TCP 或 UDP 連線，例如轉送到資料庫、郵件伺服器或 DNS 伺服器。Nginx 直接傳遞流量，不解析 HTTP。網站和 HTTP API 請使用[網站](./sites)。

修改 Stream 需要管理員權限，[唯讀使用者](./user-roles)可以檢視列表和編輯器。

## 準備工作 {#before-you-begin}

- Nginx 需要包含 stream 模組。
- `nginx.conf` 中需要有引用 `streams-enabled` 的 `stream` 區塊：

  ```nginx
  stream {
      include /etc/nginx/streams-enabled/*;
  }
  ```

  **系統** > **自我檢查** 會檢查這一項，**嘗試修復** 可以自動加入。
- 連接埠必須未被占用，並在防火牆中放行。如果 Nginx 執行在容器中，還需要發布該連接埠。

## 新增 Stream {#add-a-stream}

1. 開啟 **管理 Stream**，點選 **新增**。
2. 輸入名稱，例如 `postgres.conf`，然後點選 **確定**。新的 Stream 處於停用狀態，只有一個空的伺服器。
3. 點選該 Stream 的 **編輯**。
4. 在 **Server** 中點選 **在下方新增指令**，新增 `listen` 和連接埠，例如 `5432`。
5. 新增 `proxy_pass` 和目標，例如 `192.0.2.10:5432`。
6. 點選 **儲存**。
7. 在右側的 **基本** 分頁中開啟 **已啟用** 並確認。

Nginx UI 會測試設定並重新載入 Nginx。如果測試失敗，Stream 保持停用，並顯示錯誤。

結果如下：

```nginx
server {
    listen 5432;
    proxy_pass 192.0.2.10:5432;
}
```

對於 UDP，請在 `listen` 中加上 `udp`：

```nginx
server {
    listen 53 udp;
    proxy_pass 192.0.2.53:53;
}
```

## 在多台伺服器之間分配連線 {#balance-connections-across-servers}

```mermaid
flowchart LR
  accTitle: 帶有備用伺服器的 Stream
  accDescr: 用戶端連線到 Nginx 的 TCP 5432 連接埠，Nginx 把連線轉送到 192.0.2.10:5432。192.0.2.11 是備用伺服器，只在前者無法使用時使用。
  C["用戶端"] -->|"TCP :5432"| N["Nginx"]
  subgraph G["upstream postgres"]
    A["192.0.2.10:5432"]
    B["192.0.2.11:5432"]
  end
  N --> A
  N -.->|"備用"| B
```

1. 在 **基本模式** 下開啟 Stream，展開 **Upstream**。
2. 點選 **添加上游**，輸入名稱，例如 `postgres`。
3. 為每個目標新增一條 `server` 指令。
4. 在 server 分頁中，把 `proxy_pass` 設為上游的名稱。
5. 點選 **儲存**。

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

`server` 旁邊的開關可以讓它暫時退出上游，而不必刪除。共用的 [Upstream 群組](./upstreams)僅適用於網站。

## 編輯 Stream {#edit-a-stream}

編輯器右上角的開關用於切換 **基本模式**（表單）和 **進階模式**（以文字編輯整個檔案）。切換回 **基本模式** 之前請先儲存，因為切換時會重新讀取已儲存的檔案。

儲存已啟用的 Stream 時，Nginx UI 會寫入檔案，測試整個 Nginx 設定並重新載入 Nginx。如果測試或重新載入失敗，會恢復原來的檔案。已停用的 Stream 只寫入檔案，啟用時才測試。

::: warning 注意
儲存失敗後，錯誤提示旁邊可能同時出現 **儲存成功**。請以錯誤提示為準：修改沒有儲存。在 **進階模式** 下，編輯器還會重新讀取已儲存的檔案，您的修改會遺失，因此改動較大時請在儲存前先複製文字。
:::

部分指令需要額外確認，參見[受限指令](./configs#restricted-directives)。

## 限制可以連線的位址 {#limit-who-can-connect}

在 server 分頁的 **存取控制** 中選擇[存取清單](./access-lists)。要為多個 Stream 設定，請在列表中選取它們，然後點選 **存取**。密碼保護是 HTTP 功能，不適用於 Stream。

## 停用、複製、重新命名或刪除 Stream {#disable-duplicate-rename-or-delete-a-stream}

| 操作 | 位置 | 作用 |
| --- | --- | --- |
| 停用 | **狀態** 欄中的開關，或編輯器的 **基本** 分頁 | 從 `streams-enabled` 中移除並重新載入 Nginx |
| **複製** | 列表 | 以新名稱複製檔案。副本處於停用狀態，啟用前請修改連接埠 |
| **重新命名** | 編輯器的 **基本** 分頁 | 重新命名檔案，並保留歷史記錄。即使隨後的設定測試失敗，新名稱也會保留 |
| **刪除** | 列表 | 刪除檔案。請先停用 Stream，否則 Nginx UI 會拒絕 |

Stream 沒有維護模式。

## 恢復較早的版本 {#restore-an-earlier-version}

1. 將編輯器切換到 **進階模式**。
2. 點選 **歷史**，選擇一個版本並點選 **與目前設定比較**。
3. 點選 **恢復此版本**。
4. 點選 **儲存**。

## 將 Stream 部署到其他節點 {#deploy-a-stream-to-other-nodes}

在 **基本** 分頁中選擇 **命名空間**，或者在 **同步** 下選擇節點，也可以兩者都選，然後儲存。之後的修改會在這些節點上重複執行，Stream 使用的存取清單、片段和憑證會一併傳送。參見[同步到其他節點的網站和 Stream](./manage-multi-host-nginx-with-cluster#sites-and-streams-synced-to-other-nodes)。

Stream 可以改到另一個命名空間，但加入命名空間後無法再改回不屬於任何命名空間。

## 疑難排解 {#troubleshooting}

| 問題 | 原因和解決方法 |
| --- | --- |
| 啟用失敗，提示 `unknown directive "stream"` | Nginx 沒有 stream 模組。請安裝發行版提供的模組套件，或在 `nginx.conf` 中載入動態模組。 |
| Stream 已啟用但沒有回應 | `nginx.conf` 沒有引用 `streams-enabled`。請開啟 **系統** > **自我檢查**。 |
| 同上，且 Nginx 錯誤日誌中出現 `Address already in use` | 連接埠被其他程式占用，設定測試無法發現這種情況。請停止該程式，或者換一個連接埠。 |

## 相關內容 {#related}

- [網站](./sites)
- [設定檔](./configs)
- [存取清單](./access-lists)
- [節點和命名空間](./nodes-and-namespaces)
