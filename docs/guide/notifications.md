# Notifications

Nginx UI tells you when a background task succeeds or fails: a certificate is renewed, a backup fails, a node cannot be synchronized, or a site stops answering. You see these messages in the web interface, and can have them sent to a chat, a push service or by email.

## Read notifications

- A new notification appears as a pop-up while Nginx UI is open.
- The bell in the header lists the recent ones. A dot shows that there are any.
- **View all notifications** opens the **Notifications** page with details, a filter by type, and a **View** link to the page concerned.

To delete one, use the delete button in its row. **Clear** deletes all of them. [Read-only users](./user-roles) can read notifications, but not delete them.

| Level | Examples |
|---|---|
| **Error** | Certificate renewal, backup or synchronization to a node failed |
| **Warning** | A site failed its health check, all recovery codes have been used |
| **Info** | Plugin updates are available |
| **Success** | A certificate was renewed, a backup was completed, a site recovered |

## Add a channel

1. Open **Preference** > **External Notify** and add an entry.
2. Choose the **Type** and enter a **Description**. The description helps you tell channels apart when you select them for a site.
3. Choose the **Language** of the messages.
4. Fill in the fields of the type, see [Channel types](#channel-types).
5. Choose **Send test message**. If nothing arrives, check the fields. The reason is in the [log of Nginx UI](./troubleshooting#find-the-logs). For a failed connection, it usually names the host of the service. Tokens, passwords and the paths of addresses are removed. The same applies when a plugin refuses the settings while you save them.
6. Under **Level**, choose what the channel receives.
7. Turn on **Enabled** and save.

Only administrators can add, change and test channels. An enabled channel receives all notifications of its levels, except the alerts of a site health check. Those go only to the channels you select for the site, see [Get notified when a site fails](./dashboard#get-notified-when-a-site-fails).

To use the same service twice, for example with other levels, choose **Copy** in its row and change the copy. **Test** in the row sends a test message with the saved settings.

## Choose the levels

A new channel receives all levels. Clear those you do not need under **Level**, for example leave only **Warning** and **Error**. A channel without any level receives nothing. The test message is always sent, whatever the levels.

## Channel types

| Type | Required | Optional |
|---|---|---|
| **Bark** | **Device Key** | **Server URL** for a server of your own |
| **Dingding** | **Access Token** | **Secret**, see [Dingding](#dingding) |
| **Email** | **Host**, **Port**, **From**, **To** | See [Email](#email) |
| **Gotify** | **URL**, **Token** | **Priority** |
| **Lark** | **Webhook URL** | |
| **Lark Custom** | **App ID**, **App Secret**, and at least one receiver: **Open ID**, **User ID**, **Union ID**, **Email** or **Chat ID** | **Domain**, see [Lark Custom](#lark-custom) |
| **Mattermost** | **URL** of the server, **Token** of the incoming webhook | **Username** |
| **Microsoft Teams (Power Automate webhook)** | **Tenant ID**, **Client ID**, **Client Secret**, **Workflow Webhook URL** | **Message Body (JSON)** |
| **Ntfy** | **Server URL**, **Topic** | **Priority** from 1 to 5, **Tags** and **Actions** as JSON arrays, **Click URL**, and **Token** or **Username** and **Password** |
| **Opush** | **Push URL** | **Group** |
| **Telegram** | **Bot Token**, **Chat ID** as a number | **Message Thread ID** for a topic, **HTTP Proxy** |
| **WeCom** | **Webhook URL** | |

There is no built-in type for a webhook of your own. [Plugins](./plugins) can add more types, which appear in the same list. To write one, see [Notification plugins](/plugin/capabilities/notify).

### Dingding

DingTalk accepts messages for a custom robot only if they pass its security settings:

- **Signature**: enter the secret that starts with `SEC` as **Secret**.
- **Custom keywords** or **IP address** without a signature: leave **Secret** empty. With keywords, DingTalk refuses every message that contains none of them, so choose words that occur in all messages you want to receive. With IP addresses, add the public address of the server.

A signature is the simplest choice, because it does not depend on the text or the address. If a message is refused, the reason of DingTalk is in the log.

### Email

- **To** takes several addresses, separated by commas.
- **Encryption** takes one of these values:

  | Value | Connection |
  |---|---|
  | `tls` | Encrypted from the start, usually port 465 |
  | `starttls` | Upgraded with STARTTLS, usually port 587. Fails if the server does not offer it |
  | `opportunistic` | Upgraded if the server offers it, otherwise unencrypted |
  | `none` | Never encrypted |

- If **Encryption** is empty, `true` in **SSL** means `tls`, and `false` or nothing means `opportunistic`.
- Set **HTML** to `true` to send HTML. **HTML Template** replaces the built-in layout. The form lists the available placeholders, such as <span v-pre>`{{.Title}}`</span> and <span v-pre>`{{.Content}}`</span>.

### Lark Custom

- Each receiver you fill in gets one message, in the order of the form. Leave the others empty. If a message is refused, the receivers after it get none.
- **Domain** is the address of the service that gets the App ID, the App Secret and all messages, for example `https://open.feishu.cn` for Feishu or the address of a server of your own. Leave it empty for Lark, `https://open.larksuite.com`.
- `https://` can be left out if the address has a dot or a port. An address with a user name, a password, a query or a `#` is refused.

### Microsoft Teams

**Message Body (JSON)** is the body of an Adaptive Card, a JSON array. The form starts with an example and lists the placeholders, such as <span v-pre>`{{title}}`</span>, <span v-pre>`{{content}}`</span> and <span v-pre>`{{go_to_url}}`</span>.

## Make links in messages work

The messages of some channels, such as Microsoft Teams and Opush, include a link to the page concerned. Nginx UI builds it from the first address in [RPOrigins](./config-webauthn#rporigins). Without one, the link contains only the path and cannot be opened from another device.

## Troubleshooting

| Problem | Solution |
|---|---|
| **Failed to send test message** | Check that the required fields are filled in and that the server can reach the service. A test ends after 10 seconds. |
| The test arrives, but notifications do not | Check that the channel is **Enabled** and that **Level** includes the level of the message. |
| Messages stop | Look for `External notification` in the [log of Nginx UI](./troubleshooting#find-the-logs). It names the channel by its type, description and ID, and the reason of the failure without tokens and passwords. If the log says that the reason is not logged or hidden, it may contain a credential, and **Test** in the row of the channel does not show it either. Check the settings of the channel and the log of the service. |
| Site alerts do not arrive | Select the channel in the settings of the site, on the node that runs the check. |
| Telegram reports that the field `chat_id` is invalid | Enter the numeric ID, not the name of the chat. |
| Email reports `unencrypted connection` | The user name and password are not sent without encryption. Set **Encryption** to `tls` or `starttls`. |
| **This notification is disabled** | **Test** in the row works only for enabled channels. |

## Related

- [Dashboard](./dashboard)
- [Certificates](./certificates)
- [Back up and restore](./backup-restore)
- [Plugins](./plugins)
