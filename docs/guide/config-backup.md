# Backup Configuration

The backup section of the Nginx UI configuration controls the security and access permissions for backup operations. This section ensures that backup functionality operates within defined security boundaries while providing flexible storage options.

This page is the reference. For the steps to create, schedule and restore backups, see [Back up and restore](./backup-restore).

## Overview

Nginx UI provides comprehensive backup functionality that includes:

- **Manual Backup**: On-demand backup creation through the web interface
- **Automatic Backup**: Scheduled backup tasks with visual cron editor
- **Multiple Backup Types**: Nginx and Nginx UI configuration together, or a custom directory
- **Storage Options**: Local storage, S3-compatible object storage, and storage types added by plugins
- **Security**: Encrypted backups with AES encryption for configuration data

## GrantedAccessPath

- Type: `[]string`
- Default: `[]` (empty array)
- Version: `>= v2.0.0`

This is the most critical security setting for backup operations. It defines a list of directory paths that are allowed for backup operations, including both backup source paths and storage destination paths.

### Purpose

The `GrantedAccessPath` setting serves as a security boundary that:

- **Prevents Unauthorized Access**: Restricts backup operations to explicitly authorized directories
- **Protects System Files**: Prevents accidental backup or access to sensitive system directories
- **Enforces Access Control**: Ensures all backup paths are within administrator-defined boundaries
- **Prevents Path Traversal**: Blocks attempts to access directories outside the allowed scope

### Configuration Format

```ini
[backup]
GrantedAccessPath = /var/backups
GrantedAccessPath = /home/user/backups
```

### Path Validation Rules

1. **Prefix Matching**: Paths are validated using prefix matching with proper boundary checking
2. **Path Cleaning**: All paths are normalized to prevent directory traversal attacks (e.g., `../` sequences)
3. **Exact Boundaries**: `/tmp` allows `/tmp/backup` but not `/tmpfoo` to prevent confusion
4. **Empty Default**: By default, neither custom directory backups nor local storage are allowed. S3 and plugin destinations need no entry here
5. **Links**: Symbolic links in a backup source path or a local storage path are resolved, and the target has to be within `GrantedAccessPath`. A task whose storage path leads elsewhere fails until you add the target directory

A change to this setting takes effect after you restart Nginx UI.

### Security Considerations

- **Default Security**: The default empty configuration ensures no custom directory backup and no backup to a local directory is allowed until explicitly configured
- **Explicit Configuration**: Administrators must consciously define allowed paths
- **Regular Review**: Periodically review and update allowed paths based on operational needs
- **Minimal Permissions**: Only grant access to directories that genuinely need backup functionality

## Backup Types

### Configuration Backups

When backing up Nginx or Nginx UI configurations:

- **Encryption**: All configuration backups are automatically encrypted using AES encryption
- **Key Management**: A new key is generated for every backup. A manual backup shows it once as the security token. An automatic backup saves it next to the backup, in a file with the additional extension `.key`
- **Integrity Verification**: SHA-256 hashes ensure backup integrity
- **Metadata**: Version information and timestamps are included for restoration context

### Login Sessions

New backups omit active login sessions from the application database. Accounts,
passwords, MFA configuration, and other persistent application data remain in the
backup. Sign in again after restoring a newly generated backup. Creating a backup
does not sign out current users or change the live database.

This also applies when a custom directory backup includes the live application
database. Previously created archives are not rewritten, and existing archives
inside a selected directory remain included under the normal backup rules.

### Backups Made with a Service Token

A backup made with an `api:write` [service token](./cli) leaves out the
credentials of the installation. These settings of `app.ini` are missing from it:

- `Secret` in `[node]`
- `Secret` in `[crypto]`
- `JwtSecret` in `[app]`
- `Node` in `[cluster]`, because the addresses contain the secrets of other nodes

The comments in `app.ini` are left out as well. Everything else is included: the
other settings, the database and the Nginx configuration directory. From that
directory, only copies of `app.ini`, other files that contain the `Secret` in
`[crypto]` or `JwtSecret`, the `.key` files of other backups, custom directory
archives and the SSH key for the host are left out. Nginx configuration that uses the node secret
itself stays in the backup. Secrets shorter than 16 characters are only looked for
in copies of `app.ini` there. Credentials in the database stay encrypted with the
`Secret` in `[crypto]`. The response to `GET /api/backup` carries the header
`Backup-Credentials-Withheld: ?1`, and the manifest in the archive lists the
missing settings under `withheld_settings` and the missing files under
`withheld_files`.

Restoring such a backup keeps the current values of these settings, and the files that were left out:

