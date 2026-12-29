import { DefaultTheme } from 'vitepress'

type Locale = 'en' | 'zh_CN' | 'zh_TW'

interface Page {
  link: string
  text: Record<Locale, string>
}

interface Group {
  text: Record<Locale, string>
  collapsed?: boolean
  items: Page[]
}

function text(en: string, zh_CN: string = en, zh_TW: string = zh_CN): Record<Locale, string> {
  return { en, zh_CN, zh_TW }
}

// The user manual, one tree for every locale
const groups: Group[] = [
  {
    text: text('Introduction', '介绍', '介紹'),
    items: [
      { link: 'about', text: text('What is Nginx UI?', '何为 Nginx UI？', '何為 Nginx UI？') },
      { link: 'getting-started', text: text('Getting Started', '即刻开始', '即刻開始') },
      { link: 'first-site', text: text('Create Your First Site', '创建第一个站点', '建立第一個網站') },
    ],
  },
  {
    text: text('Install and Upgrade', '安装与升级', '安裝與升級'),
    items: [
      { link: 'install-script-linux', text: text('Install Script (Linux)', '安装脚本（Linux）', '安裝指令碼（Linux）') },
      { link: 'install-homebrew', text: text('Homebrew') },
      { link: 'install-winget', text: text('Winget') },
      { link: 'install-kubernetes', text: text('Kubernetes') },
      { link: 'install-openwrt', text: text('OpenWrt') },
      { link: 'install-unraid', text: text('Unraid') },
      { link: 'upgrade', text: text('Upgrade Nginx UI', '升级 Nginx UI', '升級 Nginx UI') },
      { link: 'upgrade-v3', text: text('Upgrading to v3', '升级到 v3', '升級到 v3') },
    ],
  },
  {
    text: text('Sites and Traffic', '站点与流量', '網站與流量'),
    items: [
      { link: 'sites', text: text('Sites', '站点', '網站') },
      { link: 'streams', text: text('Streams', 'Stream', 'Stream') },
      { link: 'configs', text: text('Configuration Files', '配置文件', '設定檔案') },
      { link: 'snippets', text: text('Snippets', '片段') },
      { link: 'upstreams', text: text('Upstream Groups', 'Upstream 分组', 'Upstream 群組') },
    ],
  },
  {
    text: text('Certificates and DNS', '证书与 DNS', '憑證與 DNS'),
    items: [
      { link: 'certificates', text: text('Certificates', '证书', '憑證') },
      { link: 'dns', text: text('DNS and DDNS', 'DNS 与 DDNS', 'DNS 與 DDNS') },
      { link: 'cert-migration', text: text('Certificate Migration', '证书迁移指南', '憑證遷移指南') },
    ],
  },
  {
    text: text('Protect Sites', '保护站点', '保護網站'),
    items: [
      { link: 'protect-sites', text: text('Choose a Protection', '选择防护方式', '選擇防護方式') },
      { link: 'access-lists', text: text('Access Lists', '访问列表', '存取清單') },
      { link: 'basic-auth', text: text('Password Files', '密码文件', '密碼檔案') },
      { link: 'blocklists', text: text('Blocklists', '封锁列表', '封鎖清單') },
    ],
  },
  {
    text: text('Monitoring', '监控', '監控'),
    items: [
      { link: 'dashboard', text: text('Dashboard', '仪表盘', '儀錶板') },
      { link: 'logs', text: text('Nginx Logs', 'Nginx 日志', 'Nginx 日誌') },
      { link: 'traffic-inspection', text: text('Traffic Intelligence', '流量情报', '流量情報') },
      { link: 'notifications', text: text('Notifications', '通知') },
    ],
  },
  {
    text: text('Users and Security', '用户与安全', '使用者與安全'),
    items: [
      { link: 'users', text: text('Users and Sign-in', '用户与登录', '使用者與登入') },
      { link: 'user-roles', text: text('User Roles', '用户角色', '使用者角色') },
      { link: 'mfa', text: text('MFA Policy and Recovery', 'MFA 策略与恢复', 'MFA 政策與復原') },
      { link: 'ldap-through-oidc', text: text('LDAP and Active Directory', 'LDAP 与 Active Directory', 'LDAP 與 Active Directory') },
      { link: 'reset-password', text: text('Reset Password', '重置密码', '重設密碼') },
    ],
  },
  {
    text: text('Nodes and Deployment', '节点与部署', '節點與部署'),
    items: [
      { link: 'nodes-and-namespaces', text: text('Nodes and Namespaces', '节点与命名空间', '節點與命名空間') },
      { link: 'manage-multi-host-nginx-with-cluster', text: text('Manage Multi-Host Nginx with Cluster', '使用集群节点管理多主机 Nginx', '使用叢集節點管理多主機 Nginx') },
      { link: 'manage-host-nginx-from-docker', text: text('Manage Host Nginx from Docker', '在 Docker 中管理宿主机 Nginx', '在 Docker 中管理宿主機 Nginx') },
      { link: 'high-availability', text: text('High Availability', '高可用', '高可用性') },
    ],
  },
  {
    text: text('Operations', '日常运维', '日常維運'),
    items: [
      { link: 'backup-restore', text: text('Back Up and Restore', '备份与恢复', '備份與還原') },
      { link: 'plugins', text: text('Use Plugins', '使用插件', '使用外掛') },
      { link: 'terminal', text: text('Terminal', '终端', '終端') },
      { link: 'assistant', text: text('AI Assistant', 'AI 助手') },
      { link: 'nginx-proxy-example', text: text('Nginx Proxy Example', 'Nginx 代理示例', 'Nginx 代理範例') },
      { link: 'troubleshooting', text: text('Troubleshooting', '故障排查', '疑難排解') },
      { link: 'docker-websocket-fix', text: text('Docker WebSocket Fix', 'Docker WebSocket 修复', 'Docker WebSocket 修復') },
    ],
  },
  {
    text: text('Automation', '自动化', '自動化'),
    items: [
      { link: 'cli', text: text('Command Line Interface', '命令行工具', '命令列工具') },
      { link: 'ingress', text: text('Ingress API') },
    ],
  },
  {
    text: text('MCP'),
    items: [
      { link: 'mcp', text: text('Overview', '概述') },
      { link: 'mcp-config', text: text('Configuration Management', '配置文件管理', '設定檔案管理') },
      { link: 'mcp-nginx', text: text('Nginx Service Management', 'Nginx 服务管理', 'Nginx 服務管理') },
      { link: 'mcp-certificate', text: text('Certificate Management', '证书管理', '憑證管理') },
      { link: 'mcp-upstream', text: text('Upstream Status', '上游状态', '上游狀態') },
      { link: 'mcp-inspect', text: text('Traffic Inspection', '流量检测', '流量檢測') },
    ],
  },
  {
    text: text('Settings Reference', '配置参考', '設定參考'),
    collapsed: true,
    items: [
      { link: 'env', text: text('Environment Variables', '环境变量', '環境變數') },
      { link: 'config-analytic', text: text('Analytic') },
      { link: 'config-app', text: text('App') },
      { link: 'config-auth', text: text('Auth') },
      { link: 'config-backup', text: text('Backup') },
      { link: 'config-casdoor', text: text('Casdoor') },
      { link: 'config-cert', text: text('Cert') },
      { link: 'config-cluster', text: text('Cluster') },
      { link: 'config-crypto', text: text('Crypto') },
      { link: 'config-database', text: text('Database') },
      { link: 'config-http', text: text('Http') },
      { link: 'config-ingress', text: text('Ingress') },
      { link: 'config-inspect', text: text('Inspect') },
      { link: 'config-logrotate', text: text('Logrotate') },
      { link: 'config-nginx', text: text('Nginx') },
      { link: 'config-nginx-log', text: text('Nginx Log') },
      { link: 'config-node', text: text('Node') },
      { link: 'config-oidc', text: text('OpenID Connect (OIDC)') },
      { link: 'config-openai', text: text('OpenAI') },
      { link: 'config-plugin', text: text('Plugin') },
      { link: 'config-server', text: text('Server') },
      { link: 'config-sitecheck', text: text('Site Check') },
      { link: 'config-terminal', text: text('Terminal') },
      { link: 'config-webauthn', text: text('Webauthn') },
    ],
  },
  {
    text: text('Development', '开发', '開發'),
    collapsed: true,
    items: [
      { link: 'devcontainer', text: text('Devcontainer', '开发容器', '開發容器') },
      { link: 'build', text: text('Build', '构建', '建構') },
      { link: 'project-structure', text: text('Project Structure', '项目结构', '專案結構') },
      { link: 'nginx-ui-template', text: text('Config Template', '配置模板', '設定範本') },
      { link: 'dev-translate', text: text('Translation', '开发翻译', '開發翻譯') },
      { link: 'contributing', text: text('Contributing', '贡献代码', '貢獻程式碼') },
      { link: 'license', text: text('License', '开源协议', '開源授權') },
    ],
  },
]

export function guideSidebar(locale: Locale): DefaultTheme.SidebarMulti {
  const base = locale === 'en' ? '/guide/' : `/${locale}/guide/`
  return {
    [base]: groups.map(group => ({
      text: group.text[locale],
      collapsed: group.collapsed ?? false,
      items: group.items.map(page => ({ text: page.text[locale], link: base + page.link })),
    })),
  }
}
