# MCP 模块

## 简介

MCP（Model Context Protocol）是 Nginx UI 提供的一个特殊接口，允许 AI 代理与 Nginx UI 交互。通过 MCP，AI 模型可以访问和管理 Nginx 配置文件、执行 Nginx 相关操作（如重启、重载）以及获取 Nginx 运行状态。

## 功能概览

MCP 模块分为以下五部分功能：

- [配置文件管理](./mcp-config) - 管理 Nginx 配置文件的各种操作
- [Nginx 服务管理](./mcp-nginx) - 控制和监控 Nginx 服务状态
- [证书管理](./mcp-certificate) - 列出证书并签发新证书
- [上游状态](./mcp-upstream) - 查看哪些后端服务器有响应
- [流量检测](./mcp-inspect) - 分析请求、攻击和客户端，并封锁客户端

插件可以添加更多工具，参见[插件的 MCP 工具](/zh_CN/plugin/capabilities/mcp)。

## 接口

MCP 接口通过 `/mcp` 提供 Streamable HTTP 传输。将 OpenCode 等客户端的连接地址设置为此 URL，并通过 HTTP POST 发送 JSON-RPC 请求。初始化会直接返回 JSON-RPC 响应，无需先建立 SSE 连接。

对于使用会话的协议版本，初始化响应会包含 `Mcp-Session-Id` 响应头。后续请求都应携带此请求头，包括用于建立服务器事件流的 GET 请求。客户端也可以通过 `MCP-Protocol-Version` 请求头标识 Streamable HTTP GET 请求。

旧式 HTTP+SSE 客户端仍受支持：向 `/mcp` 发送不带上述两个请求头的 GET 请求会建立旧式 SSE 流，并通过事件告知客户端使用 `/mcp_message?sessionId=...` 作为消息端点。两种传输方式使用相同的认证机制和工具权限范围。

## 认证 {#authentication}

在 **偏好设置** > **访问令牌** 中创建服务令牌，并仅授予客户端所需的最小 MCP 权限范围：

- `mcp:read` 允许读取资源和调用只读工具，已存储的密钥会被隐藏：`nginx_config_get` 拒绝读取机密文件（如私钥和密码文件）和日志文件，`nginx_config_history` 会将这些文件的历史版本内容替换为 `__NGINX_UI_REDACTED__`。
- `mcp:write` 允许调用会修改状态的工具，并包含 MCP 读取权限，也可以通过 `nginx_config_get` 读取机密文件。只有管理员可以创建带此权限范围的令牌。插件的工具也需要它。

通过 `Authorization` 请求头发送令牌：

```http
Authorization: Bearer nui_pat_...
```

令牌仅显示一次。请将其保存在密钥管理器中，并尽可能设置过期时间。URL 查询参数中的凭据会被拒绝，以防止凭据通过日志和浏览器历史记录泄露。

令牌与创建它的用户绑定。该用户被禁用或删除后，其令牌会被吊销；之后即使重新启用或恢复该账户，这些令牌也不会恢复，需要重新创建。管理员变为[只读用户](./user-roles)时，其带有写入权限范围的令牌会被吊销。

Nginx UI 的 IP 白名单同样适用于 MCP 接口。

### 位于反向代理之后 {#behind-a-reverse-proxy}

如果 Nginx 与 Nginx UI 运行在同一主机或同一容器中，并把请求转发到 `127.0.0.1:9000`，MCP 接口只接受主机名 `localhost`，其他请求会返回 `403` 和 `Forbidden: invalid Host header`。官方 Docker 镜像的 80 端口也是如此。请在 `location /` 之前为 MCP 添加一个 location：

```nginx
location /mcp {
    proxy_pass http://127.0.0.1:9000;
    proxy_http_version 1.1;
    proxy_set_header Host localhost;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_read_timeout 1h;
}
```

在官方 Docker 镜像中，该文件是 `/etc/nginx/conf.d/nginx-ui.conf`。能直接访问 Nginx UI `9000` 端口的客户端不需要这项配置。

### 资源（Resource）

资源是 MCP 中可读取的信息。Nginx UI 目前不提供资源，请使用 `nginx_status` 工具读取 Nginx 状态。

### 工具（Tool）

工具是 MCP 提供的可执行操作，例如重启 Nginx、修改配置文件等。

## 使用场景

MCP 主要用于以下场景：

1. AI 驱动的 Nginx 配置管理
2. 自动化运维工具集成
3. 第三方系统与 Nginx UI 的集成
4. 签发证书并跟踪其续期
5. 查找站点返回 502 或 504 的原因
6. 调查攻击并封锁背后的客户端
7. 提供机器可读的 API 以便于自动化脚本使用
