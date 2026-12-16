# Hooks

A hook is a command you set in your own config file that Zest runs at a fixed moment of a run. Zest has two moments, or events: `turn_end`, when Claude finishes a reply without asking for a tool, and `before_tool`, when a tool call is prepared and before its approval is decided. A hook can send Claude back to work or block a tool call; it can never allow anything without asking.

Hooks come only from your config file: `config.toml` in Zest's config folder, or the file `--config` names. Zest never reads hooks from the project, so a repository can't add a hook. A hook you set can still run the project's code: `make check` runs the project's `Makefile`, and its targets run the project's scripts and tests, every time the hook fires and without asking. With autopilot on, the model can change those scripts and tests before the hook runs them; only `Makefile` itself and the other [protected paths](../guides/getting-started.md#autopilot) ask. Under [`--isolate`](#under---isolate), hooks run in the container like commands. No hook is set by default. `zest --clean` runs no hook ([`--clean`](commands.md#zest)).

## Setting a hook

```toml
[[hooks]]
event = "turn_end"
command = ["make", "check"]
timeout_seconds = 300

[[hooks]]
event = "before_tool"
command = ["/home/me/bin/zest-guard"]
```

| Key | Default | Accepted values |
|---|---|---|
| `event` | none: required | `"turn_end"` or `"before_tool"` |
| `command` | none: required | The program and its arguments as an array of strings, such as `["make", "check"]`. Zest runs it without a shell, so `"make check"` as one string is refused: write `["sh", "-c", "make check"]` if you want a shell. The program is looked up on `PATH` or given as a path; a relative path is taken from the session root |
| `timeout_seconds` | `60` | A whole number of seconds from 1 to 86400 |

Hooks of the same event run one after another, in the order of the file. `/hooks` in the session lists the hooks in force, by event, with the config file's path. After a change to them, `/reload` reads the file again and the next session (`/new`) runs the new hooks. Each runs in the session root with the environment a `bash` call gets, `AGENT=zest` and `ZEST=1` among it (see [the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)), stdin holding the event as JSON, and stdout and stderr captured, capped at `shell.max_output_bytes` and sanitized as a command's output is. Zest stops a hook still running at its timeout, as it stops a command.

Strict loading refuses, with exit code 2 before anything is sent, a hooks entry with an unknown key, an event Zest doesn't have, a missing or empty command, a command given as one string or a timeout out of range.

## What a hook gets on stdin

One line of JSON and a newline. The field names are those of Claude Code's hook input where the meaning is the same, so a hook script written for Claude Code mostly works.

| Field | Events | Meaning |
|---|---|---|
| `hook_event_name` | both | `turn_end` or `before_tool`. Claude Code names its events differently (`Stop`, `PreToolUse`) |
| `session_id` | both | the Zest session's ID |
| `cwd` | both | the session root, where the hook runs |
| `tool_name` | `before_tool` | the tool's name, such as `bash`, `edit`, `read`, `search`, `explore`, `shell_output`, `shell_stop`, `skill`, `notes`, a [command tool](command-tools.md)'s name or an [MCP tool](mcp.md)'s `<server>__<tool>` name. Claude Code's tool names are capitalized (`Bash`) |
| `tool_use_id` | `before_tool` | the call's ID |
| `tool_input` | `before_tool` | the input the model sent, such as `{"command": "npm test"}` for `bash` |
| `action` | `before_tool` | Zest only: the action as the [journal](journal.md) records it in `tool_requested`: `kind` `command` with `command` (for a command tool, its exact argument list as one shell-quoted line) and `background: true` for a background command, `kind` `shell` with `operation`, `id` and `wait_seconds` when given, `kind` `edit` with `path` (absolute), `location` (`inside`, `outside` or `protected`), `create` (only when the edit creates the file, as `true`), `old_text` and `new_text`, `kind` `read` with `path`, `location`, and `offset` and `limit` when given, `kind` `search` with `path` (the folder or file), `location`, and `pattern` and `name` when given, `kind` `explore` with `question` (the explore helper's own reads and searches go to the hook too, each as its own `read` or `search`), `kind` `skill` with `skill` and `file`, `kind` `notes` with `text`, the whole new notes (the journal leaves `text` out, since the call's input in its `assistant_message` holds it), or `kind` `mcp` with `server`, `name` (the tool's name on its server) and `arguments` (the exact JSON text the model sent) |

```json
{"hook_event_name":"before_tool","session_id":"20261211-101500-1a2b3c4d","cwd":"/work/proj","tool_name":"bash","tool_use_id":"toolu_01","tool_input":{"command":"rm -rf build"},"action":{"kind":"command","command":"rm -rf build"}}
```

Claude Code's other fields, such as `transcript_path` and `permission_mode`, aren't there, and Zest reads nothing a hook prints on stdout as a decision: only the exit status counts.

## What a hook's result does

A hook that **ran** either passed (exit code 0) or failed (any other exit code). A hook that **couldn't run** never gave an exit code: its program wasn't found or couldn't start, it ran past its timeout, or a signal ended it.

| Event | Passed | Failed (non-zero exit) | Couldn't run |
|---|---|---|---|
| `turn_end` | The next hook runs; after the last, the run ends as usual | Zest sends Claude back to work with a user message that names the hook, counts the tries (`1 of 3`) and holds the hook's result: its exit code, stdout and stderr. Hooks after it don't run this time | A warning to you, and the next hook runs: Claude can't fix a missing or hung script, so it isn't sent back |
| `before_tool` | The next hook runs; after the last, the call goes on to the normal approval: the allowlist, autopilot, `--isolate` or a prompt | The call is blocked without asking, even under autopilot: the decision's source is `hook`, and Claude gets `Not run (denied)` with the hook's result as the call's result | The same as failed: the call is blocked (fail closed), and the decision says why |

Unlike Claude Code, where only exit code 2 blocks, every non-zero exit code counts as a failure here.

Zest sends Claude back at most 3 times for one user message. When a `turn_end` hook fails a fourth time, the run stops with reason `error` and exit code 1, and the message says which hook still failed.

Hooks don't run for a reply that stops for another reason, such as a limit, an error or a cancelled run. A cancelled run stops the hook that is running.

## Where you see hook runs

- In the session, each hook run shows its event, its command and how it ended, such as `passed`, `failed: exit code 1` or `couldn't run: timed out after 60 s`.
- `--print` writes the same two lines on stderr, starting with `⚑ hook`, and a hook that couldn't run at `turn_end` adds a `zest: warning:` line.
- `--output jsonl` writes a [`hook_run` record](jsonl.md#hook_run) for each run.
- The session journal records each run in a [`hook_run` record](journal.md#record-types), with the message sent to Claude when a `turn_end` hook sent it back, so a resumed session sends the same conversation.

## Under `--isolate`

With `--isolate`, or `shell.runner = "container"`, each hook runs in a new container, as each command does ([Container isolation](isolation.md)): it sees only the session root, has no network, and gets its stdin through the container client. The program must exist in the image, not only on your machine.
