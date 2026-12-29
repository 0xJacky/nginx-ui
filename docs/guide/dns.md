# DNS

Manage the DNS records of your domains from Nginx UI, keep records in step with a changing IP address, and store the provider credentials that DNS-01 certificates use.

Changes need the administrator role. An account with two-factor authentication confirms them with a second factor first. [Read-only users](./user-roles) can look at the credentials, without their secrets, and at the domains.

## What each provider supports

A credential can serve two independent purposes. The hint below **DNS Provider** in the credential form says which ones apply to the selected provider.

| Provider | Records, DDNS and site links | DNS-01 certificates |
| --- | --- | --- |
| Alibaba Cloud DNS, Azure DNS, Cloudflare, Huawei Cloud, Tencent Cloud DNS | Built in | With the DNS-01 plugin |
| Other providers of the DNS-01 plugin | No | With the DNS-01 plugin |
| Providers of a plugin with the `dns.records` capability (v3.5.0 or later) | With that plugin | Only if the plugin also offers DNS-01 |

These features differ between the built-in providers:

| Feature | Available for |
| --- | --- |
| **Resolution Line** | Alibaba Cloud DNS, Huawei Cloud, Tencent Cloud DNS |
| **Proxied** and **Comment** | Cloudflare |

### DNS-01 plugin

Since v3.0.0, the DNS-01 challenge is provided by the official plugin `com.nginxui.dns01`. Without it, the credential form only offers the providers with record management, and DNS-01 certificates cannot be issued or renewed.

The official Docker image includes the plugin. Elsewhere, select **Install DNS-01 plugin** in the notice of the credential or certificate form, or install it in **System** > **Plugins**. When a certificate already uses DNS-01 and the plugin is missing, Nginx UI installs it at startup or within a day, if the [marketplace requests](./config-plugin#marketplace-requests) are allowed or the package is available offline. See [DNS-01 plugin](./config-plugin#dns-01-plugin).

## Add a credential

1. Create an API key or token at your DNS provider that may edit the records of the domain. For Cloudflare, the token needs the DNS edit permission and the zone read permission.
2. Open **DNS** > **Credentials** and add a credential.
3. Enter a **Name** and select the **DNS Provider**.
4. If the provider offers several, select a **Sign-in method**.
5. Fill in the fields. **Advanced Settings** holds optional values, such as the time to wait for a record to become visible.
6. Save.

Credentials are stored encrypted. When you switch a credential to another provider, only the values that the new provider also uses are kept.

If another plugin takes over a provider, Nginx UI asks you to confirm the new owner when you edit the credential. Confirm only if you trust that plugin with the stored values.

## Add a domain

A domain entry is only needed for records, DDNS and site links. DNS-01 certificates use the credential directly.

1. Open **DNS** > **DNS Domains** and add a domain.
2. Enter the **DNS Zone**, such as `example.com`. Add names like `www.example.com` later as records.
3. Select the **Provider** and the **Credential**.
4. Save.

Deleting a domain removes it from Nginx UI. The zone and its records stay at the provider.

## Manage records

1. In **DNS** > **DNS Domains**, select **Manage Records** in the row of the domain.
2. Select **Add Record**, or **Edit** in the row of a record.
3. Choose the **Type**: A, AAAA, CNAME, TXT, MX, NS, SRV or CAA.
4. Enter the **Name**, with `@` for the domain itself, the **Value** and the **TTL**. MX and SRV records also have a **Priority**, SRV records a **Weight**.
5. Save.

::: warning
Changes and deletions take effect at the provider at once.
:::

Two providers restrict edits. Huawei Cloud cannot change the resolution line of an existing record. Azure DNS cannot rename a record or change its type: delete it and create a new one.

## Manage the same record on several domains

A group applies one record to several domains, also at different providers.

1. Open **DNS** > **Groups** and select **Create group**.
2. Enter a **Group name** and select at least two domains.
3. Select **Manage records** in the row of the group.
4. Select **Add group record**, or **Edit and sync** for an existing one.
5. Fill in the record and select the target domains. Settings that only one provider has are under **Provider-specific settings**.
6. Select **Preview changes**, check the action for each domain, then select **Apply changes**.
7. If some domains fail, select **Retry failed** in the results.

| Status | Meaning |
| --- | --- |
| **Synced** | Every domain has the record with the same values. |
| **Different values** | At least one domain has other values. |
| **Missing records** | At least one domain does not have the record. |
| **Multiple matches** | A domain has several records with this name and type. Nginx UI does not change them. |
| **Incomplete** | The records of a domain could not be loaded. |

Changes are applied domain by domain and cannot be rolled back together. They run once: a group does not keep the records in sync afterwards.

Groups are stored in your browser, separately for each user and node. Other people and other browsers do not see them. Deleting a group does not change any record.

## Update records when your IP address changes

DDNS sets A and AAAA records to the public IP address of the server.

1. Add the domain in **DNS** > **DNS Domains**.
2. Open **DNS** > **DDNS** and select **Configure** in the row of the domain.
3. Turn on **Enable DDNS**.
4. Select the **IP Version**.
5. Select the **Records to update**. For `home.example.com`, select the `home` record of `example.com`.
6. Set **Interval (seconds)**: at least `60`, `300` by default.
7. Save.

The list shows the last run, the addresses it found and the last error. Nginx UI asks public services for its address, so the server needs outgoing HTTPS access.

### Clean up conflicting records

With **IPv4 then IPv6** or **IPv6 then IPv4**, the switch **Clean up conflicting records** is available and on by default. It only affects names whose A and AAAA records are all selected:

- When you save, the missing A or AAAA record of such a name is created. A selected record is deleted if the server has no address of that IP version.
- Later, all selected records of an IP version are deleted when its address could not be detected for one hour.

Records you leave unselected are never changed. Turn the switch off to only update the selected records.

::: warning
Turn the switch off if one of the IP versions is unreliable. Records that were deleted are not created again until you save the configuration.
:::

## Link a site to DNS records

Link a site to the records that point to it, and the site editor warns you when one of them is deleted at the provider.

1. Open the site and select the **DNS** tab on the right.
2. Select the **DNS Domain**.
3. Select existing records, or turn on **Create new DNS record** and enter the target.
4. Save the site.

A new record is created at the provider at once. The names of linked records are added to `server_name` when they are missing. For the exact rules, see [Link a site to DNS records](./config-cert#link-a-site-to-dns-records).

## Troubleshooting

| Problem | What to do |
| --- | --- |
| The provider is missing in the credential form | Install and enable the [DNS-01 plugin](#dns-01-plugin). |
| The provider is missing in the domain form | It has no record management, see [What each provider supports](#what-each-provider-supports). |
| `DNS credential not found` | The credential of the domain was deleted. Edit the domain and select another one. |
| `Domain already exists for this credential` | The same zone is already registered with this credential. Use the existing entry. |
| `DDNS cannot detect a public IP to create records` | Allow outgoing HTTPS from the server, and select an IP version it has. |
| `record … missing` in the DDNS list | The record was deleted at the provider. Open **Configure** and select the records again. |
| A DNS-01 certificate fails because the zone is not found | Your network answers with an internal DNS zone. Set public resolvers in the plugin, see [Recursive DNS servers](./config-plugin#recursive-dns-servers). |

## Related

- [Certificates](./certificates)
- [Certificate settings](./config-cert)
- [Plugins](./plugins)
- [Sites](./sites)
