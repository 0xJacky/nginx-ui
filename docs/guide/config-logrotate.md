# Logrotate

**logrotate** rotates, compresses and removes log files, so that they do not fill the disk.

If Nginx UI runs on the host, you usually do not need this section: most Linux distributions already run logrotate on a
schedule. In a Docker container nothing does, so turn the option on there. Nginx UI then runs the command at the interval
you set.

You can change **Enable Logrotate** and **Interval** in **Preference** > **Logrotate**.

## Enabled

- Type: `bool`
- Default: `false`

This option turns on the scheduled logrotate task of Nginx UI.

## CMD

- Type: `string`
- Default: `logrotate /etc/logrotate.d/nginx`

This option sets the command that Nginx UI runs. It can only be changed in `app.ini` or with the environment variable
`NGINX_UI_LOGROTATE_CMD`.

## Interval

- Type: `int`
- Default: `1440`

This option sets the time between two runs in minutes. The minimum is `1`.
