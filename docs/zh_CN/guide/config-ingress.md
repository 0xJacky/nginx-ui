# Ingress

- 版本：`>= v2.9.0`

这些设置用于 [Ingress API](./ingress)，外部控制器通过它发布反向代理入口。它们不在 **偏好设置** 页面中，请在 `app.ini`
或环境变量中修改，然后重启 Nginx UI。

```ini
[ingress]
AllowedBackends          = 127.0.0.1/32
AllowedBackends          = ::1/128
ReconcileIntervalMinutes = 5
```

## AllowedBackends

- 类型：`string`，可重复
- 默认值：`127.0.0.1/32`、`::1/128`
- 版本：`>= v2.9.0`
- 环境变量：`NGINX_UI_INGRESS_ALLOWED_BACKENDS`

Ingress 的 backend server 可以指向的网段（CIDR）或单个地址，这些地址上的任意端口都允许。如果 Ingress 中有 server
不在此列表内，API 会拒绝并返回错误 `40005`。

Ingress 让远程控制器决定 Nginx 把请求发往哪里。这个列表可以防止出错或被入侵的控制器把 Nginx 指向其他主机，因此请只添加
backend 所在的网段：

```ini
[ingress]
AllowedBackends = 127.0.0.1/32
AllowedBackends = 192.0.2.0/24
```

您填写的条目会取代默认值。不写这个键或留空时使用默认值。不是地址或网段的条目会被忽略，并记录到日志。

在环境变量中，用逗号分隔多个条目：

```bash
NGINX_UI_INGRESS_ALLOWED_BACKENDS=127.0.0.1/32,192.0.2.0/24
```

## ReconcileIntervalMinutes

- 类型：`int`
- 默认值：`5`
- 最小值：`1`
- 版本：`>= v2.9.0`
- 环境变量：`NGINX_UI_INGRESS_RECONCILE_INTERVAL_MINUTES`

Nginx UI 每隔多少分钟把生成的文件与 Ingress 比较一次。每次调和都会重写被手动修改的文件，刷新证书到期时间和 server
健康状态，并恢复证书签发。无论间隔是多少，第一次调和都在 Nginx UI 启动一分钟后运行。小于 `1` 的值按默认值处理。
