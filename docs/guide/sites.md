# Sites

A site is one Nginx configuration file in the `sites-available` directory, with
its `server` blocks. Use **Manage Sites** to create, edit, enable and deploy
sites. To create your first one step by step, follow
[Create Your First Site](./first-site).

Changing a site needs an administrator. [Read-only users](./user-roles) can open
the list and the editor. If your account has two-factor authentication, Nginx UI
asks for it before the first change.

## Find a site

**Manage Sites** > **Sites List** shows every site with its addresses, proxy
targets, namespace, access setting and status.

- **Search** looks in the names and in the content of the files.
- The tabs above the list show one [namespace](./nodes-and-namespaces) each.
  **Local** shows the sites this server handles itself. Sites of a namespace
  that deploys only to other nodes appear in the tab of that namespace.

| Status | On disk | What visitors get |
| --- | --- | --- |
| **Enabled** | Linked from `sites-enabled` | The site |
| **Disabled** | Only in `sites-available` | Nothing from this site |
| **Maintenance** | A generated file in `sites-enabled` replaces the link | The maintenance page |

## Add a site

1. Open **Manage Sites** > **Add Site**.
2. Choose how to build the configuration:
   - **Quick Setup** generates it from a form. It covers **Reverse Proxy**,
     **Static Site** and **Redirect**.
   - **Advanced** starts from an empty server. You add directives and locations,
     or insert them from **Config Template**.
3. Enter the name, the namespace and the domains (`server_name`), then click
   **Next**.
4. Optionally link DNS records, then click **Next**.
5. In **Configure SSL**, get a certificate, use an existing one, or choose
   **Skip for now**. Finish the wizard.

The wizard saves the site as a disabled draft when you reach
**Configure SSL**. If you leave at that step, the draft stays in the list.

