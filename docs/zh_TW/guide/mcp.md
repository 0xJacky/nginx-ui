# MCP 模組

## 簡介

MCP（Model Context Protocol）是 Nginx UI 提供的特殊介面，讓 AI 代理與 Nginx UI 互動。透過 MCP，AI 模型可以存取和管理 Nginx 設定檔、執行 Nginx 相關操作（如重新啟動、重新載入），以及取得 Nginx 的執行狀態。

## 功能概覽

MCP 模組分為以下五部分功能：

- [設定檔案管理](./mcp-config) - 管理 Nginx 設定檔的各種操作
- [Nginx 服務管理](./mcp-nginx) - 控制和監控 Nginx 服務狀態
- [憑證管理](./mcp-certificate) - 列出憑證並簽發新憑證
- [上游狀態](./mcp-upstream) - 查看哪些後端伺服器有回應
- [流量檢測](./mcp-inspect) - 分析請求、攻擊和用戶端，並封鎖用戶端

外掛可以加入更多工具，參見[外掛的 MCP 工具](/zh_TW/plugin/capabilities/mcp)。

## 介面

MCP 介面透過 `/mcp` 提供 Streamable HTTP 傳輸。將 OpenCode 等用戶端的連線位址設為此 URL，並透過 HTTP POST 傳送 JSON-RPC 請求。初始化會直接傳回 JSON-RPC 回應，無需先建立 SSE 連線。

對於使用工作階段的協定版本，初始化回應會包含 `Mcp-Session-Id` 回應標頭。後續請求都應攜帶此請求標頭，包括用於建立伺服器事件串流的 GET 請求。用戶端也可以透過 `MCP-Protocol-Version` 請求標頭識別 Streamable HTTP GET 請求。

舊式 HTTP+SSE 用戶端仍受支援：向 `/mcp` 傳送不帶上述兩個請求標頭的 GET 請求會建立舊式 SSE 串流，並透過事件告知用戶端使用 `/mcp_message?sessionId=...` 作為訊息端點。兩種傳輸方式使用相同的認證機制和工具權限範圍。

## 認證 {#authentication}

在 **偏好設定** > **存取權杖** 中建立服務權杖，並僅授予用戶端所需的最小 MCP 權限範圍：

- `mcp:read` 允許讀取資源和呼叫唯讀工具，已儲存的密鑰會被隱藏：`nginx_config_get` 拒絕讀取機密檔案（如私鑰和密碼檔案）和日誌檔案，`nginx_config_history` 會將這些檔案的歷史版本內容替換為 `__NGINX_UI_REDACTED__`。
- `mcp:write` 允許呼叫會修改狀態的工具，並包含 MCP 讀取權限，也可以透過 `nginx_config_get` 讀取機密檔案。只有管理員可以建立帶此權限範圍的權杖。外掛的工具也需要它。

透過 `Authorization` 請求標頭傳送權杖：

```http
Authorization: Bearer nui_pat_...
```

權杖僅顯示一次。請將其儲存在金鑰管理器中，並盡可能設定到期時間。URL 查詢參數中的認證資訊會被拒絕，以防止其透過日誌和瀏覽器歷史記錄洩漏。

權杖與建立它的使用者綁定。該使用者被停用或刪除後，其權杖會被撤銷；之後即使重新啟用或還原該帳戶，這些權杖也不會恢復，需要重新建立。管理員變為[唯讀使用者](./user-roles)時，其帶有寫入權限範圍的權杖會被撤銷。

Nginx UI 的 IP 白名單同樣適用於 MCP 介面。

### 位於反向代理之後 {#behind-a-reverse-proxy}

如果 Nginx 與 Nginx UI 執行在同一主機或同一容器中，並把請求轉送到 `127.0.0.1:9000`，MCP 介面只接受主機名稱 `localhost`，其他請求會回傳 `403` 和 `Forbidden: invalid Host header`。官方 Docker 映像檔的 80 連接埠也是如此。請在 `location /` 之前為 MCP 新增一個 location：

```nginx
location /mcp {
    proxy_pass http://127.0.0.1:9000;
    proxy_http_version 1.1;
    proxy_set_header Host localhost;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_read_timeout 1h;
}
```

在官方 Docker 映像檔中，該檔案是 `/etc/nginx/conf.d/nginx-ui.conf`。能直接連線到 Nginx UI `9000` 連接埠的用戶端不需要這項設定。

### 資源（Resource）

資源是 MCP 中可讀取的資訊。Nginx UI 目前不提供資源，請使用 `nginx_status` 工具讀取 Nginx 狀態。

### 工具（Tool）

工具是 MCP 提供的可執行操作，例如重新啟動 Nginx、修改設定檔等。

## 使用場景

MCP 主要用於以下場景：

1. AI 驅動的 Nginx 設定管理
2. 整合自動化維運工具
3. 第三方系統與 Nginx UI 的整合
4. 簽發憑證並追蹤其續期
5. 找出網站回傳 502 或 504 的原因
6. 調查攻擊並封鎖背後的用戶端
7. 提供機器可讀的 API，方便自動化指令碼使用
