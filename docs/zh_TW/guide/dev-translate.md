# 翻譯開發指南

## 貢獻翻譯

翻譯透過 GitHub Pull Request 貢獻。專案已不再使用 Weblate：在 weblate.nginxui.com 上所做的修改不會進入 Nginx UI。

### 改進現有語言

1. Fork [倉庫](https://github.com/0xJacky/nginx-ui)，並基於 `dev` 建立分支
2. 編輯 `app/src/language/<locale>.po`，例如 `app/src/language/fr_FR.po`。請保持 `%{name}` 等佔位符不變
3. 向 `dev` 分支提交 Pull Request

### 新增語言

1. 在 `app/i18n.json` 中新增語言代碼及其簡短標籤
2. 在倉庫根目錄執行 `bun install`，然後在 `app` 目錄執行 `bun run gettext:extract`。此步驟需要 [Bun](https://bun.sh) 和 GNU gettext，會建立 `app/src/language/<locale>.po` 並更新 `app/src/language/LINGUAS`
3. 在 `app/src/lib/helper/i18n.ts`（瀏覽器語言）、`app/src/lib/helper/dayjsLocale.ts`（日期）和 `app/src/composables/useGeoTranslation.ts`（國家名稱）的對應表中新增該語言
4. 翻譯新檔案，並向 `dev` 分支提交 Pull Request

## 本地翻譯環境

對於在本地進行翻譯工作的開發者，我們推薦使用 i18n-gettext VSCode 擴展。

**擴展詳情：**
- 文檔：[GitHub 倉庫](https://github.com/akinoccc/i18n-gettext)
- VSCode 應用商店：[i18n-gettext 擴展](https://marketplace.visualstudio.com/items?itemName=akino.i18n-gettext)

該擴展提供 AI 驅動的翻譯功能，具有高品質輸出，並支援額外的評分模型來驗證翻譯品質。

## 開發者翻譯工作流

在進行影響可翻譯內容的代碼更改後，請運行以下命令更新翻譯模板：

```bash
# 生成 Go i18n 文件
go generate

# 從前端提取可翻譯字符串
cd app
bun run gettext:extract
```

此過程確保所有新的可翻譯內容都正確添加到翻譯系統中。 