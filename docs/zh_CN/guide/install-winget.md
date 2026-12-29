# 使用 Winget 安装

此方法适用于 Windows，使用 Windows 程序包管理器安装。

## 前提条件 {#prerequisites}

- Windows 10 1709 或更高版本。Web 终端需要 1809 或更高版本
- [Windows Package Manager (winget)](https://learn.microsoft.com/windows/package-manager/winget/)
- [Windows 版 Nginx](https://nginx.org/en/docs/windows.html)

如果没有 winget，请从 [Microsoft Store](https://www.microsoft.com/store/productId/9NBLGGH4NNS1) 或[发布页](https://github.com/microsoft/winget-cli/releases)安装。

## 安装 {#installation}

请在 PowerShell 中执行以下命令。

1. 安装 Nginx UI，然后打开新的 PowerShell 窗口，以便找到 `nginx-ui` 命令：

   ```powershell
   winget install 0xJacky.nginx-ui
   ```

2. 为配置和数据库创建目录：

   ```powershell
   New-Item -ItemType Directory -Force -Path "$env:LOCALAPPDATA\nginx-ui"
   ```

3. 启动 Nginx UI，它会在该目录中创建 `app.ini`：

   ```powershell
   nginx-ui -config "$env:LOCALAPPDATA\nginx-ui\app.ini"
   ```

4. 在另一个窗口中读取安装密钥，它在启动后 10 分钟内有效：

   ```powershell
   Get-Content "$env:LOCALAPPDATA\nginx-ui\.install_secret"
   ```

5. 打开 `http://localhost:9000` 并[完成安装向导](./getting-started#finish-the-install-wizard)。

如需查看已安装的版本，请运行 `nginx-ui --version`。

## 配置 {#configuration}

按照本页的命令操作时，文件保存在以下位置：

| 内容 | 路径 |
|---|---|
| 配置文件 | `%LOCALAPPDATA%\nginx-ui\app.ini` |
| 数据库、安装密钥和插件 | `%LOCALAPPDATA%\nginx-ui\` |

::: warning
请始终使用 `-config` 启动 Nginx UI。不带该参数时，它会使用当前目录下的 `app.ini`；如果文件不存在，则会作为全新安装启动。
:::

如果 `nginx.exe` 不在 `PATH` 中，请在 `app.ini` 中填写其位置并重启 Nginx UI：

```ini
[nginx]
SbinPath  = C:\nginx\nginx.exe
ConfigDir = C:\nginx\conf
```

如需在网页界面中重启 Nginx，还需要设置 [`RestartCmd`](./config-nginx#restartcmd)。所有选项参见[配置参考](./config-server)。

## 自动启动 Nginx UI {#start-nginx-ui-automatically}

Nginx UI 本身不支持作为 Windows 服务运行，用 `sc.exe` 创建的服务无法启动。请改用计划任务，在您登录 Windows 时启动 Nginx UI。请先停止正在运行的 Nginx UI，然后以管理员身份执行：

```powershell
$dir      = "$env:LOCALAPPDATA\nginx-ui"
$action   = New-ScheduledTaskAction -Execute (Get-Command nginx-ui).Source -Argument "-config `"$dir\app.ini`"" -WorkingDirectory $dir
$trigger  = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName "Nginx UI" -Action $action -Trigger $trigger -Settings $settings
Start-ScheduledTask -TaskName "Nginx UI"
```

使用以下命令管理该任务：

| 操作 | 命令 |
|---|---|
| 启动 | `Start-ScheduledTask -TaskName "Nginx UI"` |
| 停止 | `Stop-ScheduledTask -TaskName "Nginx UI"` |
| 查看状态 | `Get-ScheduledTask -TaskName "Nginx UI"` |

## Windows 防火墙 {#windows-firewall}

如需从其他设备访问 Nginx UI，请放行端口。以管理员身份执行：

```powershell
New-NetFirewallRule -DisplayName "Nginx UI" -Direction Inbound -Protocol TCP -LocalPort 9000 -Action Allow
```

## 更新 {#updating}

更新前请先停止 Nginx UI：

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
winget upgrade 0xJacky.nginx-ui
Start-ScheduledTask -TaskName "Nginx UI"
```

新版本发布后，可能需要一段时间才会出现在 winget 中。

## 卸载 {#uninstallation}

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
Unregister-ScheduledTask -TaskName "Nginx UI"
winget uninstall 0xJacky.nginx-ui
```

配置和数据库会保留在磁盘上。如需一并删除：

::: warning
此操作会永久删除 Nginx UI 的设置、用户和数据库。请先备份需要的内容。
:::

```powershell
Remove-Item -Recurse -Force "$env:LOCALAPPDATA\nginx-ui"
```

## 故障排查 {#troubleshooting}

| 问题 | 解决方法 |
|---|---|
| Nginx UI 无法启动 | 停止计划任务，按照[安装](#installation)的第 3 步在 PowerShell 窗口中启动 Nginx UI，窗口中会显示日志 |
| 端口 `9000` 被占用 | 用 `netstat -ano \| findstr :9000` 查找占用的程序，或修改 `app.ini` 中 `[server]` 分区的 `Port` |
| 再次出现安装向导 | Nginx UI 启动时没有使用 `-config`，或使用了其他文件，参见[配置](#configuration) |
| 保存或重载时提示拒绝访问 | 您的 Windows 用户需要对 Nginx 目录有写权限 |

其他问题参见[故障排查](./troubleshooting)。

## 后续步骤 {#next-steps}

- [创建第一个站点](./first-site)
- [Nginx 代理示例](./nginx-proxy-example)
- [备份与恢复](./backup-restore)