The name is the file name of the site. It cannot contain `/`, `\` or `..`, and it
cannot end in an extension of another file type, such as `.php` or `.txt`. A name
such as `example.com` or `example.com.conf` is fine.

## Edit a site

Click **Edit** in the list. The switch at the top right of the editor changes the
mode, and Nginx UI remembers it for each site.

| Mode | Use it for |
| --- | --- |
| **Basic Mode** | Directives, locations, upstreams, certificates and access settings as forms |
| **Advance Mode** | The whole file as text |

Save before you switch from **Advance Mode** to **Basic Mode**. The switch loads
the saved file, so unsaved text is lost. A file that Nginx UI cannot parse opens
only as text, with the message **Nginx Configuration Parse Error**.

### Basic Mode

- **Custom** holds text outside the `server` blocks, such as `map` directives.
- **Upstream** holds the `upstream` blocks of this site. **Use Existing Group**
  points locations at an [upstream group](./upstreams), and
  **Convert to Shared Group** turns a block of this site into one.
- **Server** has one tab for each `server` block.

In a server tab you can:

- drag directives and locations to change their order;
- click **Add Directive Below**, then choose **Single Directive** or
  **Multi-line Directive**;
- click **Add Location**, and choose a group under **Proxy to upstream**;
- edit an included file in place: open the details of an `include` directive.
  This file has its own **Save** button;
- turn on **Access Log** to give the server its own log file.

### Templates and snippets

Open the **Config Template** tab on the right, choose a template and click
**View**. Fill in its values and click **Add**. The directives and locations go
into the open server tab. Your own [snippets](./snippets) are listed first.
Nothing is written until you save.

### Quick Setup on an existing site

**Quick Setup** in the editor opens the form of the wizard, filled in from the
current file.

::: warning
**Generate Config** replaces the whole configuration of the site. Directives and
locations you added yourself are lost. Use **History** to get them back.
:::

### HTTPS

An enabled site without HTTPS shows the **HTTPS** card in **Basic Mode**. A server
that already uses HTTPS shows its certificate, and **Change Certificate** picks
another one. See [Certificates](./certificates).

### Access and passwords

Each server and location has its own access settings:

- **Access Control** applies an [access list](./access-lists).
- **Password Protection** applies a [password file](./basic-auth).

To block addresses from public lists, see [Blocklists](./blocklists). To change
the access of several sites at once, select them in the list and click **Access**.

## What happens when you save

| Site | On save |
| --- | --- |
| Enabled | Nginx UI writes the file, runs the configuration test and reloads Nginx |
| Disabled | Nginx UI writes the file. Nginx tests it when you enable the site |
| In maintenance | Nginx UI writes the file. It takes effect when maintenance ends |

If the test or the reload fails, Nginx UI puts the previous file back and shows
the error. Nginx keeps running with the previous configuration. The test always
covers the whole Nginx configuration, so an error in another file also stops the
save.

::: warning
When a save fails in **Advance Mode**, the editor loads the saved file again and
your changes are gone. Copy the text before you save a larger change.
:::

Some directives, such as the njs and Perl ones, need an extra confirmation. See
[Restricted directives](./configs#restricted-directives).

## Enable or disable a site

1. In the list, or under **Basic** in the editor, open the **Status** menu.
2. Choose **Enabled** or **Disabled** and confirm.

Enabling a site tests the configuration and reloads Nginx. If this fails, the
site stays disabled. Disabling a site also pauses the automatic renewal of its
certificates until you enable it again.

To change several sites, select them and use the buttons at the bottom of the
page.

## Show a maintenance page

1. Open the **Status** menu and choose **Maintenance**.
2. Optionally enter the start and end time, a contact and more information for
   the page. Nginx UI only displays the times. It does not start or end
   maintenance by itself.
3. Click **Next** and confirm.

To end maintenance, set the status to **Enabled**.

Certificates can still be renewed over HTTP-01 during maintenance. To keep using
the site yourself, set **Maintenance bypass IP** in **Preference** > **Nginx**
before you start. To use your own page, see
[Maintenance Page](./config-nginx#maintenance-page).

## Duplicate, rename or delete a site

- **Duplicate** in the list copies the file under a new name. The copy is
  disabled and has no namespace, description or sync nodes. Change its
  `server_name` before you enable it.
- **Rename** is under **Basic** in the editor. The history and the certificates
  stay linked to the site. You cannot rename a site in maintenance. The new
  name stays, even when the configuration test then fails.
- **Delete** in the list works only for a disabled site. It also removes the
  certificate records of the site, so these certificates are no longer renewed.

::: warning
Nginx UI keeps no copy of a deleted site. Duplicate it, or
[back up](./backup-restore) the configuration, if you may need it again.
:::

## Deploy a site to other nodes

1. Open the site and go to the **Basic** tab on the right.
2. Choose a **Namespace**, select nodes under **Synchronization**, or both.
   **Sync Preview** shows every node that receives the site.
3. Click **Save**.

From then on, saving, renaming, enabling, disabling and deleting the site is
repeated on these nodes, and so is maintenance. The access lists, password files,
snippets and certificates the site uses are sent along. A notification reports the
result for each node. See
[Nodes and namespaces](./nodes-and-namespaces) and
[Sites and streams synced to other nodes](./manage-multi-host-nginx-with-cluster#sites-and-streams-synced-to-other-nodes).

## Restore an earlier version

Nginx UI keeps the previous content each time you save a change.

1. Switch the editor to **Advance Mode**.
2. Click **History**.
3. Select one version and click **Compare with Current**, or select two and click
   **Compare Selected**.
4. Click **Restore this version**. The text goes into the editor.
5. Click **Save**.

## Sites managed by an ingress

A site with an **Ingress** tag is generated by an [ingress](./ingress). Its
editor is locked, because the ingress overwrites it. **Edit anyway** unlocks it
for a temporary change.

## Troubleshooting

| Problem | Cause and solution |
| --- | --- |
| Saving fails with an error about another file | The test covers the whole configuration. Fix the file the error names, or disable that site. |
| The second domain of a site returns `404` | A reverse proxy from **Quick Setup** contains `if ($host != $server_name)`, and `$server_name` is only the first domain. Remove this block, or create one site for each domain. |
| **Delete** is not available | The site is enabled, in maintenance, or managed by an ingress. |
| An enabled site does not answer | `nginx.conf` has to include `sites-enabled`. Open **System** > **Self Check**. |
| A location ignores a change to a template | Templates are copied into the site. Use an [included snippet](./snippets#using-a-snippet) to change several sites at once. |

## Related

- [Create Your First Site](./first-site)
- [Certificates](./certificates)
- [Snippets](./snippets)
- [Protect Sites](./protect-sites)
- [Streams](./streams)
