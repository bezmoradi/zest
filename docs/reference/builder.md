# Builder mode

In builder mode the conversation you talk to plans the work, reads the code and reviews, and one builder makes every change and runs every check. The main conversation's context then holds the plan and the review, not every file the change touched and every line of test output.

Builder mode is off by default. Turn it on with the Builder row in `/settings`, which asks whether the change is for this session only or saved as the default, or with `agent.builder = true` in the [config file](config.md) (`zest config set agent.builder true`). The change takes effect from the next prompt, and the model is told when it does. It works the same with every provider.

## What each side gets

| | Main conversation | Builder |
|---|---|---|
| Tools | `read`, `search`, `explore`, `skill`, `notes`, the provider's web tools, `build`, `build_diff`, and the tools of an extension without `exec`, `files.write`, `http` and `net` doors ([extensions.md](extensions.md)) | `bash`, `edit`, `read`, `search`, `skill`, command tools, extension tools, MCP tools and the MCP toolbox, the background-shell tools, its own `notes` and `build_report` |
| Changes files, runs commands | never | yes, asking as the session's rules say |
| Instruction files and skills | as without builder mode | the same `AGENTS.md` or `CLAUDE.md` files and skills list, in its first message and again after each compaction |
| Notes | the session notes | its own notes, kept apart from the session notes |

With builder mode on, a call the main conversation makes to any other tool is refused by Zest and nothing runs, even under `--autopilot`. With builder mode off, a call to `build` or `build_diff` is refused the same way and Zest works as it does without it. Under `--read-only` both are refused, since nothing may change. The model's tool list holds every tool in every mode and never changes in a session; a block at the start of a message tells the model which mode is on ([why](../development.md#why-a-conversation-only-grows)).

## build

`build` takes a handoff:

| Input | |
|---|---|
| `task` | what the whole handoff is for: the goal, the files that matter, the rules to follow and the checks to run |
| `tasks` | the numbered tasks, 1 to 32, each with `id` (unique in this build: a letter or digit, then letters, digits, `.`, `_` and `-`, up to 32 characters), `task` and `done_when`, what shows it is done |
| `fresh` | optional: `true` starts a new builder for this build; left out or `false`, the builder keeps its conversation |

All the text together is at most 16000 characters. The builder sees `task`, then each task as `[<id>] <task>` with a `Done when:` line, as its next user message. The builder keeps one conversation for the whole session: a later build builds on what it did before. A build with `fresh` closes that conversation and starts a new builder, whose first message says so; the new builder gets the earlier builder's notes, and the files keep its changes. It ends each build with a report, the `build_report` tool, which runs without asking (see [The report](#the-report)); the report comes back as the result of the `build` call, with a footer such as `[the builder finished after 3 tool calls; build_diff shows what it changed in this prompt]`. When the project's files are the same after the build as before it, a line under the footer says `[this build changed no file in the project; files that /undo doesn't cover, such as those git ignores, aren't checked]`: a fact for the main conversation to weigh, since a build can rightly change nothing. When files changed, the line names them instead, whatever the builder's report claims: `[this build changed 2 files: old.go (deleted), new.go (created); files that /undo doesn't cover, such as those git ignores, aren't checked]`. It names at most five, deleted ones first and then by name, and how many more; a file without `(created)` or `(deleted)` was there and changed. A name that ends with `/` is a folder whose permissions changed. What you or another program changed in the project during the build is among them. Zest compares two [undo snapshots](commands.md#undo) of its own for these lines, and says nothing when it couldn't take one or compare them. When the builder's edits changed files outside the project, another line names them, each once: `[this build also edited files outside the project: /Users/me/notes/todo.md]`, or the first five and how many more. It covers only what the `edit` tool wrote; Zest can't know which files a command wrote outside the project. The terminal UI shows these lines again when you resume the session. Builds run one at a time: two `build` calls in one reply run one after the other, never side by side.

The builder's system prompt is the main conversation's without its paragraph on modes, which only the main conversation has, followed by a note saying it is the builder and how to report. Its model is the session's model.

