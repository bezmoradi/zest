# The user config file

Zest reads one config file: `config.toml` in its config folder (`$ZEST_HOME/config.toml` when `ZEST_HOME` is set), or the file `--config <path>` names instead. It reads no config from the project: not `.zest/`, `zest.toml`, `.zest.toml`, a project `config.toml` or `.env`. No file means the built-in defaults; a `--config` file that doesn't exist is an error.

Settings come from these sources, later ones winning:

1. the built-in defaults;
2. the config file;
3. the process variables `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL`, `GOOGLE_GEMINI_BASE_URL`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `ZEST_HOME` and `ZEST_RELEASES_URL` (the source of the release check and `zest update`, see [release.md](release.md));
4. command-line flags, such as `--model`.

The `OTEL_*` variables aren't in this order: `telemetry.endpoint` and `telemetry.headers` win over them, and `telemetry.enabled = false` over all of them ([telemetry.md](telemetry.md#turning-it-on)). Every variable Zest reads, with those that aren't settings, such as `NO_COLOR` and `ZEST_SYMBOL_WIDTH`, is in [commands.md](commands.md#environment-variables).

`ANTHROPIC_BASE_URL` overrides only `provider.anthropic.base_url`, `OPENAI_BASE_URL` only `provider.openai.base_url`, and `GOOGLE_GEMINI_BASE_URL` only `provider.gemini.base_url`. `--autopilot` is never read from the environment; in the config, `agent.autopilot = true` turns autopilot on.

## Every key

A config file holds only the keys you want to change; the table below gives every key with its default:

```toml
schema_version = 1

[model]
id = "claude-opus-5-6"

[permissions]
allow = [{ prefix = ["ls"] }]
deny = [{ prefix = ["git", "push"] }]
```

These have pages of their own, which list their keys: `[[tools]]`, the [command tools](command-tools.md); `[[hooks]]`, the [hooks](hooks.md); `[[extensions]]`, the [extensions](extensions.md#the-config-entry); and `[mcp.servers.<name>]`, the [MCP servers](mcp.md#setting-up-a-server).
When a change applies: [saved on one of Zest's screens](commands.md#when-a-saved-setting-applies), or changed elsewhere, [after `/reload` or `/new`](themes.md#reload).

| Key | Default | Accepted values |
|---|---|---|
| `schema_version` | none: required | `1` |
| `model.id` | `"claude-opus-5-6"` | 1 to 256 bytes, no spaces or control characters. `--model` overrides it ([The model](#the-model)). |
| `model.max_output_tokens` | `64000` | A whole number from 1 to 128000, the most the Anthropic API takes for any current model. A model that writes less rejects a larger value; with Google Gemini, Zest itself refuses one above 65536. |
| `explore.model` | unset | The model the [explore](explore.md) helpers use; unset, they use the session's model. It is a model of the session's provider, such as `claude-haiku-5-5` for Anthropic ([The model of the explore helpers](#the-model-of-the-explore-helpers)). |
| `builder.model` | unset | The model of the [builder](builder.md), which makes the changes in builder mode; unset, it uses the session's model. It is a model of the session's provider, by the same rules as `explore.model` ([The model of the builder](#the-model-of-the-builder)). |
| `provider.name` | `"anthropic"` | The name of a provider built into Zest: `anthropic`, `gemini` ([Google Gemini](gemini.md)), `grok` ([Grok](grok.md)) or `openai` ([OpenAI](openai.md)). With no `model.id`, the model is `gemini-helium` with `gemini`, `grok-4.7` with `grok` and `gpt-6.2-sol` with `openai`. Or the name of [a server of your own](other-servers.md), whose table names its model. |
| `provider.anthropic.api_key_env` | `"ANTHROPIC_API_KEY"` | The environment variable the `env` key source reads: letters, digits and underscores, not starting with a digit, at most 128 bytes. See [The API key](keys.md). |
| `provider.anthropic.key_source` | unset: the key file `api-key` if it exists, else the variable | `"file"`, `"env"` or `"keychain"` (the system keychain, see [keys.md](keys.md#the-system-keychain)); when set, Zest uses only that source. |
| `provider.anthropic.base_url` | unset: `https://api.anthropic.com` | An `https` URL with a host and no user name, password, query or fragment; `http` only for `127.0.0.1`, `::1` and `localhost`. `ANTHROPIC_BASE_URL` overrides it, and must follow the same rules: Zest stops at startup when either breaks them, and the message never repeats the URL. A base URL other than the default is shown at startup (on stderr with `--print`) and in `zest config show`. |
| `provider.anthropic.effort` | unset: the model's own default | The effort level, `output_config.effort` in the request: `low`, `medium`, `high`, `xhigh` or `max`; the API rejects a level the model doesn't support. `--effort` overrides it for one invocation; `/effort` and `/settings` change it from your next message and write it here. A conversation keeps the level it started with at the top of its requests, and [a later one follows in its messages](contracts.md#provider-errors), so the prompt cache stays valid. |
| `provider.openai.api_key_env` | `"OPENAI_API_KEY"` | As `provider.anthropic.api_key_env`, for OpenAI. |
| `provider.openai.key_source` | unset: OpenAI's key file `openai-api-key` if it exists, else the variable | `"file"`, `"env"`, `"keychain"` or `"chatgpt"`, [your ChatGPT plan](openai.md#your-chatgpt-plan) instead of a key. |
| `provider.openai.base_url` | unset: `https://api.openai.com/v1` | The address before `/responses`, with the same rules as `provider.anthropic.base_url`: `https`, or `http` only to this machine. `OPENAI_BASE_URL` wins over it, under the same rules. |
| `provider.openai.effort` | unset: the model's own default | The effort level, `reasoning.effort` in the request: `low`, `medium`, `high`, `xhigh` or `max`. |
| `provider.gemini.api_key_env` | `"GEMINI_API_KEY"` | As `provider.anthropic.api_key_env`, for Google Gemini. |
| `provider.gemini.key_source` | unset: Gemini's key file `gemini-api-key` if it exists, else the variable | `"file"`, `"env"` or `"keychain"`. |
| `provider.gemini.base_url` | unset: `https://generativelanguage.googleapis.com` | The address before `/v1/interactions`, with the same rules as `provider.anthropic.base_url`. `GOOGLE_GEMINI_BASE_URL` wins over it, under the same rules. |
| `provider.gemini.effort` | unset: the model's own default | The effort level, `generation_config.thinking_level` in the request: `minimal`, `low`, `medium`, `high` or `xhigh`, as far as the model has it ([the levels of each model](gemini.md#models-and-prices)). |
| `provider.grok.…` | [Grok](grok.md) | The same keys as `provider.openai`, with the defaults on Grok's page, but without the effort `max` and the key source `"chatgpt"`. No variable overrides its `base_url`. |
| `provider.<name>.base_url` of a server of your own | none: required | The address of a server that speaks OpenAI's Responses or Chat Completions API, up to `/v1`: `https`, or `http` only to this computer. `<name>` is a name you choose: 1 to 32 lowercase letters, digits and hyphens, starting with a letter, and neither `name` nor a provider built into Zest. A stored key belongs to the name and this address, so another host or port has no key until you enter it again ([The API key](keys.md#a-server-of-your-own)). |
| `provider.<name>.model` of a server of your own | none: required | The model Zest uses there while `model.id` isn't set. |
| `provider.<name>.api_key_env`, `key_source`, `effort` of a server of your own | unset | As with `provider.openai`, but no variable is read until `api_key_env` names one, and without a key the requests carry none. |
| `provider.<name>.api` | unset: each model has its own | `"responses"` for OpenAI's Responses API or `"chat"` for Chat Completions: the format of all the server's models. It wins over a model's own. |
| `provider.<name>.models."<model>".api` | unset | `"responses"` or `"chat"`: the format of this model, which the [test message](other-servers.md#add-a-server) finds. Zest needs it from here or from `provider.<name>.api`. |
| `provider.<name>.models."<model>".context_window` | unset | The tokens the model can see at once, from 1 to 1000000000. It wins over the size in the server's model list; a size the running server reports wins over it. `zest config set` doesn't take the keys of one model, since a model's name can hold dots: edit the file. |
| `provider.<name>.silence_timeout_seconds` | `90`; `600` with Grok, `300` with a server of your own on this computer | How long Zest waits while the provider sends nothing, before the answer or in the middle of it: a whole number from 10 to 3000. After that the request counts as a broken connection: `--print` sends it once more, unless `max_retries` is `0`, and in a session `/retry` does. The [builder](builder.md), an explore helper, a reviewer and an agent send it once more by themselves everywhere. A server on your own computer may load a model meanwhile. Raise it for a slow one, or a gateway that holds answers back. One request with its retries ends after 60 minutes at the latest. |
| `provider.<name>.max_retries` | `2` | How many times a request is sent again after a connection that fails, or a 408, 409, 429 or server error, before the answer starts ([Provider errors](contracts.md#provider-errors)): a whole number from 0 to 100. `0` sends each request once, also after its answer broke off. |
| `provider.<name>.max_retry_wait_seconds` | `60` | The longest wait a provider may ask for, such as with `retry-after`, before Zest sends the request again: a whole number from 0 to 3000. When it asks for more, the run ends and says how long it asked for. `0` ends the run whenever it asks for a wait; Zest's own short waits of up to 8 seconds stay. While Zest waits, the working line counts down, such as `rate limited, trying again in 4m 10s`, and Ctrl+C stops it. One request with its retries and waits ends after 60 minutes at the latest. |
| `agent.max_turns` | `0`: off | Model replies per run: a whole number from 0 to 10000. `0` turns the limit off, and `zest config show` says so. See [The limits of a run](#the-limits-of-a-run). |
| `agent.max_tool_calls` | `0`: off | Tool calls per run, denied and refused ones included: a whole number from 0 to 10000. `0` turns the limit off. |
| `agent.builder` | `false` | `true` turns on [builder mode](builder.md): the main conversation plans and reviews, and one builder makes every change and runs every check. `/settings` shows it as the Builder row. |
| `agent.autopilot` | `false` | `true` starts every session, a resumed one too, with [autopilot](commands.md#autopilot) on, as `--autopilot` does; `--autopilot=false` overrides it for one start ([Starting in a mode](#starting-in-a-mode)). |
| `agent.read_only` | `false` | `true` starts every session, a resumed one too, in [read-only mode](commands.md#read-only-mode), as `--read-only` does; `--read-only=false` overrides it for one start ([Starting in a mode](#starting-in-a-mode)). |
| `agent.max_run_cost_usd` | `0`: off | The spending limit per run, in US dollars: a number from 0 to 10000, kept to the micro-dollar, so a value above 0 must be at least 0.000001 (a smaller one is refused, since it would round to no limit). `0` turns the limit off, and `zest config show` says so. See [The limits of a run](#the-limits-of-a-run). |
| `shell.executable` | `"bash"` | The shell, as a name looked up on `PATH` or a path: 1 to 4096 bytes with no control characters. It must be bash and lie outside the project ([The shell](#the-shell)). |
| `shell.runner` | `"local"` | `"local"` runs commands on this machine after approval; `"container"` runs each one in a container without asking, as `--isolate` does (see [Container isolation](isolation.md)). `--isolate` overrides only this key. |
| `shell.timeout_seconds` | `120` | A whole number of seconds from 1 to 86400. |
| `shell.watch_notice_seconds` | `120` | How long a [watched background shell](background-shells.md) prints nothing before Zest tells the model so: a whole number of seconds from 10 to 86400. The `shell_watch` tool's description states it. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `shell.watch_repeat_seconds` | `600` | How long after that notice, and after each further one, Zest tells the model again while the shell still prints nothing: a whole number of seconds from 10 to 86400. The `shell_watch` tool's description states it. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `shell.max_output_bytes` | `65536` | The model-facing output cap: a whole number from 1024 to 1048576 ([Where output is cut](#where-output-is-cut)). |
| `context.compaction` | `"auto"` | `"auto"` compacts the conversation by itself at `compact_at_tokens` ([Compaction](#compaction)); `"off"` doesn't. `/compact` works either way. |
| `context.compact_at_tokens` | `300000` | The input size, in tokens, at which the conversation is compacted, or less where the model's context is smaller or [nobody tells its size](other-servers.md#context-size): a whole number from 50000 to 100000000. |
| `sessions.retention_days` | unset: sessions are kept until you delete them | A whole number of days from 1 to 100000. At startup Zest deletes every session whose last run is older than that, except the session it opened, one in use and one it can't read. |
| `read.max_lines` | `2000` | The most lines one call of the [read tool](read.md) returns, before its 64 KiB cap: a whole number from 1 to 8192, since a numbered line takes at least 8 bytes and more never fit. The tool's description and its footer state it. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `read.max_line_chars` | `2000` | Where the read tool cuts a long line, which then ends in `…`: a whole number of characters from 1 to 65536. The tool's description and its footer state it. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `instructions.max_bytes` | `32768` | How many bytes of [instruction files](files.md#instruction-files) Zest sends in total: a whole number from 1024 to 262144 (256 KiB). A file that would go past it is skipped with a notice. The files go with every request, so a higher limit costs more and leaves less room for the work: 256 KiB is about 65,000 tokens. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `undo.enabled` | `true` | `false` takes and stores no [undo snapshots](commands.md#when-zest-takes-no-snapshots) of the project's files, so nothing waits for one, and `/undo` and `/fork <n> undo` can't bring files back, also not those autopilot deletes without asking, which Zest warns about when autopilot is on. It applies as [every setting of its kind](commands.md#when-a-saved-setting-applies). |
| `isolate.image` | `docker.io/library/buildpack-deps:trixie`, [pinned by digest](isolation.md#the-image) | A container image reference, such as `debian:bookworm-slim` or `registry.example.com/team/dev@sha256:<digest>`, at most 512 bytes. |
| `permissions.allow` | `[]` | The allowlist; see below. |
| `permissions.deny` | `[]` | Commands that never run, whatever else allows them; see [the deny list](#the-deny-list). |
| `permissions.ask` | `[]` | Commands that still ask under autopilot; see [the ask list](#the-ask-list). |
| `permissions.autopilot_asks` | the six that are on at first | The kinds of question autopilot asks, such as `["publish", "cloud"]`; see [What autopilot asks about](#what-autopilot-asks-about). |
| `permissions.allow_mcp_tools` | `[]` | MCP tools that run without asking while their server offers them unchanged, each a table `{ tool = "<server>__<tool>", fingerprint = "<64 hex digits>" }`: `tool` as the model sees it, at most 64 letters, digits, `_` and `-`, named once; `fingerprint` the tool's SHA-256 that `zest mcp list` shows; for a server that an editor names, it also covers the server's program and arguments, or its address. A bare tool name is refused. `A` at an MCP approval prompt adds one, or saves a changed tool's new fingerprint. See [MCP servers](mcp.md#fingerprints). |
| `permissions.allow_extension_tools` | `[]` | Extension tools that run without asking while their extension's module is unchanged, each a table `{ tool = "x_<extension>__<tool>", sha256 = "<64 hex digits>" }`: `tool` as the model sees it, named once; `sha256` the module's SHA-256, as the extension's `[[extensions]]` entry holds it. `A` at an extension tool's approval prompt adds one, or saves a changed module's new SHA-256. It never skips the question for a tool whose extension holds a `files` grant reaching outside the project. See [extensions](extensions.md). |
| `mcp.servers.<name>` | none | An MCP server Zest starts (`command`, `args`, `cwd`: the folder it starts in, your home folder when unset) or reaches (`url`, `client_id`, `issuer`, and `headers`, which name the environment variables that hold its keys, never one with a provider's API key), with `tools` (the server's tools the model is offered; unset offers them all, and an empty list is refused) or `exclude_tools` (the ones to leave out), `start_timeout_seconds` (default 30) and `call_timeout_seconds` (default 120). `zest config show` shows each server's `headers`, `tools` and `exclude_tools`, never a key. See [MCP servers](mcp.md#setting-up-a-server). |
| `extensions` | none | WebAssembly extensions, each an `[[extensions]]` table with `name`, `module`, `sha256`, `grants`, `enabled` and the kinds it is used for. `zest extension` writes them, `zest config show` lists their names, and `zest config set`, `add` and `remove` refuse the key. See [Extensions](extensions.md#the-config-entry). |
| `updates.check` | `true` | `false` turns the release check off (see [The release check](release.md)); `zest update` still works. |
| `web.enabled` | `true` | `false` turns off the model's [web search and page reading](web.md), both together. |
| `ui.theme` | `"default"` | The theme's name: 1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit; `default`, `calm` and `high-contrast` are built in. [Themes](themes.md) describes them, the theme files, which set colors, marks, the look of answers, lists and reports and what stands where, `/theme` and `/reload`. |
| `tools` | none | [Command tools](command-tools.md): each `[[tools]]` entry has `name`, `description`, `command` and `inputs`. |
| `hooks` | none | [Hooks](hooks.md): each `[[hooks]]` entry has `event`, `command` and `timeout_seconds`, and may have `tools` and `parallel`. |
| `ui.notify` | `"auto"` | How the session tells you it waits for an approval or has finished a run ([Desktop notifications](#desktop-notifications)): `"auto"` asks the terminal for a desktop notification when Zest recognizes the terminal, and rings the bell otherwise; `"bell"` always rings the bell; `"off"` does neither. |
| `ui.verbosity` | `"minimal"` | How much of each tool call the session shows: `"minimal"`, `"normal"` or `"verbose"` (see [`/verbosity`](commands.md#settings)). |
| `ui.context_usage` | `"auto"` | When the row below the input shows how full the context is, up to where Zest compacts it (`context.compact_at_tokens`) or to the end of the model's window, whichever comes first: `"auto"` from 50%, in the warning color from 80%; `"always"` from the first answer, in the warning color from 80%; `"off"` never, the warning included. `/context` and `/status` show the use of the whole window either way. `/reload` applies it at once. |
| `ui.items` | none | [Items of your own beside the input](#items-of-your-own-beside-the-input): each `[[ui.items]]` entry has `name` and `command`. |
| `ui.modes_place` | `"center"` | Where `read-only` and `autopilot on` stand on the line above the input: `"left"`, `"center"` or `"right"`, both together. A [theme](themes.md#lines) can't move or hide them. `/reload` applies it at once. |
| `ui.suggestions` | `true` | `false` stops the input suggesting `continue` after a run you stopped or that stopped at a limit, so Tab on an empty input does nothing ([Tab](commands.md#in-the-session)). `/reload` applies it at once. |
| `ui.highlight_code` | `true` | `false` draws code blocks in the model's answers in the theme's code color only, without keyword, string, number and comment colors. `/reload` applies it at once. |
| `ui.paste_chip_lines` | `3` | A paste of more lines than this shows in the input as one chip, such as `[pasted text, 12 lines]`: a whole number from 1 to 1000. A paste that doesn't fit in the input, which holds 10,000 lines, is a chip whatever this says. `/reload` applies it at once. |
| `ui.paste_chip_chars` | `800` | A paste of more characters than this shows as one chip too: a whole number from 1 to 1000000. `/reload` applies it at once. |
| `ui.prompt_history` | `1000` | How many earlier prompts Up and Down recall, newest first, from this folder's saved sessions and this one: a whole number from 0 to 100000. `0` turns the history off: Up recalls nothing, and Zest doesn't read the saved sessions for it. The prompts come from the session journals, which Zest keeps whatever this says, so a lower value deletes nothing and a higher one recalls older prompts again. |
| `ui.resumed_messages` | `6` | How many of a resumed session's last messages it shows again, each cut to `ui.resumed_lines`, under a line counting the earlier ones: a whole number from 0 to 1000. `0` shows none of them, only the count. `/reload` applies it from the next session you resume. |
| `ui.resumed_lines` | `3` | How many lines of each of those messages a resumed session shows; a longer one then ends with a line `…`: a whole number from 0 to 1000. `0` shows them whole. Lines count as the window breaks them. `/reload` applies it from the next session you resume. |
| `ui.most_used` | `3` | How many of [your most used commands](commands.md#the-list-of-commands) the `/` list shows above the others: a whole number from 0 to 10. `0` shows none and stops counting: Zest neither reads nor writes `command-uses.json`, which stays as it is until you delete it. `/reload` applies it at once. |
| `ui.commands_key` | unset: no shortcut | The shortcut that opens [the list of commands](commands.md#a-shortcut-for-the-list), in lowercase and with `+`, such as `"ctrl+p"`, `"alt+p"`, `"super+k"` or `"f6"`; `super` is Command on a Mac. In `/settings` you set it by pressing it, which also shows that your terminal sends it. Zest refuses a plain letter, a key it uses itself and one that many terminals send as another key. `/reload` applies it at once. |
| `ui.keys` | Zest's own keys | A table with the keys of ten actions, such as `open_output = "ctrl+y"`: see [Your own keys](#your-own-keys). `/reload` applies it at once. |
| `telemetry.enabled` | `true` | `false` sends no [telemetry](telemetry.md), whatever `telemetry.endpoint` and the `OTEL_*` variables say, and Zest doesn't check those variables at the start. On its own `true` sends nothing: that takes an endpoint. |
| `telemetry.endpoint` | unset: off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set | The base URL of an OpenTelemetry collector that takes OTLP over HTTP, such as `"https://collector.example.com:4318"`; Zest sends to `/v1/traces` and `/v1/metrics` under it. An `http` or `https` URL of at most 2048 bytes with a host and no user name, password, query or fragment. It wins over the `OTEL_EXPORTER_OTLP_*ENDPOINT` variables. See [Telemetry](telemetry.md). |
| `telemetry.headers` | unset: `OTEL_EXPORTER_OTLP_HEADERS` | A table of HTTP headers sent with every export, such as an API key for the collector: at most 64, each name an HTTP token and each value 1 to 8192 bytes with no control characters. They are secrets: `zest config show` lists only their names, and `zest config set` refuses the table. When set, they replace `OTEL_EXPORTER_OTLP_HEADERS`. |
| `telemetry.include_content` | `false` | `true` adds prompts, replies, the system prompt, tool arguments and tool output to the spans, as the GenAI conventions' opt-in attributes. |
| `ui.settings_scope` | `"ask"` | What a changed model, effort level, spending limit, theme, notification setting, verbosity, builder mode, or autopilot or read-only mode chosen in `/settings` is for ([Session-only or saved](commands.md#session-only-or-saved)): `"ask"` asks each time, with saving preselected, or `this session only` for autopilot and read-only mode; `"session"` keeps it for this session only and leaves this file untouched; `"default"` saves it here for new sessions without asking. `/reload` applies a change at once. |

`[provider]` holds `name` and one `[provider.<name>]` table per provider. A table for a provider this Zest doesn't have is an error. The `zest config show` lines under `provider.<name>.` show what the selected provider settled on.

### The model

- A resumed session continues with the model it last used: `model.id` doesn't change it, while `--model` and `/model` switch it.
- Claude 4.5 and earlier models, such as `claude-haiku-4-5`, have no adaptive thinking, which Zest always asks for. A prompt to one ends with an error before anything is sent, unless `base_url` or `ANTHROPIC_BASE_URL` names another endpoint, which may translate it.
- `--model`, `model.id`, `/model`, `/explore-model` and `/builder-model` take any model of the provider, also one newer than your version of Zest ([a model Zest doesn't know](#a-model-zest-doesnt-know)). The default model changes only with a new version.
- Claude Opus 5.6 and Fable 5.2 need 30-day data retention unless your organization is eligible to use them without it. Zest names the setting when the API refuses for that reason.

### A model Zest doesn't know

For a model that isn't in its tables, Zest first uses what the provider's list says, and otherwise a rough number:

- **Price:** Grok's list names it. Otherwise Zest counts the price of the provider's middle model, such as Claude Opus 5.6 for Anthropic, and says once in a run that the cost is an estimate, and so is the spending limit when you set one.
- **On a server of your own,** neither is guessed: a price nobody names leaves the cost unknown, and Zest asks you for the context size ([Other servers](other-servers.md#context-size)).
- **Context window:** Anthropic, Google and Grok name it. Otherwise Zest takes 200,000 tokens. With Anthropic and Google Gemini it compacts at three quarters of such a window at the latest, so an answer still fits.
- **Longest answer:** when the list names one shorter than `model.max_output_tokens`, Zest asks for that.
- **Effort levels:** those the list names, else every level; the provider refuses one the model doesn't have.
- **The rest of a request** is what the provider's newest models take. When the provider refuses one of the parts Zest can do without, such as compaction or an effort level in the middle of a conversation, Zest sends the request again without it.

The terminal UI reads the list when you open `/model`, and once at the start when the session or a helper uses a model Zest doesn't know. With Anthropic, Google Gemini and OpenAI, `--print` and `zest acp` never wait for a list, so there the rough numbers hold.

### The model of the explore helpers

Zest refuses to start with an `explore.model` of another provider: `explore.model "gpt-6.2-sol" isn't a model of the anthropic provider; it is a model of OpenAI`. It knows the models of its own tables and, while you use Anthropic, Google Gemini or OpenAI with an API key, those whose names start as another provider's do: `claude-`, `gemini-`, `gpt-` and a number, or `grok-`. With Anthropic it also refuses a model without adaptive thinking, and says so. Any other name is taken; `/explore-model` looks it up in the provider's list first, `zest config check` warns when the list doesn't have it, and otherwise a wrong one fails when a helper first uses it. `zest config set`, `zest config unset`, `/settings`, `zest config check` and `/reload` refuse it too, also when what changes is the provider: then unset `explore.model` first, unless the file already kept Zest from loading it. A change of any other key is written also while the file holds such a model.

A change of `explore.model` in `/settings` applies from the next request, and one made elsewhere after `/reload` or `/new`. It applies to explore only: [`/review`](review.md)'s reviewer and adjudicators always use the session's model. `/status` shows it.

### The model of the builder

With `builder.model` set, every request of the [builder](builder.md) goes to that model, and its cost, context window, effort levels and output limit are that model's. The main conversation, which plans and reviews, keeps the session's model. A smaller model for the main conversation and a stronger one for the builder works as well as the reverse.

The rules, the refusals and the moment a change applies are those of [`explore.model`](#the-model-of-the-explore-helpers). A change in `/settings` also reaches a builder that already worked in the session: its next task goes to the new model with its conversation, whose prompt cache starts over. `/status` shows it under Builder while it is set.

### Starting in a mode

`agent.autopilot` and `agent.read_only` count in the terminal UI, with `--print` and under `zest acp`.

- What autopilot still asks and the deny list stay as they are with `agent.autopilot = true`. When the session root is your home folder or holds it and [`delete-outside`](#what-autopilot-asks-about) is on, the session starts with autopilot off and a notice says why, instead of the refusal `--autopilot` gets.
- Shift+Tab, `/autopilot` and `/read-only` switch the mode for the session only. The Autopilot and Read-only rows of `/settings` can also save the key ([Session-only or saved](commands.md#session-only-or-saved)), and so can `zest config set`.
- A value saved in `/settings` holds at once and for every session opened after it; one changed elsewhere applies after `/reload` or `/new`.

### The limits of a run

`agent.max_turns`, `agent.max_tool_calls` and `agent.max_run_cost_usd` are off unless you set them, so a run with none set, such as `zest --print` in a script, goes on until the model finishes or you stop it.

- **What counts together:** every message you send, and `/retry`, starts a new count of replies, tool calls and cost. The turns a [watched background shell](background-shells.md) starts afterwards count toward the same one, so the three limits bound everything one message sets off, and the whole of a `zest --print` call.
- **A watched shell at the limit:** once such a count is at a limit (for `max_tool_calls`, once a call wasn't run because of it), no watched shell starts another turn. The session says so, the shells keep running, and your next message brings the model their news, as does [raising that limit](background-shells.md#how-the-model-uses-them).
- **Helpers:** an [explore](explore.md) helper follows the same three limits, counting its own replies and tool calls, and its cost counts toward the run's. The [builder](builder.md)'s replies, tool calls and cost count toward the run's own.
- **The summary at the end:** when a run stops at one of these limits, Zest sends the model one more request, with no tool allowed, for a short summary of what is done and what to do next. That request is one more reply and is sent even past the spending limit, so a run can cost slightly more than it; its cost is counted and shown.

### The shell

Zest runs every command with `shell.executable`, so it must be bash. `zest config set`, `zest config check` and `/settings` refuse a program that isn't there or isn't bash, and Zest doesn't start with one. A shell inside the session root, or for `zest config` the folder it runs in, is refused in all four places without being run.

`/reload` refuses one that isn't there or lies inside the session root and changes nothing, and `/new` then opens with the shell in use and a warning. Reading the setting doesn't run the program, so `/new` finds one that isn't bash as it opens the session, and falls back in the same way.

### Where output is cut

- For `bash` and [command tools](command-tools.md), stdout and stderr are each cut on their own once one passes half of `shell.max_output_bytes`, 32 KiB by default, keeping its first and last quarter, 16 KiB each. A read of a [background shell](background-shells.md) gives at most the last half.
- An [MCP](mcp.md) result is cut once it passes the whole cap, keeping its first and last half.

Zest saves the whole output, up to 32 MiB, to a file in the session's output folder that the result names ([Saved full output](read.md#saved-full-output)).

## Strict loading

Zest decodes the whole file before it does anything else and refuses it, with exit code 2 and one line on stderr, `zest: config <path>: <problem>`, before any request, when:

- the TOML is malformed, or a key appears twice;
- a key or table isn't one listed above, at any level, also one that a newer release removed. Keys are case-sensitive: `[Agent]` or `Max_Turns` is refused with a hint naming the right key;
- a value has the wrong type (`max_turns = "5"`, `max_tool_calls = 2.5`, `check = "no"`) or is out of its range;
- `schema_version` is missing, also from a file that is empty or holds only comments, or isn't the whole number `1` (`1.0` is refused).

## `zest config`

```text
zest config show    print the effective config: every key with its value after defaults, file, environment
zest config path    print the config file and the folders Zest uses
zest config check   check the config file, risky allowlist entries and the model ID
zest config get <key>           print the effective value of one key
zest config set <key> <value>   set one key, keeping every other byte of the file
zest config unset <key>         remove one key from the file, so its default applies
zest config add <list-key> <entry>              add one entry to a list key
zest config remove <list-key> <entry|name|number>  remove one entry from a list key
```

All eight take `--config <path>` like every other command, and `zest config` alone prints its help. The welcome screen writes `model.id` the same way ([Commands](commands.md#the-welcome-screen)), and [`/settings`](commands.md#settings) in the session sets or removes every key `zest config set` takes, except your own keys (`ui.keys`); choosing another `provider.name` there also removes `model.id` ([OpenAI](openai.md)).

- `zest config show` prints one `key = value` line per key (for `tools`, the command tools' names; for `hooks`, each hook's event, command and timeout, and its `tools` and `parallel` when set), with a note in parentheses where a value is unset, turned off or comes from somewhere other than the default, such as `(from ANTHROPIC_BASE_URL, not the default)`. Its last line says which key source is in use; it never prints the key, and with a server of your own that has no key it says so. A config file that doesn't load stops it with exit code 2, like any run.
- `zest config get <key>` prints the effective value of one key that `zest config set` takes, after defaults, the file and the environment, exactly as `zest config show` prints it after `key =`: `"claude-opus-5-6"`, `0 (off: no limit on model replies per run)`, or `(unset: the session's model)`. A `provider.<name>.*` key prints that provider's value also when another provider is in use. An unknown key, `schema_version`, a list or a table is refused with exit code 2, the same keys `zest config set` refuses; for a list or table it points at `zest config show`. A config file that doesn't load stops it with exit code 2.
- `zest config path` prints the config file, the config folder, the key file of each provider that needs a key, the themes folder, the state folder, the sessions folder and the logs folder, one per line as `label: path`, with the paths lined up in one column and written out in full. It works even when the config file is missing or invalid.
- `zest config check` exits 0 and says the file is valid (or that there is none). [What it checks](#what-zest-config-check-checks) is below.

### What `zest config check` checks

An invalid file exits 2. So does:

- a `ui.theme` that starting Zest couldn't load;
- a `shell.executable` that isn't there or isn't bash, or that lies in the folder you run it in;
- an `explore.model`, a `builder.model`, an effort level or, with Google Gemini, a `model.max_output_tokens` that the provider or its model doesn't have, as [`zest config set`](#changing-the-file-with-zest-config-set) refuses it;
- an extension a session start would refuse, such as a changed module, or one that couldn't start, such as one whose `describe` exits non-zero. Stderr names the extension and the problem, as `zest: extension go-tools can't start: it didn't answer describe: …`. Checks that depend on the folder a session starts in, such as a `{project}` grant, are left to the session.

A valid file exits 0, with a `warning:` line for each of these:

- **Others can read the file.** Users other than you can read or change it, since MCP server arguments and hooks can hold tokens.
- **An allowlist entry that is a risk.** Its first word runs code the project or its settings control:
  - `git`; `find` and `rg`; and `docker`;
  - commands that run their arguments (`xargs`, `env`, `command`, `exec`, `eval`, `nice`, `nohup`, `time`, `timeout`, `sudo`, `sh`, `bash`, `zsh`);
  - build tools, test runners, package managers and interpreters (`make`, `gmake`, `just`, `task`, `go`, `cargo`, `npm`, `npx`, `pnpm`, `yarn`, `bun`, `deno`, `node`, `python`, `python3`, `pip`, `pip3`, `uv`, `poetry`, `pytest`, `tox`, `ruby`, `bundle`, `rake`, `perl`, `php`, `composer`, `gradle`, `gradlew`, `mvn`, `mvnw`, `dotnet`, `swift`);
  - any other prefix entry that names only one of the programs `P` [never leaves alone](#programs-p-never-leaves-alone), such as `{ prefix = ["rm"] }`;
  - a prefix entry that lets any command run behind a program that runs another, such as `{ prefix = ["stdbuf"] }`, or that covers a command that always asks.

  The list is incomplete; any allowlisted command is a risk you take on.
- **A risky `PATH`,** when the allowlist has entries. Each `PATH` entry that is empty, relative, or inside the folder you run it in or the git repository that holds that folder, since a program there can stand in for an allowlisted command ([the traps below](#the-allowlist-is-a-convenience-not-a-security-boundary)). When it can't tell which entries are inside them, such as when the folder has been removed, it says so with the reason.
- **An MCP server that can't start as written:** a `command` that holds a space and whose first word is no path, since Zest runs it as one program name, and an argument that starts with `~` or `$` or, without `cwd`, is `.` or `..` or starts with `./` or `../`.
- **A hook that can't run,** such as one whose program isn't on `PATH`, or that names one of Zest's tools with the wrong capital letters.
- **An extension's warnings.** It loads each [extension](extensions.md) that is on as starting a session does, and prints each warning a session start would give, such as a grant the module doesn't declare, which opens nothing.
- **An unknown model.** It asks the provider for its model list (`GET /v1/models`: for `anthropic` every page, with the key in `x-api-key`; for `openai` the one list it sends, with the key in the `Authorization` header, or the plan's list with the ChatGPT sign-in; for `gemini` every page of `GET /v1beta/models`, with the key in `x-goog-api-key`; for `grok` and [a server of your own](other-servers.md) as for `openai`) and warns `model.id "<id>" isn't in the provider's model list`. When no key is available, or the request fails (an error status, an answer that isn't a model list, no answer within 10 seconds, no network), it warns `model.id "<id>" wasn't checked against the provider's model list: <why>` instead. It checks an `explore.model` or a `builder.model` that Zest doesn't know in the same way. Unless the provider lists the model, it also warns about [a model of another provider](#a-model-of-another-provider).

Beside `zest config check`, Zest asks for the list in these cases:

- in the terminal UI, when you open the list of `/model`, Explore model or Builder model, type a model Zest doesn't know, or start with one;
- on the welcome screen, for the model step;
- with a server of your own and a ChatGPT plan, when the terminal UI or `zest acp` starts, for the models you can choose from;
- with Grok and a server of your own, before the first request, for the model's context, limits and price.

The [welcome screen](commands.md#the-welcome-screen) and `/settings` make one request of their own to check a key you paste. With Anthropic, Google Gemini and OpenAI its answer is the list, so Zest doesn't ask again within 30 seconds.

## Changing the file with `zest config set`

```sh
zest config set model.id claude-sonnet-5-6
zest config set agent.max_run_cost_usd 5
zest config set provider.anthropic.effort high
```

It prints `Set <key> = <value> in <path>.` It takes every key `zest config show` lists that holds one value: `model.*`, `explore.model`, `builder.model`, `provider.name`, the `provider.<name>.*` keys, `agent.*`, `shell.*`, `context.*`, `sessions.retention_days`, `isolate.image`, `read.*`, `instructions.max_bytes`, `undo.enabled`, `updates.check`, `web.enabled`, `ui.*`, `telemetry.enabled`, `telemetry.endpoint`, `telemetry.include_content`, `mcp.servers.<name>.enabled` and `tools.<name>.timeout_seconds`.

It refuses these, with exit code 2:

| Key | What to use |
|---|---|
| An unknown key | ``unknown key "<key>"; `zest config show` lists every key``. When Zest can tell which key you meant, the message names it, such as `did you mean "model.id"?` for `model.idd`. It can when only the letter case is wrong, when exactly one key is two letters or fewer away, or when exactly one key ends in the same name under another table, such as `"ui.theme"` for `theme`. For a name that each provider has, it is the key of the provider in use: `"provider.anthropic.effort"` for `model.effort`. `zest config get`, `unset`, `add` and `remove` say the same |
| `schema_version` | Nothing: Zest writes it itself |
| `permissions.allow`, `permissions.deny`, `permissions.ask` | `zest permissions add` and `remove`, or `zest config add` and `remove` |
| `permissions.allow_mcp_tools`, `permissions.allow_extension_tools`, `mcp.servers`, `tools`, `hooks` | `zest config add` and `remove` ([below](#adding-to-and-removing-from-a-list-with-zest-config-add-and-zest-config-remove)) |
| `extensions` | [`zest extension`](extensions.md) |
| `telemetry.headers` | Edit the file by hand, so no secret lands in your shell history |

The value is read by the key's type: a whole number for the token, turn, call, retry, byte, second, day, line, character, prompt, message and command counts; a number of dollars, such as `5` or `2.5`, for `agent.max_run_cost_usd`; `true` or `false` for `agent.builder`, `agent.autopilot`, `agent.read_only`, `updates.check`, `web.enabled`, `mcp.servers.<name>.enabled`, `undo.enabled`, `telemetry.enabled`, `telemetry.include_content`, `ui.suggestions` and `ui.highlight_code`; and text, as given, for the rest. Put `--` before a value that starts with `-`, such as `zest config set -- shell.executable -x`, or Zest reads it as a flag.

**How it writes.** It writes the way [the allowlist](#the-allowlist) entries are written: under the lock, after reading the file again, atomically, keeping the file's mode (0600 for a new file). If another process still holds the lock after 10 seconds, nothing is written and it exits 1. A change that would make the file larger than 1 MiB, the most Zest reads, is refused with exit code 2. It replaces the value in place and keeps every other byte, comments included, a comment on the same line too. A missing key goes at the end of its table, and a missing table at the end of the file; with no file, it creates one starting with `schema_version = 1`. It makes no network request.

**What it checks.** The new value must pass every check loading makes, the provider's included, or nothing is written and it exits 2 with the problem, as a run would show it. These keys have a check of their own:

- `explore.model` and `builder.model` must not be [models of another provider](#the-model-of-the-explore-helpers) than the file then has, also when `provider.name` changes: `explore.model "claude-haiku-5-5" isn't a model of the openai provider, so unset explore.model first`.
- With Google Gemini, `model.max_output_tokens` must be at most 65536, and `provider.gemini.effort` a level that `model.id`, `explore.model` and `builder.model` have, also when the model or `provider.name` changes: `gemini-4-carbon has no effort level xhigh; it takes low, medium or high`.
- `ui.theme` must load as starting Zest loads it. A name with no theme file in the [themes folder](themes.md), or a theme file Zest can't use, is refused with the message `zest` would stop with.
- `shell.executable` must be bash and lie outside the current folder.

**Repairing a file that doesn't load.** When Zest couldn't load the file before the change either, because another key is wrong, a correct value is saved all the same, so you can repair the file one key at a time in any order. It exits 0 and warns on stderr `something else in the config file is still wrong, and Zest doesn't start until you correct it:`, followed by the first problem loading it meets. `zest config unset`, `add` and `remove`, `zest key login`, `zest acp setup`, every setting saved in a session and an always-allow answer at an approval prompt give the same warning; `add` and `remove`, and a provider or a model chosen in a session, still need a file that loads. A new provider is then written also beside an `explore.model` it doesn't have. A new value that is itself wrong is refused as ever, and so is any change to a file that isn't valid TOML or whose `schema_version` isn't 1.

**What you edit by hand.** A key written as a dotted key (`model.id = ...` at the top), inside an inline table (`agent = { max_turns = 5 }`), or in a table written with dotted keys, is refused with exit code 2 and a message to edit it by hand.

### A model of another provider

`zest config set` writes only the key you name, so after a change of `provider.name`, `model.id` can still name a model of the provider before, and the first request then fails with `model not available`. When you set `model.id`, or set or unset `provider.name`, and Zest's built-in lists give the model to another provider, it saves the change, exits 0 and warns on stderr:

```text
warning: model.id is "claude-opus-5-6", a model of Anthropic, but the provider is OpenAI; run `zest config unset model.id` to use OpenAI's default model
```

The warning comes also while another key of the file is wrong, beside the one that names that key, but not while `provider.name` is itself no provider Zest has. A model that is on no built-in list and whose name doesn't start as another provider's models do brings no warning, and neither does any model while you use a server of your own, since its list can hold any model. `/settings` removes such a `model.id` when you choose another provider, and shows the same warning when you choose the provider already in use.

## Removing a key with `zest config unset`

```sh
zest config unset model.id
```

It takes the keys `zest config set` takes and refuses the same ones, with exit code 2, except that it also removes [a wrong `ui.keys` line](#your-own-keys). It removes the key's line, comment included, under the same lock and with the same atomic write, keeping every other byte, the table's header included, so the default (or the environment's value, such as `ANTHROPIC_BASE_URL`) applies again, and prints `Removed <key> from <path>.` A key that isn't in the file, or no file at all, leaves everything as it is, creates no file, prints `<key> isn't set in <path>, so nothing was written.` and exits 0. The file without the key must pass every check loading makes, and when `provider.name` goes, its `explore.model` and `builder.model` must be a model of the provider it then has, with the exception `zest config set` makes, or nothing is written and it exits 2. A key written as a dotted key or inside an inline table is refused as `zest config set` refuses it.

## Adding to and removing from a list with `zest config add` and `zest config remove`

```sh
zest config add permissions.allow 'npm *'
zest config add permissions.deny 'rm -rf'
zest config add hooks '{event = "turn_end", command = ["make", "check"]}'
zest config add tools '{name = "go_test", description = "Runs the Go tests.", command = ["go", "test", "./..."]}'
zest config add mcp.servers '{name = "files", command = "/usr/local/bin/mcp-files", args = ["--root", "/home/you/project"]}'
zest config remove permissions.allow 'npm *'
zest config remove hooks 1
zest config remove mcp.servers files
```

They take the list keys: `permissions.autopilot_asks`, whose entry is [a kind of question](#what-autopilot-asks-about), `permissions.allow`, `permissions.deny` and `permissions.ask`, whose entry is a rule, and `hooks`, `tools`, `permissions.allow_mcp_tools`, `permissions.allow_extension_tools` and `mcp.servers`, whose entry is one TOML inline table holding the keys of one entry as its page lists them. `zest permissions add` and `remove` ([Commands](commands.md)) do the same for the three rule lists; `zest permissions add mcp <server>__<tool>` allows an MCP tool by its name and reads the fingerprint from the server.

- **A rule** is a command's words, such as `npm test`, which becomes the exact entry `["npm", "test"]`, or words ending in `*`, such as `npm *`, which becomes the prefix entry `{ prefix = ["npm"] }`. Each word must be plain, as in [the allowlist](#the-allowlist): no quotes, spaces or shell characters.
- **An `mcp.servers` entry** also holds `name = "…"`, the server's name, which becomes its table, `[mcp.servers.<name>]`. A server starts in your home folder unless its `cwd` names another, never in the project, so give `command` and any folder in `args` as full paths ([MCP](mcp.md)).
- **`zest config add`** writes a rule at the end of its array, creating the array in `[permissions]`, or the table, when there is none; a hook, tool or server goes at the end of the file as a `[[hooks]]`, `[[tools]]` or `[mcp.servers.<name>]` table, with its keys in the order given. It prints `Added <entry> to <key> in <path>.`, where a rule reads as you typed it, such as `npm *`, and a hook shows its timeout too. An entry the list already holds, a tool or server whose name is taken, or an MCP tool already allowed is refused.
- **`zest config remove`** takes a rule as `zest config add` takes it, the name of a command tool, server, MCP tool or extension tool, or an entry's number as `zest config show` lists it, counting from 1; a hook has no name, so it takes only its number. It removes a rule or an allowed tool with the comment behind it on its line, unless another entry stands on that line too, and a hook, tool or server with its `[[hooks]]`, `[[tools]]` or `[mcp.servers.<name>]` table, from its header to its last key, and the empty lines behind it. A comment on a line of its own above the entry or table, or below the table's last key, stays, since it can be about something else, such as a hook you switched off. It prints `Removed <entry> from <key> in <path>.` When the list held that entry more than once, it removes one and warns that the entry still applies.
- Both write under the same lock and with the same atomic write as `zest config set`, keeping every other byte. The new file must pass every check loading makes and hold exactly the changed list, or nothing is written and they exit 2 with the problem; so do an unknown key, a key that holds one value, an entry that isn't one inline table, and an entry that isn't there. `telemetry.headers` is refused: its values are secrets, so you edit them by hand and they never land in your shell history.
- A list written in a form they can't change safely is refused with exit code 2 and a message to edit it by hand: one inside an inline table, such as `permissions = { allow = [...] }`, hooks or tools as an array, such as `tools = [{ ... }]`, and a new rule list beside dotted keys, such as `permissions.allow = [...]`.
- With autopilot on, the model running one of them through `bash`, on any key, still asks while the kind `zest-rules` is on ([Commands](commands.md#zest-commands-that-change-zests-rules)).

A running session reads its rules from the file again only on `/reload`, as for a change made by hand.

## The allowlist

Each entry is either an **exact** argument vector, `["git", "status", "--porcelain"]`, which matches only that command, or a **prefix**, `{ prefix = ["ls"] }`, which matches the command followed by any more literal words. Every word is a non-empty string with no whitespace, quotes, control characters or any of `` $ ` \ * ? [ ] { } ~ ; | & < > ( ) # ``.

A `bash` call runs without asking only when Zest's shell parser reads it as exactly one simple command: no `;`, `&&`, `||`, `|`, `&`, newline, comment, redirection, variable assignment, subshell, group, `if`, `for`, `case` or function, and every word a single unquoted literal with none of the characters above. Its words must then equal an exact entry, or start with all of a prefix entry's words (whole words; matching is case-sensitive). Anything else asks, and so does a command the parser can't read. A quoted word, such as `touch "a b"`, never matches.

Allowlisted calls also run without a terminal, so a `--print` run whose calls were all allowlisted exits 0. In `--output jsonl` their `decision` has `source: "allowlist"` and the matching entry, as you type it for `zest permissions add`, as `detail`, such as `npm test` or `npm *`.

At a command's approval prompt, `A` (always allow) offers the exact entry for that command, such as `go test`, `P` shortens it to a prefix entry one word at a time, such as `go test *` and then `go *`, and `Y` writes it. `P` goes back to the exact entry instead of offering a prefix that:

- would also cover a [command that always asks](commands.md#commands-that-always-ask), such as `git` (which covers `git push`, and any command through `git bisect run`), also behind such a program, as in `env git *`, or `touch` when `permissions.ask` holds a `touch` entry;
- ends in a program that runs another, with no command after it, such as `env FOO=1 *`, `nice -n 5 *`, `stdbuf -o0 *` or `watch *`, since the command to run is then open. That holds for every one [the deny list](#the-deny-list) looks through; for `tmux`, `screen`, `parallel`, `gdb` and `lldb`, whose words can hold a command anywhere, `P` offers no prefix at all;
- leaves open which git setting it changes, or names one outside the sections `advice`, `branch`, `color`, `column`, `commit`, `fetch`, `pull`, `push`, `rerere`, `status` and `user`, such as `git config *`, `git config core.hooksPath *` or `git config gc.auto *`. `git config user.name *` and `git config --get *` are offered;
- reaches a shell, `eval`, `find`, `fd` or a git command that can be given a command to run (`git submodule foreach`, `git bisect run`, `git rebase`), such as `bash *`, `sh -c *` or `git rebase *`. So `bash -c pwd` offers only its exact entry;
- names only one of the programs [below](#programs-p-never-leaves-alone), which could then delete, write or send any file, with or without options and also behind a wrapper such as `env`, such as `rm *`, `rm -rf *`, `cp *`, `sed -i *` or `curl -s *`.

An entry you write yourself, such as `{ prefix = ["rm"] }`, isn't held to this.

Zest writes the file atomically under a lock: it takes an advisory `flock` on a lock file beside it, named after it with `.lock` added (`config.toml.lock`; beside the real file when the path is a symbolic link), reads the file again, adds the entries and renames the new file into place, so two Zest processes adding entries at once both keep theirs. If another process still holds the lock after 10 seconds, nothing is added and the warning says the file is locked; at an approval prompt the command still runs once. The lock file is left in place, empty. Zest keeps the file's mode (0600 for a new file) and every byte outside the `allow` array, comments included, adds each entry on its own line at the end of the array, and loads the file again before using it.

### Programs p never leaves alone

`P` stops before a prefix with nothing but one of these programs and its options:

- the ones that delete: `rm`, `rmdir`, `unlink`, `shred`, `srm`, `trash`, `trash-put`, `rmtrash`, `gio trash` and `gio remove`
- the writers [autopilot](commands.md#autopilot) looks for: `tee`, `cp`, `mv`, `install`, `link`, `ln`, `rsync`, `ditto`, `truncate`, `touch`, `dd`, `patch`, `sort`, `sed`, `awk`, `tar`, `bsdtar`, `pax`, `cpio`, `unzip`, `plutil`, `curl`, `wget`, `scp`, `zip`, `7z`, `7za`, `7zr`, `7zz`, `rar`, `unrar`, `gpg`, `gpg2`, `base64`, `openssl`, `shuf`, `uniq`, `xxd`, `sqlite3`, `script`, `sponge`, the editors `ed`, `ex`, `vi`, `vim` and `nvim`, the compressors `gzip`, `gunzip`, `pigz`, `unpigz`, `bzip2`, `bunzip2`, `lbzip2`, `lbunzip2`, `pbzip2`, `xz`, `unxz`, `pixz`, `lzma`, `unlzma`, `lzip`, `lunzip`, `plzip`, `lrzip`, `lrunzip`, `lrzcat`, `lrzuntar`, `lrz`, `p7zip`, `compress`, `uncompress`, `zstd`, `zstdmt`, `pzstd`, `unzstd`, `lz4`, `unlz4`, `brotli` and `lzop`, the formatters `autopep8`, `black`, `clang-format`, `isort`, `ruff`, `shfmt` and `yapf`, and `dos2unix`, `unix2dos`, `mac2unix` and `unix2mac`
- others that change files or who may use them: `emacs`, `chmod`, `chown`, `chgrp` and `mkfs`, also as `mkfs.ext4` and the like
- the ones that send files or connect: `sftp`, `ssh`, `nc`, `ncat`, `netcat`, `socat`, `ftp`, `lftp`, `rclone`, `gsutil` and `telnet`
- the ones that publish or change the cloud: `npm`, `pnpm`, `yarn`, `cargo`, `docker`, `terraform`, `tofu`, `kubectl`, `helm`, `gh`, `aws`, `gcloud` and `az`
- the ones that run any code or package: `source` and `.`, `python`, `node`, `perl`, `ruby`, `php`, `deno`, `bun`, `pipx`, `osascript`, `java`, `lua`, `luajit`, `npx`, `pnpx`, `bunx`, `uvx`, and `uv`, `poetry`, `bundle` and `direnv`, also as `uv run`, `poetry run`, `bundle exec` and `direnv exec`; a version in the name of an interpreter, such as `python3.12` or `lua5.4`, changes nothing

A prefix that names more is offered, though it covers whatever follows: `rm build *` also covers `rm build ~/notes`, and `vim -c wq *` any file. Apart from these and the prefixes above, a program is offered by its name alone: one that only reads, such as `cat` or `grep`, which then reads any file you can read, and one Zest has no rule for, such as the formatters `gofmt` and `prettier`.

## The allowlist is a convenience, not a security boundary

An allowlisted command runs with your permissions and no review. Known traps:

- `git` commands can run programs set in the repository's `.git/config`, such as `core.fsmonitor`, `core.pager` and `diff.external`; `git status` runs `core.fsmonitor`. Zest checks the repository's config and turns some of these off before an allowlisted `git` command runs ([below](#allowlisted-git-commands)), but not for a command that points git at another repository.
- `find -exec`, `fd -x` and `rg --pre` run commands.
- A project's own scripts and test runners (`go test`, `make`, `npm test`) run project code.
- An entry's first word names a program that `bash` finds on `PATH`, so a project folder on `PATH` (an activated `.venv/bin`, `node_modules/.bin`, direnv's `PATH_add`) can turn an allowlisted `ls` into the project's own program. Zest checks for that ([below](#a-program-the-project-supplies)), but not everywhere.
- `git log --output=<file>` and `git diff --output=<file>` write any file you can write, and `--ext-diff` runs a configured program, all with literal words.
- With autopilot on, the model can write the files that allowlisted commands then run, such as a `Makefile` or `package.json`, without asking, and the next allowlisted `make` runs what it wrote. Only [the kinds you chose](commands.md#what-autopilot-still-asks-for) ask, so keep autopilot off, or use `--isolate`, in a project where that matters. Without autopilot every edit asks, and an edit of a [protected path](#protected-paths) asks on its own.
- While [`delete-outside`](#what-autopilot-asks-about) is on, Zest refuses to turn autopilot on when the session root is your home folder or holds it, compared by path and by file identity, since autopilot would then cover files such as `~/.gitconfig`, `~/.ssh/config` and shell startup files: `--autopilot` stops with exit code 2 before anything is sent, `agent.autopilot = true` starts the session with autopilot off and a notice that says why, and Shift+Tab and `/autopilot on` say to start Zest in a project folder. Everything still works there, with a prompt each. With that kind off, autopilot works there too, and Zest warns that `/undo` has no snapshots there. When `/reload` finds it on again in such a session, autopilot goes off.
- [`/undo`](commands.md#undo) takes back only the file changes autopilot's commands and edits made in the project's files that git doesn't ignore, so commit first.

The hints an approval prompt shows (`uses the network`, `deletes files`, `writes outside the project`, `runs project code`) come from the same parser, are incomplete, and never decide anything.

### A program the project supplies

Before it applies the allowlist, Zest looks a command's first word up on the `PATH` commands run with, and asks instead when:

- the program it finds is inside the session root or the git repository that holds it, from the session root up to the first folder holding `.git` (compared by file identity, through symbolic links);
- `PATH` has an empty or relative entry ahead of it, or is empty. An entry starting with `~` or `~name`, which bash expands to your home folder or that user's, counts as the folder it expands to, so `~/bin` isn't relative; one bash can't expand, such as `~+` or an unknown user's, is.

The prompt says which, and doesn't offer always allow. A command that isn't on the allowlist asks with `asks: not on your allowlist` as usual, the `PATH` line naming the folder the project could supply it from.

Not caught:

- a first word holding a `/`, such as `./gradlew`, which isn't looked up, so an entry naming a project file runs that file;
- a folder on `PATH` outside the project that commands can write to, such as `~/.local/bin` or `~/go/bin`;
- a program that appears there between the check and the run.

## Protected paths

Without autopilot, an edit of a protected path asks on its own, never in a [batch](commands.md#at-an-approval-prompt), with `asks: a protected path` as its reason. With autopilot on, most of them are written without asking; only [the kinds you chose](commands.md#what-autopilot-still-asks-for) ask.

These are protected in any folder of the project:

- **Git:** `.git`, the folder a `.git` file or link leads to, also one inside the `.git`'s own folder that doesn't exist yet, everything beside a `.git` file that is over 4 KiB or holds more than the one line git writes, any other folder that is a git folder, holding `objects` and `refs`, or `HEAD` with a `commondir`, and the folder a `commondir` names; also `.github/workflows/`, `.husky` and `.pre-commit-config.yaml`. Where Zest can't read or follow a `.git` or a `commondir`, it refuses an edit in that folder, and an extension's change there, and says why.
- **Builds and packages:** `Makefile`, `GNUmakefile`, `justfile`, `package.json`, `.npmrc`, `.yarnrc.yml`, `pyproject.toml`, `setup.py`, `noxfile.py`, `tox.ini`, `conftest.py`, any `.pth` file at any depth under a `.venv` folder, `go.mod`, `.cargo/config.toml`, `.cargo/config`, `build.rs`, `Rakefile`, `build.gradle`, `build.gradle.kts` and `pom.xml`.
- **Shells, tools and editors:** `.envrc`, `mise.toml`, `.mise.toml`, `.vscode`, `.idea`, `.claude/settings.json` and `.claude/settings.local.json`.
- **Instructions and skills:** `AGENTS.md`, `CLAUDE.md`, `AGENTS.local.md`, `CLAUDE.local.md` and everything under `.agents/`. Zest reads them into later sessions, so an accepted edit there could plant standing instructions.
- **Secrets:** every file with a [secret-looking name](read.md#when-it-asks), such as `.env`, `*.pem` or `.git/config`; also `.env.example`, `.env.sample` and `.env.template`, although reading those doesn't ask.

So are these:

- Zest's own config and state folders, which hold this file, and the file `--config` names, even when they are inside the project;
- your own `~/.agents` folder, which holds the skills and `AGENTS.md` every session reads, when the session root is inside it or a folder it links to.

Names match in any letter case and in the spellings a file system can treat as the same name: with invisible format characters such as U+200C, which HFS+ ignores, or with a ligature letter such as U+FB01 for `fi`.

Zest doesn't read a secret-looking file, or one in its own folders, before you approve the edit, so the model can't learn its content from whether `old_text` matched, and the prompt shows the old and new text instead of a diff. If Zest can't check whether an edit's path is protected, for example because a `.git` file on the way is unreadable, it refuses the edit and tells the model why.

## The deny list

`permissions.deny` lists commands that never run. Its entries are written like the allowlist's, exact (`["git", "push", "--force"]`) or prefix (`{ prefix = ["git", "push"] }`), with the same rules for words, and loading refuses an invalid one as it does for the allowlist. Only your own config file sets it: Zest reads no config from the project.

A `bash` call, or a [command tool](command-tools.md) call, is refused without running when any simple command in it matches an entry. Unlike the allowlist, which needs the whole call to be one simple command, Zest's shell parser reads every command in the call: each side of a pipeline, each command of a `;`, `&&` or `||` list, subshells, groups, the bodies of `if`, `for`, `while`, `case` and functions, and command substitutions, `$(...)` and backticks, inside double quotes too. A word holding an expansion, such as `$HOME`, matches no entry word, though a prefix entry still matches the words before it. Of a call that doesn't parse as a whole, such as one with a stray `fi`, each line or part that parses by itself is checked, and what the parser can't read either way isn't.

It also follows each command into the commands it runs, and checks each of those the same way:

- Leading wrappers, repeated and nested, with their options: `sudo`, `doas`, `pkexec`, `run0`, `env` (with its `NAME=value` words and `env -`), `command`, `builtin`, `exec`, `nohup`, `nice`, `time`, `timeout` (with its duration), `xargs`, `uv run`, `poetry run`, `setsid`, `stdbuf`, `caffeinate`, `watch`, `script`, `flock`, `chroot`, `busybox`, `toybox`, `xcrun`, `bundle exec`, `direnv exec`, `systemd-run`, `unshare`, `nsenter`, `strace`, `taskset`, `ionice`, `chrt`, `setarch` and its other names, such as `linux32` and `x86_64`, `npx`, `pnpm exec`, `pipenv run`, `sandbox-exec`, `sshpass` and macOS's `arch`, and zsh's `noglob`, `nocorrect`, `repeat` and `-`. So `sudo rm -rf x` matches `{ prefix = ["rm"] }`, and `env FOO=1 git push` and `sudo -u root nice -n 5 git push` match `{ prefix = ["git", "push"] }`. When a wrapper has an option Zest doesn't know, it can't tell whether the option takes a value, so it checks both the next word and the one after it as the command. `command -v` and `command -V` only look a program up, so the name after them isn't checked.
- A program written as a path is compared by its last part, in the call and in the entry: `/usr/bin/git push` and `./git push` match `{ prefix = ["git", "push"] }`, and an entry `["/usr/bin/git", "push"]` matches `git push`.
- The program is compared the way a case-insensitive file system, such as macOS's, finds it: without letter case, invisible format characters or a ligature letter, and without a trailing `.exe`, which WSL runs as a Windows program, and a GNU tool under its Homebrew name counts as the tool: `grm`, `gfind`, `gchmod`, `gsed`, `gawk`, `gtar`, `gmake` and the others of GNU's coreutils, findutils and the like. Any other program whose name starts with a `g` is its own, such as `gping`, `gvim` or `gdu`, which is also a disk browser's name. So `RM -rf x` matches `{ prefix = ["rm"] }` and `git.exe push` matches `{ prefix = ["git", "push"] }`. The wrappers, shells, `find`, `fd` and `eval` below are recognized the same way, so `ENV rm x`, `Bash -c 'rm x'` and `Find . -exec rm {} \;` are followed too. The words after the program are compared exactly.
- The string after `-c` of `bash`, `sh`, `zsh`, `dash`, `ash`, `hush`, `ksh`, `fish`, `csh` and `tcsh`, other options before it included (`bash -e -o pipefail -c '...'`, `zsh -lc '...'`), and of fish's `-C`, `--command` and `--init-command`, is read with the same parser, bash's, and every command in it is checked; a string only fish or csh can read isn't. So are `eval`'s words joined by spaces, as `eval` joins them, the string `env -S` splits, the text `trap` keeps for later, `mapfile -C`'s, the string `script` or `flock` takes with `-c`, the words `watch` gives to a shell, and what an alias set in the same call stands for. A variable among the words doesn't hide the rest: `eval rm $X`, `eval "rm $X"` and `bash -c "rm $X"` are refused for `rm`.
- The command `find` runs with `-exec`, `-execdir`, `-ok` or `-okdir`, up to the `;` or `{} +` that ends it: `find . -exec rm {} \;` matches `{ prefix = ["rm"] }`. So does the one `fd` or `fdfind` runs with `-x`, `-X`, `--exec` or `--exec-batch`.

A shell string inside a shell string is read too, up to 4 deep, so `bash -c "bash -c 'git push'"` is refused. A call holding a shell string nested deeper than that is refused whatever it would run, since Zest doesn't read that far: it shows as `denied (deny-rule): more than 4 nested shell strings`, and the model is told `Not run (denied): the command nests more than 4 shell strings (bash -c, sh -c, eval), deeper than permissions.deny checks, so it never ran.` A call too long or too nested for Zest to check within a fixed amount of work is refused too: it shows as `denied (deny-rule): a command too long or too nested to check`, and the model is told to split it. A shell string that doesn't parse as a whole is checked in the same parts as such a call. The allowlist does none of this: `env ls` asks even when `{ prefix = ["ls"] }` is allowlisted.

The deny list comes before everything else that decides a call: `--isolate`, autopilot, an answer given to several calls together, the allowlist and the approval prompt. A refused call never shows a prompt, so nothing typed there can run it; when you press `B` for several calls, a refused one isn't among them and is refused at its turn. It shows as `denied (deny-rule): <entry>`. The journal's `approval_resolved` record and the `decision` in `--output jsonl` have `source: "deny-rule"` with the entry as `detail` (or `more than 4 nested shell strings` or `a command too long or too nested to check`), and the call's result is `not_run` with reason `denied`. The model is told `Not run (denied): the user's rule <entry> in permissions.deny refused this command, so it never ran.` A refused call doesn't change the exit code. `/reload` applies a changed list from the next request. MCP tool calls aren't covered: a tool you leave out of `permissions.allow_mcp_tools` asks each time.

### The deny list is a safety net, not a security boundary

It stops a command the model writes out, such as a `git push` you never want made, also behind the wrappers and inside the shell strings above. It misses the same command when:

- another command does the same work: an entry for `git push` doesn't cover `git send-pack`, `git subtree push` or `git lfs push`, so give each its own entry;
- it runs from a file or from another program's own settings: a script, a `Makefile` target, a `git` alias, a hook, or a heredoc or pipe fed to a shell (`bash <<EOF`, `echo "git push" | sh`);
- `bash` itself runs a string later: an alias your shell's own files set, a nested shell's `BASH_ENV`, or a command inside a subscript or `PS4` whose text [Zest doesn't judge](autopilot.md#a-command-inside-a-value);
- another program runs it that Zest doesn't follow: `ssh`, `tmux`, `screen`, `parallel`, a debugger such as `gdb`, a shell not named above, `sqlite3` with `.shell`, `.system` or `-init`, `awk` with `system()`, `vim` with `:!`, and the rest;
- its words come from an expansion: `$GIT push`, `git $(echo push)`, `eval "$CMD"`, `bash -c "$CMD"`;
- it is spelled another way: a symbolic link to `git` under another name, or another program's option before its subcommand, such as `npm --prefix . publish` against `{ prefix = ["npm", "publish"] }`. For `git` alone, Zest skips the options before the subcommand, so `git -C . push` and `git -c key=value push` match `{ prefix = ["git", "push"] }`;
- `xargs` adds the words from its input, so `xargs rm` matches `{ prefix = ["rm"] }` but not an exact entry such as `["rm", "-rf", "build"]`.

Quotes and backslashes don't hide a word: `g"it" 'push'` and `g\it push` still match. It can also err the other way: when a wrapper has an option Zest doesn't know, a word that would be the option's value is checked as a command too, so such a call can be refused although it would never run the denied program.

To contain what commands can do, use `--isolate` ([isolation.md](isolation.md)) or read each command at its prompt.

## The ask list

`permissions.ask` lists commands that still ask while [autopilot](commands.md#autopilot) is on, on top of [the kinds it asks about](#what-autopilot-asks-about). It is empty by default, so autopilot runs every other command. Its entries are written like the deny list's and checked the same way: against every part of the call, behind the same wrappers and inside the same shell strings, up to 4 deep.

```toml
[permissions]
ask = [
  { prefix = ["docker"] },
  ["npm", "publish"],
]
```

A matching call shows its prompt with `autopilot asks: <entry> is on your ask list (permissions.ask)`; with `--print` and no terminal it doesn't run, and Zest exits 3. With autopilot off every command asks anyway, so the list changes nothing then. An allowlisted command still runs without asking, since the allowlist is your own yes. `/reload` reads the list again. It misses a command in the same ways [the deny list](#the-deny-list-is-a-safety-net-not-a-security-boundary) does, so it's a convenience, not a boundary. While the list or the deny list has an entry, a command Zest can't read asks too, whatever kinds are on, since an entry may cover it.

## What autopilot asks about

`permissions.autopilot_asks` names the kinds of question [autopilot](commands.md#autopilot) asks. [Its page](commands.md#what-autopilot-still-asks-for) says what each kind covers.

```toml
[permissions]
autopilot_asks = ["delete-outside", "other-user", "publish", "cloud", "disk", "zest-rules"]
```

- **Not set:** these six, or those of the release you run.
- **Set:** exactly the kinds it names. A kind that a later release adds is off for you until you add it.
- **`[]`:** autopilot asks about none of them. The ask and deny lists and read-only mode still hold.
- **A word that is no kind, or a kind named twice,** makes the config invalid, and the message names every kind.
- [`zest permissions on <kind>`](commands.md#zest-permissions) turns one on and `off` turns one off, starting from the six when the key isn't set; `zest config add permissions.autopilot_asks <kind>` and `remove` do the same. Each writes the whole list, in the order of the page, and says what changed: `autopilot no longer asks about git push and publishing, in <path>`. One that changes nothing says so and writes nothing. [`/permissions`](commands.md#rules-in-permissions) turns them on and off too.
- `zest config set permissions.autopilot_asks '["publish", "cloud"]'` writes the whole list, and `unset` goes back to the six.
- An open session takes the new list with `/reload`.

## Allowlisted git commands

Before the allowlist lets a command whose first word is `git` (or a path whose last part is `git`, compared like the deny list's program, so `Git` and `git.exe` count too) run without asking, Zest lists the keys of the repository's own git config: the repository git finds from the session root, its `.git/config`, a worktree's `config.worktree` and every file they include, as `git config --list --show-scope` reports them in the `local` and `worktree` scopes. It lists them the same way in every populated submodule, nested ones included, and in any repository the index holds as a submodule, since `git status` looks inside each and runs the filters its config names. Zest reads them only with a `git` the project can't supply: when `PATH` finds `git` inside the session root or the git repository that holds it, or has an empty or relative entry ahead of it, it runs no git and the list counts as unread. When a key there is outside the list below, or the list can't be read, the command asks instead. The prompt names up to five of the keys, or says why the list couldn't be read, and doesn't offer always allow, since the command is already on the allowlist. Without a terminal the call is denied as `no-approval-channel`, with the same reason in its detail.

When every key is on the list, the command runs with these added to its environment:

| Setting | What it stops |
|---|---|
| `core.fsmonitor=false` | a file-system monitor program, which `git status` starts |
| `core.hooksPath=/dev/null` | hooks, from `.git/hooks` or any folder a config names |
| `safe.bareRepository=explicit` | a bare repository git finds by looking around, such as one planted in the project: git refuses it unless `--git-dir` names it |
| `GIT_NO_LAZY_FETCH=1` | a partial clone fetching missing objects from its remote by itself |

The three settings go in through `GIT_CONFIG_COUNT`, `GIT_CONFIG_KEY_<n>` and `GIT_CONFIG_VALUE_<n>`, numbered after any you set there yourself, so the command that runs is still exactly the one on the allowlist. Git ranks them above every config file, yours included, but below `-c` on the command line, so an entry such as `{ prefix = ["git"] }` also lets a command turn them off again. A `GIT_CONFIG_COUNT` in your environment that isn't a whole number makes the call fail to start instead of running without them. A command you approve by hand, or one that autopilot runs, runs without them.

These settings don't stop a pager, `diff.external`, a textconv or filter driver, or an alias that runs a shell command, which is why any other key in the repository's config asks. Your global and system git config are yours, so Zest doesn't check them. The check covers the repository git finds from the session root, where commands start; a command that points git at another repository, with `-C`, `--git-dir` or `GIT_DIR`, still gets the settings but not the check.

The harmless keys, from git's documentation (`git help config`). Each holds data git stores or compares, never a program, a command or a path git runs:

| Key | Why it is harmless |
|---|---|
| `core.repositoryformatversion` | the repository format number `git init` writes |
| `core.bare` | whether the repository has a working tree |
| `core.filemode` | whether git trusts the executable bit of files |
| `core.logallrefupdates` | whether git keeps reflogs |
| `core.ignorecase` | whether the file system ignores letter case |
| `core.precomposeunicode` | how git reads Unicode file names on macOS |
| `core.symlinks` | whether the file system can hold symbolic links |
| `remote.<name>.url` | where a remote is; git reaches it only to fetch, pull or push, and runs no program from a URL unless your own config allows the `ext` transport |
| `remote.<name>.fetch` | which branches a fetch copies where |
| `branch.<name>.remote` | which remote a branch pulls from |
| `branch.<name>.merge` | which remote branch a branch pulls |
| `user.name`, `user.email` | the name and email written into commits |
| `gc.auto` | a number: how many loose objects git lets pile up before it tidies up by itself, `0` for never. The hook git runs before that, `pre-auto-gc`, is off like every other. No other `gc` key is on the list |

`git init` and `git clone` write the `core` keys, a clone also writes the `remote` and `branch` keys, `user.email` is often set per repository, and GitHub's `actions/checkout` sets `gc.auto` to 0. Everything else asks, `include.path` and `includeIf` too, though the keys an included file sets are checked as well.

## Compaction

A conversation that reaches `context.compact_at_tokens` is compacted: a summary takes the place of its older turns, and requests stop growing.

- **With Anthropic,** the API writes the summary, by itself or when Zest asks for one.
- **With every other provider,** Zest always compacts on demand: before the request that would reach the size, it asks the model for a summary, then starts the next request from it. [OpenAI](openai.md#how-it-differs-from-anthropic) describes that request.

Every request to Anthropic asks the API to compact the conversation once its input reaches `context.compact_at_tokens`: the API replaces the older turns with a summary it writes and stops there, and Zest keeps the summary block in the journal and sends it back unchanged. The next request goes on from it and holds again what a summary can leave out, so the model never works from the summary alone; it counts as one more reply toward `agent.max_turns`. From then on each request starts at the newest summary block and leaves out the messages before it, which the API would drop anyway, so requests stop growing across compactions; the journal still keeps every message. In the interactive session, `/compact` asks for a summary at once, and `/compact <focus>` adds your text to the summary's instructions for that compaction. When a summary Zest asked for is longer than the messages it replaces, as after a very short conversation, a line says so with both sizes, estimated at about 4 characters a token. A compaction that comes back without a summary changes nothing: Zest warns, records it as failed and sends the request again, uncompacted, this time without the stop: if the API compacts within that reply, the reply goes on from there, and if that comes without a summary too, the reply is kept as it came and its tool calls run. The API tries again on a later request. A summary that is empty, or holds only white space and characters that show nothing, such as a zero-width space, counts as none; Zest leaves its block out of later requests, since the API would drop the messages before it.

With Anthropic, after `/compact` every request starts with the signed summary block, and the API can't compact a request that carries one by itself. So while `context.compaction` is `"auto"`, Zest compacts such a conversation on demand when it fills up again: once the next request would reach `context.compact_at_tokens`, Zest sends the same compaction request `/compact` sends before it, between tool calls too, and that next request starts at the new block. The next request's size is the last reply's input tokens (cached ones included) plus its output tokens, plus an estimate of what was added since, such as tool results, at about 4 characters a token and 1,600 tokens an image. It records the compaction in the journal like `/compact` and says so in one line (on stderr under `--print`). A compaction that comes back without a summary is recorded as failed; that and a compaction request that fails outright are shown as a warning, and the conversation goes on uncompacted. Zest tries again after the next reply that reaches the trigger.

Besides continuing the task, the summary is asked to keep what summaries tend to drop: the results of commands and tests with their numbers and error messages, each cause found and decision made with its reason, the approaches tried or rejected and why, the absolute paths of the files created, changed or saved, how you asked for the work to be done, in your words, the ID and command of each [background shell](background-shells.md) still running, and the last open question the model asked you, word for word, with any numbered options and their numbers. It is asked for a fixed layout (Goal, How the user asked for the work to be done, Done, In progress, Background shells, Next steps, Decisions, Open questions, Gotchas, Workspace) and to start with a line saying it should be checked against the files and git, which win where they differ.

When a compaction comes in the middle of a run, the message Zest sends again after it also holds your messages of the current task, word for word and in order, in a `<current-request>` block, so their exact wording survives the summary: the one that started the task and each you [sent while it worked](commands.md#messages-during-a-run), still marked as a correction. One that still stands in the conversation after the compaction isn't repeated. The message that started the task is always whole; the later ones share 32 KiB, the newest first, and a line stands where older ones, or the end of a newest one longer than that, are left out. A new prompt starts a new task, except while a [builder](builder.md) works or its report waits; `/retry`, also in a resumed session, goes on with the same one. Only that tag itself, when your message or piped text holds it, is shown as `<not-zest:current-request>`, so the text can't end the block early.

A summary can leave out the `AGENTS.md` files and the [skills](skills.md) list that a session's first message holds, and the instruction files of folders below the session root sent with tool results ([Getting started](../guides/getting-started.md)). So after every compaction, automatic or `/compact`, the next message Zest sends holds them again: the top-level files as read when the session started or was resumed, then each subfolder block as it was first sent, with the same caps and framing: in front of your next prompt, or, when the compaction came in the middle of a run, as a message of its own right after the tool results or a hook's output, or, when Zest compacted on demand between tool calls, right after the new block and the messages it kept behind it. The journal keeps them as sent; a resumed session and `/export` show your prompts without them. A session resumed after a compaction but before they were sent again sends them with its next prompt.

The same message says where the messages the summary replaced are saved as text, so the model can look up an exact error or number the summary leaves out ([The older part of a conversation](read.md#the-older-part-of-a-conversation)).

With `context.compaction = "off"`, Zest never compacts by itself; `/compact` still works. A request to Anthropic whose history already holds an automatic compaction block from earlier in the session still asks for it, since the API needs that sent with the block.

Both ways of compacting are beta features of Anthropic's API. When an endpoint, such as a gateway behind `ANTHROPIC_BASE_URL`, answers HTTP 400 or 422 because it doesn't accept the compaction request, Zest sends that request once more without it, stops asking for compaction for the rest of the process, and says so when the conversation reaches the context limit.

While `context.compaction` is `"auto"`, Zest also compacts on demand, with or without a `/compact` block, before a request that would leave less room in the model's context window than `model.max_output_tokens`, or whose images since the last compaction add up to 16 MiB, below the smallest request size any platform the API runs on accepts: the automatic edit can't help a request that doesn't fit. What every request sends again, the system prompt, the tool definitions (the MCP toolbox included) and the `AGENTS.md` and skills blocks, is never compacted. When it takes about half of the size at which the conversation compacts or more, counted at about 4 characters a token, Zest says so once, at a session's first prompt, since the conversation would compact on almost every turn; offer fewer or shorter [command tools](command-tools.md) and skills, or raise `context.compact_at_tokens`; MCP tools add only the [toolbox](mcp.md#tools), whatever their number. With `claude-haiku-5-5`, whose prompts over 100,000 tokens cost five times as much, the trigger is at most 100,000 tokens, whatever `context.compact_at_tokens` says; with another provider it is always below the context Zest counts for the model, such as 272,000 tokens for [OpenAI](openai.md#how-it-differs-from-anthropic)'s.

A prompt that can't fit in the model's context window even after compaction, because by Zest's estimate (about 4 characters a token, 1,600 tokens an image) it and what every request sends again, the system prompt, the tool definitions and the `AGENTS.md` and skills blocks, add up to more than the window, is never sent: the error names its estimated size and the window. In the interactive session the prompt stays in the input box; `--print` exits with code 2, and an editor's `session/prompt` gets error `-32602`. Nothing is sent, journaled or counted, and no session is saved for a `--print` run. There is no separate limit on a paste: this check covers it. The estimate can be lower than the API's count, so a prompt it lets through can still be too long.

A request whose conversation is already longer than the model's context window gets an error from the API (HTTP 400 "prompt is too long", OpenAI's `context_length_exceeded`, Google's `input token count exceeds the maximum`, or OpenAI's "string too long" for a single text over 10 MiB), and one larger than the API accepts gets HTTP 413. With every provider, Zest then compacts once and goes on by itself:

- It compacts what stands before the model's last tool calls, or before your message when no call is open, and sends the rest again, word for word, after the summary. So no tool call runs twice, and the model loses nothing it hasn't read. A line says that the conversation was compacted because the API refused it as too long; the request costs and counts like any other compaction.
- When those older messages alone are too long, it compacts fewer of them and sends the others again as well.
- The [explore helpers](explore.md), the builder, a `/review` and an [agent](agent.md) do the same with their own conversations.

The run ends as `context_limit` (exit code 5), with the API's message, and points at `/compact` and `/new`:

- when the API refuses the compacted conversation too, since Zest never compacts for this twice without an answer in between, also not after a restart; the message then says that compacting didn't help;
- when the compaction fails, with its reason;
- when nothing older is left to compact, as with a first message that is too long by itself;
- with `context.compaction = "off"`.

`/retry` would send the same request, so it refuses and says the same. Ctrl+C during the compaction stops the run and leaves the conversation as it was.

A compaction request has to fit the window too, so when the whole conversation doesn't, only the older messages are compacted, from the oldest, ending where no tool call waits for its result: first all but the newest that can go, then fewer, doubling what stays out, until a request fits. After a compaction Zest starts by itself, the messages left out are sent again behind the summary. After `/compact` they aren't: it says how many newest messages it left out, the model no longer sees them, and the journal keeps them.

## Session notes

The model keeps notes for each session with the `notes` tool, which replaces the whole notes each time and never asks, since it only writes the session's own `<id>.notes.md` in the sessions folder ([Files](files.md)). The tool asks the model to keep apart what you agreed, what was only suggested or assumed, the open questions, what is done (with its evidence), the next steps, the gotchas and the files that matter. It asks it to quote your words exactly, never corrected for typos or speech-to-text, beside what it took them to mean, and to ask you instead of recording an agreement when its reading of your words is a guess.

Each agreement is one line with a number of its own, such as `- A3: Indent with two spaces. "spaces not tabs"`. Zest keeps those lines: it refuses notes that leave out an agreed entry or change its words, and the refusal names the entry, so the model sends them again. When an agreement changes, the new version gets the next number, and the old line moves, word for word, to the replaced agreements as `- A1 (replaced by A3): …`; what replaced an entry can't change either. Zest reads only lines that start with `- A` and a number, so headings and the order of lines are free. The agreed entries may take up to 16,000 characters, and the rest of the notes up to 16,000 more; notes over either limit are refused with it named. Agreed entries can't be shortened, so once they fill their limit the model is told to record no more agreements and tell you.

The notes are sent to the model again, in a `<session-notes>` block framed as the model's own record to check against the files and git, not as instructions: after every compaction, automatic or `/compact`, with the `AGENTS.md` files and the skills list, and with the first prompt of a resumed or [forked](commands.md#fork) session. Once the next request reaches 85% of the size at which the conversation compacts, Zest tells the model once, after the tool results, that the conversation will be compacted soon and to update its notes first; never with a prompt before the model has replied to it, and when the request carrying the reminder fails, the reminder is taken back, so it isn't journaled and is sent again with the next tool results. It tells it again only after the next compaction. `/notes` shows the notes in the interactive session, and deleting a session deletes them. A resumed session, `/export` and the prompt history show your prompts without these blocks.

## Items of your own beside the input

A command of yours can show a short text beside the input, such as the git branch:

```toml
[[ui.items]]
name = "branch"
command = ["git", "branch", "--show-current"]
```

It stands after the folder, as `⚑ main`. A [theme](themes.md#lines) places or hides it by its name. `⚑`, which Zest draws, says that the text isn't Zest's own; while Zest asks you something before it runs or changes anything, only Zest's own items show.

- **`name`** is 1 to 32 lowercase letters, digits and hyphens, starting with a letter. It can't be the name of one of Zest's own items, nor of another part of its screen that a theme names, such as `version`.
- **`command`** is the program and its arguments. No shell runs it: for a pipe, write `["sh", "-c", "…"]`. It runs in the session's folder, as you, without asking, also in read-only mode: you allowed it by writing it here.
- **The first line it prints is shown,** up to 200 characters, without colors or other control codes. When it prints nothing, its place is empty.
- **It runs** at the start, after a turn, a call or a command of your own, and after a change of the model, the effort, the cost, a setting or the theme, at most once every 300 ms. The last text stays until the next one is there.
- **It has 5 seconds.** Then Zest stops it with everything it started, and its place is empty. The same goes for an exit code other than 0. Zest says so once, and after three failures in a row it stops running the command until `/reload`. `/extensions` shows why and how often it ran.
- **No API key** that Zest knows is in its environment.

Write these tables into the config file by hand; `/reload` picks up a change. Only your own config file can have them, never a project or a theme. They are off with [`--clean`](commands.md#starting-with---clean) and [`--isolate`](isolation.md), and `zest --print`, JSON Lines and editors never run them. To give an item a short form or a warning color, write an [extension](extensions.md#panel).

## Your own keys

Ten actions of the input and the open session can have another key:

```toml
[ui.keys]
open_output = "ctrl+y"
switch_autopilot = "f6"
```

| Action | Zest's own key | What it does |
|---|---|---|
| `delete_to_line_end` | `ctrl+k` | Delete the rest of the line |
| `delete_to_line_start` | `ctrl+u` | Delete the line up to the cursor |
| `delete_word` | `ctrl+w` | Delete the word before the cursor |
| `exit` | `ctrl+d` | Exit when the input is empty |
| `new_line` | `ctrl+j` | Start a new line |
| `open_output` | `ctrl+o` | Open the last tool output, and close it |
| `paste_image` | `ctrl+v` | Attach the image on the clipboard |
| `queue_prompt` | `alt+enter` | Queue the prompt during a run |
| `suspend` | `ctrl+z` | Suspend Zest |
| `switch_autopilot` | `shift+tab` | Turn autopilot on or off |

`zest config set ui.keys.open_output ctrl+y` sets one, `zest config unset ui.keys.open_output` goes back to Zest's own, and `zest config show` lists all ten. `/reload` applies a change at once. `/settings` doesn't show them. The list of commands has [a key of its own](commands.md#a-shortcut-for-the-list), `ui.commands_key`.

- **Zest names your keys** in `/help`, in its hints and in the guide the model reads. This documentation names Zest's own.
- **A key you moved an action away from does nothing,** and another action can have it. Ctrl+D is the exception: in text it goes on deleting the character under the cursor, so no other action can have it.
- **A key does one thing.** Two actions on one key are an error that names both, and so is a key you gave to `ui.commands_key`. Two actions can trade their keys: write both lines into the file, since `zest config set` checks after each one.
- **Keys that never change:** Enter, Shift+Enter, Esc, Ctrl+C, Tab, Backspace, Delete, the arrows, Home, End, Page Up, Page Down, and the other keys that move or edit in the input, such as Ctrl+A.
- **Your keys hold at the input, during a run and over the last tool output.** In a question, a list, a panel such as `/permissions`, a field, a sign-in and the welcome screen, Zest's own keys hold, whatever the table says: Ctrl+U clears a field, and in the open session Ctrl+Z suspends.
- **Only your own config file can hold the table,** never a project, a theme or an extension. [`--clean`](commands.md#starting-with---clean) uses Zest's own keys.
- **A wrong table stops the start,** also with `--clean`, as any wrong value does, and the message has the command that takes it back. `zest config unset` also removes a name Zest doesn't know, such as `ui.keys.open_outputs`, and a `ui.keys` that isn't a table. Where it can't, as with a name that has a dot in it or a table written in braces, the message says to edit the file by hand.

Write a key in lowercase with `+`, and the keys held with it in the order `ctrl`, `alt`, `shift`, `meta`, `hyper`, `super`: `"ctrl+y"`, `"alt+shift+k"`, `"f6"`, `"ctrl+pgup"`. `super` is Command on a Mac. A plain letter or digit types text, so it can't be a key.

**Some terminals can't send every key:**

| Key | What happens |
|---|---|
| Ctrl+Enter, Ctrl+Tab, Ctrl+Backspace, Ctrl+I, Ctrl+M, Ctrl+`[` | Many terminals send them as Enter, Tab, Backspace or Esc. Zest refuses them. |
| Ctrl+J | Some terminals send the line breaks of pasted text as Ctrl+J, so only `new_line` can have it. |
| Ctrl+Shift with a letter | Arrives as Ctrl and the letter, unless the terminal has the Kitty keyboard protocol or something like it. |
| Ctrl with a digit or a sign, such as Ctrl+1 or Ctrl+`,` | Arrives as another key or not at all, unless the terminal has such a protocol. |
| Command, or `super` | Most terminals keep it for themselves. |
| Alt on a Mac | Option with a letter types a character, such as `π`, until you set the terminal to send Option as Alt. |
| F1 to F12 | The system or the terminal may take some, such as F11. |

Zest can't tell which keys your terminal sends. To find out, press one in `/command-list-key`: Zest names the key it gets, and the action when one has it. A key the list of commands can have is saved for it, and Backspace there removes it again.

## Desktop notifications

In the interactive session, Zest lets you know when it needs you: when an approval prompt appears, when the model or an extension asks you a question, and when a run ends and Zest waits for your next prompt. It writes an escape code to the terminal, and the terminal shows the notification; Zest runs no program for it. The text is always `Zest needs your approval`, `The model has a question for you`, `An extension has a question for you` or `Zest finished`, with no command, path or model text, since a notification can show on a locked screen. `--print` and `--output jsonl` never notify.

With `ui.notify = "auto"`, Zest picks the code from the terminal it recognizes by its environment variables:

| Terminal | Recognized by | Code |
|---|---|---|
| kitty | `TERM=xterm-kitty` or `KITTY_WINDOW_ID` | OSC 99 |
| Ghostty | `TERM_PROGRAM=ghostty`, `TERM=xterm-ghostty` or `GHOSTTY_RESOURCES_DIR` | OSC 777 |
| foot | `TERM=foot` or `TERM=foot-*` | OSC 777 |
| iTerm2 | `TERM_PROGRAM=iTerm.app` | OSC 9 |
| WezTerm | `TERM_PROGRAM=WezTerm` | OSC 9 |

Any other terminal gets the bell, which most terminals turn into a sound, a flashing window or a bouncing dock icon. So does Zest inside tmux or screen (`TMUX` set, or `TERM` starting with `tmux` or `screen`), which don't pass these codes on, whatever terminal they run in. Over SSH, only the variables the connection carries count, usually `TERM` alone.

Zest also asks the terminal to report when its window gains or loses focus. Once the terminal has reported it, Zest notifies only while the window doesn't have focus; a terminal that never reports it gets every notification. Zest turns that reporting off again when it exits, with the other terminal modes it sets, also when it is forced to exit or recovers from a crash. A run you stop with Ctrl+C doesn't notify, and neither does a run that ends with a queued prompt to send next. `ui.notify = "off"` doesn't ask for focus reports either, so the input's cursor then stays visible while the window is out of focus.

The Notifications row of `/settings` chooses `auto`, `bell` or `off`, applies it at once and saves it as `ui.notify`, or keeps it for this session only ([Session-only or saved](commands.md#session-only-or-saved)). `/reload` applies a `ui.notify` that `zest config set` or a hand edit changed at once too. Turning it off turns focus reporting off straight away, and turning it on again turns focus reporting back on.

## State in the terminal's tab

A session tells the terminal what it does, so a terminal that knows the code can show it in the tab. [Rex](https://www.superlogical.com/rex/docs/build/program-status.md) reads it; one that doesn't know it ignores it. Zest writes OSC 7501 with one of these fixed texts, and never a command, a path, the session's name or text from the model:

| Zest | Text |
|---|---|
| works, also when its builder, a `/review` or an agent does | `state=working:app=zest` |
| waits for your approval | `state=blocked:kind=permission:app=zest` |
| waits for another answer, such as to an extension's question | `state=blocked:kind=question:app=zest` |
| is done, or stopped at a limit | `state=done:app=zest` |
| ended the run with an error | `state=error:app=zest` |
| waits for a prompt after you stopped the run or opened another session | `state=idle:app=zest` |
| exits, however it ends, or is suspended with Ctrl+Z | `state=clear` |

Before the first run Zest writes nothing. After `fg` it tells the state again. `--print` and `zest acp` never write it. tmux doesn't pass the code on, so the terminal around tmux shows nothing. There is no setting for it.
