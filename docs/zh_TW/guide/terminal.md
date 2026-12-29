# 終端

Web 終端會在執行 Nginx UI 的伺服器上開啟一個 shell，用於完成網頁介面未涵蓋的操作。

::: warning 警告
該 shell 擁有 Nginx UI 處理程序的權限，通常是 `root`。請只在 HTTPS 下使用。透過 `localhost` 以外的 HTTP 位址存取時，頁面會顯示警告，因為您輸入的所有內容都可能在網路上被讀取。
:::

## 使用條件 {#requirements}

- 管理員帳戶。[唯讀使用者](./user-roles)看不到該選單，存取權杖也無法開啟終端。
- 如果您的帳戶綁定了第二因素，開啟工作階段前需要先驗證。
- Windows 系統需要 Windows 10 1809 或更高版本。
- Nginx UI 前面的反向代理必須轉發 WebSocket 連線，參見 [Nginx 代理範例](./nginx-proxy-example)。

## 開啟工作階段 {#open-a-session}

1. 開啟 **終端**。
2. 如果 Nginx UI 要求，請驗證第二因素。
3. 使用作業系統的使用者登入。這不是您的 Nginx UI 帳戶。

如需略過第 3 步，請設定其他[啟動命令](#change-the-shell)。

底部的狀態列顯示系統版本、運作時間、負載、CPU、記憶體和磁碟。

## 使用多個工作階段 {#work-with-several-sessions}

- 點擊加號圖示可開啟新分頁，每個分頁都是獨立的 shell。
- 點擊分頁的關閉圖示可結束對應的 shell。

離開頁面、重新整理頁面或連線中斷時，工作階段隨即結束，Nginx UI 會停止該 shell。耗時較長的任務請在 `tmux` 或 `screen` 等工具中執行，這樣關閉終端後任務仍會繼續。

## 在其他節點上操作 {#work-on-another-node}

先在節點切換器中選擇節點，再開啟 **終端**，shell 將在該節點上執行。第二因素在您登入的實例上驗證。

如果 Nginx UI 執行在容器中，shell 也執行在容器中，而不是宿主機上。

## 向助手提問 {#ask-the-assistant}

點擊 **顯示助手** 可在終端旁開啟[助手](./assistant)。它知道伺服器的作業系統、版本、核心和架構，但看不到終端的輸出，請把相關內容複製到聊天中。它不能執行命令。

## 更換 shell {#change-the-shell}

終端啟動的程式在 `app.ini` 中設定，網頁介面的 **偏好設定** > **終端** 只顯示目前的值。

1. 在 `app.ini` 中設定 `StartCmd`：

   ```ini
   [terminal]
   StartCmd = bash
   ```

2. 重新啟動 Nginx UI。

`StartCmd` 只接受不帶參數的程式。預設值和安全影響參見 [終端設定](./config-terminal)。

## 疑難排解 {#troubleshooting}

| 問題 | 原因與解決方法 |
|---|---|
| 立即出現 **此終端連接已斷開。請根據需要重新整理。** | shell 未能啟動或已經結束。請在 [Nginx UI 日誌](./troubleshooting#find-the-logs)中尋找 `start pty error`，並確認 `StartCmd` 中的程式存在 |
| 工作階段開啟後立即關閉 | 在 Linux 上，只有 Nginx UI 以 `root` 執行時 `login` 才能運作。請將 `StartCmd` 設為 `bash` 等 shell |
| 無法開啟工作階段，且自我檢查中的 **WebSocket** 一項為紅色 | 參見 [WebSocket 連線失敗](./troubleshooting#websocket-connections-fail) |
| 在 Windows 上找不到 `powershell.exe` 或其他程式 | 填寫完整路徑，或將其所在目錄加入 Nginx UI 的 `PATH` |

## 相關內容 {#related}

- [終端設定](./config-terminal)
- [AI 助手](./assistant)
- [使用者角色](./user-roles)
- [疑難排解](./troubleshooting)
