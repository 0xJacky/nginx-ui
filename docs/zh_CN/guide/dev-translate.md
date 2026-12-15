# 翻译开发指南

## 贡献翻译

翻译通过 GitHub Pull Request 贡献。项目已不再使用 Weblate：在 weblate.nginxui.com 上所做的修改不会进入 Nginx UI。

### 改进现有语言

1. Fork [仓库](https://github.com/0xJacky/nginx-ui)，并基于 `dev` 创建分支
2. 编辑 `app/src/language/<locale>.po`，例如 `app/src/language/fr_FR.po`。请保持 `%{name}` 等占位符不变
3. 向 `dev` 分支提交 Pull Request

### 添加新语言

1. 在 `app/i18n.json` 中添加语言代码及其简短标签
2. 在仓库根目录运行 `bun install`，然后在 `app` 目录运行 `bun run gettext:extract`。此步骤需要 [Bun](https://bun.sh) 和 GNU gettext，会创建 `app/src/language/<locale>.po` 并更新 `app/src/language/LINGUAS`
3. 在 `app/src/lib/helper/i18n.ts`（浏览器语言）、`app/src/lib/helper/dayjsLocale.ts`（日期）和 `app/src/composables/useGeoTranslation.ts`（国家名称）的映射中添加该语言
4. 翻译新文件，并向 `dev` 分支提交 Pull Request

## 本地翻译环境

对于在本地进行翻译工作的开发者，我们推荐使用 i18n-gettext VSCode 扩展。

**扩展详情：**
- 文档：[GitHub 仓库](https://github.com/akinoccc/i18n-gettext)
- VSCode 应用商店：[i18n-gettext 扩展](https://marketplace.visualstudio.com/items?itemName=akino.i18n-gettext)

该扩展提供 AI 驱动的翻译功能，具有高质量输出，并支持额外的评分模型来验证翻译质量。

## 开发者翻译工作流

在进行影响可翻译内容的代码更改后，请运行以下命令更新翻译模板：

```bash
# 生成 Go i18n 文件
go generate

# 从前端提取可翻译字符串
cd app
bun run gettext:extract
```

此过程确保所有新的可翻译内容都正确添加到翻译系统中。 