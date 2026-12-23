# MCP Certificate Management

## Introduction

These tools let AI agents and automation tools see the certificates Nginx UI manages and issue new ones through its ACME
support. No tool returns a private key or the content of a DNS credential.

## Feature List

| Tool | Scope | Purpose |
|---|---|---|
| `certificate_list` | `mcp:read` | List certificates, optionally filtered by domain |
| `certificate_get` | `mcp:read` | Get one certificate, and follow an issuance that is still running |
| `certificate_issue` | `mcp:write` | Issue a certificate and turn on its automatic renewal |

## List Certificates

```json
{
  "tool": "certificate_list",
  "parameters": { "filter_by_domain": "example.com" }
}
```

Example response:

```json
{
  "certificates": [
    {
      "id": 3,
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "key_type": "EC384",
      "challenge_method": "http01",
      "state": "valid",
      "renewal_method": "http01",
      "auto_renewal": true,
      "issuer": "E7",
      "not_before": "2026-12-01T00:00:00Z",
      "not_after": "2027-03-01T00:00:00Z",
      "days_left": 68,
      "renew_at": "2027-01-30T00:00:00Z",
      "ssl_certificate_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/fullchain.cer",
      "ssl_certificate_key_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/private.key"
    }
  ]
}
```

`state` is `valid`, `expiring`, `expired`, `failed`, `issuing`, `not_issued`, or `manual` for a certificate without
automatic renewal.

## Issue a Certificate

| Parameter | Description |
|---|---|
| `domains` | Required. The domain names or IP addresses the certificate covers. |
| `name` | The site configuration the certificate belongs to. Defaults to the first domain. |
| `challenge_method` | `http01` (default) or `dns01`. Wildcard domains need `dns01`. |
| `dns_credential_id` | The DNS credential for `dns01`. Without a valid one, the error lists the stored credentials by id and name. |
| `key_type` | `EC256`, `EC384` (default), `RSA2048`, `RSA3072` or `RSA4096`. |
| `acme_user_id` | The ACME account to use instead of the default one. An id that does not exist is refused, and the error lists the stored accounts by id and name. |
| `replace_existing` | Issue again although a usable certificate with this name and key type exists, or although a certificate with another name covers the same domains with this key type or uses the same files. |

```json
{
  "tool": "certificate_issue",
  "parameters": { "domains": ["example.com"], "name": "example.com" }
}
```

The call waits up to 20 seconds and returns the certificate in the format above. When the CA needs longer, the `state` is
`issuing` and the issuance continues in the background, also when the client disconnects. Call `certificate_get` with the
returned `id` to read the outcome: `last_error` says why a `failed` issuance did not succeed.

```json
{
  "tool": "certificate_get",
  "parameters": { "id": 3 }
}
```

To issue a certificate again, pass the `name` it was issued with. When another name is given for the same domains, in any
order or case, the call is refused and the error names the existing certificate. With `replace_existing` it is issued as
a second certificate, which can write to the same files as the first one.

If an internal error interrupts the issuance, the call reports an error and the certificate becomes `failed`. Check it
with `certificate_list` before trying again, because the CA may have counted the order. When `last_error` says that the
certificate was issued and saved, there is no need to issue it again: automatic renewal loads it into Nginx and sends it
to the nodes about 12 hours later, without a new order.

A new certificate is stored but not used by any site. Reference its paths in the site configuration with
`nginx_config_modify`.

::: warning Rate limits
Every issuance places an order with the CA, and failed ones count too. To protect the rate limits, only one issuance
started through MCP runs at a time. A certificate that is still usable, or that covers the same domains under another
name, is kept unless `replace_existing` is set.
:::
