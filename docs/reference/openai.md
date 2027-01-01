# OpenAI

Zest uses Anthropic's Claude models by default. To use OpenAI's models instead, choose OpenAI on the [welcome screen](commands.md#the-welcome-screen) the first time you run `zest`. It then asks how to connect: with [your ChatGPT plan](#your-chatgpt-plan), or with an API key, which OpenAI bills per use. Or set the provider in the config file and give Zest an OpenAI API key:

```toml
schema_version = 1

[provider]
name = "openai"
```

```sh
export OPENAI_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session: it lists the providers, and choosing another one saves `provider.name`, which takes effect from the next session, never in the middle of a conversation, so Zest [offers to start one](commands.md#when-a-saved-setting-applies): the running conversation keeps the provider it started with. `/reload` after editing `provider.name` does the same. For OpenAI the row first asks how to connect, with a browser sign-in or an API key. When the provider has no API key, the row asks for it, checks it and stores it before it switches ([A provider without an API key](commands.md#a-provider-without-an-api-key)). It also removes `model.id` from the config file unless it is one of the new provider's models, since a model of one provider means nothing to another, so the new provider starts with its own default model. While `provider.name` names another provider than the running conversation's, a model chosen as the default for new sessions applies to the conversation but isn't saved as `model.id`.

The welcome screen, `/settings` and `zest key set` store the key in OpenAI's own key file, `openai-api-key` in Zest's config folder; Zest never reads the Anthropic key file `api-key` for OpenAI, or OpenAI's for Anthropic ([The API key](keys.md)). `[provider.openai]` takes `api_key_env`, `key_source`, `base_url`, `effort`, `max_retries`, `max_retry_wait_seconds` and `silence_timeout_seconds` ([Config](config.md)), and the variable `OPENAI_BASE_URL` wins over `base_url`.

## Your ChatGPT plan

With a ChatGPT plan that OpenAI lets other apps use, Zest can work on that plan instead of an API key. Choose `Continue with ChatGPT` on the welcome screen or in the Provider row of `/settings`, or run:

```sh
zest key login
```

Your browser opens OpenAI's sign-in page, and Zest waits up to 5 minutes for the answer. When no browser opens, Zest says so; open the address it shows yourself, on the same computer. If a refusal comes back without the sign-in's `state`, Zest can't tell whether it is yours: it says so once and still waits, so stop the sign-in if you refused. Over SSH Zest says that ChatGPT needs a browser on this computer: sign in from a terminal on the computer itself, or use an API key.

The sign-in works only with OpenAI's own address. When `base_url` or `OPENAI_BASE_URL` names another server, Zest refuses it before it opens a browser or sends anything, and says what to change. An address on this computer is allowed, for a server that stands in for OpenAI's.

- **One way at a time.** `provider.openai.key_source = "chatgpt"` makes the plan the way Zest connects; the sign-in sets it. Zest never changes from the plan to an API key or back by itself: not at the plan's limit, not when the sign-in has ended, and not because `OPENAI_API_KEY` is set. To use an API key, choose it in `/settings` or run `zest config unset provider.openai.key_source`; the saved sign-in stays, so choosing the plan again needs no browser.
- **What it costs.** The row below the input shows `ChatGPT plan` instead of a dollar amount, and `/status` links to [your usage](https://chatgpt.com/settings/usage). OpenAI doesn't tell Zest what a request uses of the plan, so `agent.max_run_cost_usd` can't stop a run, which Zest says at the start when it is set, and [JSON Lines](jsonl.md) has a cost of 0 with `cost_unknown`. `agent.max_turns` works.
- **At the limit** the run ends with a message that links to your usage, and Zest doesn't try again.
- **Models** are the ones OpenAI lists for your account; `/model` reads the list again. When `model.id` isn't one of them, the sign-in sets another and says which.
- **Requests** go to the same address as with a key, without `max_output_tokens`, which the plan doesn't take, so `model.max_output_tokens` has no effect. They also go without the three cache fields described [below](#how-it-differs-from-anthropic), so a new effort level, or turning web access off, in the middle of a conversation starts the prompt cache over. When the plan refuses web search, Zest sends the request again without it and says so once.
- **When OpenAI no longer accepts the sign-in,** the run ends with ``ChatGPT didn't accept Zest's sign-in: `zest key login` signs in again``.
- **`--print`, CI and editors** use the saved sign-in and never open a browser. Without one they stop and name `zest key login`.

Zest saves one account. `zest key login --another-account` signs in with another one and replaces the first when the new sign-in works. `zest key logout` signs out: it asks OpenAI to end the sign-in, for at most 8 seconds, and deletes the tokens here. When OpenAI doesn't confirm it, Zest says so; then disconnect Zest in ChatGPT's settings.

The sign-in is in `chatgpt-login.json` in Zest's config folder, with mode 0600: the two tokens, your email address when your account has one, the IDs that OpenAI knows you, this computer and Zest by, and whether you declined the plan permission, so that the next sign-in asks for it again. Zest checks the ID token that OpenAI sends with them and doesn't keep it, so there is one secret less in the file; signing in again can therefore show one more screen to choose the account. The tokens are as secret as a key, and Zest hides them [in the same places](keys.md#where-zest-hides-the-key). Zest renews them shortly before they end; when OpenAI doesn't answer, it goes on with the token it has while that still holds. It sends them only to the server that gave them: with OpenAI's own address in `base_url`, to `auth.openai.com` and `api.openai.com`; after you change `base_url` to another server, Zest refuses to use the saved sign-in there.

## Models and prices

| Model ID | Name | Input | Cache write | Cached input | Output |
|---|---|---|---|---|---|
| `gpt-6-luna` | GPT-6 Luna, the cheapest, for small tasks | $0.10 | $0.125 | $0.01 | $0.50 |
| `gpt-6.1-terra` | GPT-6.1 Terra, fast | $1 | $1.25 | $0.05 | $5 |
| `gpt-6.2-sol` | GPT-6.2 Sol, the default | $2 | $2.50 | $0.10 | $10 |
| `gpt-6.3-astra` | GPT-6.3 Astra, the most capable | $8 | $10 | $0.40 | $40 |

Prices are US dollars per million tokens, OpenAI's standard rates for prompts up to 272,000 tokens, as OpenAI's pricing page listed them on 2027-01-01. Input tokens OpenAI reports as written to its cache (`cache_write_tokens`) cost 1.25 times the input price; Zest counts them apart from the other input tokens, as `cache_write_5m_tokens` in [JSON Lines](jsonl.md) and the [journal](journal.md) and as `cache written` in `/status`, as it counts Anthropic's 5-minute cache writes. `/model`, `/settings` and the welcome screen offer these four; the Explore model setting takes a cheaper one for the helpers that search the project.

## How it differs from Anthropic

- **The API:** Zest calls `POST <base_url>/responses` with `stream: true` and `store: false`. It sends the system prompt as a `developer` message, the first item of `input`, describes tools as functions, and returns each tool result with its `call_id`. The API key goes in the `Authorization` header.
- **Caching:** OpenAI caches a request's prefix by itself. The system prompt is part of that prefix, since Zest sends it as the first item of `input`: the models Zest offers put the API's `instructions` after `input` and never cache them. A conversation's next request starts with the whole `input` of the one before, so it pays full price only for what was added since, unless the conversation was compacted. A cache breakpoint of its own (`prompt_cache_breakpoint`) after the system prompt keeps the prompt and the tools cached apart from the conversation, so a new session or the request after a compaction can read them. Zest sends it, and the two fields below, only to the models in the table above and to newer ones, of the GPT-6 family on; an endpoint that refuses one gets the request again without it, and no later request holds it.
- **Web access:** when you turn it off in a conversation that started with it, Zest leaves the web search in the tool list, which is part of the cached prefix, and names the tools the model may still call (`tool_choice` `allowed_tools`), so OpenAI doesn't let it search.
- **New models:** OpenAI's list holds only names, so `/model` shows those of the GPT-5 family and newer that don't name another kind of work, such as `image` or `realtime`, under their IDs, and Zest [estimates](config.md#a-model-zest-doesnt-know) their price and context. With a `base_url` of your own, any other name that endpoint lists can be typed after `/model`.
- **Context:** Zest counts the context of each model it knows as 272,000 tokens, though the models take more, because OpenAI charges more past 272,000 input tokens. Compaction keeps a session below it. With [`context.compaction = "off"`](config.md#compaction) a session can pass it. A request with more input tokens, cached ones included, then costs twice as much for input and cache and 1.5 times as much for output, on all its tokens, and Zest counts it so.
- **Compaction:** Zest compacts at the times [the config page](config.md#compaction) gives, always on demand: it asks the model for a summary of the conversation so far, with the same keep list, layout and opening line as with Anthropic, then starts the next request from that summary instead of the earlier messages. `/compact` does the same at once. The summary request, and the one at a turn, tool-call or cost limit, send the same tools as every other request with `tool_choice: "none"`, so OpenAI's cached prefix still matches and the model keeps its tool definitions, but no tool can run.
- **Effort:** `/effort`, an editor's effort option, `--effort` and `provider.openai.effort` take `low`, `medium`, `high`, `xhigh` or `max`. The level a conversation starts with is sent as `reasoning.effort` and stays there; a later one goes in as a `configuration_update` item before your next message, so what came before stays cached. The model's own default is `medium`.
- **Images:** a prompt's images go as data URLs; an image a tool returns, such as one `read` loads, follows the tool results in a user message of its own. Each image there comes after a line naming its tool call, such as `From tool call call_1:`.
- **Explore and search** work the same: they are Zest's own tools, and the explore helper uses the session's provider and model.
- **Retries:** a 408, 409, 429 or server error before the answer starts is sent again up to twice (`provider.openai.max_retries`), after `retry-after` or a short wait, as with Anthropic. A `retry-after` over 60 seconds (`provider.openai.max_retry_wait_seconds`) ends the run at once, with a message saying how long OpenAI asks to wait. A stream that sends nothing for 90 seconds (`provider.openai.silence_timeout_seconds`), or breaks, is handled as Anthropic's is: `--print`, the builder and every helper send the request once more, and the text shown so far is taken back. A stream that ends with `data: [DONE]` before its `response.completed` event didn't break but is malformed: the run ends with `malformed response: the stream ended with [DONE] before its response.completed event`, and the request isn't sent again. A 401 is reported as `the API refused the API key`, since OpenAI's own message repeats part of the key. OpenAI's refusal of a text over 10 MiB (`string too long`), as a 400 or in the stream, counts as a conversation that is too long, like `context_length_exceeded`: Zest [compacts it once and goes on](config.md#compaction), or ends the run as `context_limit`, and counts no estimated usage. For any other answer that broke off or that you stopped, OpenAI reports no usage, so Zest estimates it: what the last finished request of the last 30 minutes sent counts as cached input, the rest by its length, and an image by its size in pixels; a stream error that gives no reason says `no reason given`.
- **Reasoning:** Zest keeps encrypted reasoning items with the local session and sends them back to OpenAI on later turns, as long as the model stays the same. After `/model` the new model gets the earlier answers as plain text and tool calls, without the reasoning. Reasoning tokens count toward `context.compact_at_tokens`.

`zest config check` checks `model.id` against OpenAI's model list (`GET <base_url>/models`), as with Anthropic. A session keeps the provider it started with: resuming it under another provider is refused, with `/sessions` in a session, `--resume` and `--continue` at startup (exit 2), and an editor's `session/resume`.
