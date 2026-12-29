# AI Assistant

Connect a language model to explain and improve Nginx configurations, to help in the terminal, and to complete code while
you type. Nginx UI works with every provider that offers an OpenAI-compatible API, including models on your own server.

The assistant only answers. It does not change files or run commands.

::: warning
Questions and configurations are sent to the provider you choose. The chat sends the whole configuration that is
open in the editor, also when it contains passwords or tokens. Use a model on your own server for
configurations that must not leave it.
:::

## Connect a provider

You need an administrator account and an API token of the provider.

1. Open **Preference** > **LLM**.
2. Choose the **Provider**: OpenAI, Atlas Cloud, MiniMax or Custom.
3. For Custom, enter the **API Base Url**, for example `http://localhost:11434/v1` for Ollama. For the other providers you
   can leave it blank.
4. Enter the **API Token**. Nginx UI then lists the models of the provider.
5. If the server reaches the provider only through a proxy, open **Advanced** and enter the **API Proxy**. For Azure OpenAI,
   set the **API Type** to Azure there.
6. In **Assistant models**, choose one or more models. If the provider does not offer a list, type the name of the model.
7. Choose the **Default model**. It is used for new chats and for the titles of chats.
8. Save the settings. If your account has a second factor, confirm it.

The same options in `app.ini` are described in [OpenAI settings](./config-openai).

## Set up thinking levels

Some models can think longer before they answer. Providers use different request fields for this, so each model needs a
convention.

1. In **Preference** > **LLM** > **Thinking**, find the model. Nginx UI suggests a convention from its name.
2. Choose another convention if it does not fit, or **No thinking control** to hide the choice in the chat.
3. To edit the fields yourself, click the levels next to the model. Enter a JSON object for each level, such as
   `{"reasoning_effort": "high"}`. Leave a level empty to hide it.
4. Save the settings.

## Ask about a configuration

1. Open a site, a stream or a configuration file in the editor.
2. Open the **Chat** tab on the right.
3. Enter a question and press Enter. Press Shift+Enter for a new line.
4. Copy what you need from the answer into the editor, check it and save the file.

Every question carries the configuration that is open in the editor, including changes you have not saved. The content of
files that it includes is not sent, so paste the relevant lines into the chat.

Below the input field you can choose the model, if there are several, and the thinking level.

Read-only users have no **Chat** tab.

## Ask in the terminal

Open **Terminal** and click **Show Assistant**. See [Terminal](./terminal#ask-the-assistant).

## Manage chats

Nginx UI saves the chats in its database, separately for each configuration file and for the terminal. All administrators
of the instance see the same chats.

| Action | How |
|---|---|
| Start a new chat | Click the plus icon |
| Open an older chat | Click the history icon and search for its title |
| Rename, duplicate or delete a chat | Open the menu of its tab. The last chat cannot be deleted |
| Change a question | Click **Modify** below the question, then **Save** |
| Get another answer | Click **Regenerate response** |
| Remove the messages of a chat | Click **Clear** |

## Turn on code completion

1. In **Preference** > **LLM** > **Code Completion**, turn on **Enable Code Completion**.
2. Choose a **Code Completion Model**. A small, fast model works best. If you leave it empty, the default model is used.
3. Save the settings and reload the editor page.

When you pause while typing, a suggestion appears in gray. Press Tab to accept it, or Esc to remove it.

Code completion works in Nginx configurations. It sends the content of the file to the provider, except when the file
contains a certificate, a private key, or a quoted value for `password`, `secret` or `apiKey`.

## Use the assistant with several nodes

Questions always go to the provider of the instance you are signed in to, also while you work on another node. You do not
need to set up the provider on the nodes.

## Troubleshooting

| Message or problem | Solution |
|---|---|
| **The provider rejected the API token** | Check the token, and that it belongs to the selected provider |
| **The endpoint does not provide a model list** | Type the model name yourself. Chat can still work |
| **Timed out connecting to the endpoint** or **Unable to reach the endpoint** | Check the **API Base Url** from the server, not from your computer. In a container, `localhost` is the container. Set the **API Proxy** if needed |
| **Model … is not enabled for the assistant** | The model was removed from **Assistant models**. Choose another one in the chat |
| The chat shows an error of the provider | The model name, the balance of the account or a thinking field is usually wrong. The [log of Nginx UI](./troubleshooting#find-the-logs) contains the error as `CompletionStream error` |
| No suggestions appear in the editor | Check that code completion is on, that the file is an Nginx configuration without keys or passwords, and that the **WebSocket** entry in [Self Check](./troubleshooting#self-check) is green |

## Related

- [OpenAI settings](./config-openai)
- [Terminal](./terminal)
- [Sites](./sites)
- [MCP](./mcp), to manage Nginx UI from an external AI client
