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
apk --print-arch
```

套件庫不提供 ARMv5、ARMv6 和 MIPS 套件。

## 新增套件庫並安裝 {#add-the-repository-and-install}

以 `root` 身分執行以下命令：

```shell
install -d -m 0755 /etc/apk/keys /etc/apk/repositories.d
wget -O /etc/apk/keys/nginx-ui.pem \
  https://cloud.nginxui.com/openwrt/public-key.pem
arch="$(apk --print-arch)"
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

Nginx UI 監聽連接埠 `9000`，Web 終端啟動 `/bin/ash`。系統升級（sysupgrade）後，Nginx UI 的設定和 procd 服務註冊資訊會保留。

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
