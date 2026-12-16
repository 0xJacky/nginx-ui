---
outline: [2, 3]
---

# Certificate Deployment

A `cert.deploy` plugin pushes certificates Nginx UI issued or renewed to
places that terminate TLS outside Nginx UI: a CDN, a cloud load balancer, a
mail server, a NAS. It declares kinds of target; a person configures targets
and binds them to certificates, and Nginx UI calls the plugin with the
certificate, its private key and its chain whenever a bound certificate is
issued or renewed, and whenever the person asks.

| Method | Required | Purpose |
| --- | --- | --- |
| `deploy.push` | yes | Push one certificate to one target, or check that it could be pushed. |
| `deploy.validate` | no | Check a target configuration without contacting it. |

The plugin receives private keys, so it must request the `cert.deploy`
permission, which tells the person approving it exactly that. It should also
request `network`.

## Declaring Target Kinds

```json [plugin.json]
"capabilities": ["cert.deploy"],
"permissions": ["cert.deploy", "network"],
"deploy": {
  "targets": [
    {
      "code": "mycdn",
      "name": "MyCDN",
      "configuration": {
        "fields": [
          { "key": "api_token", "display_name": "API token", "required": true, "secret": true },
          { "key": "zone_id", "display_name": "Zone ID", "help_text": "Zone the certificate is bound to", "required": true }
        ]
      }
    }
  ]
}
```

