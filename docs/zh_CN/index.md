---
# https://vitepress.dev/reference/default-theme-home-page
layout: home

title: Nginx UI
titleTemplate: Yet another Nginx Web UI

hero:
    name: "Nginx UI"
    text: "Nginx 网络管理界面的新选择"
    tagline: 智能、强大、高速
    image:
        src: /assets/icon.svg
        alt: Nginx UI
    actions:
        -   theme: brand
            text: 即刻开始
            link: /zh_CN/guide/getting-started
        -   theme: alt
            text: 在 Github 上查看
            link: https://github.com/0xJacky/nginx-ui

features:
    -   icon: 🛠️
        title: 站点与 Stream 编辑
        details: 用区块编辑器或代码编辑器编辑站点和 TCP/UDP Stream，先测试配置，再重载 Nginx。
        link: /zh_CN/guide/sites
    -   icon: 🔖
        title: 证书
        details: 签发 Let's Encrypt 证书并自动续期，也可以一次替换多个站点上的证书。
        link: /zh_CN/guide/certificates
    -   icon: 🌐
        title: DNS 与 DDNS
        details: 管理 DNS 记录，并让记录始终指向变化的地址。
        link: /zh_CN/guide/dns
    -   icon: ⚖️
        title: Upstream 分组
        details: 在多台服务器之间分配请求，保持会话，并在维护前排空服务器。
        link: /zh_CN/guide/upstreams
    -   icon: 🛡️
        title: 站点防护
        details: 用访问列表、密码文件、封锁列表和限流限制站点访问。
        link: /zh_CN/guide/protect-sites
    -   icon: 📊
        title: 仪表盘
        details: 查看 CPU、内存、负载、磁盘和网络及其历史数据，以及站点状态。
        link: /zh_CN/guide/dashboard
    -   icon: 📜
        title: Nginx 日志
        details: 实时跟踪日志，按条件搜索，并通过流量面板和访客地图查看访问情况。
        link: /zh_CN/guide/logs
    -   icon: 🔎
        title: 流量情报
        details: 在 Nginx 处理请求时进行检测，查看检测结果并封锁客户端。
        link: /zh_CN/guide/traffic-inspection
    -   icon: 🔄
        title: 集群管理
        details: 把操作同步到多个节点，并用命名空间进行组织。
        link: /zh_CN/guide/nodes-and-namespaces
    -   icon: 👥
        title: 用户与角色
        details: 支持管理员和只读角色、单点登录、Passkey 和多因素认证。
        link: /zh_CN/guide/users
    -   icon: 💾
        title: 备份与历史版本
        details: 对比并恢复历史版本，按计划导出加密备份。
        link: /zh_CN/guide/backup-restore
    -   icon: 🧩
        title: 插件系统
        details: 从插件市场、上传的文件或离线目录安装带签名的插件来扩展功能。
        link: /zh_CN/guide/plugins
    -   icon: 💬
        title: AI 助手
        details: 使用您选择的模型服务商询问配置问题、补全代码。
        link: /zh_CN/guide/assistant
    -   icon: 🤖
        title: MCP 与自动化
        details: 让 AI 代理和脚本通过 MCP、命令行和 Ingress API 管理 Nginx。
        link: /zh_CN/guide/mcp
    -   icon: 🖥️
        title: 网页终端
        details: 在浏览器中打开主机终端。
        link: /zh_CN/guide/terminal
    -   icon: 💻
        title: 单个可执行文件
        details: 使用 Go 和 Vue 开发，支持 Linux、macOS、Windows、BSD 和 Docker。
        link: /zh_CN/guide/getting-started

---

