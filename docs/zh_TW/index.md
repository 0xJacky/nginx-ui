---
# https://vitepress.dev/reference/default-theme-home-page
layout: home

title: Nginx UI
titleTemplate: Yet another Nginx Web UI

hero:
    name: "Nginx UI"
    text: "Nginx 管理介面新選擇"
    tagline: 智能、強大、高速
    image:
        src: /assets/icon.svg
        alt: Nginx UI
    actions:
        -   theme: brand
            text: 即刻開始
            link: /zh_TW/guide/getting-started
        -   theme: alt
            text: 在 Github 上檢視
            link: https://github.com/0xJacky/nginx-ui

features:
    -   icon: 🛠️
        title: 網站與 Stream 編輯
        details: 用區塊編輯器或程式碼編輯器編輯網站和 TCP/UDP Stream，先測試設定，再重新載入 Nginx。
        link: /zh_TW/guide/sites
    -   icon: 🔖
        title: 憑證
        details: 簽發 Let's Encrypt 憑證並自動續期，也可以一次替換多個網站上的憑證。
        link: /zh_TW/guide/certificates
    -   icon: 🌐
        title: DNS 與 DDNS
        details: 管理 DNS 記錄，並讓記錄始終指向變動的位址。
        link: /zh_TW/guide/dns
    -   icon: ⚖️
        title: Upstream 群組
        details: 在多台伺服器之間分配請求，保持工作階段，並在維護前排空伺服器。
        link: /zh_TW/guide/upstreams
    -   icon: 🛡️
        title: 網站防護
        details: 用存取清單、密碼檔案、封鎖清單和限流限制網站存取。
        link: /zh_TW/guide/protect-sites
    -   icon: 📊
        title: 儀錶板
        details: 查看 CPU、記憶體、負載、磁碟和網路及其歷史資料，以及網站狀態。
        link: /zh_TW/guide/dashboard
    -   icon: 📜
        title: Nginx 日誌
        details: 即時追蹤日誌，依條件搜尋，並透過流量面板和訪客地圖查看存取情況。
        link: /zh_TW/guide/logs
    -   icon: 🔎
        title: 流量情報
        details: 在 Nginx 處理請求時進行檢測，查看檢測結果並封鎖用戶端。
        link: /zh_TW/guide/traffic-inspection
    -   icon: 🔄
        title: 叢集管理
        details: 把操作同步到多個節點，並用命名空間進行組織。
        link: /zh_TW/guide/nodes-and-namespaces
    -   icon: 👥
        title: 使用者與角色
        details: 支援管理員和唯讀角色、單一登入、Passkey 和多重要素驗證。
        link: /zh_TW/guide/users
    -   icon: 💾
        title: 備份與歷史版本
        details: 比較並還原歷史版本，依排程匯出加密備份。
        link: /zh_TW/guide/backup-restore
    -   icon: 🧩
        title: 外掛系統
        details: 從外掛市集、上傳的檔案或離線目錄安裝帶簽章的外掛來擴充功能。
        link: /zh_TW/guide/plugins
    -   icon: 💬
        title: AI 助手
        details: 使用您選擇的模型服務商詢問設定問題、補全程式碼。
        link: /zh_TW/guide/assistant
    -   icon: 🤖
        title: MCP 與自動化
        details: 讓 AI 代理和指令碼透過 MCP、命令列和 Ingress API 管理 Nginx。
        link: /zh_TW/guide/mcp
    -   icon: 🖥️
        title: 網頁終端
        details: 在瀏覽器中開啟主機終端。
        link: /zh_TW/guide/terminal
    -   icon: 💻
        title: 單一可執行檔
        details: 使用 Go 和 Vue 開發，支援 Linux、macOS、Windows、BSD 和 Docker。
        link: /zh_TW/guide/getting-started

---

