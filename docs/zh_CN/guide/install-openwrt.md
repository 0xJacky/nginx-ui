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
. /etc/openwrt_release; echo "$DISTRIB_ARCH"
```

软件源不提供 ARMv5、ARMv6 和 MIPS 软件包。

## 添加软件源并安装 {#add-the-repository-and-install}

以 `root` 身份执行以下命令：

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

软件包会安装以下文件：

- `/usr/bin/nginx-ui`
- `/etc/nginx-ui/app.ini`
- `/etc/init.d/nginx-ui`
- `/lib/upgrade/keep.d/nginx-ui`

Nginx UI 监听端口 `9000`，Web 终端启动 `/bin/ash`。系统升级（sysupgrade）后，Nginx UI 的配置和 procd 服务注册信息会保留，但程序本身不会保留，请在升级后重新安装软件包。

## 准备 Nginx {#prepare-nginx}

OpenWrt 的 Nginx 软件包根据 UCI 生成配置，没有 `/etc/nginx/nginx.conf`。Nginx UI 需要这个文件，以及访问日志和错误日志，否则安装向导的系统检查会一直显示红色项目。

1. 如果尚未安装 Nginx，请运行 `apk add nginx-ssl`。
2. 如果 `uhttpd` 在 `80` 和 `443` 端口上提供 LuCI，Nginx 将无法启动。请把 LuCI 移到其他端口，这里使用 `8081` 和 `8443`：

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

3. 把生成的配置转换为普通的 `nginx.conf`，并开启日志：

   ```shell
   /etc/init.d/nginx start
   cp /var/lib/nginx/uci.conf /etc/nginx/nginx.conf
   sed -i -e '1i error_log /var/log/nginx/error.log;' \
     -e 's#access_log off;#access_log /var/log/nginx/access.log;#' /etc/nginx/nginx.conf
   uci set nginx.global.uci_enable=false
   uci commit nginx
   /etc/init.d/nginx restart
   ```

4. 在 `/etc/nginx-ui/app.ini` 中添加重启命令，因为默认命令不适用于 BusyBox：

   ```ini
   [nginx]
   RestartCmd = /etc/init.d/nginx restart
   ```

5. 运行 `/etc/init.d/nginx-ui restart`。
6. 在安装向导的系统检查中，对 `sites-available` 和 `sites-enabled` 相关的项目点击 **尝试修复**。

::: warning 注意
完成第 3 步后，修改 `/etc/config/nginx` 不再生效。如需恢复，请删除 `/etc/nginx/nginx.conf`，把 `nginx.global.uci_enable` 设为 `true`，提交后重启 Nginx。
:::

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
