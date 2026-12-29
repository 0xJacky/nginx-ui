---
outline: [2, 3]
---

# Password Files

A password file holds the users that may sign in to a site with HTTP basic
authentication. Nginx UI manages the users, and you choose the file for a
server or a location in the site editor. Password files are listed under
**Password Files**.

## Create a Password File

1. Open **Password Files** and click **Create Password File**.
2. Enter a **Name**. The **Identifier** is derived from it and names the file, for
   example `nginx-ui/auth/staff.htpasswd` in the Nginx configuration
   directory. It cannot be changed later, so renaming the file never breaks a
   site.
3. Choose the **Password Hash**. Keep **Automatic** unless the site is also
   deployed to [nodes with another system](#password-hashes).
4. Click **Create**.
5. For each user, enter a **Username** and a **Password** and click **Add User**.

Nginx reads the file on every request. Adding a user, changing a password or
deleting a user applies at once, without a reload. A file without users lets
nobody in.

A username has up to 64 letters, digits and the characters `. _ @ + -`, and
starts with a letter or digit. A password has up to 128 bytes.

If the page marks a file as **Missing**, it was removed from the disk and Nginx
denies every visitor of the sites that use it. Adding a user creates it again.

## Delete a Password File

A password file can only be deleted when nothing uses it, because Nginx denies
every visitor when the file is missing. Nginx UI looks for uses in the sites,
disabled ones included, in `conf.d`, `snippets` and `nginx.conf`, and in every
file these include. A file that cannot be parsed counts as a use when it contains
the path of the password file. When a file cannot be read at all, Nginx UI refuses
to delete the password file. The **Used By** column lists the sites and files.

## Protect a Site

Open the site in the editor and choose the file under **Password Protection**,
then save the site.

- **On a server**, it applies to every location that does not say otherwise.
- **On a location**, you can inherit the server, ask for no password, or use
  another file.

Nginx UI adds these directives:

```nginx
auth_basic "Restricted";
auth_basic_user_file nginx-ui/auth/staff.htpasswd;
```

You can change the text in quotes in the directives. It is kept when you choose
another file.

When a server is protected, the location of the ACME challenge
(`/.well-known/acme-challenge`) stays open, so that certificates can still be
renewed.

::: warning Limits of basic authentication
- The browser sends the password with every request, so use it over HTTPS only.
- Nginx does not ask for a password where a `return` or `rewrite` directive
  answers the request, because these run before the check.
- A site that also uses an [access list](./access-lists)
  requires both by default. See the `satisfy` directive of Nginx to require only
  one of them.
:::

## Existing Password Files

Nginx UI never changes a password file it did not create. Only files in
`nginx-ui/auth` below the configuration directory of Nginx are managed; a file
with the same name in another directory is not. A server or location
that already uses one is shown as **Custom rules**. To switch to a managed file,
remove the `auth_basic` and `auth_basic_user_file` directives first.

## Password Hashes

Only hashes are stored, in the password file itself. The page and the API below
never return them, and they are not written to the audit log. The files follow
the same rules as other secret files in the configuration directory, such as
private keys: a user who may edit the configuration can open them under
**Manage Configs**, read-only service tokens cannot, and they are part of a
backup of the Nginx configuration.

Which formats Nginx can check depends on the system it runs on:

| Format | Linux (Debian, Alpine, ...) | OpenWrt | macOS | Windows |
| --- | --- | --- | --- | --- |
| SHA-512 (`$6$`) | Yes | No | No | No |
| Apache MD5 (`$apr1$`) | Yes | Yes | Yes | Yes |

**Automatic** uses SHA-512 on Linux and Apache MD5 on other systems and on
OpenWrt. What counts is the system Nginx runs on, also when Nginx UI runs in a
container and controls Nginx in another container or over SSH. Existing hashes
keep their format until the password is changed. Apache MD5 is much weaker against an attacker who obtained the file, so
use long random passwords with it.

::: danger Nodes with another system
A site and its password file are copied to nodes as they are. When one of the
nodes runs on Windows, macOS or OpenWrt, choose **Apache MD5** before you add the
users. SHA-512 passwords do not work there, and Nginx for Windows even
accepts the hash itself as the password.
:::

Bcrypt is not offered. Not every Linux system supports it, and Nginx checks the
password on every request in its worker process, so a slow hash would hold up the
other requests.

## Cluster

When a site is synchronized to other nodes, the managed password files it uses
are copied along, also those that only a file included by the site names. Later
changes to the users are sent to the same nodes. Nodes reload Nginx once after
they receive a file.

Nodes are updated in the background, so a change you see on the page may not have
reached every node yet. When a node cannot be updated, you get a notification
that names the node and the file. Until the node is updated, **removed users and
old passwords may still work there**. Nginx UI tries again after 30 seconds and
then at growing intervals for about 80 minutes, and starts over when the node
comes back online. A disabled node is updated after it is enabled again, without
a notification before that. Another notification tells you when the node is up to date.
A notification that cannot be stored because the database of Nginx UI is locked
follows once the database is free again. Nginx UI gives up after about an hour.

The retries end when Nginx UI is restarted. Synchronize the site to the node, or
change a user of the file, to send it again.

Changes are sent to the nodes of the **sites** that use the file. Nodes that only
use it in a file you deployed yourself, such as one in `conf.d`, do not receive
them. Deleting a password file does not delete the copies on the nodes, except on
a node that has missed an earlier change of the file.

## API

| Method | Path | Body |
| --- | --- | --- |
| `GET` | `/api/basic_auth_files` | |
| `POST` | `/api/basic_auth_files` | `name`, `slug`, `hash_format` |
| `POST` | `/api/basic_auth_files/:id` | `name`, `hash_format` |
| `DELETE` | `/api/basic_auth_files/:id` | |
| `POST` | `/api/basic_auth_files/:id/users` | `username`, `password` |
| `PUT` | `/api/basic_auth_files/:id/users/:username` | `password` |
| `DELETE` | `/api/basic_auth_files/:id/users/:username` | |

`hash_format` is `auto`, `sha512` or `apr1`.

Changes need an access token with the `api:write` scope.

## Related

- [Choose a protection](./protect-sites)
- [Access lists](./access-lists)
- [Nodes and namespaces](./nodes-and-namespaces)
