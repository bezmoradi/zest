# The user config file

Zest reads one config file: `config.toml` in its config folder (`$ZEST_HOME/config.toml` when `ZEST_HOME` is set), or the file `--config <path>` names instead. It reads no config from the project: not `.zest/`, `zest.toml`, `.zest.toml`, a project `config.toml` or `.env`. No file means the built-in defaults; a `--config` file that doesn't exist is an error.

Settings come from these sources, later ones winning:

1. the built-in defaults;
2. the config file;
3. the process variables `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL`, `GOOGLE_GEMINI_BASE_URL`, `OLLAMA_HOST`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `ZEST_HOME` and `ZEST_RELEASES_URL` (the source of the release check and `zest update`, see [release.md](release.md));
4. command-line flags, such as `--model`.

`ANTHROPIC_BASE_URL` overrides only `provider.anthropic.base_url`, `OPENAI_BASE_URL` only `provider.openai.base_url`, `GOOGLE_GEMINI_BASE_URL` only `provider.gemini.base_url`, and `OLLAMA_HOST` only `provider.ollama.base_url`. `--autopilot` is never read from the environment; in the config, `agent.autopilot = true` turns autopilot on.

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
When a change applies: [saved in `/settings`](commands.md#when-a-saved-setting-applies), or [after `/reload`](themes.md#reload).

| Key | Default | Accepted values |
|---|---|---|
| `schema_version` | none: required | `1` |
| `model.id` | `"claude-opus-5-6"` | 1 to 256 bytes, no spaces or control characters. `--model` overrides it ([The model](#the-model)). |
| `model.max_output_tokens` | `64000` | A whole number from 1 to 128000, the most the Anthropic API takes for any current model. A model that writes less rejects a larger value; with Google Gemini, Zest itself refuses one above 65536. |
| `explore.model` | unset | The model the [explore](explore.md) helpers use; unset, they use the session's model. It is a model of the session's provider, such as `claude-haiku-5-5` for Anthropic ([The model of the explore helpers](#the-model-of-the-explore-helpers)). |
| `provider.name` | `"anthropic"` | The name of a provider built into Zest: `anthropic`, `gemini` ([Google Gemini](gemini.md)), `grok` ([Grok](grok.md)), `ollama` ([Ollama](ollama.md)), `openai` ([OpenAI](openai.md)), `openrouter` ([OpenRouter](openrouter.md)) or `vercel` ([Vercel AI Gateway](vercel.md)). With no `model.id`, the model is `gemini-helium` with `gemini`, `grok-4.7` with `grok`, `gpt-6.2-sol` with `openai` and `openai/gpt-6.2-sol` with `openrouter` and `vercel`; `ollama` has no default model. |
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
| `provider.grok.…`, `provider.openrouter.…`, `provider.vercel.…` | [Grok](grok.md), [OpenRouter](openrouter.md), [Vercel AI Gateway](vercel.md) | The same five keys as `provider.openai`, with the defaults on each provider's page. No variable overrides their `base_url`. |
| `provider.ollama.base_url` | unset: `http://localhost:11434/v1` | As `provider.openai.base_url`; it must end in `/v1`. `OLLAMA_HOST` wins over it ([Ollama](ollama.md#the-address)). `provider.ollama` takes no `api_key_env` or `key_source`, since Ollama needs no key. |
| `provider.ollama.effort` | unset: the model's own default | `low`, `medium`, `high`, `xhigh` or `max`, for a model that can think. |
| `provider.<name>.max_retries` | `2` | How many times a request is sent again after a 408, 409, 429 or server error that comes before the answer starts ([Provider errors](contracts.md#provider-errors)): a whole number from 0 to 10. `0` sends each request once. |
| `agent.max_turns` | `0`: off | Model replies per run: a whole number from 0 to 10000. `0` turns the limit off, and `zest config show` says so. See [The limits of a run](#the-limits-of-a-run). |
| `agent.max_tool_calls` | `0`: off | Tool calls per run, denied and refused ones included: a whole number from 0 to 10000. `0` turns the limit off. |
| `agent.builder` | `false` | `true` turns on [builder mode](builder.md): the main conversation plans and reviews, and one builder makes every change and runs every check. `/settings` shows it as the Builder row. |
| `agent.autopilot` | `false` | `true` starts every session, a resumed one too, with [autopilot](commands.md#autopilot) on, as `--autopilot` does; `--autopilot=false` overrides it for one start ([Starting in a mode](#starting-in-a-mode)). |
| `agent.read_only` | `false` | `true` starts every session, a resumed one too, in [read-only mode](commands.md#read-only-mode), as `--read-only` does; `--read-only=false` overrides it for one start ([Starting in a mode](#starting-in-a-mode)). |
| `agent.max_run_cost_usd` | `0`: off | The spending limit per run, in US dollars: a number from 0 to 10000, kept to the micro-dollar, so a value above 0 must be at least 0.000001 (a smaller one is refused, since it would round to no limit). `0` turns the limit off, and `zest config show` says so. See [The limits of a run](#the-limits-of-a-run). |
| `shell.executable` | `"bash"` | The shell, as a name looked up on `PATH` or a path: 1 to 4096 bytes with no control characters. It must be bash and lie outside the project ([The shell](#the-shell)). |
| `shell.runner` | `"local"` | `"local"` runs commands on this machine after approval; `"container"` runs each one in a container without asking, as `--isolate` does (see [Container isolation](isolation.md)). `--isolate` overrides only this key. |
| `shell.timeout_seconds` | `120` | A whole number of seconds from 1 to 86400. |
| `shell.watch_notice_seconds` | `120` | How long a [watched background shell](background-shells.md) prints nothing before Zest tells the model so: a whole number of seconds from 10 to 86400. The `shell_watch` tool's description states it. It applies from the next `/new`. |
| `shell.watch_repeat_seconds` | `600` | How long after that notice, and after each further one, Zest tells the model again while the shell still prints nothing: a whole number of seconds from 10 to 86400. The `shell_watch` tool's description states it. It applies from the next `/new`. |
| `shell.max_output_bytes` | `65536` | The model-facing output cap: a whole number from 1024 to 1048576 ([Where output is cut](#where-output-is-cut)). |
| `context.compaction` | `"auto"` | `"auto"` compacts the conversation by itself at `compact_at_tokens` ([Compaction](#compaction)); `"off"` doesn't. `/compact` works either way. |
| `context.compact_at_tokens` | `300000` | The input size, in tokens, at which the conversation is compacted, or less where the model's context is smaller: a whole number from 50000 to 100000000. |
| `sessions.retention_days` | unset: sessions are kept until you delete them | A whole number of days from 1 to 100000. At startup Zest deletes every session whose last run is older than that, except the session it opened, one in use and one it can't read. |
| `read.max_lines` | `2000` | The most lines one call of the [read tool](read.md) returns, before its 64 KiB cap: a whole number from 1 to 100000. The tool's description and its footer state it. It applies from the next `/new`. |
| `read.max_line_chars` | `2000` | Where the read tool cuts a long line, which then ends in `…`: a whole number of characters from 1 to 65536. The tool's description and its footer state it. It applies from the next `/new`. |
| `isolate.image` | `docker.io/library/buildpack-deps:trixie`, [pinned by digest](isolation.md#the-image) | A container image reference, such as `debian:bookworm-slim` or `registry.example.com/team/dev@sha256:<digest>`, at most 512 bytes. |
| `permissions.allow` | `[]` | The allowlist; see below. |
| `permissions.deny` | `[]` | Commands that never run, whatever else allows them; see [the deny list](#the-deny-list). |
| `permissions.ask` | `[]` | Commands that still ask under autopilot; see [the ask list](#the-ask-list). |
| `permissions.allow_mcp_tools` | `[]` | MCP tools that run without asking while their server offers them unchanged, each a table `{ tool = "<server>__<tool>", fingerprint = "<64 hex digits>" }`: `tool` as the model sees it, at most 64 letters, digits, `_` and `-`, named once; `fingerprint` the tool's SHA-256 that `zest mcp list` shows; for a server that an editor names, it also covers the server's program and arguments, or its address. A bare tool name is refused. `a` at an MCP approval prompt adds one, or saves a changed tool's new fingerprint. See [MCP servers](mcp.md#fingerprints). |
| `permissions.allow_extension_tools` | `[]` | Extension tools that run without asking while their extension's module is unchanged, each a table `{ tool = "x_<extension>__<tool>", sha256 = "<64 hex digits>" }`: `tool` as the model sees it, named once; `sha256` the module's SHA-256, as the extension's `[[extensions]]` entry holds it. `a` at an extension tool's approval prompt adds one, or saves a changed module's new SHA-256. It never skips the question for a tool whose extension holds a `files` grant reaching outside the project. See [extensions](extensions.md). |
| `mcp.servers.<name>` | none | An MCP server Zest starts (`command`, `args`, `cwd`: the folder it starts in, your home folder when unset) or reaches (`url`, `client_id`, `issuer`), with `tools` (the server's tools the model is offered; unset offers them all, and an empty list is refused), `start_timeout_seconds` (default 30) and `call_timeout_seconds` (default 120). `zest config show` shows each server's `tools`. See [MCP servers](mcp.md#setting-up-a-server). |
| `extensions` | none | WebAssembly extensions, each an `[[extensions]]` table with `name`, `module`, `sha256`, `grants`, `enabled` and the kinds it is used for. `zest extension` writes them, `zest config show` lists their names, and `zest config set`, `add` and `remove` refuse the key. See [Extensions](extensions.md#the-config-entry). |
| `updates.check` | `true` | `false` turns the release check off (see [The release check](release.md)); `zest update` still works. |
| `web.enabled` | `true` | `false` turns off the model's [web search and page reading](web.md), both together. |
| `ui.theme` | `"default"` | The theme's name: 1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit; `default`, `calm` and `high-contrast` are built in. [Themes](themes.md) describes them, the theme files, `/theme` and `/reload`. |
| `tools` | none | [Command tools](command-tools.md): each `[[tools]]` entry has `name`, `description`, `command` and `inputs`. |
| `hooks` | none | [Hooks](hooks.md): each `[[hooks]]` entry has `event`, `command` and `timeout_seconds`, and may have `tools` and `parallel`. |
| `ui.notify` | `"auto"` | How the session tells you it waits for an approval or has finished a run ([Desktop notifications](#desktop-notifications)): `"auto"` asks the terminal for a desktop notification when Zest recognizes the terminal, and rings the bell otherwise; `"bell"` always rings the bell; `"off"` does neither. |
| `ui.verbosity` | `"minimal"` | How much of each tool call the session shows: `"minimal"`, `"normal"` or `"verbose"` (see [`/verbosity`](commands.md#settings)). |
| `ui.context_usage` | `"auto"` | When the status line shows how full the context window is: `"auto"` from 50%, in the warning color from 80%; `"always"` from the first answer, in the warning color from 80%; `"off"` never, the warning included. `/context` and `/status` show it either way. `/reload` applies it at once. |
| `ui.suggestions` | `true` | `false` stops the input suggesting `continue` after a run you stopped or that stopped at a limit, so Tab on an empty input does nothing ([Tab](commands.md#in-the-session)). `/reload` applies it at once. |
| `ui.highlight_code` | `true` | `false` draws code blocks in the model's answers in the theme's code color only, without keyword, string, number and comment colors. `/reload` applies it at once. |
| `ui.paste_chip_lines` | `3` | A paste of more lines than this shows in the input as one chip, such as `[pasted text, 12 lines]`: a whole number from 1 to 10000. A paste of more than 1,000 lines is a chip whatever this says, and so is one that doesn't fit in the input, which holds 10,000 lines. `/reload` applies it at once. |
| `ui.paste_chip_chars` | `800` | A paste of more characters than this shows as one chip too: a whole number from 1 to 1000000. `/reload` applies it at once. |
| `ui.prompt_history` | `1000` | How many earlier prompts Up and Down recall, newest first, from this folder's saved sessions and this one: a whole number from 0 to 100000. `0` turns the history off: Up recalls nothing, and Zest doesn't read the saved sessions for it. The prompts come from the session journals, which Zest keeps whatever this says, so a lower value deletes nothing and a higher one recalls older prompts again. |
| `ui.resumed_messages` | `6` | How many of a resumed session's last messages it shows again, each cut to 3 lines, under a line counting the earlier ones: a whole number from 0 to 1000. `0` shows none of them, only the count. `/reload` applies it from the next session you resume. |
| `ui.commands_key` | unset: no shortcut | The shortcut that opens [the list of commands](commands.md#a-shortcut-for-the-list), in lowercase and with `+`, such as `"ctrl+p"`, `"alt+p"`, `"super+k"` or `"f6"`; `super` is Command on a Mac. In `/settings` you set it by pressing it, which also shows that your terminal sends it. Zest refuses a plain letter, a key it uses itself and one that many terminals send as another key. `/reload` applies it at once. |
| `telemetry.endpoint` | unset: off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set | The base URL of an OpenTelemetry collector that takes OTLP over HTTP, such as `"https://collector.example.com:4318"`; Zest sends to `/v1/traces` and `/v1/metrics` under it. An `http` or `https` URL of at most 2048 bytes with a host and no user name, password, query or fragment. It wins over the `OTEL_EXPORTER_OTLP_*ENDPOINT` variables. See [Telemetry](telemetry.md). |
| `telemetry.headers` | unset: `OTEL_EXPORTER_OTLP_HEADERS` | A table of HTTP headers sent with every export, such as an API key for the collector: at most 64, each name an HTTP token and each value 1 to 8192 bytes with no control characters. They are secrets: `zest config show` lists only their names, and `zest config set` refuses the table. When set, they replace `OTEL_EXPORTER_OTLP_HEADERS`. |
| `telemetry.include_content` | `false` | `true` adds prompts, replies, the system prompt, tool arguments and tool output to the spans, as the GenAI conventions' opt-in attributes. |
| `ui.settings_scope` | `"ask"` | What a changed model, effort level, spending limit, theme, notification setting, verbosity, builder mode, or autopilot or read-only mode chosen in `/settings` is for ([Session-only or saved](commands.md#session-only-or-saved)): `"ask"` asks each time, with saving preselected, or `this session only` for autopilot and read-only mode; `"session"` keeps it for this session only and leaves this file untouched; `"default"` saves it here for new sessions without asking. `/reload` applies a change at once. |

`[provider]` holds `name` and one `[provider.<name>]` table per provider. A table for a provider this Zest doesn't have is an error. The `zest config show` lines under `provider.<name>.` show what the selected provider settled on.

### The model

- A resumed session continues with the model it last used: `model.id` doesn't change it, while `--model` and `/model` switch it.
- Claude 4.5 and earlier models, such as `claude-haiku-4-5`, have no adaptive thinking, which Zest always asks for. A prompt to one ends with an error before anything is sent, unless `base_url` or `ANTHROPIC_BASE_URL` names another endpoint, which may translate it.
- Claude Opus 5.6 and Fable 5.2 need 30-day data retention unless your organization is eligible to use them without it. Zest names the setting when the API refuses for that reason.

### The model of the explore helpers

With Anthropic, Google Gemini and OpenAI with an API key, Zest refuses to start with an `explore.model` of another provider: `explore.model "gpt-5" isn't a model of the anthropic provider`, followed by the provider's models. The models of the other providers and of the ChatGPT plan aren't built into Zest, so there it refuses only a model of Anthropic, Google Gemini or OpenAI by its plain name, and any other that doesn't exist fails when a helper first uses it. `zest config set`, `zest config unset`, `/settings`, `zest config check` and `/reload` refuse it too, also when what changes is the provider: then unset `explore.model` first, unless the file already kept Zest from loading it. A change of any other key is written also while the file holds such a model.

A change of `explore.model` in `/settings` applies from the next request; `/reload` names one made elsewhere as waiting for a restart of Zest, or for the `/new` that brings a new provider. It applies to explore only: [`/review`](review.md)'s reviewer and adjudicators always use the session's model. `/status` shows it.

### Starting in a mode

`agent.autopilot` and `agent.read_only` count in the terminal UI, with `--print` and under `zest acp`.

- Autopilot's short list of what still asks, the deny list and the secret-file checks stay as they are with `agent.autopilot = true`. When the session root is your home folder or holds it, the session starts with autopilot off and a notice says why, instead of the refusal `--autopilot` gets.
- Shift+Tab, `/autopilot` and `/read-only` switch the mode for the session only. The Autopilot and Read-only rows of `/settings` can also save the key ([Session-only or saved](commands.md#session-only-or-saved)), and so can `zest config set`.
- A value saved in `/settings` holds at once and for every session opened after it; `/reload` names one changed elsewhere as waiting for a restart of Zest.

### The limits of a run

`agent.max_turns`, `agent.max_tool_calls` and `agent.max_run_cost_usd` are off unless you set them, so a run with none set, such as `zest --print` in a script, goes on until the model finishes or you stop it.

- **What counts together:** every message you send, and `/retry`, starts a new count of replies, tool calls and cost. The turns a [watched background shell](background-shells.md) starts afterwards count toward the same one, so the three limits bound everything one message sets off, and the whole of a `zest --print` call.
- **A watched shell at the limit:** once such a count is at a limit (for `max_tool_calls`, once a call wasn't run because of it), no watched shell starts another turn. The session says so, the shells keep running, and your next message brings the model their news, as does [raising that limit](background-shells.md#how-the-model-uses-them).
- **Helpers:** an [explore](explore.md) helper follows the same three limits, counting its own replies and tool calls, and its cost counts toward the run's. The [builder](builder.md)'s replies, tool calls and cost count toward the run's own.
- **The summary at the end:** when a run stops at one of these limits, Zest sends the model one more request, with no tool allowed, for a short summary of what is done and what to do next. That request is one more reply and is sent even past the spending limit, so a run can cost slightly more than it; its cost is counted and shown.

### The shell

Zest runs every command with `shell.executable`, so it must be bash. `zest config set`, `zest config check` and `/settings` refuse a program that isn't there or isn't bash, and Zest doesn't start with one. A shell inside the session root, or for `zest config` the folder it runs in, is refused in all four places without being run.

`/reload` refuses one that isn't there or lies inside the session root and changes nothing. It doesn't run the program, so one that isn't bash is refused at the next `/new`.

### Where output is cut

- For `bash` and [command tools](command-tools.md), stdout and stderr are each cut on their own once one passes half of `shell.max_output_bytes`, 32 KiB by default, keeping its first and last quarter, 16 KiB each.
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

All eight take `--config <path>` like every other command, and `zest config` alone prints its help. The welcome screen writes `model.id` the same way ([Commands](commands.md#the-welcome-screen)), and [`/settings`](commands.md#settings) in the session sets or removes every key `zest config set` takes; choosing another `provider.name` there also removes `model.id` ([OpenAI](openai.md)).

- `zest config show` prints one `key = value` line per key (for `tools`, the command tools' names; for `hooks`, each hook's event, command and timeout, and its `tools` and `parallel` when set), with a note in parentheses where a value is unset, turned off or comes from somewhere other than the default, such as `(from ANTHROPIC_BASE_URL, not the default)`. Its last line says which key source is in use; it never prints the key, and with Ollama it is `API key: none, since Ollama needs none`. A config file that doesn't load stops it with exit code 2, like any run.
- `zest config get <key>` prints the effective value of one key that `zest config set` takes, after defaults, the file and the environment, exactly as `zest config show` prints it after `key =`: `"claude-opus-5-6"`, `0 (off: no limit on model replies per run)`, or `(unset: the session's model)`. A `provider.<name>.*` key prints that provider's value also when another provider is in use. An unknown key, `schema_version`, a list or a table is refused with exit code 2, the same keys `zest config set` refuses; for a list or table it points at `zest config show`. A config file that doesn't load stops it with exit code 2.
- `zest config path` prints the config file, the config folder, the key file of each provider that needs a key, the themes folder, the state folder, the sessions folder and the logs folder, one per line as `label: path`, with the paths lined up in one column and written out in full. It works even when the config file is missing or invalid.
- `zest config check` exits 0 and says the file is valid (or that there is none). [What it checks](#what-zest-config-check-checks) is below.

### What `zest config check` checks

An invalid file exits 2. So does:

- a `ui.theme` that starting Zest couldn't load;
- a `shell.executable` that isn't there or isn't bash, or that lies in the folder you run it in;
- an `explore.model`, an effort level or, with Google Gemini, a `model.max_output_tokens` that the provider or its model doesn't have, as [`zest config set`](#changing-the-file-with-zest-config-set) refuses it;
- an extension a session start would refuse, such as a changed module, or one that couldn't start, such as one whose `describe` exits non-zero. Stderr names the extension and the problem, as `zest: extension go-tools can't start: it didn't answer describe: …`. Checks that depend on the folder a session starts in, such as a `{project}` grant, are left to the session.

A valid file exits 0, with a `warning:` line for each of these:

- **Others can read the file.** Users other than you can read or change it, since MCP server arguments and hooks can hold tokens.
- **An allowlist entry that is a risk.** Its first word runs code the project or its settings control:
  - `git`; `find` and `rg`; and `docker`;
  - commands that run their arguments (`xargs`, `env`, `command`, `exec`, `eval`, `nice`, `nohup`, `time`, `timeout`, `sudo`, `sh`, `bash`, `zsh`);
  - build tools, test runners, package managers and interpreters (`make`, `gmake`, `just`, `task`, `go`, `cargo`, `npm`, `npx`, `pnpm`, `yarn`, `bun`, `deno`, `node`, `python`, `python3`, `pip`, `pip3`, `uv`, `poetry`, `pytest`, `tox`, `ruby`, `bundle`, `rake`, `perl`, `php`, `composer`, `gradle`, `gradlew`, `mvn`, `mvnw`, `dotnet`, `swift`);
  - any other prefix entry that names only one of the programs `p` [never leaves alone](#programs-p-never-leaves-alone), such as `{ prefix = ["rm"] }`;
  - a prefix entry that lets any command run behind a program that runs another, such as `{ prefix = ["stdbuf"] }`, or that covers a command that always asks.

  The list is incomplete; any allowlisted command is a risk you take on.
- **A risky `PATH`,** when the allowlist has entries. Each `PATH` entry that is empty, relative, or inside the folder you run it in or the git repository that holds that folder, since a program there can stand in for an allowlisted command ([the traps below](#the-allowlist-is-a-convenience-not-a-security-boundary)). When it can't tell which entries are inside them, such as when the folder has been removed, it says so with the reason.
- **An MCP server that can't start as written:** a `command` that holds a space and whose first word is no path, since Zest runs it as one program name, and an argument that starts with `~` or `$` or, without `cwd`, is `.` or `..` or starts with `./` or `../`.
- **A hook that can't run,** such as one whose program isn't on `PATH`, or that names one of Zest's tools with the wrong capital letters.
- **An extension's warnings.** It loads each [extension](extensions.md) that is on as starting a session does, and prints each warning a session start would give, such as a grant the module doesn't declare, which opens nothing.
- **An unknown model.** It asks the provider for its model list (`GET /v1/models`: for `anthropic` every page, with the key in `x-api-key`; for `openai` the one list it sends, with the key in the `Authorization` header, or the plan's list with the ChatGPT sign-in; for `gemini` every page of `GET /v1beta/models`, with the key in `x-goog-api-key`; for `grok`, `openrouter` and `vercel` as for `openai`; for `ollama` it asks whether the model is installed, with `POST /api/show`) and warns `model.id "<id>" isn't in the provider's model list`. When no key is available, or the request fails (an error status, an answer that isn't a model list, no answer within 10 seconds, no network), it warns `model.id "<id>" wasn't checked against the provider's model list: <why>` instead. With Ollama and no `model.id`, it warns that no model is chosen. Unless the provider lists the model, it also warns about [a model of another provider](#a-model-of-another-provider).

With Anthropic, Google Gemini and OpenAI with an API key, only `zest config check` makes this request for `model.id`; starting Zest doesn't. The other providers' models aren't built into Zest, so it asks for them:

- with Ollama and a ChatGPT plan, when the terminal UI or `zest acp` starts, for the models you can choose from;
- with Grok, OpenRouter and Vercel AI Gateway, before the first request, for the model's context, limits and price.

The [welcome screen](commands.md#the-welcome-screen) and `/settings` make one request of their own to check a key you paste.

## Changing the file with `zest config set`

```sh
zest config set model.id claude-sonnet-5-6
zest config set agent.max_run_cost_usd 5
zest config set provider.anthropic.effort high
```

It prints `Set <key> = <value> in <path>.` It takes every key `zest config show` lists that holds one value: `model.*`, `explore.model`, `provider.name`, the `provider.<name>.*` keys, `agent.*`, `shell.*`, `context.*`, `sessions.retention_days`, `isolate.image`, `read.*`, `updates.check`, `web.enabled`, `ui.*`, `telemetry.endpoint` and `telemetry.include_content`.

It refuses these, with exit code 2:

| Key | What to use |
|---|---|
| An unknown key | `unknown key "<key>"; zest config show lists every key` names the key it most likely meant when only the letter case is wrong, when exactly one key is two letters or fewer away, such as `did you mean "model.id"?` for `model.idd`, or when exactly one key ends in the same name under another table, such as `did you mean "ui.theme"?` for `theme`. For a name that each provider has, that is the key of the provider in use: `did you mean "provider.anthropic.effort"?` for `model.effort`. `zest config get`, `unset`, `add` and `remove` say the same |
| `schema_version` | Nothing: Zest writes it itself |
| `permissions.allow`, `permissions.deny`, `permissions.ask` | `zest permissions add` and `remove`, or `zest config add` and `remove` |
| `permissions.allow_mcp_tools`, `permissions.allow_extension_tools`, `mcp.servers`, `tools`, `hooks` | `zest config add` and `remove` ([below](#adding-to-and-removing-from-a-list-with-zest-config-add-and-zest-config-remove)) |
| `extensions` | [`zest extension`](extensions.md) |
| `telemetry.headers` | Edit the file by hand, so no secret lands in your shell history |

The value is read by the key's type: a whole number for the token, turn, call, retry, byte, second, day, line, character, prompt and message counts; a number of dollars, such as `5` or `2.5`, for `agent.max_run_cost_usd`; `true` or `false` for `agent.builder`, `agent.autopilot`, `agent.read_only`, `updates.check`, `web.enabled`, `telemetry.include_content`, `ui.suggestions` and `ui.highlight_code`; and text, as given, for the rest. Put `--` before a value that starts with `-`, such as `zest config set -- shell.executable -x`, or Zest reads it as a flag.

**How it writes.** It writes the way [the allowlist](#the-allowlist) entries are written: under the lock, after reading the file again, atomically, keeping the file's mode (0600 for a new file). If another process still holds the lock after 10 seconds, nothing is written and it exits 1. It replaces the value in place and keeps every other byte, comments included, a comment on the same line too. A missing key goes at the end of its table, and a missing table at the end of the file; with no file, it creates one starting with `schema_version = 1`. It makes no network request.

**What it checks.** The new value must pass every check loading makes, the provider's included, or nothing is written and it exits 2 with the problem, as a run would show it. These keys have a check of their own:

- With Anthropic, Google Gemini and OpenAI with an API key, `explore.model` must be a model of the provider the file then has, also when `provider.name` changes: `explore.model "claude-haiku-5-5" isn't a model of the openai provider, so unset explore.model first`. With another provider it must not be a built-in model of one of these three.
- With Google Gemini, `model.max_output_tokens` must be at most 65536, and `provider.gemini.effort` a level that `model.id` and `explore.model` have, also when the model or `provider.name` changes: `gemini-4-carbon has no effort level xhigh; it takes low, medium or high`.
- `ui.theme` must load as starting Zest loads it. A name with no theme file in the [themes folder](themes.md), or a theme file Zest can't use, is refused with the message `zest` would stop with.
- `shell.executable` must be bash and lie outside the current folder.

**Repairing a file that doesn't load.** When Zest couldn't load the file before the change either, because another key is wrong, a correct value is saved all the same, so you can repair the file one key at a time in any order. It exits 0 and warns on stderr `something else in the config file is still wrong, and Zest doesn't start until you correct it:`, followed by the first problem loading it meets. `zest config unset`, `add` and `remove`, `zest key login`, `zest acp setup`, every setting saved in a session, `/allowlist-defaults` and an always-allow answer at an approval prompt give the same warning; `add` and `remove`, and a provider or a model chosen in a session, still need a file that loads. A new provider is then written also beside an `explore.model` it doesn't have. A new value that is itself wrong is refused as ever, and so is any change to a file that isn't valid TOML or whose `schema_version` isn't 1.

**What you edit by hand.** A key written as a dotted key (`model.id = ...` at the top), inside an inline table (`agent = { max_turns = 5 }`), or in a table written with dotted keys, is refused with exit code 2 and a message to edit it by hand.

### A model of another provider

`zest config set` writes only the key you name, so after a change of `provider.name`, `model.id` can still name a model of the provider before, and the first request then fails with `model not available`. When you set `model.id`, or set or unset `provider.name`, and Zest's built-in lists give the model to another provider, it saves the change, exits 0 and warns on stderr:

```text
warning: model.id is "claude-opus-5-6", a model of Anthropic, but the provider is OpenAI; run zest config unset model.id to use OpenAI's default model
```

With Ollama, which has no default model, the warning says to set `model.id` to an installed one. The warning comes also while another key of the file is wrong, beside the one that names that key, but not while `provider.name` is itself no provider Zest has. A model that is on no built-in list brings no warning, and neither does a model of Grok, OpenRouter or Vercel AI Gateway while you use another one of these three, Ollama or your ChatGPT plan, since their lists are longer than what Zest has built in. `/settings` removes such a `model.id` when you choose another provider, and shows the same warning when you choose the provider already in use.

## Removing a key with `zest config unset`

```sh
zest config unset model.id
```

It takes the keys `zest config set` takes and refuses the same ones, with exit code 2. It removes the key's line, comment included, under the same lock and with the same atomic write, keeping every other byte, the table's header included, so the default (or the environment's value, such as `ANTHROPIC_BASE_URL`) applies again, and prints `Removed <key> from <path>.` A key that isn't in the file, or no file at all, leaves everything as it is, creates no file, prints `<key> isn't set in <path>, so nothing was written.` and exits 0. The file without the key must pass every check loading makes, and when `provider.name` goes, its `explore.model` must be a model of the provider it then has, with the exception `zest config set` makes, or nothing is written and it exits 2. A key written as a dotted key or inside an inline table is refused as `zest config set` refuses it.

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

They take the list keys: `permissions.allow`, `permissions.deny` and `permissions.ask`, whose entry is a rule, and `hooks`, `tools`, `permissions.allow_mcp_tools`, `permissions.allow_extension_tools` and `mcp.servers`, whose entry is one TOML inline table holding the keys of one entry as its page lists them. `zest permissions add` and `remove` ([Commands](commands.md)) do the same for the three rule lists; `zest permissions add mcp <server>__<tool>` allows an MCP tool by its name and reads the fingerprint from the server.

- **A rule** is a command's words, such as `npm test`, which becomes the exact entry `["npm", "test"]`, or words ending in `*`, such as `npm *`, which becomes the prefix entry `{ prefix = ["npm"] }`. Each word must be plain, as in [the allowlist](#the-allowlist): no quotes, spaces or shell characters.
- **An `mcp.servers` entry** also holds `name = "…"`, the server's name, which becomes its table, `[mcp.servers.<name>]`. A server starts in your home folder unless its `cwd` names another, never in the project, so give `command` and any folder in `args` as full paths ([MCP](mcp.md)).
- **`zest config add`** writes a rule at the end of its array, creating the array in `[permissions]`, or the table, when there is none; a hook, tool or server goes at the end of the file as a `[[hooks]]`, `[[tools]]` or `[mcp.servers.<name>]` table, with its keys in the order given. It prints `Added <entry> to <key> in <path>.`, where a rule reads as you typed it, such as `npm *`, and a hook shows its timeout too. An entry the list already holds, a tool or server whose name is taken, or an MCP tool already allowed is refused.
- **`zest config remove`** takes a rule as `zest config add` takes it, the name of a command tool, server, MCP tool or extension tool, or an entry's number as `zest config show` lists it, counting from 1; a hook has no name, so it takes only its number. It removes the entry, with its `[[hooks]]`, `[[tools]]` or `[mcp.servers.<name>]` table and the comment lines just above the next table, and prints `Removed <entry> from <key> in <path>.`
- Both write under the same lock and with the same atomic write as `zest config set`, keeping every other byte. The new file must pass every check loading makes and hold exactly the changed list, or nothing is written and they exit 2 with the problem; so do an unknown key, a key that holds one value, an entry that isn't one inline table, and an entry that isn't there. `telemetry.headers` is refused: its values are secrets, so you edit them by hand and they never land in your shell history.
- With autopilot on, the model running one of them through `bash`, on any key, still asks ([Commands](commands.md#zest-commands-that-change-zests-rules)).

A running session reads its rules from the file again only on `/reload`, as for a change made by hand.

## The allowlist

Each entry is either an **exact** argument vector, `["git", "status", "--porcelain"]`, which matches only that command, or a **prefix**, `{ prefix = ["ls"] }`, which matches the command followed by any more literal words. Every word is a non-empty string with no whitespace, quotes, control characters or any of `` $ ` \ * ? [ ] { } ~ ; | & < > ( ) # ``.

A `bash` call runs without asking only when Zest's shell parser reads it as exactly one simple command: no `;`, `&&`, `||`, `|`, `&`, newline, comment, redirection, variable assignment, subshell, group, `if`, `for`, `case` or function, and every word a single unquoted literal with none of the characters above. Its words must then equal an exact entry, or start with all of a prefix entry's words (whole words; matching is case-sensitive). Anything else asks, and so does a command the parser can't read. A quoted word, such as `touch "a b"`, never matches.

Allowlisted calls also run without a terminal, so a `--print` run whose calls were all allowlisted exits 0. In `--output jsonl` their `decision` has `source: "allowlist"` and the matching entry, as you type it for `zest permissions add`, as `detail`, such as `npm test` or `npm *`.

At a command's approval prompt, `a` (always allow) offers the exact entry for that command, such as `go test`, `p` shortens it to a prefix entry one word at a time, such as `go test *` and then `go *`, and `y` writes it. `p` goes back to the exact entry instead of offering a prefix that:

- would also cover a [command that always asks](commands.md#commands-that-always-ask), such as `git` (which covers `git push`), also behind such a program, as in `env git *`, or `touch` when `permissions.ask` holds a `touch` entry;
- ends in a program that runs another, with no command after it, such as `env FOO=1 *`, `nice -n 5 *`, `stdbuf -o0 *` or `watch *`, since the command to run is then open. That holds for every one [the deny list](#the-deny-list) looks through; for `tmux`, `screen`, `parallel`, `gdb` and `lldb`, whose words can hold a command anywhere, `p` offers no prefix at all;
- leaves open which git setting it changes, or names one outside the sections `advice`, `branch`, `color`, `column`, `commit`, `fetch`, `pull`, `push`, `rerere`, `status` and `user`, such as `git config *`, `git config core.hooksPath *` or `git config gc.auto *`. `git config user.name *` and `git config --get *` are offered;
- reaches a shell, `eval`, `find` or a git command that can be given a command to run (`git submodule foreach`, `git bisect run`, `git rebase`), such as `bash *`, `sh -c *` or `git rebase *`. So `bash -c pwd` offers only its exact entry;
- names only one of the programs [below](#programs-p-never-leaves-alone), which could then delete, write or send any file, with or without options and also behind a wrapper such as `env`, such as `rm *`, `rm -rf *`, `cp *`, `sed -i *` or `curl -s *`.

An entry you write yourself, such as `{ prefix = ["rm"] }`, isn't held to this. `/allowlist-defaults` offers `ls *`, `pwd` and `git status --porcelain`.

Zest writes the file atomically under a lock: it takes an advisory `flock` on a lock file beside it, named after it with `.lock` added (`config.toml.lock`; beside the real file when the path is a symbolic link), reads the file again, adds the entries and renames the new file into place, so two Zest processes adding entries at once both keep theirs. If another process still holds the lock after 10 seconds, nothing is added and the warning says the file is locked; at an approval prompt the command still runs once. The lock file is left in place, empty. Zest keeps the file's mode (0600 for a new file) and every byte outside the `allow` array, comments included, adds each entry on its own line at the end of the array, and loads the file again before using it.

### Programs p never leaves alone

`p` stops before a prefix with nothing but one of these programs and its options:

- the ones that delete: `rm`, `rmdir`, `unlink`, `shred`, `trash` and `srm`
- the writers [autopilot](commands.md#autopilot) looks for: `tee`, `cp`, `mv`, `install`, `link`, `ln`, `rsync`, `ditto`, `truncate`, `touch`, `dd`, `patch`, `sort`, `sed`, `awk`, `tar`, `bsdtar`, `pax`, `cpio`, `unzip`, `plutil`, `curl`, `wget`, `scp`, `zip`, `gpg`, `gpg2`, `base64`, `openssl`, `shuf`, `uniq`, `xxd`, `sqlite3`, `script`, `sponge`, the editors `ed`, `ex`, `vi`, `vim` and `nvim`, the compressors `gzip`, `gunzip`, `bzip2`, `bunzip2`, `xz`, `unxz`, `lzma`, `unlzma`, `pigz`, `unpigz`, `compress`, `uncompress`, `zstd`, `zstdmt`, `unzstd`, `lz4`, `unlz4` and `brotli`, the formatters `autopep8`, `black`, `clang-format`, `isort`, `ruff`, `shfmt` and `yapf`, and `dos2unix`, `unix2dos`, `mac2unix` and `unix2mac`
- others that change files or who may use them: `emacs`, `chmod`, `chown`, `chgrp` and `mkfs`, also as `mkfs.ext4` and the like
- the ones that send files or connect: `sftp`, `ssh`, `nc`, `ncat`, `netcat`, `socat`, `ftp`, `lftp`, `rclone`, `gsutil` and `telnet`
- the ones that publish or change the cloud: `npm`, `pnpm`, `yarn`, `cargo`, `docker`, `terraform`, `tofu`, `kubectl`, `helm`, `gh`, `aws`, `gcloud` and `az`
- the ones that run any code or package: `source` and `.`, `python`, `node`, `perl`, `ruby`, `php`, `deno`, `bun`, `pipx`, `osascript`, `java`, `lua`, `luajit`, `npx`, `pnpx`, `bunx`, `uvx`, and `uv`, `poetry`, `bundle` and `direnv`, also as `uv run`, `poetry run`, `bundle exec` and `direnv exec`; a version in the name of an interpreter, such as `python3.12` or `lua5.4`, changes nothing

A prefix that names more is offered, though it covers whatever follows: `rm build *` also covers `rm build ~/notes`, and `vim -c wq *` any file. Apart from these and the prefixes above, a program is offered by its name alone: one that only reads, such as `cat` or `grep`, which then reads any file you can read, and one Zest has no rule for, such as the formatters `gofmt` and `prettier`.

## The allowlist is a convenience, not a security boundary

An allowlisted command runs with your permissions and no review. Known traps:

- `git` commands can run programs set in the repository's `.git/config`, such as `core.fsmonitor`, `core.pager` and `diff.external`; `git status` runs `core.fsmonitor`. Zest checks the repository's config and turns some of these off before an allowlisted `git` command runs ([below](#allowlisted-git-commands)), but not for a command that points git at another repository.
- `find -exec` and `rg --pre` run commands.
- A project's own scripts and test runners (`go test`, `make`, `npm test`) run project code.
- An entry's first word names a program that `bash` finds on `PATH`, so a project folder on `PATH` (an activated `.venv/bin`, `node_modules/.bin`, direnv's `PATH_add`) can turn an allowlisted `ls` into the project's own program. Zest checks for that ([below](#a-program-the-project-supplies)), but not everywhere.
- `git log --output=<file>` and `git diff --output=<file>` write any file you can write, and `--ext-diff` runs a configured program, all with literal words.
- With autopilot on, the model can write the files that allowlisted commands then run, such as a `Makefile` or `package.json`, without asking, and the next allowlisted `make` runs what it wrote. Only [autopilot's short list](commands.md#autopilot) asks, so keep autopilot off, or use `--isolate`, in a project where that matters. Without autopilot every edit asks, and an edit of a [protected path](#protected-paths) asks on its own.
- Zest refuses to turn autopilot on when the session root is your home folder or holds it, compared by path and by file identity, since autopilot would then cover files such as `~/.gitconfig`, `~/.ssh/config` and shell startup files: `--autopilot` stops with exit code 2 before anything is sent, `agent.autopilot = true` starts the session with autopilot off and a notice that says why, and Shift+Tab and `/autopilot on` say to start Zest in a project folder. Everything still works there, with a prompt each.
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

Without autopilot, an edit of a protected path asks on its own, never in a [batch](commands.md#at-an-approval-prompt), with `asks: a protected path` as its reason. With autopilot on, most of them are written without asking; only [autopilot's short list](commands.md#autopilot) asks.

These are protected in any folder of the project:

- **Git:** `.git`, the folders a `.git` file points to, and any other folder that is a git folder, holding `HEAD`, `objects` and `refs`; also `.github/workflows/`, `.husky` and `.pre-commit-config.yaml`.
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

A `bash` call, or a [command tool](command-tools.md) call, is refused without running when any simple command in it matches an entry. Unlike the allowlist, which needs the whole call to be one simple command, Zest's shell parser reads every command in the call: each side of a pipeline, each command of a `;`, `&&` or `||` list, subshells, groups, the bodies of `if`, `for`, `while`, `case` and functions, and command substitutions, `$(...)` and backticks, inside double quotes too. A word holding an expansion, such as `$HOME`, matches no entry word, though a prefix entry still matches the words before it. A call the parser can't read isn't checked.

It also follows each command into the commands it runs, and checks each of those the same way:

- Leading wrappers, repeated and nested, with their options: `sudo`, `doas`, `pkexec`, `run0`, `env` (with its `NAME=value` words and `env -`), `command`, `builtin`, `exec`, `nohup`, `nice`, `time`, `timeout` (with its duration), `xargs`, `uv run`, `poetry run`, `setsid`, `stdbuf`, `caffeinate`, `watch`, `script`, `flock`, `chroot`, `busybox`, `toybox`, `xcrun`, `bundle exec`, `direnv exec`, `systemd-run`, `unshare`, `nsenter`, `strace`, `sandbox-exec`, `sshpass` and macOS's `arch`, and zsh's `noglob`, `nocorrect`, `repeat` and `-`. So `sudo rm -rf x` matches `{ prefix = ["rm"] }`, and `env FOO=1 git push` and `sudo -u root nice -n 5 git push` match `{ prefix = ["git", "push"] }`. When a wrapper has an option Zest doesn't know, it can't tell whether the option takes a value, so it checks both the next word and the one after it as the command. `command -v` and `command -V` only look a program up, so the name after them isn't checked.
- A program written as a path is compared by its last part, in the call and in the entry: `/usr/bin/git push` and `./git push` match `{ prefix = ["git", "push"] }`, and an entry `["/usr/bin/git", "push"]` matches `git push`.
- The program is compared the way a case-insensitive file system, such as macOS's, finds it: without letter case, invisible format characters or a ligature letter, and without a trailing `.exe`, which WSL runs as a Windows program, and a GNU tool under its Homebrew name counts as the tool: `grm`, `gfind`, `gchmod`, `gsed`, `gawk`, `gtar`, `gmake` and the others of GNU's coreutils, findutils and the like. Any other program whose name starts with a `g` is its own, such as `gping`, `gvim` or `gdu`, which is also a disk browser's name. So `RM -rf x` matches `{ prefix = ["rm"] }` and `git.exe push` matches `{ prefix = ["git", "push"] }`. The wrappers, shells, `find` and `eval` below are recognized the same way, so `ENV rm x`, `Bash -c 'rm x'` and `Find . -exec rm {} \;` are followed too. The words after the program are compared exactly.
- The string after `-c` of `bash`, `sh`, `zsh`, `dash`, `ash`, `hush`, `ksh`, `fish`, `csh` and `tcsh`, other options before it included (`bash -e -o pipefail -c '...'`, `zsh -lc '...'`), and of fish's `-C`, `--command` and `--init-command`, is read with the same parser, bash's, and every command in it is checked; a string only fish or csh can read isn't. So are `eval`'s words joined by spaces, as `eval` joins them, the string `env -S` splits, the text `trap` keeps for later, `mapfile -C`'s, the string `script` or `flock` takes with `-c`, the words `watch` gives to a shell, and what an alias set in the same call stands for. A variable among the words doesn't hide the rest: `eval rm $X`, `eval "rm $X"` and `bash -c "rm $X"` are refused for `rm`.
- The command `find` runs with `-exec`, `-execdir`, `-ok` or `-okdir`, up to the `;` or `{} +` that ends it: `find . -exec rm {} \;` matches `{ prefix = ["rm"] }`.

A shell string inside a shell string is read too, up to 4 deep, so `bash -c "bash -c 'git push'"` is refused. A call holding a shell string nested deeper than that is refused whatever it would run, since Zest doesn't read that far: it shows as `denied (deny-rule): more than 4 nested shell strings`, and the model is told `Not run (denied): the command nests more than 4 shell strings (bash -c, sh -c, eval), deeper than permissions.deny checks, so it never ran.` A call too long or too nested for Zest to check within a fixed amount of work is refused too: it shows as `denied (deny-rule): a command too long or too nested to check`, and the model is told to split it. A shell string the parser can't read isn't checked, like a call it can't read. The allowlist does none of this: `env ls` asks even when `{ prefix = ["ls"] }` is allowlisted.

The deny list comes before everything else that decides a call: `--isolate`, autopilot, an answer given to several calls together, the allowlist and the approval prompt. A refused call never shows a prompt, so nothing typed there can run it; when you press `b` for several calls, a refused one isn't among them and is refused at its turn. It shows as `denied (deny-rule): <entry>`. The journal's `approval_resolved` record and the `decision` in `--output jsonl` have `source: "deny-rule"` with the entry as `detail` (or `more than 4 nested shell strings` or `a command too long or too nested to check`), and the call's result is `not_run` with reason `denied`. The model is told `Not run (denied): the user's rule <entry> in permissions.deny refused this command, so it never ran.` A refused call doesn't change the exit code. `/reload` applies a changed list from the next request. MCP tool calls aren't covered: a tool you leave out of `permissions.allow_mcp_tools` asks each time.

### The deny list is a safety net, not a security boundary

It stops a command the model writes out, such as a `git push` you never want made, also behind the wrappers and inside the shell strings above. It misses the same command when:

- another command does the same work: an entry for `git push` doesn't cover `git send-pack`, `git subtree push` or `git lfs push`, so give each its own entry;
- it runs from a file or from another program's own settings: a script, a `Makefile` target, a `git` alias, a hook, or a heredoc or pipe fed to a shell (`bash <<EOF`, `echo "git push" | sh`);
- `bash` itself runs a string later: an alias your shell's own files set, `PS4` while tracing with `-x`, or a nested shell's `BASH_ENV`;
- another program runs it that Zest doesn't follow: `ssh`, `tmux`, `screen`, `parallel`, a debugger such as `gdb`, a shell not named above, `sqlite3` with `.shell`, `.system` or `-init`, `awk` with `system()`, `vim` with `:!`, and the rest;
- its words come from an expansion: `$GIT push`, `git $(echo push)`, `eval "$CMD"`, `bash -c "$CMD"`;
- it is spelled another way: a symbolic link to `git` under another name, or another program's option before its subcommand, such as `npm --prefix . publish` against `{ prefix = ["npm", "publish"] }`. For `git` alone, Zest skips the options before the subcommand, so `git -C . push` and `git -c key=value push` match `{ prefix = ["git", "push"] }`;
- `xargs` adds the words from its input, so `xargs rm` matches `{ prefix = ["rm"] }` but not an exact entry such as `["rm", "-rf", "build"]`.

Quotes and backslashes don't hide a word: `g"it" 'push'` and `g\it push` still match. It can also err the other way: when a wrapper has an option Zest doesn't know, a word that would be the option's value is checked as a command too, so such a call can be refused although it would never run the denied program.

To contain what commands can do, use `--isolate` ([isolation.md](isolation.md)) or read each command at its prompt.

## The ask list

`permissions.ask` lists commands that still ask while [autopilot](commands.md#autopilot) is on, on top of the few autopilot always asks for. It is empty by default, so autopilot runs every other command. Its entries are written like the deny list's and checked the same way: against every part of the call, behind the same wrappers and inside the same shell strings, up to 4 deep.

```toml
[permissions]
ask = [
  { prefix = ["docker"] },
  ["npm", "publish"],
]
```

A matching call shows its prompt with `autopilot asks: <entry> is on your ask list (permissions.ask)`; with `--print` and no terminal it doesn't run, and Zest exits 3. With autopilot off every command asks anyway, so the list changes nothing then. An allowlisted command still runs without asking, since the allowlist is your own yes. `/reload` reads the list again. It misses a command in the same ways [the deny list](#the-deny-list-is-a-safety-net-not-a-security-boundary) does, so it's a convenience, not a boundary.

## Allowlisted git commands

Before the allowlist lets a command whose first word is `git` (or a path ending in `/git`, compared like the deny list's program, so `Git` and `git.exe` count too) run without asking, Zest lists the keys of the repository's own git config: the repository git finds from the session root, its `.git/config`, a worktree's `config.worktree` and every file they include, as `git config --list --show-scope` reports them in the `local` and `worktree` scopes. It lists them the same way in every populated submodule, nested ones included, and in any repository the index holds as a submodule, since `git status` looks inside each and runs the filters its config names. Zest reads them only with a `git` the project can't supply: when `PATH` finds `git` inside the session root or the git repository that holds it, or has an empty or relative entry ahead of it, it runs no git and the list counts as unread. When a key there is outside the list below, or the list can't be read, the command asks instead. The prompt names up to five of the keys, or says why the list couldn't be read, and doesn't offer always allow, since the command is already on the allowlist. Without a terminal the call is denied as `no-approval-channel`, with the same reason in its detail.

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

Every request to Anthropic asks the API to compact the conversation once its input reaches `context.compact_at_tokens`: the API replaces the older turns with a summary it writes, and Zest keeps the summary block in the journal and sends it back unchanged. From then on each request starts at the newest summary block and leaves out the messages before it, which the API would drop anyway, so requests stop growing across compactions; the journal still keeps every message. In the interactive session, `/compact` asks for a summary at once, and `/compact <focus>` adds your text to the summary's instructions for that compaction. When a summary Zest asked for is longer than the messages it replaces, as after a very short conversation, a line says so with both sizes, estimated at about 4 characters a token. A compaction that comes back without a summary changes nothing: the API ignores such a block, so an automatic one leaves the reply as it came, its tool calls run, and Zest warns that the compaction came back without a summary and goes on with the conversation uncompacted; the API tries again on a later request. A summary that is empty, or holds only white space and characters that show nothing, such as a zero-width space, counts as none; Zest leaves its block out of later requests, since the API would drop the messages before it.

With Anthropic, after `/compact` every request starts with the signed summary block, and the API can't compact a request that carries one by itself. So while `context.compaction` is `"auto"`, Zest compacts such a conversation on demand when it fills up again: once the next request would reach `context.compact_at_tokens`, Zest sends the same compaction request `/compact` sends before it, between tool calls too, and that next request starts at the new block. The next request's size is the last reply's input tokens (cached ones included) plus its output tokens, plus an estimate of what was added since, such as tool results, at about 4 characters a token and 1,600 tokens an image. It records the compaction in the journal like `/compact` and says so in one line (on stderr under `--print`). A compaction that comes back without a summary is recorded as failed; that and a compaction request that fails outright are shown as a warning, and the conversation goes on uncompacted. Zest tries again after the next reply that reaches the trigger.

Besides continuing the task, the summary is asked to keep what summaries tend to drop: the results of commands and tests with their numbers and error messages, each cause found and decision made with its reason, the approaches tried or rejected and why, the absolute paths of the files created, changed or saved, how you asked for the work to be done, in your words, the ID and command of each [background shell](background-shells.md) still running, and the last open question the model asked you, word for word, with any numbered options and their numbers. It is asked for a fixed layout (Goal, How the user asked for the work to be done, Done, In progress, Background shells, Next steps, Decisions, Open questions, Gotchas, Workspace) and to start with a line saying it should be checked against the files and git, which win where they differ.

When a compaction comes in the middle of a run, the message Zest sends again after it also holds your message that started the run, word for word, in a `<current-request>` block, so its exact wording survives the summary.

A summary can leave out the `AGENTS.md` files and the [skills](skills.md) list that a session's first message holds, and the instruction files of folders below the session root sent with tool results ([Getting started](../guides/getting-started.md)). So after every compaction, automatic or `/compact`, the next message Zest sends holds them again: the top-level files as read when the session started or was resumed, then each subfolder block as it was first sent, with the same caps and framing: in front of your next prompt, or, when the compaction came in the middle of a run, as a message of its own right after the tool results or a hook's output, or right after the new block when Zest compacted on demand between tool calls. The journal keeps them as sent; a resumed session and `/export` show your prompts without them. A session resumed after a compaction but before they were sent again sends them with its next prompt.

With `context.compaction = "off"`, Zest never compacts by itself; `/compact` still works. A request to Anthropic whose history already holds an automatic compaction block from earlier in the session still asks for it, since the API needs that sent with the block.

Both ways of compacting are beta features of Anthropic's API. When an endpoint, such as a gateway behind `ANTHROPIC_BASE_URL`, answers HTTP 400 because it doesn't accept the compaction request, Zest sends that request once more without it, stops asking for compaction for the rest of the process, and says so when the conversation reaches the context limit.

While `context.compaction` is `"auto"`, Zest also compacts on demand, with or without a `/compact` block, before a request that would leave less room in the model's context window than `model.max_output_tokens`, or whose images since the last compaction add up to 16 MiB, below the smallest request size any platform the API runs on accepts: the automatic edit can't help a request that doesn't fit. What every request sends again, the system prompt, the tool definitions (the MCP toolbox included) and the `AGENTS.md` and skills blocks, is never compacted. When it takes about half of the size at which the conversation compacts or more, counted at about 4 characters a token, Zest says so once, at a session's first prompt, since the conversation would compact on almost every turn; offer fewer or shorter [command tools](command-tools.md) and skills, or raise `context.compact_at_tokens`; MCP tools add only the [toolbox](mcp.md#tools), whatever their number. With `claude-haiku-5-5`, whose prompts over 100,000 tokens cost five times as much, the trigger is at most 100,000 tokens, whatever `context.compact_at_tokens` says; with another provider it is always below the context Zest counts for the model, such as 272,000 tokens for [OpenAI](openai.md#how-it-differs-from-anthropic)'s.

A prompt that can't fit in the model's context window even after compaction, because by Zest's estimate (about 4 characters a token, 1,600 tokens an image) it and what every request sends again, the system prompt, the tool definitions and the `AGENTS.md` and skills blocks, add up to more than the window, is never sent: the error names its estimated size and the window. In the interactive session the prompt stays in the input box; `--print` exits with code 2, and an editor's `session/prompt` gets error `-32602`. Nothing is sent, journaled or counted, and no session is saved for a `--print` run. There is no separate limit on a paste: this check covers it. The estimate can be lower than the API's count, so a prompt it lets through can still be too long.

A request whose conversation is already longer than the model's context window gets an error from the API (HTTP 400 "prompt is too long", OpenAI's `context_length_exceeded`, Google's `input token count exceeds the maximum`, or OpenAI's "string too long" for a single text over 10 MiB), and one larger than the API accepts gets HTTP 413. Zest ends such a run as `context_limit` (exit code 5), with the API's message, and points at `/compact` and `/new`; `/retry` would send the same request, so it refuses and says the same. A compaction request has to fit the window too, so when the whole conversation doesn't, `/compact` (and the compaction Zest sends by itself) compacts only the older messages, from the oldest, ending where no tool call waits for its result: it leaves out first the newest message that can go, then more, doubling, until a request fits. It says how many newest messages it left out: the model no longer sees them, and the journal keeps them.

## Session notes

The model keeps notes for each session with the `notes` tool, which replaces the whole notes each time and never asks, since it only writes the session's own `<id>.notes.md` in the sessions folder ([Files](files.md)). The tool asks the model to keep apart what you agreed, what was only suggested or assumed, the open questions, what is done (with its evidence), the next steps, the gotchas and the files that matter. It asks it to quote your words exactly, never corrected for typos or speech-to-text, beside what it took them to mean, and to ask you instead of recording an agreement when its reading of your words is a guess.

Each agreement is one line with a number of its own, such as `- A3: Indent with two spaces. "spaces not tabs"`. Zest keeps those lines: it refuses notes that leave out an agreed entry or change its words, and the refusal names the entry, so the model sends them again. When an agreement changes, the new version gets the next number, and the old line moves, word for word, to the replaced agreements as `- A1 (replaced by A3): …`; what replaced an entry can't change either. Zest reads only lines that start with `- A` and a number, so headings and the order of lines are free. The agreed entries may take up to 16,000 characters, and the rest of the notes up to 16,000 more; notes over either limit are refused with it named. Agreed entries can't be shortened, so once they fill their limit the model is told to record no more agreements and tell you.

The notes are sent to the model again, in a `<session-notes>` block framed as the model's own record to check against the files and git, not as instructions: after every compaction, automatic or `/compact`, with the `AGENTS.md` files and the skills list, and with the first prompt of a resumed session. Once the next request reaches 85% of the size at which the conversation compacts, Zest tells the model once, after the tool results, that the conversation will be compacted soon and to update its notes first; never with a prompt before the model has replied to it, and when the request carrying the reminder fails, the reminder is taken back, so it isn't journaled and is sent again with the next tool results. It tells it again only after the next compaction. `/notes` shows the notes in the interactive session, and deleting a session deletes them. A resumed session, `/export` and the prompt history show your prompts without these blocks.

## Desktop notifications

In the interactive session, Zest lets you know when it needs you: when an approval prompt appears, when an extension asks you a question, and when a run ends and Zest waits for your next prompt. It writes an escape code to the terminal, and the terminal shows the notification; Zest runs no program for it. The text is always `Zest needs your approval`, `An extension has a question for you` or `Zest finished`, with no command, path or model text, since a notification can show on a locked screen. `--print` and `--output jsonl` never notify.

With `ui.notify = "auto"`, Zest picks the code from the terminal it recognizes by its environment variables:

| Terminal | Recognized by | Code |
|---|---|---|
| kitty | `TERM=xterm-kitty` or `KITTY_WINDOW_ID` | OSC 99 |
| Ghostty | `TERM_PROGRAM=ghostty`, `TERM=xterm-ghostty` or `GHOSTTY_RESOURCES_DIR` | OSC 777 |
| foot | `TERM=foot` or `TERM=foot-*` | OSC 777 |
| iTerm2 | `TERM_PROGRAM=iTerm.app` | OSC 9 |
| WezTerm | `TERM_PROGRAM=WezTerm` | OSC 9 |

Any other terminal gets the bell, which most terminals turn into a sound, a flashing window or a bouncing dock icon. So does Zest inside tmux or screen (`TMUX` set, or `TERM` starting with `tmux` or `screen`), which don't pass these codes on, whatever terminal they run in. Over SSH, only the variables the connection carries count, usually `TERM` alone.

Zest also asks the terminal to report when its window gains or loses focus. Once the terminal has reported it, Zest notifies only while the window doesn't have focus; a terminal that never reports it gets every notification. Zest turns that reporting off again when it exits, with the other terminal modes it sets, also when it is forced to quit or recovers from a crash. A run you stop with Ctrl+C doesn't notify, and neither does a run that ends with a queued prompt to send next. `ui.notify = "off"` doesn't ask for focus reports either, so the input's cursor then stays visible while the window is out of focus.

The Notifications row of `/settings` chooses `auto`, `bell` or `off`, applies it at once and saves it as `ui.notify`, or keeps it for this session only ([Session-only or saved](commands.md#session-only-or-saved)). `/reload` applies a `ui.notify` that `zest config set` or a hand edit changed at once too. Turning it off turns focus reporting off straight away, and turning it on again turns focus reporting back on.
