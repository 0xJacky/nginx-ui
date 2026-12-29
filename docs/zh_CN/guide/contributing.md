# 贡献

贡献使开源社区成为学习、启发和创造的绝佳场所。我们**非常感谢**您所做的任何贡献。

如果您有让这个项目变得更强的建议，欢迎 fork 这个仓库并创建一个 Pull Request。您也可以创建一个带有 `enhancement` （优化）标签的
Issue。最后，不要忘记给我们的项目<del>一键三连</del>点个 Star！再次感谢！

1. Fork 项目
2. 创建您的分支 (`git checkout -b feature/AmazingFeature`)
3. 提交您的修改 (`git commit -m 'Add some AmazingFeature'`)
4. 推送到您的分支 (`git push origin feature/AmazingFeature`)
5. 创建一个 Pull Request

## 文档中的图 {#diagrams-in-the-documentation}

`docs/` 中的图是 [Mermaid](https://mermaid.js.org/) 流程图，构建时会生成 SVG。`accTitle` 会显示为图注，`accDescr` 向屏幕阅读器描述图的内容，缺少任意一项时构建会失败。`:::ui` 用于标出 Nginx UI。

````md
```mermaid
flowchart LR
  accTitle: 图注
  accDescr: 用一两句话说明图的内容。
  B["浏览器"] --> U["Nginx UI"]:::ui
```
````

请让英文和两种中文页面中的图保持一致，并尽量不要让图宽于正文。
