# 疑難排解

請先執行[自我檢查](#self-check)，它能發現最常見的問題，並可以修復其中一部分。如果全部為綠色，請查看與您的問題對應的章節。

## 自我檢查 {#self-check}

開啟 **系統** > **自我檢查**。開啟網頁介面時 Nginx UI 也會自動執行檢查，如果有項目失敗，會在頂部顯示紅色橫幅。

- 綠色：該項正常。
- 黃色：Nginx UI 可以使用，但建議查看該項。
- 紅色：某項功能無法運作。在安裝精靈中，紅色項目會阻止安裝。

Nginx UI 能夠修復的項目旁會顯示 **嘗試修復**。該操作需要管理員權限，如果您綁定了第二因素，還需要驗證。修復 `nginx.conf` 之前，會在同一目錄儲存一份副本 `nginx.conf.bak.<數字>`。手動修復後，請點擊 **重新檢查**。

### 目錄與 nginx.conf {#directories-and-nginx-conf}

| 項目 | 含義 | 修復方法 |
|---|---|---|
| **站點目錄存在** | Nginx 設定目錄中缺少 `sites-available` 或 `sites-enabled` | **嘗試修復** 會建立它們 |
| **Nginx.conf 包含 sites-enabled 目錄** | `nginx.conf` 的 `http` 區塊沒有引用 `sites-enabled/*`，網站不會生效 | **嘗試修復** 會加入該行 |
| **conf.d 目錄存在** | Nginx 設定目錄中缺少 `conf.d` | **嘗試修復** 會建立它 |
| **Nginx.conf 包含 conf.d 目錄** | `nginx.conf` 的 `http` 區塊沒有引用 `conf.d` | **嘗試修復** 會加入該行 |
| **Streams 目錄存在** | 缺少 `streams-available` 或 `streams-enabled`。僅在 Nginx 帶有 stream 模組時檢查 | **嘗試修復** 會建立它們 |
| **Nginx.conf 包含 streams-enabled 目錄** | `nginx.conf` 的 `stream` 區塊沒有引用 `streams-enabled/*`。僅在帶有 stream 模組時檢查 | **嘗試修復** 會加入該行 |

如果某項提示 **解析 nginx.conf 失敗**，說明 `nginx.conf` 有語法錯誤。請先在伺服器上執行 `nginx -t` 並改正。

### Nginx 路徑 {#nginx-paths}

這些路徑由 Nginx UI 向 Nginx 查詢得到。如果 Nginx 未安裝、不在 `$PATH` 中，或使用了其他路徑，檢查就會失敗。請在 `app.ini` 中設定最後一欄的選項，然後重新啟動 Nginx UI。

| 項目 | 含義 | 選項 |
|---|---|---|
| **Nginx 配置目錄存在** | 找不到設定目錄 | [`ConfigDir`](./config-nginx#configdir) |
| **Nginx 設定入口檔案存在** | 找不到設定 | [`ConfigDir`](./config-nginx#configdir)、[`ConfigPath`](./config-nginx#configpath) |
| **Nginx PID 路徑存在** | 無法得知 PID 檔案的路徑，因此 Nginx UI 無法判斷 Nginx 是否在執行 | [`PIDPath`](./config-nginx#pidpath) |
| **Nginx Sbin 路徑存在** | 找不到 Nginx 執行檔 | [`SbinPath`](./config-nginx#sbinpath) |
| **Nginx 訪問日誌路徑存在** | 存取日誌不存在，例如已被關閉 | [`AccessLogPath`](./config-nginx#accesslogpath) |
| **Nginx 錯誤日誌路徑存在** | 錯誤日誌不存在 | [`ErrorLogPath`](./config-nginx#errorlogpath) |

### Docker

| 項目 | 含義 | 修復方法 |
|---|---|---|
| **Docker 套接字存在** | 官方映像檔沒有掛載 `/var/run/docker.sock` | 掛載該 Socket；如果不需要在網頁介面中升級，也不控制其他容器，請設定 `NGINX_UI_IGNORE_DOCKER_SOCKET=true` |
| **綑綁的 nginx-ui.conf 包含 WebSocket 反向代理修正** | `conf.d/nginx-ui.conf` 來自舊版本，在另一層代理之後 WebSocket 連線會失敗 | **嘗試修復**，或參見 [Docker WebSocket 修復](./docker-websocket-fix) |
| **外部 Nginx 設定目錄已共用。** | Nginx 執行在另一個容器或宿主機上，看不到 Nginx UI 寫入的檔案 | 將同一目錄以相同路徑掛載到兩側，並確保 Nginx UI 可寫。參見 [容器控制](./config-nginx#container-control) |

### 瀏覽器 {#browser}

以下項目取決於您在瀏覽器中使用的位址。

| 項目 | 含義 | 修復方法 |
|---|---|---|
| **WebSocket** | 瀏覽器無法建立 WebSocket 連線 | 參見 [WebSocket 連線失敗](#websocket-connections-fail) |
| **HTTPS 協議**（黃色） | 您在 `localhost` 以外的位址上使用 HTTP。密碼在網路上沒有保護，通行金鑰和剪貼簿功能也無法使用 | [為 Nginx UI 設定 HTTPS](./nginx-proxy-example) |

## 安裝精靈被鎖定 {#the-install-wizard-is-locked}

| 提示 | 解決方法 |
|---|---|
| **系統啟動 10 分鐘後不允許安裝，請重新啟動 Nginx UI。** | 安裝必須在 10 分鐘內完成。請重新啟動 Nginx UI，例如執行 `systemctl restart nginx-ui` 或 `docker restart <容器>`，然後讀取新的密鑰 |
| **安裝密鑰已過期** | 同上，重新啟動後會產生新的密鑰 |
| **安裝密鑰無效** | 每次啟動都會產生新的密鑰，舊密鑰隨即失效。請重新讀取[目前的密鑰](./getting-started#getting-the-install-secret) |
| **請在繼續安裝前解決所有問題** | 系統檢查中有紅色項目，參見[自我檢查](#self-check) |

## 無法登入 {#i-cannot-sign-in}

| 現象 | 原因與解決方法 |
|---|---|
| **密碼錯誤** | 使用者名稱或密碼有誤。管理員可以在 **管理使用者** 中設定新密碼。對於初始帳戶，請使用 [reset-password 命令](./reset-password) |
| **使用者被禁止** | 帳戶已被停用，管理員可以重新啟用。對於初始帳戶，`reset-password` 也會重新啟用它 |
| `Max attempts` | 您的位址失敗次數過多，預設為 10 分鐘內 10 次。請等待該時間結束，或請管理員在 **偏好設定** > **身份驗證** > **被禁止的 IP** 中移除該位址 |
| **此帳戶只能透過單一登入來登入** | 請使用登入頁上身分提供者的按鈕 |
| 驗證器應用程式的驗證碼被拒絕 | 請檢查伺服器和手機的時鐘。裝置無法使用時，請使用復原代碼。兩者都遺失時，參見[重設遺失的憑證](./mfa#resetting-lost-credentials) |
| 所有請求都回傳 `403` | 您的位址不在 [`IPWhiteList`](./config-auth#ipwhitelist) 中。來自 `127.0.0.1` 的請求始終允許，因此可以透過 SSH 通道連線並修改該清單 |

如果所有人同時被禁止登入，說明 Nginx UI 看到的訪客位址都是反向代理的位址。請將代理加入 [`TrustedProxies`](./config-auth#trustedproxies)。

## WebSocket 連線失敗 {#websocket-connections-fail}

終端、即時日誌和儀錶板的即時資料都需要 WebSocket 連線。如果頁面可以開啟，但內容為空或連線中斷，請依序檢查：

1. 反向代理轉發了 `Upgrade` 和 `Connection` 請求標頭，並使用 HTTP/1.1。請與 [Nginx 代理範例](./nginx-proxy-example)對照。
2. 反向代理透過 `Host`、`X-Forwarded-Host` 和 `X-Forwarded-Proto` 轉發了公開存取位址。如果該位址與瀏覽器中的位址不同，例如 `https` 變成了 `http`，或缺少連接埠，Nginx UI 會拒絕連線。
3. 如果官方 Docker 映像檔位於另一層代理之後，請套用 [Docker WebSocket 修復](./docker-websocket-fix)。
4. 如果代理無法轉發公開存取位址，請將其加入 [`WebSocketTrustedOrigins`](./config-http#websockettrustedorigins)。
5. 伺服器前面的 CDN 或防火牆允許 WebSocket 連線。

如需判斷問題是否出在代理上，請直接透過 Nginx UI 的連接埠開啟它，並在那裡執行自我檢查。

## Nginx 無法測試、重新載入或重新啟動 {#nginx-does-not-test-reload-or-restart}

Nginx UI 會顯示 Nginx 的輸出，其中帶有 `[emerg]` 的一行會指出出錯的檔案和行號。在伺服器上執行 `nginx -t` 可以得到相同的輸出。

| 輸出 | 原因與解決方法 |
|---|---|
| `[emerg] ... in /etc/nginx/...:12` | 該檔案的這一行有錯誤，請在編輯器中改正 |
| `bind() to 0.0.0.0:80 failed (98: Address already in use)` | 連接埠被其他程式佔用，可用 `ss -ltnp` 尋找。如果它只佔用某一個位址上的連接埠，請設定[監聽位址](./config-nginx#listen-address) |
| `cannot load certificate` | 檔案不存在或無法讀取，請檢查網站的憑證 |
| `host not found in upstream` | Nginx 無法解析代理目標的名稱，請檢查名稱和伺服器的 DNS，或使用上游群組[在執行時解析](./upstreams#servers-with-a-domain-name) |
| `Permission denied` | Nginx UI 的執行權限不足。安裝指令碼會讓它以 `root` 執行 |
| 找不到 `start-stop-daemon` | [`RestartCmd`](./config-nginx#restartcmd) 呼叫了系統中沒有的程式。如果 Nginx 由 systemd 管理，請刪除此選項，或將其設為 `systemctl restart nginx`。如果 Nginx 在其他容器中執行，請設定在該容器中可用的命令 |
| 在此系統上找不到重新啟動 Nginx 的預設方式 | 系統中沒有 `start-stop-daemon`，且 Nginx UI 找不到執行此 Nginx 的 systemd 單元。請檢查 [`PIDPath`](./config-nginx#pidpath) 和 [`SbinPath`](./config-nginx#sbinpath)，或設定 [`RestartCmd`](./config-nginx#restartcmd)。如果 Nginx 是手動啟動的，請將其停止，再執行 `systemctl start nginx` |
| Nginx 正在執行，但 **Nginx 控制元件** 顯示 **已停止** | PID 檔案不正確，請設定 [`PIDPath`](./config-nginx#pidpath) |
| 在 Nginx UI 中重新啟動後，`systemctl status nginx` 顯示 Nginx 已停止 | 請將 `RestartCmd` 設為 `systemctl restart nginx` |

對已停止的 Nginx 執行重新載入會將其啟動。如果重新載入後新的監聽位址沒有生效，請重新啟動 Nginx。

## 網站沒有回應 {#a-site-does-not-respond}

1. 網站在 **管理網站** 中的狀態為 **已啟用**。
2. 自我檢查中的 **Nginx.conf 包含 sites-enabled 目錄** 為綠色。
3. 網域指向這台伺服器，並且防火牆允許 80 和 443 連接埠。使用 Docker 時，這兩個連接埠都已對映。
4. 在 Nginx 錯誤日誌中查看該請求是否有報錯，參見[日誌](./logs)。

## 查看日誌 {#find-the-logs}

Nginx UI 將日誌輸出到主控台，由服務管理器儲存。

| 安裝方式 | 命令 |
|---|---|
| Linux 安裝指令碼（systemd） | `journalctl -u nginx-ui -n 200` |
| Docker | `docker logs --tail 200 <容器>` |
| Kubernetes | `kubectl logs -n nginx-ui deployment/nginx-ui` |
| Homebrew | `tail -n 200 $(brew --prefix)/var/log/nginx-ui.log $(brew --prefix)/var/log/nginx-ui.err.log` |
| OpenWrt | `logread -e nginx-ui` |
| Windows 和執行檔 | 執行 Nginx UI 的視窗 |

遇到意外錯誤時，網頁介面只顯示 `Server Error`，詳細資訊在日誌中。如需更多輸出，請將 [`RunMode`](./config-server#runmode) 設為 `debug` 並重新啟動 Nginx UI。該模式會記錄所有資料庫查詢，排查結束後請改回原值。

Nginx 自身的日誌是單獨的檔案，參見[日誌](./logs)。

## 回報問題 {#report-a-problem}

請先搜尋[既有的 issue](https://github.com/0xJacky/nginx-ui/issues)。如果是新問題，請提交 issue 並附上：

- **系統** > **關於** 中的 Nginx UI 版本，以及 `nginx -V` 的輸出
- 作業系統、架構和安裝方式
- 瀏覽器
- 重現步驟、預期結果和實際結果
- 自我檢查中的紅色項目
- 問題發生時的日誌

::: warning 警告
issue 是公開的。請刪除密碼、權杖、`app.ini` 中的密鑰、私鑰，以及您不想公開的網域和位址。安全問題請按照[安全政策](https://github.com/0xJacky/nginx-ui/security/policy)回報，不要提交 issue。
:::

## 相關內容 {#related}

- [即刻開始](./getting-started)
- [Nginx 設定](./config-nginx)
- [Nginx 代理範例](./nginx-proxy-example)
- [重設密碼](./reset-password)
