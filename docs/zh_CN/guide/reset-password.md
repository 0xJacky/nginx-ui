# 重置初始用户密码

`reset-password` 命令允许您将初始管理员账户的密码重置为随机生成的 12 位密码，由字母、数字和特殊符号组成。它还会重新启用该账户并恢复其管理员角色，因此可用于账户被禁用或变为只读的情况。如果已经没有管理员能够登录，例如唯一的管理员[由 OIDC 创建](./config-oidc#creating-users-on-the-first-login)且已退出所有用户组，也可以用它恢复访问。

此功能在 `v2.0.0-rc.4` 版本中引入。

## 使用方法 {#usage}

要重置初始用户的密码，请运行：

```bash
nginx-ui reset-password --config=/path/to/app.ini
```

此命令将：
1. 生成一个安全的随机密码（12 个字符）
2. 重置初始用户账户（用户 ID 1）的密码
3. 结束该用户的所有会话
4. 在应用程序日志中输出新密码

## 参数 {#parameters}

- `--config`：Nginx UI 配置文件的路径，默认为当前目录中的 `app.ini`

## 示例 {#example}

```bash
# 重置密码
nginx-ui reset-password --config=/path/to/app.ini

# 输出将包含生成的密码
2025-03-03 03:24:41     INFO    user/reset_password.go:52       confPath: ../app.ini
2025-03-03 03:24:41     INFO    user/reset_password.go:59       dbPath: ../database.db
2025-03-03 03:24:41     INFO    user/reset_password.go:92       User: root, Password: X&K^(X0m(E&&
```

## 配置文件位置 {#configuration-file-location}

- 如果您使用 Linux 一键安装脚本安装的 Nginx UI，配置文件位于：
  ```
  /usr/local/etc/nginx-ui/app.ini
  ```
  
  您可以直接使用以下命令：
  ```bash
  nginx-ui reset-password --config /usr/local/etc/nginx-ui/app.ini
  ```

## Docker 使用方法 {#docker-usage}

如果您在 Docker 容器中运行 Nginx UI，需要使用 `docker exec` 命令：

```bash
docker exec -it <nginx-ui-container> nginx-ui reset-password --config=/etc/nginx-ui/app.ini
```

请将 `<nginx-ui-container>` 替换为您实际的容器名称或 ID。

## 注意事项 {#notes}

- 如果您忘记了初始管理员密码，此命令很有用
- 新密码将显示在日志中，请确保立即复制它
- 您必须有权访问服务器的命令行才能使用此功能
- 数据库文件必须存在才能使此命令正常工作
- 此命令不会更改双因素认证。如果第二因素也已丢失，请同时运行 [`reset-mfa`](./mfa#resetting-lost-credentials)
- 如果该用户曾被禁用，其创建的访问令牌会被吊销。请在登录后创建新令牌
- 如需重置其他用户的密码，请由管理员在[**用户管理**](./users#change-a-user)中操作
