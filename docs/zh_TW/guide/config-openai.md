# OpenAI

`app.ini` 的 `[openai]` 區段用於設定助手和程式碼補全所用的供應商和模型。任何提供 OpenAI 相容 API 的供應商都可以使用。

您可以在 **偏好設定** > **LLM** 中修改所有這些選項，該頁面還會檢查連線並列出可用的模型。操作步驟參見 [AI 助手](./assistant)。

助手中可選的模型及其思考級別儲存在資料庫中，而不是 `app.ini` 中。

## Provider

- 類型：`string`
- 預設值：`openai`

此選項用於選擇預設組合，決定 `BaseUrl` 為空時使用的位址。

| 值 | 位址 |
|---|---|
| `openai` | `https://api.openai.com/v1` |
| `atlas_cloud` | `https://api.atlascloud.ai/v1` |
| `minimax` | `https://api.minimax.io/v1` |
| `custom` | 在 `BaseUrl` 中設定 |

## BaseUrl

- 類型：`string`
- 預設值：空
- 範例：`http://localhost:11434/v1`

此選項用於設定 API 的基礎 URL。留空時使用供應商的位址。如果模型部署在您自己的伺服器上，例如透過 Ollama 或 vLLM，請填寫其 OpenAI 相容 API 的位址。

### Atlas Cloud

使用 `https://api.atlascloud.ai/v1` 和 Atlas Cloud 的 API 金鑰。模型說明見 [Atlas Cloud 文件](https://www.atlascloud.ai/docs/models/get-start)。

### MiniMax

請使用以下 OpenAI 相容位址之一。MiniMax 的 Anthropic 相容位址在這裡無法使用。

| 區域 | 位址 | 文件 |
|---|---|---|
| 全球 | `https://api.minimax.io/v1` | <https://platform.minimax.io/docs> |
| 中國 | `https://api.minimaxi.com/v1` | <https://platform.minimaxi.com/docs> |

Nginx UI 內建了三個模型的預設組合，上下文視窗均為 100 萬 token。

| 模型 | 助手中的思考級別 | 說明 |
|---|---|---|
| `MiniMax-M3.1-Flash` | 低、中、高 | 始終思考 |
| `MiniMax-M3` | 關、高 | 「高」會啟用自適應思考 |
| `MiniMax-M4` | 低、中、高、極高、最高 | 始終思考，最多輸出 262,144 token |

助手只傳送文字。最新價格見 [MiniMax 價格表](https://platform.minimax.io/docs/pricing/overview.md)。

## Token

- 類型：`string`

此選項用於設定供應商的 API 令牌。

## Proxy

- 類型：`string`
- 預設值：空
- 範例：`http://127.0.0.1:1087`

此選項用於設定存取供應商時使用的代理。如果您的伺服器無法直接存取供應商，請設定此選項。

## Model

- 類型：`string`
- 預設值：空

此選項用於設定預設模型。助手在新聊天和產生聊天標題時使用它；`CodeCompletionModel` 為空時，程式碼補全也使用它。請填寫與供應商完全一致的模型名稱。

## APIType

- 類型：`string`
- 預設值：`OPEN_AI`

此選項用於設定 API 的類型。

- `OPEN_AI`：OpenAI 及其相容的供應商。
- `AZURE`：Azure OpenAI。請將 `BaseUrl` 設為您的 Azure 資源的端點。

## EnableCodeCompletion

- 類型：`bool`
- 預設值：`false`
- 版本：`>= v2.0.0-rc.6`

此選項用於在設定編輯器中啟用程式碼補全。

## CodeCompletionModel

- 類型：`string`
- 預設值：空，此時使用 `Model`
- 版本：`>= v2.0.0-rc.6`

此選項用於設定程式碼補全所用的模型。
