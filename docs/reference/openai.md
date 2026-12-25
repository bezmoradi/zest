# OpenAI

Zest uses Anthropic's Claude models by default. To use OpenAI's models instead, choose OpenAI on the [welcome screen](commands.md#the-welcome-screen) the first time you run `zest`, or set the provider in the config file and give Zest an OpenAI API key:

```toml
schema_version = 1

[provider]
name = "openai"
```

```sh
export OPENAI_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session: it lists the providers, and choosing another one saves `provider.name`, which takes effect from the next `/new` and when Zest starts again, never in the middle of a conversation: the running conversation keeps the provider it started with. `/reload` after editing `provider.name` does the same. When that provider has no API key, the row asks for it, checks it and stores it before it switches ([A provider without an API key](commands.md#a-provider-without-an-api-key)). It also removes `model.id` from the config file unless it is one of the new provider's models, since a model of one provider means nothing to another, so the new provider starts with its own default model. While `provider.name` names another provider than the running conversation's, a model chosen as the default for new sessions applies to the conversation but isn't saved as `model.id`.

The welcome screen, `/settings` and `zest key set` store the key in OpenAI's own key file, `openai-api-key` in Zest's config folder; Zest never reads the Anthropic key file `api-key` for OpenAI, or OpenAI's for Anthropic ([The API key](keys.md)). `[provider.openai]` takes `api_key_env`, `key_source`, `base_url` and `effort` ([Config](config.md)).

## Models and prices

| Model ID | Name | Input | Cache write | Cached input | Output |
|---|---|---|---|---|---|
| `gpt-6-luna` | GPT-6 Luna, the cheapest, for small tasks | $0.10 | $0.125 | $0.01 | $0.50 |
| `gpt-6.1-terra` | GPT-6.1 Terra, fast | $1 | $1.25 | $0.05 | $5 |
| `gpt-6.2-sol` | GPT-6.2 Sol, the default | $2 | $2.50 | $0.10 | $10 |
| `gpt-6.3-astra` | GPT-6.3 Astra, the most capable | $8 | $10 | $0.40 | $40 |

Prices are US dollars per million tokens, OpenAI's standard rates for prompts up to 272,000 tokens, as OpenAI's pricing page listed them on 2026-12-24. Input tokens OpenAI reports as written to its cache (`cache_write_tokens`) cost 1.25 times the input price; Zest counts them apart from the other input tokens, as `cache_write_5m_tokens` in [JSON Lines](jsonl.md) and the [journal](journal.md) and as `cache written` in `/status`, as it counts Anthropic's 5-minute cache writes. `/model`, `/settings` and the welcome screen offer these four; the Explore model setting takes a cheaper one for the helpers that search the project.

## How it differs from Anthropic

- **The API:** Zest calls `POST <base_url>/responses` with `stream: true` and `store: false`. It sends the system prompt as a `developer` message, the first item of `input`, describes tools as functions, and returns each tool result with its `call_id`. The API key goes in the `Authorization` header.
- **Caching:** OpenAI caches a request's prefix by itself. The system prompt is part of that prefix, since Zest sends it as the first item of `input`: the models Zest offers put the API's `instructions` after `input` and never cache them. A conversation's next request starts with the whole `input` of the one before, so it pays full price only for what was added since, unless the conversation was compacted. A cache breakpoint of its own (`prompt_cache_breakpoint`) after the system prompt keeps the prompt and the tools cached apart from the conversation, so a new session or the request after a compaction can read them. Zest sends it, and the two fields below, only to the models in the table above; an endpoint that refuses one gets the request again without it, and no later request holds it.
- **Web access:** when you turn it off in a conversation that started with it, Zest leaves the web search in the tool list, which is part of the cached prefix, and names the tools the model may still call (`tool_choice` `allowed_tools`), so OpenAI doesn't let it search.
- **Context:** Zest counts each model's context as 272,000 tokens, though the models take more, because OpenAI charges a higher rate past 272,000 input tokens and Zest doesn't know those rates. Compaction keeps a session below it.
- **Compaction:** Zest compacts at the times [the config page](config.md#compaction) gives, always on demand: it asks the model for a summary of the conversation so far, with the same keep list, layout and opening line as with Anthropic, then starts the next request from that summary instead of the earlier messages. `/compact` does the same at once. The summary request, and the one at a turn, tool-call or cost limit, send the same tools as every other request with `tool_choice: "none"`, so OpenAI's cached prefix still matches and the model keeps its tool definitions, but no tool can run.
- **Effort:** `/effort`, an editor's effort option, `--effort` and `provider.openai.effort` take `low`, `medium`, `high`, `xhigh` or `max`. The level a conversation starts with is sent as `reasoning.effort` and stays there; a later one goes in as a `configuration_update` item before your next message, so what came before stays cached. The model's own default is `medium`.
- **Images:** a prompt's images go as data URLs; an image a tool returns, such as one `read` loads, follows the tool results in a user message of its own. Each image there comes after a line naming its tool call, such as `From tool call call_1:`.
- **Explore and search** work the same: they are Zest's own tools, and the explore helper uses the session's provider and model.
- **Retries:** a 408, 409, 429 or server error before the answer starts is sent again up to twice (`provider.openai.max_retries`), after `retry-after` or a short wait, as with Anthropic. A `retry-after` over 60 seconds ends the run at once, with a message saying how long OpenAI asks to wait. A stream that sends nothing for 90 seconds, or breaks, is handled as Anthropic's is: `--print` sends the request once more, and the text shown so far is taken back. A stream that ends with `data: [DONE]` before its `response.completed` event didn't break but is malformed: the run ends with `malformed response: the stream ended with [DONE] before its response.completed event`, and the request isn't sent again. A 401 is reported as `the API refused the API key` with the request ID, since OpenAI's own message repeats part of the key. OpenAI's refusal of a text over 10 MiB (`string too long`), as a 400 or in the stream, ends the run as `context_limit`, like `context_length_exceeded`, with no estimated usage counted. For any other answer that broke off or that you stopped, OpenAI reports no usage, so Zest estimates it: what the last finished request of the last 30 minutes sent counts as cached input, the rest by its length, and an image by its size in pixels; a stream error that gives no reason says `no reason given`.
- **Reasoning:** Zest keeps encrypted reasoning items with the local session and sends them back to OpenAI on later turns, as long as the model stays the same. After `/model` the new model gets the earlier answers as plain text and tool calls, without the reasoning. Reasoning tokens count toward `context.compact_at_tokens`.

`zest config check` checks `model.id` against OpenAI's model list (`GET <base_url>/models`), as with Anthropic. A session keeps the provider it started with: resuming it under the other provider is refused, with `/resume` in a session, `--resume` and `--continue` at startup (exit 2), and an editor's `session/resume`.
