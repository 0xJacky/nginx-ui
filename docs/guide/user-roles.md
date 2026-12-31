# User Roles

Every user has one of two roles, available since `v3.3.0`:

| Role | What it may do |
|---|---|
| Administrator | Everything, including changing the Nginx configuration and opening a terminal on the host |
| Read-only | Look at the configuration and the status, and manage their own account |

Set the role in **Manage Users**, see [Users and sign-in](./users#change-a-user). Users that existed before roles were introduced are administrators, and so is a user created through the API without a role.

## What a read-only user can do

A read-only user sees what an [access token](./cli#create-an-access-token) with the `api:read` scope sees:

- sites, streams, configuration files, certificates, DNS records, nodes and settings, with stored secrets such as private keys and credentials hidden, also the password in the address of a proxy or a plugin catalog, or in one that a message of a plugin or a synchronization quotes, of which only the scheme, host and port are shown;
- the dashboards, new lines of the Nginx logs as they are written, with the values of credential parameters such as `token`, and of the `code` and `state` of a single sign-on login, replaced, notifications and the list of users;
- the totals, trends, clients, blocks and rankings of traffic inspection, but not single requests, findings or exports, and nothing about paths and user agents: only administrators can rank them or filter by them;
- the same on the other nodes of a cluster, within the limits of a read-only token there.

They manage their own password, two-factor methods, passkeys, language and access tokens. They cannot change their username.

They cannot change anything else. This also covers the terminal, the AI assistant, reloading Nginx, backups, updates, revealing stored secrets, and the functions of plugins. Older log lines, the structured log view and its analytics, and the logs of plugins are not available either.

::: warning
Read-only does not mean harmless. The configuration can show internal addresses, and logs can contain personal data. A log format that writes a credential without the name of its parameter cannot be redacted. The same values are replaced for an administrator who follows the live log of another node. Give the role only to people who may see both.
:::

The server checks the role on every request. The web interface only hides what would be refused.

## Access tokens

- A read-only user can create tokens with the `api:read` and `mcp:read` scopes, and sees and manages only their own. A token never reaches more than its creator.
- When an administrator becomes read-only, their tokens with a write scope are revoked. They stay revoked if the user becomes an administrator again.

## Changing a role

- A change applies at once, also to sessions that are already open. Open terminals and live connections of the user are closed, including those opened with an access token the user created.
- At least one enabled administrator always remains. Demoting, disabling or deleting the last one is refused. This check does not look at whether that administrator can sign in: one created by OIDC is refused at the next OIDC login after leaving all of its groups, and has no password unless an administrator set one, see [AdminGroups](./config-oidc#admingroups).
- If nobody can sign in as an administrator any more, [`reset-password`](./reset-password) makes the initial user an enabled administrator with a new password.
- Users created at an OIDC login get their role from their groups, see [AdminGroups](./config-oidc#admingroups).

## Things to know

- **Nodes.** Another node trusts this instance, not the person behind it. The role is checked here, before a request is passed on. Users of the other node are separate accounts with their own roles.
- **Downgrading.** A version without roles treats every user as an administrator. [Disable](./users#disable-a-user) or delete read-only users before you downgrade.

## Related

- [Users and sign-in](./users)
- [MFA policy and recovery](./mfa)
- [OIDC](./config-oidc)
- [Command Line Interface](./cli)
