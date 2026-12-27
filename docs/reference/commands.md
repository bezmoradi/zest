# Commands

Every command, flag and slash command in Zest, as `zest --help`, each subcommand's `--help` and `/help` in the session list them.

```text
zest [flags] [prompt]       open the interactive session, or run once with --print
zest config show|path|check show, locate or check the config file
zest config get <key>          print the effective value of one key
zest config set <key> <value>  set one key in the config file
zest config unset <key>        remove one key from the config file
zest config add|remove <list-key> <entry>  add or remove one entry of a list key
zest permissions list       list the permission rules and allowed tools
zest permissions add|remove <list> <rule|tool>  add or remove one
zest key set|login|logout|status|rm  store, check or remove the API key, or sign in
zest sessions list|rm <id>  list or delete saved sessions
zest extension add|pin|on|off|clear|remove|list  add, trust, turn on or off, empty, remove or list WebAssembly extensions
zest mcp list|login|logout  list MCP servers and their tools, or sign in to a remote one
zest acp                    serve an editor over the Agent Client Protocol, version 2
zest acp setup              set up the API key or a sign-in, and the model, for an editor
zest update                 replace this zest with the newest release, if there is one
zest version                print Zest's version; zest --version does the same
zest help [command]         print help for a command; --help or -h works on every command too
```

A subcommand given arguments it doesn't take exits with code 2 and says what it takes, such as `zest: zest sessions rm takes the ID of one session` or `zest: zest version takes no arguments`.

## `zest`

```text
zest [flags] [prompt]
```

Without `--print`, `zest` opens the interactive session in the current folder, and sends `prompt` at once if you give one. It exits with code 2 unless it has:

- a terminal on standard input and output that can move the cursor: `TERM` set and not `dumb`, so not Emacs' `M-x shell`;
- a UTF-8 locale: `LC_ALL`, `LC_CTYPE` or `LANG` naming no character set, or UTF-8.

