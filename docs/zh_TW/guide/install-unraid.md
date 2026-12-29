# 在 Unraid 上安裝

官方 Community Applications 範本位於 [`nginxui/unraid`](https://github.com/nginxui/unraid) 儲存庫，共有兩個。該儲存庫通過 Unraid 的 **Validate** 和 **Scan** 提交檢查後，即可在 Community Applications 中搜尋到這些範本。

## 獨立範本 {#standalone-template}

如果需要 Nginx UI 執行並管理內建的 Nginx，請選擇 **Nginx UI**。預設的宿主機路徑如下：

| 宿主機路徑 | 容器路徑 |
| --- | --- |
| `/mnt/user/appdata/nginx-ui` | `/etc/nginx-ui` |
| `/mnt/user/appdata/nginx-ui/nginx` | `/etc/nginx` |
| `/mnt/user/appdata/nginx-ui/www` | `/var/www` |

安裝後開啟 `http://<unraid-address>:8080`。使用預設對映時，安裝密鑰儲存在 `/mnt/user/appdata/nginx-ui/.install_secret`。請在容器啟動後 10 分鐘內完成安裝。已安裝的外掛（包括內建的 DNS-01 外掛）儲存在 `/mnt/user/appdata/nginx-ui/plugins`。

容器映像檔的更新由 Unraid 管理，因此該範本不掛載 Docker Socket，並關閉了 Nginx UI 依賴它的自我更新功能。

## SWAG 控制器範本 {#swag-controller-template}

如果 Nginx 由既有的 LinuxServer SWAG 容器執行，請選擇 **Nginx UI (SWAG)**。該範本會停用內建 Nginx，並在連接埠 `9000` 上提供 Nginx UI。

安裝前：

1. 將 **SWAG container name** 設為 Docker 容器的準確名稱，預設為 `swag`。
2. 將 **SWAG appdata** 設為與 SWAG 容器相同的宿主機路徑，預設為 `/mnt/user/appdata/swag`。
3. 兩個容器中的共用目標路徑都必須保持為 `/config`。Nginx UI 寫入 `/config/nginx`，讀取 `/config/log/nginx`，這些路徑必須與 SWAG 中一致。

SWAG 範本會掛載 `/var/run/docker.sock`，以便 Nginx UI 測試、重新載入和重新啟動另一個容器中的 Nginx。能夠存取 Docker Socket 等同於擁有宿主機的 root 權限。請限制對 Nginx UI 的存取，保持兩步驟驗證開啟，切勿將連接埠 `9000` 直接暴露到網際網路。

## PUID 與 PGID {#puid-and-pgid}

Nginx UI 官方映像檔不是 LinuxServer 映像檔，不使用 `PUID` 和 `PGID`，因此官方範本沒有提供這兩個變數。加入它們不會改變容器使用者，也無法修復 SWAG 的 Nginx 設定問題。

## 相關內容 {#related}

- [完成安裝精靈](./getting-started#finish-the-install-wizard)
- [容器控制](./config-nginx#container-control)
