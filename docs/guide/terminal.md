# Terminal

The web terminal opens a shell on the server that runs Nginx UI, for tasks the web interface does not cover.

::: warning
The shell has the rights of the Nginx UI process, often `root`. Use it only over HTTPS. On an HTTP address other than
`localhost`, the page shows a warning, because everything you type can be read on the network.
:::

## Requirements

- An administrator account. [Read-only users](./user-roles) do not see the menu entry, and access tokens cannot open a
  terminal.
- If your account has a second factor, you confirm it before a session opens.
- On Windows, version 10 1809 or newer.
- A reverse proxy in front of Nginx UI must forward WebSocket connections, see
  [Nginx proxy example](./nginx-proxy-example).

## Open a session

1. Open **Terminal**.
2. Confirm your second factor if Nginx UI asks for it.
3. Sign in with a user of the operating system. This is not your Nginx UI account.

To skip step 3, set another [start command](#change-the-shell).

The bar at the bottom shows the version of the system, the uptime, the load, the CPU, the memory and the disk.

## Work with several sessions

- Click the plus icon to open another tab. Each tab is a separate shell.
- Click the close icon of a tab to end its shell.

A session ends when you leave the page, reload it or lose the connection, and Nginx UI then stops the shell. Start long
tasks in a tool such as `tmux` or `screen`, so that they continue without the terminal.

## Work on another node

Select the node in the node switcher, then open **Terminal**. The shell runs on that node. You confirm the second factor on
the instance you are signed in to.

If Nginx UI runs in a container, the shell runs in the container and not on the host.

## Ask the assistant

Click **Show Assistant** to open the [assistant](./assistant) next to the terminal. It knows the operating system, its
version, the kernel and the architecture of the server. It does not see the output of the terminal, so copy the relevant
lines into the chat. It cannot run commands.

## Change the shell

The program of the terminal is set in `app.ini`. The web interface only shows it, in **Preference** > **Terminal**.

1. Set `StartCmd` in `app.ini`:

   ```ini
   [terminal]
   StartCmd = bash
   ```

2. Restart Nginx UI.

`StartCmd` takes a program without arguments. For the defaults and the security effects, see
[Terminal settings](./config-terminal).

## Troubleshooting

| Problem | Cause and solution |
|---|---|
| **Connection lost for this terminal. Please refresh if needed.** appears at once | The shell did not start or ended. Look for `start pty error` in the [log of Nginx UI](./troubleshooting#find-the-logs) and check that the program in `StartCmd` exists |
| The session closes right after it opens | On Linux, `login` only works when Nginx UI runs as `root`. Set `StartCmd` to a shell such as `bash` |
| No session opens, and the **WebSocket** entry in Self Check is red | See [WebSocket connections fail](./troubleshooting#websocket-connections-fail) |
| `powershell.exe` or another program is not found on Windows | Enter the full path, or add its directory to the `PATH` of Nginx UI |

## Related

- [Terminal settings](./config-terminal)
- [AI assistant](./assistant)
- [User roles](./user-roles)
- [Troubleshooting](./troubleshooting)
