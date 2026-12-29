# 在 OpenWrt 上安裝

Nginx UI 在 `https://cloud.nginxui.com/openwrt/25.12/` 為 OpenWrt 25.12 提供 APK v3 套件庫。套件使用官方 OpenWrt SDK 建構，索引由本專案的金鑰簽章。該套件未提交到 OpenWrt 官方套件庫。

## 系統需求 {#requirements}

- OpenWrt 25.12 或更高版本，使用 `apk` 套件管理員
- 受支援的套件架構
- 已安裝 Nginx
- 至少 256 MiB 可寫儲存空間

使用 DNS-01 驗證的憑證需要官方 DNS-01 外掛。存在此類憑證時，Nginx UI 會將外掛安裝到 `/etc/nginx-ui/plugins`，請為其額外預留約 60 MB 空間。參見 [Plugin](./config-plugin#dns-01-plugin)。

套件庫支援以下架構：

- `x86_64`
- `aarch64_generic`
- `aarch64_cortex-a53`
- `arm_cortex-a15_neon-vfpv4`
- `arm_cortex-a7_neon-vfpv4`
- `riscv64_generic`

安裝前請確認裝置的架構：

```shell
. /etc/openwrt_release; echo "$DISTRIB_ARCH"
```

套件庫不提供 ARMv5、ARMv6 和 MIPS 套件。

## 新增套件庫並安裝 {#add-the-repository-and-install}

以 `root` 身分執行以下命令：

```shell
mkdir -p /etc/apk/keys /etc/apk/repositories.d
wget -O /etc/apk/keys/nginx-ui.pem \
  https://cloud.nginxui.com/openwrt/public-key.pem
arch="$(. /etc/openwrt_release; echo "$DISTRIB_ARCH")"
repository="https://cloud.nginxui.com/openwrt/25.12/${arch}/packages.adb"
grep -qxF "$repository" /etc/apk/repositories.d/customfeeds.list 2>/dev/null || \
  echo "$repository" >> /etc/apk/repositories.d/customfeeds.list
apk update
apk add nginx-ui
```

套件會安裝以下檔案：

- `/usr/bin/nginx-ui`
- `/etc/nginx-ui/app.ini`
- `/etc/init.d/nginx-ui`
- `/lib/upgrade/keep.d/nginx-ui`

Nginx UI 監聽連接埠 `9000`，Web 終端啟動 `/bin/ash`。系統升級（sysupgrade）後，Nginx UI 的設定和 procd 服務註冊資訊會保留。程式本身不會保留，請在升級後重新安裝套件。

## 準備 Nginx {#prepare-nginx}

OpenWrt 的 Nginx 套件根據 UCI 產生設定，沒有 `/etc/nginx/nginx.conf`。Nginx UI 需要這個檔案，以及存取日誌和錯誤日誌，否則安裝精靈的系統檢查會一直顯示紅色項目。

1. 如果尚未安裝 Nginx，請執行 `apk add nginx-ssl`。
2. 如果 `uhttpd` 在 `80` 和 `443` 連接埠上提供 LuCI，Nginx 將無法啟動。請把 LuCI 移到其他連接埠，這裡使用 `8081` 和 `8443`：

   ```shell
   uci -q delete uhttpd.main.listen_http
   uci -q delete uhttpd.main.listen_https
   uci add_list uhttpd.main.listen_http='0.0.0.0:8081'
   uci add_list uhttpd.main.listen_http='[::]:8081'
   uci add_list uhttpd.main.listen_https='0.0.0.0:8443'
   uci add_list uhttpd.main.listen_https='[::]:8443'
   uci commit uhttpd
   /etc/init.d/uhttpd restart
   /etc/init.d/nginx restart
   ```

3. 把產生的設定轉換為一般的 `nginx.conf`，並開啟日誌：

   ```shell
   /etc/init.d/nginx start
   cp /var/lib/nginx/uci.conf /etc/nginx/nginx.conf
   sed -i -e '1i error_log /var/log/nginx/error.log;' \
     -e 's#access_log off;#access_log /var/log/nginx/access.log;#' /etc/nginx/nginx.conf
   uci set nginx.global.uci_enable=false
   uci commit nginx
   /etc/init.d/nginx restart
   ```

4. 在 `/etc/nginx-ui/app.ini` 中加入重新啟動命令，因為預設命令不適用於 BusyBox：

   ```ini
   [nginx]
   RestartCmd = /etc/init.d/nginx restart
   ```

5. 執行 `/etc/init.d/nginx-ui restart`。
6. 在安裝精靈的系統檢查中，對 `sites-available` 和 `sites-enabled` 相關的項目點選 **嘗試修復**。

::: warning 注意
完成第 3 步後，修改 `/etc/config/nginx` 不再生效。如需還原，請刪除 `/etc/nginx/nginx.conf`，把 `nginx.global.uci_enable` 設為 `true`，提交後重新啟動 Nginx。
:::

## 服務管理 {#service-management}

```shell
/etc/init.d/nginx-ui status
/etc/init.d/nginx-ui restart
logread -e nginx-ui
```

請在首次啟動後 10 分鐘內讀取安裝密鑰：

```shell
cat /etc/nginx-ui/.install_secret
```

## 升級 {#upgrade}

```shell
apk update
apk upgrade nginx-ui
```

APK 會透過套件庫的簽章索引校驗套件。

## 相關內容 {#related}

- [完成安裝精靈](./getting-started#finish-the-install-wizard)
- [升級 Nginx UI](./upgrade)
