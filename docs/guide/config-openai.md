# OpenAI

The `[openai]` section of `app.ini` sets the provider and the models for the assistant and code completion. Nginx UI works
with every provider that offers an OpenAI-compatible API.

You can change all these options in **Preference** > **LLM**, which also checks the connection and lists the available
models. See [AI assistant](./assistant) for the steps.

The models offered in the assistant and their thinking levels are stored in the database, not in `app.ini`.

## Provider

- Type: `string`
- Default: `openai`

This option selects a preset. It sets the address that is used while `BaseUrl` is empty.

| Value | Address |
|---|---|
| `openai` | `https://api.openai.com/v1` |
| `atlas_cloud` | `https://api.atlascloud.ai/v1` |
| `minimax` | `https://api.minimax.io/v1` |
| `custom` | Set it in `BaseUrl` |

## BaseUrl

- Type: `string`
- Default: empty
- Example: `http://localhost:11434/v1`

This option sets the base URL of the API. Leave it empty to use the address of the provider. For a model on your own
server, for example with Ollama or vLLM, enter the address of its OpenAI-compatible API.

### Atlas Cloud

Use `https://api.atlascloud.ai/v1` with an Atlas Cloud API key. The models are described in the
[Atlas Cloud documentation](https://www.atlascloud.ai/docs/models/get-start).

### MiniMax

Use one of the OpenAI-compatible addresses. The Anthropic-compatible addresses of MiniMax do not work here.

| Region | Address | Documentation |
|---|---|---|
| Global | `https://api.minimax.io/v1` | <https://platform.minimax.io/docs> |
| China | `https://api.minimaxi.com/v1` | <https://platform.minimaxi.com/docs> |

Nginx UI has presets for three models. All of them have a context window of 1 million tokens.

| Model | Thinking levels in the assistant | Notes |
|---|---|---|
| `MiniMax-M3.1-Flash` | Low, Medium, High | Always thinks |
| `MiniMax-M3` | Off, High | High turns on adaptive thinking |
| `MiniMax-M4` | Low, Medium, High, Extra high, Maximum | Always thinks. Up to 262,144 output tokens |

The assistant sends text only. For current prices see the
[MiniMax price list](https://platform.minimax.io/docs/pricing/overview.md).

## Token

- Type: `string`

This option sets the API token of the provider.

## Proxy

- Type: `string`
- Default: empty
- Example: `http://127.0.0.1:1087`

This option sets the proxy for requests to the provider. Use it if your server cannot reach the provider directly.

## Model

- Type: `string`
- Default: empty

This option sets the default model. The assistant uses it for new chats and for the titles of chats, and code completion
uses it when `CodeCompletionModel` is empty. Enter the name exactly as the provider spells it.

## APIType

- Type: `string`
- Default: `OPEN_AI`

This option sets the type of the API.

- `OPEN_AI`: OpenAI and compatible providers.
- `AZURE`: Azure OpenAI. Set `BaseUrl` to the endpoint of your Azure resource.

## EnableCodeCompletion

- Type: `bool`
- Default: `false`
- Version: `>= v2.0.0-rc.6`

This option turns on code completion in the configuration editors.

## CodeCompletionModel

- Type: `string`
- Default: empty, which uses `Model`
- Version: `>= v2.0.0-rc.6`

This option sets the model for code completion.
