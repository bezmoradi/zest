# Choosing a provider, and what it costs

Zest sends your prompts, the files the model reads and the output of its commands to a model provider. You choose which one, and it bills you, not Zest.

## Which one

- **You pay for ChatGPT already:** OpenAI, with a browser sign-in. It uses up your plan instead of costing money per request.
- **Nothing may leave your computer:** a program such as Ollama or LM Studio, added as [`Other server`](../reference/other-servers.md), with a model that runs on your computer. Such models are smaller than the big companies' ones, and need much memory.
- **You have a server of your own,** or want models of many companies with one key, as from OpenRouter: `Other server` too. It works with every service that speaks OpenAI's Responses or Chat Completions API.
- **Otherwise:** the company whose models you want, with its API key.

| Provider | How you connect | Who bills you | Web search | Page reading | Images |
|---|---|---|---|---|---|
| Anthropic, the default | API key | Anthropic, per use | yes | yes | yes |
| [OpenAI](../reference/openai.md) | API key, or [your ChatGPT plan](../reference/openai.md#your-chatgpt-plan) with a browser sign-in | OpenAI, per use or through the plan | yes | yes | yes |
| [Google Gemini](../reference/gemini.md) | API key, [one with billing](../reference/gemini.md#use-a-paid-key) | Google, per use | no | no | yes |
| [Grok (xAI)](../reference/grok.md) | API key | xAI, per use | yes | yes | yes |
| [A server you add](../reference/other-servers.md) | its address, and an API key if it needs one | whoever runs it | no | no | some models |

The first `zest` asks for the provider, and lists its models with a word on each. Later, `/settings` changes the provider from the next session and offers to start it, and `/model` changes the model from the next request. A session keeps its provider: to open an old one, set that provider again.

## Where your data goes

To the provider, and with some of them further:

- **Google's free tier** isn't private: people may read what you send. [Use a paid key](../reference/gemini.md#use-a-paid-key).
- **A server you add** gets everything the model reads. A server on your computer may still pass it on, as Ollama does with its cloud models, and a gateway to the models of many companies passes it on to the one that runs the model.
- **Web search** sends the model's search words and page addresses to the provider too. `zest config set web.enabled false` [turns it off](../reference/web.md#turning-them-off).

What a provider keeps, and for how long, depends on your account with it. Each provider's page above says what is known.

## What it costs

**Every request costs money,** except with a model on your own computer. With a ChatGPT plan it uses up the plan instead. The account the key belongs to pays for every token Zest sends and receives, at the model's price.

- **A run** is one prompt you send and all the work the model does for it: often many requests, one after each group of tool calls. Explore helpers and the builder count toward it. A `/review` and an `/agent` task are runs of their own.
- **A long conversation costs more,** since each request sends all of it again, though the part the provider has cached costs less. `/new` starts an empty one, and `/compact` shortens this one.
- **A web search** has [a price of its own](../reference/web.md#cost) with most providers.
- **`/status`** shows what the session has cost so far.

### Set a limit

There is no spending limit unless you set one:

```sh
zest config set agent.max_run_cost_usd 20
```

This stops each run once it has cost $20. It counts each run by itself, so a session of several prompts can cost more, and the last request can go slightly over it.

**It can't stop a run whose cost Zest doesn't know:** on your ChatGPT plan, or on a server that names no price. There, limit the replies instead: `zest config set agent.max_turns 50`. With a model whose price isn't available, the limit counts an estimate. [The limits of a run](../reference/config.md#the-limits-of-a-run) has the details.

The provider's own console shows the bill, and most let you set a limit there as well.
