# Grok (xAI)

To use xAI's Grok models directly, choose Grok (xAI) on the [welcome screen](commands.md#the-welcome-screen), or set the provider in the config file and give Zest an API key, which you create in [xAI's console](https://console.x.ai):

```toml
schema_version = 1

[provider]
name = "grok"
```

```sh
export XAI_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session, under the rules [the OpenAI page](openai.md) gives for a switch: it takes effect from the next `/new`, asks for a key when there is none, and removes a `model.id` of another provider. An API key is the only way in: Zest has no browser login for it.

The welcome screen, `/settings` and `zest key set` store the key in a key file of its own, `grok-api-key` in Zest's config folder ([The API key](keys.md)). `[provider.grok]` takes `api_key_env`, `key_source`, `base_url`, `effort` and `max_retries` ([Config](config.md)); the default address is `https://api.grok.com/v1`.

xAI's sign-in for its own command-line tool isn't open to other programs, so a Grok subscription doesn't work here.

## Models

The welcome screen, `/model` and `/settings` offer Grok 4.7 (`grok-4.7`), the default, Grok 4.6, Grok 4.5 and Grok 4.3, the cheapest. Any other model on the list works too: type its ID after `/model`, or set `model.id`. It has to be able to use tools; Zest says so when it can't, and before any request when the list doesn't have it. The other names xAI gives a model, such as `grok-latest`, work as well. Prices are on [xAI's models page](https://docs.grok.com/developers/models).

Zest reads xAI's model list to know a model's context window, longest answer, effort levels, whether it takes images, and its price. It reads the list once each time it runs, and only when a request or a check needs it: `zest --help` or a start with another provider never does. When the list can't be read, the run stops and says so; Zest doesn't guess.

## What it costs

xAI says with each answer what it cost, web searches included, and Zest counts that. An answer without a reported cost, such as one you stopped, counts at the prices of xAI's list, plus $5 for 1,000 searches. From 200,000 input tokens on, a request costs double, so Zest counts a model's context only up to there, and compaction keeps a session below it.

`model.max_output_tokens` limits only the text of an answer at xAI, not the model's reasoning, so it doesn't limit the cost. `agent.max_run_cost_usd` does.

## Your data

Your code, the output of commands and the files the model reads go to xAI. It says it doesn't train on what comes through the API without your permission. Zest sends `store: false`; xAI still keeps requests for 30 days unless your team has zero retention. A request that breaks xAI's usage policy and is caught before an answer costs a fee. Read [xAI's security FAQ](https://docs.grok.com/developers/faq/security) and [terms](https://spacexsi.com/legal/terms-of-service-enterprise).

## How it differs from OpenAI

Zest speaks the same Responses format, so [the OpenAI page](openai.md#how-it-differs-from-anthropic) holds here too, except for this:

- **The system prompt** goes in `instructions`.
- **Caching:** each request carries a `prompt_cache_key`, a hash that names the conversation and nothing else; without it xAI often charges the full price.
- **Effort:** `low`, `medium`, `high`, xAI's default, or `xhigh`, as far as the model has the level; there is no `max`. A level chosen during a conversation starts the prompt cache over, and Zest says so once.
- **Silence:** Grok can think for minutes without sending anything, so Zest waits up to 10 minutes for the next piece of an answer, not 90 seconds.
- **Images:** the limits are OpenAI's: 2,048 pixels on the longest side, 10 MiB an image, 20 images and 40 MiB a prompt. xAI takes no GIF, so a GIF goes as a PNG of its first frame.
- **A refused key:** xAI answers a wrong key with a 400, not a 401. Zest reports both as `the API refused the API key`.
- **Growing too fast:** when xAI answers `slow_down`, Zest waits as long as xAI asks and tries again, like any rate limit.

`zest config check` looks `model.id` up in xAI's list. The welcome screen checks a key with `GET <base_url>/api-key`, which also tells a blocked key or team.
