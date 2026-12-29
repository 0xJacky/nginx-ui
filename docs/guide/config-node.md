# Node

The Name, ICPNumber and PublicSecurityNumber options can also be changed in **Preference** > **Node**. The other options are read-only there.

## Name
- Type: `string`
- Version: `>= v2.0.0-beta.37`

The name of this server, shown in the node switcher at the top of the sidebar. When it is empty, the switcher shows **Local**.

## Secret
- Type: `string`
- Version: `>= v2.0.0-beta.37`

The secret another Nginx UI needs to [add this server as a node](./nodes-and-namespaces#add-a-node). It is shown as **Node Secret** in **Preference** > **Node**.

It also gives access to the Nginx UI API without a password, when it is sent in the `X-Node-Secret` header. Treat it like an administrator password.

## SkipInstallation
- Type: `boolean`
- Default: `false`
- Version: `>= v2.0.0-beta.37`

Set this option to `true` to skip the setup wizard.
This is particularly useful when you want to deploy Nginx UI to
multiple servers using the same configuration file or environment variables.

If you skip the setup and do not set `App.JwtSecret` and `Node.Secret`,
Nginx UI generates a random UUID value for these two options.

When the [predefined user](./env#predefined-user) is created in an unused database, Nginx UI also turns on
`Auth.MFARequired`, as the install wizard does. Set `NGINX_UI_AUTH_MFA_REQUIRED=false` to opt out; an
`MFARequired = false` line in a shared `app.ini` does not.

## UpgradeChannel
- Type: `string`
- Default: empty, which means `stable`
- Values: `stable`, `prerelease`, `dev`
- Version: `>= v2.6.1`

The [release channel](./upgrade#release-channels) that **System** > **Upgrade** selects when you open it. Nginx UI stores the channel of your last upgrade here.

## ICPNumber
- Type: `string`
- Default: empty
- Version: `>= v2.0.0-beta.42`

The ICP filing number shown in the page footer. Only needed for sites hosted in mainland China.

## PublicSecurityNumber
- Type: `string`
- Default: empty
- Version: `>= v2.0.0-beta.42`

The public security filing number shown in the page footer. Only needed for sites hosted in mainland China.
