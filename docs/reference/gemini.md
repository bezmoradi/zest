# Google Gemini

To use Google's Gemini models, choose Google Gemini on the [welcome screen](commands.md#the-welcome-screen) the first time you run `zest`, or set the provider in the config file and give Zest a Gemini API key, which you create in [Google AI Studio](https://aistudio.google.com/apikey):

```toml
schema_version = 1

[provider]
name = "gemini"
```

```sh
export GEMINI_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session, under the rules [the OpenAI page](openai.md) gives for a switch: it takes effect from the next session, which Zest offers to start, asks for a key when there is none, and removes a `model.id` of another provider. An API key is the only way in: Zest has no sign-in with a Google account.

The welcome screen, `/settings` and `zest key set` store the key in Gemini's own key file, `gemini-api-key` in Zest's config folder ([The API key](keys.md)). `[provider.gemini]` takes `api_key_env`, `key_source`, `base_url`, `effort`, `max_retries`, `max_retry_wait_seconds` and `silence_timeout_seconds` ([Config](config.md)); `GOOGLE_GEMINI_BASE_URL` overrides `base_url`.

## Use a paid key

A key without billing works on Google's free tier, and what you send there isn't private: Google uses your prompts and the answers to improve its products and machine learning, and people may read them. Zest sends your code, the output of commands and the files the model reads. Google itself says not to send sensitive, confidential or personal information to the free tier.

So use a key of a Google Cloud project with billing turned on. In the European Economic Area, Switzerland and the United Kingdom, Google's terms allow only paid use in an application offered to users. The terms also ask for users of 18 and over, and for professional or business use. Read them before you start: [Gemini API terms](https://aistudio.google.com/docs/terms).

Zest sends every request with `store: false`, so Google doesn't keep the conversation for later requests; Zest keeps it in the local session and sends it back each time.

## Models and prices

| Model ID | Name | Effort levels | Input | Cached input | Output |
|---|---|---|---|---|---|
| `gemini-4-carbon` | Gemini 4 Carbon, the most capable | `low`, `medium`, `high` | $4 | $0.20 | $20 |
| `gemini-4-neon` | Gemini 4 Neon, very capable | `low`, `medium`, `high`, `xhigh` | $3 | $0.15 | $15 |
| `gemini-helium` | Gemini Helium, capable and fast, the default | `minimal`, `low`, `medium`, `high`, `xhigh` | $1.50 | $0.075 | $7.50 |
| `gemini-3.5-flash-lite` | Gemini 3.5 Flash-Lite, the cheapest, for small tasks | `minimal`, `low`, `medium`, `high` | $0.30 | $0.03 | $2.50 |

Prices are US dollars per million tokens, Google's standard rates as its [pricing page](https://aistudio.google.com/docs/pricing) listed them on 2027-01-01. The model's thinking is billed as output, and Zest counts it so.

Google has announced a change for January 12, 2027: with the Gemini 4 models and Helium, the input tokens of a prompt of 4,096 tokens or more that don't come from the cache cost 1.25 times the input price. Zest applies it from that day on, by UTC, and then counts those tokens as `cache_write_5m_tokens` in [JSON Lines](jsonl.md) and as `cache written` in `/status`. The free tier costs nothing, but Google's answers don't say which tier a key is on, so Zest shows the paid price there too.

`model.id` can name another Gemini model. Zest knows the prices of `gemini-4-hydrogen` and `gemini-3.8-flash` as well, the second at $1.50 per million input tokens, $0.15 for those from the cache and $7.50 for output; any other model counts at the price of the middle one, and Zest says that the cost is an estimate ([a model Zest doesn't know](config.md#a-model-zest-doesnt-know)). `/model` also shows the newer Gemini models on Google's list that think and answer in text.

## How it differs from the other providers

- **The API:** Zest calls Google's Interactions API, `POST <base_url>/v1/interactions`, with `stream: true` and `store: false`. The system prompt goes in `system_instruction`, the tools as functions, and the API key in the `x-goog-api-key` header.
- **Thinking:** each answer comes as a list of steps: thoughts, text and tool calls. Zest keeps every step as it came, fields it doesn't know included, and sends them all back in the same order, since Google checks the signature on a thought and on a call. Zest asks for no thought summaries. When Google refuses a signature, Zest sends the conversation once more without the thoughts, with the stand-in signature Google documents on each call.
- **Effort:** `/effort`, an editor's effort option, `--effort` and `provider.gemini.effort` take the levels in the table above, sent as `generation_config.thinking_level`. A level chosen during a run applies from your next message. Google's cache starts over when the level changes, so the first request after a change costs more, and Zest says so once. A level the model lacks is refused before anything is sent: `gemini-4-carbon has no effort level xhigh; it takes low, medium or high`. A model that lacks the level in use is refused the same way, so change the effort first. The [explore](explore.md) helpers and the [builder](builder.md) use the session's effort, so `explore.model` and `builder.model` must take it too.
- **The longest answer:** Gemini writes at most 65,536 tokens in one answer. A higher `model.max_output_tokens` is refused with a message that says so.
- **No web search:** Zest offers no web search or page reading with Gemini, so `web.enabled` has no effect ([Web search and page reading](web.md)).
- **Caching:** Google caches a request's beginning by itself. A conversation's next request starts with the whole input of the one before, unless the conversation was compacted. Google reports what it read from the cache, not what it wrote.
- **Compaction:** as with OpenAI: Zest asks the model for a summary, with the same tools and `tool_choice: "none"`, and starts the next request from it. Zest counts each model's context as 1,048,576 tokens.
- **Images:** an image a tool returns goes inside that tool's result. Google takes no GIF, so Zest sends a GIF as a PNG of its first frame. The limits are 2,048 pixels on the longest side, 10 MiB an image, and 20 images and 40 MiB a prompt.
- **An empty answer or a broken call:** Gemini sometimes ends an answer with neither text nor a tool call, or writes a call that can't be read. Zest never takes that for a finished answer: it says so, waits 2 seconds and sends the request again, at most twice and never more often than `provider.gemini.max_retries`. When the last try is no better, the run ends with `the model answered with no text and no tool call, 3 times in a row` or `the model's tool call can't be read, 3 times in a row`. What the failed tries cost counts toward the run's cost; their tokens aren't in the token counts of the answer that follows.
- **Retries:** a 408, 409, 429 or server error before the answer starts is sent again up to twice (`provider.gemini.max_retries`), after the wait Google names, in a header or in the error itself. A wait over 60 seconds (`provider.gemini.max_retry_wait_seconds`) ends the run at once, with a message that says how long. A used-up quota isn't tried again, also when Google reports it in the middle of an answer.
- **A refused key:** Google answers a wrong key with a 400, not a 401. Zest reports both as `the API refused the API key`.
- **A blocked answer:** when Google stops an answer for safety, for text it recites or for another rule of its own, the run ends as refused, with Google's reason.

`zest config check` checks `model.id` against Google's model list (`GET <base_url>/v1beta/models`). A session keeps the provider it started with, as [the OpenAI page](openai.md) says.
