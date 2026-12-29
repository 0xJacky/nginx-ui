<script setup>
import { VPTeamMembers } from 'vitepress/theme';

const blogIcon = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" xml:space="preserve"><title>Blog</title><path d="M5 23c-2.2 0-4-1.8-4-4v-8h2v4.5c.6-.3 1.3-.5 2-.5 2.2 0 4 1.8 4 4s-1.8 4-4 4zm0-6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm19 2h-2C22 9.6 14.4 2 5 2V0c10.5 0 19 8.5 19 19zm-5 0h-2c0-6.6-5.4-12-12-12V5c7.7 0 14 6.3 14 14zm-5 0h-2c0-3.9-3.1-7-7-7v-2c5 0 9 4 9 9z"/></svg>';

const members = [
  {
    avatar: 'https://www.github.com/0xJacky.png',
    name: '0xJacky',
    title: '创始人',
    links: [
      { icon: 'github', link: 'https://github.com/0xJacky' },
      { icon: { svg: blogIcon }, link: 'https://jackyu.cn' }
    ]
  },
  {
    avatar: 'https://www.github.com/Hintay.png',
    name: 'Hintay',
    title: '开发者',
    links: [
      { icon: 'github', link: 'https://github.com/Hintay' },
      { icon: { svg: blogIcon }, link: 'https://blog.kugeek.com' }
    ]
  },
  {
    avatar: 'https://www.github.com/akinoccc.png',
    name: 'Akino',
    title: '开发者',
    links: [
      { icon: 'github', link: 'https://github.com/akinoccc' },
      { icon: { svg: blogIcon }, link: 'https://akino.icu' }
    ]
  },
  {
    avatar: 'https://avatars.githubusercontent.com/u/126759922?s=200&v=4',
    name: 'Cursor',
    title: '开发者',
    links: [
      { icon: 'github', link: "https://github.com/cursor/cursor" },
      { icon: { svg: blogIcon }, link: 'https://www.cursor.com/cn/blog' }
    ]
  }
]
</script>

# 何为 Nginx UI?

![Dashboard](/assets/dashboard_zh_CN.png)

<div class="tip custom-block" style="padding-top: 8px">

想快速试试吗？跳转到 [即刻开始](./getting-started)。

</div>

Nginx UI 是一个全新的 Nginx 网络管理界面，旨在简化 Nginx 单机和集群节点的管理和配置。
它提供实时服务器运行数据、Nginx 性能监控、ChatGPT 助手、支持大模型代码补全的代码编辑器、
一键部署 Let's Encrypt 证书的自动续签以及用户友好的网站配置编辑工具。此外，Nginx UI 还提供了在线访问 Nginx
日志、配置文件的自动测试和重载、网络终端、深色模式和自适应网页设计等功能。
Nginx UI 采用 Go 和 Vue 构建，确保在管理 Nginx 服务器时提供无缝高效的体验。

## 从哪里开始

按您要做的事情找到对应的指南：

| 我想要 | 指南 |
| --- | --- |
| 安装 Nginx UI 并完成初始化 | [即刻开始](./getting-started) |
| 让第一个站点以 HTTPS 上线 | [创建第一个站点](./first-site) |
| 管理站点、TCP/UDP Stream 和配置文件 | [站点](./sites)、[Stream](./streams)、[配置文件](./configs) |
| 在多台服务器之间做负载均衡 | [Upstream 分组](./upstreams) |
| 签发、导入和续期证书 | [证书](./certificates) |
| 管理 DNS 记录和动态 DNS | [DNS 与 DDNS](./dns) |
| 限制谁可以访问站点 | [保护站点](./protect-sites) |
| 查看服务器、站点和流量状况 | [仪表盘](./dashboard)、[Nginx 日志](./logs)、[流量情报](./traffic-inspection) |
| 出现故障时收到消息 | [通知](./notifications) |
| 添加用户、单点登录和多因素认证 | [用户与登录](./users) |
| 管理多台服务器 | [节点与命名空间](./nodes-and-namespaces) |
| 备份、迁移或升级 | [备份与恢复](./backup-restore)、[升级 Nginx UI](./upgrade) |
| 用插件扩展功能 | [使用插件](./plugins) |
| 通过脚本或 AI 代理自动化操作 | [命令行工具](./cli)、[Ingress API](./ingress)、[MCP](./mcp) |
| 解决问题 | [故障排查](./troubleshooting) |

## 特色

- 用区块编辑器编辑站点，也可以用支持语法高亮和大模型代码补全的代码编辑器。
- 修改后自动测试配置并重载 Nginx。历史版本会保留，可以对比和恢复。
- 签发 Let's Encrypt 证书并自动续期。
- 查看 CPU、内存、负载、磁盘和网络及其历史数据，以及站点和上游服务器的状态。
- 按索引搜索 Nginx 日志，并通过流量面板和访客地图了解访问情况。
- 为用户分配管理员或只读角色，并用多因素认证、Passkey 和单点登录保护账户。
- 把操作同步到多个节点。
- 导出加密的 Nginx 和 Nginx UI 配置备份。
- 使用您选择的模型服务商，向 AI 助手询问配置问题。
- 从插件市场、上传的文件或离线目录安装带签名的插件。
- 提供网页终端、深色模式和响应式布局。
- 使用 Go 和 Vue 开发，以单个可执行文件发布。

## 可用平台

Nginx UI 可在以下平台中使用：

- macOS 11 Big Sur 及之后版本（amd64 / arm64）
- Linux 2.6.23 及之后版本（x86 / amd64 / arm64 / armv5 / armv6 / armv7）
    - 包括但不限于 Debian 7 / 8、Ubuntu 12.04 / 14.04 及后续版本、CentOS 6 / 7、Arch Linux
- FreeBSD
- OpenBSD
- Dragonfly BSD
- Openwrt

## 国际化

我们官方支持以下语言：

- 英语
- 简体中文
- 繁体中文

由于我们并非英语母语者，尽管已尽力确保准确性，但仍可能存在改进空间。如果您发现任何问题，欢迎向我们反馈！

此外，感谢我们优秀的社区提供了更多语言，欢迎参阅[翻译指南](./dev-translate)参与贡献翻译。

## 我们的团队

<VPTeamMembers size="small" :members="members" />
