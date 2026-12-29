# Install with Homebrew

Use this method on macOS, or on Linux if you already use Homebrew.

## Prerequisites

- **macOS**: macOS 11 Big Sur or later (Intel or Apple Silicon)
- **Linux**: x86_64 or ARM64, and a C compiler. Homebrew refuses the installation without one. On Debian and Ubuntu, run `sudo apt install build-essential`
- [Homebrew](https://brew.sh/)
- Nginx, for example from `brew install nginx`

## Installation

1. Install Nginx UI. This also adds the `0xjacky/tools` tap and creates a default `app.ini`.

   ```bash
   brew install 0xjacky/tools/nginx-ui
   ```

2. On macOS, [tell Nginx UI where Nginx is](#set-the-restart-command-for-nginx).

3. Start the service:

   ```bash
   brew services start nginx-ui
   ```

4. Read the install secret. It is valid for 10 minutes after the start:

   ```bash
   cat $(brew --prefix)/etc/nginx-ui/.install_secret
   ```

5. Open `http://localhost:9000` and [finish the install wizard](./getting-started#finish-the-install-wizard).

To check the installed version, run `nginx-ui --version`.

## Service Management

| Action | Command |
|---|---|
| Start now and at every login | `brew services start nginx-ui` |
| Start now only | `brew services run nginx-ui` |
| Stop | `brew services stop nginx-ui` |
| Restart | `brew services restart nginx-ui` |
| Show the status and the log files | `brew services info nginx-ui` |

## Running Manually

Stop the service first, then start Nginx UI with the same configuration:

```bash
nginx-ui -config $(brew --prefix)/etc/nginx-ui/app.ini
```

Without `-config`, Nginx UI uses `app.ini` in the current directory and creates it if it does not exist.

## Configuration

| Item | Path |
|---|---|
| Configuration file | `$(brew --prefix)/etc/nginx-ui/app.ini` |
| Database, install secret and plugins | `$(brew --prefix)/etc/nginx-ui/` |
| Logs | `$(brew --prefix)/var/log/nginx-ui.log`, `$(brew --prefix)/var/log/nginx-ui.err.log` |

`brew --prefix` is `/opt/homebrew` on Apple Silicon, `/usr/local` on Intel and `/home/linuxbrew/.linuxbrew` on Linux.

The default `app.ini` contains:

```ini
[app]
PageSize = 10

[server]
Host = 0.0.0.0
Port = 9000
RunMode = release

[cert]
HTTPChallengePort = 9180

[terminal]
StartCmd = login
```

Restart the service after you change the file. All options are listed in the [settings reference](./config-server).

### Tell Nginx UI where Nginx is {#set-the-restart-command-for-nginx}

A Homebrew service does not see the programs in the Homebrew directory. Without the full path, Nginx UI does not find Nginx, and the system check in the install wizard shows red entries. macOS also lacks the program that Nginx UI uses to restart Nginx by default. Add this to `app.ini`, then restart Nginx UI:

```ini
[nginx]
SbinPath   = /opt/homebrew/bin/nginx
RestartCmd = /opt/homebrew/bin/brew services restart nginx
```

These paths are for Apple Silicon. On other systems, replace `/opt/homebrew` with the output of `brew --prefix`.

## Updating

```bash
brew update
brew upgrade nginx-ui
brew services restart nginx-ui
```

## Uninstallation

```bash
brew services stop nginx-ui
brew uninstall nginx-ui
brew untap 0xjacky/tools   # optional
```

The configuration and the database stay on the disk. To delete them as well, remove the directories:

::: warning
This permanently deletes the settings, the users and the database of Nginx UI. The Nginx configuration is not affected. Back up what you need first.
:::

```bash
rm -rf $(brew --prefix)/etc/nginx-ui $(brew --prefix)/var/nginx-ui
```

## Troubleshooting

| Problem | Solution |
|---|---|
| The service does not start | Read the error log, or [run Nginx UI manually](#running-manually) to see the message |
| Port `9000` or `9180` is in use | Find the program with `lsof -i :9000`, or change `Port` or `HTTPChallengePort` in `app.ini` |
| `Permission denied` when you save or reload | The service runs as your user. This user needs write access to the Nginx configuration directory |

For other problems, see [Troubleshooting](./troubleshooting).

## Next Steps

- [Create your first site](./first-site)
- [Nginx proxy example](./nginx-proxy-example)
- [Back up and restore](./backup-restore)
