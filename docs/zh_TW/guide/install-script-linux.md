# 安裝指令碼

此指令碼在 Linux 上將 Nginx UI 安裝為服務，並管理同一台機器上的 Nginx。其他系統請在[即刻開始](./getting-started#installation)中選擇其他安裝方式。

請以 `root` 身分執行指令碼。OpenWrt 沒有內建 `bash`，請先執行 `apk add bash curl`。它支援 systemd、OpenRC、OpenWrt 和 init.d，以及使用 `apt`、`dnf`、`yum`、`zypper`、`pacman`、`opkg` 或 `apk` 的系統。

## 安裝或升級 {#install-or-upgrade}

### `install.sh install`

安裝或更新 Nginx UI。

### 用法 {#usage}

```shell
install.sh install [OPTIONS]
```

### 選項 {#options}

| 選項                    |                                                                                       |
|-----------------------|---------------------------------------------------------------------------------------|
| `-l, --local <file>`  | 從本機檔案安裝 Nginx UI (`string`)                                                           |
| `-p, --proxy <url>`   | 透過代理伺服器下載 (`string`)<br/>例如：`-p http://127.0.0.1:8118` 或 `-p socks5://127.0.0.1:1080` |
| `-r, --reverse-proxy` | 透過反向代理伺服器下載 (`string`)<br/>例如：`-r https://cloud.nginxui.com/`                               |
| `-c, --channel <channel>` | 指定版本通道 (`string`)<br/>可用通道：`stable`（預設）、`prerelease`、`dev` |

#### 版本通道 {#version-channels}

| 通道         | 說明                                                      |
|------------|-----------------------------------------------------------|
| `stable`   | 最新穩定版本（預設） - 建議用於正式環境                                |
| `prerelease` | 最新預發布版本 - 包含正在測試的新功能，將在穩定版本發布前進行驗證                |
| `dev`      | 來自 dev 分支的最新開發構建 - 包含最新功能但可能不穩定                   |

### 快速使用 {#quick-usage}

::: code-group

```shell [穩定版（預設）]
# 安裝最新穩定版本
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

```shell [預發布版]
# 安裝最新預發布版本
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --channel prerelease
```

```shell [開發版]
# 安裝最新開發構建
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --channel dev
```

:::

### 檔案位置 {#files}

| 內容 | 路徑 | OpenWrt 上的路徑 |
|---|---|---|
| 執行檔 | `/usr/local/bin/nginx-ui` | `/usr/bin/nginx-ui` |
| `app.ini`、資料庫、安裝密鑰和外掛 | `/usr/local/etc/nginx-ui/` | `/etc/nginx-ui/` |

更新時會保留既有的 `app.ini` 和資料庫。

您可以透過環境變數 `DATA_PATH` 指定其他目錄。服務檔案使用預設路徑啟動 Nginx UI，因此還需要修改服務檔案中的路徑。

### 安裝之後 {#after-the-installation}

1. 複製指令碼結束時列印的安裝密鑰。如果錯過了，可以從檔案中讀取。密鑰在啟動後 10 分鐘內有效：

   ```shell
   cat /usr/local/etc/nginx-ui/.install_secret
   ```

2. 開啟 `http://<your_server_ip>:9000` 並[完成安裝精靈](./getting-started#finish-the-install-wizard)。

如果連接埠 `9000` 或用於 HTTP-01 憑證的連接埠 `9180` 已被佔用，請修改 `app.ini` 中 `[server]` 區段的 `Port` 或 `[cert]` 區段的 `HTTPChallengePort`，然後重新啟動服務。所有選項參見[設定參考](./config-server)。

在 Debian 和 Ubuntu 上，如果 Nginx 由 systemd 管理，還請將 [`RestartCmd`](./config-nginx#restartcmd) 設為 `nginx -t && systemctl restart nginx`。

## 解除安裝 {#remove}

### `install.sh remove`

解除安裝 Nginx UI。

### 用法 {#usage-1}

```shell
install.sh remove [OPTIONS]
```

### 選項 {#options-1}

| 選項        |                                       |
|-----------|---------------------------------------|
| `--purge` | 刪除所有 Nginx UI 檔案，包括日誌、設定等 (`boolean`) |

### 快速使用 {#quick-usage-1}

::: code-group

```shell [移除]
# 解除安裝 Nginx UI 但保留設定和資料庫檔案
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ remove
```

```shell [清除]
# 解除安裝並刪除所有 Nginx UI 檔案，包括設定和資料庫檔案
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ remove --purge
```

:::

## 幫助 {#help}

### `install.sh help`

顯示可用選項。

### 用法 {#usage-2}

```shell
install.sh help
```

### 快速使用 {#quick-usage-2}

```shell
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ help
```

## 控制服務 {#control-service}

透過此指令碼，Nginx UI 將作為服務安裝。安裝指令碼會檢測您系統的服務管理器並設置相應的服務控制機制。

### Systemd

如果您的系統使用 systemd，請使用以下 `systemctl` 指令控制：

::: code-group

```shell [啟動]
systemctl start nginx-ui
```

```shell [停止]
systemctl stop nginx-ui
```

```shell [重啟]
systemctl restart nginx-ui
```

```shell [顯示狀態]
systemctl status nginx-ui
```

```shell [開機啟動]
systemctl enable nginx-ui
```

:::

### OpenRC

如果您的系統使用 OpenRC，請使用以下 `rc-service` 指令控制：

::: code-group

```shell [啟動]
rc-service nginx-ui start
```

```shell [停止]
rc-service nginx-ui stop
```

```shell [重啟]
rc-service nginx-ui restart
```

```shell [顯示狀態]
rc-service nginx-ui status
```

```shell [開機啟動]
rc-update add nginx-ui default
```

:::

### OpenWrt

如果您的系統使用 OpenWrt init 指令碼，請使用以下 `/etc/init.d` 指令控制：

::: code-group

```shell [啟動]
/etc/init.d/nginx-ui start
```

```shell [停止]
/etc/init.d/nginx-ui stop
```

```shell [重啟]
/etc/init.d/nginx-ui restart
```

```shell [顯示狀態]
/etc/init.d/nginx-ui status
```

```shell [開機啟動]
/etc/init.d/nginx-ui enable
```

```shell [停用開機啟動]
/etc/init.d/nginx-ui disable
```

:::

### Init.d

如果您的系統使用傳統的 init.d 指令碼，請使用以下指令控制：

::: code-group

```shell [啟動]
/etc/init.d/nginx-ui start
```

```shell [停止]
/etc/init.d/nginx-ui stop
```

```shell [重啟]
/etc/init.d/nginx-ui restart
```

```shell [顯示狀態]
/etc/init.d/nginx-ui status
```

:::
