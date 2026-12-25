# Ollama

[Ollama](https://ollama.com) runs models on your own computer. Nothing you type leaves it, there is no key, and no request costs money. In exchange the models are smaller than the big companies' ones, and need a computer with much memory.

Install Ollama 0.13.3 or later, get a model that can use tools with `ollama pull <model>`, and choose Ollama on the [welcome screen](commands.md#the-welcome-screen), which lists the installed models. Or set both in the config file, since Zest has no default model for Ollama:

```toml
schema_version = 1

[provider]
name = "ollama"

[model]
id = "qwen3-coder:30b"
```

The Provider row of `/settings` switches to it from the next `/new` and sets `model.id` to the first installed model, one on your computer if there is any, and says where it runs, unless it already names an installed one.

## Give it enough context

Ollama decides how much of a conversation a model can see at once. On a computer with little graphics memory it takes only 4,096 tokens, which Zest's own instructions fill already. Coding needs at least 64,000:

```sh
OLLAMA_CONTEXT_LENGTH=64000 ollama serve
```

In the Ollama app, the same setting is a slider. More context needs more memory, so take a smaller model when it doesn't fit.

Before a request, Zest asks Ollama how much context the model really runs with. Below 64,000 tokens it says so once and works on; when the context can't hold Zest's instructions with room to work, the run stops with the same advice. Compaction keeps a session within the context, and an answer takes at most a quarter of it.

## Models

`/model` and the welcome screen list what `ollama list` shows, without the models that can't use tools: first those on your computer, then those in Ollama's cloud. Zest lists them when a session starts, so a model you install later is found by typing `/model <name>`.

A model marked `Runs in Ollama's cloud: prompts leave this computer` is one of Ollama's cloud models. It needs an account (`ollama signin`), and your prompts, code and files go to Ollama's servers. Ollama says it doesn't store them or train on them ([Ollama's cloud](https://docs.ollama.com/cloud), [FAQ](https://docs.ollama.com/faq)).

## The address

Zest reaches Ollama at `http://localhost:11434/v1`. If `OLLAMA_HOST` is set, Zest uses it as Ollama's own programs do: `127.0.0.1:9999`, a host name alone or a whole URL, and `0.0.0.0` means this computer. `provider.ollama.base_url` takes the full address, `/v1` included. Without `https`, only an address on this computer works, so an Ollama on another one needs `https` or an SSH tunnel.

`[provider.ollama]` takes `base_url`, `effort` and `max_retries`. `api_key_env` and `key_source` are refused, since there is no key; `zest key status` says so too.

## What it costs

Nothing for a model on your computer: the status line and the lines that end an explore helper, a build or a review show no cost, and [JSON Lines](jsonl.md) has 0. What a cloud model uses of your Ollama account, Ollama doesn't tell Zest, so its answers have `cost_unknown`. Either way `agent.max_run_cost_usd` can't stop a run; Zest says so at the start when it is set. `agent.max_turns` works.

## How it differs from OpenAI

Zest speaks the same Responses format, so [the OpenAI page](openai.md#how-it-differs-from-anthropic) holds here too, except for this:

- **The system prompt** goes in `instructions`.
- **Loading:** when the model isn't in memory, Zest has Ollama load it first and waits up to 5 minutes. It also waits up to 5 minutes for the next piece of an answer, since Ollama sends nothing while it reads the prompt.
- **A cut answer:** Ollama reports an answer that hit the length limit as complete. Zest sees it from the number of tokens and treats it as cut.
- **Compaction:** Ollama ignores a request to use no tools, so the summary request leaves the tools out.
- **Effort:** `low`, `medium`, `high`, `xhigh` or `max` for a model that can think; for another one a level is refused.
- **No web search:** Ollama's search runs in its cloud, so Zest doesn't offer it ([Web search and page reading](web.md)).
- **Images:** only for a model that takes them, within the same limits as [OpenRouter](openrouter.md#how-it-differs-from-openai). A GIF goes as a PNG of its first frame.

## When something is wrong

| Zest says | What to do |
|---|---|
| `Ollama isn't running at …` | Open the Ollama app or run `ollama serve` |
| `Ollama has no model …` | `ollama pull <model>`, or choose another with `/model` |
| `it can't use tools, which Zest needs` | Choose another model |
| `too few for coding: set …` | [Give it enough context](#give-it-enough-context) |
| `too few for coding: this model takes at most …` | Choose another model |
| `model requires more system memory` | Take a smaller model or less context |
| `asks you to sign in` | `ollama signin`, or choose a model on this computer |
