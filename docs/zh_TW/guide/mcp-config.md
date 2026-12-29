# MCP 設定檔案管理

## 簡介

這些工具讓 AI 代理和自動化工具讀取、建立、修改和整理 Nginx 設定檔。

讀取需要 `mcp:read` 權限範圍，修改需要 `mcp:write`。參見[認證](./mcp#authentication)。

## 功能列表

| 工具 | 權限範圍 | 用途 |
|---|---|---|
| `nginx_config_base_path` | `mcp:read` | 取得 Nginx 設定目錄 |
| `nginx_config_list` | `mcp:read` | 列出目錄中的檔案和子目錄 |
| `nginx_config_get` | `mcp:read` | 讀取檔案 |
| `nginx_config_history` | `mcp:read` | 取得檔案的歷史版本 |
| `nginx_config_add` | `mcp:write` | 建立檔案 |
| `nginx_config_modify` | `mcp:write` | 修改檔案 |
| `nginx_config_rename` | `mcp:write` | 重新命名檔案或目錄 |
| `nginx_config_mkdir` | `mcp:write` | 建立目錄 |
| `nginx_config_enable` | `mcp:write` | 在 `sites-enabled` 中建立連結以啟用網站 |

除非工具的參數表另有說明，路徑都相對於 Nginx 設定目錄。任何工具都無法存取該目錄之外的檔案。

### 取得 Nginx 設定檔的根目錄路徑

`nginx_config_base_path` 沒有參數。

### 列出設定檔

`nginx_config_list`

| 參數 | 必填 | 說明 |
|---|---|---|
| `relative_path` | 否 | 要列出的目錄，預設為設定目錄。不能使用絕對路徑。 |
| `filter_by_name` | 否 | 只列出名稱包含此文字的項目。 |

### 取得設定檔內容

`nginx_config_get`

| 參數 | 必填 | 說明 |
|---|---|---|
| `relative_path` | 是 | 要讀取的檔案，相對路徑或絕對路徑皆可。 |

使用 `mcp:read` 時，拒絕讀取私鑰、密碼檔案等機密檔案以及日誌。

### 新增設定檔

`nginx_config_add`

| 參數 | 必填 | 說明 |
|---|---|---|
| `name` | 是 | 檔案名稱。 |
| `content` | 是 | 檔案內容。 |
| `base_dir` | 否 | 檔案所在的目錄。不存在時會自動建立。 |
| `overwrite` | 否 | `true` 表示取代既有檔案。否則檔案已存在時呼叫失敗。 |
| `sync_node_ids` | 否 | 要將檔案複製到的節點的 ID。 |

### 修改現有設定檔

`nginx_config_modify`

| 參數 | 必填 | 說明 |
|---|---|---|
| `relative_path` | 是 | 要修改的檔案，相對路徑或絕對路徑皆可。 |
| `content` | 是 | 完整的新內容。 |
| `sync_node_ids` | 否 | 要將檔案複製到的節點的 ID。此清單會取代已儲存的清單。 |
| `sync_overwrite` | 否 | `true` 表示節點上已有該檔案時將其取代。 |

::: warning 注意
修改已同步到節點的檔案時，每次都要傳入 `sync_node_ids`。目前的清單可以透過 `nginx_config_get` 取得。不傳入時會儲存空清單，
節點將不再收到該檔案。
:::

### 重新命名設定檔

`nginx_config_rename`

| 參數 | 必填 | 說明 |
|---|---|---|
| `orig_name` | 是 | 目前名稱。 |
| `new_name` | 是 | 新名稱。 |
| `base_path` | 否 | 它所在的目錄。 |
| `sync_node_ids` | 否 | 重新命名目錄時，需要同步重新命名的節點的 ID。檔案使用其已儲存的節點。 |

### 建立設定目錄

`nginx_config_mkdir`

| 參數 | 必填 | 說明 |
|---|---|---|
| `folder_name` | 是 | 新目錄的名稱。 |
| `base_path` | 否 | 在哪個目錄中建立。 |

### 歷史記錄

`nginx_config_history`

| 參數 | 必填 | 說明 |
|---|---|---|
| `filepath` | 是 | 檔案的絕對路徑。 |

傳回歷史版本，最新的在前。要還原某個版本，將它的內容傳給 `nginx_config_modify`。

### 啟用設定檔

`nginx_config_enable`

| 參數 | 必填 | 說明 |
|---|---|---|
| `name` | 是 | 要啟用的檔案的名稱。 |
| `base_dir` | 否 | 檔案所在的目錄，預設為 `sites-available`。 |
| `overwrite` | 否 | `true` 表示取代 `sites-enabled` 中既有的連結。 |

## 使用範例

### 取得根目錄路徑

```json
{
  "tool": "nginx_config_base_path",
  "parameters": {}
}
```

傳回結果範例：

```json
{
  "base_path": "/etc/nginx"
}
```

### 列出設定檔

```json
{
  "tool": "nginx_config_list",
  "parameters": {
    "relative_path": "conf.d"
  }
}
```

傳回一個陣列，每個檔案或目錄對應一項。其中有用的欄位如下：

```json
[
  {
    "name": "default.conf",
    "modified_at": "2026-12-01T08:00:00Z",
    "size": 1093,
    "is_dir": false
  }
]
```

### 取得設定檔內容

```json
{
  "tool": "nginx_config_get",
  "parameters": {
    "relative_path": "conf.d/default.conf"
  }
}
```

### 修改設定檔

```json
{
  "tool": "nginx_config_modify",
  "parameters": {
    "relative_path": "conf.d/default.conf",
    "content": "server {\n    listen 80;\n    server_name example.com;\n    location / {\n        root /usr/share/nginx/html;\n        index index.html;\n    }\n}"
  }
}
```

### 啟用設定檔

```json
{
  "tool": "nginx_config_enable",
  "parameters": {
    "name": "my-site.conf",
    "base_dir": "sites-available",
    "overwrite": false
  }
}
```

傳回結果範例：

```json
{
  "status": "success",
  "message": "Site enabled and Nginx reloaded successfully",
  "source": "/etc/nginx/sites-available/my-site.conf",
  "destination": "/etc/nginx/sites-enabled/my-site.conf"
}
```

## 注意事項

- `nginx_config_add`、`nginx_config_modify` 和 `nginx_config_enable` 會測試設定並重新載入 Nginx。Nginx 拒絕時會復原變更，呼叫失敗。
- `nginx_config_rename` 和 `nginx_config_mkdir` 既不測試也不重新載入。
- `nginx_config_modify` 會將先前的內容儲存到歷史記錄。帶 `overwrite` 的 `nginx_config_add` 不會。
- 不能修改由 [Ingress](./ingress) 產生的檔案。
- 拒絕向 Nginx 載入程式碼的指令，如 `load_module`、`js_*` 和 `perl*`。
