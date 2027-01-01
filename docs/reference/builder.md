# Builder mode

In builder mode the conversation you talk to plans the work, reads the code and reviews, and one builder makes every change and runs every check. The main conversation's context then holds the plan and the review, not every file the change touched and every line of test output.

Builder mode is off by default. Turn it on with the Builder row in `/settings`, which asks whether the change is for this session only or saved as the default, or with `agent.builder = true` in the [config file](config.md) (`zest config set agent.builder true`). The change takes effect from the next prompt, and the model is told when it does. It works the same with every provider.

## What each side gets

| | Main conversation | Builder |
|---|---|---|
| Tools | `read`, `search`, `explore`, `skill`, `notes`, [`ask_user`](ask-user.md), the provider's web tools, `build`, `build_diff`, `build_message`, and the tools of an extension without `exec`, `files.write`, `http` and `net` doors ([extensions.md](extensions.md)) | `bash`, `edit`, `read`, `search`, `skill`, command tools, extension tools, MCP tools and the MCP toolbox, the background-shell tools, its own `notes` and `build_report` |
| Changes files, runs commands | never | yes, asking as the session's rules say |
| Instruction files and skills | as without builder mode | the same `AGENTS.md` or `CLAUDE.md` files and skills list, in its first message and again after each compaction |
| Notes | the session notes | its own notes, kept apart from the session notes |

