# Install on OpenWrt

Nginx UI publishes an APK v3 repository for OpenWrt 25.12 at
`https://cloud.nginxui.com/openwrt/25.12/`. Repository indexes are signed with a
project-managed key and built with official OpenWrt SDKs. The package is not
submitted to the upstream OpenWrt feeds.

## Requirements

- OpenWrt 25.12 or newer with the `apk` package manager
- A supported package architecture
- An existing Nginx installation
- At least 256 MiB of writable storage

Certificates that use the DNS-01 challenge need the official DNS-01 plugin,
which Nginx UI installs into `/etc/nginx-ui/plugins` when such a certificate
exists. Plan about 60 MB of additional storage for it. See [Plugin](./config-plugin.md#dns-01-plugin).

The initial repository supports:

- `x86_64`
- `aarch64_generic`
- `aarch64_cortex-a53`
- `arm_cortex-a15_neon-vfpv4`
- `arm_cortex-a7_neon-vfpv4`
- `riscv64_generic`

Check the device architecture before installation:

```shell
. /etc/openwrt_release; echo "$DISTRIB_ARCH"
```

ARMv5, ARMv6, and MIPS packages are not published in the initial repository.

## Add the repository and install

Run these commands as `root`:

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

The package installs:

- `/usr/bin/nginx-ui`
- `/etc/nginx-ui/app.ini`
- `/etc/init.d/nginx-ui`
- `/lib/upgrade/keep.d/nginx-ui`

Nginx UI listens on port `9000`. The web terminal starts `/bin/ash`. Nginx UI configuration and the
procd service registration are preserved across sysupgrade. The program itself is not: install the package again after a
sysupgrade.

## Prepare Nginx

The Nginx package of OpenWrt builds its configuration from UCI and has no `/etc/nginx/nginx.conf`. Nginx UI needs this
file, and the access and error log. Without them, the system check in the install wizard stays red.

1. Install Nginx if it is missing: `apk add nginx-ssl`.
2. If `uhttpd` serves LuCI on ports `80` and `443`, Nginx cannot start. Move LuCI to other ports, here `8081` and `8443`:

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

3. Turn the generated configuration into a normal `nginx.conf` and turn on the logs:

   ```shell
   /etc/init.d/nginx start
   cp /var/lib/nginx/uci.conf /etc/nginx/nginx.conf
   sed -i -e '1i error_log /var/log/nginx/error.log;' \
     -e 's#access_log off;#access_log /var/log/nginx/access.log;#' /etc/nginx/nginx.conf
   uci set nginx.global.uci_enable=false
   uci commit nginx
   /etc/init.d/nginx restart
   ```

4. Add the restart command to `/etc/nginx-ui/app.ini`, because the default one does not work with BusyBox:

   ```ini
   [nginx]
   RestartCmd = /etc/init.d/nginx restart
   ```

5. Run `/etc/init.d/nginx-ui restart`.
6. In the system check of the install wizard, click **Attempt to fix** for the `sites-available` and `sites-enabled` entries.

::: warning
After step 3, changes to `/etc/config/nginx` have no effect any more. To go back, delete `/etc/nginx/nginx.conf`, set
`nginx.global.uci_enable` to `true`, commit and restart Nginx.
:::

## Service management

```shell
/etc/init.d/nginx-ui status
/etc/init.d/nginx-ui restart
logread -e nginx-ui
```

Read the install secret within 10 minutes after the first start:

```shell
cat /etc/nginx-ui/.install_secret
```

## Upgrade

```shell
apk update
apk upgrade nginx-ui
```

APK verifies the package with the signed index of the repository.

## Related

- [Getting started](./getting-started#finish-the-install-wizard)
- [Upgrade Nginx UI](./upgrade)
