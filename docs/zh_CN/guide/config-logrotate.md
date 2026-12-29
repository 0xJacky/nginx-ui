# Logrotate

**logrotate** 用于轮转、压缩和删除日志文件，避免日志占满磁盘。

如果 Nginx UI 直接运行在主机上，通常不需要配置本节：大多数 Linux 发行版已经定时运行 logrotate。Docker 容器中没有这样的定时任务，因此需要在容器中启用此选项。启用后，Nginx UI 会按您设置的间隔执行命令。

您可以在 **偏好设置** > **Logrotate** 中修改 **启用 Logrotate** 和 **间隔**。

## Enabled

- 类型：`bool`
- 默认值：`false`

此选项用于启用 Nginx UI 的 logrotate 定时任务。

## CMD

- 类型：`string`
- 默认值：`logrotate /etc/logrotate.d/nginx`

此选项用于设置 Nginx UI 执行的命令，只能在 `app.ini` 中或通过环境变量 `NGINX_UI_LOGROTATE_CMD` 修改。

## Interval

- 类型：`int`
- 默认值：`1440`

此选项用于设置两次执行之间的间隔，单位为分钟，最小值为 `1`。
