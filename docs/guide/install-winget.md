# Install with Winget

Use this method on Windows with the Windows Package Manager.

## Prerequisites

- Windows 10 version 1709 or later. The web terminal needs version 1809 or later
- [Windows Package Manager (winget)](https://learn.microsoft.com/windows/package-manager/winget/)
- [Nginx for Windows](https://nginx.org/en/docs/windows.html)

If you don't have winget, install it from the [Microsoft Store](https://www.microsoft.com/store/productId/9NBLGGH4NNS1) or the [release page](https://github.com/microsoft/winget-cli/releases).

## Installation

Run the commands in PowerShell.

1. Install Nginx UI, then open a new PowerShell window so that the `nginx-ui` command is found:

   ```powershell
   winget install 0xJacky.nginx-ui
   ```

2. Create a directory for the configuration and the database:

   ```powershell
   New-Item -ItemType Directory -Force -Path "$env:LOCALAPPDATA\nginx-ui"
   ```

3. Start Nginx UI. It creates `app.ini` in this directory:

   ```powershell
   nginx-ui -config "$env:LOCALAPPDATA\nginx-ui\app.ini"
   ```

4. Read the install secret in a second window. It is valid for 10 minutes after the start:

   ```powershell
   Get-Content "$env:LOCALAPPDATA\nginx-ui\.install_secret"
   ```

5. Open `http://localhost:9000` and [finish the install wizard](./getting-started#finish-the-install-wizard).

To check the installed version, run `nginx-ui --version`.

## Configuration

With the commands on this page, the files are stored here:

| Item | Path |
|---|---|
| Configuration file | `%LOCALAPPDATA%\nginx-ui\app.ini` |
| Database, install secret and plugins | `%LOCALAPPDATA%\nginx-ui\` |

::: warning
Always start Nginx UI with `-config`. Without it, Nginx UI uses `app.ini` in the current directory and starts as a new installation if there is none.
:::

If `nginx.exe` is not in your `PATH`, add its location to `app.ini` and restart Nginx UI:

```ini
[nginx]
SbinPath  = C:\nginx\nginx.exe
ConfigDir = C:\nginx\conf
```

To restart Nginx from the web interface, you also need a [`RestartCmd`](./config-nginx#restartcmd). All options are listed in the [settings reference](./config-server).

## Start Nginx UI automatically

Nginx UI cannot run as a Windows service on its own, so a service created with `sc.exe` does not start. Use a scheduled task that starts Nginx UI when you sign in to Windows. Stop a running Nginx UI first, then run as administrator:

```powershell
$dir      = "$env:LOCALAPPDATA\nginx-ui"
$action   = New-ScheduledTaskAction -Execute (Get-Command nginx-ui).Source -Argument "-config `"$dir\app.ini`"" -WorkingDirectory $dir
$trigger  = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName "Nginx UI" -Action $action -Trigger $trigger -Settings $settings
Start-ScheduledTask -TaskName "Nginx UI"
```

Manage the task with these commands:

| Action | Command |
|---|---|
| Start | `Start-ScheduledTask -TaskName "Nginx UI"` |
| Stop | `Stop-ScheduledTask -TaskName "Nginx UI"` |
| Show the status | `Get-ScheduledTask -TaskName "Nginx UI"` |

## Windows Firewall

To open Nginx UI from another device, allow the port. Run as administrator:

```powershell
New-NetFirewallRule -DisplayName "Nginx UI" -Direction Inbound -Protocol TCP -LocalPort 9000 -Action Allow
```

## Updating

Stop Nginx UI before you update it:

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
winget upgrade 0xJacky.nginx-ui
Start-ScheduledTask -TaskName "Nginx UI"
```

A new version can take some time to appear in winget after its release.

## Uninstallation

```powershell
Stop-ScheduledTask -TaskName "Nginx UI"
Unregister-ScheduledTask -TaskName "Nginx UI"
winget uninstall 0xJacky.nginx-ui
```

The configuration and the database stay on the disk. To delete them as well:

::: warning
This permanently deletes the settings, the users and the database of Nginx UI. Back up what you need first.
:::

```powershell
Remove-Item -Recurse -Force "$env:LOCALAPPDATA\nginx-ui"
```

## Troubleshooting

| Problem | Solution |
|---|---|
| Nginx UI does not start | Stop the task and start Nginx UI in a PowerShell window as in step 3 of the [installation](#installation). The window shows the log |
| Port `9000` is in use | Find the program with `netstat -ano \| findstr :9000`, or change `Port` in the `[server]` section of `app.ini` |
| The install wizard appears again | Nginx UI was started without `-config` or with another file. See [Configuration](#configuration) |
| Access is denied when you save or reload | Your Windows user needs write access to the Nginx directory |

For other problems, see [Troubleshooting](./troubleshooting).

## Next Steps

- [Create your first site](./first-site)
- [Nginx proxy example](./nginx-proxy-example)
- [Back up and restore](./backup-restore)
