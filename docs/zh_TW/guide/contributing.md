# 貢獻

貢獻使開源社群成為學習、啟發和創造的絕佳場所。我們**非常感謝**您所做的任何貢獻。

如果您有讓這個專案變得更強的建議，歡迎 fork 這個程式庫 (repository) 並建立一個 Pull Request。您也可以建立一個帶有 `enhancement` （加強）標籤的 Issue。最後，不要忘記給我們的專案點個 Star！再次感謝！

1. Fork 專案
2. 建立您的分支 (`git checkout -b feature/AmazingFeature`)
3. 提交您的修改 (`git commit -m 'Add some AmazingFeature'`)
4. 推送到您的分支 (`git push origin feature/AmazingFeature`)
5. 建立一個 Pull Request

## 文件中的圖 {#diagrams-in-the-documentation}

`docs/` 中的圖是 [Mermaid](https://mermaid.js.org/) 流程圖，建構時會產生 SVG。`accTitle` 會顯示為圖說，`accDescr` 向螢幕閱讀器描述圖的內容，缺少任一項時建構會失敗。`:::ui` 用於標出 Nginx UI。

````md
```mermaid
flowchart LR
  accTitle: 圖說
  accDescr: 用一兩句話說明圖的內容。
  B["瀏覽器"] --> U["Nginx UI"]:::ui
```
````

請讓英文和兩種中文頁面中的圖保持一致，並儘量不要讓圖寬於正文。
