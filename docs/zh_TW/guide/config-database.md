# Database

## Name

- 類型：`string`
- 預設值：`database`
- 版本：`>= v2.0.0-beta.37`

此選項用於設定 Nginx UI 的 SQLite 資料庫名稱，不含副檔名。資料庫檔案與 `app.ini` 位於同一目錄，預設為 `database.db`。

修改名稱後，Nginx UI 會以一個新的空資料庫啟動。如需保留資料，請先停止 Nginx UI 並重新命名資料庫檔案。
