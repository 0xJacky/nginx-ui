# Open AI

This section is for setting up ChatGPT configurations. Please be aware that we do not check the accuracy of the
information you provide. If the configuration is incorrect, it might cause API request failures, making the ChatGPT
assistant unusable.

## Provider

- Type: `string`
- Default: `openai`

This option selects a preset for OpenAI-compatible providers.

- `openai`: Use the default OpenAI endpoint.
- `atlas_cloud`: Use the Atlas Cloud endpoint `https://api.atlascloud.ai/v1`.
- `minimax`: Use the MiniMax global OpenAI-compatible endpoint `https://api.minimax.io/v1`.
- `custom`: Keep using the custom `BaseUrl` value.

## BaseUrl

- Type: `string`

This option is used to set the base URL of the API. Leave it blank if you do not need to change the URL.

For Atlas Cloud, use `https://api.atlascloud.ai/v1`. Atlas Cloud is OpenAI-compatible, so the existing chat and code
completion features work without additional backend changes. You can find the Atlas Cloud model guide at
<https://www.atlascloud.ai/docs/models/get-start>.

For MiniMax, the OpenAI-compatible endpoints are `https://api.minimax.io/v1` for global service and
`https://api.minimaxi.com/v1` for China service. MiniMax also provides Anthropic-compatible endpoints at
`https://api.minimax.io/anthropic` and `https://api.minimaxi.com/anthropic`; use those with an Anthropic-compatible
client. This setting requires an OpenAI-compatible endpoint. The MiniMax presets are `MiniMax-M3.1-Flash`,
`MiniMax-M3`, and `MiniMax-M4`, each with a 1M-token context window and text, image, and video input support at the API level.
The Flash thinking preset offers low, medium, and high effort without an off option: this model always thinks.
Leaving the effort unset uses the API default (`max`); `xhigh` and `max` can also be supplied through custom request fields.
The M3 thinking preset supports off and adaptive thinking; it does not use effort levels.
M3 prices depend on input length and service tier, while Flash has a single price and does not support `service_tier`.

M4 supports up to 262,144 output tokens and always uses adaptive thinking. In the assistant, choose
Low, Medium, High, Extra high, or Maximum to set `reasoning_effort`. Default leaves the field unset and
uses the model's `max` effort. The NGINX UI chat composer accepts text.

See the MiniMax API docs at <https://platform.minimax.io/docs> and <https://platform.minimaxi.com/docs>,
and current prices at <https://platform.minimax.io/docs/pricing/overview.md>.

## Token

- Type: `string`

This option is used to set the token of the api of Open AI.

## Proxy

- Type: `string`

This option is used to configure the proxy for OpenAI's API. If you are unable to access OpenAI's API in your country or
region, you can use an HTTP proxy and set this option to the corresponding URL.

## Model

- Type: `string`
- Default: `gpt-3.5-turbo`

This option is used to set the chat model. If your account has the privilege to access the gpt-4 model, you can
configure this option accordingly.

## APIType

- Type: `string`
- Default: `OPEN_AI`

This option is used to set the type of the API.

- `OPEN_AI`: Use the OpenAI API.
- `AZURE`: Use the Azure API.

## EnableCodeCompletion

- Type: `boolean`
- Default: `false`
- Version: `>=2.0.0-rc.6`

This option is used to enable the code completion feature in the code editor.

## CodeCompletionModel

- Type: `string`
- Version: `>=2.0.0-rc.6`

This option is used to set the code completion model, leave it blank if you want to use the chat model.
