# Certificate Migration Guide

Certificate authorities and the CA/Browser Forum keep changing what they issue. Some changes stop a certificate from
renewing at all, others only need a setting changed before they take effect. Nginx UI checks the certificates it manages
against the changes it knows about and reports each one that applies as an **advisory**, with what to do about it.

## Where to Find It

- **Certificates list**: the **Needs action** filter shows the certificates that have at least one advisory, and the
  migration guide lists every advisory with its fix. Advisories of the node itself, such as the renewal threshold, are
  listed there as well.
- **Certificate editor**: shows the advisories of that certificate.
- **Notifications**: every new advisory is announced once, see [Notifications](#notifications).
- **Command line**: `nginx-ui cert audit` and `nginx-ui ctl certificates audit`, see [Command Line](#command-line).

Each advisory has a severity and a state:

| Severity | Meaning |
| --- | --- |
| Error | The certificate can no longer be renewed. |
| Warning | The certificate keeps working for now, but needs attention before a change takes effect or before it expires. |

An advisory is **active** when the change has taken effect, and **upcoming** with the date it takes effect otherwise.

## What Is Checked

Only certificates that Nginx UI issued through ACME are checked: those it obtains and renews itself. Uploaded or imported
certificates, self-signed certificates and certificates synced from another node are never checked, because Nginx UI
does not renew them.

| Advisory | Severity | Fix |
| --- | --- | --- |
| [OCSP Must-Staple is no longer issued](#must-staple-unsupported) | Error | One click |
| [Buypass no longer issues certificates](#ca-discontinued) | Error | Guided |
| [Automatic renewal is off](#auto-renewal-disabled) | Warning | One click |
| [Client authentication usage is no longer issued](#client-auth-eku-removed) | Warning | Manual |
| [DNS-01 validation is unavailable](#validation-unavailable) | Warning | Guided |
| [Renewal threshold is too long for shorter lifetimes](#renewal-interval-too-long) | Warning | Guided |
| [Certificates renew too soon after they were issued](#renew-after-issuance-too-short) | Warning | Guided |

## OCSP Must-Staple is no longer issued {#must-staple-unsupported}

**Who is affected**: certificates issued by Let's Encrypt with **OCSP Must Staple** turned on.

**Why**: since 2025-05-07 Let's Encrypt rejects every new order and renewal that asks for OCSP Must-Staple, with the
error `OCSP must-staple extension is no longer available`. Let's Encrypt ended its OCSP service on 2025-08-06. See the
[Let's Encrypt announcement](https://letsencrypt.org/2024/12/05/ending-ocsp/).

**What to do**: click **Turn off and reissue**. It turns OCSP Must-Staple off for the certificate and issues it again. On
the command line, `nginx-ui cert fix --cert <certificate> --rule must_staple_unsupported` only turns the option off. The
certificate in use keeps the extension until it is issued again, so renew it afterwards with **Renew now** in the certificate
editor.

**If ignored**: every renewal fails, and the certificate expires.

## Buypass no longer issues certificates {#ca-discontinued}

**Who is affected**: certificates whose ACME account uses a Buypass ACME directory, production or test.

**Why**: Buypass stopped issuing TLS certificates; the last ones were issued on 2025-10-31, and its ACME directories now
answer `404`. See the
[Buypass announcement](https://www.buypass.com/products/tls-ssl-certificates/discontinues-issuance-of-tls-ssl-certificates).

**What to do**: click **Change ACME user** to open the certificate, and choose an ACME account of another certificate
authority (create one under **Certificates > ACME User** first if you have none). Then select **Renew now**.

**If ignored**: every renewal fails, and the certificate expires.

## Automatic renewal is off {#auto-renewal-disabled}

**Who is affected**: certificates whose automatic renewal you switched off. Not reported are:

- renewals that are paused because the site configuration of the certificate is disabled; they resume with the
  configuration;
- renewals Nginx UI switched off itself: the certificate of an [ingress](./ingress.md) that was deleted or that a
  certificate of another key type replaced, and a certificate that existing files were imported over. Turning such a
  renewal back on would renew a certificate nothing uses, or write over the imported files.

Nginx UI records who switched a renewal off since the version that introduced these advisories. A renewal it switched
off itself before that is reported like one you switched off. If such a certificate should not renew,
[ignore the advisory](#ignoring-advisories) or delete the certificate.

**Why**: certificate lifetimes are getting shorter, so a certificate renewed by hand has to be renewed more and more
often:

- The CA/Browser Forum limits the lifetime of a certificate to 200 days since 2026-03-15, to 100 days from 2027-03-15
  and to 47 days from 2029-03-15.
- The default lifetime of a Let's Encrypt certificate becomes 64 days on 2027-02-10 and 45 days on 2028-02-16. See
  the Let's Encrypt [upcoming features](https://letsencrypt.org/upcoming-features/) and
  [profiles](https://letsencrypt.org/docs/profiles/).

**What to do**: click **Turn on automatic renewal** (or run `nginx-ui cert fix --cert <certificate> --rule auto_renewal_disabled`). It turns
automatic renewal back on.

**If ignored**: you have to renew the certificate yourself before each expiry.

## Client authentication usage is no longer issued {#client-auth-eku-removed}

**Who is affected**: certificates from ZeroSSL, Let's Encrypt or Google Trust Services that a site or stream
configuration presents to an upstream as a client certificate, with `proxy_ssl_certificate`, `grpc_ssl_certificate` or
`uwsgi_ssl_certificate`. The advisory names the configurations and tells whether the certificate in use still carries
the client authentication usage.

**Why**: these certificate authorities no longer issue the TLS Client Authentication extended key usage (EKU):

| Certificate authority | Since |
| --- | --- |
| ZeroSSL | 2025-10-14 ([announcement](https://help.zerossl.com/hc/en-us/articles/30908943042077)) |
| Let's Encrypt | 2026-02-11 ([announcement](https://letsencrypt.org/2025/05/14/ending-tls-client-authentication/)) |
| Google Trust Services | rejects CSRs that ask for it since the week of 2026-04-13 ([announcement](https://developers.google.com/public-key-infrastructure/updates/may2025-clientauth)) |

The next renewal therefore returns a certificate for server authentication only, which an upstream that verifies client
certificates can refuse.

**What to do**: this needs a change outside Nginx UI. Get a certificate issued for client authentication, for example
from a private CA that the upstream trusts, and point the directives listed in the advisory at it. The advisory goes away
once the certificate is no longer used as a client certificate.

**If ignored**: after the next renewal, connections to those upstreams can fail.

## DNS-01 validation is unavailable {#validation-unavailable}

**Who is affected**: DNS-01 certificates whose DNS credential was deleted or never set, or whose DNS provider is not
offered by any installed and enabled plugin, such as when the [DNS-01 plugin](./config-plugin.md#dns-01-plugin) was
disabled or removed. HTTP-01 certificates are not checked.

**Why**: every renewal validates the domain again, so a certificate whose challenge cannot be set up cannot renew. The
periods in which a certificate authority reuses an earlier validation are getting shorter too. See the Let's Encrypt
[upcoming features](https://letsencrypt.org/upcoming-features/).

**What to do**: when the credential is missing, add one if needed (**Open DNS credentials**), then select it in the
certificate editor and save. When the provider is missing, click **Open plugins**, and install and enable the plugin that
provides it.

**If ignored**: the next renewal fails.

## Renewal threshold is too long for shorter lifetimes {#renewal-interval-too-long}

**Who is affected**: this advisory is about the node, not one certificate. It is reported when the node has Let's
Encrypt certificates on the default profile and the
[certificate renewal threshold](./config-cert.md#certrenewalinterval) (`RenewalInterval`) is more than half of an
upcoming Let's Encrypt lifetime. It appears 90 days before the new lifetime takes effect.

**Why**: the default lifetime of a Let's Encrypt certificate becomes 64 days on 2027-02-10 and 45 days on 2028-02-16
(see the Let's Encrypt [upcoming features](https://letsencrypt.org/upcoming-features/) and
[profiles](https://letsencrypt.org/docs/profiles/)). The threshold is the remaining validity at which renewal starts, so
a threshold of more than half of the lifetime renews a certificate before half of its lifetime has passed. The default
of 30 days fits 64-day certificates, but not 45-day ones.

**What to do**: lower **Certificate Renewal Threshold** in **Preference > Cert** (or `RenewalInterval` in the `[cert]`
section of `app.ini`) to at most half of the new lifetime: 32 days for 64-day certificates, 22 days for 45-day ones.

**If ignored**: certificates renew more often than needed. Ignore this advisory for every certificate; it cannot be
ignored per certificate.

## Certificates renew too soon after they were issued {#renew-after-issuance-too-short}

**Who is affected**: this advisory is about the node, not one certificate. It is reported when
[`RenewAfterIssuanceDays`](./config-cert.md#renewafterissuancedays) is set to less than 7 days and the node renews Let's
Encrypt certificates. Certificates on the `shortlived` profile are not counted, because they do not follow that option.

**Why**: Let's Encrypt issues at most
[5 certificates for the same set of domains in 7 days](https://letsencrypt.org/docs/rate-limits/#new-certificates-per-exact-set-of-identifiers)
and allows one more every 34 hours after that. Renewing every day exceeds this limit. Renewing every few days leaves
little room for retries, for issuing the certificate again by hand, and for other nodes that request the same
certificate.

**What to do**: set **Renew After Issuance** in **Preference > Cert** (or `RenewAfterIssuanceDays` in the `[cert]`
section of `app.ini`) to at least 7 days, or to `0` to renew by the remaining validity alone.

**If ignored**: Let's Encrypt can refuse a renewal. Nginx UI tries again after 12 hours, and the certificate in use stays
valid meanwhile. Ignore this advisory for every certificate; it cannot be ignored per certificate.

## Replacing a Certificate on Several Sites {#replace-on-sites}

Renewing a certificate, or issuing it again with the same key type, writes over its files, so sites and streams need no
change. Issuing it with another key type or from another configuration creates a new certificate with files of its own,
and sites keep loading the old ones. To move them to the new certificate:

1. In the certificates list, open the **⋯** menu of the **new** certificate and choose **Replace on sites/streams**.
2. Select the sites and streams. The list shows the certificate each server block loads now; use **Certificate in use** to
   show only the ones that load the old certificate.
3. Review the changes and choose **Replace**.

Only the `ssl_certificate` and `ssl_certificate_key` values you selected change, always as a pair. Nginx UI saves the
previous version of every file in its history, writes all files, then tests the configuration and reloads Nginx once. If
any step fails, every file gets its previous content back.

Some rows cannot be selected, and say why:

| Situation | What to do |
| --- | --- |
| The certificate or its key is set in an included file | Change that file. Other files may share it. |
| A path contains a variable, or is not a file path | Change the site by hand. |
| The certificate is set outside a server block | Change it by hand. It also applies to other sites. |
| The server block has another certificate with the key type of the new one | Replace that one. Nginx serves one certificate per key type, so a server with an ECDSA and an RSA certificate keeps both this way. If two already have that key type, remove one by hand first. |
| The server block has another certificate whose key type cannot be read, such as one outside the Nginx configuration directory | Change the site by hand. |
| The file cannot be read or parsed | Check its permissions and its syntax. |
| The site is in maintenance mode | Turn maintenance mode off first. |
| An [ingress](./ingress.md) generates the site | Change the ingress. |
| Nginx loads a copy of the file from `sites-enabled` or `streams-enabled` instead of a link | Replace the copy with a link, or change it by hand. |

- **Server names**: when the new certificate is not valid for a name of a selected server block, the replacement needs your
  confirmation. Regular expressions and names ending in `.*` cannot be compared and are only listed.
- **Relative paths** are recognized and become absolute.
- **Disabled sites and streams** are changed too, but Nginx tests only the files it loads.
- **Changed files**: when a selected file, or the certificate, changed after the list was loaded, nothing is written and the
  list is loaded again.
- **Other nodes**: changed files are sent to their sync nodes together with the certificate, like after saving each site.
  Every node tests its copy itself. A failure there is reported as a notification and does not undo the change on this
  node.

The old certificate stays in the list and keeps renewing. Delete it once **Used By** shows that nothing loads it.

## Ignoring Advisories

When an advisory does not apply to you, ignore it. An ignore has one of three scopes:

| Scope | Covers |
| --- | --- |
| One advisory of one certificate | That advisory of that certificate. |
| Every advisory of one certificate | Everything reported for that certificate. |
| One advisory for every certificate | That advisory for all certificates, now and later. The node level advisories `renewal_interval_too_long` and `renew_after_issuance_too_short` are ignored this way. |

An ignore is permanent: it stays until you restore it, and it survives renewals. It is removed together with its
certificate. Ignored advisories are not counted under **Needs action**, never trigger a notification and do not change
the exit status of `audit`. The migration guide lists every ignore under **Ignored**, where **Restore** removes it. The `fix` commands
still work on ignored advisories.

## Notifications

Nginx UI checks the advisories at startup and every six hours. A new advisory is announced once per certificate and
advisory, as an error or a warning by its severity, and not again while it persists. When an advisory goes away and
later comes back, it is announced again. Ignored advisories are never announced.

The [DNS-01 validation](#validation-unavailable) advisory for a DNS provider that no enabled plugin provides is announced
only when a later check still reports it at least one hour after it first appeared, so a plugin that is still being
installed, for example right after an upgrade, or that is restarting does not raise a false alarm.

## Command Line

### Offline: `nginx-ui cert`

These commands read the database of the node directly, so they work whether or not Nginx UI is running. Run them on the
node, with the configuration file of the installation:

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit
```

In the official Docker image, the configuration file is `/etc/nginx-ui/app.ini`:

```shell
docker exec nginx-ui nginx-ui --config /etc/nginx-ui/app.ini cert audit
```

`cert audit` prints a table with one row per advisory, then what to do and a link to this page for each:

```text
CERTIFICATE              RULE                       SEVERITY  STATE             FIX     SUMMARY
example.com (#1)         must_staple_unsupported    error     since 2025-05-07  auto    Let's Encrypt rejects every order that asks for OCSP Must-Staple, so this certificate cannot renew.
                         auto_renewal_disabled      warning   active            auto    Certificate lifetimes are getting shorter, so a certificate that is not renewed automatically expires sooner.
legacy.example.org (#2)  ca_discontinued            error     since 2025-10-31  guided  Buypass stopped issuing TLS certificates and its ACME directories are gone, so this certificate cannot renew.
(node)                   renewal_interval_too_long  warning   from 2027-02-10   guided  The renewal threshold is more than half of the shorter Let's Encrypt lifetime, so certificates renew before half of it has passed.
```

| Option | Effect |
| --- | --- |
| `--json` | Print the same structure as `GET /api/cert_advisories`: `rules`, `findings`, `ignores` and `counts`. |
| `--rule <id>` | Only report this advisory. Repeat it for several. |
| `--include-ignored` | List ignored advisories too. |

`cert audit` exits with:

| Status | Meaning |
| --- | --- |
| `0` | No advisory needs action. Ignored advisories do not count. |
| `3` | At least one advisory needs action. |
| `1` | The audit could not run, such as an unknown rule or an unreadable database. |

This makes it usable as a check in cron or CI:

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit --rule must_staple_unsupported
if [ $? -eq 3 ]; then
  echo "a certificate can no longer renew" >&2
fi
```

::: warning DNS providers are not checked offline
DNS providers come from plugins, which only the running server loads. `cert audit` therefore cannot tell whether a
plugin provides the DNS provider of a DNS-01 certificate, and leaves that part of
[DNS-01 validation is unavailable](#validation-unavailable) out instead of reporting it for every such certificate. It
says so in a note on standard error. A missing DNS credential is still reported. Use `nginx-ui ctl certificates audit`
for the full check.
:::

Ignore and restore advisories. `--cert` takes a certificate id or name, as `audit` lists them (add `--config` as
above):

```shell
# One advisory of one certificate
nginx-ui cert ignore --cert example.com --rule auto_renewal_disabled --reason "renewed by another tool"
# Every advisory of one certificate
nginx-ui cert ignore --cert 7 --rule '*'
# One advisory for every certificate, also the form for the node level advisory
nginx-ui cert ignore --all-certs --rule renewal_interval_too_long

# Restore by the same selectors, or by the id of the ignore
nginx-ui cert unignore --cert example.com --rule auto_renewal_disabled
nginx-ui cert unignore --id 3
```

Apply the fix of the two advisories that have one:

```shell
nginx-ui cert fix --cert example.com --rule must_staple_unsupported
nginx-ui cert fix --cert example.com --rule auto_renewal_disabled
```

After the Must-Staple fix, the command reminds you that the certificate still has to be issued again.

### Through the API: `nginx-ui ctl certificates`

The same operations are available against a running instance, see [Command Line Interface](./cli.md) for the endpoint
and token. `audit` needs an `api:read` token, the other commands `api:write`.

```shell
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix --cert 7 --rule must_staple_unsupported
```

These commands print the API response as JSON. `audit` includes the DNS provider check, and exits with the same status
as `cert audit`: `3` when at least one advisory needs action. Unlike `cert`, `--cert` takes a certificate id only, and
`audit` has no table output and no `--rule` filter; filter the JSON instead, for example with `jq`.
