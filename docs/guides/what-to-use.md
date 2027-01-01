# What to use when

Find what you want to do, type the first command, and follow the link for the rest. New to Zest? Start with [your first task](getting-started.md#your-first-task).

A command that starts with `zest` is typed in your shell. One that starts with `/` is typed in the session.

## Find the feature for your goal

### Every day

| You want to | Start with | More |
|---|---|---|
| Understand a project without changing it | `zest --read-only`, then ask, such as `how is this project laid out?` | [Read-only mode](../reference/commands.md#read-only-mode) |
| Change code | `zest`, then say what should be different when it's done | [Your first task](getting-started.md#your-first-task) |
| Show the model a file or a screenshot | `@` and part of the path; Ctrl+V for an image on the clipboard | [Files with `@`](../reference/commands.md#finding-files-with-), [Images](../reference/images.md) |
| Correct the model while it works | Type the correction and press Enter | [Messages during a run](../reference/commands.md#messages-during-a-run) |
| Have a change checked before you commit | `/review` | [`/review`](../reference/review.md) |
| See what the last task changed, line by line | `/diff`. It covers the files `/undo` covers | [Diff](../reference/commands.md#diff) |
| Have a plan or another document checked against the project | `/review docs/plan.md` | [One whole file](../reference/review.md#one-whole-file) |
| Take back the files of the last task | `/undo`, which first shows what it would do. It needs `undo.enabled`, which is on unless you switch it off | [Undo](../reference/commands.md#undo) |
| Go back to an earlier prompt and try another way | `/fork` | [Fork](../reference/commands.md#fork) |
| Go on with yesterday's work | `zest --continue` in the same folder, or `/sessions` in the session | [Sessions](getting-started.md#sessions-and-resuming) |
| Make room in a long conversation | `/compact`; for a new subject, `/new` | [Compaction](../reference/config.md#compaction) |
| See what the session has cost | `/status` | [What it costs](providers.md#what-it-costs) |
| Keep a dev server or a long build running | Ask for it: `start the dev server in the background`. `/shells` lists what runs, `/shells stop <id>` stops one | [Background shells](../reference/background-shells.md) |
| Be asked less often | `S` or `A` at a command's prompt | [How much to let Zest do](#how-much-to-let-zest-do) |

### Make it yours

| You want to | Start with | More |
|---|---|---|
| Tell the model your project's rules once | An `AGENTS.md` file in the project | [Instruction files](../reference/files.md#instruction-files) |
| Send a prompt you use often | `/prompts add <text>`, then `/prompts` | [Saved prompts](../reference/commands.md#your-saved-prompts) |
| Teach the model how you do one kind of task | A skill in `~/.agents/skills/` | [Skills](../reference/skills.md#adding-a-skill) |
| Add a command, a tool, a check, colors or a layout of your own to Zest | Ask for it: `add a command /standup to yourself` | [Add something to Zest](#add-something-to-zest) |
| Hand a task to a helper with instructions of its own | `/agent <name> <task>`, after you wrote the agent's file | [Agents](../reference/agent.md) |
| Plan with one model and have another make the changes | `zest config set agent.builder true`, then `zest config set builder.model <model>` | [The model of the builder](../reference/config.md#the-model-of-the-builder) |
| Go on talking with the model while the changes are made | `zest config set agent.builder true`, then ask for the change | [Talking while the builder works](../reference/builder.md#talking-while-the-builder-works) |
| Change the model, a limit or the colors | `/settings` | [Settings](../reference/commands.md#settings) |
| Move or hide the cost, the model or the folder around the input | Ask for it: `put the cost on the left` | [What to ask for](../reference/themes.md#what-to-ask-for) |
| Show the git branch, or another short text of yours, beside the input | A `[[ui.items]]` table in the config file | [Items of your own](../reference/config.md#items-of-your-own-beside-the-input) |
| See the results of a tool in a form of your own, such as only the failed tests | `zest extension add <path> --view bash` | [Results drawn by an extension](../reference/extensions.md#view) |
| Open a list of your own, such as your tickets, and put one into the input | `zest extension add <path> --command`, then `/<its command>` | [Commands of an extension](../reference/extensions.md#command) |
| Complete a word of your own after a sign, such as `#12` | `zest extension add <path> --completion` | [Suggestions of an extension](../reference/extensions.md#completion) |
| Give an action, such as opening the last output, another key | `zest config set ui.keys.open_output ctrl+y`, then `/reload` | [Your own keys](../reference/config.md#your-own-keys) |
| Change a mark, or how headings, code and links in the answers look | Ask for it: `put a dot before the answers` | [What to ask for](../reference/themes.md#what-to-ask-for) |

### Connect it to other things

| You want to | Start with | More |
|---|---|---|
| Use Zest in a script | `zest --print "<request>"` | [Run once with `--print`](getting-started.md#run-once-with---print) |
| Use Zest in CI | The script in the guide | [Zest in a pipeline](pipeline.md) |
| Use Zest in an editor | `zest acp setup`, then name `zest acp` in the editor's settings | [Editors over ACP](../reference/acp.md) |
| Give the model a tool of another service | `zest config add mcp.servers …` | [MCP servers](../reference/mcp.md) |
| Stop starting an MCP server without removing it | `zest mcp off <server>` | [MCP servers](../reference/mcp.md#turning-a-server-off) |
| Run a check whenever the model says it's done | `zest config add hooks …`, or `/hooks` | [Hooks](../reference/hooks.md) |

## Add something to Zest

Ask Zest in plain words, such as `add a command /standup to yourself`, or do it by hand. The page of each part has a complete example, how to check it and how to take it back:

- **A command of your own**, such as `/standup`: [a skill](../reference/skills.md#a-command-of-your-own).
- **Something the model can call**, such as a look into your ticket system: [a command tool](../reference/command-tools.md#a-tool-with-a-script), or an [MCP server](../reference/mcp.md) when the service has one.
- **A stop, a check or a question** before something runs, or a check after it: [a hook](../reference/hooks.md#adding-a-hook).
- **A rule about how the model works or writes**, such as `always answer in Dutch` or `use tabs here`: a line in an instruction file, `~/.agents/AGENTS.md` for [every project](../reference/files.md) or the project's `AGENTS.md`. The model can forget such a line; when a script can check the rule and it must hold, take a hook.
- **Another look**, such as other colors, a dot before the answers or the cost on the left: [a theme](../reference/themes.md#a-theme-of-your-own). [Start from the theme in use](../reference/themes.md#what-to-ask-for), or the change drops what it sets.
- **A short text beside the input**, such as the git branch: [a script in `[[ui.items]]`](../reference/config.md#items-of-your-own-beside-the-input).
- **Only when none of these fits**, such as filtering what the model reads or drawing a tool's results: [an extension](../reference/extensions.md). [The comparison below](#command-tool-hook-mcp-server-or-extension) says how a command tool, a hook, an MCP server and an extension differ.

### When the model adds it

1. **It says first what it will add and where**, and waits for a yes before it adds something that runs by itself or makes Zest ask less. A hook runs by itself.
2. **It never loosens a permission rule on its own:** no allow rule, no kind of question turned off, no autopilot, unless you asked for exactly that.
3. **Yours or the project's:** a skill can be either, so the model says which one it takes, and asks when that matters, as in a repository you share. Command tools, hooks and themes are always yours and hold in every project; for one project only, the script checks the folder it starts in.
4. **It tries the script and checks the result** as the part's page says, before it says that it's done. [With `--isolate`](#with---isolate) it can't, and you do.
5. **You type `/reload`**, or start a new session with `/new`. The model can't. [A line after the run](../reference/commands.md#when-something-new-waits-for-reload) names what waits.
6. **It says how to take it back.**

### Where its script goes

Put the script of a hook or a command tool in a folder `scripts` in Zest's config folder, `~/.zest/scripts/` on macOS and `~/.config/zest/scripts/` on Linux; `zest config path` prints the config folder. Name it in the config by its full path, since Zest doesn't expand `~` there. Zest starts the script as it is at that moment: a change to it holds at once, without `/reload`, and no line names it. So it matters what asks before the model changes it:

- **With autopilot off,** an edit or a command asks there as it does anywhere.
- **With autopilot on,** an edit there and a command that writes there still ask, while the kind [`zest-rules`](../reference/commands.md#what-autopilot-still-asks-for) is on, as it is until you turn it off. In another folder, such as `~/bin`, autopilot changes the script without a question.
- **Never noticed under autopilot:** a change that another script or a program's own code makes, and a `chmod` ([What autopilot doesn't notice](../reference/commands.md#what-autopilot-doesnt-notice)).

The `read` and `search` tools refuse Zest's own folders, so the model looks at the script with `cat`.

### With `--isolate`

With [`--isolate`](../reference/isolation.md) the model's commands, hooks and command tools run in a container, which sees only the project. No `zest` command works there, `cat` shows nothing of Zest's folder, and a hook or a command tool can't reach a script there: a `before_tool` hook then blocks every call it covers. So:

1. **The model doesn't change the config file.** It gives you the finished `zest config add …` command, or the one that takes something back. You run it in a shell of your own, then `zest config check`, and type `/reload`. The same goes for every other `zest` command a page names, such as `zest skills list` after a new skill.
2. **The script's text stands in the config file itself,** where no command in the container can change it, between `"""`. For a hook that is `command = """<text>"""`, and for a command tool `command = ["sh", "-c", """<text>""", "sh", "{input}"]`, whose text has the input as `$1`. The whole entry stands between single quotes in the shell, so the text can't hold one, and a backslash in it is written twice.
3. **The programs it uses must be in the image.** The default image has `git` and Perl, but no `jq`.

A script inside the project works too, but any command can then change it without a question.

## Skill, agent, explore, builder mode or `/review`

All five give the model instructions or a helper. They differ in who starts them and in what the helper may do.

| | Good for | Who starts it | Where it works | What it can change |
|---|---|---|---|---|
| [Skill](../reference/skills.md) | A kind of task you explain again and again | The model, when a task calls for it, or you with `/<skill>` | In your conversation | What the model can, asking as usual |
| [Agent](../reference/agent.md) | A task whose files and output you don't need afterwards, such as reading a long log | Only you, with `/agent <name> <task>` | In a conversation of its own; only the answer comes back | It has no edit tool, but its commands and MCP tools can change things. They ask as usual |
| [Explore](../reference/explore.md) | A question about the project, such as where something is written | Only the model | In a conversation of its own; only the answer comes back | Nothing: it reads and searches inside the project |
| [Builder mode](../reference/builder.md) | A large change: the main conversation plans and reviews, and one builder does the work | You turn it on with the Builder row of `/settings`; the model then starts each build | The builder has a conversation of its own | What the model can, asking as usual |
| [`/review`](../reference/review.md) | Finding what is wrong with a change | Only you | In conversations of its own; the report comes back | It has no edit tool. Its commands [run without asking](../reference/review.md#commands-run-without-asking) |

When in doubt, use none of them: ask in the session, and use `/review` before you commit.

## Command tool, hook, MCP server or extension

All four are set up in your own config file, never by a project. Try them in this order: each one needs more setup and more trust than the one before.

| | Good for | Who runs it | Does it ask? | A change to it applies |
|---|---|---|---|---|
| [Command tool](../reference/command-tools.md) | A command the model should call with the right arguments | The model | As a command does | After `/reload` or `/new` |
| [Hook](../reference/hooks.md) | A check or a formatter that must run every time, or a question before certain calls | Zest, before a tool call, after one, or when the model finishes | Never about the hook: you allowed it by setting it. A hook can [ask about a call](../reference/hooks.md#a-hook-that-asks) | By itself when you change it on a Zest screen, else after `/reload` or `/new` |
| [MCP server](../reference/mcp.md) | A service that already has a server, such as an issue tracker | The model calls its tools | Each call, until you always allow that tool | By itself when you change it on a Zest screen, else after `/reload` or `/new` |
| [Extension](../reference/extensions.md) | Filtering what the model reads, checking calls, items beside the input, drawing results or answers, a `/` command with a screen of its own, suggestions while you type, or a tool of your own in WebAssembly | Zest or the model | Once for its doors, at install; a call of its tool asks when it has a door such as `exec` or `http` | By itself when you change it on a Zest screen, else after `/reload` or `/new` |

**The main risk:** a hook and an MCP server are programs that run as you, and Zest doesn't see what they do inside. An extension with doors acts as you too. Add only those you trust.

## The session, `--print`, JSON Lines, an editor or CI

| | Use it when | Who approves |
|---|---|---|
| `zest` | You work on something and want to see and answer each step | You, at each prompt |
| `zest --print "<request>"` | You want one answer, in a terminal or a script | You, when there is a terminal; without one, a call that would ask is denied |
| `zest --print --output jsonl "<request>"` | A program reads the result: [a stable format](../reference/jsonl.md), one record a line | The same |
| `zest acp` | You want to stay in an editor that speaks [ACP version 2](../reference/acp.md) | You, in the editor |
| `zest --print` in CI | Nobody is there to answer | Nobody: [the pipeline guide](pipeline.md#let-it-run-commands) says what to allow |

`/diff`, `/undo`, `/fork` and `/settings` work only in the session.

## How much to let Zest do

Start at the top, and go down only as far as the work needs.

| Your work | Use | What still asks | The main risk |
|---|---|---|---|
| Look around, or plan | `zest --read-only` | Reads outside the project and of secret-looking files. No command runs and no file changes | What the model reads still goes to the provider |
| Everyday changes | `zest`, with nothing more | Every command and edit | You approve something you didn't read |
| The same command again and again, such as the tests | `S`, then Enter, at its prompt | Everything but that exact command, until the session ends | It runs whatever the project's code does by then |
| A harmless command you use every day | `A` at its prompt, which puts it on the [allowlist](getting-started.md#the-allowlist) | Everything not on the list | It holds in every project and every session from then on |
| A long task in a project you trust | Shift+Tab for [autopilot](getting-started.md#autopilot), after a commit | Only [a short list](../reference/commands.md#what-autopilot-still-asks-for), such as `git push` | A mistake outside the project stays: `/undo` covers only the project's files that git doesn't ignore |
| Commands you don't trust | [`zest --isolate`](../reference/isolation.md), after a commit | Edits. Commands run without asking, in a container with no network | A command can still change or delete any file in the project, and read its `.env` |
| A project or a request you don't trust at all | `zest --read-only`, or a virtual machine with nothing of yours in it | As above | Without either, a project's files can talk the model into harm |

- **`/permissions`** shows the rules in force, and takes one back.
- **[The deny list](getting-started.md#the-deny-list)** refuses a command whatever else would let it run.
- **Read-only mode wins over autopilot.**

[The security model](../security.md) says what Zest protects and what it doesn't.
