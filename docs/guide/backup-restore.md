# Back up and restore

Save the Nginx configuration and the Nginx UI data, restore them after a mistake, or move them to a new server. For the storage rules, retention details and settings, see [Backup configuration](./config-backup).

You need an administrator account. If it uses two-factor authentication, Nginx UI asks for it.

## What a backup contains

| Included | Not included |
| --- | --- |
| The whole Nginx configuration directory, with certificates stored in it | Website files, such as `/var/www` |
| `app.ini` | Installed plugin packages |
| The Nginx UI database: users, sites, certificates, DNS credentials, plugin settings | Nginx logs and the log index |
| | Active login sessions |

To back up other directories, use a [custom directory task](#schedule-automatic-backups).

## Create a backup

1. Open **Backup Manage** > **Backup**.
2. Select **Create Backup**. The browser downloads a `.zip` file.
3. Copy the token in **Security Token Information** and keep it in a safe place, apart from the file.

::: warning
The token is shown only once. Without it, the backup cannot be restored.
:::

## Restore a backup

::: warning
A restore replaces the current configuration. Files in the Nginx configuration directory that are not in the backup are gone afterwards. Create a new backup first, and only restore files from a source you trust.
:::

1. Open **Backup Manage** > **Backup**.
2. Under **System Restore**, select the `.zip` file.
3. Enter the **Security Token**. For an automatic backup, this is the content of the `.key` file stored next to it.
4. Choose what to restore:
   - **Restore Nginx Configuration** replaces the Nginx configuration directory, then restarts Nginx.
   - **Restore Nginx UI Configuration** replaces `app.ini` and the database, then restarts Nginx UI.
5. Select **Start Restore**.
6. If you restored Nginx UI, sign in again, with an account from the backup.
7. Check that Nginx is running and that your sites answer.

Nginx UI checks the integrity of the file before it changes anything. If a step fails, it puts the previous files back.

### What is kept from this server

How much of `app.ini` and the database is restored depends on where the backup was made. Nginx UI recognizes its own backups by the `Secret` in the `[crypto]` section of `app.ini`.

| | Backup of this server | Backup of another server |
| --- | --- | --- |
| `app.ini` | Restored in full, except the answer to the [marketplace question](./config-plugin#marketplaceconsent) | Restored, but protected settings keep their current value. These include the secrets, the Nginx paths and the test, reload and restart commands |
| Users and passwords | Restored | Restored |
| One-time password secrets and recovery codes | Restored | Removed, set them up again |
| Access tokens | Restored | Revoked, create new ones |
| DNS credentials, ACME account keys, notification channels, S3 keys | Restored | The secrets are removed, enter them again |
| Nodes | Restored | Restored without authentication, enter each [Node Secret](./nodes-and-namespaces#add-a-node) again |

## Schedule automatic backups

For a local destination or a custom directory, first allow the paths in `app.ini`, then restart Nginx UI:

```ini
[backup]
GrantedAccessPath = /var/backups/nginx-ui
```

In Docker, mount this path as a volume. Otherwise the backups are lost with the container.

1. Open **Backup Manage** > **Auto Backup** and add a task.
2. Choose the **Backup Type**:
   - **Nginx and Nginx UI Config** saves the same content as a manual backup, encrypted.
   - **Custom Directory** saves the directory in **Backup Path** as a plain `.zip` file, not encrypted.
3. Choose the **Storage Type** and fill in its fields:
   - **Local**: the **Storage Path**, within `GrantedAccessPath`.
   - **S3**: see [Store backups in S3](#store-backups-in-s3).
   - A storage type of an installed [plugin](./plugins), if there is one.
4. Set the schedule: **Daily**, **Weekly** or **Monthly**, and the time.
5. Set **Backups to Keep (0 keeps all)**. Older backups of this task are deleted after each successful run.
6. Turn the task on and save.
7. Select **Backup Now** to test it. **Last Backup Status** shows **Success**, or **Failed** with the reason.

::: warning
Every encrypted backup has a `.key` file next to it, in local storage and in S3. Anyone who can read both files can read the backup, so restrict access to the storage.
:::

A failed run also creates a notification. To receive it outside Nginx UI, see [Notifications](./notifications).

## Store backups in S3

1. In the task, set **Storage Type** to **S3**.
2. Fill in the fields:

   | Field | Example |
   | --- | --- |
   | **S3 Endpoint** | `https://s3.example.com`. With `http://`, or without a scheme, the connection is not encrypted |
   | **S3 Access Key ID**, **S3 Secret Access Key** | A key for this bucket only |
   | **S3 Bucket** | `nginx-ui-backups` |
   | **S3 Region** | `us-east-1`, optional |
   | **Storage Path** | `backups/`. Use `/` for the root of the bucket |

3. Select **Test S3 Connection**, then save.

To restore, download the `.zip` and the `.key` file from the bucket and follow [Restore a backup](#restore-a-backup). For plugin storage, **Stored Backups** in the task list shows the files and can restore them directly.

## Move to a new server

1. On the old server, [create a backup](#create-a-backup).
2. Install the same or a newer version of Nginx UI on the new server.
3. Stop Nginx UI on the new server, copy the `[crypto]` section from the old `app.ini` to the new one, then start it. The new server then treats the backup as its own, and restores all credentials and the protected settings, such as the Nginx paths, as they were on the old server. If you cannot do this, see [Without the old `[crypto]` section](#without-the-old-crypto-section).
4. Open the new server in the browser. In the setup, enter the install secret and select **Restore from Backup**.
5. Upload the file, enter the security token and start the restore.
6. Sign in with an account from the old server. The address changes to the port of the old server when Nginx UI is started the next time.
7. Install the [plugins](./plugins) again. A plugin that is not on the disk shows as **Missing**.
8. Copy website files, and certificates stored outside the Nginx configuration directory.
9. Point the DNS records to the new server after your sites work there.

::: warning
The Nginx configuration directory must have the same path on both servers, also when you only restore Nginx UI. Otherwise the restore stops, because the links in `sites-enabled` point to the old path.
:::

### Without the old [crypto] section {#without-the-old-crypto-section}

If the old `app.ini` is lost, leave out step 3. After the restore, the browser shows the install page again, because the new server has no session secret yet:

1. Stop Nginx UI on the new server.
2. In the `[app]` section of `app.ini`, set `JwtSecret` to a long random value, for example the output of `openssl rand -hex 32`.
3. Start Nginx UI and sign in with an account from the old server.
4. Enter the credentials listed under [What is kept from this server](#what-is-kept-from-this-server) again.

The settings of plugins cannot be decrypted in this case, and Nginx UI then does not load any plugin. The log shows `Plugin discovery` with an error. Copy the `[crypto]` section whenever you can.

## Troubleshooting

| Message | What to do |
| --- | --- |
| Invalid security token format | Paste the whole token. It has two parts with a `:` between them |
| Invalid backup manifest signature | The token belongs to another backup, or the file was changed |
| Backup integrity verification failed | The file is damaged. Download it again |
| This backup uses an unsupported legacy format | The file was made before v2.3.4 and cannot be restored |
| `archive symlink … points outside allowed roots` | The Nginx configuration directory has another path than on the server of the backup. Use the same path |
| The install page appears again after a restore | See [Without the old `[crypto]` section](#without-the-old-crypto-section) |
| Path not in granted access paths | Add the path to [GrantedAccessPath](./config-backup#grantedaccesspath) and restart Nginx UI |
| S3 configuration is incomplete | Fill in the bucket and both parts of the access key |

## Related

- [Backup configuration](./config-backup)
- [Upgrade](./upgrade)
- [Plugins](./plugins)
