---
# https://vitepress.dev/reference/default-theme-home-page
layout: home

title: Nginx UI
titleTemplate: Yet another Nginx Web UI

hero:
    name: "Nginx UI"
    text: "Yet another Nginx Web UI"
    tagline: Intelligent, powerful, and fast.
    image:
        src: /assets/icon.svg
        alt: Nginx UI
    actions:
        -   theme: brand
            text: Get Started
            link: /guide/getting-started
        -   theme: alt
            text: View on Github
            link: https://github.com/0xJacky/nginx-ui

features:
    -   icon: 🛠️
        title: Site and Stream Editor
        details: Edit sites and TCP/UDP streams in a block editor or a code editor. Changes are tested before Nginx reloads.
        link: /guide/sites
    -   icon: 🔖
        title: Certificates
        details: Issue Let's Encrypt certificates, renew them automatically and replace one on several sites at once.
        link: /guide/certificates
    -   icon: 🌐
        title: DNS and DDNS
        details: Manage DNS records and keep them pointed at a changing address.
        link: /guide/dns
    -   icon: ⚖️
        title: Upstream Groups
        details: Balance requests across servers, keep sessions on one server and drain a server before maintenance.
        link: /guide/upstreams
    -   icon: 🛡️
        title: Site Protection
        details: Restrict sites with access lists, password files, blocklists and rate limits.
        link: /guide/protect-sites
    -   icon: 📊
        title: Dashboards
        details: Watch CPU, memory, load, disk and network with a history, and the status of your sites.
        link: /guide/dashboard
    -   icon: 📜
        title: Nginx Logs
        details: Follow logs live, search them with filters, and see traffic on a dashboard and visitor maps.
        link: /guide/logs
    -   icon: 🔎
        title: Traffic Intelligence
        details: Inspect requests as Nginx serves them, review findings and block clients.
        link: /guide/traffic-inspection
    -   icon: 🔄
        title: Cluster Management
        details: Mirror operations to several nodes and organize them with namespaces.
        link: /guide/nodes-and-namespaces
    -   icon: 👥
        title: Users and Roles
        details: Administrator and read-only roles, single sign-on, passkeys and multi-factor authentication.
        link: /guide/users
    -   icon: 💾
        title: Backup and History
        details: Compare and restore earlier versions, and export encrypted backups on a schedule.
        link: /guide/backup-restore
    -   icon: 🧩
        title: Plugin System
        details: Add functions with signed plugins from the marketplace, an uploaded file or an offline directory.
        link: /guide/plugins
    -   icon: 💬
        title: AI Assistant
        details: Ask about a configuration and complete code with the model provider you choose.
        link: /guide/assistant
    -   icon: 🤖
        title: MCP and Automation
        details: Let AI agents and scripts manage Nginx through MCP, the command line and the Ingress API.
        link: /guide/mcp
    -   icon: 🖥️
        title: Web Terminal
        details: Open a terminal on the host from the browser.
        link: /guide/terminal
    -   icon: 💻
        title: Single Executable
        details: Built with Go and Vue, for Linux, macOS, Windows, BSD and Docker.
        link: /guide/getting-started

---

