# 终端

Web 终端会在运行 Nginx UI 的服务器上打开一个 shell，用于完成网页界面未涵盖的操作。

::: warning 警告
该 shell 拥有 Nginx UI 进程的权限，通常是 `root`。请只在 HTTPS 下使用。通过 `localhost` 以外的 HTTP 地址访问时，页面会显示警告，因为您输入的所有内容都可能在网络上被读取。
:::

## 使用条件 {#requirements}

- 管理员账户。[只读用户](./user-roles)看不到该菜单，访问令牌也无法打开终端。
- 如果您的账户绑定了第二因素，打开会话前需要先验证。
- Windows 系统需要 Windows 10 1809 或更高版本。
- Nginx UI 前面的反向代理必须转发 WebSocket 连接，参见 [Nginx 代理示例](./nginx-proxy-example)。

## 打开会话 {#open-a-session}

1. 打开 **终端**。
2. 如果 Nginx UI 要求，请验证第二因素。
3. 使用操作系统的用户登录。这不是您的 Nginx UI 账户。

如需跳过第 3 步，请设置其他[启动命令](#change-the-shell)。

底部的状态栏显示系统版本、运行时间、负载、CPU、内存和磁盘。

## 使用多个会话 {#work-with-several-sessions}

- 点击加号图标可打开新标签页，每个标签页都是独立的 shell。
- 点击标签页的关闭图标可结束对应的 shell。

离开页面、刷新页面或连接断开时，会话随即结束，Nginx UI 会停止该 shell。耗时较长的任务请在 `tmux` 或 `screen` 等工具中运行，这样关闭终端后任务仍会继续。

## 在其他节点上操作 {#work-on-another-node}

先在节点切换器中选择节点，再打开 **终端**，shell 将在该节点上运行。第二因素在您登录的实例上验证。

如果 Nginx UI 运行在容器中，shell 也运行在容器中，而不是宿主机上。

## 向助手提问 {#ask-the-assistant}

点击 **显示助手** 可在终端旁打开[助手](./assistant)。它知道服务器的操作系统、版本、内核和架构，但看不到终端的输出，请把相关内容复制到聊天中。它不能执行命令。

## 更换 shell {#change-the-shell}

终端启动的程序在 `app.ini` 中设置，网页界面的 **偏好设置** > **终端** 只显示当前值。

1. 在 `app.ini` 中设置 `StartCmd`：

   ```ini
   [terminal]
   StartCmd = bash
   ```

2. 重启 Nginx UI。

`StartCmd` 只接受不带参数的程序。默认值和安全影响参见 [终端设置](./config-terminal)。

## 故障排查 {#troubleshooting}

| 问题 | 原因与解决方法 |
|---|---|
| 立即出现 **此终端连接已断开。请根据需要刷新。** | shell 未能启动或已经退出。请在 [Nginx UI 日志](./troubleshooting#find-the-logs)中查找 `start pty error`，并确认 `StartCmd` 中的程序存在 |
| 会话打开后立即关闭 | 在 Linux 上，只有 Nginx UI 以 `root` 运行时 `login` 才能工作。请将 `StartCmd` 设为 `bash` 等 shell |
| 无法打开会话，且自我检查中的 **WebSocket** 一项为红色 | 参见 [WebSocket 连接失败](./troubleshooting#websocket-connections-fail) |
| 在 Windows 上找不到 `powershell.exe` 或其他程序 | 填写完整路径，或将其所在目录加入 Nginx UI 的 `PATH` |

## 相关内容 {#related}

- [终端设置](./config-terminal)
- [AI 助手](./assistant)
- [用户角色](./user-roles)
- [故障排查](./troubleshooting)
