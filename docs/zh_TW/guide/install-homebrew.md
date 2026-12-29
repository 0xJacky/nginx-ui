# 使用 Homebrew 安裝

此方法適用於 macOS，以及已經使用 Homebrew 的 Linux。

## 前提條件 {#prerequisites}

- **macOS**：macOS 11 Big Sur 或更高版本（Intel 或 Apple Silicon）
- **Linux**：x86_64 或 ARM64，並且需要 C 編譯器，否則 Homebrew 會拒絕安裝。在 Debian 和 Ubuntu 上請執行 `sudo apt install build-essential`
- [Homebrew](https://brew.sh/)
- Nginx，例如透過 `brew install nginx` 安裝

## 安裝 {#installation}

1. 安裝 Nginx UI。該命令還會新增 `0xjacky/tools` tap，並建立預設的 `app.ini`。

   ```bash
   brew install 0xjacky/tools/nginx-ui
   ```

2. 在 macOS 上，先[指定 Nginx 的位置](#set-the-restart-command-for-nginx)。

3. 啟動服務：

   ```bash
   brew services start nginx-ui
   ```

4. 讀取安裝密鑰，它在啟動後 10 分鐘內有效：

   ```bash
   cat $(brew --prefix)/etc/nginx-ui/.install_secret
   ```

5. 開啟 `http://localhost:9000` 並[完成安裝精靈](./getting-started#finish-the-install-wizard)。

如需查看已安裝的版本，請執行 `nginx-ui --version`。

## 服務管理 {#service-management}

| 操作 | 命令 |
|---|---|
| 立即啟動，並在每次登入時啟動 | `brew services start nginx-ui` |
| 僅本次啟動 | `brew services run nginx-ui` |
| 停止 | `brew services stop nginx-ui` |
| 重新啟動 | `brew services restart nginx-ui` |
| 查看狀態和日誌檔案 | `brew services info nginx-ui` |

## 手動執行 {#running-manually}

請先停止服務，然後使用相同的設定啟動 Nginx UI：

```bash
nginx-ui -config $(brew --prefix)/etc/nginx-ui/app.ini
```

不帶 `-config` 時，Nginx UI 會使用目前目錄下的 `app.ini`，不存在時會建立該檔案。

## 設定 {#configuration}

| 內容 | 路徑 |
|---|---|
| 設定檔案 | `$(brew --prefix)/etc/nginx-ui/app.ini` |
| 資料庫、安裝密鑰和外掛 | `$(brew --prefix)/etc/nginx-ui/` |
| 日誌 | `$(brew --prefix)/var/log/nginx-ui.log`, `$(brew --prefix)/var/log/nginx-ui.err.log` |

`brew --prefix` 在 Apple Silicon 上為 `/opt/homebrew`，在 Intel 上為 `/usr/local`，在 Linux 上為 `/home/linuxbrew/.linuxbrew`。

預設的 `app.ini` 內容如下：

```ini
[app]
PageSize = 10

[server]
Host = 0.0.0.0
Port = 9000
RunMode = release

[cert]
HTTPChallengePort = 9180

[terminal]
StartCmd = login
```

修改檔案後請重新啟動服務。所有選項參見[設定參考](./config-server)。

### 指定 Nginx 的位置 {#set-the-restart-command-for-nginx}

以 Homebrew 服務執行的程式看不到 Homebrew 目錄中的程式。如果不填寫完整路徑，Nginx UI 會找不到 Nginx，安裝精靈的系統檢查中會出現紅色項目。macOS 也沒有 Nginx UI 預設用來重新啟動 Nginx 的程式。請在 `app.ini` 中加入以下內容，然後重新啟動 Nginx UI：

```ini
[nginx]
SbinPath   = /opt/homebrew/bin/nginx
RestartCmd = /opt/homebrew/bin/brew services restart nginx
```

以上是 Apple 晶片的路徑。在其他系統上，請把 `/opt/homebrew` 替換為 `brew --prefix` 的輸出。

## 更新 {#updating}

```bash
brew update
brew upgrade nginx-ui
brew services restart nginx-ui
```

## 解除安裝 {#uninstallation}

```bash
brew services stop nginx-ui
brew uninstall nginx-ui
brew untap 0xjacky/tools   # 選用
```

設定和資料庫會保留在磁碟上。如需一併刪除，請移除以下目錄：

::: warning
此操作會永久刪除 Nginx UI 的設定、使用者和資料庫，Nginx 設定不受影響。請先備份需要的內容。
:::

```bash
rm -rf $(brew --prefix)/etc/nginx-ui $(brew --prefix)/var/nginx-ui
```

## 疑難排解 {#troubleshooting}

| 問題 | 解決方法 |
|---|---|
| 服務無法啟動 | 查看錯誤日誌，或[手動執行 Nginx UI](#running-manually) 查看報錯 |
| 連接埠 `9000` 或 `9180` 被佔用 | 用 `lsof -i :9000` 尋找佔用的程式，或修改 `app.ini` 中的 `Port` 或 `HTTPChallengePort` |
| 儲存或重新載入時提示 `Permission denied` | 服務以您的使用者身分執行，該使用者需要對 Nginx 設定目錄有寫入權限 |

其他問題參見[疑難排解](./troubleshooting)。

## 後續步驟 {#next-steps}

- [建立第一個網站](./first-site)
- [Nginx 代理範例](./nginx-proxy-example)
- [備份與還原](./backup-restore)
