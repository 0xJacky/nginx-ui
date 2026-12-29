# OpenAI

`app.ini` 的 `[openai]` 分区用于设置助手和代码补全所用的提供商和模型。任何提供 OpenAI 兼容 API 的提供商都可以使用。

您可以在 **偏好设置** > **LLM** 中修改所有这些选项，该页面还会检查连接并列出可用的模型。操作步骤参见 [AI 助手](./assistant)。

助手中可选的模型及其思考级别保存在数据库中，而不是 `app.ini` 中。

## Provider

- 类型：`string`
- 默认值：`openai`

此选项用于选择预设，决定 `BaseUrl` 为空时使用的地址。

| 值 | 地址 |
|---|---|
| `openai` | `https://api.openai.com/v1` |
| `atlas_cloud` | `https://api.atlascloud.ai/v1` |
| `minimax` | `https://api.minimax.io/v1` |
| `custom` | 在 `BaseUrl` 中设置 |

## BaseUrl

- 类型：`string`
- 默认值：空
- 示例：`http://localhost:11434/v1`

此选项用于设置 API 的基础 URL。留空时使用提供商的地址。如果模型部署在您自己的服务器上，例如通过 Ollama 或 vLLM，请填写其 OpenAI 兼容 API 的地址。

### Atlas Cloud

使用 `https://api.atlascloud.ai/v1` 和 Atlas Cloud 的 API 密钥。模型说明见 [Atlas Cloud 文档](https://www.atlascloud.ai/docs/models/get-start)。

### MiniMax

请使用以下 OpenAI 兼容地址之一。MiniMax 的 Anthropic 兼容地址在这里无法使用。

| 区域 | 地址 | 文档 |
|---|---|---|
| 全球 | `https://api.minimax.io/v1` | <https://platform.minimax.io/docs> |
| 中国 | `https://api.minimaxi.com/v1` | <https://platform.minimaxi.com/docs> |

Nginx UI 内置了三个模型的预设，上下文窗口均为 100 万 token。

| 模型 | 助手中的思考级别 | 说明 |
|---|---|---|
| `MiniMax-M3.1-Flash` | 低、中、高 | 始终思考 |
| `MiniMax-M3` | 关闭、高 | “高”会启用自适应思考 |
| `MiniMax-M4` | 低、中、高、极高、最高 | 始终思考，最多输出 262,144 token |

助手只发送文本。最新价格见 [MiniMax 价格表](https://platform.minimax.io/docs/pricing/overview.md)。

## Token

- 类型：`string`

此选项用于设置提供商的 API 令牌。

## Proxy

- 类型：`string`
- 默认值：空
- 示例：`http://127.0.0.1:1087`

此选项用于设置访问提供商时使用的代理。如果您的服务器无法直接访问提供商，请设置此选项。

## Model

- 类型：`string`
- 默认值：空

此选项用于设置默认模型。助手在新聊天和生成聊天标题时使用它；`CodeCompletionModel` 为空时，代码补全也使用它。请填写与提供商完全一致的模型名称。

## APIType

- 类型：`string`
- 默认值：`OPEN_AI`

此选项用于设置 API 的类型。

- `OPEN_AI`：OpenAI 及其兼容的提供商。
- `AZURE`：Azure OpenAI。请将 `BaseUrl` 设为您的 Azure 资源的端点。

## EnableCodeCompletion

- 类型：`bool`
- 默认值：`false`
- 版本：`>= v2.0.0-rc.6`

此选项用于在配置编辑器中启用代码补全。

## CodeCompletionModel

- 类型：`string`
- 默认值：空，此时使用 `Model`
- 版本：`>= v2.0.0-rc.6`

此选项用于设置代码补全所用的模型。
