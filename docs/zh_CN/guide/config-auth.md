# Auth
从 v2.0.0-beta.26 版本开始，您可以在配置文件的 `auth` 部分设置授权选项。

## IPWhiteList
- 类型：`string`
- 示例：`10.0.0.1` 或 `192.168.1.0/24`

```ini
[auth]
IPWhiteList = 10.0.0.1
IPWhiteList = 192.168.1.0/24
IPWhiteList = 2001:db8:1234::/48
```

默认情况下，如果您没有设置 `IPWhiteList`，所有 IP 地址都允许访问 Nginx UI。

一旦您设置了 `IPWhiteList`，只有列表中和 `127.0.0.1` 的 IP 地址的用户可以访问 Nginx UI，
其他人将收到 `403 Forbidden` 错误。

每一项可以是 IPv4 或 IPv6 地址，也可以是 CIDR 网段。如果想限制谁能打开登录页，请参阅
[限制对 Nginx UI 的访问](./nginx-proxy-example.md#限制对-nginx-ui-的访问)。

## BanThresholdMinutes
- Type: `int`
- 默认值：`10`

默认情况下，如果用户在 10 分钟内登录失败 10 次，用户将被禁止登录 10 分钟。

## MaxAttempts
- Type: `int`
- 默认值：`10`

默认情况下，用户可以在 10 分钟内尝试登录 10 次。

## MFARequired
- 类型：`bool`
- 默认值：`false`，新安装的实例会保存为 `true`
- 环境变量：`NGINX_UI_AUTH_MFA_REQUIRED`

要求每个账户在下次登录时使用 TOTP 或可用的 Passkey。已有会话不受影响。关闭此全局设置后，
针对单个账户的 MFA 要求仍然有效。

安装向导，以及在未使用过的数据库中创建预定义用户的跳过安装模式部署，会开启此项，除非设置了
`NGINX_UI_AUTH_MFA_REQUIRED=false` 或在安装向导中关闭了开关。在预置的 `app.ini` 中写入
`MFARequired = false` 不能关闭此项，因为 Nginx UI 首次启动时会保存所有配置项；请使用环境变量。已有实例升级后保持原值。详见 [MFA 策略与恢复](/guide/mfa#new-installations)（英文）。

## MFARequiredForSSO
- 类型：`bool`
- 默认值：`false`
- 环境变量：`NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO`

开启后，OIDC 和 Casdoor 登录也需要本地 MFA：已绑定的账户需要验证，需要 MFA 的账户需要先完成绑定。
