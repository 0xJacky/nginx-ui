# Terminal

## StartCmd

- Type: `string`
- Default: `login` on Linux and macOS; `cmd.exe` on Windows
- Version: `>= v2.0.0-beta.37`

This option sets the program that the web [terminal](./terminal) starts. Enter the name or the path of one executable.
Arguments are not supported.

The program runs as the user Nginx UI runs as. The option can only be changed in `app.ini` or with the environment
variable `NGINX_UI_TERMINAL_START_CMD`; **Preference** > **Terminal** shows the current value.

::: warning
The default `login` asks for the user name and password of a system account. A shell such as `bash` or `zsh` opens
without that question, so every administrator of Nginx UI gets a shell with the rights of the Nginx UI process,
often `root`.
:::

```ini
[terminal]
StartCmd = bash
```

On Windows, set `StartCmd` to `powershell.exe` if you prefer PowerShell. The OpenWrt package sets it to `/bin/ash`.
