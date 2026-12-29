# Crypto

## Secret

- Type: `string`

This secret encrypts sensitive data in the database. The keys that protect access tokens, node credentials and backup
manifests are derived from it as well. If the value is empty, Nginx UI generates a random one on the next start and
saves it to `app.ini`.

::: warning
Do not change or lose this value on a running installation. Without the original value, Nginx UI cannot decrypt the data
it stored with it. Keep `app.ini` together with the database when you copy or back up an installation.
:::
