# 在 OpenWrt 上安装

Nginx UI 在 `https://cloud.nginxui.com/openwrt/25.12/` 为 OpenWrt 25.12 提供 APK v3 软件源。软件包使用官方 OpenWrt SDK 构建，索引由本项目的密钥签名。该软件包未提交到 OpenWrt 官方软件源。

## 系统要求 {#requirements}

- OpenWrt 25.12 或更高版本，使用 `apk` 包管理器
- 受支持的软件包架构
- 已安装 Nginx
- 至少 256 MiB 可写存储空间

使用 DNS-01 验证的证书需要官方 DNS-01 插件。存在此类证书时，Nginx UI 会将插件安装到 `/etc/nginx-ui/plugins`，请为其额外预留约 60 MB 空间。参见 [Plugin](./config-plugin#dns-01-plugin)。

软件源支持以下架构：

- `x86_64`
- `aarch64_generic`
- `aarch64_cortex-a53`
- `arm_cortex-a15_neon-vfpv4`
- `arm_cortex-a7_neon-vfpv4`
- `riscv64_generic`

安装前请确认设备的架构：

```shell
apk --print-arch
```

软件源不提供 ARMv5、ARMv6 和 MIPS 软件包。

## 添加软件源并安装 {#add-the-repository-and-install}

以 `root` 身份执行以下命令：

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

软件包会安装以下文件：

- `/usr/bin/nginx-ui`
- `/etc/nginx-ui/app.ini`
- `/etc/init.d/nginx-ui`
- `/lib/upgrade/keep.d/nginx-ui`

Nginx UI 监听端口 `9000`，Web 终端启动 `/bin/ash`。系统升级（sysupgrade）后，Nginx UI 的配置和 procd 服务注册信息会保留。

## 服务管理 {#service-management}

```shell
/etc/init.d/nginx-ui status
/etc/init.d/nginx-ui restart
logread -e nginx-ui
```

请在首次启动后 10 分钟内读取安装密钥：

```shell
cat /etc/nginx-ui/.install_secret
```

## 升级 {#upgrade}

```shell
apk update
apk upgrade nginx-ui
```

APK 会通过软件源的签名索引校验软件包。

## 相关内容 {#related}

- [完成安装向导](./getting-started#finish-the-install-wizard)
- [升级 Nginx UI](./upgrade)