With builder mode on, a call the main conversation makes to any other tool is refused by Zest and nothing runs, even under `--autopilot`. With builder mode off, a call to `build`, `build_diff` or `build_message` is refused the same way and Zest works as it does without it. Under `--read-only` all three are refused, since nothing may change. The model's tool list holds every tool in every mode, so turning a mode on or off doesn't change it; a block at the start of a message tells the model which mode is on ([why](../development.md#why-a-conversation-only-grows)).

## Talking while the builder works

In the terminal UI, `build` returns at once with `started`, and the builder works beside the main conversation: you can go on talking with the main model, ask it about the work or have it pass on a correction. Under `--print`, `--output jsonl` and ACP, `build` returns when the builder has ended, as [below](#build).

**The chat** shows two lines for a build: `⊞ build` with the task, and a line that starts with `⊞` when it ends. What the builder does in between is in [its own view](#the-builders-work).

**Above the input** two rows say what it does:

```text
  ⊞ builder: running go test ./... · 4m 12s · $0.31
  Enter opens it · Ctrl+C stops the builder
```

In a narrow window the step is cut first, then the cost goes; the time stays. A window of 12 rows or fewer has both in the line above the input. Once the builder has ended, the row says how: `finished`, `stopped by you`, `stopped at a limit` or `failed`. It goes with your next message.

**Your messages** go to the main model. Each one tells it, beside your text, that the builder is at work, for how long and with what kind of step, never with the name of a file or a command. Only the main model can pass something on, with [`build_message`](#build_message). It can't stop the builder: that is yours, with Ctrl+C.

**The report** comes to the main model by itself, in a turn of its own: at once when it isn't answering, else right after its answer and before your queued messages. After you stopped the builder, at a [limit](config.md#the-limits-of-a-run), or when the main model's last answer was stopped or failed, no turn starts by itself: a line says `the report waits for your next message`, and the report goes along with that.

**One build at a time.** Until the main model has read the report, another `build` is refused. One message of yours starts at most 20 builds, and the limits of `agent` count the work of both together from your message to the end of the last report's turn.

### Keys

| Key | While the builder works |
|---|---|
| Enter with text | Sends it to the main model |
| Enter on the empty input | Opens the builder's work |
| Ctrl+C | The first of these that fits: stops the main model's answer; clears your text; stops the builder; quits Zest at once when the builder is still stopping |
| Ctrl+D | Refused, since it would end the builder's session |

The row above the input always names what Ctrl+C does next. For 0.4 seconds after that changes, Zest ignores it, and each press starts that time again, so a second press meant for the answer can't stop the builder. An answer that takes more than 5 seconds to stop makes the next Ctrl+C quit Zest.

### Questions

The builder's questions open also when the main model isn't answering. Each title says who asks: `The builder asks:` or `The main model asks:`. When both ask, the second waits, and a row under the first says `1 more question waiting`.

- **Enter never allows a call** while the builder's work is on the screen, since you may be pressing it to send a message. `Y` does, and Enter says so. After another key that opens a second step, such as `S`, Enter works as usual.
- **Text in the input keeps the keys,** however old it is: Enter sends it to the main model, and the question stays open. Esc gives the keys to the question.
- **A question with choices** takes Enter only once you moved to a choice or typed an answer.
- **Stopping the main model's answer** leaves the builder's question open.
- **The chat keeps a line** of each answer, such as `you allowed the builder's call: go test ./...`.

### Commands

What only shows something works as always, and so do `/compact` and `/retry` when the main model isn't answering. What would change files, the session or what the builder works with is refused with the reason: `/undo`, `/diff`, `/review`, `/agent` with a task, `/new`, `/sessions`, `/fork`, `/reload`, `/update`, `/exit`, your own `!` commands and the [settings that wait for the end of a run](commands.md#when-a-saved-setting-applies).

### The builder's work

Enter on the empty input opens it: everything the builder said, called and got, up to the last 5000 lines. It follows the end until you scroll up, and again once you are back at the end. Esc closes it, and a question closes it too. After the build it stays there until your next message. `/verbosity` doesn't shorten it, and an [extension that draws results](extensions.md#view) draws none of it.

## build

`build` takes a handoff:

| Input | |
|---|---|
| `task` | what the whole handoff is for: the goal, the files that matter, the rules to follow and the checks to run |
| `tasks` | the numbered tasks, 1 to 32, each with `id` (unique in this build: a letter or digit, then letters, digits, `.`, `_` and `-`, up to 32 characters), `task` and `done_when`, what shows it is done |
| `fresh` | optional: `true` starts a new builder for this build; left out or `false`, the builder keeps its conversation |

All the text together is at most 16000 characters. The builder sees `task`, then each task as `[<id>] <task>` with a `Done when:` line, as its next user message. The builder keeps one conversation for the whole session: a later build builds on what it did before. A build with `fresh` closes that conversation and starts a new builder, whose first message says so; the new builder gets the earlier builder's notes, and the files keep its changes. It ends each build with a report, the `build_report` tool, which runs without asking (see [The report](#the-report)); the report comes back as the result of the `build` call, or in the terminal UI in a later message of Zest's, with a footer such as `[the builder finished after 3 tool calls; build_diff shows what it changed in this prompt]`. When the project's files are the same after the build as before it, a line under the footer says `[this build changed no file in the project; files that /undo doesn't cover, such as those git ignores, aren't checked]`: a fact for the main conversation to weigh, since a build can rightly change nothing. When files changed, the line names them instead, whatever the builder's report claims: `[this build changed 2 files: old.go (deleted), new.go (created); files that /undo doesn't cover, such as those git ignores, aren't checked]`. It names five, deleted ones first and then by name, and how many more, and then every changed test and build file that isn't among the five, up to 100: `[this build changed 9 files: old.go (deleted), a.go, b.go, c.go, d.go and 4 more; tests and build files among them: form_test.go, Makefile; files that /undo doesn't cover, such as those git ignores, aren't checked]`. Which files count as tests or build files is the same as [for `turn_end` hooks](hooks.md#when-the-model-changed-what-a-check-reads); a file without `(created)` or `(deleted)` was there and changed. A name that ends with `/` is a folder whose permissions changed. What you or another program changed in the project during the build is among them. Zest compares two [undo snapshots](commands.md#undo) of its own for these lines, and says nothing when it couldn't take one or compare them. When the builder's edits changed files outside the project, another line names them, each once: `[this build also edited files outside the project: /Users/me/notes/todo.md]`, or the first five and how many more. It covers only what the `edit` tool wrote; Zest can't know which files a command wrote outside the project. When the builder worked on after its report, [a line says so too](#the-report). The terminal UI shows these lines again when you resume the session. Builds run one at a time: two `build` calls in one reply run one after the other, never side by side.

The builder's system prompt is the main conversation's without its paragraph on modes, which only the main conversation has, followed by a note saying it is the builder and how to report. Its model is the session's model unless [`builder.model`](config.md#the-model-of-the-builder) names another one of the same provider.

- **Approvals.** The builder's calls go through the same approval rules as the main conversation's: the allowlist, the deny list, `--isolate` and autopilot, which it reads from the session at each call, so turning autopilot on or off while the builder works applies from its next call. A prompt for one of its calls says `The builder asks:` in front of the question. Under `--print` with no way to ask, a builder call that needs approval doesn't run, and the run exits with code 3, as for the main conversation's calls.
- **Hooks.** Every hook runs for the builder's calls as for the main conversation's: `before_tool` before each of its calls, `after_tool` after each that ran, and `turn_end` when it ends its report after using a tool, which can send it back to work up to 3 times before the build ends. The main conversation's own calls run hooks as usual, `build` included; in the terminal UI its `turn_end` hooks don't run as long as a report is still to come, and otherwise they are left out when they passed for the builder and [no file changed since](hooks.md#when-turn_end-hooks-run).
- **Limits.** The builder's replies, tool calls and cost count against the run's `agent.max_turns`, `agent.max_tool_calls` and `agent.max_run_cost_usd`, together with the main conversation's. When the builder reaches a limit it gives its short summary, then the main conversation gives its own, and the run ends at the limit. In the terminal UI the builder gives its summary and ends, and the main model reads the report and answers with your next message, which has limits of its own.
- **The run's end.** A builder call that couldn't be asked counts in the run's exit code, and the builder's calls that ran without asking count in the `ran without asking` line.
- **Undo.** A prompt's work is one task for [`/undo`](commands.md#in-the-session), the builder's changes included. The builder's next task starts with the same note about the undo that the main conversation gets, so neither relies on changes that are gone; after `--continue` or `--resume` too.
- **A server on this computer.** Zest sends such a server [one request at a time](other-servers.md#what-differs), so your message waits while the builder's answer is being written.
- **Background commands.** While a build is at work or its report is still to come, the [news of a watched shell](background-shells.md) goes to the builder only.
- **Its context.** The builder compacts like the main conversation, and the lines about it say `the builder's conversation`. In the middle of a build it then gets the whole task again, with each correction it has read, word for word. It can look up [the older part](read.md#the-older-part-of-a-conversation) of its own conversation, not of the main one. With `context.compaction = "off"`, a builder whose context fills ends; `build` says so, and the next `build` starts a new builder, whose first message says the earlier one ran out of context and holds the earlier builder's notes. That holds after `--continue`, `--resume` or `/fork` too, until the new builder has started: after that they bring back the new builder's conversation, and nothing calls it new.
- **An answer that breaks off.** When the provider's answer to the builder breaks off in the middle, Zest says so and sends the request once more, unless `provider.<name>.max_retries` is `0`. When that breaks off too, the build ends and names the cause. An [explore](explore.md) helper, a [`/review`](review.md) reviewer and an [agent](agent.md) send theirs once more too, without a line about it.
- **Crashes.** When Zest stops while the builder works, the next `--continue` or `--resume` recovers the builder's unfinished call as the main conversation's would, the notices calling it a builder call, and the `build` call gets *outcome unknown*. In the terminal UI, where `build` had returned, a line says `the builder was at work when Zest stopped: its changes so far are in the files, and it isn't running now`, and the main model hears it with your next message. A report it hadn't read yet goes along with your next message too, and `build_diff` shows the build's changes in both cases. When an error of Zest's own ends the builder (`the builder crashed`), the next `build` starts a new builder, whose first message says so.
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

The builder can work on after its report, such as when a failing `turn_end` hook sends it back. The report still counts, and *complete* still means that every task has a status with evidence, but the first line under the footer, and under the report in the terminal UI and `--print`, then says so: `[the builder made 2 calls after its report that could change something, so the report's evidence may be out of date]`. It counts the calls that ran since the last report, such as commands, edits and MCP tools, whether or not they changed anything. It leaves out reads, searches, notes, an edit that failed and a call that was denied or never ran. A new report starts the count again. A [correction](#build_message) that the builder reads after its report makes the report void, as before, so there is nothing to count.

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

While the builder works, its first line is `[The builder is still at work, so this isn't finished: files may be half-changed.]`.

## build_message

In the terminal UI the main model can correct or add to the builder's task while it works: `text`, up to 4000 characters. It never asks you, since it changes nothing by itself; the builder's own calls still ask as always.

| What the chat shows | When |
|---|---|
| `⊞ to the builder: "…"` | the main model sends the correction |
| `1 correction waiting`, above the input | the builder hasn't read it yet: it does before its next step, after the call or question it is in |
| `the builder read: "…"` | the builder's next request holds it; a long correction is cut to one line here |
| `too late, the builder had finished: "…"`, or `too late: the builder had finished; …` under the call | the builder ended first |

A correction that comes after the builder's report makes that report void: the builder does what is asked and reports again. The report the main model reads says of each correction whether the builder read it. Without a builder at work the call is refused.

## Where you see it

- **The terminal UI** shows `⊞ build` and the task's first line, and [what the builder does in a view of its own](#the-builders-work). When the build ends comes a line that starts with `⊞` again, with how the builder ended, how long it took and what it cost, such as `⊞ the builder finished after 3 tool calls · 41s · $0.12`, `⊞ you stopped the builder · 5s · $0.02`, or `⊞ the builder stopped at its limit of tool calls (max_tool_calls = 30) · 2m · $0.40` at a run limit. The amount is left out when it cost nothing or Zest knows no cost, as with [a server that names no price](other-servers.md#cost). Under it the report's outcome, `report complete`, `report incomplete:` with what is missing, or `the builder sent no report`, then one line per task with its status and the first line of its evidence, such as `[1] done: go build ./... passes`, and a line that names the files the build changed in the project or says that it changed none, and one for files it edited outside.
- **`--print`** writes `⊞ build` and the task's first line on stderr, then the builder's lines indented by two spaces, its report call as `» build_report`, then the build's result, such as `completed: the builder finished after 3 tool calls` or `the builder stopped at its limit of tool calls (max_tool_calls = 30)`, the report's outcome, one line per task and the lines about what the build changed, as the terminal UI shows them.
- **`--output jsonl`** writes the builder's `action_requested`, `decision`, `action_result`, `hook_run`, `usage` and `assistant_text` records with `parent_action_id` naming the `build` call, its report as a `build_report` action, and the checked report as `report` on the `build` call's `action_result` ([JSONL output](jsonl.md)).
- **ACP:** the builder's tool calls reach the editor as tool call updates whose `_meta.parentToolCallId` names the `build` call, its report call titled `Report on the build`, and the title of an approval request for one starts `The builder asks:`. The `build` call's result holds the report in the fixed form.
- **Telemetry:** the builder's run is an `invoke_agent zest` span under the `execute_tool build` span that started it, with its own chat and tool spans under it, its `build_report` call included; the `execute_tool build` span carries `zest.build.tasks` and `zest.build.report` ([Telemetry](telemetry.md)).
- **The journal** records the builder's conversation and calls with `agent` `builder` and the `build` call's ID, and the checked report as `report` on the `build` call's `tool_completed` ([The session journal](journal.md)), so `--continue`, `--resume` and `/fork` bring the builder back with its conversation, and a fork starts with the builder's notes [as they were at that prompt](commands.md#fork).
