# Cert

These options belong to the `[cert]` section of `app.ini` and are shown in **Preference** > **Cert**. For the tasks around
certificates and DNS, see [Certificates](./certificates) and [DNS](./dns).

## Email

- Version：`>= v2.0.0-beta.37`
- Type: `string`

The contact address of the default ACME account, **System Initial User**. Nginx UI registers this account with the CA
in [`CADir`](#cadir) at startup, or when a certificate is first requested. It is used for every certificate that
has no [ACME user](./certificates#add-an-acme-user) of its own. Without an address, such a certificate cannot be issued.

The setup page of a new installation fills in this option. The web interface shows it, but you can only change it in
`app.ini` or with the environment variable `NGINX_UI_CERT_EMAIL`.

## CADir
- Type: `string`
- Version：`>= v2.0.0-beta.37`

When applying for a Let's Encrypt certificate, we use the default CA address of Let's Encrypt. If you need to debug or
obtain certificates from other providers, you can set CADir to their address.

::: tip
Please note that the address provided by
CADir needs to comply with the `RFC 8555` standard.
:::

## RecursiveNameservers

- Version：`>= v2.0.0-beta.37`
- Type: `[]string`
- Example: `8.8.8.8:53,1.1.1.1:53`

This option is used to set the recursive nameservers used by
Nginx UI in the DNS challenge step of applying for a certificate.
If this option is not configured, Nginx UI will use the nameservers settings of the operating system.

::: warning Deprecated in v3.0.0
The DNS-01 propagation check moved into the [DNS-01 plugin](#dns-01-challenge), which has a setting of its own. When the
plugin is installed on a node for the first time, the value of this option is copied into the plugin settings. Change
it there afterwards. The option is no longer shown in the web interface.
:::


## CertRenewalInterval

- Version：`>= v2.0.0-beta.37`
- Type: `int`
- Default value: `30`
- Valid range: `1-90`

This option sets the certificate's remaining-validity threshold for automatic renewal. Nginx UI attempts renewal when
the remaining validity is less than or equal to the configured number of days. The certificate worker checks every
30 minutes, but a check does not issue a new certificate before the threshold is reached. Set
[`RenewAfterIssuanceDays`](#renewafterissuancedays) as well to renew a fixed number of days after issuance.

A failed renewal is tried again after 12 hours. When an internal error stops an issuance or a renewal after the new files
were saved, the certificate is shown as failed. If its automatic renewal is on, the next try only loads the files into Nginx and sends them to the
nodes, without a new order.

A failed issuance that you started yourself does not stop the automatic renewal of a certificate that you already
have. It is renewed when it is due, at the earliest 12 hours after the failed attempt, with the settings of your last
attempt (domains, challenge method, DNS credential and ACME account). Check those settings when an attempt failed because
of them, for example after adding a domain that does not point to this server yet. The certificate shows as failed until
a renewal or an issuance succeeds. Issuing a certificate turns its automatic renewal on, even when the attempt fails; only the re-issue that follows an advisory fix leaves it
as it was.

Nginx UI only renews such a certificate when its certificate and key files are in place, belong together, and still hold
the certificate Nginx UI issued, and when that certificate has not been expired for more than 30 days. Otherwise it waits
until you issue it again. That includes a first issuance that failed, so there is no certificate yet, and a certificate
that you uploaded, imported or replaced yourself, which a failed attempt does not renew over.

With **Revoke Old Certificate** turned on, the replaced certificate is revoked once the new one is in place. When that
fails, the new certificate still counts as issued or renewed, and a warning tells you that the old one may stay valid until it
expires. Nginx UI does not try to revoke it again.

The key in `app.ini` is `RenewalInterval`. The name is retained for configuration compatibility. Existing configured values
are preserved and are interpreted as days of remaining validity after upgrading.

For short-lived ACME certificates, Nginx UI uses the server-provided ACME Renewal Information (ARI) schedule when
available. If ARI is unavailable, or if the configured threshold is not shorter than the certificate lifetime, Nginx UI
uses the midpoint of the certificate lifetime to avoid an immediate renewal loop.

Keep the threshold at most half of the certificate lifetime. Let's Encrypt shortens its default lifetime to 64 days on
2027-02-10 and to 45 days on 2028-02-16, and Nginx UI reports a threshold that is too long for an upcoming lifetime; see
[Certificate Migration Guide](./cert-migration.md#renewal-interval-too-long).

## RenewAfterIssuanceDays

- Version：`>= v3.5.0`
- Type: `int`
- Default value: `0` (off)
- Valid range: `0-365`

This option also renews a certificate a fixed number of days after it was issued. With a value other than `0`, a
certificate renews as soon as either condition is met: its remaining validity reaches
[`RenewalInterval`](#certrenewalinterval), or this many days have passed since it was issued. With `15`, for example, a
certificate renews on day 15 whether it is valid for 90, 64 or 45 days, so a new default lifetime of the CA needs no
change on your nodes.

- It applies to ACME and self-signed certificates with automatic renewal. Certificates that were imported, uploaded or
  synced from another node are never renewed by Nginx UI.
- Certificates valid for 10 days or less keep their own schedule, and a value that is not shorter than the certificate
  lifetime has no effect. In both cases the rules of `RenewalInterval` decide.
- The days count from the start of the certificate's validity, or from its last successful issuance by Nginx UI when that
  is later. A CA that backdates its certificates therefore cannot make a new certificate due at once.
- A failed renewal is tried again after 12 hours, as usual.
- Turning the option on renews every certificate that is already older than the configured days at the next check, within
  30 minutes.
- An ACME certificate that renews within 21 days of its issuance usually keeps its private key.

Every value from 1 is accepted, but frequent renewals run into the rate limits of the CA. Let's Encrypt issues at most 5
certificates for the same domains in 7 days, so Nginx UI reports a value below 7; see
[Certificate Migration Guide](./cert-migration.md#renew-after-issuance-too-short).

## HTTPChallengePort

- Version：`>= v2.0.0-beta.37`
- Type: `int`
- Default: `9180`

The port on which Nginx UI answers HTTP-01 challenges while a certificate is issued. The CA requests
`/.well-known/acme-challenge/` on port 80 of the domain, and Nginx has to pass these requests to this port. When you change
the port, update the `proxy_pass` of that location in your sites too.

The value must be a port number between 1 and 65535. Nginx UI uses `9180` instead of a value that is not one.

## Certificate Discovery

When importing deployed certificates, automatic discovery scans the configured Nginx `ssl` directory for directories
that contain separate certificate and private key files, such as `fullchain.pem` and `privkey.pem`.

Combined certificate and private key single-PEM files are not auto-detected. Split them into separate certificate and
key files before using discovery.

## DNS Domain Management

- Version：`>= v2.3.0`
- Supported providers: Alibaba Cloud DNS, Azure DNS, Cloudflare, Huawei Cloud DNS, Tencent Cloud DNS. Since v3.5.0, a
  plugin with the `dns.records` capability can add more.

Register a DNS domain in **DNS** > **DNS Domains** and bind it to a DNS credential to list, create, update and delete its
records. Nginx UI calls the API of the provider directly. A registered domain is not needed to issue certificates: a DNS-01
certificate uses the credential itself. See [DNS](./dns) for the steps.

The credential needs the permission to edit DNS records at the provider.

## Link a Site to DNS Records

A site can be linked to the `A`, `AAAA` and `CNAME` records of one registered DNS domain. The link shows in the site editor
which records belong to the site, and warns when a linked record no longer exists at the provider. It works with the same
providers as the DNS domain management above.

In the site editor, open the **DNS** tab on the right and choose the DNS domain. Then select one or more existing records,
or create a new one. The name of a new record comes from the first name in `server_name` that belongs to the domain:
`www.example.com` gives `www`, `*.example.com` gives `*` and `example.com` gives `@`. A new record
replaces the records that were linked before. The site needs a `server_name` first. The **Add Site** wizard offers the same selection.

The record itself is created at the provider at once. The link and the changes to `server_name` are stored when you save the site.

### What happens to `server_name`

- The names that are already there stay as they are. The name of a linked record is added behind them only when it is missing.
- A name counts as present when any `server` block of the site covers it, also through a wildcard, a regular expression or the
  other spelling of an internationalized name.
- In the site editor, a missing name goes into the first `server` block that names a host. A block with only `_` or `""`
  is skipped, unless there is no other. When other blocks, such as the HTTPS one, need the name too, add it there yourself. The wizard adds it to every `server` block.
- You can edit `server_name` at any time while a record is linked.

In **Advance Mode**, Nginx UI stores the link but does not change the configuration text. A message says which names to add to
`server_name`.

### Remove a link

Remove a record from the selection, or press **Clear** to remove the whole link, and save the site. The DNS records stay at the
provider, and names that were added to `server_name` stay too. Remove them yourself when the site no longer needs them.

When a linked record was deleted at the provider, the tab offers to recreate it. This creates the record and saves the site
right away.

## DNS-01 Challenge

- Version：`>= v3.0.0`

The DNS providers used to solve the DNS-01 challenge are provided by the official plugin `com.nginxui.dns01`, not by
Nginx UI itself. When a certificate uses DNS-01 and the plugin is missing, Nginx UI installs it automatically if the
[marketplace requests](./config-plugin.md#marketplace-requests) are allowed or the package is available offline. The official
Docker image ships with it. See [Plugin](./config-plugin.md#dns-01-plugin) and
[Upgrading to v3](./upgrade-v3.md).
