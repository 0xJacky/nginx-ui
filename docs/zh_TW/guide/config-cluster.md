# 叢集

自 v2.0.0-beta.23 起，您可以在設定檔的 `cluster` 區段中定義叢集的節點。要在 Web 介面中新增節點，請參閱[節點與命名空間](./nodes-and-namespaces#add-a-node)。

## Node
- 類型：`string`，可重複
- 結構：`Scheme://Host(:Port)?name=節點名稱&node_secret=節點金鑰&enabled=(true/false)`
- 範例：`http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true`

`name` 和 `node_secret` 為必填，缺少任一項的項目會被略過。沒有 `enabled=true` 時，節點會被新增，但處於停用狀態。

請填寫節點的最終位址。只有當節點把請求重新導向到同一主機、同一路徑的 `https` 位址（連接埠不限）時，Nginx UI 才會跟隨；寫入請求還要求狀態碼為 `307` 或 `308`。同步網站、Stream、設定檔或憑證時遇到其他重新導向會失敗，並傳送通知。

要設定多個節點，請重複該鍵：
```ini
[cluster]
Node = http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true
Node = http://10.0.0.2:9000?name=node2&node_secret=my-node-secret&enabled=false
Node = http://10.0.0.3?name=node3&node_secret=my-node-secret&enabled=true
```

Nginx UI 會在啟動時建立這些節點。如果不想重新啟動就重新讀取檔案，請在 **節點** 頁面點選 **從設定載入**。

為了避免與資料庫中已有的節點衝突，Nginx UI 會比較位址，即 `?` 之前的部分。位址不存在時建立節點；已存在時不做任何變更，即使名稱、金鑰或 `enabled` 不同也是如此。請在 **節點** 頁面編輯這樣的節點。

如果您從設定檔中刪除了某個節點，Nginx UI 不會刪除資料庫中的記錄。
