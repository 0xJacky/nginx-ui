# Create Your First Site

This tutorial puts an application that already runs on your server behind Nginx,
on its own domain and over HTTPS. It uses `app.example.com` as the domain and
`127.0.0.1:3000` as the application. Replace both with your own.

## Before you begin

You need:

- Nginx UI, installed and running. See [Getting Started](./getting-started).
- An administrator account. [Read-only users](./user-roles) cannot create sites.
- An application that answers on a host and port the Nginx server can reach.
- A domain whose A or AAAA record points to the Nginx server.
- Port 80 and port 443 of the server, reachable from the internet.

If Nginx runs in a container, `127.0.0.1` is the container itself. Use an address
of the application that the container can reach.

## Create the site

1. Open **Manage Sites** > **Add Site**. The wizard starts in **Quick Setup**.
2. Under **Type**, keep **Reverse Proxy**.
3. In **Domains**, enter `app.example.com`. **Configuration Name** takes the same
   value. It becomes the file name of the site.
4. Under **Scheme**, choose the protocol the application speaks, usually **HTTP**.
5. In **Host**, enter `127.0.0.1`. In **Port**, enter `3000`.
6. Leave **Enable WebSocket** on, and leave **Enable TLS** off. You add HTTPS
   later in this tutorial.
7. Click **Next**.
8. The **DNS Record** step is optional. If your DNS provider is connected to
   Nginx UI, you can choose or create the record here. See [DNS](./dns).
   Otherwise click **Next**.
9. In the **Configure SSL** step, choose **Skip for now** and click **Finish**.

The wizard saves the site, enables it, tests the configuration and reloads Nginx.
It then shows **Site Config Created Successfully**.

::: tip
To do everything in one run, choose **HTTP-01** instead of **Skip for now** in the
last step and click **Issue certificate and finish**. This tutorial takes the
longer way, so that you can check each part on its own.
:::

## Test the site over HTTP

1. Open `http://app.example.com` in a browser, or run:

   ```bash
   curl -I http://app.example.com
   ```

2. Check that your application answers.

Do not continue until this works. The certificate authority reaches your server
over the same path.

| Result | Meaning |
| --- | --- |
| `502 Bad Gateway` | Nginx works but cannot reach the application. Check the host, the port and the scheme. |
| `404` from Nginx | The request used another name than the first domain of the site. |
| Another site answers | The site is not enabled, or `server_name` does not match the domain. |
| Timeout or connection refused | DNS, a firewall or a port mapping keeps the request away from Nginx. |

## Get a certificate and enable HTTPS

1. Open **Manage Sites** > **Sites List** and click **Edit** next to the site.
2. In **Basic Mode**, find the **HTTPS** card at the top of the editor.
3. Under **Method**, choose **HTTP-01**. If Nginx UI already manages a
   certificate that covers the domain, the card suggests it under
   **Existing certificate** instead.
4. Check that **Domains** lists `app.example.com`.
5. Leave **Redirect HTTP to HTTPS after the certificate is ready** on.
6. Click **Check only**. It checks the configuration and DNS and changes nothing.
   Fix what it reports as failed.
7. Click **Issue and enable HTTPS**.

Nginx UI prepares the site for the validation, verifies that the domain leads
to this server, requests the certificate and adds the HTTPS server. The card
shows each step. At the end the message **HTTPS is enabled** appears, the card
disappears, and the editor shows a second server tab that serves HTTPS.

If a step fails, the site keeps serving plain HTTP. Read the message, fix the
cause and click **Retry**.

Use **DNS-01** when port 80 is not reachable from the internet, or for a wildcard
domain. It needs the DNS-01 plugin and a DNS credential. See
[Certificates](./certificates).

## Check HTTPS

1. Open `https://app.example.com`. The browser shows a secure connection.
2. Run the following command. The answer is a redirect to `https://`.

   ```bash
   curl -I http://app.example.com
   ```

3. Open **Certificates** > **Certificates List**. The new certificate is listed.
   Nginx UI renews it automatically.

## Related

- [Sites](./sites): edit, disable, rename and restore a site
- [Certificates](./certificates): validation methods, renewal and import
- [Upstream Groups](./upstreams): balance requests across several servers
- [Protect Sites](./protect-sites): access lists, passwords and rate limits
