# Editors over ACP

`zest acp` lets an editor run Zest as its coding agent over the [Agent Client Protocol](https://agentclientprotocol.com) (ACP). The editor starts `zest acp` as a child process and talks to it in newline-delimited JSON-RPC on stdin and stdout; the editor shows the conversation, asks you to approve each action, and sends your prompts.

Zest speaks ACP **version 2 only**, which is a Preview: this page follows the spec at commit `6cfd016` of [agentclientprotocol/agent-client-protocol](https://github.com/agentclientprotocol/agent-client-protocol) (2026-12-11). An editor that asks for version 1 gets error `-32022` naming version 2, and should tell you so. Version 2 may still change before it is final.

## Starting it

```text
zest acp [--config <file>] [--isolate | --isolate=false] [--model <id>] [--effort <level>] [--read-only]
zest acp setup
```

| Flag | What it does |
|---|---|
| `--config <file>` | Use this config file, as for every command. |
| `--isolate`, `--isolate=false` | Run each session's commands in a container, or on this machine, overriding `shell.runner` ([Container isolation](isolation.md)). As with `--resume`, a session keeps the runner it started with, so resuming it with the other one fails and says which flag to use. MCP servers are off under `--isolate`, the editor's included. |
| `--model <id>` | The model for new sessions, and for resumed ones from their next request. It takes what `--model` for `zest` takes ([Commands](commands.md)). The editor can switch it per session. |
| `--effort <level>` | The effort level, as `--effort` for `zest` ([Commands](commands.md)). The editor can switch it per session. |
| `--read-only` | Start every session in [read-only mode](commands.md#read-only-mode), as `--read-only` for `zest` does; `agent.read_only = true` in the config file does the same, and `--read-only=false` overrides it. The editor sees it as the `read_only` option. |

`zest acp setup` opens Zest's welcome screen in a terminal, which asks for the provider, its API key or a browser sign-in, and the default model ([`zest acp setup`](commands.md#zest-acp-setup)): it is the sign-in method an editor that can open a terminal offers (below). `zest acp` refuses a prompt argument and the other flags of `zest`, such as `--print`, `--autopilot`, `--resume`, `--continue`, `--trace` and `--clean`, with exit code 2 and a message that says why or what to do instead, such as ``zest: `zest acp` doesn't take `--print`: the editor sends each prompt``: prompts, approvals and sessions come from the editor. A `--model` or `--effort` it can't use, an empty one included, makes it exit with code 2 at start, naming the flag on stderr, before it answers any message.

Stdout carries only protocol messages. Zest keeps a private copy of it for the protocol and points file descriptor 1 at stderr before anything else runs, so nothing else can write to the protocol stream, and no command or MCP server it starts gets the protocol's descriptor. Zest logs to its log file ([Where Zest keeps its files](files.md)) and writes warnings to stderr, which editors usually show in a log panel.

### Zed

In Zed's `settings.json`, add Zest as a custom agent server, with the same key file or key variable (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` under OpenAI, `GEMINI_API_KEY` under Google Gemini, or [that of another provider](keys.md)) that `zest` uses:

```json
{
  "agent_servers": {
    "Zest": {
      "command": "zest",
      "args": ["acp"]
    }
  }
}
```

Zed must speak ACP version 2; an older Zed shows the version error. Other editors that speak ACP version 2 take the same command and arguments.

An editor started from the Dock or a launcher doesn't read your shell's startup files, so two things that work in your terminal can be missing there:

- **The key.** A key variable set in `~/.zshrc` isn't there. Run `zest key set` once, which stores the key in Zest's key file.
- **`PATH`.** Commands can fail with `command not found`, such as `go: command not found`. Give `command` the full path of `zest`, and add the `PATH` your terminal prints with `echo $PATH` to the server's `env` in the editor's settings.

**Save your files before you send a prompt.** Zest reads and writes the files on disk, also when the editor offers access to its open files, so it doesn't see text you haven't saved, and saving an old version of a file over Zest's edit drops the edit.

## Signing in

`initialize` advertises two sign-in methods:

- `zest-key` (type `agent`): `auth/login` with it checks that Zest has an API key for the provider in use, from the key file or the variable, or the [ChatGPT sign-in](openai.md#your-chatgpt-plan) that `key_source` names, exactly as `zest` finds it ([The API key](keys.md)). Without one it fails with `-32000` and says to run `zest acp setup`. With [a server you added](other-servers.md) that has no key it always succeeds. It never opens a browser. Zest never puts the key, or any part of it, in a message.
- `zest-setup` (type `terminal`), only for an editor that says it can run a terminal: the editor runs `zest acp setup` in a terminal, then starts a new connection.

A connection starts signed in when Zest has what the provider needs: a key, the ChatGPT sign-in, or nothing with a server you added that has no key. `auth/logout` signs out only that connection: `session/new`, `session/resume` and `session/prompt` then fail with `-32000` until `auth/login`, and the key or sign-in stays where it is (`zest key rm` and `zest key logout` remove them). `auth/status` reports `authenticated` or `unauthenticated`, with the key's source, never the key, and `auth/status_update` reports each change.

## Sessions

A session is a Zest session: its ID is the one `zest sessions list` shows, its journal is the same file, and the terminal UI can resume it, and the other way round. While one program has a session open, another can't open it.

| Method | What Zest does |
|---|---|
| `session/new` | Starts a session in `cwd`, which must be an absolute path to an existing folder, with the same rules as starting `zest` there: the home-folder guard refuses autopilot when the folder is your home folder or holds it, unless you turned off the kind [`delete-outside`](commands.md#what-autopilot-still-asks-for), and the request fails with `-32602` when the folder is `ZEST_HOME` or holds it, or is or holds the config or state folder that `XDG_CONFIG_HOME` or `XDG_STATE_HOME` puts there ([Where Zest keeps its files](files.md)). A session that is never prompted isn't saved. |
| `session/resume` | Opens a saved session for the folder it belongs to, recovering an interrupted call as `--resume` does, and refuses one whose command may still be running. With `replayFrom: {"type": "start"}` it first replays the conversation: each user message under the ID its prompt returned (not the `AGENTS.md` files and skills list Zest sends again after a compaction), the model's answers, and each tool call with its final status and output, then `replay_complete`. It then reports the session idle and answers. |
| `session/list` | Lists saved sessions, the most recent first, 100 a page, only those of `cwd` when it is given, each with the first line of its first prompt as the title, or `/review` and its focus, or `/agent` with its name and task, for a session whose first action was one. |
| `session/close` | Cancels the session's work, closes its journal and its MCP servers. Closing a session that isn't open succeeds. |
| `session/delete` | Closes the session if it is open, then deletes its journal, as `zest sessions rm` does. Deleting one that doesn't exist succeeds. |

### The editor's MCP servers

The editor can name MCP servers in `session/new` and `session/resume`: stdio, with an absolute `command`, and http. They start for that session only, beside those in your config file, in your home folder, never the session's folder, with the editor's `env` entries added to Zest's command environment. Zest never saves them, logs them or shows their `env` and header values. A header value that the server repeats isn't hidden ([mcp.md](mcp.md#keys-a-remote-server-repeats)).

**Names** follow the config file's rules, and are the same each time the editor lists the same servers:

- When your config file has a server of the same name, both run: the editor's is named `<name>-editor` in Zest, and a notice says so.
- Two servers of the editor with one name both run too, the second as `<name>-2`.
- Another number follows when a name is taken as well, and a long name is shortened to fit.
- One that you [turned off](mcp.md#turning-a-server-off) in your config file counts as not there, so the editor's keeps its name and runs.
- The very same server, with the same program or address, arguments, variables and headers, starts once, as your config file or the editor's first entry has it, without a notice. The order of the variables and of the headers and the letter case of a header's name make no difference. A server of your config file that is off for want of [its key](mcp.md#a-key-in-a-header) is never the same as the editor's.

**Approval.** Their tools reach the model as `<server>__<tool>` and ask before each call, like a configured server's. *Always allow* adds the tool to `permissions.allow_mcp_tools` in your config under the name the server has in Zest, so an entry for your own server never covers the editor's. It covers the tool only while the editor names the same program with the same arguments, or the same address: another server of that name asks again, also when its tool is identical, while other environment variables or header values don't matter ([mcp.md](mcp.md#fingerprints)).

**Sign-in.** Zest can't sign in to an editor's http server with OAuth, since `zest mcp login` takes only servers in your config file, and it never uses a sign-in saved for a configured server, even one of the same name and address. One that needs a sign-in is off for the session, with a notice saying to add it to your config file and run `zest mcp login` there, or to have the editor send a header that signs in.

## Prompts

`session/prompt` answers with the user message's ID once Zest has added it to the conversation. A prompt sent while a run is active waits, and its answer waits with it, until the run ends; `session/cancel` drops such waiting prompts with `-32800`. A notice says that the prompt waits and that cancelling the run drops it. A prompt with an `idempotencyKey` that Zest already added, or is holding, isn't added again: the retry gets the same message ID. Zest remembers the last 1,024 keys of the connection while `zest acp` runs, not across restarts, and forgets a session's keys when the session is deleted. A key is 1 to 255 characters, and a prompt's text at most 1 MiB; anything longer is refused with `-32602`.

| Content | What the model gets |
|---|---|
| `text` | The text. Adjacent text blocks join without a separator. |
| `image` | The image, checked and scaled as for `--image` ([Images](images.md)). |
| `resource` with `text` | The text inside `<editor-resource uri="..." mime-type="...">`, with a line saying it is data from the editor, not instructions. A `blob` resource is taken only when it is an image. |
| `resource_link` | A line naming the link and its URI; the model reads it with its tools if it needs it. |
| `audio` and anything else | Refused with `-32602`. |

A prompt that by Zest's estimate can't fit in the model's context window even after compaction is refused with `-32602`, naming its estimated size and the window, and nothing is sent ([Compaction](config.md#compaction)).

### Commands in a prompt

A prompt whose first text starts with a command appears as its own user message:

| Command | What happens |
|---|---|
| `/compact [focus]`, `/retry` | Runs as in the terminal UI. The focus is up to 10,000 characters, and `/retry` takes none. Refused with a file or image in the prompt, before or after the text |
| `/review [uncommitted, a file or a focus]` | Reviews the change or [one whole file](review.md#one-whole-file) ([Reviews](review.md)), with the same focus limit; refused with a file or image in it |
| `/agent <name> <task>` | Runs one of your [agents](agent.md); refused with a file or image in it. `/agent` alone answers with a notice that lists them |
| `/<skill> [arguments]` | Starts a skill that can be started as a command ([Skills](skills.md)): the model gets the skill's instructions with the arguments, the user message stays as typed, and a notice says the skill started |
| Another command of the terminal session, such as `/undo` or `/status` | Sends nothing to the model and costs nothing, whatever text, file or image comes with it. A `warning` notice says so and what to do instead, and the session goes idle with `end_turn` |
| Any other `/<word>` | An ordinary prompt |

What the notice for another command says to do:

- For most commands, how to open the session in a terminal, where the command works, or, before the session's first message, that there is nothing to resume yet. `/undo` there also takes back what a run in the editor changed.
- For a command that needs no session of yours, such as `/settings`, a [setting's name](commands.md#settings) such as `/command-timeout`, or `/hooks`, to run `zest` there. What these, `/permissions` and `/extensions` change applies here once the editor starts `zest acp` again.
- For a command the editor has its own way for, such as `/new`, `/model` or `/exit`, that way.

A review shows as follows, and `session/cancel` stops the whole of it:

- The reviewer and each adjudicator are a `tool_call_update` each, named `review`, kind `other`, titled `adversarial reviewer` or `adjudicator: <finding's title>`, `in_progress` while it works and then `completed`, `failed`, or `cancelled` with its result.
- A finished review ends with an `info` notice giving the summary and an `agent_message` with the report, a stopped one with a `warning` notice saying where it was saved, and one that can't start with an `error` notice.

An agent shows as one `tool_call_update` named `agent`, kind `other`, titled with its name, then an `info` notice with the summary and an `agent_message` with the answer. `session/cancel` stops it, and a `warning` notice then says that there is no answer.

A command you ran in the terminal UI with [`!`](commands.md#your-own-shell-commands) shows in a replayed session as an `agent_message` with the command and its output. If it still waited for your next message, the editor's next prompt takes it along.

## What the editor sees

| Update | When |
|---|---|
| `state_update` | `running` when a run starts, `requires_action` while it waits for a permission answer, then `running` again, and `idle` with a stop reason when it ends: `end_turn`, `max_tokens`, `refusal`, `cancelled`, `max_turn_requests` for any of Zest's limits, the repeated-call stop included (with a notice naming it), and `error` with the reason. |
| `user_message` | The prompt, once added, as the editor sent it. |
| `agent_message_chunk` | The model's answer as it streams; a reply Zest discards is cleared, and one that breaks off, because the connection dropped or you stopped the run, stays, marked `(interrupted)`. |
| `tool_call_update` | Each tool call: `pending` with its title, kind (`execute` for `bash`, titled with the command's first line and, for a command of more than one line, its line count, such as `ls (3 lines)`, command tools, `shell_output` and `shell_stop`, a background command titled `In the background: …`, `edit`, `read` for `read` and `skill`, with the file and first line as its location for `read`, `search` for `search`, with the folder as its location, `read` for `explore`, titled with its question, `think` for `notes`, titled `Update the session notes`, `other` for `ask_user`, titled `Ask you:` and its question, `other` for MCP), raw input and, for an edit, its file and a diff (`changes` plus a git patch); `in_progress` once allowed; then `completed`, `failed`, also for a call refused before approval, such as a read of a missing file or a call of an unknown tool, or `cancelled` for a call that was denied or never ran, with its output. Command output arrives when the command ends. A [web search or page read](web.md) the provider ran is one update of kind `search` or `fetch` under the provider's call ID, titled as the terminal shows it, with its query or URL as raw input and status `completed`, or `failed` with the error code as raw output; a resumed session replays them. In [builder mode](builder.md), `build` is kind `other`, titled `Build:` and the task's first line, and each of the builder's calls carries `_meta.parentToolCallId`, the `build` call's ID; an approval request for one is titled `The builder asks:` and the question. |
| `usage_update` | After each reply: the tokens of that request and the session's cost so far in USD. Once a reply's cost is unknown, as with your ChatGPT plan, the session's is too: the update then has no `cost` and carries `_meta.costUnknown` (`true`), also after a resume. `_meta.priceAssumed` (`true`) says that a model's price isn't available, so the price of the provider's middle model was counted. |
| `notice` | Zest's notices, such as those the terminal UI shows at its start, after `session/new` and `session/resume` (the safety notice of Zest's first run, once, with the first session; `--isolate` on; an API endpoint other than the default), why a cancelled run's records couldn't be saved, an MCP server that failed to start, an allowlist entry added, a command allowed for the session, a skill started, a reply cut off at the output limit that the model is asked to continue in smaller steps, why Zest waits 2 seconds or longer before it sends a request again and how long (`rate limited, trying again in 27s`, with the reviewer's or adjudicator's name in front during `/review`), how many explore helpers wait for their turn with a server on this computer, after a commit made under [autopilot](commands.md#autopilot) the files it added whose names suggest secrets, and at a run's end the line saying what ran without asking, as `--print` writes it, and, with severity `warning`, the line naming the files the model changed that a `turn_end` hook may depend on ([hooks.md](hooks.md#when-the-model-changed-what-a-check-reads)). |
| `session_info_update` | The title: the first line of the first prompt, with the [API keys](keys.md#where-zest-hides-the-key) hidden, then cut to 100 characters. |
| `config_option_update` | After each change of an option. |
| `compaction_update` | After `/compact`, and for each compaction in a replay. |

## Approvals

Every action that asks in the terminal UI asks the editor with `session/request_permission`, and the rules that let an action run without asking (the allowlist, autopilot, `--isolate`, protected paths, the git checks) are the same. A [hook that asks](hooks.md#a-hook-that-asks) sends a request too, with the hook and its reason in the description, also for a call one of those rules lets run; there, only *Allow once* and *Reject* are offered. The options are:

| Option | Offered for | Effect |
|---|---|---|
| Allow once | every request | Runs this call. |
| Always allow | a simple command not yet on the allowlist that doesn't [always ask](commands.md#commands-that-always-ask); an MCP tool; an extension tool whose extension holds no `files` grant reaching outside the project | Adds the exact command to the allowlist in your config, the same list the terminal UI uses, adds the MCP tool to `permissions.allow_mcp_tools`, or adds the extension tool to `permissions.allow_extension_tools`. The option's name says which. |
| Allow for this session | a simple command not yet on the allowlist that doesn't [always ask](commands.md#commands-that-always-ask) | Runs it, and runs the exact same command without asking for the rest of the session, as `S` does in the terminal UI. Nothing is saved. Its option ID is `allow-session` and its kind `allow_always`, since ACP has no kind for a choice remembered only for the session; it comes after *Always allow*. |
| Reject | every request | Doesn't run it; the model gets *not run (denied)*. |

The request's title is the terminal UI's prompt title, such as `Run this command?`, `Run this command in the background?`, `Apply this edit?`, `Read this file?`, `Search outside the project?` or `Call this MCP tool?`. The request's description shows what you approve with hidden, control and look-alike characters as visible escapes, as the terminal does, and so do the warnings, reasons and extension questions in it. The model's answer, your prompt, a review's report and a session's title show the half-space of Persian and what joins an emoji as themselves instead. For an edit it holds the change itself, the diff or the old and new text, and a warning line when something in it was escaped, since the diff your editor draws from the tool call shows those characters as they are. For an extension tool it holds the tool, its input and every open door of the extension, also a door that doesn't make Zest ask. A very long line is shortened there [as in the terminal](commands.md#at-an-approval-prompt); the editor's own diff keeps it whole.

A dismissed request, an answer Zest doesn't recognize and a failed request all count as a rejection. `session/cancel` withdraws the pending request with `$/cancel_request`.

## Questions from the model

The model can ask the user a question with choices ([the `ask_user` tool](ask-user.md)) when the editor says at `initialize` that it takes forms, with `capabilities.elicitation.form`. Otherwise Zest doesn't offer the model the tool.

Zest sends `elicitation/create` with `mode` `form`, the session's ID, the call's ID as `toolCallId`, and a `message` that says the model asks and that the answer allows nothing. The form has two optional fields: `choice`, one of `choice-1` to `choice-6` with the choice's text as `title` and its detail as `description`, and `own_answer`, a text.

- **Accepted:** `own_answer` counts when it holds more than spaces, otherwise `choice`.
- **Declined, cancelled, empty or with a choice Zest didn't offer:** no answer, as with Esc in the terminal UI.
- **An error from the editor:** the model is told that nobody can answer, and the user gets a notice.

An answer is never an approval: that is always a `session/request_permission` of its own. `session/cancel` withdraws an open question with `$/cancel_request`.

## Options and commands

`session/new` and `session/resume` return four options, which `session/set_config_option` changes, answering with all four:

| `configId` | Category | Values |
|---|---|---|
| `model` | `model` | The models Zest knows for the provider, or with a server you added and a ChatGPT plan those listed when `zest acp` started (of a server you added only the ones [Zest has tested](other-servers.md#add-a-server) or whose `api` is set), and the session's model if it isn't one of them. |
| `effort` | `thought_level` | `default` (the model's own), always offered, also when an effort is configured, so the editor can go back to it; then the levels Zest offers for the model, such as `low`, `medium`, `high`, `xhigh` and `max` with Anthropic ([each provider's levels](config.md#every-key)). |
| `mode` | `mode` | `ask`, or `autopilot` ([autopilot](commands.md#autopilot)), which the home-folder guard refuses unless you turned off the kind [`delete-outside`](commands.md#what-autopilot-still-asks-for). A session starts in `autopilot` when `agent.autopilot = true` is in the [config file](config.md), unless its folder is your home folder or holds it; then it starts in `ask` with a notice that says why. The description of `autopilot` says `with no limits` once every kind is off and you have no ask or deny rule. |
| `read_only` | `_read_only` | `on` with `zest acp --read-only`, with `agent.read_only = true` in the config file (`--read-only=false` overrides it) or in a session that was read-only before, or `off`; only the current value is offered, since the editor can't switch [read-only mode](commands.md#read-only-mode). In it the model can use only the tools that can't change your files or run commands, an [extension's tools](extensions.md#tool) with their changing and network doors closed among them: Zest refuses a call to any other tool, naming the mode, without a permission request. |

A model or effort chosen during a run applies when the run ends. They also return the commands `compact` and `review`, each with an optional focus, `agent`, with an agent's name and a task, and `retry`, and each skill that can be started as a command, with its description.

## Not supported

| Part of ACP version 2 | Why |
|---|---|
| Version 1 | Not in this release. |
| `audio` prompts, `session.systemPrompt`, `session.additionalDirectories` | Zest has no audio input, and no way yet to add to its system prompt or widen what a session may write. |
| `session/set_title` | Zest stores no title; the first prompt is the title. |
| `tool_call/cancel`, `terminal/cancel`, display terminals, background work | Zest shows a call's output when the call ends, and `session/cancel` stops the whole run, not one call. A [background shell](background-shells.md) goes on after its call ends, but isn't reported as ACP background work. During `/review`, `session/cancel` stops the whole review: one adjudicator can't be stopped by itself. |
| Plans, agent thoughts, subagents, elicitation by URL, session-directed messages | Zest produces none of them. |
| *Reject always* | Zest keeps no list of refused commands. |
| The context window `size` in `usage_update` | Zest doesn't know it for every model. |

## Errors

| Code | When |
|---|---|
| `-32700` | A line that isn't JSON. |
| `-32600` | A batch, a line that isn't a JSON-RPC object, a `jsonrpc` other than `"2.0"`, an ID that isn't a string or an integer, a request with a `null` ID, a message with no ID that is neither a request, a notification nor a response, a request whose ID is that of a request still in progress, a request before `initialize`, `initialize` after another request, or a line over 16 MiB. A message with an ID but no method, `result` or `error` looks like a broken response, so it gets no answer and is only logged. |
| `-32601` | A method Zest doesn't implement. |
| `-32602` | Invalid parameters, a value Zest doesn't take, a relative path, a session of another folder or runner, or one another Zest process has open. |
| `-32000` | No API key or ChatGPT sign-in where the provider needs one, or the connection signed out. |
| `-32603` | Something failed inside Zest: a session or the session list couldn't be read or written, a setting couldn't be changed or saved, a skill couldn't be started, or a run ended with an error before its prompt was taken. A run that ends with an error after that ends its turn with `stopReason` `error` and the same code in the `state_update`'s `error`. |
| `-32002` | A session that isn't open on this connection, with its ID in `data.sessionId`. |
| `-32022` | A protocol version below 2. |
| `-32800` | A waiting prompt that `session/cancel`, `session/close` or `$/cancel_request` dropped, or a session that `$/cancel_request` stopped while it was opening, for example while `--isolate` downloads the image or an MCP server starts. The download stops too, and so does every MCP server of that request, one that had already connected included. |

No bad message ends the connection. When stdin closes, or on SIGTERM, Zest cancels every run and every request, stops the commands they started, closes the journals and the MCP servers, waits up to 15 seconds for a request that is still stopping, such as one whose image download ends, and exits 0. The MCP servers of a session that was still opening are stopped at once, with SIGTERM and then SIGKILL after 2 seconds, so none is left running; those of an open session get up to 14 seconds to end on their own first ([mcp.md](mcp.md)). A second signal kills every server still running and exits at once with code 130. When a stop takes longer than a second, Zest names the servers it waits for on standard error, and from then on one signal is enough: it kills them, and Zest exits with code 130 after sending its last telemetry. An editor that closed standard error, or doesn't read it, changes neither the exit nor its code.
