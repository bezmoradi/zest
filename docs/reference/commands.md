# Commands

Every command, flag and slash command in Zest, as `zest --help`, each subcommand's `--help` and `/help` in the session list them. The one flag left out is `--eval-off`, a hidden flag for [evals](../evals.md) that `zest --help` doesn't list either.

```text
zest [flags] [prompt]       open the interactive session, or run once with --print
zest config show|path|check show, locate or check the config file
zest config set <key> <value>  set one key in the config file
zest key set|status|rm      store, check or remove the API key
zest sessions list|rm <id>  list or delete saved sessions
zest mcp list|login|logout  list MCP servers and their tools, or sign in to a remote one
zest acp                    serve an editor over the Agent Client Protocol, version 2
zest acp setup              set up the API key and the model, as an editor's sign-in
zest update                 replace this zest with the newest release, if there is one
zest version                print Zest's version; zest --version does the same
zest help [command]         print help for a command; --help or -h works on every command too
```

A subcommand given arguments it doesn't take exits with code 2 and says what it takes, such as `zest: zest sessions rm takes the ID of one session` or `zest: zest version takes no arguments`.

## `zest`

```text
zest [flags] [prompt]
```

Without `--print`, `zest` opens the interactive session in the current folder, and sends `prompt` at once if you give one; it needs a terminal on standard input and output, one that can move the cursor (`TERM` set and not `dumb`, so not Emacs' `M-x shell`) and a UTF-8 locale (`LC_ALL`, `LC_CTYPE` or `LANG` naming no character set, or UTF-8), and exits with code 2 without them. When no API key is set up yet, it first opens the [welcome screen](#the-welcome-screen), then the session. It never shows it once a key exists, with `--print`, or when `key_source` names a source Zest can't store a key in. With `--print`, it runs one request and exits; the request is the arguments joined by spaces, or standard input (up to 1 MiB) when there are none. When there are arguments and standard input isn't a terminal, as in `git diff | zest --print "write a commit message"`, Zest reads standard input to its end (up to 1 MiB, UTF-8 text) and sends it after the arguments and a blank line; input that holds only blank lines adds nothing. Zest waits at most 3 seconds for the first byte: when none arrives, as when a program starts `zest --print` with a pipe it never writes to, it prints `zest: no input arrived on stdin within 3 s; sending the prompt alone` on stderr and sends the arguments alone. Once input starts, it waits for its end, however slowly it comes. Without arguments, standard input is the whole request, so Zest waits for it without a limit.

Flags count only before the first prompt word; everything from it on is prompt text, so `zest -p explain what --model does` asks about `--model` and `zest "fix it" --print` opens the session with `fix it --print` as its prompt. `zest version`, `zest config` and the other commands below take their flags anywhere.

| Flag | What it does |
|---|---|
| `-p`, `--print` | Run once, without the full-screen UI, and print the final answer on stdout. Actions and their results go to stderr. Approval prompts go to the controlling terminal; without one, calls that need approval are denied. |
| `--output text\|jsonl` | With `--print` only. `text` (the default) prints the final answer; `jsonl` writes the run as JSON Lines on stdout ([JSONL output](jsonl.md)). |
| `--autopilot` | Start with [autopilot](#autopilot) on: commands and edits run without asking, except the few autopilot still asks for and a command [the deny list](config.md#the-deny-list) refuses. The model can then run most commands as you. Never use it on input you don't control. Refused with exit code 2, before anything is sent, when the session root is your home folder or holds it: start Zest in a project folder. |
| `--read-only` | Start in [read-only mode](#read-only-mode): the model gets only the tools that can't change anything, and no command, edit, command tool, MCP tool or hook runs. Also with `--print` and `zest acp`. Never saved in the config file. |
| `--isolate` | Run each `bash` command without asking, in a new Docker or Podman container that sees only this folder and has no network ([Container isolation](isolation.md)). Overrides `shell.runner` in the config file; `--isolate=false` runs commands on your machine even when the config file says `container`. |
| `--clean` | Start without [skills](skills.md), [hooks](hooks.md), [MCP servers](mcp.md) and [command tools](command-tools.md), to find out whether one of them causes a problem. Zest says so at start, on stderr with `--print` and as a notice in the session. It keeps everything else: your `AGENTS.md` files, the config file, the allowlist, `--autopilot`, the `read` tool and your theme. It applies to this run only, `/reload` and `/new` included, and isn't saved with the session. A session resumed with `--clean` keeps the tool list it started with, so if the model calls one of its MCP or command tools, Zest refuses the call as an unknown tool and nothing runs. Subcommands such as `zest sessions` don't take it: they exit with code 2. |
| `--trace` | Write a debugging trace of each session to `logs/trace-<session-id>.jsonl` in Zest's state folder, with mode 0600: the exact requests, each response's timings, retries, approval decisions with their reasons, tool and hook durations, and the messages to and from MCP servers. It holds file contents and command output like the session journal, never the API key. See [The trace file](trace.md). |
| `--effort <level>` | The effort level every request asks for, such as `low`, `medium` or `high`: 1 to 32 lowercase letters or underscores, sent as `output_config.effort`. It overrides `provider.anthropic.effort` in the config file for this invocation, or `provider.openai.effort` under OpenAI, where it is sent as `reasoning.effort` ([OpenAI](openai.md)); the API rejects a level the model doesn't support. Any other value, an empty one included, is refused with exit code 2 before anything is sent. In the session, `/effort` changes it. |
| `--image <file>` | With `--print` only; repeat it for more. Attach this PNG, JPEG, GIF or WebP image to the prompt, scaled down when it's too big for the API ([Images](images.md)). A file that is missing or isn't such an image is refused with exit code 2 before anything is sent. In the session, write `@path` or drop the file in instead. |
| `--model <id>` | The model for a new session. The default is `model.id` from the config file, `claude-opus-5-5` unless you change it, or `gpt-6.2-sol` under OpenAI; `zest config show` shows the one in use. It takes what `model.id` takes, 1 to 256 bytes with no spaces or control characters; any other value, an empty one included, is refused with exit code 2 before anything is sent or a session is touched. A resumed session continues with the model it last used (the one `/model` last chose); `--model` with a different one switches it, as if you typed `/model <id>` right after resuming, says so, and records the switch. `model.id` in the config file never changes a resumed session. In the interactive session it applies to the session opened at start, not to one you open with `/resume`. |
| `--resume <id>` | Resume the session with this ID. `zest sessions list` shows the IDs. A session keeps the runner its commands started with, so resuming a local session with `--isolate` (or `shell.runner = "container"`), or an isolated one without it, is refused with exit code 2. A session saved in another [journal version](journal.md#versions), such as one saved by Zest 0.1.0, is refused with exit code 1 and left as it was. |
| `--continue` | Resume the latest session for the current folder, with the same rules as `--resume`. Can't be used with `--resume`. |
| `--config <path>` | Use this config file instead of `config.toml` in Zest's config folder. Works with every command. A file that doesn't exist is an error, except for `zest config set`, which creates it, and `zest config path`, which only prints the path. |
| `-h`, `--help` | Print help. |
| `--version` | Print Zest's version, the same line as `zest version`. |

`--autopilot` is never read from the config file or the environment.

## `zest config`

Zest reads one config file: `config.toml` in its config folder, or the file `--config` names. It never reads config from the project. [The config file](config.md) lists every key.

| Command | What it does |
|---|---|
| `zest config show` | Print the effective config, every key with its value after defaults, the file and the environment, and which key source is in use. It never prints the key. |
| `zest config path` | Print the config file and the folders Zest uses: config folder, each provider's key file, themes, state folder, sessions and logs, with the paths lined up in one column. Works even when the config file is missing or invalid. |
| `zest config check` | Check the config file and its `ui.theme` the way starting Zest does, and print a `warning:` line when other users can read the file, for each allowlist entry that can run code the project controls, and when `model.id` can't be found in the provider's model list, which it asks for with one request (`GET /v1/models`). Exits 0 for a valid file or no file, 2 for an invalid one or a theme that can't be loaded. |
| `zest config set <key> <value>` | Set one key that holds one value, such as `model.id` or `agent.max_run_cost_usd`, in the config file in use, keeping every other byte of it, and print `Set <key> = <value> in <path>.` The new file must pass the same checks as loading, and a new `ui.theme` must load as starting Zest loads it, so it names a built-in theme or a usable theme file, or nothing is written and it exits 2 with the problem. It refuses `schema_version`; `permissions.allow`, whose entries `a` at an approval prompt and `/allowlist-defaults` add; `permissions.allow_mcp_tools`, whose entries `a` at an MCP approval prompt adds; and `permissions.deny`, `mcp.servers`, `tools` and `hooks`, which you edit by hand ([details](config.md#changing-the-file-with-zest-config-set)). |

`zest config` alone prints its help.

## `zest mcp`

| Command | What it does |
|---|---|
| `zest mcp list` | Start each MCP server in the config file and print whether it connected, its tools under the names the model sees with each one's fingerprint, and the tools left out, or why it is off. Exits 1 when a server is off. |
| `zest mcp login <server>` | Sign in to a remote server: print the sign-in address, open it in the browser (`$BROWSER`, else `open` or `xdg-open`), wait up to 5 minutes, and save the tokens in `mcp-tokens.json`, mode 0600. With `client_id` in the server's table it asks for the client secret first, or reads it from stdin. |
| `zest mcp logout <server>` | Forget the saved sign-in of a remote server. |

A server name that isn't in the config file, or `login` for a server Zest starts, exits 2. [MCP servers](mcp.md) has the details.

## `zest acp`

```text
zest acp [--isolate | --isolate=false] [--model <id>] [--effort <level>] [--read-only]
zest acp setup
```

The agent an editor starts: it speaks the Agent Client Protocol, version 2, on stdin and stdout, and takes its prompts, approvals and sessions from the editor. `--isolate`, `--model` and `--effort` mean what they mean for `zest`. `zest acp setup` opens the [welcome screen](#the-welcome-screen), as the sign-in an editor runs in a terminal. It exits 0 when the editor closes its stdin or sends SIGTERM. [Editors over ACP](acp.md) has the details.

## `zest acp setup`

```text
zest acp setup
```

Opens the [welcome screen](#the-welcome-screen) on the terminal, for an editor's sign-in, and ends with `Setup is done.` It needs a terminal and exits 2 without one, and takes no arguments.

## The welcome screen

`zest` shows it when no API key is set up yet, and `zest acp setup` always does. It asks two things and writes each answer you change, as `zest key set` and `zest config set` would:

1. **API key.** While you type or paste, it shows only `********` and how many characters the key has, such as `******** 108 characters`, never the key or one mark per character. A key with a space or a control character is refused, and the screen stays on the key. An error shown after Return/Enter goes away as soon as the field holds a key that would pass, while you type or paste; a new one appears only on Return/Enter. Return/Enter checks the key first with one model-list request (`GET /v1/models`, as `zest config check` does), showing `checking…` while it runs, then stores it in the key file with mode 0600: `✓ API key  works, stored in the key file`. A key Anthropic refuses (status 401) shows `✗ Anthropic refused this key`, empties the field and stores nothing. When the check can't finish, such as with no network, no answer within 10 seconds, another error status, or a gateway with no model list, the key is stored anyway, with `! API key  stored in the key file, not checked` and the reason, so setup works offline and behind a gateway. Zest doesn't check the key's prefix. When a key is already set, Return/Enter on an empty field keeps it, without a check. When `key_source` is `env`, it leaves the key to you.
2. **Default model** (`model.id`): a numbered list of Claude Fable 5.2 (the most capable, at twice Opus's price), Opus 5.5 (very capable), Sonnet 5.5 (balanced) and Haiku 5.5 (the fastest and cheapest), each with its price per million input and output tokens. Opus 5.5, the default, is preselected. Up and Down move, the digits 1 to 4 jump to a row, and Return/Enter chooses. Esc goes back to the key step, when the screen started with it. Choosing the model already set writes nothing.

It ends with what it set, the spending limit, effort and theme in use, and that `/settings` changes them. Ctrl+C stops it with exit code 130: what it already wrote stays, and nothing more is written.

## `zest key`

Zest reads the API key from the provider's own key file in the config folder, `api-key`, or `openai-api-key` when `provider.name` is `openai`, if that file exists, else from the provider's variable: `$ANTHROPIC_API_KEY`, or `$OPENAI_API_KEY`. `key_source` in the config file makes it use only the source it names ([The API key](keys.md)).

| Command | What it does |
|---|---|
| `zest key set` | Read the key from the terminal without echo and store it in the current provider's key file with mode 0600. It never reads an argument or standard input, and exits 2 without a terminal. |
| `zest key status` | Say where the key comes from, without printing it. Exits 0 when a usable key exists, 2 when none does. |
| `zest key rm` | Delete the current provider's key file. Exits 0 whether or not there was one. |

`zest key` alone prints its help.

## `zest sessions`

| Command | What it does |
|---|---|
| `zest sessions list` | List saved sessions, the most recent first: ID, last activity, model and folder, and, for a session Zest can't read, why, in parentheses after them, or for a fork `(fork of <id>)`, naming the session it came from. |
| `zest sessions rm <id>` | Delete a saved session, with its [saved full outputs](read.md#saved-full-output). A session another Zest process is using isn't deleted. |

`zest sessions` alone prints its help.

## `zest update`

Asks GitHub for the latest release and, when it is newer than the running Zest, downloads the archive for this machine and the release's `SHA256SUMS`, checks the archive as the install script does, and replaces the `zest` that runs in place. It prints `Updated Zest from vX to vY; the new version runs from the next start.`, or `Zest vX is up to date (the latest release is vY).`, and exits 0. Any failure leaves the old `zest` unchanged and exits 1; when the folder that holds `zest` isn't writable, it prints the install command instead. With `CI` or `GITHUB_ACTIONS` set it refuses with exit code 2. [`zest update`](release.md#zest-update) has the details.

## `zest version`

Prints `zest` and its version, such as `zest v1.0.0`.

## In the session

Type these at the input of the interactive session, which says `Ask Zest to do something` while it is empty. `/help` lists them.

When the window's width changes, Zest waits until the resizing stops for 200 milliseconds, then clears the screen and the terminal's scrollback and prints the whole conversation again at the new width, with the input box below it. Lines the terminal showed before Zest started, such as earlier shell commands, are cleared with them. After `/clear`, a resize brings back only what Zest printed since. A window narrower than 20 columns shows only `too narrow: widen the window`, cut at the window's edge, and prints the conversation again only once the window is 20 columns or wider; an approval can't be answered with `y` until the window is wider again.

The line under the input shows, on the left, `/ for commands` while the input is empty, then `read-only` in the accent color while [read-only mode](#read-only-mode) is on, then whether [autopilot](#autopilot) is on, also while you type: a muted `autopilot off (Shift+Tab to turn on)`, or `autopilot on (Shift+Tab to turn off)` in the warning color. On the right it shows the status: the model's name in the accent color (such as `Opus 5.5`, or its ID when Zest has no name for it), the folder, as a path from `~` when it is under your home folder, such as `~/projects/zest`, shortened to `…/` and the last three folders when the path has more than four parts, such as `…/masnavi/docs/december` (`/status` shows the full path), how full the context window is from 50% (in the warning color from 80%), the number of running [background shells](background-shells.md) in plain text, such as `1 shell` or `2 shells`, and the session's cost, such as `$1.20`. While a run is going and a spending limit is set (there is none unless you set `agent.max_run_cost_usd`), the cost shows that run's cost against the limit instead, such as `run $0.40 of $20`, since the limit counts each run on its own. On a narrow window the part in brackets goes first, then `/ for commands`, then `autopilot off`, then the folder is shortened from the left; `autopilot on` always stays. Typing `/` into an input that holds only spaces, tabs or empty lines drops them, so the command starts at the left edge and the `/` list opens; pasted text is kept as it is. A line is a command only when it starts with `/` and a name with no other `/`, so a prompt that starts with a path, such as a dropped file `/Users/me/notes.md what does it say?`, goes to the model. While the terminal reports that its window is out of focus, the input's cursor is hidden; it comes back when the window gets focus again.

While a run is going, the line above the input shows what Zest is doing, how long it has taken and `Ctrl+C to stop`, such as `working 42s · Ctrl+C to stop`. Times show their two largest units: seconds under a minute (`42s`), then minutes and seconds (`22m 05s`), hours and minutes (`1h 02m`), and days and hours (`2d 03h`). The smaller unit always has two digits, so the line keeps its width as the time grows; seconds alone, under a minute, have no leading zero (`9s`, then `10s`). `/shells` and the explore helper's line show their times the same way. During [`/review`](review.md#while-it-runs) a panel of its reviewers takes that line's place.

`/help`, `/new`, `/clear`, `/status` and `/exit` take no arguments: given any, they do nothing and say so, such as `✗ usage: /exit, with no arguments`.

| Command | What it does |
|---|---|
| `/help` | Show the commands and keys, under the headings Commands and Keys. |
| `/new` | Start a new session in the same folder. |
| `/clear` | Clear the screen and the terminal's scrollback. The session goes on with the same conversation; `/new` starts a new one. |
| `/sessions` | List this folder's saved sessions, newest first: each one's ID, last activity and model, and why for one Zest can't read, with `→` in front of the current session. |
| `/resume` | Open a picker of this folder's saved sessions, newest first, each with its ID, last activity and model, and why for one Zest can't read, the current one selected; a window too short for the list scrolls it, as it does every picker. Up and Down move, Return/Enter switches to the selected session like `/resume <id>`, and Esc closes it. With no saved session it says so. |
| `/resume <id>` | Switch to a saved session. |
| `/model` | Open the model picker, the list `/settings` shows for its Model row, with the session's model selected. Up and Down move, Return/Enter chooses, and Esc closes it and changes nothing. A choice works like `/model <id>`. |
| `/model <id>` | Switch the model from the next request, in the same session, and save it as `model.id` in the config file in use, so new sessions start with it, or keep it for this session only: a different model first asks, as every changed setting does ([Session-only or saved](#session-only-or-saved)). Choosing the model the session already uses says so, such as `model claude-opus-5-5 is already in use`, asks nothing and still saves it. Only a model the picker lists is taken: any other ID is refused at once, naming the choices, and nothing changes. The conversation so far, thinking blocks included, is sent to the new model unchanged; the API leaves out what that model can't read. The switch is kept with the session, so a resumed session continues with it (`--model` when resuming switches it the same way), and each reply is priced at the model that wrote it. The prompt cache starts over, so that request costs more. Choosing the session's own model saves it as the default too. A config file Zest can't change safely is reported in one line; the session still switches. Refused while a run is active. |
| `/effort` | Open the effort picker: the model's own default, then each level, with the one requests ask for selected (`--effort`'s, else the provider's `effort` in the config file, else the model's default). It works like the model picker. |
| `/effort <level>` | Change the effort level from the next request and save it as the provider's `effort`, `provider.anthropic.effort` or `provider.openai.effort`, in the config file in use, for new sessions, or keep it for this session only, as [Session-only or saved](#session-only-or-saved) describes (the level already in use asks nothing and is saved too, and the line says it is already in use); sessions you open with `/new` or `/resume` keep it too. Only the provider's levels are taken: `low`, `medium`, `high`, `xhigh` and `max`, for Anthropic and OpenAI alike; anything else is refused at once, naming them. The model's own default is chosen in the picker. The prompt cache starts over, so that request costs more. Refused while a run is active. |
| `/status` | Show the session, folder, model and effort, the model the [explore](explore.md) helpers use (`explore.model`, or `the session's model`), how full the context window is, how many instruction files were sent (only once there is one; `/context` lists them), the cost with the spending limit per run, the tokens (in, out, cache read and cache written), and whether commands and edits ask first, in the warning color when they don't. Tokens and cost, here and in the status line, cover the whole session: a resumed session starts from what its journal recorded, compactions included. The run cost limit (`agent.max_run_cost_usd`) still counts only the current run. |
| `/context` | Show how full the model's context window is: the tokens the last response's usage counted, the prompt it read and, when Zest kept it, the reply it wrote, against the model's window, with the percentage, and the free space; then an estimate of what fills it (system prompt, tool definitions, skills list, instructions, loaded skills, messages), and a list of every instruction file sent so far, with its size: those read at the start and those a folder's first read, search or edit sent ([Getting started](../guides/getting-started.md)). Instruction files sent with a tool result count as messages. Each part is estimated at about 4 characters a token, and messages are what the measured total leaves after the other parts. Before the first response, and after a compaction until the next one, the total is an estimate too, marked `~`, and the last line says which it is. After a compaction, the instruction files and the skills list count again, since the next message sends them again. A model whose window Zest doesn't know gets the total without a window. The status line shows the percentage once a response has measured it at 50% or more, in the warning color from 80%. |
| `/skills` | List the [skills](skills.md) this session found, yours (`~/.agents/skills`) and the project's (`.agents/skills`) apart: each one's name and description, `command only` for a skill with `disable-model-invocation: true`, and its folder when the folder's name isn't the skill's, then every problem found with them as a warning that starts with the skill's name, such as a skill skipped for having no description, a project skill hidden by yours of the same name, or a skill named like one of Zest's own commands, which can't be started as `/<name>`. With none, it says where to put one. Zest looks when a session starts, so a skill you add appears at `/new`. |
| `/hooks` | List the [hooks](hooks.md) your config file sets, `turn_end` ones first, then `before_tool` ones, then `after_tool` ones, each event's in the order they run, each with its command, its timeout, and its `tools` and `parallel` when set, then the config file's path. With no hook set, it names the file to add a `[[hooks]]` entry to. It shows the hooks of the session you're in: after a change to the file, `/reload` and then `/new` start a session that runs, and lists, the new hooks. Under `--clean` it says hooks are off for this run. |
| `/permissions` | Show the rules that decide when Zest asks, in this order: whether [autopilot](#autopilot) is on and whether commands run in a container (`--isolate`); the allow, deny and ask lists, each entry with where it comes from, the config file's path or `built-in` for the ask entries Zest always has (`sudo`, `doas`, `git push`); each MCP tool in `permissions.allow_mcp_tools`, marked `ok`, `changed, will ask again` when its fingerprint no longer matches the tool its server offers, or `no running server offers it now`; and what autopilot always asks for, in the words its prompts use. It only reads: change the lists in the config file, with `zest config set`, `/allowlist-defaults` or `a` at a prompt, then `/reload`. It also works while a run is going, when other commands wait. An "allow these N" answer lasts only for its reply, so the panel never lists one. |
| `/shells`, `/shells stop <id>` | List the [background shells](background-shells.md) the model started in this session, each with its ID, whether it runs and for how long, or how it ended, and its command; with `stop <id>`, stop one. The line under the input counts the running ones. |
| `/<skill> [<arguments>]` | Start a [skill](skills.md#starting-a-skill-yourself) yourself: Zest sends its instructions, with your arguments, as your message. During a run it waits in the queue like a prompt. |
| `/notes` | Show the notes the model keeps for this session with the `notes` tool, which Zest sends again after each compaction ([Session notes](config.md#session-notes)), or say there are none yet. |
| `/compact` | Summarize the conversation so far to free context. The next message Zest sends holds your `AGENTS.md` files, the skills list and the session notes again ([Compaction](config.md#compaction)). Refused while a run is active. |
| `/compact <focus>` | The same, with the text after `/compact` added to the summary's instructions for this compaction only, such as `/compact keep the failing test names and the plan for the parser`. Control characters are removed, and the text can be at most 10,000 characters. |
| `/undo` | Show what undoing the last command or edit that changed files would do: the action and when it ran, the files it would restore, remove and bring back, and, under Leave alone, the files that changed since the action. See [Undo](#undo). |
| `/fork`, `/fork <n>`, `/fork <n> undo`, `/fork <n> keep` | Start a new session from one of your earlier prompts in this one. See [Fork](#fork). |
| `/undo yes`, `/undo overwrite` | Undo the action `/undo` just showed; `overwrite` also puts back the files under Leave alone. |
| `/retry` | Send the request whose answer was discarded again, for example after the run ended at the output limit or the stream broke, or after the API stayed overloaded, rate-limited or unreachable through every retry before anything streamed. A retry is a run of its own, so Zest again asks the model to continue up to twice when a reply hits the output limit. When there is nothing to resend, it says why: nothing has been sent yet, the last answer arrived in full, you stopped the last run, it ended with another error or at a limit, the conversation no longer fits the context window (use `/compact`), it was interrupted before it ended, or the conversation was just compacted. |
| `/review` | Review everything on this branch that main doesn't have, the commits, uncommitted edits and new files, with several reviewers at once in a panel above the input, then merge their findings, have each Critical or High one checked by an adjudicator of its own, and show one numbered report sorted into fix now, your decision and won't fix, also saved to a file it names. The next prompt you send carries the report to the model. Zest fixes nothing by itself. Outside a git repository, or with nothing to review, it refuses and says why ([`/review`](review.md)). |
| `/review <focus>` | The same, with each reviewer asked to start where the text says, then cover the rest of the change; the focus doesn't limit what is reviewed. Control characters are removed, and the text can be at most 10,000 characters. |
| `/export [<file>]` | Write the conversation as Markdown: your prompts, the model's answers, each tool call and its result, and the messages a hook or Zest itself sent the model. Text, results and messages have escape sequences removed and control characters shown as escapes; commands, paths, edit text, MCP arguments and IDs are written exactly as you approved them, with every escape sequence and control character shown as an escape such as `\u001b`, so nothing that ran is left out. The file holds command output and file contents, so treat it like the session. Unless you name a file, it is `exports/zest-<session-id>.md` in Zest's state folder (made with mode 0700), outside the project so it can't be committed by mistake, and the line saying where it went gives the full path; a name you give is relative to the current folder; a name without an extension gets `.md` (`/export notes` writes `notes.md`), while a name with another extension or one that starts with a dot is kept as typed. Folders in the name that don't exist are created with mode 0700, and the line saying where the conversation went names the folder it created; if a folder or the file can't be made, the error names it and the folders this export created are removed. A name that ends with `/` names a folder and is refused. The file gets mode 0600, and an existing file is never overwritten. Each of the model's answers is headed with the name of the model that wrote it, such as `## Opus 5.5`, or its ID when Zest has no name for it. Before the session's first prompt there is nothing to export. |
| `/autopilot` | Open a picker of `off` and `on`, with the current one selected; a choice works like `/autopilot on\|off`, and Esc closes it. `/status` also shows whether autopilot is on. |
| `/read-only` | Open a picker of `off` and `on`, with the current one selected; a choice works like `/read-only on\|off`, and Esc closes it. |
| `/read-only on\|off` | Turn [read-only mode](#read-only-mode) on at once, or off after asking `Leave read-only mode? The model can then run commands and edit files under the usual approval rules. y/n`; `n` or Esc keeps it on. Refused during a run, like every slash command. |
| `/autopilot on\|off` | Turn [autopilot](#autopilot) on or off for this session. Refused when the session root is your home folder or holds it. |
| `/allowlist-defaults` | Offer `ls` (any arguments), `pwd` and `git status --porcelain` for the allowlist, and ask before adding them. |
| `/verbosity [<name>]` | How much of each tool call the conversation shows: `minimal` (the default) shows each command on its line and a result only when it failed (a background command's start line stays), `normal` adds every result line and a failed command's output, and `verbose` adds the last lines of every command's output. Approvals, errors and warnings show at every level, and the journal and Ctrl+O always have everything. Not in `/settings`. Saved as `ui.verbosity`, or kept for this session only ([Session-only or saved](#session-only-or-saved)). |
| `/theme` | Open the theme picker: the built-in theme and each theme file, with its appearance or the reason it can't be used, the current one selected, and the folder theme files go in. It works like the model picker. |
| `/theme <name>` | Switch to that theme at once and save it as `ui.theme` in the config file in use ([Themes](themes.md)), or keep it for this session only ([Session-only or saved](#session-only-or-saved)); the theme already in use asks nothing and is saved too, and the line says it is already in use. Only a theme the picker lists is taken; any other name is refused at once, naming the choices. A listed theme file that can't be used leaves the current theme in place and says why. |
| `/settings` | Open a panel of the model, effort, spending limit per run, theme, autopilot, read-only mode, provider and notifications, headed with the path of the config file it saves to. Up and Down move, Return/Enter opens a row's choices or field, Return/Enter there applies it, and Esc goes back or closes the panel. A choice applies to this session, the model and effort from the next request and the theme and notifications at once, and is saved in the config file in use (`model.id`, `provider.anthropic.effort` or under OpenAI `provider.openai.effort`, `agent.max_run_cost_usd`, `ui.theme`, `ui.notify`) for new sessions, also when it is the value already in use, unless you keep a changed value for this session only ([Session-only or saved](#session-only-or-saved)); autopilot and read-only mode are for this session only, like `/autopilot` and `/read-only`; a provider is saved as `provider.name` and takes effect from the next `/new` or when Zest starts again, never mid-conversation, is refused while it has no API key, and removes `model.id` unless it is a model of the new provider ([OpenAI](openai.md)). `/model`, `/effort`, `/theme` and `/autopilot` open the same lists directly. A value the config file wouldn't accept is refused with the reason, and nothing is written. Refused during a run, like every slash command. |
| `/update` | Install the newest Zest release, as [`zest update`](#zest-update) does, without leaving the session; the new version runs from the next start. A failure leaves Zest unchanged and the session goes on. |
| `/reload` | Read `config.toml` and the theme again. |
| `/exit` | Quit. However you quit, `/exit`, Ctrl+D or Ctrl+C, Zest then prints `Continue: zest --resume <id>` as its last line when the session was saved, so you can pick it up later; a session with no prompt yet isn't saved and gets no line. |

| Key | What it does |
|---|---|
| Return/Enter | Send. During a run it steers the run: the text waits above the input as `steering:` and reaches the model with its next request, after the tool calls in progress, marked as a correction sent while it worked; the conversation then shows it with `sent to the model mid-run`. A run that ends before its next request, or one that isn't a model run such as `/compact`, takes it as a queued prompt instead. A prompt with an image, or a skill command, is queued. The line under the input says `Return/Enter steers · Alt+Return queues` while a run works. Any slash command but `/permissions` is refused until the run ends. |
| Alt+Return | During a run, queue the prompt: it waits above the input as `queued:` and is sent as a new task when the run ends. |
| Ctrl+O | Show the last tool call's whole result, as the model got it, in place of the conversation: Up, Down, Page Up, Page Down, Home and End scroll, and Esc or Ctrl+O brings the conversation back with the input as it was. An approval closes it. |
| Ctrl+J, or Shift+Return/Enter | New line. Shift+Return/Enter works only in a terminal that tells it apart from Return/Enter, which Zest learns when the terminal answers its keyboard query; elsewhere `/help` names only Ctrl+J. In every terminal, Return/Enter right after a `\` at the end of a line also starts a new line, and the `\` goes, and so does Return/Enter within 400 ms after a paste ends, so text that ends a paste early, as some terminals let it, isn't sent before you've read it; press Return/Enter again to send. |
| `@` | `@` and part of a path, at the end of the input, lists the project's files whose path holds it, those starting with it first, up to 8 rows: Up and Down select, Tab fills in the path after the `@` with a space, Esc closes the list. It only fills in text and attaches nothing, except that an image's `@path` attaches the image when you send it, as before. Files `.gitignore` lists, `.git`, Zest's own folders and secret-looking names such as `.env` are left out; the list is read when an `@` word starts, up to 20,000 files. |
| Up, Down | Earlier prompts, newest first, from this folder's saved sessions and this one (a saved session Zest can't read is left out and named in the log); Down past the newest brings back what you were typing. On an empty input during a run, Up takes back the last queued prompt. In a multi-line input they move between lines first. Up brings back a one-line prompt with the cursor at its end, and a multi-line one with the cursor at its start, so another Up goes on to older prompts. |
| `/` | Typed first on an empty, one-line input: list the slash commands, as below. |
| Esc | Stop the run, like the first Ctrl+C; or close the command list. It never quits. |
| Ctrl+C | Stop the run; with no run, clear the input; on an empty input, press it twice to quit. |
| Ctrl+D | Quit when the input is empty. |
| Ctrl+Z | Suspend Zest and give the terminal back to your shell, as any program does; `fg` brings it back. A run in progress pauses with it, while a command it started keeps running. Started without a shell that does job control, such as straight from a tmux pane, Zest says it can't be suspended and carries on. `kill -TSTP` does the same as Ctrl+Z. |
| Tab | On an empty input that suggests a prompt, put it in the input: `continue` after a run you stopped or that stopped at a limit. The suggestion shows in place of `Ask Zest to do something` with `· Tab to use it`; Return/Enter on the empty input never sends it. During `/review`, move from the input into its panel: Up and Down pick a row, `s` stops that reviewer or adjudicator, and Tab or Esc goes back to the input ([`/review`](review.md#while-it-runs)). With the command list open, complete the selected command. |
| Shift+Tab | Turn autopilot on or off, like `/autopilot on\|off`, also during a run; it does nothing while the command list, a picker or an approval prompt is open. |
| Ctrl+V | Attach the image on the system clipboard as a chip ([Images](images.md)). |

Typing `/` at the start of a one-line input lists every slash command in alphabetical order, with its `/help` text, under the input, then the skill commands, each with `Skill:` and the skill's description; typing more keeps those that start with what you typed, and a space, no match or a whole command that is the only match closes the list. A command Zest knows shows in the theme's accent color as you type it, without its arguments. Up and Down select a command, Tab completes it, and Esc closes the list and keeps what you typed. Return/Enter runs the selected command; `/resume`, `/model`, `/effort`, `/theme` and `/autopilot` then open their picker. A window too short for the whole list scrolls it. During a run the list still opens, with the line `available when the model finishes` above it, since a slash command is refused until the run ends.

A queued prompt is sent only when the run ends normally. When the run is stopped or fails, the queued prompts go back into the input, so nothing is sent without you. A queued prompt that starts as the run before it ends, whether that was a prompt, `/compact` or `/review`, keeps that run's timer going, since you never got the input back: the time on the line above the input counts from when Zest started working. A prompt you send once Zest is idle starts the timer again from `0s`.

A paste of more than 3 lines or more than 800 characters shows in the input as one chip, such as `[pasted text, 12 lines]`, which Backspace or Delete removes whole. Zest sends, and the journal records, the full pasted text; the transcript shows the chip. A chip you change by typing inside it is sent as the text you see.

Dropping an image file into the terminal, or pasting its path, attaches the image as a chip such as `[image 1: shot.png, 84.2 KB]`, as Ctrl+V does; `@path` or a path written in the prompt attaches its image when you send it ([Images](images.md)).

The history reads the prompts in this folder's saved sessions when Zest starts, up to the newest 1000. A session's prompts are left out while its journal can't be read whole; `/sessions` marks a damaged one.

### Session-only or saved

When you choose a model, effort level, spending limit, theme or notification setting that differs from the one in use, in `/settings`, a picker or a command such as `/model <id>`, Zest asks how long to keep it before anything changes:

```text
Model Claude Sonnet 5.5 · d or t, or ↑↓ and Return/Enter · Esc to go back
› d   save as the default for new sessions
  t   this session only
```

`d`, or Return/Enter on the preselected first row, applies it and saves it in the config file in use for new sessions, as before. `t` applies it to this session only and leaves the config file untouched, and the line says so, such as `✓ model claude-sonnet-5-5 from the next request, this session only`. Esc goes back to the choice, or closes the question when a command opened it, and changes nothing. Choosing the value already in use asks nothing, unless it is in use for this session only: then Zest asks again, so it is never saved without your say. A session-only choice lasts until Zest exits: `/new`, `/resume` and `/reload` keep it, and the next start of Zest uses the saved values. `ui.settings_scope` in the [config file](config.md) skips the question: `"session"` keeps every change for this session only, and `"default"` saves every change as before; the default, `"ask"`, asks. Autopilot is always for this session only.

### Messages

A one-line message from Zest starts with a mark that says how it went, so it reads the same without colors: `✓` in the success color when something you asked for finished and changed something, such as `✓ conversation compacted; the full history stays saved` or `✓ exported the conversation to notes.md`; `✗` in the error color when it failed or was typed wrong, such as a usage line or an unknown command; `!` in the warning color when it worked only in part or needs your attention, such as a setting applied but not saved; and no mark, in grey, when nothing happened and nothing is wrong, such as `nothing to export yet: this session has no prompt` or a choice that is already in use.

### The model's answers

The session draws the Markdown in the model's answers, as the text streams in and once it is complete: headings in bold, `**strong**` in bold, `*emphasis*` in italics, inline code in the code color without its backticks, code blocks indented under the answer, bullet lists with `•` and numbered lists numbered from their first item, each nested under its parent, block quotes behind `│`, horizontal rules as a line, and links as their text followed by the address in parentheses. Long lines wrap inside their list or quote. A fenced code block whose fence names a language, such as ```` ```go ````, has its keywords, names, strings, numbers and comments in colors of the [theme](themes.md); a block with no language or one Zest doesn't know, a block over 16 KiB, and one that takes more than 50 ms to color stay in the code color. A table is drawn as columns: a bold header row with a rule under it, each column aligned as its `:---:` marks say, cells keeping their bold, italics and code, and a long cell wrapped inside its column to fit the window; on a window too narrow for its columns, each row is shown as a small block of `header: value` lines. While a table streams in, a row still arriving isn't drawn. When a streaming answer grows taller than the room above the input, each part of it that is complete, such as a paragraph, a heading or a list, moves into the terminal's scrollback at once, so you can scroll up to its start while the rest arrives; if Zest then discards that answer, such as when it stops at the output limit, what was already shown stays, marked `(discarded)`. HTML, images, strikethrough and footnotes stay as the model wrote them. While the answer streams, a `**`, `*` or backtick span that hasn't closed yet is drawn styled at once, so its marks don't flash before the closing mark arrives.

Without colors (`NO_COLOR=1` or a monochrome terminal) inline code keeps its backticks and code blocks aren't colored; everything else still reads by its marks, bold and italics. Escape sequences in an answer are removed before it is drawn, so only Zest's own styling reaches the terminal, and other control, bidirectional and zero-width characters show as visible escapes such as `\u202e`. The zero-width joiner and non-joiner (U+200D, U+200C) and the variation selectors U+FE0E and U+FE0F show as themselves, so Persian, Arabic and Indic words and emoji such as `⚠️` read as written, in the answers and in your own prompt above them; commands, paths and diffs still escape them. An escape sequence that never ends, such as a stray `ESC ]`, is cut at the end of its line and shown as `\u001b` followed by its text, so the lines after it still show. `zest --print` writes the answer the same way: its Markdown as the model wrote it, with escape sequences removed. `--output jsonl`, the journal and `/export` keep the Markdown exactly as the model wrote it.

### At an approval prompt

| Prompt | Keys |
|---|---|
| Run this command? | `y` or Return/Enter run it, `a` always allow, `n` or Esc don't run, `b` see all N (when other calls in the reply also ask), Ctrl+C stop the run |
| Always allow this command? | `y` or Return/Enter add the entry and run, `p` prefix entry (press again to drop a word), `n` back |
| Call this MCP tool? | `y` or Return/Enter call it, `a` always allow this tool (saves it with its fingerprint in `permissions.allow_mcp_tools` and calls it), `n` or Esc don't call, Ctrl+C stop the run |
| Apply this edit? | `y` or Return/Enter apply it, `n` or Esc don't apply, `b` see all N (when other calls in the reply also ask), Ctrl+C stop the run |
| Read this file? | `y` or Return/Enter read it, `n` or Esc don't read, Ctrl+C stop the run ([The read tool](read.md)) |
| Search inside the project? or Search outside the project? | `y` or Return/Enter search, `n` or Esc don't search, Ctrl+C stop the run ([Search](search.md)) |
| Run this command in the background? | as *Run this command?* ([Background shells](background-shells.md)) |
| Allow these N calls? | `y` or Return/Enter allow these N, `n` or Esc deny all N, `o` one at a time (back to the first call's own prompt), Ctrl+C stop the run |
| Add these to the allowlist? | `y` or Return/Enter add them, `n` or Esc don't |
| A command from before the crash may still be running (for a [`/review`](review.md) reviewer's, A /review reviewer's command from before the crash may still be running) | `w` wait for it, `t` terminate it (only when its identity is confirmed), `c` carry on with its outcome unknown, Ctrl+C don't resume |

During [`/review`](review.md), a reviewer's or adjudicator's prompt names it in its title, such as `The security reviewer asks: Run this command?`. When several ask at once, their prompts come one at a time in the order they asked, with a line such as `2 more approvals waiting`; `n` or Esc denies only the shown call, and `a` adds the allowlist entry, so a queued call it covers runs without a prompt of its own.

The key line is drawn at full strength as soon as the prompt appears, but keys are ignored for its first 400 ms, and for 400 ms after anything is pasted while it is open, so text that ends a paste early, as some terminals let it, can't answer it. For a command or diff longer than the window, `y` works only once you have scrolled to its end with ↓, PgDn or End.

When one reply from the model holds several calls that would ask, each call's prompt also offers `b`, which shows every one of them in full under *Allow these N calls?*: commands with their notice, `note` and `PATH` lines, edits with their diff (or old and new text outside the project). `y` there needs every line on screen, like a single prompt, and allows exactly those calls once: it adds no allowlist entry and doesn't turn on autopilot. `n` denies them all. Each call is still recorded on its own, with source `user` and detail `allow these N` or `deny these N`, when its turn comes. Only calls that would ask join: a command [the deny list](config.md#the-deny-list) refuses is left out and refused at its turn; an allowlisted call, a call autopilot runs or a command under `--isolate` runs as before, and an edit of a protected path or a call that repeats one whose outcome is unknown always asks on its own. The calls still run one at a time, in order, and the answer lasts only for this reply: a call it covered that never got its turn, because the run stopped first, asks again if a later reply sends it. If a call allowed this way is different by its turn, because an earlier call changed its file or put a program on `PATH`, it isn't run on that answer: it asks again on its own and says why. A batch holds at most 10 calls.

The prompt shows a command exactly as it will run. A line too long for the window continues on the next row after `↪`, and spaces at the start or end of a broken row show as `·`, so two commands that differ only in spacing never look alike. An edit through a symbolic link, of a file outside the project or of one inside it through a link that leads elsewhere in the project, adds a `leads to` line naming the file it really changes. When `PATH` could swap an allowlisted command for a program in the project, a `PATH` line says why Zest is asking, and `a` isn't offered ([config.md](config.md), the allowlist's known traps).

With `--print` and a terminal, the prompt is a line instead: `Allow? [y]es once / [n]o`, where Return/Enter alone means no. A command, diff, old or new text or MCP arguments of more than one line show their line count, such as `command (302 lines):`, and a run of 3 or more blank lines (empty, or only spaces and tabs) shows as one `[N blank lines]` line. When the request takes more rows than the window has, counting each long line by the rows it wraps onto, a line above the question says so and asks you to scroll up and read all of it; the view of several calls together (`b`) checks the same, and shows each call's own notice, such as why an allowlisted git command asks. It offers the same extra choices as the UI, for the same calls:

- `[a]lways allow`, as `Allow? [y]es once / [a]lways allow / [n]o`, for a command `a` works for in the UI. `a` shows the entry it would add and the config file, and asks `Add it to the allowlist and run? [y]es / [p]refix entry / [n]o, go back`: `y` adds the entry and runs the command, `p` shortens the entry to a prefix one word at a time, and `n` or Return/Enter goes back to the first question.
- `[a]lways allow this tool`, as `Allow? [y]es once / [a]lways allow this tool / [n]o`, for an [MCP](mcp.md) call. `a` saves the tool with its fingerprint in `permissions.allow_mcp_tools` and calls it.
- `b`, when other calls in the reply also ask, which a line above the question names (`answer b to see all N and allow or deny them together`). `b` lists every call in full and asks `Allow all N? [y]es, these N once / [n]o to all N / [o]ne at a time`, where Return/Enter alone means no to all, and `o` goes back to the first call's own question.

### Why Zest asks

Every approval prompt has one muted line under the command or edit that says why Zest is asking, naming the part that caused it. With `--print` it is the `why:` line, and an editor over [ACP](acp.md) gets it in the permission request's description. With autopilot off it is one of:

- `asks: not on your allowlist`, or `asks: not one plain command, which your allowlist can't cover` for a command with pipes, variables or more than one statement;
- `asks: PATH could run a program from the project in place of the allowlisted one`;
- `asks: the repository's git config sets …` for an allowlisted git command held by its config ([config.md](config.md#allowlisted-git-commands));
- `asks: outside the project`, `asks: a protected path` or `asks: a secret-looking file`;
- `asks: the MCP tool <name> isn't always allowed`, or `asks: the MCP tool <name> changed since you allowed it: …`;
- `asks: it repeats an action whose outcome is unknown after a crash`;
- `asks: autopilot is off` for anything else, such as an edit inside the project.

With autopilot on, the line starts with `autopilot asks:` and names what autopilot still asks for, such as `autopilot asks: git push always asks` or `autopilot asks: can't work out the word "$(whoami)"`, with the exact word from the command. The view of several calls together shows each call's own line. The session journal saves the same line as `reason` with each approval, and `--output jsonl` puts it on the `decision`.

### Fork

`/fork` lists your own earlier prompts in this session, newest first, each with its number, time and first line; ↑↓ moves, Return/Enter forks from the selected one and Esc closes the list without changing anything. `/fork <n>` forks from the n-th prompt counted from the start, as the list numbers them. Forking starts a new session that holds the conversation up to just before that prompt and puts the prompt's text in the input to edit and send; this session isn't changed and stays in `/resume`. The new session keeps the model, effort and session-only settings as they stand, and autopilot and [read-only mode](#read-only-mode) as they are; its cost and context fill start from zero, and it gets no background shells, explore helpers or "allow these" answers from this one. Its journal's header names this session in `forked_from` and the prompt's record in `forked_at_seq`, and `/sessions` and `zest sessions list` show `(fork of <id>)` in its last column.

Forking rewinds the conversation, not the files. When commands or edits after that prompt changed files, `/fork <n>` lists them and asks: `/fork <n> undo` first undoes them in this session, newest first, with the [Undo](#undo) rules (a file changed since is left alone; an action without a snapshot stops it and is named as one that can't be undone), and the new session's first request tells the model which files went back; `/fork <n> keep` leaves the files as they are and says so. `/fork` isn't available while Zest is working, under `--print` or over ACP; with no earlier prompt it says so.

### Undo

Before each command or edit the model runs, approved by you, the allowlist or autopilot, and again after it, and before and after each `turn_end` [hook](hooks.md) (a `parallel` group of them together, as one action), Zest snapshots the session root's files that git doesn't ignore, with their modes and symbolic links, into a private git folder, `snapshots/<session>` in Zest's state folder, never into your repository. A folder that isn't a git repository is snapshotted the same way. A file or folder your account can't read is left out. Unchanged files share storage between snapshots. Zest runs git there with its own settings only: inherited `GIT_*` variables, your and the project's git config, hooks, the file monitor, attributes and filters never apply. The snapshot before a call is taken before its `before_tool` hooks run and before Zest asks you, so what a `before_tool` hook changes belongs to the call; the snapshot after a call is taken after its `after_tool` hooks, so what they change, such as a formatter's edits, belongs to the call too; when you were asked, and no `before_tool` hook is set, Zest takes it again once you answer, so what you change while it waits isn't undone with the call. Calls in the same reply that run one after another share snapshots: one call's after snapshot is the next one's before snapshot, unless a background command started earlier in the run; so do `turn_end` hook groups that run one after another. An MCP call, through the [toolbox](mcp.md) or not, and `read`, `search`, `explore` and its helpers take no snapshot. A background command's after snapshot is taken when it ends.

When a snapshot fails, the session says so before Zest asks about the action, or in a line in the conversation for one that runs without asking, and the action can't be undone. Zest takes no more snapshots in the session when git isn't installed, when the project's files that git doesn't ignore are over 200 MB (checked before and after every snapshot, so a command that grows the project past it leaves one large snapshot at most), or after a snapshot that takes longer than 5 seconds. A new session in a project that had a session before starts from that session's snapshots: it hard-links their stored files rather than copying them, so its first snapshot reads only what changed, and deleting the earlier session doesn't affect it. An edit still has an undo then: the journal keeps the file's previous content, up to 1 MiB, and `/undo` writes it back if the file still holds what the edit left.

`/undo` takes back the last action that changed files, and only the paths it changed: a path as the action left it goes back as it was before; a file the action created is removed, with a folder it created once that is empty; a file it deleted comes back. A path changed since, by you, another program or a later action, is left alone unless you answer `/undo overwrite`. After the undo, Zest checks every path and says which didn't go back. Each further `/undo` goes one action further back; an action that changed nothing is skipped, and one that can't be undone (it had no snapshot, or Zest stopped before its background command ended) stops there. A background command that is still running is refused, with how to stop it in `/shells`, unless the action before it changed none of the files it has changed so far: then `/undo` offers that action and lists the background command as still running and left as it is. What a `before_tool` hook changed when it blocked its call is an action of its own. After Zest stopped during an action whose outcome is unknown, the resumed session lists the files changed since its before snapshot, and `/undo` takes it back like any other. The journal records each undo, and the next prompt tells the model which action was undone and which files went back. `/undo` is refused during a run, and isn't offered under `--print` or to an editor over ACP, though their sessions take snapshots a later terminal session can undo with.

Undo never covers `.git`, git-ignored files, files outside the session root, network requests, `git push`, MCP calls or databases. The snapshots hold copies of the project's files, secrets in files git doesn't ignore included, readable only by your account, and are deleted with their session.

### Autopilot

Autopilot lets Zest work without stopping to ask. While it's on, every command, edit and [MCP](mcp.md) tool call runs without a prompt, an MCP tool whose fingerprint changed included, except these, which still ask:

- reading or editing a file with a secret-looking name, such as `.env` or a key ([read.md](read.md));
- a command that names such a file or a path in Zest's own config and state folders, also through `~`, `$HOME`, another variable, a glob, braces or a relative path after `cd`, and in any letter case; a glob counts by the files it matches when the command is checked;
- an edit outside the project, or of a protected path;
- a command any part of which is `sudo`, `doas` or `git push`, also after git's own options as in `git -C . push`, or deletes something outside the project (`rm`, `rmdir`, `unlink`, `shred`, `find -delete`);
- git work that throws work away or rewrites history, also after git's own options and with a long option shortened the way git accepts, such as `--har`: `git reset --hard`, `--merge` or `--keep`, `git clean`, deleting a branch (`git branch -d`, `-D` or `--delete`) or overwriting one (`-f`, `-M`, `-C`), `git rebase`, `git filter-branch`, `git filter-repo`, `git update-ref`, `git reflog expire` and `delete`, `git commit --amend`, `git checkout -f` or with paths after `--`, `git restore` of the working tree, `git switch -f` or `--discard-changes`, `git stash drop` and `clear`, and deleting or replacing a tag (`git tag -d`, `-f`). A git alias, set with `-c alias.…` or in a git config file, and a git command Zest doesn't know ask too, since an alias can stand for any of these. Everyday git work runs without asking, such as `git add`, `git commit`, `git switch`, `git checkout -b`, `git stash`, `git restore --staged`, `git fetch` and `git pull`. `git checkout <path>` without `--` still runs: Zest can't tell a path from a branch name there;
- a command any part of which matches an entry in [`permissions.ask`](config.md#the-ask-list), which is empty until you add to it;
- a command a [`/review`](review.md) reviewer or adjudicator runs, since it reads the change's diff, which whoever wrote the change controls;
- a command Zest can't read clearly, such as one that doesn't parse or whose program name comes from a variable, and one with a word Zest can't work out: `$(…)`, except `"$(cat <<'EOF' … EOF)"` inside double quotes with a quoted delimiter, which runs nothing else and whose text Zest reads as written, the way the model writes a commit message, unless the command also defines a `cat` function, runs `alias`, `hash` or `enable`, or sets `PATH`, any of which can make `cat` run that text; a variable the shell sets itself such as `$OLDPWD`, `$0` or `$1` once the command changes its arguments with `set` or `shift` or uses them inside a function, an inner shell's `$1` when `find`, `xargs` or a word Zest can't read supplies its arguments, an unquoted value with spaces, any unquoted variable once the command sets `IFS`, a name declared as a reference to another (`declare -n`, `local -n`, `typeset -n`), and every word once the command runs `shopt` or `setopt`, which can change what a glob matches. Zest reads a variable the way the command gets it: from the environment Zest gives commands, where `ZEST_` variables and API keys are left out, so a variable that isn't there is empty. Removing a prefix or suffix from a variable Zest knows, `${v#…}`, `${v##…}`, `${v%…}` and `${v%%…}` with a pattern of plain text, `*` and `?`, gives a word Zest works out, so `for spec in a:1 b:2; do echo "${spec%%:*}"; done` runs. `$?`, `$$`, `$!`, `$#`, `$PPID` and `$RANDOM` are numbers, and `$1` and `"$@"` in `sh -c '…' name args` are the arguments that follow;
- a command that repeats one whose outcome is unknown after a crash.

The prompt names the reason, such as `autopilot asks: sudo always asks` or `autopilot asks: can't work out the word "$(whoami)"`, as every approval prompt does ([Why Zest asks](#why-zest-asks)). With `--print` and no terminal there is nobody to ask, so such a call doesn't run, the model is told why, and Zest exits 3. Reads outside the project run without asking, unless the name looks like a secret. [The deny list](config.md#the-deny-list) still refuses its commands, and an allowlisted command runs as before.

Autopilot is off when a session starts, a resumed one too, unless Zest was started with `--autopilot`. Shift+Tab, `/autopilot on|off` and the `/settings` panel switch it, and the journal records each switch and, for each call it let through, the decision source `autopilot`. It can't be turned on when the session root is your home folder or holds it, compared by path and by file identity, since then every file you own would be inside the project.

Zest checks what a command says, not what the programs it starts do: a script or a build can still write anywhere your account can. [`/undo`](#undo) takes back only file changes in the project, so commit first.

### Read-only mode

Read-only mode is for investigating or planning without changing anything. It isn't an instruction to the model: the tools that could change something aren't offered at all, and a call to one is refused as an unknown tool and nothing runs, whatever the model, a project file or a tool's output says, also under autopilot or with an allowlist entry that would match.

- Offered: `read`, `search`, `explore`, `skill` (it only loads instructions), `shell_output` and `shell_watch`, which read the output of a [background command](background-shells.md) started before read-only mode was turned on and watch it, and, in a session with MCP tools, the [toolbox](mcp.md) for its `list`, `search` and `open`; its `call` is refused, naming the tool, and nothing runs.
- Not offered: `bash`, `shell_stop`, `edit` and [command tools](command-tools.md), and no [MCP](mcp.md) tool runs. Every command stays out, read-only-looking ones such as `git log` or a test run included, since a command can always change something.
- No [hook](hooks.md) runs, `before_tool`, `after_tool` and `turn_end` alike, since a hook runs a command.
- [`/review`](review.md)'s reviewers and adjudicators, and the explore helper, get the same limits: no `bash` and no hooks.

`zest --read-only`, `zest --print --read-only` and `zest acp --read-only` start in it; it is never saved in the config file. `/read-only on|off`, its picker and `/settings` switch it between tasks, never during a run. Turning it on is immediate and says how many background commands still run: they keep running, the model can still read and watch their output but can't stop them or start new ones, and `/shells` stops them. Turning it off always asks first. [`/undo`](#undo) still works: it is your own action, not the model's, and only puts back what earlier actions changed. `/new` and [`/fork`](#fork) keep the current mode, and a resumed session starts in the mode it was left in, or in read-only mode when Zest was started with `--read-only`.

Read-only mode wins over autopilot: autopilot may stay on but has nothing to let through, and while read-only mode is on the line under the input shows `read-only` in the accent color and autopilot's label muted. `/status` says commands and edits never run, `/settings` shows it, the [journal](journal.md) records it, and `--output jsonl` and an editor's `read_only` option report it.

The system prompt says when the session is read-only, and the first prompt after a switch tells the model the mode changed and which tools it now has. The tool list changes with the mode, so the API's prompt cache starts over and that request costs more.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. |
| 1 | A runtime or provider error, a broken response, or a reply that hit the output limit for the third time in the run: Zest discards a reply cut off at the output limit and asks the model to continue in smaller steps, at most twice per run. |
| 2 | A usage or config error, such as an unknown flag, a subcommand given arguments it doesn't take, an invalid config file or no API key. |
| 3 | The run finished, but at least one action didn't run because nobody could approve it (`--print` without a terminal, and the action not one autopilot runs). |
| 4 | The run stopped at a limit: turns, tool calls or cost (`agent.*` in the config file), or the model asked for the same tool call with the same input 6 times within 10 tool calls while the first 5 all got the same result (the 6th doesn't run). At a turn, tool-call or cost limit, Zest first asks the model, with no tool allowed, for a short summary of what is done, what isn't and what to do next, and shows it as the final answer; the exit code stays 4 whether or not a summary came. |
| 5 | The model refused, or the conversation can't continue (the context limit, or a failed compaction). |
| 130 | Interrupted, with Ctrl+C. |

When several apply, the first in this order wins: 130, 2, 1, 5, 4, 3, 0.

SIGINT, SIGTERM and SIGHUP stop the run as Ctrl+C does; a second one stops the commands still running and quits at once, and a third exits even while Zest is still shutting down, with code 130. SIGQUIT keeps Go's behavior, a dump of every goroutine on stderr and exit code 2, but first gives the terminal back: the cursor shows again, echo is back on, and the UI's keyboard and paste modes are off.

## Environment variables

| Variable | What it does |
|---|---|
| `ANTHROPIC_API_KEY` | The Anthropic API key, when there is no key file `api-key`. `provider.anthropic.api_key_env` in the config file names another variable. Zest removes it from every command's environment. |
| `ANTHROPIC_BASE_URL` | Send Anthropic model requests to this endpoint instead of `https://api.anthropic.com`, under the rules of `provider.anthropic.base_url`. Zest shows the endpoint at startup when it isn't the default. |
| `OPENAI_API_KEY` | The OpenAI API key, when `provider.name` is `openai` and there is no key file `openai-api-key`. `provider.openai.api_key_env` names another variable. Zest removes it from every command's environment, whichever provider is in use. |
| `OPENAI_BASE_URL` | Send OpenAI model requests to this endpoint instead of `https://api.openai.com/v1`, under the rules of `provider.openai.base_url`. |
| `ZEST_HOME` | An absolute path; Zest keeps its config and state there instead of the standard folders. Zest warns at startup when it is inside the session root ([Where Zest keeps its files](files.md)). |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME` | Move the config folder to `$XDG_CONFIG_HOME/zest` and the state folder to `$XDG_STATE_HOME/zest`, on Linux and macOS. |
| `CI`, `GITHUB_ACTIONS` | When either is set, the release check is off and `zest update` refuses to run. |
| `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` | Every request Zest makes goes through the proxy these name, as Go's HTTP client reads them: model requests, remote MCP servers and their sign-in, the release check and `zest update`. `HTTPS_PROXY` covers `https` addresses, `HTTP_PROXY` `http` ones, and `NO_PROXY` lists hosts to reach directly; requests to the local machine never use a proxy. |
| `ZEST_SYMBOL_WIDTH` | `1` or `2`: how many cells the terminal gives symbols Unicode marks as ambiguous width, such as `─`, `›` and `…`, instead of measuring it at start. Unset, the session prints `§` once at start and asks the terminal where the cursor went; when it moved two cells, as in terminals set up for Chinese, Japanese or Korean, Zest draws one-cell stand-ins (`─` as `-`, `│` and `┃` as `\|`, `•` as `*`, `·` as `-`, `…` as `.`, `◆` as `*`, `◇` as `o`, `◎` as `@`, `→` and `›` as `>`) for the whole session, in what the model writes too. No answer within 300 ms means one cell. Any other value is refused with exit code 2. |
| `ZEST_RELEASES_URL` | Replaces the address of the release source, for tests ([The release check](release.md#zest_releases_url)). Leave it unset. |
| `HOME` | Your home folder: where the standard config and state folders are, unless `ZEST_HOME` is set, and the home of `~/.agents/`. Without `HOME` or `ZEST_HOME`, Zest stops with an error. |
| `PATH` | Where Zest finds `bash` and the other programs it starts, such as `docker` or `podman`, `git` and the clipboard tools, and where `zest config check` looks up allowlisted commands. Commands get it unchanged. |
| `BROWSER` | The program `zest mcp login` opens the sign-in address with, split on spaces, with the address added as its last argument. Without it, `open` on macOS and `xdg-open` elsewhere. |
| `NO_COLOR` | Any value but empty, such as `1`, `yes` or even `0`, as [no-color.org](https://no-color.org) says: the session draws without colors; every kind of line keeps its symbol. |
| `WSL_DISTRO_NAME`, `WSL_INTEROP`, `WAYLAND_DISPLAY`, `DISPLAY` | On Linux, pick the tool Ctrl+V reads a clipboard image with: Windows' clipboard under WSL, `wl-paste` under Wayland, `xclip` under X11 ([Images](images.md)). |
| `TERM`, `TERM_PROGRAM`, `KITTY_WINDOW_ID`, `GHOSTTY_RESOURCES_DIR`, `TMUX` | With `ui.notify = "auto"`, tell the session which terminal it runs in, to pick how it notifies you ([Desktop notifications](config.md#desktop-notifications)). |
| `ZEST_INSTALL_DIR` | The folder the install script installs into, instead of `~/.local/bin`. |

### The environment of the commands Zest runs

Every command Zest runs for the model, whether a `bash` call, a [command tool](command-tools.md) call or a [hook](hooks.md), gets your environment without any provider's API key variable (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and the one `api_key_env` names), any `ZEST_*` variable, `BASH_ENV` and `ENV`. Zest adds these, replacing any value you had:

| Variable | Value | Why |
|---|---|---|
| `AGENT` | `zest` | A script can tell that an agent runs it, and which one |
| `ZEST` | `1` | A script can tell that Zest runs it |
| `GIT_TERMINAL_PROMPT` | `0` | Git fails instead of waiting for a password no one can type |
| `GIT_EDITOR`, `GIT_SEQUENCE_EDITOR` | `false` | `git commit` without `-m` and `git rebase -i` fail at once instead of waiting for an editor no one can use |

Under `--isolate` the command's container gets these as well, but none of your own variables: see [Isolation](isolation.md).
