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
2. Enter a name. The identifier is derived from it and names the file, for
   example `nginx-ui/auth/staff.htpasswd` in the Nginx configuration
   directory. It cannot be changed later, so renaming the file never breaks a
   site.
3. Add the users.

Nginx reads the file on every request. Adding a user, changing a password or
deleting a user applies at once, without a reload. A file without users lets
nobody in.

A username has up to 64 letters, digits and the characters `. _ @ + -`, and
starts with a letter or digit. A password has up to 128 bytes.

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
- A site that also uses an [access list](https://nginx.org/en/docs/http/ngx_http_access_module.html)
  requires both by default. See the `satisfy` directive of Nginx to require only
  one of them.
:::

## Existing Password Files

Nginx UI never changes a password file it did not create. A server or location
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
OpenWrt. Apache MD5 is much weaker against an attacker who obtained the file, so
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
are copied along. Later changes to the users are sent to the same nodes. Nodes
reload Nginx once after they receive a file.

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
