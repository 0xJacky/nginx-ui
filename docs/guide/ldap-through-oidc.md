# LDAP and Active Directory

Nginx UI does not talk to an LDAP server itself. To sign in with LDAP or Active Directory accounts, put an identity provider in between: it reads the directory and checks the passwords, and Nginx UI signs users in through [OpenID Connect](./config-oidc).

```mermaid
flowchart LR
  accTitle: The identity provider stands between Nginx UI and the directory
  accDescr: The browser opens Nginx UI and signs in at the identity provider. Nginx UI and the provider use OpenID Connect. Only the provider talks to LDAP or Active Directory, over LDAPS.
  B["Browser"] --> U["Nginx UI<br/>user, role"]:::ui
  B -->|"sign-in"| P["Identity provider<br/>login, MFA"]
  U <-->|"OpenID Connect"| P
  P -->|"LDAPS"| L["LDAP / AD<br/>accounts, groups"]
```

This guide uses [authentik](https://goauthentik.io). Its menu names are those of authentik 2026.11 and may differ in other versions. For something else, see [Other providers](#other-providers).

The result:

- people sign in with their directory account, and Nginx UI creates their user on the first login;
- members of the directory group `nginx-ui-admins` are [administrators](./user-roles);
- members of `nginx-ui-users` are read-only;
- everyone else is refused.

## Before you start

- Create the two groups in the directory and add the members.
- Create a service account that may read the users and groups. Reading is enough.
- Keep at least one local administrator with a password in Nginx UI. It is your way in when the directory or the provider is down.
- Check that the Nginx UI server can reach the provider, and that the provider can reach the directory.

The examples use `authentik.example.com`, `nginx-ui.example.com` and the domain `example.com`.

## 1. Connect authentik to the directory

In the admin interface open **Directory** > **Federation and Social login**, create a source and choose **LDAP Source**. Turn on **Sync users** and **Sync groups**.

### Active Directory

| Field | Value |
|---|---|
| Server URI | `ldaps://dc1.example.com` |
| TLS Verification Certificate | The CA of the domain. While it is empty, the certificate is not checked |
| Bind CN | `authentik@example.com` |
| Base DN | `DC=example,DC=com` |
| User Property Mappings | All that start with `authentik default LDAP` and `authentik default Active Directory` |
| Group Property Mappings | `authentik default LDAP Mapping: Name` |
| User object filter | `(&(objectClass=user)(!(objectClass=computer)))` |
| Group object filter | `(objectClass=group)` |
| Lookup using a user attribute | On |
| Group membership field | `memberOf:1.2.840.113556.1.4.1941:` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `objectSid` |

The long number in the membership field makes Active Directory resolve nested groups. Someone in a group that is itself a member of `nginx-ui-admins` therefore becomes an administrator too.

Do not use the primary group of the accounts, usually `Domain Users`: Active Directory does not list it in `memberOf`.

### OpenLDAP

The values depend on the schema of your directory. For groups of the class `groupOfNames`, whose `member` attribute holds the DN of each user, start with:

| Field | Value |
|---|---|
| Server URI | `ldaps://ldap.example.com` |
| Bind CN | `cn=authentik,ou=services,dc=example,dc=com` |
| Base DN | `dc=example,dc=com` |
| User Property Mappings | All that start with `authentik default LDAP` and `authentik default OpenLDAP` |
| Group Property Mappings | `authentik default OpenLDAP Mapping: cn` |
| User object filter | `(objectClass=inetOrgPerson)` |
| Group object filter | `(objectClass=groupOfNames)` |
| Lookup using a user attribute | Off |
| Group membership field | `member` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `entryUUID` |

With `posixGroup` groups, which list user names in `memberUid`, follow the [authentik LDAP documentation](https://docs.goauthentik.io/users-sources/sources/protocols/ldap/) on `memberUid`.

### Passwords and removed accounts

- In **Flows and Stages** > **Stages**, open the password stage of your login flow and make sure that **User database + LDAP password** is selected. authentik then checks each password against the directory.
- Turn on **Delete Not Found Objects** so that accounts removed from the directory also disappear from authentik.

### Check the result

Run the sync from the **Sync** tab of the source. Then open **Directory** > **Users**, choose a member of `nginx-ui-admins` and check two things:

- the username is the one you expect, for example the `sAMAccountName`;
- the group is listed, with exactly the name you will write in the Nginx UI settings.

Continue only when both are right. Everything that follows depends on the group names.

## 2. Create the application in authentik

Open **Applications** > **Applications** and select **New Application**.

1. **Application**: name it `Nginx UI`. The slug, here `nginx-ui`, becomes part of the issuer URL.
2. **Provider type**: OAuth2/OpenID Connect.
3. **Provider**:
   - Note the **Client ID** and the **Client Secret**.
   - Add the **Redirect URI** `https://nginx-ui.example.com/` with the type `Strict`. It is the root of Nginx UI, with the slash at the end.
   - Select a **Signing Key**. Without one authentik signs with the client secret, and Nginx UI refuses such tokens.
   - In the advanced settings, keep **Include claims in id_token** on. Nginx UI reads the groups from the ID token.
   - Keep the **Subject mode**, and do not change it later: Nginx UI recognizes created users by this identifier.
4. **Bindings**, optional: bind the two groups with the policy engine mode `Any`, so authentik already turns everyone else away. Without bindings every authentik user may open the application, and Nginx UI alone refuses them.

The default `profile` scope sends the names of the user's groups in the `groups` claim. No extra mapping is needed.

## 3. Configure Nginx UI

Add this to `app.ini` and restart Nginx UI:

```ini
[oidc]
ClientId       = <client-id>
ClientSecret   = <client-secret>
Endpoint       = https://authentik.example.com/application/o/nginx-ui/
RedirectUri    = https://nginx-ui.example.com/
Identifier     = preferred_username
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

- `Endpoint` must equal the issuer of authentik character by character, including the slash at the end.
- With `Identifier = preferred_username`, Nginx UI users are named like the authentik users.
- Do not use `email` as the Identifier without a reason: since version 2025.10 authentik marks email addresses as not verified by default, and Nginx UI refuses those.

::: warning Usernames must not be editable
Users you added to Nginx UI yourself are matched by their name. If people could rename their authentik account, one of them could take the name of such a user, for example `admin`, and sign in as that user. authentik does not let users change their username unless you turn on **Allow users to change username** in its system settings. Leave it off.
:::

The settings are explained in [Creating users on the first login](./config-oidc#creating-users-on-the-first-login). They can also be set with [environment variables](./env).

## 4. Try it

Use a private window for each account, so that an existing login does not get in the way.

| Sign in as | Expected |
|---|---|
| A member of `nginx-ui-admins` | A new user with the role Administrator in **Manage Users** |
| A member of `nginx-ui-users` | A new user with the role Read-only |
| Someone in neither group | Refused, and no user is created |
| The local administrator, with the password | Works as before |

## Day to day

| Change in the directory | Effect in Nginx UI |
|---|---|
| Account added to a group | Has access after the next sync in authentik, from its next login |
| Moved between the two groups | The role changes at the first login after the next sync |
| Removed from both groups | The first login after the next sync is refused |
| Password changed | Applies to the next login |
| Account disabled or deleted | No new login once authentik knows. Open Nginx UI sessions go on |

Nginx UI asks the provider only at login. An open session lasts up to 24 hours, and access tokens last until they expire. **When someone has to lose access at once, delete the user in Nginx UI** as well as in the directory: this ends the sessions and the tokens, and you can restore the user from the trash. To keep the user in the list, [disable](./users#disable-a-user) it instead.

Second factors belong to authentik in this setup, unless you turn on [MFARequiredForSSO](./config-auth#mfarequiredforsso).

## Users you already have

Users that existed before keep their password and role. If the name matches the authentik username, the person can sign in both ways, but the groups do not change the role of such a user.

To let the groups take over, delete the user, delete it from the trash as well, and let the person sign in again. The new user starts without the access tokens, passkeys and other personal settings of the old one. Do not do this with the local administrator you keep for emergencies.

## When it does not work

| Symptom | Likely cause |
|---|---|
| The login page has no **OIDC Login** button | `ClientId`, `Endpoint` or `RedirectUri` is empty, or Nginx UI cannot use the endpoint. The log says why |
| The log says that the issuer URL did not match | `Endpoint` differs from the issuer, often only in the slash at the end |
| The log says that the token uses an unsupported algorithm | No signing key is selected in the authentik provider |
| authentik reports a redirect URI error | `RedirectUri` and the URI in authentik differ |
| "Your account is not in a group that may use Nginx UI", although it is | The group name differs, the source has not been synced since the change, or the groups are missing in the ID token |
| "This Nginx UI user was deleted" | A user in the trash keeps its name. [Restore](./users#delete-or-recover-a-user) it, or delete it permanently |

To see what Nginx UI receives, use the preview of the provider in authentik, or decode an ID token, and look for `groups` and `preferred_username`.

## Other providers

Any OpenID Connect provider that can read your directory works if it

- signs ID tokens with a key it publishes, for example RS256;
- puts the groups in the **ID token**, as a list of strings in a top-level claim. Nginx UI does not read the UserInfo endpoint;
- has a stable `sub` for every account;
- sends a username that people cannot change themselves, if you use it as the Identifier.

Set `GroupsClaim` to the name of that claim, and write the groups exactly as the provider sends them. Depending on the provider this is a plain name, a path such as `/nginx-ui-admins`, an identifier, or a full DN. In a DN, write each comma as `\,`:

```ini
AdminGroups = cn=nginx-ui-admins\,ou=groups\,dc=example\,dc=com
```

If the provider needs an extra scope to send the groups, add it to [Scopes](./config-oidc#scopes).
