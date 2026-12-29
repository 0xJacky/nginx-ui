# 即刻開始

本頁帶您從零開始，直到首次登入：

1. [選擇安裝方式](#installation)並安裝 Nginx UI。
2. [取得安裝密鑰](#getting-the-install-secret)。
3. 在啟動後 10 分鐘內[完成安裝精靈](#finish-the-install-wizard)。
4. 首次登入時[設定兩步驟驗證](#two-factor-authentication-on-the-first-sign-in)。
5. [建立第一個網站](./first-site)。

## 嘗試一下 {#try-it-now}

無需安裝，您可以直接在[演示網站](https://demo.nginxui.com)中試用 Nginx UI。

- 使用者名稱：`admin`
- 密碼：`admin`

## 使用前注意 {#before-use}

如果使用 Docker 映像檔，請略過本節，映像檔已經按此方式設定好。

Nginx UI 遵循 Debian 的目錄結構：網站儲存在 Nginx 設定目錄下的 `sites-available` 中，啟用的網站會連結到 `sites-enabled`。如果您的 `nginx.conf` 沒有引用這些目錄（在 Debian 和 Ubuntu 以外的系統上很常見），請在 `http` 區塊中加入：

```nginx
http {
    # ...
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
```

安裝精靈也會檢查這一項，並可以為您加入。

## 安裝 {#installation}

| 您的系統 | 安裝方式 |
|---|---|
| Linux，管理主機上的 Nginx | [安裝指令碼](./install-script-linux) |
| Docker，使用容器內的 Nginx | [Docker 映像檔](#install-with-docker) |
| 已安裝 Homebrew 的 macOS 或 Linux | [Homebrew](./install-homebrew) |
| Windows | [Winget](./install-winget) |
| Kubernetes | [Helm Chart](./install-kubernetes) |
| OpenWrt 25.12 或更高版本 | [APK 套件庫](./install-openwrt) |
| Unraid | [Community Applications 範本](./install-unraid) |
| 其他情況 | [下載發行版](https://github.com/0xJacky/nginx-ui/releases/latest)並[直接執行執行檔](#run-executable-directly)，或[自行建構](./build) |

除 Docker 映像檔外，您需要先安裝好 Nginx。

## 使用 Homebrew 安裝 {#install-with-homebrew}

```bash
brew install 0xjacky/tools/nginx-ui
brew services start nginx-ui
```

Nginx UI 監聽連接埠 `9000`。檔案路徑、更新和解除安裝方法參見 [使用 Homebrew 安裝](./install-homebrew)。

## 使用 Docker {#install-with-docker}

映像檔 [uozi/nginx-ui](https://hub.docker.com/r/uozi/nginx-ui) 基於 Nginx 官方映像檔建構，包含 Nginx 和 Nginx UI，可以取代宿主機上的 Nginx。

::: tip 提示
如需管理宿主機上的 Nginx，請使用[安裝指令碼](./install-script-linux)，或參照[在 Docker 中管理宿主機 Nginx](./manage-host-nginx-from-docker) 讓容器連線到宿主機。
:::

```mermaid
flowchart LR
  accTitle: 官方映像檔的內部結構
  accDescr: 瀏覽器存取宿主機的 8080 和 8443 連接埠，它們對應到容器中 Nginx 的 80 和 443 連接埠。Nginx 把請求轉送到 9000 連接埠的 Nginx UI，同時也提供您自己的網站。
  B["瀏覽器"] -->|"宿主機連接埠<br/>8080, 8443"| N
  subgraph C["容器"]
    N["Nginx<br/>:80, :443"] --> U["Nginx UI<br/>:9000"]:::ui
    N --> S["您的網站"]
  end
```

### Docker 部署範例 {#docker-deploy-example}

```bash
docker run -dit \
  --name=nginx-ui \
  --restart=always \
  -e TZ=Etc/UTC \
  -v /srv/nginx:/etc/nginx \
  -v /srv/nginx-ui:/etc/nginx-ui \
  -v /var/www:/var/www \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -p 8080:80 -p 8443:443 \
  uozi/nginx-ui:latest
```

開啟 `http://<your_server_ip>:8080`。容器內的 Nginx 監聽 `80` 和 `443` 連接埠，並把 `80` 連接埠的請求轉發給 Nginx UI。如需讓它在標準連接埠上提供網站服務，請改為對映 `80:80` 和 `443:443`。

| 掛載 | 用途 |
|---|---|
| `/etc/nginx` | Nginx 設定。首次啟動時該目錄必須為空，容器才能寫入初始設定 |
| `/etc/nginx-ui` | `app.ini`、資料庫、安裝密鑰和外掛。請務必儲存在磁碟區上 |
| `/var/www` | 網站的靜態檔案 |
| `/var/run/docker.sock` | 用於升級 Nginx UI 自身的容器，以及控制另一個容器中的 Nginx |

::: warning 警告
能夠存取 Docker Socket 等同於擁有宿主機的 root 權限。如果不需要這些功能，請去掉該掛載並加入 `-e NGINX_UI_IGNORE_DOCKER_SOCKET=true`。沒有此變數時，缺少 Socket 會導致系統檢查失敗，安裝精靈無法繼續。
:::

映像檔內建了官方 DNS-01 外掛，首次啟動時會自動安裝。

## 透過執行檔案執行 {#run-executable-directly}

手動執行執行檔僅適用於測試。長期使用時，請將其設定為服務，或使用[安裝指令碼](./install-script-linux)。

### 設定 {#config}

```shell
printf '[server]\nPort = 9000\n' > app.ini
```

::: tip 提示
沒有 `app.ini` 時 Nginx UI 也能啟動，此時它監聽連接埠 `9000` 並建立該檔案。
:::

### 執行 {#run}

::: code-group

```shell [終端]
./nginx-ui -config app.ini
```

```shell [背景]
nohup ./nginx-ui -config app.ini -pidfile nginx-ui.pid &
```

:::

### 停止 {#stop}

::: code-group

```shell [終端]
^C   # Ctrl+C
```

```shell [背景]
kill -TERM "$(cat nginx-ui.pid)"
```

:::

## 取得安裝密鑰 {#getting-the-install-secret}

安裝精靈會要求輸入一次性密鑰，以確保只有能存取伺服器的人才能完成安裝。安裝完成之前，Nginx UI 每次啟動都會產生新的密鑰，並儲存在 `app.ini` 同目錄下的 `.install_secret` 中。

| 安裝方式 | 查看位置 |
|---|---|
| Linux 安裝指令碼 | 指令碼結束時會列印。之後可查看 `/usr/local/etc/nginx-ui/.install_secret`，如果設定了 `DATA_PATH`，則為 `$DATA_PATH/.install_secret` |
| Homebrew | `$(brew --prefix)/etc/nginx-ui/.install_secret` |
| Docker | `docker exec <容器名稱> cat /etc/nginx-ui/.install_secret`，或掛載到 `/etc/nginx-ui` 的目錄 |
| Winget 和執行檔 | Nginx UI 所用 `app.ini` 所在的目錄 |

Nginx UI 也會把密鑰寫入日誌，例如可以用 `docker logs <容器名稱>` 查看。

密鑰在啟動後 10 分鐘內有效。逾時後安裝精靈會被鎖定，重新啟動 Nginx UI 即可取得新的密鑰。

## 完成安裝精靈 {#finish-the-install-wizard}

1. 在瀏覽器中開啟 `http://<your_server_ip>:<port>`。連接埠為 `9000`，使用 Docker 時為您對映的連接埠。
2. 輸入 **安裝密鑰**，點擊 **驗證密鑰**。
3. 查看 **系統檢查**。對於紅色的項目，點擊旁邊的 **嘗試修復**。如果沒有該按鈕，請參閱[疑難排解](./troubleshooting#self-check)。黃色的項目不影響安裝。
4. 點擊 **下一步**。
5. 在 **新安裝** 中填寫電子郵件、使用者名稱和密碼。電子郵件用於在憑證頒發機構註冊。如需將既有實例遷移到這台伺服器，請改用 **從備份中恢復**。
6. 點擊 **安裝**，隨後會開啟登入頁。

## 首次登入時的兩步驟驗證 {#two-factor-authentication-on-the-first-sign-in}

安裝精靈預設開啟 **要求所有使用者啟用 MFA**。首次登入時，請綁定驗證器應用程式，並把復原代碼儲存在 Nginx UI 以外的地方。

如需略過，可以在精靈中關閉該開關，或在首次啟動前設定 `NGINX_UI_AUTH_MFA_REQUIRED=false`。參見 [MFA 政策與復原](./mfa#new-installations)。

## 後續步驟 {#next-steps}

- [建立第一個網站](./first-site)並設定憑證。
- [為 Nginx UI 設定 HTTPS](./nginx-proxy-example)，並限制可以存取它的人。
- [備份](./backup-restore)設定。
- [新增使用者](./users)或[連接更多伺服器](./nodes-and-namespaces)。
