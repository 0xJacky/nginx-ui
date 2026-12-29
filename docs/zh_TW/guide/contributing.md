# 貢獻

貢獻使開源社群成為學習、啟發和創造的絕佳場所。我們**非常感謝**您所做的任何貢獻。

如果您有讓這個專案變得更強的建議，歡迎 fork 這個程式庫 (repository) 並建立一個 Pull Request。您也可以建立一個帶有 `enhancement` （加強）標籤的 Issue。最後，不要忘記給我們的專案點個 Star！再次感謝！

1. Fork 專案
2. 建立您的分支 (`git checkout -b feature/AmazingFeature`)
3. 提交您的修改 (`git commit -m 'Add some AmazingFeature'`)
4. 推送到您的分支 (`git push origin feature/AmazingFeature`)
5. 建立一個 Pull Request

## 文件中的圖 {#diagrams-in-the-documentation}

在頁面中寫 `<Diagram name="cluster" />` 會畫出 `docs/.vitepress/theme/diagram/figures/cluster.ts` 中的圖。每個圖的檔案包含：

- 圖說，以及供螢幕閱讀器使用的描述；
- 英文、簡體中文和繁體中文的文字，因此三種語言的頁面共用一個檔案；
- 兩套版面，標明每個方框的位置：`wide` 用於正文欄，寬度不超過 640；`narrow` 用於手機，寬度不超過 330。

要新增圖，請複製一個相近的圖，並在 `figures/index.ts` 中登記。請在明暗兩種主題和手機寬度下檢查效果。