`code`, `name` and `configuration.fields` work as for
[notification channels](./notify.md#configuration-form). The `code` arrives as
`kind`.

`deploy.targets` is in display order: Nginx UI lists one plugin's target kinds
in the order they are declared, and across plugins by plugin id.

## Pushing

```json
{
  "jsonrpc": "2.0", "id": 47, "method": "deploy.push",
  "params": {
    "kind": "mycdn",
    "config": { "api_token": "tok_live_xxx", "zone_id": "zone_123" },
    "certificate": {
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "certificate_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "private_key_pem": "-----BEGIN EC PRIVATE KEY-----\n...\n-----END EC PRIVATE KEY-----\n",
      "chain_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "not_after": "2026-12-20T08:15:00Z"
    },
    "dry_run": false
  }
}
```

| Field | Meaning |
| --- | --- |
| `kind`, `config` | The target kind and the values of its form. |
| `certificate.name` | Name of the certificate in Nginx UI. |
| `certificate.domains` | The domains and IP addresses it covers. |
| `certificate.certificate_pem` | The leaf certificate. |
| `certificate.private_key_pem` | The private key of the leaf (PKCS #1, SEC 1 or PKCS #8). |
| `certificate.chain_pem` | The intermediate certificates, issuer of the leaf first. Empty when there is none. |
| `certificate.not_after` | Expiry of the leaf, RFC 3339. |
| `dry_run` | Check only, see below. |
| `locale` | Optional interface language of the person who triggered the push, see Locale below. |

Concatenate `certificate_pem` and `chain_pem` when the target wants the full
chain in one piece.

Answer `{ "message": "..." }` once the target accepted the certificate, with a
short summary of what changed, such as the resource created or replaced. A
push must be idempotent: pushing a certificate the target already serves
succeeds, since Nginx UI retries and people push again. Errors are `-32003`
with `data.field` for causes in the configuration (a revoked token, a zone
that does not exist) and `-32000` otherwise.

### Dry Run

With `dry_run: true`, change nothing at the target. Check what a real push
needs with read-only calls (the target answers, the credentials work, the
resource exists), reject a configuration with an empty required field with
`-32003`, and answer with a `message` saying what a real push would do.

### Protecting the Key

::: danger
- The private key and every `config` value are secrets: never in a log, an
  error or the `message`.
- Do not write the key to disk, except where the target itself needs a file
  (a plugin pushing over SSH writes it on the target, not in its data
  directory).
- Do not keep the key after answering, and push only to what the call's
  `config` names.
:::

## Validating

`deploy.validate` has `kind`, `config`, an optional `certificate` and an
optional `locale` (see Locale below). Check the configuration without
contacting the target: `-32003` with `data.field` for the first problem, `{}`
otherwise. Nginx UI calls it before saving a target and does not save one it
rejects.

```json
{
  "jsonrpc": "2.0", "id": 48, "method": "deploy.validate",
  "params": {
    "kind": "mycdn",
    "config": { "cdn_domain": "cdn.example.com" },
    "certificate": {
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "certificate_pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
      "not_after": "2026-12-20T08:15:00Z"
    }
  }
}
```

`certificate` describes the certificate the target will serve, without the
private key. Nginx UI sends it when the target is bound to one certificate,
both when a target is saved and when a configuration is tested. It is
absent when the target serves all certificates, when Nginx UI cannot read the
certificate file, and when an older Nginx UI calls a plugin.

Check the values against the certificate where they depend on it, such as a
domain the target serves: answer `-32003` with `data.field` naming the field
when the configuration names a domain the certificate does not cover. Compare
a configured wildcard exactly with a DNS SAN and ordinary names with hostname
verification, since a certificate covers only the wildcards it lists. A
plugin that does not implement `deploy.validate`, or an older plugin that
reads only `kind` and `config`, keeps working: Nginx UI falls back to the
configuration alone.

The check is advisory. Nginx UI re-reads the certificate file before every
push, so a certificate replaced between a save and a push is checked then.

## Locale

`deploy.push` and `deploy.validate` accept an optional `locale`: one of the
interface language codes Nginx UI ships, such as `zh_CN`, `zh_TW` or `fr_FR`.
Nginx UI sends the language of the person who triggered a save, test or push
when it knows it, and omits the field for the background pushes that follow an
issuance or renewal. An empty or unknown value means English.

Localize only the detail text of the `-32003` configuration error, which Nginx
UI shows as error `55204`: keep `data.field` as the configuration key and write
every other message in English. A plugin that ignores the field keeps working.

## Stored Values

A target configuration is encrypted at rest, but no read returns the stored
values. A read shows a stored value only when a previous save recorded the key
as non-secret and the current form still declares it non-secret. Every other
non-empty value reads as the redaction placeholder `__NGINX_UI_REDACTED__`:
a value a save recorded as secret, a value of a key the plugin no longer
declares, a value of a target kind no source serves right now, and every value
of a target saved before Nginx UI recorded the keys. Empty values stay empty.
No endpoint returns a stored value; to change a credential, type a new value.

A save records which stored keys are secret, or of unknown sensitivity, so a
field that stops being secret cannot expose its value. Because the recorded
keys decide the read, a plugin update that adds, removes or retypes a field
needs no re-entry: the stored keys keep their classification, an added key has
no stored value to hide, a removed key is dropped when the form leaves it out,
and a retyped field keeps its stored value. A field that was secret and is now
declared non-secret stays masked until someone types a replacement.

An edit may echo the placeholder for every masked stored value; the host
resolves it back to the stored plaintext and records the key as secret again.
A value the user types replaces the stored one and follows the current
declaration. A masked non-empty stored value that the form omits without
echoing its placeholder is refused with error `55214`, so an edit cannot
delete a credential it did not see. A form adds a declared field, or clears a
readable or empty field, by sending or omitting its value as usual.

To delete a stored value on purpose, send the key present with an empty string.
The host tells that explicit clear apart from an untouched echo and deletes the
key with its record. In the deploy target editor, the Clear control of a secret
field sends an empty string; an untouched field echoes the placeholder, and
clearing the text after typing restores the placeholder instead of deleting the
stored value.

A target saved before Nginx UI recorded the keys reads every non-empty value as
the placeholder. Echoing the whole redacted configuration once saves it again
without re-entry, records every echoed non-empty key as secret, and the read
stays masked.

Testing a saved target with a dry run sends the target id (`target_id`), so the
host resolves the placeholders a redacted form carries without the client
resubmitting the credentials.

::: warning
Stored credentials follow the non-secret destination fields an edit changes:
keeping a placeholder while changing the zone, endpoint or region keeps the
same secret and points it at the new destination. A credential is replaced
only when someone explicitly types a new value, so type a destination's own
credential instead of keeping the placeholder when a target changes owner.
:::

## How Nginx UI Uses It

- Target kinds are offered only while the plugin is enabled and holds the
  `cert.deploy` permission.
- A target is bound to one certificate or to all of them. When a bound
  certificate is issued or renewed, Nginx UI pushes it to every enabled target
  and retries a failed push after 30 seconds, 2 minutes and 10 minutes.
  Nginx UI reads the certificate afresh for every attempt.
- A person can push on demand (one attempt, no retries) and test a target
  with a dry run.
- Every push is recorded with its message or error and the number of attempts,
  and shown next to the certificate.

Nginx UI waits 5 minutes for `deploy.push` and 30 seconds for
`deploy.validate`.
