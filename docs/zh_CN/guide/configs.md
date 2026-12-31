# 配置文件

**配置管理** 是 Nginx 配置目录的文件管理器，适合编辑既不是站点也不是 Stream 的文件，例如 `nginx.conf` 或 `conf.d` 中的文件。其他文件可以使用[站点](./sites)、[Stream](./streams) 和[片段](./snippets)，它们提供表单和更多检查。

修改文件需要管理员权限。[只读用户](./user-roles)可以查看文件，但看不到私钥、密码文件等机密内容。如果您的账户启用了两步验证，Nginx UI 会在修改前要求验证。

## 查找和编辑文件 {#find-and-edit-a-file}

1. 打开 **配置管理**。点击 **修改** 打开文件夹或文件。**搜索** 会同时查找名称和内容。
2. 编辑文本。**代码格式化** 可以整理缩进。
3. 点击 **保存**。

Nginx UI 会写入文件，测试整个 Nginx 配置并重载 Nginx。如果测试或重载失败，会恢复原来的文件并显示错误。您的文本仍保留在编辑器中，修正后可以再次保存。

列表中的星标用于收藏文件，收藏的文件会显示在 **首页**。

## 创建文件或文件夹 {#create-a-file-or-a-folder}

1. 打开要存放它的文件夹。
2. 点击 **创建文件** 或 **创建文件夹**。
3. 对于文件，在右侧输入名称，填写内容，然后点击 **保存**。

新文件与修改一样会经过测试。如果 Nginx 拒绝，文件会被移除。

允许使用以下名称：

| 文件夹 | 名称 |
| --- | --- |
| 任意 | 以 `.conf` 结尾的名称，以及标准文件 `mime.types`、`fastcgi_params`、`fastcgi.conf`、`scgi_params`、`uwsgi_params`、`proxy_params`、`koi-utf`、`koi-win` 和 `win-utf` |
| 除站点和 Stream 文件夹之外 | 证书、密钥和密码文件：`.pem`、`.crt`、`.cer`、`.key`、`.csr`、`.crl`、`.ca-bundle` 和 `.htpasswd` |
| `sites-*` 和 `streams-*` | 还可以使用没有扩展名的名称或域名，但不能使用其他文件类型的扩展名，例如 `.php`、`.txt` 或 `.sh` |

内容必须是 UTF-8 文本。

## 比较和恢复版本 {#compare-and-restore-versions}

每次保存修改时，Nginx UI 都会保留之前的内容。

1. 打开文件，点击 **历史**。
2. 选择一个版本并点击 **与当前的比较**，或者选择两个版本并点击 **比较选定**。
3. 点击所需版本上方的 **恢复此版本**，其内容会进入编辑器。
4. 点击 **保存**。

## 重命名或删除 {#rename-or-delete}

**重命名** 和 **删除** 位于列表中。删除时，需要输入对话框中显示的确认文字。

::: warning 注意
- 重命名和删除不会测试配置，也不会重载 Nginx。如果其他文件仍引用原来的名称，Nginx 会在下一次测试、重载或启动时失败。请先移除对应的 `include`。
- 删除文件会同时删除它的历史记录。删除文件夹会删除其中的所有内容。
:::

`nginx.conf` 以及 `sites-available`、`sites-enabled`、`streams-available`、`streams-enabled` 和 `conf.d` 文件夹不能删除。由 [Ingress](./ingress) 管理的站点或上游文件在这里是锁定的。

## 将文件发送到其他节点 {#send-files-to-other-nodes}

### 单个文件 {#one-file}

1. 打开文件，在右侧的 **部署** 中选择节点。
2. 勾选 **覆盖**，以替换节点上的同名文件。不勾选时，已有该文件的节点会拒绝接收。
3. 点击 **保存**。

之后每次保存都会再次发送文件，因此请保持 **覆盖** 勾选，使节点保持最新。重命名会在这些节点上重复执行。删除文件时，可以在对话框中选择同时删除它的节点。

### 整个文件夹 {#a-whole-folder}

1. 在列表中点击文件夹的 **部署**。
2. 选择节点，然后点击 **确定**。**覆盖** 默认勾选。

文件夹中的所有配置文件会一次性发送。之后在其中创建或保存的文件也会发送到相同的节点。

