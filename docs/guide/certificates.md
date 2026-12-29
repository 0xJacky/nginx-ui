# Certificates

Issue, import, renew and distribute the TLS certificates your sites and streams use. All tasks on this page start in **Certificates** > **Certificates List** unless stated otherwise.

To give one site HTTPS, start from the [site editor](./sites) instead: it issues the certificate and changes the site configuration in one run. Use this page for certificates that several sites share, wildcard certificates, and certificates from other sources.

Changes need the administrator role. An account with two-factor authentication confirms them with a second factor first. [Read-only users](./user-roles) see the list and the deploy targets.

```mermaid
flowchart LR
  accTitle: Where a certificate goes
  accDescr: Nginx UI gets the certificate from a certificate authority over ACME. It writes the files for the local Nginx, sends them to sync nodes, and can push them to a deploy target such as a CDN through a plugin.
  CA["Certificate authority"] <-->|"ACME"| U["Nginx UI"]:::ui
  U -->|"files, reload"| N["Local Nginx"]
  U -->|"sync"| R["Other nodes"]
  U -->|"plugin"| T["Deploy target, such as a CDN"]
```

## Choose a method

| Method | Use it when | Needs | Renewed by Nginx UI |
| --- | --- | --- | --- |
| HTTP-01 | The domains point to this server, or you need a certificate for a public IP address | Port 80 reachable by the certificate authority (CA) | Yes |
| DNS-01 | You need a wildcard certificate, or port 80 is not reachable | A [DNS credential](./dns#add-a-credential) and the [DNS-01 plugin](./dns#dns-01-plugin) | Yes |
| Self-signed | Internal services and tests | Clients that trust the certificate | Yes |
| Import | You have the files from another CA or tool | A certificate file and its private key | No |
| Discover | The files are already in the `ssl` directory of Nginx | Separate certificate and key files | No |

A certificate can hold several names. One certificate cannot hold both wildcard names and IP addresses, and IP addresses only work with HTTP-01.

## Add an ACME user

Certificates are requested with an ACME account. Without a choice, Nginx UI uses **System Initial User**, which it registers from [`Email`](./config-cert#email) and [`CADir`](./config-cert#cadir). Add another account to use a different CA:

1. Open **Certificates** > **ACME User** and add a user.
2. Enter **Name** and **Email**.
3. Select or enter the **CA Dir**. The list offers Let's Encrypt, ZeroSSL, Google Trust Services and a local Pebble server. Leave it blank for the default CA.
4. Fill in **EAB Key ID** and **EAB HMAC Key** if the CA requires external account binding, such as ZeroSSL.
5. Set **Proxy** if the CA is only reachable through an HTTP proxy.
6. Save. Nginx UI registers the account at the CA, and **Status** shows **Valid**.

Changing the email or the CA directory registers a new account. Use **Register** in the edit form to register again.

::: tip
Test a new setup with the Let's Encrypt Staging directory. Failed attempts then do not count against the production rate limits.
:::

## Issue a certificate

1. Select **Issue certificate**.
2. Set **Certificate Type** to **Custom Domains Certificate** and add the domains.
3. Choose the **Challenge Method**:
   - **DNS01**: select a **DNS Credential**. All domains must belong to the same DNS provider.
   - **HTTP01**: every domain must resolve to this server, and its `server` block on port 80 must pass `/.well-known/acme-challenge/` to the [HTTP challenge port](./config-cert#httpchallengeport) (`9180` by default).
4. Choose the **Key Type**. New certificates use `EC384` by default.
5. Select an **ACME User**, or leave it empty for the default one.
6. Change the **Certificate options** if you need them, see below.
7. Select **Next**. The dialog shows the log until the certificate is issued.

| Option | Effect |
| --- | --- |
| **OCSP Must Staple** | Asks for the OCSP Must-Staple extension. Off and locked for Let's Encrypt, which rejects such requests. |
| **Enable Common Name** | Fills the Common Name field, for private CAs that still require it. |
| **Revoke Old Certificate** | Revokes the previous certificate once the new one is in place. |

The files are stored in the Nginx configuration directory as `ssl/<domains>_<key type>/fullchain.cer` and `private.key`. No site uses the new certificate yet. Open the site and select it with **Change Certificate**, or [replace the certificate on several sites](#replace-a-certificate-on-several-sites).

### Issue a wildcard certificate

1. [Add a DNS credential](./dns#add-a-credential) for the provider that hosts the domain.
2. Select **Issue certificate** and keep **Wildcard Certificate**.
3. Enter the domain without `*.`, such as `example.com`. The certificate covers `*.example.com` and `example.com`.
4. Keep **DNS01**, select the **DNS Credential**, then select **Next**.

### Issue a DNS-01 certificate for a node

When a [node](./nodes-and-namespaces) is selected, **DNS Validation** decides who validates the domain:

| Choice | Effect |
| --- | --- |
| **On the main node** (default) | The main node uses its own DNS credentials, sends the certificate to the node and keeps renewing it. The node needs no plugin. |
| **On this node** | The node uses its own credentials and plugin, and renews the certificate itself. |

The main node lists a certificate it issued this way with a **For** tag that names the node.

## Create a self-signed certificate

1. Select **Issue certificate** and set **Certificate Type** to **Self-signed Certificate**.
2. Enter a **Name** and at least one domain or IP address.
3. Set **Key Type** and **Valid For (days)**: 1 to 3650, `365` by default. Some browsers reject certificates valid for more than 398 days.
4. Select nodes under **Sync to** if other nodes need the certificate.
5. Select **Generate**.

When you edit the certificate later, it is signed again with the same private key, in the same files.

## Import a certificate

1. Select **Import** and enter a **Name**.
2. Provide the contents: select **Import from ZIP**, upload the two files, or paste the PEM text. A ZIP archive or a file can be up to 5 MB. Nginx UI finds the matching pair in an archive and adds missing intermediate certificates it contains.
3. Check **SSL Certificate Path** and **SSL Certificate Key Path**. Both must be inside the Nginx configuration directory. For uploaded files, Nginx UI suggests a directory below `ssl`.
4. Save.

To register files that already exist, enter their paths and leave the contents blank.

An imported certificate does not renew. To replace it, open it, select **Show contents**, paste the new certificate and key, and save. Then reload Nginx, because saving an imported certificate does not reload it.

## Discover certificates on disk

1. Select **Discover**. Nginx UI scans the `ssl` directory of Nginx, including subdirectories, for certificate and key pairs it does not manage yet.
2. Select the certificates and choose **Import selected**.

The files stay where they are. A single PEM file that holds both the certificate and the key is [not detected](./config-cert#certificate-discovery). On the command line, `nginx-ui cert scan` imports every pair it finds.

## Renewal

ACME and self-signed certificates renew automatically. Nginx UI checks every 30 minutes and renews a certificate when 30 days of validity or less remain. Change this with [`RenewalInterval`](./config-cert#certrenewalinterval) or [`RenewAfterIssuanceDays`](./config-cert#renewafterissuancedays).

- A renewal writes over the same files and reloads Nginx, so sites need no change.
- A certificate valid for 10 days or less follows the schedule its CA suggests, or renews at half of its lifetime.
- A failed renewal is tried again after 12 hours, and a notification reports the reason.
- Disabling a site pauses the renewal of its certificate. Enabling the site resumes it.

Open a certificate to control its renewal:

- **Auto renewal** turns automatic renewal on or off for an ACME certificate.
- **Renew now** saves the form and requests a new certificate at once.
- **Last renewal** shows the result and the log of the last attempt.

## Read the status

| Status | Meaning |
| --- | --- |
| **Valid** | Renews automatically or is synced from another node, and is not close to expiry. |
| **Expires in … days** | 30 days or less remain. A certificate valid for 60 days or less is only marked when its renewal is overdue. |
| **Expired** | The certificate is no longer valid. |
| **Renewal failed** / **Issuance failed** | The last attempt failed. Point at the status to see why. |
| **Issuing...** | An attempt is running. |
| **Not issued yet** | There is no readable certificate file. |
| **Managed manually** | Nginx UI does not renew it. |

The filters above the list select **Expiring soon**, **Renewal failed**, **Expired** and **Needs action**. The last one lists certificates affected by a CA change, see the [migration guide](./cert-migration). **Used By** shows the sites and streams that load a certificate.

Nginx UI checks the expiry every 6 hours. It sends a [notification](./notifications) 14, 7, 3 and 1 days before a certificate expires, and once it has expired. For an ACME certificate that renews automatically, it stays quiet until the renewal is overdue.

## Sync a certificate to nodes

1. Open the certificate and choose **Select nodes** under **Sync to other nodes**.
2. Select the nodes and save.

The certificate is sent at once, and again after every renewal. Each node stores it under the same paths, tests its configuration and reloads Nginx. The files must be inside the Nginx configuration directory.

You do not need this for a certificate that a synced site or stream loads: it goes to the sync nodes of that site or stream anyway. Disabled nodes are skipped. A synced certificate shows **Synced from another node** on the receiving node and is not renewed there.

## Deploy to external targets

A deploy target sends certificates to a service outside Nginx, such as a CDN. The target types come from [plugins](./plugins) with the `cert.deploy` capability.

1. Install and enable a plugin that offers a target type.
2. Open **Certificates** > **Deploy Targets** and add a target.
3. Enter a **Name**, select the **Target Type** and fill in its fields.
4. Select one **Certificate**, or keep **All certificates**.
5. Select **Dry Run** to check the target without changing anything.
6. Save, and make sure **Status** is on.

Nginx UI pushes an ACME certificate after every issuance and renewal. A failed push is tried again after 30 seconds, 2 minutes and 10 minutes, then a notification reports it. Self-signed and imported certificates are not pushed on their own: use **Deploy Now**, which makes one attempt. **History** shows the last 20 results for each certificate.

::: warning
A push hands the private key to the plugin and to the target. Only add targets you trust with it.
:::

## Replace a certificate on several sites

This needs v3.5.0 or later. Use it to move sites and streams to a certificate with other files, such as one with a new key type.

1. In the row of the new certificate, open **More actions** (**⋯**) and select **Replace on sites/streams**.
2. Select the sites and streams.
3. Select **Review changes**, check them, then select **Replace**.

All files change together. If the configuration test or the reload fails, every file gets its previous content back. For rows that cannot be selected and other details, see [Replacing a certificate on several sites](./cert-migration#replace-on-sites).

## Download or delete a certificate

Open the certificate and select **Download** to get the certificate, the private key or a PFX file. Several files arrive as one ZIP archive.

To delete it:

1. Check in **Used By** that no site or stream loads it.
2. Open the certificate, then **More actions** (**⋯**) > **Delete**.
3. Select **Revoke this certificate** if the key was exposed, and type the confirmation word. This is offered for ACME certificates whose automatic renewal is on or paused.
4. Confirm.

::: warning
A revocation cannot be undone, and clients can reject the certificate wherever it is still used.
:::

Deleting removes the certificate from the list. The files on disk stay, except those of a self-signed certificate, which are deleted from the `ssl` directory. For a certificate issued for a node, you choose whether its files on the node are deleted too.

## Troubleshooting

When an HTTP-01 or DNS-01 request fails, the dialog explains the likely cause above the log.

| Problem | What to do |
| --- | --- |
| The CA cannot connect to port 80 | Open TCP port 80 in the firewall or security group, and forward it to this server. |
| The domain does not resolve, or points to another server | Create or correct the A and AAAA records. Behind NAT or a CDN, forward port 80 to this server. |
| The challenge file is not served | Route `/.well-known/acme-challenge/` to the challenge port in the `server` block for this domain. If port 80 redirects to HTTPS, add the route to the HTTPS block too. |
| `HTTP-01 challenge port … is unavailable` | Another process uses the port. Stop it or change [`HTTPChallengePort`](./config-cert#httpchallengeport), then update the route. |
| A CAA record forbids the CA | Add a CAA `issue` record for the CA, or remove the restrictive record. |
| The rate limit is reached | Wait for the retry time. Test further changes with the staging directory. |
| `no DNS-01 provider for …` | Install and enable the [DNS-01 plugin](./dns#dns-01-plugin). Waiting renewals start once it is installed. |
| `no certificate email is configured for the default ACME user` | Set [`Email`](./config-cert#email), or select an ACME user. |
| `cert path is not under the nginx conf dir` | Store the files inside the Nginx configuration directory. |
| `certificate and private key do not match` | Import the key that belongs to the certificate. |

A failed first issuance is not repeated automatically. Fix the cause, then select **Retry** in the list.

## Related

- [DNS](./dns): credentials, records and dynamic DNS
- [Certificate settings](./config-cert)
- [Certificate migration guide](./cert-migration)
- [Command line](./cli)
- [MCP certificate management](./mcp-certificate)
