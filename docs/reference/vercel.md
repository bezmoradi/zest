# Vercel AI Gateway

[Vercel AI Gateway](https://vercel.com/docs/ai-gateway) passes requests on to the models of many companies, with one key, at the companies' list prices. Choose Vercel AI Gateway on the [welcome screen](commands.md#the-welcome-screen), or set the provider in the config file and give Zest a key, which you create in the AI Gateway section of your Vercel dashboard:

```toml
schema_version = 1

[provider]
name = "vercel"
```

```sh
export AI_GATEWAY_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session, under the rules [the OpenAI page](openai.md) gives for a switch: it takes effect from the next `/new`, asks for a key when there is none, and removes a `model.id` of another provider. An API key is the only way in: Zest has no browser login for it.

The welcome screen, `/settings` and `zest key set` store the key in a key file of its own, `vercel-api-key` in Zest's config folder ([The API key](keys.md)). `[provider.vercel]` takes `api_key_env`, `key_source`, `base_url`, `effort` and `max_retries` ([Config](config.md)); the default address is `https://ai-gateway.vercel.sh/v1`.

## Models

The welcome screen, `/model` and `/settings` offer five: `openai/gpt-6.2-sol`, the default, `openai/gpt-6.3-astra`, `anthropic/claude-opus-5.6`, `anthropic/claude-sonnet-5.6` and `spacexai/grok-4.7`. Any other model on the list works too: type its ID after `/model`, or set `model.id`. It has to be able to use tools; Zest says so when it can't, and before any request when the list doesn't have it. [Vercel's models page](https://vercel.com/ai-gateway/models) shows them all with their prices.

Zest reads Vercel's model list to know a model's context window, longest answer, effort levels, whether it takes images, and its price. It reads the list once each time it runs, and only when a request or a check needs it: `zest --help` or a start with another provider never does. When the list can't be read, the run stops and says so; Zest doesn't guess.

## What it costs

Vercel doesn't say with an answer what it cost, so Zest counts the tokens at the prices of Vercel's list. For a model that several companies run at different prices this is an estimate; your Vercel dashboard has the bill. An answer from a model without a listed price has `cost_unknown` in [JSON Lines](jsonl.md), and Zest says that a spending limit can't stop it.

## Your data

Your code, the output of commands and the files the model reads go to Vercel and from there to the company that runs the model. Vercel logs the model, tokens, cost and time, but doesn't keep prompts or answers. By default it doesn't choose companies by how long they keep data, and its terms let the makers of models it calls stealth models train on what you send. Read [Vercel's AI terms](https://vercel.com/legal/ai-product-terms) and [its page on data retention](https://vercel.com/docs/ai-gateway/security-and-compliance/zdr). Zest sends nothing that names it as the app.

## How it differs from OpenAI

Zest speaks the same Responses format, so [the OpenAI page](openai.md#how-it-differs-from-anthropic) holds here too, except for this:

- **Caching:** each request carries a `prompt_cache_key`, a hash that names the conversation and nothing else. Claude models get `caching: "auto"`, which has Vercel set Anthropic's cache marks.
- **Web access:** only a model whose list entry has web search and its price gets the search.
- **Reasoning** goes back only to the model that wrote it. After `/model`, the new model gets the earlier answers as text and tool calls.
- **Images:** 2,000 pixels on the longest side, 3.75 MiB an image, 20 images and 15 MiB a prompt. Grok models take no GIF, so a GIF goes to them as a PNG of its first frame. For a model that takes no images, a prompt with an image is refused before it is sent; an earlier prompt's image, or one a tool returned, is left out with a note in its place.
- **Compaction:** as with OpenAI: Zest asks the model for a summary with the same tools and `tool_choice: "none"`. Where a model costs more from a certain prompt length on, Zest counts its context only up to there, so compaction keeps a session below it.
- **Effort:** `/effort`, `--effort` and `provider.vercel.effort` take `low`, `medium`, `high`, `xhigh` or `max`, as far as the list gives the model that level; another one is refused before the request. A level chosen during a conversation starts the prompt cache over, and Zest says so once.
- **Errors:** Zest goes by the kind Vercel names (`error.type`). A spent budget, an empty balance and a missing payment method end the run with Vercel's own message.

`zest config check` looks `model.id` up in Vercel's list. The welcome screen checks a key with `GET <base_url>/credits`.