When no API key is set up yet, it first opens the [welcome screen](#the-welcome-screen), unless `key_source` names a source Zest can't store a key in.

With `--print`, it runs one request and exits. Where the request comes from:

- **Arguments only:** the arguments joined by spaces.
- **Standard input only:** all of it, up to 1 MiB. Zest waits for it without a limit.
- **Both,** as in `git diff | zest --print "write a commit message"`: the arguments, a blank line, then standard input to its end (up to 1 MiB, UTF-8 text). Zest says how much on stderr (`zest: added 45 bytes from stdin to the prompt`). Input that holds only blank lines adds nothing. When no byte arrives within 3 seconds, Zest says `zest: no input arrived on stdin within 3 s; sending the prompt alone` and sends the arguments alone. Once input starts, it waits for its end, however slowly it comes.

A prompt that starts with one of Zest's own commands is refused with exit code 2, except [`/review`](review.md#with---print), which runs a review: `zest --print "/review"`, and [`/agent <name> <task>`](agent.md#with---print), which runs one of your agents.

Flags count only before the first prompt word; everything from it on is prompt text. A word there that is exactly the long form of one of these flags, alone or as `--flag=value`, is refused with exit code 2 before anything is sent, as in `zest --print "fix it" --effort high`: put the flag before the prompt. The short `-p` and `-h` are sent as text. To write about a flag, quote the prompt, as in `zest -p "explain what --model does"`, or put `--` before it, as in `zest -p -- explain --model`. `zest version`, `zest config` and the other commands below take their flags anywhere.

A single word that is a slip in the name of `config`, `update`, `version`, `sessions`, `permissions` or `extension` opens no session. Zest refuses it with exit code 2 and `zest: unknown command "…"; did you mean "permissions"?`. The same goes for such a word before one of that command's subcommands, as in `zest permission add …`. Any longer prompt is sent, such as `zest permission denied on build, fix it`, and so is a single word with `--print`. A slip in a subcommand's name is refused with the subcommands there are and the one it almost spells: `zest: zest sessions takes list or rm <id>; did you mean "zest sessions list"?`. A mistyped flag or help topic is refused with the one it almost spells.

| Flag | What it does |
|---|---|
| `-p`, `--print` | Run once, without the full-screen UI. The final answer goes to stdout, actions and their results to stderr: an edit shows as `✎ src/main.go` with `edited · 3 lines added, 1 removed` or `created · 12 lines` under it, and a file outside the folder Zest runs in with its full path. [Who approves](#approvals-with---print) |
| `--output text\|jsonl` | With `--print` only. `text` (the default) prints the final answer; `jsonl` writes the run as JSON Lines on stdout ([JSONL output](jsonl.md)). |
| `--autopilot` | Start with [autopilot](#autopilot) on. **The model can then run most commands as you: never use it on input you don't control.** Refused with exit code 2 when the session root is your home folder or holds it. `agent.autopilot = true` in the [config file](config.md) does the same for every start; `--autopilot=false` overrides it. |
| `--read-only` | Start in [read-only mode](#read-only-mode), also with `--print` and `zest acp`. `agent.read_only = true` in the [config file](config.md) does the same for every start; `--read-only=false` overrides it. |
| `--isolate` | Run each `bash` command without asking, in a new Docker or Podman container that sees only this folder and has no network ([Container isolation](isolation.md)). `shell.runner = "container"` in the config file does the same; `--isolate=false` overrides it. |
| `--clean` | Start without skills, agents, hooks, MCP servers, command tools and extensions, to find out whether [one of them causes a problem](#starting-with---clean). |
| `--trace` | Write a debugging trace of each session to `logs/trace-<session-id>.jsonl` in Zest's state folder. It holds file contents and command output like the session journal, never the API key ([The trace file](trace.md)). |
| `--effort <level>` | The effort level every request asks for: `low`, `medium`, `high`, `xhigh` or `max`; with Google Gemini `minimal`, `low`, `medium`, `high` or `xhigh`, and with Grok `low`, `medium`, `high` or `xhigh`. It overrides the provider's `effort` in the config file. A level the model doesn't have is refused before anything is sent where Zest knows the model's levels, else by the API. |
| `--image <file>` | With `--print` only; repeat it for more. Attach this PNG, JPEG, GIF or WebP image to the prompt ([Images](images.md)). |
| `--model <id>` | The model for a new session, instead of `model.id` from the config file. With `--resume` or `--continue` it [switches the session's model](#resuming-from-the-command-line). |
| `--resume <id>` | [Resume](#resuming-from-the-command-line) the session with this ID. `zest sessions list` shows the IDs. |
| `--continue` | Resume the latest session for the current folder. Can't be used with `--resume`. |
| `--config <path>` | Use this config file instead of `config.toml` in Zest's config folder. Works with every command. A file that doesn't exist is an error, except for `zest config set`, which creates it, and `zest config unset` and `path`. |
| `-h`, `--help` | Print help. |
| `--version` | Print Zest's version, the same line as `zest version`. |

A wrong value for `--effort`, `--image` or `--model`, an empty one included, is refused with exit code 2 before anything is sent. `--autopilot` is never read from the environment.

### Approvals with `--print`

[Zest in a pipeline](../guides/pipeline.md) has a script to start from for CI.

Approval prompts go to the controlling terminal. Without one, or when Zest runs in the terminal's background, as with `&` or in a script under `timeout` without `--foreground`, calls that need approval are denied. While a prompt, or an [extension](extensions.md)'s question, waits for your answer and stderr isn't a terminal, such as a log file, stderr gets the line `zest: waiting for your answer on the terminal`.

### Resuming from the command line

- A resumed session continues with the model it last used. `--model` with a different one switches it, as `/model <id>` would, says so and records the switch. `model.id` in the config file never changes a resumed session, and `--model` doesn't apply to a session you open later with `/resume`.
- A session keeps the runner its commands started with. Resuming a local session with `--isolate` or `shell.runner = "container"`, or an isolated one without it, is refused with exit code 2.
- A session saved in another [journal version](journal.md#versions) is refused with exit code 1 and left as it was.

### Starting with `--clean`

`--clean` leaves out [skills](skills.md), [agents](agent.md), [hooks](hooks.md), [MCP servers](mcp.md), [command tools](command-tools.md) and [extensions](extensions.md), and Zest says so at start. It keeps everything else: your `AGENTS.md` files, the config file, the allowlist, `--autopilot`, the `read` tool and your theme.

It applies to this run only, `/reload` and `/new` included, and isn't saved with the session. A session resumed with `--clean` keeps the tool list it started with, so when the model calls one of its MCP or command tools, Zest refuses the call and nothing runs. Subcommands such as `zest sessions` don't take it: they exit with code 2.

## `zest config`

Zest reads one config file: `config.toml` in its config folder, or the file `--config` names. It never reads config from the project. [The config file](config.md) lists every key.

| Command | What it does |
|---|---|
| `zest config show` | Print the effective config, every key with its value, and which key source is in use. It never prints the key. |
| `zest config path` | Print the config file and the folders Zest uses. Works even when the config file is missing or invalid. |
| `zest config check` | Check the config file, the theme, the shell and each extension, and warn about risky allowlist entries and a `model.id` the provider doesn't list, which it asks the provider for, or that is [a model of another provider](config.md#a-model-of-another-provider). Exits 0 for a valid file or no file, 2 otherwise. |
| `zest config get <key>` | Print the effective value of one key, such as `"claude-opus-5-6"`. |
| `zest config set <key> <value>` | [Set one key](config.md#changing-the-file-with-zest-config-set) that holds one value, and print `Set <key> = <value> in <path>.` A value the config file wouldn't accept writes nothing and exits 2. Where a screen would change another key too, it warns and names the command that does. |
| `zest config unset <key>` | [Remove one key](config.md#removing-a-key-with-zest-config-unset), so its default applies again. |
| `zest config add <list-key> <entry>` | [Add one entry to a list key](config.md#adding-to-and-removing-from-a-list-with-zest-config-add-and-zest-config-remove), such as a rule to `permissions.allow` or a hook to `hooks`. |
| `zest config remove <list-key> <entry>` | Remove one entry from a list key, by its rule, its name or its number in `zest config show`. |

Those that change the file keep every other byte of it. `zest config` alone prints its help, and [`zest config`](config.md#zest-config) has the details.

## `zest permissions`

| Command | What it does |
|---|---|
| `zest permissions list` | List the `allow`, `deny` and `ask` rules and the allowed MCP and extension tools of the config file, each with the number `remove` takes. It starts no server. [`/permissions`](#rules-in-permissions) in a session also shows the built-in list and what the session allowed. |
| `zest permissions add <allow\|deny\|ask> <rule>` | Add a rule to `permissions.allow`, `permissions.deny` or `permissions.ask`, as `zest config add permissions.<list> <rule>` does: a command such as `'npm test'`, or `'npm *'` for every npm command. An allow rule that covers a command that always asks, such as `'git *'` (which covers `git push`) or `'sudo *'`, is saved, and both commands add a `warning:` line on stderr naming what it lets run without asking, under autopilot too: an approval prompt's `a` key never offers such a rule. |
| `zest permissions add mcp <server>__<tool>` | Allow an MCP tool by its name, as `a` at its prompt does: start that server alone, read the tool's [fingerprint](mcp.md#fingerprints) from it, stop it, show the tool's whole description and its fingerprint, and then save name and fingerprint in `permissions.allow_mcp_tools`. The description's later lines are indented. For a tool you allowed before it changed, it saves the new fingerprint. A name no server offers exits 2, and a server that is off exits 1, with nothing written. |
| `zest permissions remove <allow\|deny\|ask\|mcp\|extension> <rule\|tool\|number>` | Remove a rule or an allowed MCP or extension tool, named as `add` takes it or by its number in the list, as `zest config remove` does. Another list is refused with exit code 2. |

## `zest mcp`

| Command | What it does |
|---|---|
| `zest mcp list` | Start each MCP server in the config file and print whether it connected, its tools under the names the model sees with each one's fingerprint, and the tools left out, or why it is off. Exits 1 when a server is off, and 130 when a signal stops it. |
| `zest mcp login <server>` | Sign in to a remote server: print the sign-in address, open it in the browser (`$BROWSER`, else `open` or `xdg-open`), wait up to 5 minutes, and save the tokens in `mcp-tokens.json`, mode 0600. With `client_id` and `issuer` in the server's table it asks for the client secret first, or reads it from stdin; with `client_id` alone it asks the server first, then exits 2 and names the `issuer` to add. That address comes from the server, so when the server answers with something else, such as HTTP 404, it exits 1 with that error instead. |
| `zest mcp logout <server>` | Forget the saved sign-in of a remote server. |

A server name that isn't in the config file, or `login` for a server Zest starts, exits 2. [MCP servers](mcp.md) has the details.

## `zest extension`

| Command | What it does |
|---|---|
| `zest extension add <path> <kinds> [--name <name>] [--copy] [--grant <door>]...` | Load a WebAssembly module, check it, list the doors it asks for and ask to allow all of them (without a terminal, `--grant` must name exactly those doors), then add it to the config file. `<kinds>` is one or more of `--output-filter <tools>`, `--command-check <tools>`, `--edit-check` and `--tool`. `--copy` keeps Zest's own copy of the module in `<config folder>/extensions/`. |
| `zest extension pin <name> [--copy <path>] [--grant <door>]... [--yes]` | Trust a new build: show the pinned and new hash, the module's path and modification time and every door, new ones marked, and ask. Without a terminal, `--yes` confirms the new build, beside a `--grant` for each door. `--copy <path>` replaces Zest's copy with the file at `<path>`. |
| `zest extension off <name>`, `on <name>` | Turn an extension off, or check it against its pin and grants and turn it back on. |
| `zest extension clear <name>` | Empty the extension's `state` folder and keep the extension; waits up to 10 s for a session running it. |
| `zest extension remove <name>` | Remove the entry, its `state` folder, and Zest's copy of the module, never your own file. |
| `zest extension list` | Each extension, on or off, its kinds, doors, module and short hash, whether its file changed since it was pinned, and the size of its `state` data. |

Refused or not confirmed exits 2 with nothing written; a config file that can't be written exits 1. Changes apply from the next session. During a session, an extension's filter runs on the results of the tools its entry names, its checks run before the calls they cover, after the `before_tool` hooks, and its tools are offered as `x_<extension>__<tool>`; you see a line starting with `⚑` for each filtered result, warning, block and failure. A check's warning shows as `⚑ go-guard warns: <message>`, as a line inside the call's prompt when it asks, or on the call's line when it doesn't, and never changes whether or how the call asks. [Extensions](extensions.md#what-each-kind-does) has the details.

## `zest acp`

```text
zest acp [--isolate | --isolate=false] [--model <id>] [--effort <level>] [--read-only]
```

The agent an editor starts: it speaks the Agent Client Protocol, version 2, on stdin and stdout, and takes its prompts, approvals and sessions from the editor. `--config`, `--isolate`, `--model`, `--effort` and `--read-only` mean what they mean for `zest`. It exits 0 when the editor closes its stdin or sends SIGTERM. [Editors over ACP](acp.md) has the details.

## `zest acp setup`

```text
zest acp setup
```

Opens the [welcome screen](#the-welcome-screen) on the terminal, for an editor's sign-in, and ends with `Setup is done.` It exits 2 without a terminal or in the terminal's background, and takes no arguments.

## The welcome screen

`zest` shows it when no API key is set up yet, or when no model is chosen, as with Ollama at first, and `zest acp setup` always does. It asks up to four things and writes each answer you change, as `zest key set` and `zest config set` would. In its lists Up and Down move, the digits jump to a row, and Enter chooses; Esc goes back a step.

1. **Provider** (`provider.name`): Anthropic, Google Gemini, Grok (xAI), Ollama, OpenAI, OpenRouter or Vercel AI Gateway, with the one in use selected, Anthropic when none is set. Choosing another one saves it, and removes `model.id` unless it is one of that provider's models. Choosing the one already set writes nothing and shows `(kept)`.
2. **Connect**, only for OpenAI and OpenRouter: `Continue with ChatGPT` ([your plan](openai.md#your-chatgpt-plan)) or `Continue with OpenRouter` ([a key made for Zest](openrouter.md#sign-in-with-your-browser)), or `Use an API key`. The first two open your browser and wait up to 5 minutes; the screen shows the address, which Tab copies in a terminal that allows it, and Esc goes back. A refusal, a timeout or a browser that doesn't open is said there, and you can choose again. After the ChatGPT sign-in the API key step is skipped, and the model list is your account's.
3. **API key.** Type or paste the key and press Enter. The screen shows only `********` and how many characters the key has.
    - Zest first checks the key with one request that costs nothing (`GET /v1/models`, `GET /v1beta/models` for Google, and `/key`, `/credits` and `/api-key` after the base URL for OpenRouter, Vercel AI Gateway and Grok), then stores it: in the [provider's key file](keys.md) with mode 0600, or in the system keychain with `key_source = "keychain"`.
    - A key the provider refuses (status 401, or Google's 400 for a wrong key) shows `✗ Anthropic refused this key`, with the provider's reason when it gives one, empties the field and stores nothing. A key with a space or a control character is refused too.
    - When the check can't finish, such as with no network, no answer within 10 seconds, another error status, or a gateway with no model list, the key is stored anyway, with `! API key  stored in the key file, not checked` and the reason.
    - When a key is already set, Enter on an empty field keeps it, without a check. When `key_source` is `env`, this step is skipped and the key is left to you; OpenRouter then has no Connect step either.
4. **Default model** (`model.id`): the provider's models in alphabetical order, with a word on each. Claude Opus 5.6 is preselected for Anthropic, Gemini Helium for Google, Grok 4.7 for Grok, and GPT-6.2 Sol for OpenAI, OpenRouter and Vercel AI Gateway. For Ollama, which needs no key, the list has the installed models. A `model.id` from the config file that isn't on the list comes first, marked `Set in the config file`. Choosing the model already set writes nothing, unless the provider changed on this screen.

It ends with what it set, the spending limit, effort and theme in use, and that `/settings` changes them. `zest acp setup` then warns when something else in the config file keeps Zest from starting, as `zest config set` does. Ctrl+C stops it with exit code 130: what it already wrote stays, and nothing more is written.

## `zest key`

Zest reads the API key from the provider's [own key file](keys.md) in the config folder, such as `api-key` for Anthropic or `openai-api-key` for OpenAI, if that file exists, else from the provider's variable, such as `$ANTHROPIC_API_KEY` or `$OPENAI_API_KEY`. With Ollama, `zest key status` says that no key is needed, and `zest key set` and `zest key rm` exit with code 2. `key_source` in the config file makes it use only the source it names ([The API key](keys.md)).

| Command | What it does |
|---|---|
| `zest key set` | Read the key from the terminal without echo and store it in the current provider's key file with mode 0600. It never reads an argument or standard input, and exits 2 without a terminal or in the terminal's background. |
| `zest key login` | Sign in with your browser: to ChatGPT with OpenAI, to use [your plan](openai.md#your-chatgpt-plan), or to OpenRouter, for [a key of its own](openrouter.md#sign-in-with-your-browser). `--another-account` replaces the saved ChatGPT account. Exits 1 when the sign-in fails, 130 on Ctrl+C, and 2 with a provider that has none, or with OpenRouter and `key_source = "env"`. |
| `zest key logout` | Sign out of ChatGPT: ask OpenAI to end the sign-in and delete the saved tokens. Exits 2 with another provider. |
| `zest key status` | Say where the key comes from, without printing it. Exits 0 when a usable key exists, 2 when none does. |
| `zest key rm` | Delete the current provider's stored key: its key file, or its keychain entry with `key_source = "keychain"`. Exits 0 whether or not there was one. |

`zest key` alone prints its help.

## `zest agents`

| Command | What it does |
|---|---|
| `zest agents list` | List your [agents](agent.md) and this project's: name, whose it is and its description. Every file it skipped is named on stderr, with why. In the session, `/agent` alone shows the same. |

`zest --print "/agent <name> <task>"` runs one.

## `zest sessions`

| Command | What it does |
|---|---|
| `zest sessions list` | List saved sessions, the most recent first: ID, last activity in UTC, model, disk space, folder and the first line of its first prompt, with an API key Zest knows hidden. A folder in your home folder starts with `~`, and a line break in a folder's name shows as `\u000a`. In parentheses before the prompt it adds `(fork of <id>)`, or why Zest can't read a session. In a terminal it cuts the prompt to the window, and puts it on a line of its own where the window has no room beside the folder; in a pipe or a file nothing is cut. |
| `zest sessions rm <id>` | Delete a saved session and everything kept with it. A session another Zest process is using isn't deleted. |

The disk space is everything `zest sessions rm` would free: the journal, saved outputs and reviews, notes, a `--trace` file, and the [undo](#undo) snapshots with the files `/undo` kept, usually the largest part. Sessions share no snapshots, a fork neither, so the sizes add up. A size Zest can't measure shows as `-`, with a warning that says why.

`zest sessions` alone prints its help.

## `zest update`

Asks GitHub for the latest release and, when it is newer than the running Zest, downloads the archive for this machine, checks it against the release's `SHA256SUMS` and replaces the `zest` that runs in place. It exits 0 and prints one of:

- `Updated <path> from vX to vY; the new version runs from the next start.` With two copies on your `PATH`, `<path>` tells you which one changed.
- `Zest vX is up to date (the latest release is vY).`

Any failure leaves the old `zest` unchanged and exits 1. When the folder that holds `zest` isn't writable, it prints the install command instead. With `CI` or `GITHUB_ACTIONS` set it refuses with exit code 2. [`zest update`](release.md#zest-update) has the details.

## `zest version`

Prints `zest` and its version, such as `zest v1.0.0`.

## In the session

Type these at the input of the interactive session, which says `Describe a task or hit / for commands` while it is empty, and only `Describe a task` in a window too narrow for all of it. `/help` lists them.

A line is a command only when it starts with `/` and a name with no other `/`, so a prompt that starts with a path, such as `/Users/me/notes.md what does it say?`, goes to the model. A command Zest doesn't have is refused and never sent: a slip names the command or [skill](skills.md) it almost spells, such as `✗ unknown command /statsu; did you mean /status?`.

`/help`, `/new`, `/clear`, `/status`, `/exit` and `/quit` take no arguments: given any, they do nothing and say so.

| Command | What it does |
|---|---|
| `/help` | Show the commands and keys. When they don't fit the window, they open in a view that starts at the first command: Up, Down, Page Up, Page Down, Home and End scroll, and Esc closes it. To see what a command takes, type it and a space. |
| `/new` | Start a new session in the same folder. It is saved with its first prompt; until then `/sessions` doesn't list it. |
| `/clear` | Clear the screen and the terminal's scrollback. The session goes on with the same conversation. |
| `/sessions` | List this folder's saved sessions, newest first, with why Zest can't read or continue one. `→` marks the current session. A session Zest can't open at all shows in every folder. |
| `/resume` | Open a picker of this folder's saved sessions, newest first, each with its ID, last activity (UTC), model and the start of its first message. |
| `/resume <id>` | Switch to a saved session. See [Resuming a session](#resuming-a-session). |
| `/status` | Show the session, folder, model and effort, [explore](explore.md) model, context, cost and spending limit, tokens, cache hit rate, and whether commands and edits ask first. Tokens and cost cover the whole session, from before a resume too; the spending limit counts each run on its own. |
| `/context` | Show [how full the context window is](#what-context-counts) and what fills it, with every instruction file sent. |
| `/skills` | List the [skills](skills.md) this session found, and every problem found with them. A skill you add appears at `/new`. |
| `/hooks` | List the session's [hooks](hooks.md), and [add or remove one](#changing-hooks-and-extensions). |
| `/extensions` | List the [extensions](extensions.md#managing-extensions), and [change them](#changing-hooks-and-extensions). |
| `/permissions` | Show [the rules that decide when Zest asks](#rules-in-permissions), and add or remove one. |
| `/shells`, `/shells stop <id>` | List the [background shells](background-shells.md) of this session, or stop one. |
| `/zest [<question>]` | Ask about Zest itself: the model gets the [built-in guide](skills.md#the-built-in-skill) with your question. Not with `--clean`, which starts without skills. |
| `/<skill> [<arguments>]` | Start a [skill](skills.md#starting-a-skill-yourself) yourself. During a run it waits in the queue like a prompt. |
| `/notes` | Show the [notes](config.md#session-notes) the model keeps for this session. |
| `/prompts [add <text>\|edit <name>]` | Put [a prompt you saved](#your-saved-prompts) into the input, save one, or change one. It works during a run too. |
| `/queue <message>` | During a run, send the message as a new task when the run ends, as Alt+Enter does. With no run it is sent at once. What follows is always a message, also `quit` or the name of a command, except that a [skill's command](skills.md) starts its skill. |
| `/compact` | Summarize the conversation so far to free context ([Compaction](config.md#compaction)). Refused during a run, and when nothing was said since the last compaction. |
| `/compact <focus>` | The same, with your text added to the summary's instructions, such as `/compact keep the failing test names`. At most 10,000 characters. |
| `/undo` | Show what undoing the last task that changed files would do. See [Undo](#undo). |
| `/undo yes`, `/undo overwrite` | Undo the task `/undo` just showed; `overwrite` also puts back the files under Leave alone. |
| `/fork`, `/fork <n>`, `/fork <n> undo`, `/fork <n> keep` | Start a new session from one of your earlier prompts in this one. See [Fork](#fork). |
| `/retry` | Send the request whose answer was discarded again: after the output limit, a broken stream, or an API that stayed overloaded, rate-limited, unreachable or in conflict (HTTP 409) through every retry. It is a run of its own. When there is nothing to resend, it says why. |
| `/review` | Have a reviewer try to break your uncommitted work or, when everything is committed, your branch, and show one numbered report. The next prompt you send carries the report to the model. Zest fixes nothing by itself. It works [with `--print`](review.md#with---print) too ([`/review`](review.md)). |
| `/review <focus>` | The same, with the reviewer asked to start where the text says. The focus doesn't limit what is reviewed. At most 10,000 characters. |
| `/agent <name> <task>` | Run one of your [agents](agent.md) on a task, in a conversation of its own, and show its answer. The next prompt you send carries the answer to the model. It works [with `--print`](agent.md#with---print) too. |
| `/agent` | List your agents and this project's, and every problem found with them. Typing `/agent` and a space lists them above the input. |
| `/export [<file>]` | Write the conversation as Markdown. See [Exporting the conversation](#exporting-the-conversation). |
| `/allowlist-defaults` | Offer `ls *`, `pwd` and `git status --porcelain` for the allowlist, those it lacks, and ask before adding them. Once per state folder, a notice names it after your answer to the first prompt for a command that one of the missing ones covers. |
| `/settings` | Open the list of [every setting](#settings), to read or change one. |
| `/update` | Install the newest Zest release, as [`zest update`](#zest-update) does. The new version runs from the next start. |
| `/reload` | Read `config.toml` and the theme again. A file that starting Zest would refuse changes nothing, and the error says why. What applies only to a new session, such as a changed extension, waits for `/new`. |
| `/exit`, `/quit` | Quit, as a message that is only `exit` or `quit` does. During a run they do nothing and say so. |

However you quit, Zest prints `Continue: zest --resume <id>` as its last line when the session was saved, with the `--config` you started it with, so the same rules hold. A session with no prompt or `/review` yet isn't saved and gets no line, unless you made it with `/fork`: then the line names the session it was forked from.

| Key | What it does |
|---|---|
| Enter | Send. During a run it [steers the run](#steering-and-queueing). |
| Alt+Enter, on a Mac Option+Return | During a run, [queue the prompt](#steering-and-queueing). With no run it sends. |
| Ctrl+J, or Shift+Enter | New line. Shift+Enter works only in a terminal that tells it apart from Enter; then `/help` names it. In every terminal, Enter right after a `\` at the end of a line starts a new line too, and the `\` goes. |
| Ctrl+O | Show the last tool call's whole result, as the model got it. Up, Down, Page Up, Page Down, Home and End scroll; Esc or Ctrl+O closes it. |
| `@` | At the end of the input, `@` and part of a path lists [the project's files and folders](#finding-files-with-) that match. |
| Up, Down | [Earlier prompts](#earlier-prompts) from this folder, newest first. Down past the newest brings back what you were typing. In a multi-line input they move between lines first. |
| `/` | Typed first on an empty, one-line input: [list the slash commands](#the-list-of-commands). |
| Your own shortcut | None until you set one: [list the slash commands](#a-shortcut-for-the-list) at any time, also over a draft. `/help` then names it. |
| Tab | On an empty input that suggests a prompt, such as `continue` after a run you stopped, put it in the input; `ui.suggestions = false` turns suggestions off. With a list open, complete the selected entry. During the last part of a `/review`, move into [its panel](review.md#while-it-runs). |
| Shift+Tab | Turn autopilot on or off, also during a run. It does nothing while the command list, a picker or an approval prompt is open. |
| Ctrl+V | Attach the image on the system clipboard ([Images](images.md)). |
| Esc | Close a list, a picker, a panel, the Ctrl+O view or a long `/help`, go back in `/settings`, or answer an approval prompt with "don't run". It never stops a run and never quits. |
| Ctrl+C | Stop the run. With no run, clear the input, which Up brings back; on an empty input, press it twice to quit. In `/settings`, a picker and a question it does what Esc does there. |
| Ctrl+D | Quit when the input is empty. While a session opens, Zest quits once it has, except for `/fork`. |
| Ctrl+Z | Suspend Zest; `fg` brings it back with your draft. A run in progress pauses, while a command it started keeps running. Without a shell that does job control, Zest says it can't be suspended. |
| Left | In the input, move the cursor. In a list of choices in `/settings`, go back. |
| Ctrl+K | In the input, delete everything after the cursor on its line, or, at the end of a line, the line break. |
| Right, Home, End, Delete, Ctrl+U, Ctrl+W | In the input and every one-line field: move the cursor, delete the character under it, everything before it, or the word before it. The key field takes only Ctrl+U and Ctrl+W. |

### The list of commands

Typing `/` at the start of a one-line input, or into one that holds only spaces or empty lines, lists every slash command, then your [skills](skills.md#starting-a-skill-yourself), each with what it does. Typing more keeps those that start with what you typed, and adds the [settings](#settings) with a word that starts with it, such as `/settings > Command timeout` for `/timeout`.

- Up and Down select, Tab completes, Enter runs the selected command, and Esc closes the list and keeps what you typed. When the list doesn't fit, the line under it says how many rows are above and below, such as `↑ 3 more · ↓ 18 more`.
- **Your own most used commands come first,** under `Most used`, while you have typed only `/`: up to three that you ran at least three times in the last 30 days, in any folder, the most used first. The first one is selected, so `/` and Enter run it. They stay in their usual place too. Commands, settings typed by name and skills count, also the words `exit` and `quit`; a line Zest refuses, such as a mistyped one or a value it can't use, doesn't, nor does `/queue`, which does nothing without a message, or anything started with `--print` or in an editor. Zest keeps [only their names and the times](files.md#the-state-folder), never what you typed after a name.
- After a command that takes a value and one space, its arguments show dimmed, such as `[minimal|normal|verbose]`. A command whose value comes from a set lists the choices, such as `/model`, `/effort` and `/theme`.
- During a run the list opens with `available when the model finishes, except /permissions, /prompts and /queue` above it, shorter in a narrow window. Those three work at once, and Zest refuses its other commands until then; a skill waits in the queue.

#### A shortcut for the list

`/command-list-key`, or Command list key in `/settings`, sets a shortcut of your own that opens the list. There is none by default. Press the shortcut you want: Zest saves it in `ui.commands_key` and it works at once. Backspace on that screen removes one that is set, and Esc goes back.

- Zest can only save keys that reach it. If nothing happens when you press them, the system, such as macOS, or your terminal keeps them for itself: press others, or free them in its settings.
- A shortcut is a key held with Ctrl or Alt, or with Command (`super`) in a terminal that sends it, or a function key. Zest refuses plain letters, the keys it uses itself, such as Ctrl+C and Ctrl+K, and keys that many terminals send as another one, such as Ctrl+I, which arrives as Tab. Ctrl+P and Ctrl+N are free, since Up and Down do the same.
- On a Mac, Option with a letter types a character, such as `π`, until you set the terminal to send Option as Alt.
- The shortcut opens the list over whatever you were typing. That draft, with its pasted text and images, is set aside, and `draft kept` stands under the input meanwhile. Esc brings the draft back with its cursor, and so does running a command.
- `Add a prompt` and `Edit a prompt` in [`/prompts`](#your-saved-prompts) set aside what is in the input the same way, also without a shortcut, until you save the prompt, clear the input or press Esc.
- Enter on `/queue`, which needs a message, puts it in the input for you to finish; the draft comes back once you send or clear it. Esc before that brings the draft back too, and Down on an empty input brings back the unfinished command.
- It works during a run, but not at an approval prompt, in a list or panel, over the Ctrl+O view, or inside pasted text.

### Finding files with `@`

`@` and part of a path lists up to 8 of the project's files and folders. Those whose path starts with what you typed come first, then those that hold it, then those that hold its letters in that order: `@gopp` finds `gopamin/proctor/`. Up and Down select, Tab or Enter fills in the path, in quotes when it needs them, and Esc closes the list. The line under it says how many rows are above and below, such as `↑ 12 more · ↓ 4,559 more`. After a folder the list goes on inside it; when the folder's name needs quotes, the closing one comes with the file you pick.

Enter still sends the prompt as typed when what follows the `@` is a file's whole path, such as `look at @go.mod`, or when the selected path holds it only as scattered letters, as a file could for `ask @alice`; the line under the list then says only `Tab completes`. Once you have moved to a row with Up or Down, Enter always takes it. After Esc, Enter sends, and Alt+Enter never completes.

It only fills in text and attaches nothing, except that an image's `@path` attaches [the image](images.md) when you send it. Files `.gitignore` lists, `.git`, Zest's own folders and secret-looking names such as `.env` are left out. In a big folder the list shows the first files at once and grows while Zest reads the rest. The best match found so far is selected until you press Up or Down; from then on the selected row stays on its file. Zest lists up to 20,000 files; with more, the list says `first 20,000 files only`.

### Steering and queueing

**Enter during a run steers it.** The text waits above the input as `steering:` and reaches the model with its next request, after the tool calls in progress, marked as a correction sent while it worked. A steer also ends a [`shell_output` wait](background-shells.md) at once.

A steer becomes a queued prompt when the run ends before its next request, when it holds an image or a skill command, and during `/compact` or `/review`, which aren't model runs of your conversation. The line under the input says which one Enter does: `Enter steers · /queue queues` or `Enter queues`.

**Alt+Enter or `/queue <message>` queues.** The prompt waits as `queued:` and is sent as a new task when the run ends normally. When the run is stopped or fails, queued prompts go back into the input, so nothing is sent without you. Use `/queue` in a terminal that takes Alt+Enter itself, such as Windows Terminal, or that sends a plain Return for Option+Return. On an empty input during a run, Up takes back the last queued prompt.

While a session opens, what you send waits in the input and is sent once the session is open; if it fails to open, the text stays in the input. While `/fork` opens one, Enter waits, since the forked prompt goes into the input.

### Earlier prompts

Up brings back the prompts you typed in this folder's saved sessions and this one, up to the newest 1000, or the number `ui.prompt_history` sets; `0` turns the history off.

- **What you were typing is never lost to Up.** Down on the empty input brings back each text you left this way, the newest first: a draft you were typing, an older prompt you had edited, or one a queued prompt interrupted. After Ctrl+C cleared a draft, Up right after it brings the draft back, until you send something else or clear another one.
- A pasted text comes back whole, also one you gave a command, such as `/prompts add` or `/review`. An image comes back when this session holds it; otherwise a hint says that it isn't attached.
- Left out are a prompt over 1 MiB, the prompts of a session whose journal can't be read whole, and the tasks the main conversation gave the [builder](builder.md). A draft over 1 MiB is gone once cleared, and a hint says so.

### Your saved prompts

`/prompts` lists the prompts you saved, each with the start of its text. Type to filter by name and text, move with Up and Down, and press Enter: the whole text goes into the input, after anything already there. Nothing is sent until you press Enter again, and the model isn't told about your saved prompts. A long text shows as a chip, as [a paste](#pasting-text-and-images) does.

- **Save one:** `/prompts add <text>`, where the text may have many lines. Zest asks for a name and offers one made from the first words. To save a prompt you already sent, press Up and type `/prompts add` and a space in front of it. A name that is taken, in capital or small letters, asks before it replaces the text.
- **Change one:** choose `Edit a prompt` in the list, or type `/prompts edit <name>`. The input then holds that command with the name on its first line and the text on the lines below, never as a chip. Enter saves the text under the same name; clear the input to leave the prompt as it was. When the file changed after its text went into the input, or the text in the input didn't start from the file's, such as one you typed yourself, Zest asks before it replaces the text. To rename a prompt, rename its file.
- **Remove one:** choose `Remove a prompt` in the list. Zest asks before it deletes the file.
- **While a question is open:** when the file changes before you choose to replace or remove it, Zest leaves it as it is and asks again, with what the file holds now.
- **During a run** all of this works too, and the text you send then [steers the run](#steering-and-queueing) or waits in the queue.

Each prompt is a Markdown file, `prompts/<name>.md`, in [Zest's config folder](files.md#the-config-folder), for all your projects. A file you write or change there yourself counts at once. Zest never reads prompts from a project's folder.

- A name is 1 to 64 letters, digits, spaces, `-` and `_`, with no space at either end.
- A file holds up to 64 KiB of UTF-8 text; empty lines at its end are left out. A prompt with an image attached can't be saved: write the image's path as `@path` instead.
- A file Zest can't use, such as a symbolic link, a folder or one that isn't UTF-8, is listed with the reason.
- Control characters go into the input as visible escapes, and Zest's API key as `[Zest's API key, hidden]`. Zest doesn't edit a prompt that holds either; change its file instead.

In a shell, give a saved prompt to a run with its file. On a Mac:

```sh
zest --print "$(cat ~/.zest/prompts/fix-tests.md)"
```

On Linux the folder is `~/.config/zest/prompts/`.

### Pasting text and images

- A paste of more than 3 lines or more than 800 characters (`ui.paste_chip_lines` and `ui.paste_chip_chars`) shows as one chip, such as `[pasted text, 12 lines]`. So does one of more than 1,000 lines whatever those settings say. Zest sends, and the journal records, the full text. Backspace or Delete removes a chip whole; a chip you type inside is sent as the text you see.
- Pasted text is never sent by itself: a line break in it, or an Enter within 400 ms after it, is a new line. That also holds in a terminal that doesn't mark pastes, where keys within 20 ms of each other count as a paste. Press Enter again to send.
- A pasted line ending is one line break, whether it is CRLF, LF or a lone CR.
- The input holds 10,000 lines. A paste that doesn't fit becomes a chip and is sent whole; a new line you add beyond the limit is refused with a hint.
- Dropping an image file into the terminal, or pasting its path, attaches it as a chip such as `[image 1: shot.png, 84.2 KiB]`. `@path` or a path written in the prompt attaches its image when you send it ([Images](images.md)).

### Resuming a session

The first line after `/resume <id>` says how many tokens the conversation holds, which every prompt sends. When the last run was interrupted, a line says so and the input suggests `continue`. When the session was last used over an hour ago, the next prompt tells the model today's date and that files may have changed; one still open after midnight tells it the new date.

**What you hadn't sent is back in the input,** such as after the window closed or Zest crashed: messages that waited, then what you were typing, with pasted text and images. Nothing is sent until you press Enter. With something already in the input it waits for Down, and a line says how many texts wait. They stay saved until you send them. `/resume` and `/new` leave a text that waits for Down with the session you leave, and a line names that session.

A session with no prompt yet isn't saved. Its text goes along when you switch to another session, and is gone when you quit.

### What `/context` counts

`/context` shows the tokens the last response's usage counted against the model's window, and the free space. Then it estimates what fills it, at about 4 characters a token: system prompt, tool definitions, skills list, instructions, loaded skills and messages. `Other` is what the measured total leaves after those parts, such as the provider's own wrapping of the prompt (about 4,000 tokens with OpenAI).

Before the first response, and after a compaction until the next one, the total is an estimate too, marked `~`, and can be well below the measured one. A model whose window Zest doesn't know gets the total alone. It also lists every [instruction file](files.md#instruction-files) sent so far, with its size; one sent with a tool result counts as messages.

### Rules in `/permissions`

`/permissions` shows, in this order:

1. whether [autopilot](#autopilot) is on, and whether commands run in a container (`--isolate`);
2. the allow, deny and ask lists, each entry as you type it, such as `npm *`, with the config file's path, or `built-in` for the ask entries Zest always has (`sudo`, `su`, `doas`, `pkexec`, `run0`, `sudoedit`, `git push`, `git send-pack`, `git subtree push`, `git lfs push`, `zest extension`);
3. each MCP tool in `permissions.allow_mcp_tools`, marked `ok`, `changed, will ask again` or `no running server offers it now`, and each extension tool in `permissions.allow_extension_tools`, marked `ok`, `changed, will ask again` or `no extension in this session offers it`;
4. the commands allowed for this session with `s` at a prompt, under `session`;
5. one `autopilot` row with the address of [the list of what autopilot still asks for](#what-autopilot-still-asks-for).

Under it a panel lists `Add a rule` and each entry of the config file. A rule is a command, such as `npm test`, or `npm *` for every npm command, on `allow` (runs without asking), `deny` (never runs) or `ask` (asks even under autopilot). Enter on an entry asks before removing it. An allow rule that covers a command that always asks, such as `git *`, is saved with a warning.

A change is written as [`zest config add` and `remove`](config.md#adding-to-and-removing-from-a-list-with-zest-config-add-and-zest-config-remove) write it and applies from the next request; a refused one writes nothing and shows its reason. A change made to the file by hand applies after `/reload`. During a run `/permissions` shows the report without the panel.

### Changing hooks and extensions

Under the list of `/hooks`, a panel offers `Add a hook`, which takes one TOML inline table such as `{event = "turn_end", command = ["make", "check"]}`, and each hook of the config file; Enter on one asks before removing it. The list shows the hooks the session runs, so a change waits for `/new`. Under `--clean` it says hooks are off for this run.

The panel of `/extensions` adds an extension, turns one on or off, re-pins it, clears its data or removes it, as the [`zest extension`](extensions.md#managing-extensions) commands do. Each change applies from the next session.

MCP servers and command tools have no panel: `zest config add` and `zest config remove` change `mcp.servers` and `tools`.

### Exporting the conversation

`/export` writes your prompts, the model's answers under the name of the model that wrote each, every tool call with its result, and the messages a hook or Zest itself sent the model. **The file holds command output and file contents, so treat it like the session.**

- **Where:** `exports/zest-<session-id>.md` in Zest's state folder, outside the project so it can't be committed by mistake. A name you give is relative to the current folder, or to your home folder when it starts with `~/`, and may hold spaces. Without an extension it gets `.md`. A line gives the full path.
- **Safety:** the file gets mode 0600, and folders it makes 0700. An existing file is never overwritten, and a name that ends with `/` is refused. When the export fails, the folders it created are removed.
- **Text:** commands, paths, edit text, MCP arguments and IDs are written as you approved them, with every escape sequence and control character as an escape such as `\u001b`. Answers and results have escape sequences removed. An answer stays the Markdown the model wrote, so it can hold a heading that reads like a turn of the conversation, such as `## You`.

Before the session's first prompt there is nothing to export.

### The lines around the input

**Under the input, left:** `read-only` while [read-only mode](#read-only-mode) is on, `draft kept` while a draft waits behind [the list your shortcut opened](#a-shortcut-for-the-list) or a prompt you add or change, then `autopilot off (Shift+Tab to turn on)`, or `autopilot on (Shift+Tab to turn off)` in the warning color.

**Under the input, right:** the model's name, with the effort level in use, such as `Opus 5.6 (max)`, or `Opus 5.6 (default)` while it is the model's own; `(default)` is the first thing a narrow window drops, and a model without effort levels shows none; the folder, shortened (`/status` shows the full path); how full the context window is from 50%, in the warning color from 80% (`ui.context_usage` in the [config file](config.md) shows it always or never); the number of running [background shells](background-shells.md), such as `2 shells`; and the session's cost, such as `$1.20`, or `ChatGPT plan` with [that plan](openai.md#your-chatgpt-plan), and nothing with Ollama, which reports no cost. During a run with a spending limit the cost is that run's against the limit, such as `run $0.40 of $20`.

On a narrow window parts go one by one, whole; `autopilot on` always stays.

**Above the input, during a run:** how long the run has taken and `Ctrl+C to stop`, such as `•·· 42s · Ctrl+C to stop`. Other work names itself, such as `compacting the conversation 3s`. While Zest waits 2 seconds or longer before it sends a request again, the line says why and counts down: `•·· rate limited, trying again in 27s · 42s · Ctrl+C to stop`. `--print` and JSON Lines say it once on stderr. During `/review` [its panel](review.md#while-it-runs) takes the line's place. Times show their two largest units, such as `22m 05s` or `1h 02m`. A queued prompt that starts as a run ends keeps that run's timer going.

Messages that wait take at most five rows above the input, with a count of the others, such as `and 16 more waiting`. The input grows to eight rows and scrolls inside them. Its cursor is a thin bar that blinks. With no run going, the terminal blinks it. During a run some terminals would stop the blink or cut it short each time Zest draws, so Zest shows and hides the cursor itself, about 600 ms each, and keeps it shown for at least that long after each key. The cursor is hidden while the terminal reports that its window is out of focus.

### Changing the window's width

**A new width clears the screen and the terminal's scrollback,** also lines from before Zest started, such as earlier shell commands. Zest then prints everything of this run again at the new width; after `/clear`, only what it printed since.

A window narrower than 20 columns shows only `too narrow: widen the window`, and an approval can't be answered with `y` until it is wider again.

### Settings

`/settings` lists every setting that `zest config set` takes, once each, under eight short headings, in alphabetical order under each heading:

```text
Settings · type to filter · ↑↓ to move · Enter to change · Esc to close

  Model and provider
    Effort              Low                       How much work the model puts into each answer
  › Model               GPT-6.2 Sol               The model Zest uses for this session and new ones
    Provider            OpenAI                    Whose models Zest uses
    Retries             2                         How often Zest sends a failed request again
```

- Up and Down move from setting to setting, past the headings, and scroll a list longer than the window, with a line such as `↑ 3 more · ↓ 25 more` under it that counts the settings out of sight. An empty line stands above each heading but the first, unless the window is short. Left and Right do nothing here.
- Typing filters the list: a setting stays when its name or its key holds what you typed, digits and spaces included, and a heading without settings goes. Backspace takes back a character, Ctrl+U all of them, and so does Esc, which closes the list only when there is no filter. When nothing matches, Zest says `nothing matches`, and for hooks, permission rules and extensions it names the command that has them, such as `nothing matches · hooks are in /hooks`.
- Each row shows the setting's name, its value and what it does. A window under 115 columns has no room for all three, so there what the selected setting does stands under the list. So does a value the selected row had to cut, whole. A very small window leaves this out before it leaves out rows.
- Only the provider in use shows its settings, such as Effort and Retries.
- Enter opens the setting's own screen, a list of choices or a field, which names the setting's key for when you edit the config file by hand. Enter there applies the choice, and Esc or, in a list of choices, Left goes back.

You can also type a setting's name after `/`, in lowercase with hyphens for its spaces. The `/` list then suggests it, such as `/settings > Model`, and Enter opens its own screen without the list. With a value it needs no screen at all: `/command-timeout 300`, `/update-check off`, `/model claude-sonnet-5-6`. A number takes the unit its screen asks for, such as seconds, a switch takes `on` or `off`, and `unset` removes the key, as below. The [skills](skills.md) page says what happens when a skill has the same name.

A value is checked and saved exactly as `zest config set` does it: one the config file wouldn't accept is refused with the reason, and nothing is written. `unset` in a list of choices, or an empty field, removes the key from the file, as `zest config unset` does, so its default applies. Provider has no `unset`: choosing Anthropic, its default, does the same. After a change the line it prints says when it applies ([When a saved setting applies](#when-a-saved-setting-applies)), and Zest also reads the rest of the file again, as `/reload` does. A setting that asks whether it is [for this session only or saved](#session-only-or-saved) applies alone: what you changed in the file by hand meanwhile, a deny rule included, waits for `/reload`. Like every slash command, all of this is refused during a run.

| Heading | Setting | Key |
|---|---|---|
| Model and provider | API address | `provider.<name>.base_url` |
| Model and provider | API key source | `provider.<name>.key_source` |
| Model and provider | API key variable | `provider.<name>.api_key_env` |
| Model and provider | Effort | `provider.<name>.effort` |
| Model and provider | Explore model | `explore.model` |
| Model and provider | Longest answer | `model.max_output_tokens` |
| Model and provider | Model | `model.id` |
| Model and provider | Provider | `provider.name` |
| Model and provider | Retries | `provider.<name>.max_retries` |
| Working | Autopilot | `agent.autopilot` |
| Working | Builder | `agent.builder` |
| Working | Read-only | `agent.read_only` |
| Working | Web search | `web.enabled` |
| Limits | Reply limit | `agent.max_turns` |
| Limits | Spending limit | `agent.max_run_cost_usd` |
| Limits | Tool call limit | `agent.max_tool_calls` |
| Running commands | Command timeout | `shell.timeout_seconds` |
| Running commands | Container image | `isolate.image` |
| Running commands | Output limit | `shell.max_output_bytes` |
| Running commands | Run commands in | `shell.runner` |
| Running commands | Shell | `shell.executable` |
| Running commands | Shell notice | `shell.watch_notice_seconds` |
| Running commands | Shell reminder | `shell.watch_repeat_seconds` |
| Reading files | Line length | `read.max_line_chars` |
| Reading files | Lines per read | `read.max_lines` |
| Context and sessions | Auto compaction | `context.compaction` |
| Context and sessions | Compact at | `context.compact_at_tokens` |
| Context and sessions | Keep sessions for | `sessions.retention_days` |
| Screen | Code colors | `ui.highlight_code` |
| Screen | Command list key | `ui.commands_key` |
| Screen | Context meter | `ui.context_usage` |
| Screen | Notifications | `ui.notify` |
| Screen | Paste characters | `ui.paste_chip_chars` |
| Screen | Paste lines | `ui.paste_chip_lines` |
| Screen | Prompt history | `ui.prompt_history` |
| Screen | Resumed messages | `ui.resumed_messages` |
| Screen | Save changes | `ui.settings_scope` |
| Screen | Suggestions | `ui.suggestions` |
| Screen | Theme | `ui.theme` |
| Screen | Verbosity | `ui.verbosity` |
| Updates and telemetry | Telemetry address | `telemetry.endpoint` |
| Updates and telemetry | Telemetry content | `telemetry.include_content` |
| Updates and telemetry | Telemetry headers | `telemetry.headers` |
| Updates and telemetry | Update check | `updates.check` |

`<name>` is the provider in use, such as `anthropic` or `openai`. Telemetry headers are secret, so Zest shows only their names, and you change them in the file by hand. The allowlist, hooks, extensions, MCP servers and command tools aren't settings but lists: [`/permissions`](#in-the-session), [`/hooks`](#in-the-session), [`/extensions`](#in-the-session) and `zest config add` change those.

Some settings can also change for this session only ([Session-only or saved](#session-only-or-saved)), or do more than write their key:

- **Provider** is saved before it applies, from the next `/new` or start of Zest and never inside a conversation, and removes `model.id` unless it is a model of the new provider ([OpenAI](openai.md)). A provider without an API key is marked, and choosing it asks for the key first ([A provider without an API key](#a-provider-without-an-api-key)).
- **Spending limit** opens as an empty field when there is no limit. An empty field, or `0`, means no limit. Amounts are dollars, such as `$2.50 per run`, and stand in the file as a plain number.
- **Autopilot** and **Read-only** switch at once. Their question preselects `this session only`, and their rows say `, this session only` while the session differs from the saved value. Turning read-only mode off closes the list and asks `Leave read-only mode?` first.

| Typed | What it does |
|---|---|
| `/autopilot on\|off` | Turn [autopilot](#autopilot) on or off for this session. |
| `/effort <level>` | Change the effort level from your next message, to a level that the model has ([`--effort`](#zest) lists them). The status line shows the level after the model, such as `Opus 5.6 (max)`, or `(default)` for the model's own. The model's own default is chosen on the setting's own screen. |
| `/model <id>` | Switch the model from the next request, in the same session. With Anthropic, Google Gemini and OpenAI, only a model the picker lists is taken. With Grok, Ollama, OpenRouter, Vercel AI Gateway and [your ChatGPT plan](openai.md#your-chatgpt-plan), Zest looks any other name up in the provider's model list. |
| `/read-only on\|off` | Turn [read-only mode](#read-only-mode) on at once, or off after asking [Leave read-only mode?](#at-an-approval-prompt) |
| `/theme <name>` | Switch to that theme at once ([Themes](themes.md)). |
| `/verbosity minimal\|normal\|verbose` | How much of each tool call the conversation shows. `minimal` (the default): each command or edit on its line, and a result or a [hook](hooks.md) only when something went wrong. `normal`: every result line, every hook and a failed command's output. `verbose`: also the last lines of every command's output. Approvals, errors and warnings always show, and the journal and Ctrl+O always have everything. An edit's line shows its path relative to the project, its prompt the full path. |

- `/effort`, `/model`, `/theme` and `/verbosity` ask whether to [save the choice](#session-only-or-saved). Choosing the value already in use asks nothing and saves it. A value that isn't one of the choices is refused at once, naming them.
- **A new model starts the prompt cache over, so the next request costs more.** A new effort level doesn't, with the models `/model` lists for Anthropic and OpenAI, and with the same OpenAI models on OpenRouter: it goes into the conversation with your next message, and what came before stays cached. With any other model or provider, with your ChatGPT plan, or with an endpoint that refuses such a change, it starts the cache over too, and Zest says so after the first answer.
- After `/model`, the whole conversation goes to the new model; what that model can't read, such as the earlier model's reasoning, is left out. The switch is kept with the session, so a resumed session continues with it, and each reply is priced at the model that wrote it.

### Session-only or saved

When you choose a model, effort level, spending limit, theme, notification setting, verbosity or builder mode that differs from the one in use, in `/settings`, a picker or a command such as `/model <id>`, Zest asks how long to keep it before anything changes:

```text
Model Claude Sonnet 5.6 · ↑↓ and Enter · Esc to go back
› save as the default for this session and new ones
  this session only
```

Up and Down pick a row and Enter takes it:

- `save as the default for this session and new ones`, the preselected row, applies the choice and saves it in the config file in use.
- `this session only` applies it and leaves the config file untouched. It lasts until Zest exits: `/new`, `/resume` and `/reload` keep it, and the next start of Zest uses the saved values.
- Esc changes nothing.

Choosing the value already in use asks nothing, unless it is in use for this session only: then Zest asks again, so it is never saved without your say.

`ui.settings_scope` in the [config file](config.md) skips the question: `"session"` keeps every change for this session only, and `"default"` saves every change. The default is `"ask"`.

Autopilot and read-only mode chosen in `/settings` differ in two ways. The question preselects `this session only`. A choice equal to the saved `agent.autopilot` or `agent.read_only` asks nothing and writes nothing, even when it changes the session's mode; later sessions then start with it too. Shift+Tab, `/autopilot` and `/read-only` switch the mode for this session only and never ask.

### When a saved setting applies

A setting saved in `/settings` applies to the open session and to every session you open after it with `/new`, `/fork` or `/resume`, without a restart, whatever flag Zest was started with:

| Setting | Applies |
|---|---|
| Autopilot | At once, to the next call Zest decides on |
| Read-only, theme, notifications, verbosity, the other `ui.*` keys | At once; `ui.resumed_messages` with the next session you resume |
| Builder, web search | From the next prompt; web search turned on again with the next `/new` when the session started without it ([web.md](web.md#turning-them-off)) |
| Effort | From your next message |
| Model, spending limit, `explore.model`, `model.max_output_tokens`, `agent.max_turns`, `agent.max_tool_calls`, `context.*`, `max_retries` of the provider in use | From the next request |
| Provider, or the way to connect to it (ChatGPT plan or API key), with its `api_key_env`, `key_source` and `base_url` when you switch to it | With the next `/new`, never inside a conversation |
| `shell.*` except `shell.runner`, `read.*` | With the next `/new`, since a conversation keeps its shell and tools |
| `api_key_env`, `key_source` and `base_url` of the provider in use, `shell.runner`, `isolate.image`, `telemetry.*` | After a restart of Zest, which sets them up as it starts |
| `updates.check`, `sessions.retention_days` | At the next start of Zest, the only time it checks for a release and deletes old sessions |

**During a run.** A call follows the rules in force when Zest decides on it, after its `before_tool` hooks: autopilot turned off while a hook runs already holds for that call, and one turned on waits for the next call. A call that already runs goes on. A run can start while `/settings` is open, when a [watched background command](background-shells.md) has news. Then the model, read-only mode, builder mode, web search and `explore.model` are refused until the run ends.

**The stricter choice lasts.** Autopilot turned off, or read-only mode turned on, in `/settings` also holds for the sessions opened later, even when you keep it for this session only or when saving fails. Until you choose otherwise in `/settings`, no new session starts with looser rules than you chose. Autopilot turned on for this session only ends with the session.

**When saving takes time or fails.** While another process holds the lock of the config file, Zest waits up to 10 seconds in the background and goes on: the choice already holds in the open session. A provider, a rule or a setting that is always saved is saved before it applies, so its panel stays open until then; Esc stops the wait and nothing is written. When the file can't be written, a warning says so and why. When something else in the file is wrong, the choice is saved all the same, and a warning names what is still wrong, as with `zest config set`. A line below it says when the open session doesn't use the setting until you correct the file and run `/reload`. A provider and a model aren't saved while the file doesn't load, unlike with `zest config set`: the message names the key to correct, and a model you chose holds in the open session only. Leaving Zest waits for what is still being saved; Ctrl+C stops that wait.

### How OpenAI and OpenRouter connect

Choosing OpenAI or OpenRouter in the Provider list first asks how to connect, as the [welcome screen](#the-welcome-screen) does, also when that provider is in use already. With a saved ChatGPT sign-in the list shows its email address, or that it has none, and offers `Use another ChatGPT account` and `Sign out of ChatGPT` too. A changed way to connect takes effect from the next `/new`. `/provider openai` skips the question when OpenAI is usable as it is.

### A provider without an API key

The Provider list of `/settings` marks a provider whose key Zest doesn't find with `no API key`, or `no usable API key` when it refuses the key file or the variable's value. Ollama is marked `needs no key`, and a provider whose table in the config file has a mistake `not usable`. A provider with `key_source = "keychain"` has no mark, since asking the system keychain can open an unlock prompt; Zest looks there only when you choose the provider.

A provider whose way is a ChatGPT sign-in is marked `ChatGPT plan`, or `signed out of ChatGPT`.

Choosing a provider without a key, or `Use an API key` for OpenAI or OpenRouter, opens the [welcome screen](#the-welcome-screen)'s key field in the panel, and Enter checks the key and stores it as that screen does: in that provider's key file, or in the keychain when its `key_source` says so. Then Zest switches the provider: `✓ OpenAI key saved; OpenAI starts with the next /new`. No restart is needed.

- A key the provider refuses, or one with a space in it, shows the problem in the field, and you can paste another. Esc goes back to the list. Neither stores a key or changes the config file.
- While Zest checks the key, Esc or Ctrl+C stops the check and empties the field; nothing is stored.
- When the check can't finish, such as with no network, the key is stored and the provider switched anyway, with a warning that says why it wasn't checked.
- When the key is stored but the config file can't be changed, the list says both: `✗ OpenAI key saved, but not the switch to OpenAI: …`.
- With `key_source = "env"` Zest can't store a key, so it opens no field and names the variable: `OpenAI's API key comes only from $OPENAI_API_KEY: set it and start Zest again`.
- When a [watched background shell](background-shells.md) wakes the model meanwhile and it asks you something, the question waits until you leave the field, so nothing you type there can answer it.

### Messages

A one-line message from Zest starts with a mark that says how it went, so it reads the same without colors: `✓` in the success color when something you asked for finished and changed something, such as `✓ conversation compacted; the full history stays saved` or `✓ exported the conversation to notes.md`; `✗` in the error color when it failed or was typed wrong, such as a usage line or an unknown command; `!` in the warning color when it worked only in part or needs your attention, such as a setting applied but not saved; and no mark, in grey, when nothing happened and nothing is wrong, such as `nothing to export yet: this session has no prompt` or a choice that is already in use.

### The model's answers

The session draws the Markdown in the model's answers as the text streams in:

- headings, bold, italics and inline code;
- bullet and numbered lists, block quotes and horizontal rules;
- code blocks, in the colors of the [theme](themes.md) when the fence names a language Zest knows, unless `ui.highlight_code = false`. A block over 16 KiB stays in one color;
- tables as columns. In a window too narrow for them, each row becomes a small block of `header: value` lines;
- links as their text followed by the address. A public `http` or `https` address opens from a terminal that supports links, usually with Cmd+click or Ctrl+click. An address on your computer or local network, one with a name before an `@`, and one in code stay plain text.

HTML, images, strikethrough and footnotes stay as the model wrote them.

What was shown of an answer stays when Zest discards it, marked `(discarded)`, such as at the output limit. It stays too when the connection drops or you stop it, marked `(interrupted)`; it isn't sent back to the model.

**Escape sequences in an answer are removed,** so only Zest's own styling reaches the terminal. Other control, bidirectional and zero-width characters show as visible escapes such as `\u202e`. The joiners and variation selectors that Persian, Arabic and Indic words and emoji need show as themselves in answers and in your own prompts, while commands, paths and diffs escape them too.

`zest --print` writes the Markdown as the model wrote it, with escape sequences removed. `--output jsonl`, the journal and `/export` keep it exactly. Without colors (`NO_COLOR=1`) inline code keeps its backticks.

### At an approval prompt

| Prompt | Keys |
|---|---|
| Run this command?, also in the background | `y` or Enter run it, `n` or Esc deny, `a` always allow, `s` [allow for this session](#allowing-a-command-for-this-session), `b` [see all N](#several-calls-at-once) |
| Run this command now, and don't ask again for this exact command in this session? | Enter run it, `n` or Esc back; `y` does nothing here |
| Always allow this command? | `y` or Enter add the entry and run, `p` [prefix entry](#always-allowing-a-command), `n` or Esc back |
| Call this MCP tool? | `y` or Enter call it, `a` always allow this tool while its fingerprint is unchanged, `n` or Esc don't call |
| Call this extension tool? | `y` or Enter call it, `a` always allow this tool while its extension is unchanged (not offered when the extension holds a `files` grant reaching outside the project), `n` or Esc don't call |
| Apply this edit? | `y` or Enter apply it, `n` or Esc don't apply, `b` [see all N](#several-calls-at-once) |
| Read this file? | `y` or Enter read it, `n` or Esc don't read ([The read tool](read.md)) |
| Search inside the project? or Search outside the project? | `y` or Enter search, `n` or Esc don't search ([Search](search.md)) |
| Allow these N calls? | `y` or Enter allow these N, `n` or Esc deny all N, `o` one at a time |
| Add these to the allowlist? | `y` or Enter add them, `n` or Esc don't |
| Stop these commands a crashed session left running? | `y` or Enter stop them, `n` or Esc leave them running ([Background shells](background-shells.md)) |
| Leave read-only mode? | `y` leave, `n` or Esc stay; Enter on its own does nothing |
| A command from before the crash may still be running | `w` wait for it, `t` terminate it (only when its identity is confirmed), `c` carry on with its outcome unknown, Ctrl+C don't resume |

Ctrl+C stops the run at any prompt a run opened. A command that [always asks](#commands-that-always-ask) gets only `y` and `n`.

**When a prompt takes an answer.** Only once no key was pressed for 400 ms, so typing or a held key can't answer it. After such a pause Enter and Esc answer at once, except [over text in your input](#text-typed-at-a-prompt). A letter answers when no other key follows it within 400 ms; until then the key line says what it will do, such as `y: runs it · Enter does it now`.

**A command or diff longer than the window** needs scrolling to its end with ↓, PgDn, Space or End before `y` works.

**What the prompt shows** is exactly what will run:

- A line too long for the window continues on the next row after `↪`.
- Tabs show as `→`, and spaces at the end of a line as `·`, so two commands that differ only in spacing never look alike. Without color, a `·` or `→` the text itself holds shows as `\u00b7` or `\u2192`.
- What an edit adds or removes is shown whole. In a line of more than 1,000 characters, only 200 unchanged characters on each side of the change show, with a count of the rest.
- An edit in a folder reached through a symbolic link adds a `leads to` line naming the file it really changes. A file that is itself a link isn't edited: the model is told to edit the file it leads to.
- When `PATH` could swap an allowlisted command for a program in the project, a `PATH` line says so, and `a` isn't offered ([the allowlist's traps](config.md#the-allowlist-is-a-convenience-not-a-security-boundary)).

During [`/review`](review.md) a prompt names who asks in its title, such as `The adversarial reviewer asks: Run this command?`. When several adjudicators ask at once, their prompts come one at a time, and `n` denies only the shown call.

#### Always allowing a command

`a` offers the exact command as an entry for [the allowlist](config.md#the-allowlist), and `y` adds it and runs the command. `p` turns it into a prefix entry, which also allows every command that starts with those words, and says so, such as `allows any command that starts with npm run`. Press `p` again to drop a word. It never goes down to a prefix that would cover a [command that always asks](#commands-that-always-ask) or that [opens too much](config.md#the-allowlist), such as `rm` alone. The line shown once the entry is saved says how to take it back, such as `/permissions removes it`.

#### Several calls at once

When one reply holds several calls that would ask, `b` shows every one of them in full under *Allow these N calls?*. `y` needs every line on screen and allows exactly those calls, once: it adds no allowlist entry and doesn't turn on autopilot. `n` denies them all. The calls still run one at a time, in order.

- **Always asked on their own:** an edit of a protected path, a call that repeats one whose outcome is unknown, and a [command that always asks](#commands-that-always-ask).
- **Left out:** a command [the deny list](config.md#the-deny-list) refuses, and calls that run without asking anyway.
- **The answer lasts only for this reply.** A call it covered that never got its turn asks again if a later reply sends it. One that is different by its turn, because an earlier call changed its file or put a program on `PATH`, asks again on its own and says why.
- A batch holds at most 10 calls, and only those Zest can judge within 2 seconds.

The journal records each call on its own, with source `user` and detail `allow these N` or `deny these N`.

#### At a `--print` prompt

With `--print` and a terminal, the prompt is a line, such as `Allow? [y]es once / [s]ame command for this run / [a]lways / [n]o or Enter:`, where **Enter alone means no**. `s`, `a` and `b` are offered for the same calls as in the UI:

- `y` runs this call and nothing else: the next one asks again.
- `s` runs the command, and the exact same command runs without asking until this `zest --print` ends, which the UI calls [allowing it for the session](#allowing-a-command-for-this-session). A later run with `--continue` asks again.
- `a` puts the command on your allowlist, for every later run too. It first shows the entry and asks `Add it to the allowlist and run? [y]es / [p]refix entry / [n]o or Enter, go back`.
- `b`, which lists every call in full and asks `Allow all N? [y]es, these N once / [n]o to all N, or Enter / [o]ne at a time`.

Text of more than one line shows its line count, such as `command (302 lines):`, and 3 or more blank lines show as one `[N blank lines]` line. When the request takes more rows than the window has, a line above the question asks you to scroll up and read all of it.

#### Text typed at a prompt

What you type or paste at a prompt goes to your input and answers nothing: anything pasted, two or more letters within 400 ms of each other, letters typed before the pause, and an image. The prompt then shows it, such as `your text: no, use yarn`, and the key line reads `Enter send it · Esc back to answers`:

- **Enter sends the text as a steer,** as during a run, instead of answering.
- **Esc keeps it in the input for later,** and the prompt takes answers again. So it does once you delete the text.

Text that already stood in your input when the prompt opened shows the same way. When you edited it in the last 10 seconds, Enter sends it too; an older one changes no answer.

A question that takes a typed answer keeps what you type after the pause as its answer, and a pasted line of up to 4 KiB. At a prompt with no run to steer, such as `/allowlist-defaults`, the text stays in the input. Ctrl+C works at once in every case.

### Allowing a command for this session

`s` at a *Run this command?* prompt asks *Run this command now, and don't ask again for this exact command in this session?*. Enter runs the command and lets the exact same command, word for word, run without asking for the rest of the session. Zest then says `allowed touch build/out for the rest of this session`.

- It is offered for a single simple command that doesn't [always ask](#commands-that-always-ask), as `a` is, never for a compound one such as `make && make install`.
- It lives only in the running Zest: nothing is written to the config file, and `/new`, `/resume` and quitting drop it. `/permissions` lists it under `session`.
- Like an allowlist entry, it also covers a command autopilot would ask for, such as `git reset --hard`.
- These still win over it: [the deny list](config.md#the-deny-list), read-only mode, a command that comes to always ask later, such as by `/reload`, and a git command whose [repository's config](config.md#allowlisted-git-commands) could run a program.
- The journal records each call that runs on it with the source `session-grant`.

### Commands that always ask

These can only be run once or denied at their prompt. It offers no `a` or `s`, and they never join the calls `b` shows together:

- `sudo`, `su`, `doas`, `pkexec`, `run0`, `sudoedit`, `git push`, `git send-pack`, `git subtree push`, `git lfs push` and any [`zest extension`](extensions.md#managing-extensions) command;
- a `zest` command that [changes Zest or its rules](#zest-commands-that-change-zests-rules);
- a command on your [`permissions.ask`](config.md#the-ask-list) list;
- a command that names a filtered call's [saved original](extensions.md#output_filter), by its path or by a pattern that could match it.

They ask also through a wrapper such as `env` or a shell such as `bash -c`. The prompt names the reason, such as `asks: git push always asks` or `asks: docker * is on your ask list (permissions.ask)`.

**An allowlist entry you write in the config file yourself still lets a plain command it covers run without asking,** under autopilot too, such as `{ prefix = ["git", "push"] }`, as long as no [deny entry](config.md#the-deny-list) matches it. Only the prompts can't add one. No allowlist entry covers a command that names a saved original.

For saved originals, as with autopilot's list, Zest guards against mistakes, not against a model hiding the path. A word it can't read, such as `$(echo ../home)/originals/*`, isn't checked, nor is a command that reads a folder above them, such as `grep -r … ~`. Under [`--isolate`](isolation.md) a command can't reach them at all.

### Zest commands that change Zest's rules

The model could otherwise let its own commands run: `zest permissions add allow 'rm *'` would change what runs without asking from then on. So these always ask, under autopilot too:

| Command | Reason |
|---|---|
| any `zest permissions` command; `zest config set`, `unset`, `add` or `remove` on any key | `it changes Zest's own config or permissions` |
| `zest update` | `it replaces the zest program` |
| `zest key login` | `it signs in to an account` |
| `zest key logout` | `it signs out of your account` |
| `zest key rm` | `it deletes your saved API key` |
| `zest sessions rm` | `it deletes a saved session` |
| `zest mcp login` | `it signs in to an MCP server` |
| `zest mcp logout` | `it deletes the sign-in of an MCP server` |
| any [`zest extension`](extensions.md#managing-extensions) command | `zest extension always asks`, since `add` and `pin` grant a module its doors |

- A `zest` command with a word Zest can't read asks too, as in `zest sessions $VERB`, or `xargs zest < words.txt`, whose added words the command line doesn't show.
- A link to `zest` under another name counts as `zest` when the command gives its path, as in `./zz update`. One found through `PATH` doesn't.
- Every other `zest` command, such as `zest config get model.id` or `zest sessions list`, is an ordinary command, and so is one that only prints help.
- Under autopilot an edit or a shell write into Zest's own config or state folders, or the file `--config` names, asks too, wherever they are: `autopilot asks: it writes to Zest's own config or state folder`.
- An allowlist entry you write yourself that covers the command lets it run without asking.

**Which config file a command changes.** Commands don't get your `ZEST_HOME`, so without a `--config` of their own they change the standard file. When that isn't the file this session uses, a line above the prompt names both: `it changes ~/.zest/config.toml, not the config file this session uses, /srv/zest/config.toml`. When Zest can't tell which file it is, such as after a change of `ZEST_HOME` or `HOME` in the same command or under `sudo`, the line says `it may change another config file than the one this session uses`.

### Why Zest asks

Every approval prompt has one muted line that says why Zest is asking, naming the part that caused it. With `--print` it is the `why:` line, and an editor over [ACP](acp.md) gets it in the permission request's description. The journal saves it as `reason`, and `--output jsonl` puts it on the `decision`. With autopilot on, it starts with `autopilot asks:`, except for a call that repeats one whose outcome is unknown and for a changed command tool, which read as below. With autopilot off it is one of:

| Reason | When |
|---|---|
| `asks: not on your allowlist` | a command no entry covers |
| `asks: not one plain command, which your allowlist can't cover` | a command with pipes, variables or more than one statement |
| `asks: a quoted word, which your allowlist never matches` | one plain command with a quoted or escaped word, such as `echo "two words"` |
| `asks: it throws away uncommitted git changes: git checkout -- .` and the like | a command that loses work: `git reset --hard`, `git clean`, discarding changes, deleting a stash or branch, or deleting what git ignores. It stands second behind another reason, such as `git push always asks` |
| `asks: the session root is your home folder or holds it` | a read or search there ([The read tool](read.md)) |
| `asks: PATH could run a program from the project in place of the allowlisted one` | a command on your allowlist or allowed for the session |
| `asks: the repository's git config sets …` | an [allowlisted git command](config.md#allowlisted-git-commands) held by the repository's config |
| `asks: outside the project`, `asks: a protected path`, `asks: a secret-looking file` | an edit, a read or a search |
| `asks: a read-only file, which the edit replaces anyway` | an edit of a file nobody has write permission for, also beside one of the three above |
| `asks: more than one hard link, may be outside the project` | a read or search of such a file ([The read tool](read.md)) |
| `asks: the MCP tool <name> isn't always allowed`, `… changed since you allowed it: …`, `… isn't what Zest saved when you allowed it: …` | an [MCP](mcp.md) call; the last for an editor's server |
| `asks: the extension <name> can use <doors>`, also with `<name> can read outside the project: …`, `asks: the extension <name> changed since you allowed <tool>: …` | a call of an [extension's tool](extensions.md#tool) |
| `asks: the command tool <name> changed since this session started` | a [command tool](command-tools.md) whose command, description or inputs changed in the config file since the session began, also under autopilot |
| `asks: git push always asks`, `asks: it replaces the zest program`, `asks: <entry> is on your ask list (permissions.ask)` and the like | a [command that always asks](#commands-that-always-ask) |
| `asks: it repeats an action whose outcome is unknown` | a call a crash interrupted, or an [MCP](mcp.md#results) or [extension](extensions.md#tool) call that timed out or that you stopped, or an MCP call whose connection broke |
| `asks: autopilot is off` | anything else, such as an edit inside the project |

For an edit of a file that an allowlisted command runs, the line also names the command, since the change then runs without another question: `asks: a protected path; make test runs this file without asking`. Zest names only what an entry says by itself: `make` with the makefile in the session's folder, `npm`, `pnpm` or `yarn` with the `package.json` there, and a script given by its path or first to a shell or an interpreter. **A line without a command doesn't mean that none runs the file.**

### Fork

`/fork` lists your own earlier prompts in this session, newest first; Enter forks from the selected one. `/fork <n>` forks from the n-th prompt counted from the start, as the list numbers them.

A fork is a new session that holds the conversation up to just before that prompt, with the prompt's text in the input to edit and send. It is saved with its first prompt. This session isn't changed and stays in `/resume`. The fork keeps the model, effort, session-only settings, autopilot and [read-only mode](#read-only-mode). Its cost starts from zero, and it gets no background shells, explore helpers or "allow these" answers; a line says how many background shells it stopped.

**Forking rewinds the conversation, not the files.** When tasks after that prompt changed files, `/fork <n>` lists them and asks:

- `/fork <n> undo` first undoes those tasks, newest first, by the rules of [Undo](#undo): every file that changed while a task ran goes back, yours too, and a file changed since is left alone. What the undos remove or replace is [kept](#what-undo-keeps). The new session tells the model which files went back. When an undo can't finish, nothing is forked, and Zest says what went back and what didn't. A task without a snapshot stops the undoing there: the fork still opens, and names the task that can't be undone.
- `/fork <n> keep` leaves the files as they are.

`/fork` isn't available while Zest is working, under `--print` or over ACP.

### Undo

`/undo` shows what taking back the last task that changed files would do, and changes nothing. `/undo yes` does it. Each further `/undo` goes one task further back, past tasks that changed nothing undo covers, and past one whose files are as they were before it, for as long as they are: after `git stash`, `/undo` leaves the task out, and after `git stash pop` it shows the task again. When an older task can be undone meanwhile, its plan names the task left out under `Passed over`.

A task is everything Zest does for one prompt you send: every command, edit, [hook](hooks.md) and [extension](extensions.md) it runs until it answers, and the background commands it starts.

**Read the plan before you answer:**

- **An undo can't be undone.** Zest [keeps each file it removes or replaces](#what-undo-keeps), though, so you can copy one back.
- **Your own changes can go back too.** Zest can't tell who wrote a file. A file that you, your editor or another program saved while the task ran goes back, and one made meanwhile is removed. The plan lists what no edit of the task touched under a heading of its own, and names another Zest session that worked in the folder meanwhile.
- **Stop a program that has a changed file open,** such as an app with a SQLite database. Undo brings back the file on disk, not what a program holds in memory, so the program can write the task's changes back.

**What goes back:** every path that changed while the task ran, with its content and its mode (its permission bits).

- A file the task made is removed, with a folder it made once that is empty.
- A file it deleted, renamed or replaced comes back.
- For a folder shown with a `/` at its end, only its mode goes back. `./` is the project folder itself.

**What stays as it is:**

| The plan says | What | What you can do |
|---|---|---|
| Leave alone | A path that you, another program or a later task changed since | `/undo overwrite` takes it back too |
| Leave alone | A folder that is gone or that a file or link replaced, and a folder with something in it where a deleted file stood | Move it yourself; `/undo overwrite` leaves it too |
| Leave alone, Closed now | Files in a folder you closed since | Open the folder and run `/undo` again |
| Not covered | A file older than the task, such as one git ignored until then or one the task moved in. Zest tells by the file's times, so one unpacked with `tar x` or copied with `cp -p` stays too | Delete it yourself |
| Not covered | Files in a folder the task itself closed | Check them yourself |
| Not covered | A file the task edited that git ignores, or that is outside the project | Change it back yourself |
| Not covered | Files in what is, or was before the task, a git repository inside the project | Use that repository's git |
| Commits and staged changes stay | What the task committed or staged; the plan says so when `HEAD` or the index changed | Use git |

Telling an older file from one the task made is a guess, but a wrong guess costs no file: what undo removes is kept.

**When it can't finish:** Zest checks every path afterwards and lists what didn't go back, and why. After a full disk, Ctrl+C, a closed window or a git that answers too late, what is back stays back, no file is half written, and the next `/undo` offers the rest. After a crash, the next start of Zest in the project finishes the file it was at, and the next `/undo` offers the rest.

A stopped undo can leave `.zest-undo-…` files beside yours. Zest clears them itself at its next start there or the next `/undo`. One in a folder you closed is named by each `/undo` until you open the folder. One in a folder you moved or replaced is named **only once**, by its old place: put the folder back and start Zest again, or rename the file yourself. **One that ends in `-old` is your version of the file: rename it back, never delete it.** Any other you can delete.

**When it refuses:** during a run; for a task whose background command still runs, unless the task before it touched none of the same files: then `/undo` offers that one (`/shells stop <id>` stops the command); and for a task [without a snapshot](#when-zest-takes-no-snapshots), or one whose background command was still running when Zest stopped. `/undo` then can't reach the tasks before that one either. `--print` and editors have no `/undo`, but a later terminal session can undo what theirs did.

The next prompt tells the model which task was undone, what went back and which of its edits are still there.

#### What undo keeps

Before `/undo yes`, `/undo overwrite` or `/fork <n> undo` removes or replaces a file, Zest moves it to `snapshots/<session>/kept/<number>/` in its [state folder](files.md), under its path in the project. The result says how many files were kept and in which folder. To get one back, copy it from there:

```sh
cp -p '<folder the result named>/src/notes.md' src/notes.md
```

- What is kept is what is there at that moment, also an edit you saved while the undo worked.
- A file that can't be kept, such as with a full disk, stays as it is, and the result names it with the reason. When `kept/` itself is closed or a link, `/undo yes` changes nothing and says what to do.
- A link is kept as a link. A named pipe, a socket or a device holds no content, so none is kept. A second file of the same name in one undo gets `~2` at the end of its name.
- **The kept files are deleted with their session,** by `zest sessions rm` or `sessions.retention_days`, and by nothing else. They take disk space until then.
- They can hold secrets, such as a copy of `.env` a task made. Only your account can reach them, and Zest never sends them to the model or tells it the folder.

When the project and the state folder are on two disks, Zest copies each file and compares the copy before the original goes. The copy has the content, permission bits and modification time, not the extended attributes. Up to 256 files at a time are missing from the project until their copies are safe, and 3,000 small files take a few seconds, or a minute on a slow disk.

Two rare cases can still lose a change:

- on two disks, what another program writes into a file it holds open, after Zest looked at the file for the last time;
- on a disk without hard links, such as exFAT, a file another program saves in the same instant Zest puts one there.

#### Limits of undo

Undo never takes back:

- what git ignores, files outside the project, network requests, `git push` and databases;
- what an [MCP](mcp.md) call changed, unless a command of the task ran both before and after it;
- `.git`, and the files of a git repository inside the project, one a task cloned or made included, also after [`--isolate`](isolation.md) moved its `.git` aside;
- what a command of a [`/review`](review.md) changed, or an extension outside the project;
- the content of a file or folder nobody could read before the task, where only the mode goes back;
- a folder that was empty before the task, and the mode of a folder with no file in it that git doesn't ignore;
- a file whose path git refuses to store. The task ends with `the undo snapshots leave out "<path>", which git refuses to store, so /undo can't take back changes there`.

A power cut soon after an `/undo` can still lose what the drive had only in its cache, and leave a folder with the mode it had while the undo worked.

#### When Zest takes no snapshots

Undo works from snapshots of the project's files that git doesn't ignore. Zest takes one just before a task's first command or edit, and more until the task ends. They work in a folder without git too. They are in `snapshots/<session>` in Zest's state folder, never in your repository, and are deleted with their session. They hold copies of your files, secrets that git doesn't ignore included, so only your account can read them.

What you change while Zest waits for your answer to a task's first action doesn't belong to the task, unless a `before_tool` hook is set.

| No snapshots, so no `/undo` | What you can do |
|---|---|
| The project's files that git doesn't ignore are over 200 MiB. Zest says so before the first task that would change files. When a task makes the project grow past the limit, Zest says so after the task, and `/undo` is off from that task on | Add what undo needn't cover to `.gitignore` and start a new session |
| git isn't installed; on a Mac without Apple's developer tools, the `git` it comes with counts as none | Install git |
| `PATH` finds `git` inside the project or its repository, or has an empty or relative entry ahead of it, since that `git` would be the project's | Correct `PATH` |
| The session root is your home folder or holds it, or lies in Zest's own folders, since snapshots would copy keys and sessions | Start Zest in a project folder |
| A snapshot took longer than 5 seconds | Start a new session |

The session's first snapshot starts as it opens and has no time limit. A task that would change files waits for it, with `taking the first undo snapshot` above the input, and Ctrl+C ends the wait. When a single snapshot fails for another reason, Zest says so. That task can't be undone, and neither can the tasks before it; later ones can.

[Development](../development.md#what-a-snapshot-holds-and-when-it-is-taken) has the internals.

### Autopilot

With autopilot on, every command, edit and [MCP](mcp.md) call runs without a prompt, except [the short list below](#what-autopilot-still-asks-for). It guards against mistakes, not against a model set on getting around it: a script, a build or code in `python -c` can do anything your account can. For work you don't trust, use [`--isolate`](isolation.md), which runs commands in a container. [`/undo`](#undo) takes back only file changes in the project, so commit first.

Shift+Tab, `/autopilot on|off` and `/settings` turn it on and off, also during a run. A session, a resumed one too, starts with it off unless Zest was started with `--autopilot`, `agent.autopilot = true` is in the [config file](config.md) or you saved it as on in `/settings`. A fork keeps the mode of the session it comes from. It can't be turned on when the session root is your home folder or holds it, since then every file you own would be inside the project; a notice says so when a saved setting asks for it.

#### What autopilot still asks for

Each entry's link leads to what asks and what runs, command by command.

- **[Deleting outside the project](autopilot.md#deleting-outside-the-project):** `rm`, a deleting `find`, `mv` from there or `rsync --delete`, also through a wrapper, a link, `..` or a path Zest can't read. `/tmp` doesn't count: `rm -rf ~/old` asks, `rm -rf /tmp/x` runs.
- **[Deleting the project's `.git` folder](autopilot.md#deleting-the-projects-git-folder)** or anything in it, or the project folder itself: `rm -rf .`, `find . -delete`.
- **[Deleting a folder that is its own git repository](autopilot.md#deleting-a-folder-that-is-its-own-git-repository),** such as a clone in `vendor/lib`.
- **[Deleting what git ignores](autopilot.md#deleting-what-git-ignores),** such as `.env` or a data folder. Folders that can be rebuilt, such as `node_modules` or `dist`, don't ask.
- **[Changing files inside a `.git` folder](autopilot.md#changing-files-inside-a-git-folder)** through a search that reaches it: `find . -type f -exec sed -i … {} +`.
- **[Git hooks and git config](autopilot.md#git-hooks-and-git-config):** a write to `.git/hooks` or `.git/config`, or a `git config` that changes a setting.
- **[Git work](autopilot.md#git-work)** that loses work, leaves your machine or runs a program: `git push`, `git reset --hard`, `git checkout -- .`.
- **[Editing a secret-looking or read-only file](autopilot.md#edits-of-secret-looking-and-read-only-files)** with the edit tool, such as `.env` or `server.pem`. A shell command that writes one isn't checked.
- **[Writing to your settings](autopilot.md#writing-to-your-settings):** a file or folder in your home folder whose name starts with a dot, such as `~/.zshrc`, `~/.ssh` or `~/.config`, by a command or an edit.
- **Changing Zest itself:** a write to its config or state folders, and [a `zest` command](#zest-commands-that-change-zests-rules) that changes its config or permissions, updates it, deletes a key or a session, signs in or out of an account or an MCP server, or manages an [extension](extensions.md#managing-extensions).
- **Reading what a filter took out:** a command that names a filtered call's [saved original](extensions.md#output_filter), which Zest keeps for you, not for the model.
- **Running as another user:** `sudo`, `su`, `doas`, `pkexec`, `run0` and `sudoedit`.
- **[Downloads and programs Zest can't see](autopilot.md#downloads-and-programs-zest-cant-see):** `curl … | sh`, `curl … | python3 -`, `bash $X`.
- **Publishing:** `npm`, `pnpm` and `yarn publish`, `cargo publish`, `docker push` and `gh release create`.
- **[Changing or deleting in the cloud and on GitHub](autopilot.md#cloud-tools-and-github):** `terraform apply`, `kubectl` and `gh` commands that change something, and `aws`, `gcloud` and `az` commands that delete. What those three create or change runs.
- **[Wiping a disk](autopilot.md#disks):** `mkfs`, and `dd` to a device.
- **[A command Zest can't read or check](autopilot.md#commands-zest-cant-read-or-check):** `$CMD foo`, text given to `fish`, or one too long or too nested.

Four more kinds of call ask:

- a read or search of a file with [a secret-looking name](read.md#when-it-asks), by the `read` or `search` tool;
- a command on your [ask list](config.md#the-ask-list), which is empty until you add to it, and one a [`/review`](review.md) reviewer or adjudicator runs, unless your allowlist or a command you allowed for the session covers it, since whoever wrote the change controls what it reads;
- a call that repeats one whose outcome is unknown, since a crash interrupted it, or an [MCP call](mcp.md#results) timed out or you stopped it;
- a call of a [command tool](command-tools.md) that changed in the config file since the session started, since the model still has its old description.

The prompt names the reason and the part that matched, such as `autopilot asks: it deletes outside the project: ~/old`. With `--print` and no terminal nobody can answer, so such a call doesn't run, the model is told why, and Zest exits 3. [The deny list](config.md#the-deny-list) still refuses its commands, and a command on [the allowlist](config.md#the-allowlist) runs without asking.

When a command commits files whose names suggest secrets, Zest [names them](autopilot.md#files-with-secret-names-in-a-commit) and doesn't stop.

#### What autopilot doesn't notice

Autopilot watches files, git and the commands above. These run without asking:

- **overwriting a file outside the project,** by `cp`, `mv`, `truncate`, `>`, the `edit` tool or another writer, unless it is one of your settings or a file named above; [`/undo`](#undo) doesn't bring it back. Deleting there asks;
- **a database, a web request or another cloud tool:** `psql`, `DROP TABLE`, a `curl` that changes something;
- **credentials and sending files away:** `gh auth token`, `aws configure export-credentials`, `scp`, `rsync` to a host;
- **a secret file read or written by a command,** such as `cat .env`;
- **a file that some programs' options name,** such as `rsync --log-file=…` or `find -fprint …`, one that `gpg` names itself (`gpg ~/.zshenv.gpg` writes `~/.zshenv`), and a copy that `find -exec cp` or `xargs cp` makes;
- **what a script does,** including a `cd` or a variable in one the command sources (`. ./env.sh; rm -rf out`);
- **what a program written in the command does** in another language: `python3 -c '…'`, `perl -e`, `node -e`, `osascript -e` and an `awk` program can write or delete any file, outside the project too;
- **a download saved to a file and then run** (`curl -o x.py …; python3 x.py`), or fetched into a `$(…)` by a program other than `curl` or `wget`;
- **a command run through a program Zest doesn't follow:** `ssh`, `tmux`, `screen`, `parallel` or `gdb`;
- **what another program's own code or commands do:** a program or a file that `sqlite3` runs or reads with `.shell`, `.system`, `.read`, `-init` or a `|` before its name, or a `:!` in `vim`;
- **a program git runs because of a variable** such as `GIT_PAGER`, `GIT_EXTERNAL_DIFF` or `GIT_SSH_COMMAND`, or because of the settings or hooks that `GIT_CONFIG_COUNT`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_GLOBAL` or `GIT_TEMPLATE_DIR` brings in;
- **a change of who may use a file** (`chmod`, `setfacl`), and a write by an editor's own code (`emacs --eval`);
- **some links:** a hard link that was there before the command, one the command makes whose name or target Zest can't read, one inside a folder the command moves or copies, and one that leads to `/dev/stdin`;
- **a variable whose value Zest would have to work out,** such as `${X%/*}`, `${X:-~/.zshrc}` or one that `$(…)`, a file or a `declare -n` gives; a path that only one combination of several variables' values gives; and the arguments after `set -- "$@" …` when Zest doesn't know what `$@` holds. A delete of such a path still asks;
- **an option in words `xargs` reads from input Zest can't see** (`cat list | xargs git reset`).

To be asked for some of these, list them in the config file:

```toml
[permissions]
ask = [
  { prefix = ["psql"] },
  { prefix = ["aws"] },
  { prefix = ["docker"] },
  { prefix = ["ssh"] },
  { prefix = ["scp"] },
  { prefix = ["gh", "auth", "token"] },
]
```

### Read-only mode

Read-only mode is for investigating or planning without changing anything. It isn't an instruction to the model: Zest itself refuses a call to any tool that could change your files or run a command, though the model's tool list still shows it, and nothing runs, whatever the model, a project file or a tool's output says, also under autopilot or with an allowlist entry that would match.

- Allowed: `read`, `search`, `explore`, `web_search` and `web_fetch` while [web search](web.md) is on, `skill` (it only loads instructions), `shell_output` and `shell_watch`, which read the output of a [background command](background-shells.md) started before read-only mode was turned on and watch it, and, in a session with MCP tools, the [toolbox](mcp.md) for its `list`, `search` and `open`; its `call` is refused, naming the tool, and nothing runs.
- Allowed with less: the tools of your [extensions](extensions.md#tool). Their `exec`, `files.write`, `http` and `net` doors are closed; the others stay open, so such a tool may still write to its own `state` folder, which lies outside the project, ask the model and ask you.
- Refused: `bash`, `shell_stop`, `edit` and [command tools](command-tools.md), and no [MCP](mcp.md) tool runs. Every command stays out, read-only-looking ones such as `git log` or a test run included, since a command can always change something.
- No [hook](hooks.md) runs, `before_tool`, `after_tool` and `turn_end` alike, since a hook runs a command.
- [`/review`](review.md)'s reviewer and adjudicators, and the explore helper, get the same limits: no `bash` and no hooks.

`zest --read-only`, `zest --print --read-only` and `zest acp --read-only` start in it, and so does every start with `agent.read_only = true` in the [config file](config.md), which `zest config set agent.read_only true` and the Read-only row of `/settings` write; `/read-only` never saves it. `/read-only on|off`, its picker and `/settings` switch it between tasks, never during a run. Turning it on is immediate and says how many background commands still run: they keep running, the model can still read and watch their output but can't stop them or start new ones, and `/shells stop <id>` stops one. Turning it off always asks first. [`/undo`](#undo) still works: it is your own action, not the model's, and only puts back what earlier tasks changed. `/new` and [`/fork`](#fork) keep the current mode, and a resumed session starts in the mode it was left in, or in read-only mode when Zest was started with `--read-only` or `agent.read_only = true`.

Read-only mode wins over autopilot: autopilot may stay on but has nothing to let through, so no start line says that it is on. A session that starts read-only says why, on stderr with `--print` and as a `notice` update right after `session/new` or `session/resume` in `zest acp`: `read-only mode is on (--read-only): no commands, no file changes`, with `(config file)` when `agent.read_only` sets it, or `(as the session was left)`. The line is short; what it stands for is the list above: no command, edit, command tool, MCP tool or hook runs, and an extension's tools go without their `exec`, `files.write`, `http` and `net` doors. While read-only mode is on the line under the input shows `read-only` in the accent color and autopilot's label muted. `/status` says commands and edits never run, `/settings` shows it, the [journal](journal.md) records it, and `--output jsonl` and an editor's `read_only` option report it.

The first message of a session that starts read-only, and the first prompt after a switch, tell the model the mode and which tools it may use; after a compaction the next message says it again. The system prompt and the tool list stay as they were, so the prompt cache holds ([why](../development.md#why-a-conversation-only-grows)).

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success, and quitting the interactive UI however you quit. For a run it means that the run ended normally, not that the task succeeded: the model may have said that it failed, or a [deny entry](config.md#the-deny-list), a [hook](hooks.md) or an [extension](extensions.md) may have blocked a call. In [JSON Lines](jsonl.md) such a call has a `decision` with `allowed: false` and `source` `deny-rule`, `hook` or `extension`, and an `action_result` with `not_run_reason: "denied"`. |
| 1 | A runtime or provider error, a broken response, a failed write to stdout, a [`turn_end` hook](hooks.md#what-a-hooks-result-does) that still fails after Zest sent the model back 3 times or, with `--print`, that couldn't run or finish, a third reply cut off at the output limit in one run, or a `--print` [`/review`](review.md#with---print) that isn't complete for another reason than those of codes 4 and 5. |
| 2 | A usage or config error, such as an unknown flag, an invalid config file, no API key, a bad `OTEL_*` or `ZEST_RELEASES_URL` variable, no session to resume, a folder `--isolate` refuses ([Isolation](isolation.md)), a `--print` prompt too large for the model's context window ([Compaction](config.md#compaction)), or a `--print` [`/review`](review.md#with---print) that can't start, such as with nothing to review, or [`/agent`](agent.md#with---print), such as with an unknown name. |
| 3 | The run finished, but at least one action didn't run because nobody could approve it (`--print` without a terminal or in the terminal's background), also when a [watched background shell](background-shells.md) started another turn after it. |
| 4 | The run stopped at a limit: turns, tool calls or cost (`agent.*` in the config file), or [the same call again and again](#when-a-run-stops-at-a-limit). |
| 5 | The model refused, or the conversation can't continue (the context limit, or a failed compaction). |
| 6 | A [`/review`](review.md#with---print) with `--print` finished, and at least one Critical or High finding wasn't refuted. |
| 130 | Interrupted, with Ctrl+C or a signal: a `--print` run, also while it waits for a [watched background shell](background-shells.md), Zest while it starts, or the welcome screen or a session still opening. In the terminal UI, one signal while no run is in progress quits with code 0. |
| 141 | A command that only shows something stopped because the reader of its output had gone, as in `zest sessions list \| head -1`. It says nothing, as `git`, `grep` and `cat` don't; a shell shows the same code for them. These are `--help`, `zest help`, a command that prints its help, such as `zest config` alone, `zest version`, `zest config show`, `path`, `get` and `check`, `zest key status`, `zest sessions list`, `zest agents list`, `zest mcp list`, `zest extension list` and `zest permissions list`. Every other command, `--print` included, reports the lost output and exits 1. |

When several apply, the first in this order wins: 130, 2, 1, 5, 4, 6, 3, 0.

### When a run stops at a limit

- **Turns, tool calls or cost:** Zest first asks the model, with no tool allowed, for a short summary of what is done, what isn't and what to do next, and shows it as the final answer. The exit code is 4 whether or not a summary came.
- **Repeated calls:** when the model asks for the same tool call with the same input 6 times within 10 tool calls, and the first 5 all got the same result, the 6th doesn't run and the run stops. The ID in the result of a background start or an `explore` call doesn't make it a different one, so a reply that starts the same background command 6 times stops too, even on purpose.
- **Output limit:** Zest discards a reply cut off there and asks the model to continue in smaller steps, at most twice per run.

### Signals

- SIGINT, SIGTERM and SIGHUP stop the run or an [`/undo`](#undo) as Ctrl+C does. A second one kills the commands and MCP servers still running and quits at once, with code 130. A third exits even while the terminal UI is still shutting down.
- Once Zest said that it waits for an MCP server to stop ([MCP servers](mcp.md)), one signal is enough: it kills the servers, and Zest still finishes its `--trace` file and sends its last telemetry. One more exits at once.
- SIGQUIT prints the stack of every goroutine on stderr and exits with code 2. It first kills the running commands and the MCP servers and gives the terminal back; one more signal during that waits at most two seconds more.
- A forced exit doesn't wait for a stuck terminal or a stderr nobody reads: a message is dropped after a second.

### Processes a command leaves running

A command that Zest isn't allowed to stop, such as one running `sudo`, holds it up for about 6 seconds after its time limit or your Ctrl+C. Zest then goes on, and the result says that the command, or the part of it that Zest couldn't stop, still runs, names its process group and says how to end it.

A process a `bash` call leaves running with `&`, also under `nohup`, is stopped when the call's command ends, and the result tells the model so, so it doesn't take the process for running; under `--isolate` the process ends with its container and the result doesn't mention it. A dev server has to run as a [background command](background-shells.md).

## Environment variables

| Variable | What it does |
|---|---|
| `ANTHROPIC_API_KEY` | The Anthropic API key, when there is no key file `api-key`. `provider.anthropic.api_key_env` in the config file names another variable. Zest removes it from every command's environment. |
| `ANTHROPIC_BASE_URL` | Send Anthropic model requests to this endpoint instead of `https://api.anthropic.com`, under the rules of `provider.anthropic.base_url`. Zest shows the endpoint at startup when it isn't the default. |
| `OPENAI_API_KEY` | The OpenAI API key, when `provider.name` is `openai` and there is no key file `openai-api-key`. `provider.openai.api_key_env` names another variable. Zest removes it from every command's environment, whichever provider is in use. |
| `OPENAI_BASE_URL` | Send OpenAI model requests to this endpoint instead of `https://api.openai.com/v1`, under the rules of `provider.openai.base_url`. |
| `GEMINI_API_KEY` | The Gemini API key, when `provider.name` is `gemini` and there is no key file `gemini-api-key`. `provider.gemini.api_key_env` names another variable. Zest removes it from every command's environment, whichever provider is in use. |
| `GOOGLE_GEMINI_BASE_URL` | Send Gemini model requests to this endpoint instead of `https://generativelanguage.googleapis.com`, under the rules of `provider.gemini.base_url`. |
| `OPENROUTER_API_KEY`, `AI_GATEWAY_API_KEY`, `XAI_API_KEY` | The API keys for [OpenRouter](openrouter.md), [Vercel AI Gateway](vercel.md) and [Grok](grok.md), under the same rules. |
| `OLLAMA_HOST` | Where [Ollama](ollama.md#the-address) listens, as Ollama's own programs read it, instead of `http://localhost:11434/v1`. |
| `ZEST_HOME` | An absolute path; Zest keeps its config and state there instead of the standard folders. Zest refuses to start a session whose root is that folder or holds it ([Where Zest keeps its files](files.md)). |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME` | Move the config folder to `$XDG_CONFIG_HOME/zest` and the state folder to `$XDG_STATE_HOME/zest`, on Linux and macOS, when `ZEST_HOME` isn't set. Zest refuses to start a session whose root is the folder either one puts there or holds it ([Where Zest keeps its files](files.md)). |
| `CI`, `GITHUB_ACTIONS` | When either is set, the release check is off and `zest update` refuses to run. |
| `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` | Every request Zest makes goes through the proxy these name, as Go's HTTP client reads them: model requests, remote MCP servers and their sign-in, the release check and `zest update`. `HTTPS_PROXY` covers `https` addresses, `HTTP_PROXY` `http` ones, and `NO_PROXY` lists hosts to reach directly; requests to the local machine never use a proxy. The address is an `http`, `https`, `socks5` or `socks5h` one with a host and, when it names one, a port from 1 to 65535, without a path, `?` or `#`, which a password must hold percent-encoded (`%2F`, `%3F`, `%23`); without a scheme it is an `http` one. Any other address stops every command that sends requests with exit 2, saying whether Zest can't read it or doesn't support its kind, without showing it. `https_proxy` and `http_proxy` are read only when the variable in capitals isn't set. |
| `ZEST_SYMBOL_WIDTH` | `1` or `2`: how many cells the terminal gives symbols Unicode marks as ambiguous width, such as `─`, `›` and `…`, instead of measuring it at start. Unset, the session prints `§` once at start and asks the terminal where the cursor went; when it moved two cells, as in terminals set up for Chinese, Japanese or Korean, Zest draws one-cell stand-ins (`─` as `-`, `│` and `┃` as `\|`, `•` as `*`, `·` as `-`, `…` as `.`, `◆` as `*`, `◇` as `o`, `◎` as `@`, `→` and `›` as `>`) for the whole session, in what the model writes too. No answer within 300 ms means one cell. Any other value is refused with exit code 2. |
| `ZEST_HOOK` | Zest sets it for a [hook](hooks.md#what-a-hook-gets-on-stdin) to the hook's event, and a Zest started with it leaves out the hooks that could start it again without end. Leave it unset. |
| `ZEST_COMMAND` | On Linux, Zest sets it for each command and hook it runs to a number of that command's own, so it can tell which one started a process that detached itself, and stops that process when its own command ends. Leave it unset. |
| `ZEST_RELEASES_URL` | Replaces the address of the release source, for tests ([The release check](release.md#zest_releases_url)). Leave it unset. |
| `HOME` | Your home folder: where the standard config and state folders are, unless `ZEST_HOME` is set, and the home of `~/.agents/`. Without `HOME`, Zest stops with an error, also when `ZEST_HOME` is set. |
| `PATH` | Where Zest finds `bash` and the other programs it starts, such as `docker` or `podman`, `git` and the clipboard tools, and where `zest config check` looks up allowlisted commands. Commands get it unchanged. |
| `BROWSER` | The program Zest opens a sign-in address with, for `zest mcp login`, `zest key login`, the welcome screen and `/settings`, split on spaces, with the address added as its last argument. Without it, `open` on macOS and `xdg-open` elsewhere. When it is set, `zest key login`, the welcome screen and `/settings` use it over SSH too, instead of refusing a ChatGPT sign-in or asking for OpenRouter's code. |
| `NO_COLOR` | Any value but empty, such as `1`, `yes` or even `0`, as [no-color.org](https://no-color.org) says: the session draws without colors; every kind of line keeps its symbol. |
| `WSL_DISTRO_NAME`, `WSL_INTEROP`, `WAYLAND_DISPLAY`, `DISPLAY` | On Linux, pick the tool Ctrl+V reads a clipboard image with: Windows' clipboard under WSL, `wl-paste` under Wayland, `xclip` under X11 ([Images](images.md)). |
| `TERM`, `TERM_PROGRAM`, `KITTY_WINDOW_ID`, `GHOSTTY_RESOURCES_DIR`, `TMUX` | With `ui.notify = "auto"`, tell the session which terminal it runs in, to pick how it notifies you ([Desktop notifications](config.md#desktop-notifications)). |
| `ZEST_INSTALL_DIR` | The folder the install script installs into, instead of `~/.local/bin`. |

### The environment of the commands Zest runs

Every command Zest runs for the model, whether a `bash` call, a [command tool](command-tools.md) call or a [hook](hooks.md), gets your environment without any provider's API key variable (`ANTHROPIC_API_KEY`, `AI_GATEWAY_API_KEY`, `GEMINI_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `XAI_API_KEY` and the one `api_key_env` names), the `OTEL_EXPORTER_OTLP_HEADERS` variable and its per-signal forms, any `ZEST_*` variable except `ZEST_HOOK`, which names the hook event a command runs under ([hooks.md](hooks.md#what-a-hook-gets-on-stdin)), `BASH_ENV`, `ENV` and `CDPATH`, which would let `cd dir` go somewhere other than the folder the command names. Zest adds these, replacing any value you had:

| Variable | Value | Why |
|---|---|---|
| `AGENT` | `zest` | A script can tell that an agent runs it, and which one |
| `ZEST` | `1` | A script can tell that Zest runs it |
| `GIT_TERMINAL_PROMPT` | `0` | Git fails instead of waiting for a password no one can type |
| `GIT_EDITOR`, `GIT_SEQUENCE_EDITOR` | `false` | `git commit` without `-m` and `git rebase -i` fail at once instead of waiting for an editor no one can use |

Under `--isolate` the command's container gets these as well, but none of your own variables: see [Isolation](isolation.md).
