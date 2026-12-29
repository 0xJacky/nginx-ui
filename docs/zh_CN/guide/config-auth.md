# Auth
从 v2.0.0-beta.26 版本开始，您可以在配置文件的 `auth` 部分设置登录保护选项。

`IPWhiteList` 和 `TrustedProxies` 只能在 `app.ini` 中或通过[环境变量](./env#auth)设置。管理员还可以在 **偏好设置** > **认证** 中修改 `BanThresholdMinutes`、`MaxAttempts`、`MFARequired` 和 `MFARequiredForSSO`。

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

一旦您设置了 `IPWhiteList`，只有来自列表中的 IP 地址以及 `127.0.0.1` 和 `::1` 的用户可以访问 Nginx UI，
其他人将收到 `403 Forbidden` 错误。

每一项可以是 IPv4 或 IPv6 地址，也可以是 CIDR 网段。如果想限制谁能打开登录页，请参阅
[限制对 Nginx UI 的访问](./nginx-proxy-example#restrict-access-to-nginx-ui)。

## TrustedProxies
- 类型：`string`
- 版本：`>= v2.6.0`
- 示例：`127.0.0.1`

```ini
[auth]
TrustedProxies = 127.0.0.1
TrustedProxies = ::1
TrustedProxies = 10.0.0.0/8
```

`TrustedProxies` 决定哪些直接连接的代理 IP 地址或 CIDR 网段可以提供 `X-Forwarded-For` 和 `X-Real-IP`。
Nginx UI 不在反向代理之后时请留空。官方 Docker 镜像只会自动信任其内置的回环 Nginx 代理。
自定义反向代理必须明确列出，修改此设置后需要重启应用。切勿使用 `0.0.0.0/0` 或 `::/0`。
`[server]` 部分中 `TrustedProxies` 的条目同样有效。

## BanThresholdMinutes
- 类型：`int`
- 默认值：`10`

统计同一 IP 地址登录失败次数的时间窗口长度，单位为分钟。窗口从第一次失败开始。当该地址的失败次数达到
`MaxAttempts` 时，会被禁止登录，直到窗口结束。使用默认值时，即第一次失败后的 10 分钟。登录成功会清零计数。

## MaxAttempts
- 类型：`int`
- 默认值：`10`

同一 IP 地址在 `BanThresholdMinutes` 内登录失败多少次后会被封禁。该限制针对 IP 地址，而不是用户名。
如需提前解除封禁，参阅[解除对 IP 地址的封禁](./users#unblock-an-address)。

这两项设置也限制已登录的账户在确认受保护操作时输入错误 TOTP 验证码或恢复代码的次数。该限制按账户计算。

## SecureSessionTimeoutMinutes
- 类型：`int`
- 默认值：`10`
- 版本：`>= v2.6.0`

一次成功的 TOTP 或 Passkey 验证可以授权受保护操作多少分钟。此设置不影响普通登录会话的有效期。
该值必须为正数；缺失、为零或为负数时使用默认的 10 分钟。

## MFARequired
- 类型：`bool`
- 默认值：`false`，新安装的实例会保存为 `true`
- 版本：`>= v2.9.0`
- 环境变量：`NGINX_UI_AUTH_MFA_REQUIRED`

要求每个账户在下次登录时使用 TOTP 或可用的 Passkey。已有会话不受影响。关闭此全局设置后，
针对单个账户的 MFA 要求仍然有效。

安装向导，以及在未使用过的数据库中创建[预定义用户](./env#predefined-user)的跳过安装模式部署，会开启此项，除非设置了
`NGINX_UI_AUTH_MFA_REQUIRED=false` 或在安装向导中关闭了开关。在预置的 `app.ini` 中写入
`MFARequired = false` 不能关闭此项，因为 Nginx UI 首次启动时会保存所有配置项；请使用环境变量。已有实例升级后保持原值。详见 [MFA 策略与恢复](./mfa#new-installations)。

## MFARequiredForSSO
- 类型：`bool`
- 默认值：`false`
- 版本：`>= v2.9.0`
- 环境变量：`NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO`

开启后，OIDC 和 Casdoor 登录也需要本地 MFA：已绑定的账户需要验证，需要 MFA 的账户需要先完成绑定。参阅 [MFA 策略与恢复](./mfa)。
