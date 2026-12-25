# OpenRouter

[OpenRouter](https://openrouter.ai) passes requests on to the models of many companies, with one key and one bill. Choose OpenRouter on the [welcome screen](commands.md#the-welcome-screen), which offers a [sign-in in your browser](#sign-in-with-your-browser) or an API key. Or set the provider in the config file and give Zest a key, which you create on [OpenRouter's keys page](https://openrouter.ai/keys):

```toml
schema_version = 1

[provider]
name = "openrouter"
```

```sh
export OPENROUTER_API_KEY=<your key>
zest
```

The Provider row of `/settings` does the same from a session, under the rules [the OpenAI page](openai.md) gives for a switch: it takes effect from the next `/new`, asks for a key when there is none, and removes a `model.id` of another provider.

## Sign in with your browser

`Continue with OpenRouter`, on the welcome screen and in `/settings`, and `zest key login` open OpenRouter's page, where you allow Zest in. OpenRouter then makes an ordinary API key with the label `Zest`, and Zest checks it and stores it exactly as a key you type. From then on nothing differs from a key of your own: `zest key rm` deletes it here, and [OpenRouter's keys page](https://openrouter.ai/keys) revokes it or gives it a spending limit.

Zest waits up to 5 minutes. When no browser opens, open the address Zest shows yourself. Over SSH, the page shows a code instead, on whichever computer you open it: paste it in Zest.

## Your key

The welcome screen, `/settings` and `zest key set` store the key in a key file of its own, `openrouter-api-key` in Zest's config folder ([The API key](keys.md)). `[provider.openrouter]` takes `api_key_env`, `key_source`, `base_url`, `effort` and `max_retries` ([Config](config.md)); the default address is `https://openrouter.ai/api/v1`.

## Models

The welcome screen, `/model` and `/settings` offer five: `openai/gpt-6.2-sol`, the default, `openai/gpt-6.3-astra`, `anthropic/claude-opus-5.6`, `anthropic/claude-sonnet-5.6` and `x-ai/grok-4.7`. Any other model on the list works too: type its ID after `/model`, or set `model.id`. It has to be able to use tools; Zest says so when it can't, and before any request when the list doesn't have it. [OpenRouter's models page](https://openrouter.ai/models) shows them all with their prices.

Zest reads OpenRouter's model list to know a model's context window, longest answer, effort levels, whether it takes images, and its price. It reads the list once each time it runs, and only when a request or a check needs it: `zest --help` or a start with another provider never does. When the list can't be read, the run stops and says so; Zest doesn't guess.

## What it costs

OpenRouter says with each answer what it cost, web searches included, and Zest counts that. With an upstream key of your own stored at OpenRouter, Zest adds what the upstream company charges, which OpenRouter reports apart. An answer without a reported cost, such as one you stopped, counts at the list's price. For a model whose list entry has no price, such as `openrouter/auto`, Zest shows no cost for such an answer, sets `cost_unknown` in [JSON Lines](jsonl.md), and says that a spending limit can't stop it.

## Your data

Your code, the output of commands and the files the model reads go to OpenRouter and from there to the company that runs the model. OpenRouter doesn't store prompts unless you opt in, though it sorts an anonymous sample of them into categories. Each company has a policy of its own; [your privacy settings](https://openrouter.ai/settings/privacy) choose which are allowed. Read [OpenRouter's privacy policy](https://openrouter.ai/privacy) and [terms](https://openrouter.ai/terms). Zest sends nothing that names it as the app, so your requests don't show on a public page of OpenRouter's.

## How it differs from OpenAI

Zest speaks the same Responses format, so [the OpenAI page](openai.md#how-it-differs-from-anthropic) holds here too, except for this:

- **Caching:** each request carries a `session_id`, a hash that names the conversation and nothing else, so OpenRouter keeps it with one company, where its cached beginning is. Claude models get the cache marks that Anthropic needs, with its 5-minute cache.
- **Web access:** the search is OpenRouter's own, `openrouter:web_search`, and works with every model.
- **Reasoning** goes back only to the model that wrote it. After `/model`, the new model gets the earlier answers as text and tool calls.
- **Images:** 2,000 pixels on the longest side, 3.75 MiB an image, 20 images and 15 MiB a prompt. Grok models take no GIF, so a GIF goes to them as a PNG of its first frame. For a model that takes no images, a prompt with an image is refused before it is sent; an earlier prompt's image, or one a tool returned, is left out with a note in its place.
- **Compaction:** as with OpenAI: Zest asks the model for a summary with the same tools and `tool_choice: "none"`. Where a model costs more from a certain prompt length on, Zest counts its context only up to there, so compaction keeps a session below it.
- **Effort:** `/effort`, `--effort` and `provider.openrouter.effort` take `low`, `medium`, `high`, `xhigh` or `max`, as far as the list gives the model that level; another one is refused before the request. With OpenAI models a level chosen during a conversation leaves the prompt cache valid; with the others the cache starts over, and Zest says so once.
- **Errors:** Zest goes by the kind OpenRouter names (`error_type`). A budget that is only held by requests still running is waited out; no credit ends the run.

`zest config check` looks `model.id` up in OpenRouter's list. The welcome screen checks a key with `GET <base_url>/key`.