每个节点在使用文件之前都会先测试，如果该节点的 Nginx 拒绝，就会回滚。单个文件的结果会以通知显示。关于已禁用的节点，参见[同步到其他节点的配置文件和证书](./manage-multi-host-nginx-with-cluster#configuration-files-and-certificates-synced-to-other-nodes)。

## 受限指令 {#restricted-directives}

有些指令会把代码加载到 Nginx 中，或者让 Nginx 写入文件、以更高的权限运行。未经确认，Nginx UI 不会保存这些指令。站点、Stream 和被引用的文件同样适用。

| 受限内容 | 示例 |
| --- | --- |
| njs 和 Perl | `js_*`、`perl`、`perl_*`，以及加载其模块的 `load_module` |
| Nginx 启动时运行的 Lua | `init_by_lua*`、`lua_package_path`、`lua_package_cpath` |
| RTMP 模块的命令 | `exec`、`exec_*` |
| OpenSSL 引擎 | `ssl_engine`、以 `engine:` 开头的密钥 |
| 让 Nginx 在日志、缓存和临时目录之外写入文件 | `access_log /etc/cron.d/job`、`access_log /etc/nginx/logs/site.log` |
| 来自其他位置的文件 | Nginx 配置目录和 `/etc/letsencrypt` 等少数系统目录之外的 `include`、模块目录之外的 `load_module` |
| 提高 Nginx 的权限 | `master_process off`、`docker` 或 `sudo` 等 worker 用户组 |
| 容器运行时的控制套接字 | `proxy_pass http://unix:/var/run/docker.sock:/` |

要保存这样的文件：

1. 为您的账户启用[两步验证](./mfa)。未启用时，Nginx UI 会拒绝保存，并提供 **前往设置** 按钮。
2. 点击 **保存**。**应用受限的 nginx 指令？** 对话框会列出这些指令以及包含它们的文件，并说明每条指令受限的原因。如果原因是所保存文件中的路径，还会显示该路径。改用允许的路径就不需要确认。
3. 确认这些指令由您编写，或者来源可信，然后点击 **仍然应用**。

::: warning 注意
只确认您理解的内容。这些指令可能让其编写者控制整台服务器。
:::

- 包含受限指令的文件不会发送到其他节点。请在每个需要它的节点上分别保存。
- [访问令牌](./cli)和 [MCP](./mcp) 不能保存这些指令。
- `user root` 始终会被拒绝。

### 日志路径 {#log-paths}

`access_log` 和 `error_log` 本身不受限制，受限的只是某些路径。请使用 Nginx 日志目录下的绝对路径，该目录通常是 `/var/log/nginx/`。子目录也可以，但需要先创建，因为 Nginx 不会自动创建：

```nginx
access_log /var/log/nginx/example.com/access.log;
```

- Nginx 配置目录受保护，例如 `/etc/nginx/logs/site.log`。当 Nginx 的 prefix 是 `/etc/nginx` 时，`logs/site.log` 这样的相对路径也会落在该目录中。`LogDirWhiteList` 不会改变这一点。
- 如果日志目录在其他位置，例如 `/data/logs`，管理员可以把它加入 [`LogDirWhiteList`](./config-nginx#logdirwhitelist)。

在编辑器中，管理员看到的是上文所述的确认对话框（其中会写明路径），而不是错误消息。对于被引用的文件，对话框只写明指令和文件。

## 故障排查 {#troubleshooting}

| 消息 | 原因和解决方法 |
| --- | --- |
| **文件名不允许** | 名称不符合上表的规则。请加上 `.conf`。 |
| **包含的路径不是普通文件** | 某个 `include` 匹配到了文件夹或设备。请使用更精确的匹配模式。 |
| **… 的日志路径位于受保护的位置，或者无法检查** | 参见[日志路径](#log-paths)。如果路径已经在日志目录中，请检查 Nginx UI 能否连接到运行 Nginx 的服务器或容器。 |
| **包含的文件 … 中 … 的日志路径不被允许** | 该路径写在消息提到的文件里。请打开该文件，按[日志路径](#log-paths)中的说明修改。 |
| **文件已存在** | 已有同名文件。请打开它，或者换一个名称。 |

## 相关内容 {#related}

- [站点](./sites)
- [片段](./snippets)
- [Nginx 设置](./config-nginx)
- [节点和命名空间](./nodes-and-namespaces)
- [备份与恢复](./backup-restore)
