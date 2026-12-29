# 使用 Winget 安裝

此方法適用於 Windows，使用 Windows 套件管理員安裝。

## 前提條件 {#prerequisites}

- Windows 10 1709 或更高版本。Web 終端需要 1809 或更高版本
- [Windows Package Manager (winget)](https://learn.microsoft.com/windows/package-manager/winget/)
- [Windows 版 Nginx](https://nginx.org/en/docs/windows.html)

如果沒有 winget，請從 [Microsoft Store](https://www.microsoft.com/store/productId/9NBLGGH4NNS1) 或[發佈頁](https://github.com/microsoft/winget-cli/releases)安裝。

## 安裝 {#installation}

請在 PowerShell 中執行以下命令。

1. 安裝 Nginx UI，然後開啟新的 PowerShell 視窗，以便找到 `nginx-ui` 命令：

   ```powershell
   winget install 0xJacky.nginx-ui
   ```

2. 為設定和資料庫建立目錄：

   ```powershell
   New-Item -ItemType Directory -Force -Path "$env:LOCALAPPDATA\nginx-ui"
   ```

3. 啟動 Nginx UI，它會在該目錄中建立 `app.ini`：

   ```powershell
   nginx-ui -config "$env:LOCALAPPDATA\nginx-ui\app.ini"
   ```

4. 在另一個視窗中讀取安裝密鑰，它在啟動後 10 分鐘內有效：

   ```powershell
   Get-Content "$env:LOCALAPPDATA\nginx-ui\.install_secret"
   ```

5. 開啟 `http://localhost:9000` 並[完成安裝精靈](./getting-started#finish-the-install-wizard)。

如需查看已安裝的版本，請執行 `nginx-ui --version`。

## 設定 {#configuration}

按照本頁的命令操作時，檔案儲存在以下位置：

| 內容 | 路徑 |
|---|---|
| 設定檔案 | `%LOCALAPPDATA%\nginx-ui\app.ini` |
| 資料庫、安裝密鑰和外掛 | `%LOCALAPPDATA%\nginx-ui\` |

::: warning
請始終使用 `-config` 啟動 Nginx UI。不帶該參數時，它會使用目前目錄下的 `app.ini`；如果檔案不存在，則會作為全新安裝啟動。
:::

如果 `nginx.exe` 不在 `PATH` 中，請在 `app.ini` 中填寫其位置並重新啟動 Nginx UI：

```ini
[nginx]
SbinPath  = C:\nginx\nginx.exe
ConfigDir = C:\nginx\conf
```

如需在網頁介面中重新啟動 Nginx，還需要設定 [`RestartCmd`](./config-nginx#restartcmd)。所有選項參見[設定參考](./config-server)。

## 自動啟動 Nginx UI {#start-nginx-ui-automatically}

Nginx UI 本身不支援作為 Windows 服務執行，用 `sc.exe` 建立的服務無法啟動。請改用排定的工作，在您登入 Windows 時啟動 Nginx UI。請先停止正在執行的 Nginx UI，然後以系統管理員身分執行：

```powershell
$dir      = "$env:LOCALAPPDATA\nginx-ui"
$action   = New-ScheduledTaskAction -Execute (Get-Command nginx-ui).Source -Argument "-config `"$dir\app.ini`"" -WorkingDirectory $dir
$trigger  = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName "Nginx UI" -Action $action -Trigger $trigger -Settings $settings
Start-ScheduledTask -TaskName "Nginx UI"
```

使用以下命令管理該工作：

| 操作 | 命令 |
|---|---|
| 啟動 | `Start-ScheduledTask -TaskName "Nginx UI"` |
| 停止 | `Stop-ScheduledTask -TaskName "Nginx UI"` |
| 查看狀態 | `Get-ScheduledTask -TaskName "Nginx UI"` |

## Windows 防火牆 {#windows-firewall}

如需從其他裝置存取 Nginx UI，請開放連接埠。以系統管理員身分執行：

```powershell
New-NetFirewallRule -DisplayName "Nginx UI" -Direction Inbound -Protocol TCP -LocalPort 9000 -Action Allow
```

## 更新 {#updating}

更新前請先停止 Nginx UI：

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
winget upgrade 0xJacky.nginx-ui
Start-ScheduledTask -TaskName "Nginx UI"
```

新版本發佈後，可能需要一段時間才會出現在 winget 中。

## 解除安裝 {#uninstallation}

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
Unregister-ScheduledTask -TaskName "Nginx UI"
winget uninstall 0xJacky.nginx-ui
```

設定和資料庫會保留在磁碟上。如需一併刪除：

::: warning
此操作會永久刪除 Nginx UI 的設定、使用者和資料庫。請先備份需要的內容。
:::

```powershell
Remove-Item -Recurse -Force "$env:LOCALAPPDATA\nginx-ui"
```

## 疑難排解 {#troubleshooting}

| 問題 | 解決方法 |
|---|---|
| Nginx UI 無法啟動 | 停止排定的工作，按照[安裝](#installation)的第 3 步在 PowerShell 視窗中啟動 Nginx UI，視窗中會顯示日誌 |
| 連接埠 `9000` 被佔用 | 用 `netstat -ano \| findstr :9000` 尋找佔用的程式，或修改 `app.ini` 中 `[server]` 區段的 `Port` |
| 再次出現安裝精靈 | Nginx UI 啟動時沒有使用 `-config`，或使用了其他檔案，參見[設定](#configuration) |
| 儲存或重新載入時提示存取被拒 | 您的 Windows 使用者需要對 Nginx 目錄有寫入權限 |

其他問題參見[疑難排解](./troubleshooting)。

## 後續步驟 {#next-steps}

- [建立第一個網站](./first-site)
- [Nginx 代理範例](./nginx-proxy-example)
- [備份與還原](./backup-restore)
