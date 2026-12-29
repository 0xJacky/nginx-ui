# Ingress

- Version: `>= v2.9.0`

These settings apply to the [Ingress API](./ingress), through which an external controller publishes reverse proxy
entries. They are not on the **Preference** page: change them in `app.ini` or with an environment variable, then restart
Nginx UI.

```ini
[ingress]
AllowedBackends          = 127.0.0.1/32
AllowedBackends          = ::1/128
ReconcileIntervalMinutes = 5
```

## AllowedBackends

- Type: `string`, can be repeated
- Default: `127.0.0.1/32`, `::1/128`
- Version: `>= v2.9.0`
- Environment Variable: `NGINX_UI_INGRESS_ALLOWED_BACKENDS`

The networks (CIDR) or single addresses the backend servers of an ingress may point to. Any port on them is allowed. The
API refuses an ingress with a server outside this list with the error `40005`.

An ingress lets a remote controller decide where Nginx sends requests. This list keeps a faulty or compromised controller
from aiming Nginx at other hosts, so add only the networks your backends are in:

```ini
[ingress]
AllowedBackends = 127.0.0.1/32
AllowedBackends = 192.0.2.0/24
```

Your entries replace the default. Leaving the key out or empty gives the default. Entries that are not an address or
network are ignored and logged.

In the environment variable, separate several entries with commas:

```bash
NGINX_UI_INGRESS_ALLOWED_BACKENDS=127.0.0.1/32,192.0.2.0/24
```

## ReconcileIntervalMinutes

- Type: `int`
- Default: `5`
- Minimum: `1`
- Version: `>= v2.9.0`
- Environment Variable: `NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES`

How often Nginx UI compares the files it generated with the ingresses, in minutes. A pass rewrites files that were
changed by hand, refreshes the certificate expiry and the server health, and resumes the issuance of certificates. The
first pass runs one minute after Nginx UI starts, whatever the interval. A value below `1` gives the default.
