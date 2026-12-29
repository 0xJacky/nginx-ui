# Terminal

## StartCmd

- 类型：`string`
- 默认值：Linux 和 macOS 为 `login`，Windows 为 `cmd.exe`
- 版本：`>= v2.0.0-beta.37`

此选项用于设置 Web [终端](./terminal)启动的程序。请填写一个可执行文件的名称或路径，不支持附带参数。

该程序以运行 Nginx UI 的用户身份运行。此选项只能在 `app.ini` 中或通过环境变量 `NGINX_UI_TERMINAL_START_CMD` 修改，**偏好设置** > **终端** 只显示当前值。

::: warning 警告
默认的 `login` 会要求输入系统账户的用户名和密码。`bash`、`zsh` 等 shell 不会询问，因此 Nginx UI 的每个管理员都能直接得到一个拥有 Nginx UI 进程权限的 shell，通常是 `root`。
:::

```ini
[terminal]
StartCmd = bash
```

在 Windows 上，如果更习惯 PowerShell，可以将 `StartCmd` 设为 `powershell.exe`。OpenWrt 软件包将其设为 `/bin/ash`。
