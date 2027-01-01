# Troubleshooting

Find what you see, run the first check, and follow the link when it isn't enough. In the session, `/zest` and your question does the same, once a key and a model work.

Three commands answer most questions, and none of them sends a prompt:

```sh
zest config check
zest key status
zest mcp list
```

The first checks the config file, the shell, the hooks and the model's name. The second says which key Zest uses, without showing it. The third starts each MCP server and says why one is off.

## Zest doesn't start

| You see | First check | Then |
|---|---|---|
| `zest: command not found` | `ls ~/.local/bin/zest` | When it's there, that folder isn't on your `PATH`: [add it and open a new terminal](install.md). When it isn't, install Zest again |
| `the interactive session needs a terminal` | Is the input or output a pipe, a file or a script? | Use [`zest --print "<request>"`](getting-started.md#run-once-with---print) there |
| `… needs a terminal that can move the cursor, and TERM is dumb`, or `… and TERM isn't set` | `echo $TERM` | Use a real terminal window, not Emacs' `M-x shell` or an editor's output panel |
| `… the locale … isn't UTF-8: set LC_ALL or LANG to a UTF-8 locale` | `locale` | `export LANG=en_US.UTF-8`. `LC_ALL` and `LC_CTYPE` win over `LANG`, so correct those when they are set |
| `unknown key … in …`, or another complaint about `config.toml` | `zest config check` | Correct the line it names. [Strict loading](../reference/config.md#strict-loading) says why Zest doesn't skip it |
| `OTEL_… is …`, or `OTEL_… must not …` | Do you want Zest to send [telemetry](../reference/telemetry.md)? | When the variable is meant for another program, `zest config set telemetry.enabled false`: Zest then ignores it. Otherwise correct the variable |
| `--autopilot can't be used here` | `pwd` | You are in your home folder or above it. Start Zest in the project's folder |

## The key

| You see | First check | Then |
|---|---|---|
| `no API key found` | `zest key status` | Run plain `zest`, whose welcome screen asks for the key, or `zest key set`. Never type a key into a prompt |
| `the API refused the API key` | `zest key status`, to see where the key came from | A key file wins over the variable, so an old file can hide a new variable. `K` in the list of `/provider` changes the key, or `zest key set` in the shell ([The API key](../reference/keys.md)) |
| `the server doesn't allow this request with the API key Zest sent`, or `… without an API key` | The server's own words after the colon | Often the key is fine and the account may not use this model: choose another one with `/model`, or change the plan at the server. If the words speak of the key, change it with `K` in the list of `/provider` |
| `the credit balance of the account … is too low`, or `the account … can't pay for this request` | Your balance in the provider's console | Add credits there. Zest can't. For the key of another account, `K` in the list of `/provider` |
| `ChatGPT didn't accept Zest's sign-in` | `zest key status` | `zest key login` signs in again |
| The key works in the terminal but not in an editor | Is it a variable set in `~/.zshrc` or `~/.bashrc`? | An editor started from the Dock doesn't read that file. Run [`zest key set`](../reference/acp.md#zed) once |

## The model, limits and connection

| You see | First check | Then |
|---|---|---|
| `model not available (HTTP 404)` | `zest config get model.id` and `zest config get provider.name`: do they belong together? | `/model` picks another. `zest config unset model.id` goes back to the provider's default |
| `--effort must be one of …`, or `… has no effort level …` | The levels the message names | `/effort` picks one the model has |
| `invalid request (HTTP 400)` with something about effort | The model's page at the provider | Choose a lower level with `/effort`, or another model |
| `rate limited, trying again in …` | Nothing: Zest waits and tries again | When the run ends with `you reached the provider's rate limit`, wait a while and type `/retry`. A provider that asks for a wait of more than a minute ends the run: `/retry-wait 600` lets Zest wait up to 10 minutes, and Ctrl+C still stops it. `/retries` sets how often it tries again. A higher limit comes from the provider |
| `connection error` | Is there a line `using the API endpoint …` at the start? | Then a variable or `base_url` sends requests elsewhere: `zest config show` says which. Otherwise check your network, and [the proxy variables](../reference/commands.md#environment-variables) |
| `connection error: no data from the API for 1m30s` | Is the model slow to start answering, such as a large one on your own computer or behind a gateway? | `/silence-timeout 300` has Zest wait 5 minutes from the next request on, in seconds ([`provider.<name>.silence_timeout_seconds`](../reference/config.md)). Then `/retry` |
| `connection error: nothing accepted the connection at …`, with a server you added | Is the server's own program running? | Start it, then type `/retry` |
| Another message about a server you added | the server's own program | [What the messages mean](../reference/other-servers.md#what-the-messages-mean) |
| `the run stopped at its spending limit`, or at a limit of replies or tool calls | `zest config show` | Type `continue` to go on with a new count, or raise [the limit](../reference/config.md#the-limits-of-a-run) |

## Why Zest asked, or refused

Every prompt has a line that starts with `asks:` or `autopilot asks:` and gives the reason. [Why Zest asks](../reference/commands.md#why-zest-asks) explains each one, and `/permissions` shows your rules.

| You see | First check | Then |
|---|---|---|
| A command on your allowlist asks | The `asks:` line | The allowlist covers [one plain command](../reference/config.md#the-allowlist): no pipe, `&&`, quote or variable. Ask the model for the plain command |
| `asks: git push needs your yes` and the like | [Commands that always ask](../reference/commands.md#commands-that-always-ask) | Answer it: this is on purpose. To stop it, turn the [built-in rule](../reference/commands.md#built-in-rules-on-and-off) off in `/permissions` |
| Autopilot asks | The `autopilot asks:` line | [What autopilot still asks for](../reference/commands.md#what-autopilot-still-asks-for) |
| `denied (no-approval-channel)`, and exit code 3 | Did `--print` run without a terminal? | Nobody could answer. [Let it run commands](pipeline.md#let-it-run-commands) shows the ways to allow a call |
| `denied (deny-rule)` | `/permissions` | A rule on your [deny list](../reference/config.md#the-deny-list) matched. Nothing else overrides it |
| `denied (hook)` | `/hooks` | Your `before_tool` hook failed or couldn't run, and [both block the call](../reference/hooks.md#what-a-hooks-result-does) |
| A question under autopilot with a `⚑ the before_tool hook … asks:` line | `/hooks` | Your hook ended with exit code 199, which [asks you](../reference/hooks.md#a-hook-that-asks) |
| Every command and edit is refused | Does the line above the input say `read-only`? | `/read-only off`, then `Y` ([Read-only mode](../reference/commands.md#read-only-mode)) |

## A command fails

| You see | First check | Then |
|---|---|---|
| `command not found`, only in an editor | `echo $PATH` in your terminal | The editor has a shorter `PATH`. Give it yours in [the editor's settings](../reference/acp.md#zed) |
| `command not found`, only with `--isolate` | Is the program in the image or in the project? | The container has nothing else from your computer. Set an image that holds it ([The image](../reference/isolation.md#the-image)) |
| A download or an install fails with `--isolate` | Nothing: the container has no network | [Install packages yourself](../reference/isolation.md#installing-packages), outside it |
| A command stops after two minutes | `zest config get shell.timeout_seconds` | Raise it with `/command-timeout 300`, or ask the model to run the command [in the background](../reference/background-shells.md) |
| A server the model started is gone | `/shells` | Ask for it in the background: a process left with `&` [ends with its command](../reference/commands.md#processes-a-command-leaves-running) |

## Skills, MCP servers and hooks

| You see | First check | Then |
|---|---|---|
| A skill is missing | `/skills`, or `zest skills list` in the shell, which also names each skipped one and why | The file must be named exactly `SKILL.md` and start with `name` and `description` between `---` lines. A new skill appears after `/reload` |
| `unknown command` for a skill you can see in `/skills` | What `/skills` says beside it | [Its name](../reference/skills.md#starting-a-skill-yourself) is one of Zest's own commands, or breaks the naming rule |
| A skill's new name or description isn't used | Is it the session from before the change? | `/reload`. Zest reads the list when a session opens; the instructions themselves are read each time |
| A project's skill is ignored | `/skills` | You have one of the same name, and [yours wins](../reference/skills.md#yours-and-the-projects-with-the-same-name) |
| `MCP server … is off` | `zest mcp list` | Correct what it names, then type `/reload`, which tries the server again. For one that needs a sign-in, `zest mcp login <server>`. For one you don't need now, [`zest mcp off <server>`](../reference/mcp.md#turning-a-server-off) |
| An MCP server's tools are missing, without a notice | `zest mcp list` | It says `turned off`: `zest mcp on <server>`, then `/reload` |
| An MCP server's new tools or settings don't show | Did you type `/reload`? | A session keeps [the servers](../reference/mcp.md#starting) it opened with |
| `MCP is off under --isolate` | Do you need both? | [A server would run outside the container](../reference/mcp.md#with---isolate), so Zest starts none |
| `hooks entry … can't run: its program … wasn't found` | `/hooks` | Correct the path, or remove the entry with the command the message gives |
| `timed out after …, the limit in shell.timeout_seconds` for a command tool | How long does its command take in your own terminal? | `zest config set tools.<name>.timeout_seconds 600`, then `/reload` ([Command tools](../reference/command-tools.md#defining-one)) |
| `couldn't run: timed out after …` | Run the hook's command yourself | Raise its `timeout_seconds` ([Setting a hook](../reference/hooks.md#setting-a-hook)) |
| The model goes back to work at the end by itself | `/hooks` | A `turn_end` hook failed, and the model tries to correct that, [at most 3 times](../reference/hooks.md#what-a-hooks-result-does) |

## Editors

| You see | First check | Then |
|---|---|---|
| `Unsupported protocol version: zest acp speaks only version 2` | The editor's version | Update the editor. Zest has [no version 1](../reference/acp.md) |
| Zest edits an old version of a file | Did you save the file? | Save before you send a prompt: Zest reads the files on disk |
| A command such as `/undo` does nothing | Zest's notice | Most commands [work only in the terminal](../reference/acp.md#commands-in-a-prompt) |

## Conversations, images and sessions

| You see | First check | Then |
|---|---|---|
| `the conversation no longer fits the model's context window` | the rest of the message, which says whether Zest compacted it, and `/context`, which shows what fills it | `/compact`, or `/new` for a new subject |
| `skipped …: instruction files are capped at 32 KiB in total` | `/context`, which lists the instruction files Zest sent | Shorten the file, or raise the cap with `/instruction-limit 65536`, in bytes. The files go with every request, so a higher cap costs more |
| `the prompt is too large to send` | How much did you paste or pipe in? | Save it to a file, and ask the model to read the part it needs |
| `isn't a PNG, JPEG, GIF or WebP image`, or an image that is too large | `file <image>` | Convert it to PNG or JPEG ([Size limits](../reference/images.md#size-limits)) |
| An image the provider refused makes every later prompt fail | Nothing: the image is part of the conversation | `/fork` goes back to before it |
| `no such session …` | `zest sessions list` | Use an ID from the list. A session without a prompt isn't saved |
| `… is in use by another Zest process` | Is it open in another window or an editor? | Close it there |
| `… was written by an older version of Zest …` | Nothing: it can't be continued | Start a new session. The file is unchanged |
| `session … uses the provider …, and Zest is set to …` | `zest config get provider.name` | Run the command the message gives, then open it again |
| `session … is with …, and the open one is with …` | `/status` names the provider in use | Choose the named provider in `/provider`, type `/new`, then open the session again |
| `session … uses the runner …` | Did you start it with `--isolate`? | Start Zest the same way as then |
| `/undo` refuses, or leaves something out | The plan `/undo` shows | [Limits of undo](../reference/commands.md#limits-of-undo), and [when there are no snapshots](../reference/commands.md#when-zest-takes-no-snapshots) |
| `undo.enabled is false …` | `zest config get undo.enabled` | Undo is switched off. `/snapshots on` switches it on; what a task changed before that can't be brought back |
| `/undo is off, so what autopilot deletes or changes can't come back` | `zest config get undo.enabled` | Autopilot is on in a session without undo. Commit first, turn autopilot off with Shift+Tab, or switch undo on with `/snapshots on` |
| `taking the first undo snapshot` takes long, or the snapshots take much space | Is there much in the project that git doesn't ignore? | Add it to `.gitignore`. `/snapshots off` stops the snapshots, and with them [`/undo`](../reference/commands.md#when-zest-takes-no-snapshots) |

## Zest behaves strangely

Start it without your additions:

```sh
zest --clean
```

- **What it drops, for this run only:** skills, agents, hooks, MCP servers, command tools, [items of your own beside the input](../reference/config.md#items-of-your-own-beside-the-input), extensions, your theme and [your own keys](../reference/config.md#your-own-keys): the screen and the keys are Zest's own. `/zest` is a skill, so it's gone too.
- **What it keeps:** your `AGENTS.md` files, the config file and the allowlist ([Starting with `--clean`](../reference/commands.md#starting-with---clean)).

When the problem is gone, one of the additions causes it: take them out one at a time. When it stays, look at the files `/context` lists, then at `zest config show`, which prints every setting with its value.

Still there? [Open an issue](../../CONTRIBUTING.md) with what you did, what you expected, what happened, and what `zest version` prints. `zest --trace` writes [a file with everything Zest sent](../reference/trace.md). It holds your prompts and the contents of files, so read it before you share any of it.
