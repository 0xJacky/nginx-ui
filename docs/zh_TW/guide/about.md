<script setup>
import { VPTeamMembers } from 'vitepress/theme';

const blogIcon = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" xml:space="preserve"><title>Blog</title><path d="M5 23c-2.2 0-4-1.8-4-4v-8h2v4.5c.6-.3 1.3-.5 2-.5 2.2 0 4 1.8 4 4s-1.8 4-4 4zm0-6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm19 2h-2C22 9.6 14.4 2 5 2V0c10.5 0 19 8.5 19 19zm-5 0h-2c0-6.6-5.4-12-12-12V5c7.7 0 14 6.3 14 14zm-5 0h-2c0-3.9-3.1-7-7-7v-2c5 0 9 4 9 9z"/></svg>';

const members = [
  {
    avatar: 'https://www.github.com/0xJacky.png',
    name: '0xJacky',
    title: '創始人',
    links: [
      { icon: 'github', link: 'https://github.com/0xJacky' },
      { icon: { svg: blogIcon }, link: 'https://jackyu.cn' }
    ]
  },
{
    avatar: 'https://www.github.com/Hintay.png',
    name: 'Hintay',
    title: '開發者',
    links: [
      { icon: 'github', link: 'https://github.com/Hintay' },
      { icon: { svg: blogIcon }, link: 'https://blog.kugeek.com' }
    ]
  },
{
    avatar: 'https://www.github.com/akinoccc.png',
    name: 'Akino',
    title: '開發者',
    links: [
      { icon: 'github', link: 'https://github.com/akinoccc' },
      { icon: { svg: blogIcon }, link: 'https://akino.icu' }
    ]
  },
  {
    avatar: 'https://avatars.githubusercontent.com/u/126759922?s=200&v=4',
    name: 'Cursor',
    title: '開發者',
    links: [
      { icon: 'github', link: "https://github.com/cursor/cursor" },
      { icon: { svg: blogIcon }, link: 'https://www.cursor.com/cn/blog' }
    ]
  }
]
</script>

# 何為 Nginx UI?

![Dashboard](/assets/dashboard_zh_CN.png)

<div class="tip custom-block" style="padding-top: 8px">

想快速試試嗎？跳轉到 [即刻開始](./getting-started)。

</div>

Nginx UI 是一個全新的 Nginx 網路管理介面，目的是簡化 Nginx 伺服器的管理和設定。它提供即時伺服器統計資料、ChatGPT
助手、一鍵部署、Let's Encrypt 證書的自動續簽以及使用者友好的網站設定編輯工具。此外，Nginx UI 還提供了線上存取 Nginx
日誌、設定檔案的自動測試和過載、網路終端、深色模式和自適應網頁設計等功能。Nginx UI 採用 Go 和 Vue 建構，確保在管理 Nginx
伺服器時提供無縫高效的體驗。

## 從哪裡開始

依照您要做的事情找到對應的指南：

| 我想要 | 指南 |
| --- | --- |
| 安裝 Nginx UI 並完成初始化 | [即刻開始](./getting-started) |
| 讓第一個網站以 HTTPS 上線 | [建立第一個網站](./first-site) |
| 管理網站、TCP/UDP Stream 和設定檔案 | [網站](./sites)、[Stream](./streams)、[設定檔案](./configs) |
| 在多台伺服器之間做負載平衡 | [Upstream 群組](./upstreams) |
| 簽發、匯入和續期憑證 | [憑證](./certificates) |
| 管理 DNS 記錄和動態 DNS | [DNS 與 DDNS](./dns) |
| 限制誰可以存取網站 | [保護網站](./protect-sites) |
| 查看伺服器、網站和流量狀況 | [儀錶板](./dashboard)、[Nginx 日誌](./logs)、[流量情報](./traffic-inspection) |
| 發生故障時收到訊息 | [通知](./notifications) |
| 新增使用者、單一登入和多重要素驗證 | [使用者與登入](./users) |
| 管理多台伺服器 | [節點與命名空間](./nodes-and-namespaces) |
| 備份、遷移或升級 | [備份與還原](./backup-restore)、[升級 Nginx UI](./upgrade) |
| 用外掛擴充功能 | [使用外掛](./plugins) |
| 透過指令碼或 AI 代理自動化操作 | [命令列工具](./cli)、[Ingress API](./ingress)、[MCP](./mcp) |
| 解決問題 | [疑難排解](./troubleshooting) |

## 特色

- 用區塊編輯器編輯網站，也可以用支援語法突顯和大型語言模型程式碼補全的程式碼編輯器。
- 修改後自動測試設定並重新載入 Nginx。歷史版本會保留，可以比較和還原。
- 簽發 Let's Encrypt 憑證並自動續期。
- 查看 CPU、記憶體、負載、磁碟和網路及其歷史資料，以及網站和上游伺服器的狀態。
- 依索引搜尋 Nginx 日誌，並透過流量面板和訪客地圖了解存取情況。
- 為使用者指派管理員或唯讀角色，並用多重要素驗證、Passkey 和單一登入保護帳號。
- 把操作同步到多個節點。
- 匯出加密的 Nginx 和 Nginx UI 設定備份。
- 使用您選擇的模型服務商，向 AI 助手詢問設定問題。
- 從外掛市集、上傳的檔案或離線目錄安裝帶簽章的外掛。
- 提供網頁終端、深色模式和響應式版面。
- 使用 Go 和 Vue 開發，以單一可執行檔發佈。

## 可用作業系統

Nginx UI 可在以下作業系統中使用：

- macOS 11 Big Sur 及之後版本（amd64 / arm64）
- Linux 2.6.23 及之後版本（x86 / amd64 / arm64 / armv5 / armv6 / armv7）
    - 包括但不限於 Debian 7 / 8、Ubuntu 12.04 / 14.04 及後續版本、CentOS 6 / 7、Arch Linux
- FreeBSD
- OpenBSD
- Dragonfly BSD
- Openwrt

## 國際化

我們目前官方支援以下語言：

- 英文
- 簡體中文
- 正體中文

由於我們並非英文母語者，儘管已盡力確保準確性，仍可能有改進的空間。若您發現任何問題，歡迎提供回饋！

此外，感謝熱心的社群貢獻更多語言支援，歡迎參閱[翻譯指南](./dev-translate)參與翻譯，共同打造更完善的多語言體驗！

## 我們的團隊

<VPTeamMembers size="small" :members="members" />