- **Approvals.** The builder's calls go through the same approval rules as the main conversation's: the allowlist, the deny list, `--isolate` and autopilot, which it reads from the session at each call, so turning autopilot on or off while the builder works applies from its next call. A prompt for one of its calls says `The builder asks:` in front of the question. Under `--print` with no way to ask, a builder call that needs approval doesn't run, and the run exits with code 3, as for the main conversation's calls.
- **Hooks.** Every hook runs for the builder's calls as for the main conversation's: `before_tool` before each of its calls, `after_tool` after each that ran, and `turn_end` when it ends its report after using a tool, which can send it back to work up to 3 times before `build` returns. The main conversation's own calls run hooks as usual, `build` included; its `turn_end` hooks are left out when they passed for the builder and [no file changed since](hooks.md#when-turn_end-hooks-run).
- **Limits.** The builder's replies, tool calls and cost count against the run's `agent.max_turns`, `agent.max_tool_calls` and `agent.max_run_cost_usd`, together with the main conversation's. When the builder reaches a limit it gives its short summary, then the main conversation gives its own, and the run ends at the limit.
- **The run's end.** A builder call that couldn't be asked counts in the run's exit code, and the builder's calls that ran without asking count in the `ran without asking` line.
- **Undo.** A prompt's work is one task for [`/undo`](commands.md#in-the-session), the builder's changes included. The builder's next task starts with the same note about the undo that the main conversation gets, so neither relies on changes that are gone; after `--continue` or `--resume` too.
- **Steering.** A message you send while the builder works, its `turn_end` hooks included, goes to the builder before its next step, as a correction to its task. One you send once the build shows on screen, while Zest still takes its first [undo snapshot](commands.md#undo) of the project, goes to the builder with its task. Either way the `build` result ends with what the builder got, so the main conversation knows too. A message that comes as the builder ends, too late for it to read, or while Zest takes its snapshot after the build, goes to the main conversation as a steer instead.
- **Its context.** The builder compacts like the main conversation. With `context.compaction = "off"`, a builder whose context fills ends; `build` says so, and the next `build` starts a new builder, whose first message says the earlier one ran out of context and holds the earlier builder's notes. That holds after `--continue`, `--resume` or `/fork` too, until the new builder has started: after that they bring back the new builder's conversation, and nothing calls it new.
- **Crashes.** When Zest stops while the builder works, the next `--continue` or `--resume` recovers the builder's unfinished call as the main conversation's would, the notices calling it a builder call, and the `build` call gets *outcome unknown*.
- **Notes.** The builder keeps its own notes with its `notes` tool, stored beside the session notes as `<session-id>.builder-notes.md`. They are sent to it again after each of its compactions, word for word, as the session notes are to the main conversation, and never mixed with the session notes.

## The report

The builder calls `build_report` once, when it is done, with:

| Input | |
|---|---|
| `tasks` | each task ID of the build once, with `status` (`done`, `not_done` or `blocked`) and `evidence`, what shows the status, such as the check it ran and its result |
| `decisions` | the choices it made that the tasks didn't settle |
| `found` | the problems it found and didn't fix |
| `outside_changes` | the changes it made outside the tasks |

Zest checks the report against the build's tasks. A report that leaves out a task ID, names one the build doesn't have, gives one twice or gives a status without evidence is sent back to the builder once, naming what is wrong; so is a builder that ends without a report, with a message asking for it. The next report is taken as it is: if it still falls short, the build's report is *incomplete*, naming the missing IDs. A builder stopped before it reports, such as by Ctrl+C or a limit, also leaves the report incomplete. After the report the builder ends its turn with one short line. The `build_report` call isn't counted among the builder's tool calls in the footer and the end line.

The main conversation gets the report in one fixed form, every task in the build's order:

```text
The builder's report: incomplete (no status for 2)

[1] done: go build ./... passes
[2] missing: the builder gave this task no status

Decisions:
- kept the old name, since the CLI prints it

Problems found: none

Changes outside the tasks: none
```

When the builder sent no report, the form says so and ends with the builder's last message.

## build_diff

`build_diff` shows the unified diff of every change made to the project's files since this prompt's first change, the builder's work included, from the [undo snapshots](files.md). `path`, relative to the project, limits it to one file or folder. When nothing changed it answers `no changes in this prompt`. It only reads and never asks. A diff over 256 KiB is cut, with a note to give `path`.

## Where you see it

- **The terminal UI** shows `⚒ build` and the task's first line, then the builder's calls as the main conversation's would show, then a line that starts with `⚒` again, with how the builder ended, how long it took and what it cost, such as `⚒ the builder finished after 3 tool calls · 41s · $0.12`, `⚒ the builder stopped: cancelled · 5s · $0.02` when you stop it, or `⚒ the builder stopped at its limit of tool calls (max_tool_calls = 30) · 2m · $0.40` at a run limit. The amount is left out when it cost nothing or Zest knows no cost, as with [Ollama](ollama.md#what-it-costs). Under it the report's outcome, `report complete`, `report incomplete:` with what is missing, or `the builder sent no report`, then one line per task with its status and the first line of its evidence, such as `[1] done: go build ./... passes`, and a line that names the files the build changed in the project or says that it changed none, and one for files it edited outside. The builder's `build_report` call shows as `⚒ build_report`, with `recorded`, or the reason Zest sent it back.
- **`--print`** writes `⚒ build` and the task's first line on stderr, then the builder's lines indented by two spaces, its report call as `» build_report`, then the build's result, such as `completed: the builder finished after 3 tool calls` or `the builder stopped at its limit of tool calls (max_tool_calls = 30)`, the report's outcome, one line per task and the lines about what the build changed, as the terminal UI shows them.
- **`--output jsonl`** writes the builder's `action_requested`, `decision`, `action_result`, `hook_run`, `usage` and `assistant_text` records with `parent_action_id` naming the `build` call, its report as a `build_report` action, and the checked report as `report` on the `build` call's `action_result` ([JSONL output](jsonl.md)).
- **ACP:** the builder's tool calls reach the editor as tool call updates whose `_meta.parentToolCallId` names the `build` call, its report call titled `Report on the build`, and the title of an approval request for one starts `The builder asks:`. The `build` call's result holds the report in the fixed form.
- **Telemetry:** the builder's run is an `invoke_agent zest` span under the `execute_tool build` span that started it, with its own chat and tool spans under it, its `build_report` call included; the `execute_tool build` span carries `zest.build.tasks` and `zest.build.report` ([Telemetry](telemetry.md)).
- **The journal** records the builder's conversation and calls with `agent` `builder` and the `build` call's ID, and the checked report as `report` on the `build` call's `tool_completed` ([The session journal](journal.md)), so `--continue`, `--resume` and `/fork` bring the builder back with its conversation, and `/fork` copies its notes into the new session.
