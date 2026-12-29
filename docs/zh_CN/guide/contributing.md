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

在页面中写 `<Diagram name="cluster" />` 会画出 `docs/.vitepress/theme/diagram/figures/cluster.ts` 中的图。每个图的文件包含：

- 图注，以及供屏幕阅读器使用的描述；
- 英文、简体中文和繁体中文的文字，因此三种语言的页面共用一个文件；
- 两套布局，标明每个方框的位置：`wide` 用于正文栏，宽度不超过 640；`narrow` 用于手机，宽度不超过 330。

要添加新图，请复制一个相近的图，并在 `figures/index.ts` 中登记。请在明暗两种主题和手机宽度下检查效果。
