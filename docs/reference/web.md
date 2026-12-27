# Web search and page reading

The model can search the web with every provider but Google Gemini and Ollama, and read a web page with Anthropic, OpenAI and Grok. Both are the provider's own tools: the provider runs them on its side while it writes the reply, so Zest neither makes the request nor sees the page itself, and there is no approval prompt before each one. They are on unless you turn them off.

## What the model gets

| Provider | Search | Page reading |
|---|---|---|
| Anthropic | `web_search` (`web_search_20250305`) | `web_fetch` (`web_fetch_20250910`) |
| OpenAI | the Responses API's `web_search` | part of `web_search`: the model can open a page and look for text in it |
| Google Gemini | none | none |
| Grok (xAI) | the Responses API's `web_search` | part of `web_search`: the model can browse pages |
| Ollama | none | none |
| OpenRouter | OpenRouter's `openrouter:web_search` | no tool of its own |
| Vercel AI Gateway | `web_search`, for models whose list entry has it with a price | no tool of its own |

With Google Gemini and Ollama, `web.enabled` has no effect, and the Web search row of `/settings` says so, such as `not with Google Gemini`; the setting you save there counts for the other providers.

Zest offers the basic versions of Anthropic's tools, not the later ones whose dynamic filtering runs code on Anthropic's side. Anthropic's fetch tool reads only a URL that already appeared in the conversation: in your messages or in an earlier search or fetch result. Zest also tells it not to take URLs from the results of Zest's own tools (`bash`, `read` and the others), so a command that prints a URL the model wrote, with data in it, can't make that URL readable. Anthropic refuses private addresses and URLs that look like they carry a credential.

Only the session's own conversation gets them, read-only mode included: not an [explore](explore.md) helper a [`/review`](review.md) reviewer or an [agent](agent.md), which keep their fixed tools. The summary request at a run limit and a compaction request send them too, with the same tools as every other request, so the provider's cached prefix still matches.

## Turning them off

```toml
[web]
enabled = false
```

`web.enabled = false` turns search and page reading off together. Set it with the Web search row of `/settings` or `zest config set web.enabled false`; it takes effect as [any saved setting](commands.md#when-a-saved-setting-applies) does, also in a session you open again. From then on requests leave the tools out, and a search that still waited for its result is left out too, so it doesn't run.

Set back to `true`, it gives the tools back to a session that started with them. One that started without them goes on without them, and Zest says so when it opens.

An organization admin can also turn either tool off in the Anthropic Console. A request then fails with a 400 that says so: set `web.enabled = false` to go on.

Some gateways and proxies in front of the API, set through `base_url` or `ANTHROPIC_BASE_URL` (`OPENAI_BASE_URL` with OpenAI), refuse requests that offer the provider's web tools. When an endpoint other than the provider's own answers 400 while web is on, the error ends with a line saying so, which doesn't claim the web tools are the cause:

```text
✗ error: invalid request (HTTP 400): Bad Request (the body isn't the API's error format): unsupported tool type
  this endpoint may not support the provider's web tools; zest config set web.enabled false turns them off
```

When the 400 comes after web access was switched in the middle of a conversation, the line is about that instead, also after `/compact`:

```text
  this endpoint may not support web access switched in the middle of a conversation; start a new session (/new), or, if web access is off, turn it back on with zest config set web.enabled true and open this session again
```

After a compaction that recorded the switch, turning web access back on changes nothing, since every request sends that record again; the line then names only `/new`:

```text
  this endpoint may not support web access switched in the middle of a conversation; start a new session (/new)
```

With `--print` and in an editor, which have no `/new`, both lines say `start a new session` without it.

## What you see

Each search and page read is one line, with its query or URL and, for a search, its cost, or the provider's error code when it failed:

```text
⊙ web search go 1.27 release notes · $0.01
⊙ web fetch https://go.dev/doc/go1.27 · failed: url_not_accessible
```

With OpenAI, Grok, OpenRouter and Vercel AI Gateway, a page read shows when the service reports that the model opened a page. OpenAI doesn't always say which one: the line then reads `web fetch (no address given)`, and a search it reports without its query `web search (no query given)`. Looking for text in a page that is already open has no line of its own.

When the model writes before and after a search in one answer, the session shows the two texts with the search between them, and `--print` and JSON Lines, which give the answer as one text, put a paragraph break there.

A resumed session's transcript, and the replay an editor asks for over ACP, show each search again before the answer it belongs to, also one that came between two of its texts: the answer is one text there, with the paragraph break. `--print` writes the same line to stderr, starting with `»`; an ACP editor gets a `tool_call_update` of kind `search` or `fetch` ([ACP](acp.md)); `--output jsonl` writes a [`web` record](jsonl.md#web); the session journal keeps them on the reply's `assistant_message` ([journal.md](journal.md#record-types)). The query and URL come from the model and web pages, so they are shown with escape sequences and look-alike characters made visible, as commands are.

The provider's result blocks, encrypted search results included, are kept in the journal and sent back unchanged with later requests, as the API requires. A long search turn can stop with Anthropic's `pause_turn`; Zest keeps that reply and sends the next request at once, so the model finishes the turn. That next request counts toward `agent.max_turns` and the spending limit.

## Cost

A search costs $10 per 1,000 ($0.01 each) with Anthropic and OpenAI. [Grok](grok.md) and [OpenRouter](openrouter.md) report what an answer cost, its searches included, and [Vercel](vercel.md) lists a price for each model. The result text also counts as input tokens, now and in every later request. A failed search costs nothing with Anthropic and OpenAI. OpenAI charges its fee for searches and doesn't say whether opening a page costs one, so Zest counts none. With [your ChatGPT plan](openai.md#your-chatgpt-plan) Zest counts no cost for a search. Anthropic charges nothing for a page read beyond its tokens: a 10 kB page is about 2,500 input tokens, a large PDF can be over 100,000. Zest adds each search's cost to the reply's cost, the run's cost and the session's, and so to `agent.max_run_cost_usd`; the limit is checked between requests, so the searches of one reply can take a run slightly past it.

## What leaves your machine

The search queries and URLs go to the provider, which runs the search or fetches the page; the site sees a request from the provider, not from you. See [Security](../security.md).