- **On the same server**, only the comments in `app.ini` are lost, and the stored credentials keep working.
- **On a new server**, it works like any other backup. To take the stored
  credentials along, [copy the `[crypto]` section](./backup-restore#move-to-a-new-server)
  first. The new server keeps its own node secret.

Keep a copy of the `[crypto]` section, or a backup an administrator made, apart
from these backups. Versions before this change cannot restore them and answer
with `unsupported schema version`. Such a backup fails with an error when `app.ini`
holds a value that Nginx UI could not restore, such as one that ends with a
backslash or contains `%(name)s`.

An automatic backup task leaves the same credentials out when **Omit
Credentials** is on. It is turned on when a service token creates a task, or
changes what an existing task saves or where it stores it. Only an administrator
can turn it off. A token that changes the schedule or runs a task leaves the
setting alone. In a custom directory task, it leaves out:

- `app.ini`, and every file that contains one of these secrets in readable form.
  Secrets shorter than 8 characters are only looked for in copies of `app.ini`
- the `.key` files of other backups, and earlier custom directory archives
- the SSH key Nginx UI uses to control Nginx on the host

The log names each file that was left out. Compressed copies, such as a `.tar.gz`
of the directory of `app.ini`, are not recognized. Keep them out of the
directories in [GrantedAccessPath](#grantedaccesspath) and out of the Nginx
configuration directory.

On a remote node (`X-Node-ID`), a service token can create or change a task only
when that node supports this as well. An older node is refused with `403` and
error code `40308` until it is upgraded.

### Restore Trust

Restoring a backup is a privileged full-recovery operation. Administrators may
restore a complete snapshot they trust, including Nginx configuration and modules.
Restored configuration can execute with the permissions of the Nginx process;
the individual configuration editor's restricted-directive policy is not a
sandbox for complete backup recovery.

Restore only archives from sources you trust. A portable archive's integrity
check does not establish a trusted origin or prove that its content is safe.
Authentication, applicable MFA verification, and archive path and symlink checks
continue to apply. Protected settings, such as the Nginx test, reload, and
restart commands, are restored only from an archive signed by this server,
which includes a full backup exported from it. Archives from elsewhere, such as
a portable backup from another installation, are restored with this server's
current protected settings kept, and with stored credentials removed. See
[What is kept from this server](./backup-restore#what-is-kept-from-this-server).

### Custom Directory Backups

For custom directory backups:

- **No Encryption**: Custom directory backups are stored as standard ZIP files without encryption
- **Path Validation**: Source directories must be within `GrantedAccessPath` boundaries
- **Flexible Content**: Can backup any directory structure within allowed paths
- **Output Exclusion**: If the destination is inside the source directory, the
  archive being created is excluded from its own contents. Existing backup files
  remain included; choose a separate storage directory to avoid archiving them.

## Storage Configuration

### Local Storage

- **Path Validation**: Storage paths must be within `GrantedAccessPath` boundaries
- **Directory Creation**: Storage directories are created automatically if they don't exist
- **Permissions**: Backup files are created with secure permissions (0600)

### S3 Storage

For S3-compatible object storage:

- **Required Fields**: Endpoint URL, bucket name, access key ID, secret access key, and storage path
- **Optional Fields**: Region
- **Encryption in transit**: The connection uses TLS only when the endpoint URL starts with `https://`
- **Temporary files**: The backup is written to the temporary directory of the system first, and removed after the upload

## Automatic Backup Scheduling

### Visual Cron Editor

Automatic backups use a visual cron editor interface that allows you to:

- **Select Frequency**: Choose from daily, weekly, or monthly schedules
- **Set Time**: Pick specific hours and minutes for backup execution
- **Preview Schedule**: View human-readable descriptions of the backup schedule

### Task Management

- **Status Tracking**: Each backup task tracks execution status (pending, success, failed)
- **Error Logging**: Failed backups include detailed error messages for troubleshooting

### Backup Retention

By default, every run of an automatic backup task adds a new backup file and old files are never deleted. Set **Backups to Keep** on a task to limit how many backups it retains:

- **Default**: `0` keeps all backups
- **Limit**: A positive number keeps only that many of the newest backups after each successful run and deletes the older ones. A backup that has an encryption key file is deleted together with its `.key` file
- **Storage**: Works for every storage type
- **Scope**: Only files that follow the task's naming scheme (`<name>_<timestamp>.zip`, or `custom_dir_<name>_<timestamp>.zip` for custom directory backups) directly inside the storage path are considered. Other files are left alone. Characters that are not allowed in file names are replaced with `_` in `<name>`
- **Shared names**: If another task writes backups with the same file names to the same storage path (for example `web prod` and `web/prod`, or a custom directory task `web` and a task named `custom_dir_web`), their backups cannot be told apart. The task then skips the cleanup and sends a warning notification until one of the tasks is renamed or moved to its own storage path
- **Renamed tasks**: Backups written before a task was renamed or moved to another storage path no longer match it and are not deleted. Remove them by hand if they are no longer needed
- **Names from before v2.4.3**: Older versions kept characters such as `:` in backup file names. Files written before v2.4.3 by a task whose name contains these characters don't match the task's naming scheme any more, so they are not deleted. Remove them by hand if they are no longer needed
- **Versioned S3 buckets**: In a bucket with versioning enabled, deleting an old backup only adds a delete marker, so the storage is freed by the bucket's lifecycle rules rather than by the cleanup
- **Failures**: If an old backup cannot be deleted, a warning is logged and the backup task itself still succeeds

Review backup source and destination permissions as part of your administrator access policy.
