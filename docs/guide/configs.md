# Configuration Files

**Manage Configs** is a file manager for the Nginx configuration directory. Use it
for files that are neither a site nor a stream, such as `nginx.conf` or the files
in `conf.d`. For the others, [Sites](./sites), [Streams](./streams) and
[Snippets](./snippets) offer forms and more checks.

Changing files needs an administrator. [Read-only users](./user-roles) can look at
them, but secrets such as private keys and password files stay hidden. If your
account has two-factor authentication, Nginx UI asks for it before a change.

## Find and edit a file

1. Open **Manage Configs**. Click **Modify** to open a folder or a file.
   **Search** looks for names and content.
2. Edit the text. **Format Code** cleans up the indentation.
3. Click **Save**.

Nginx UI writes the file, tests the whole Nginx configuration and reloads Nginx.
If the test or the reload fails, it puts the previous file back and shows the
error. Your text stays in the editor, so you can correct it and save again.

The star in the list marks a file as a favorite. Favorites are shown on the
**Home** page.

## Create a file or a folder

1. Open the folder that should contain it.
2. Click **Create File** or **Create Folder**.
3. For a file, enter the name on the right, add the content and click **Save**.

A new file is tested like a change. If Nginx rejects it, the file is removed
again.

These names are allowed:

| Folder | Names |
| --- | --- |
| Any | Names ending in `.conf`, and the standard files `mime.types`, `fastcgi_params`, `fastcgi.conf`, `scgi_params`, `uwsgi_params`, `proxy_params`, `koi-utf`, `koi-win` and `win-utf` |
| Any except the site and stream folders | Certificates, keys and password files: `.pem`, `.crt`, `.cer`, `.key`, `.csr`, `.crl`, `.ca-bundle` and `.htpasswd` |
| `sites-*` and `streams-*` | Also names without an extension or with a domain name, but no extensions of other file types, such as `.php`, `.txt` or `.sh` |

Content has to be UTF-8 text.

## Compare and restore versions

Nginx UI keeps the previous content each time you save a change.

1. Open the file and click **History**.
2. Select one version and click **Compare with Current**, or select two and click
   **Compare Selected**.
3. Click **Restore this version** above the version you want. Its text goes into
   the editor.
4. Click **Save**.

## Rename or delete

**Rename** and **Delete** are in the list. To delete, type the confirmation text
the dialog shows.

::: warning
- Renaming and deleting do not test the configuration or reload Nginx. If another
  file still includes the old name, Nginx fails at the next test, reload or start.
  Remove the `include` first.
- Deleting a file also deletes its history. Deleting a folder deletes everything
  in it.
:::

`nginx.conf` and the folders `sites-available`, `sites-enabled`,
`streams-available`, `streams-enabled` and `conf.d` cannot be deleted. The files
of a site or an upstream that an [ingress](./ingress) manages are locked here.

## Send files to other nodes

### One file

1. Open the file. Under **Deploy** on the right, select the nodes.
2. Select **Overwrite** to replace a file with the same name on the nodes.
   Without it, a node that already has the file refuses it.
3. Click **Save**.

Every later save sends the file again, so keep **Overwrite** selected to keep the
nodes up to date. A rename is repeated on these nodes. When you delete the file,
the dialog lets you choose the nodes that delete it too.

### A whole folder

1. In the list, click **Deploy** next to the folder.
2. Select the nodes and click **OK**. **Overwrite** is on by default.

All configuration files in the folder are sent at once. Files you create or save
in it later follow the same nodes.

Each node tests the files before it uses them and rolls back when its Nginx
rejects them. A notification reports the result of a single file. For disabled
nodes, see
[Configuration files and certificates synced to other nodes](./manage-multi-host-nginx-with-cluster#configuration-files-and-certificates-synced-to-other-nodes).

## Restricted directives

Some directives load code into Nginx, or make it write files or run with more
rights than usual. Nginx UI does not save them without a confirmation. This also
applies to sites, streams and included files.

| Restricted | Examples |
| --- | --- |
| njs and Perl | `js_*`, `perl`, `perl_*`, and `load_module` for their modules |
| Lua that runs when Nginx starts | `init_by_lua*`, `lua_package_path`, `lua_package_cpath` |
| Commands of the RTMP module | `exec`, `exec_*` |
| OpenSSL engines | `ssl_engine`, keys that start with `engine:` |
| Files Nginx writes outside its log, cache and temp directories | `access_log /etc/cron.d/job`, `access_log /etc/nginx/logs/site.log` |
| Files from other places | An `include` outside the Nginx configuration directory and a few system directories such as `/etc/letsencrypt`, a `load_module` outside the modules directory |
| More rights for Nginx | `master_process off`, a worker group such as `docker` or `sudo` |
| Control sockets of container runtimes | `proxy_pass http://unix:/var/run/docker.sock:/` |

To save such a file:

1. Turn on [two-factor authentication](./mfa) for your account. Without it, Nginx
   UI refuses the save and offers **Go to Settings**.
2. Click **Save**. The dialog **Apply restricted nginx directives?** lists the
   directives and the files that contain them, and says why each one is
   restricted. For a path in the file you save, it also shows the path. An
   allowed path needs no confirmation.
3. Check that you wrote them or trust their source, then click **Apply anyway**.

::: warning
Confirm only what you understand. These directives can give control over the
server to whoever wrote them.
:::

- A file with restricted directives is not sent to other nodes. Save it on each
  node that needs it.
- [Access tokens](./cli) and [MCP](./mcp) cannot save them.
- `user root` is always refused.

### Log paths {#log-paths}

`access_log` and `error_log` are not restricted themselves, only some paths are.
Use an absolute path in the Nginx log directory, usually `/var/log/nginx/`.
Subdirectories work too, but create them first, because Nginx does not:

```nginx
access_log /var/log/nginx/example.com/access.log;
```

- The Nginx configuration directory is protected, for example
  `/etc/nginx/logs/site.log`. A relative path such as `logs/site.log` also ends
  there when the prefix of Nginx is `/etc/nginx`. `LogDirWhiteList` does not
  change this.
- For a log directory elsewhere, such as `/data/logs`, an administrator can add
  it to [`LogDirWhiteList`](./config-nginx#logdirwhitelist).

In the editors, an administrator sees the confirmation described above, which
names the path, instead of an error. For an included file it names only the
directive and the file.

## Troubleshooting

| Message | Cause and solution |
| --- | --- |
| **File name is not allowed** | The name does not match the table above. Add `.conf`. |
| **Included path is not a regular file** | An `include` matches a folder or a device. Make the pattern more precise. |
| **The log path of … is in a protected location or cannot be checked** | See [Log paths](#log-paths). If the path is already in the log directory, check that Nginx UI can reach the server or container that runs Nginx. |
| **The log path of … in the included file … is not allowed** | The path is in the named file. Open that file and change it as described in [Log paths](#log-paths). |
| **File exists** | A file with this name already exists. Open it, or choose another name. |

## Related

- [Sites](./sites)
- [Snippets](./snippets)
- [Nginx settings](./config-nginx)
- [Nodes and namespaces](./nodes-and-namespaces)
- [Backup and restore](./backup-restore)
