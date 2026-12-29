# 节点

Name、ICPNumber 和 PublicSecurityNumber 也可以在 **偏好设置** > **节点** 中修改，其他选项在那里只读。

## Name
- 类型：`string`
- 版本：`>= v2.0.0-beta.37`

本机的名称，显示在侧边栏顶部的节点切换器中。留空时显示为 **本地**。

## Secret
- 类型：`string`
- 版本：`>= v2.0.0-beta.37`

其他 Nginx UI [把本机添加为节点](./nodes-and-namespaces#add-a-node)时需要的密钥，在 **偏好设置** > **节点** 中显示为 **节点密钥**。

通过 `X-Node-Secret` 请求头发送它，还可以在不使用密码的情况下访问 Nginx UI API。请像管理员密码一样保管它。

## SkipInstallation
- 类型：`boolean`
- 默认值：`false`
- 版本：`>= v2.0.0-beta.37`

设置为 `true` 可以跳过安装向导。
当您希望使用相同的配置文件或环境变量将 Nginx UI 部署到多个服务器时，这非常有用。

如果跳过安装，并且没有设置 `App.JwtSecret` 和 `Node.Secret`，
Nginx UI 会为这两个选项各生成一个随机的 UUID 值。

在未使用过的数据库中创建[预定义用户](./env#predefined-user)时，Nginx UI 还会像安装向导一样开启 `Auth.MFARequired`。
设置 `NGINX_UI_AUTH_MFA_REQUIRED=false` 可以关闭；共享 `app.ini` 中的 `MFARequired = false` 不能关闭此项。

## UpgradeChannel
- 类型：`string`
- 默认值：空，等同于 `stable`
- 可选值：`stable`、`prerelease`、`dev`
- 版本：`>= v2.6.1`

打开 **系统** > **升级** 时选中的[发布通道](./upgrade#release-channels)。Nginx UI 会把您上次升级使用的通道保存在这里。

## ICPNumber
- 类型：`string`
- 默认值：空
- 版本：`>= v2.0.0-beta.42`

显示在页脚的 ICP 备案号。仅在网站托管于中国大陆时需要。

## PublicSecurityNumber
- 类型：`string`
- 默认值：空
- 版本：`>= v2.0.0-beta.42`

显示在页脚的公安备案号。仅在网站托管于中国大陆时需要。
