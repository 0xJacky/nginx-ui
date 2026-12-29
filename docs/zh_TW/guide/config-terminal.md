# Terminal

## StartCmd

- 類型：`string`
- 預設值：Linux 和 macOS 為 `login`，Windows 為 `cmd.exe`
- 版本：`>= v2.0.0-beta.37`

此選項用於設定 Web [終端](./terminal)啟動的程式。請填寫一個執行檔的名稱或路徑，不支援附帶參數。

該程式以執行 Nginx UI 的使用者身分執行。此選項只能在 `app.ini` 中或透過環境變數 `NGINX_UI_TERMINAL_START_CMD` 修改，**偏好設定** > **終端** 只顯示目前的值。

::: warning 警告
預設的 `login` 會要求輸入系統帳戶的使用者名稱和密碼。`bash`、`zsh` 等 shell 不會詢問，因此 Nginx UI 的每個管理員都能直接取得一個擁有 Nginx UI 處理程序權限的 shell，通常是 `root`。
:::

```ini
[terminal]
StartCmd = bash
```

在 Windows 上，如果更習慣 PowerShell，可以將 `StartCmd` 設為 `powershell.exe`。OpenWrt 套件將其設為 `/bin/ash`。
