# Session journal format

The journal is Zest's private record of a session, used for resume and crash recovery. It is not a public contract: scripts should read `--output jsonl` instead ([jsonl.md](jsonl.md)). It has its own `schema_version`, separate from the JSONL output's. Its encoder and strict decoder are `internal/adapters/journals/jsonl`.

## File

Each session is one JSONL file in Zest's state folder, `sessions/<session-id>.jsonl`, with folder mode 0700 and file mode 0600. Resuming a session sets the mode again, also on a file you made read-only, and refuses the session when it can't, such as when another user owns the file. The header is synced, then the folder, when a session file is created.

Zest holds an exclusive, non-blocking `flock` on `sessions/<session-id>.lock` for the life of the process. A second process that finds the lock held fails at once, naming the session as in use by another Zest process; `zest sessions rm` refuses such a session too. Only a new session waits for its own lock, for up to 2 seconds: another Zest that starts at that moment may hold it while it looks for files that ended sessions left. On a network or FUSE filesystem Zest warns that the lock may not hold:

- on Linux: NFS, SMB, CIFS, AFS, Coda, NCP, 9P, CephFS, Lustre, GPFS and FUSE, which includes sshfs, rclone and virtiofs;
- on macOS: NFS, SMB, AFP, WebDAV and macFUSE.

Zest creates a new session's file at its first record, which is usually the first prompt's `user_message`. A [`/fork`](commands.md#fork) writes the records it copied and its `forked` record then too.

A session is kept once it has a first action: a prompt, a [`/review`](review.md), whose report is kept with it, an [agent](agent.md) you ran, whose answer is, or a [`!` command](commands.md#your-own-shell-commands), whose output is. A session that ends without one leaves nothing behind:

- One opened in the terminal, by `/new` or `/fork`, or by an editor, and closed without a prompt, a review, an agent or a `!` command, or with only `!!` ones, writes no file. Neither does a `--print` prompt refused before it is sent.
- One whose first records came from anything else deletes its file and everything it saved as it ends.

A new session holds its lock from the moment it opens until it ends (`/new`, `/sessions` or exiting), so its first [undo snapshot](commands.md#undo), taken as it opens, belongs to it before the file exists. A session the UI resumes is locked from the moment it is opened, before recovery runs.

A session ID is 1 to 128 letters, digits, `-`, `_` and `.`, starting with a letter or digit and without `..`; Zest makes them as `<UTC date>-<UTC time>-<8 hex digits>`, so they sort by creation time.

The first line is the header:

| Field | Meaning |
|---|---|
| `schema_version` | `8` ([Versions](#versions)) |
| `type` | `header` |
| `session_id`, `created` | ID and creation time (RFC 3339, UTC) |
| `root` | canonical session root |
| `model`, `provider` | as first used; `/model` records a later model as `model_changed` |
| `shell_path`, `shell_version` | the resolved shell |
| `shell_runner` | where the session's commands run: `local` on this machine, or `container` under `--isolate` or `shell.runner = "container"`. A resumed session keeps it ([Reading and recovery](#reading-and-recovery)) |
| `zest_version` | the writing binary's version |
| `system`, `tools` | the exact system prompt and tool specs as first sent; resume reuses them unchanged, and what changed since is in the `tools` and `tools_removed` of a `user_message`. Each tool is `name`, `description`, `input_schema` (the schema's JSON text, as a string), `native` (`shell`, `text_editor`, or absent) and, for a [command tool](command-tools.md), `runs`, its command line with each input as `{name}`, which a resume compares with the config, and, for the MCP toolbox, `servers`, each server's `name` and a hash of its `tools` |
| `web_access` | whether the session started with the provider's [web tools](web.md) in its tool list |
| `forked_from`, `forked_at_seq` | for a session [`/fork`](commands.md#fork) started: the session it came from and the `seq` of that session's `user_message` it was forked at; left out otherwise |

Every later line starts with these fields, then come the fields of its type:

| Field | Meaning |
|---|---|
| `seq` | 1 for the first record, then each one more than the last |
| `id`, `parent_id` | 16 hex digits, and the previous record's `id`, `""` for the first |
| `time` | RFC 3339, UTC |
| `type` | the [record type](#record-types) |
| `run_id` | the run, inside one |

Records of calls the session's own conversation didn't make have more:

- **A helper's or reviewer's call.** The records of a tool call that the [explore](explore.md) helper, a [`/review`](review.md) reviewer or adjudicator or an [agent](agent.md) makes have `parent_call_id`, as in the [trace](trace.md). These are `tool_requested`, `approval_resolved`, `tool_started`, `tool_launched`, `tool_rejected`, `not_run`, `tool_completed` and `recovery`, and the `extension_run` and `extension_io` records of its extensions' runs on that call. For the explore helper it is the `call_id` of the `explore` call it answered, which a follow-up's own call is; for `/review` it is `review-<n>`, the reviewer's or adjudicator's row, and for an agent `agent-1`; an agent's records also have `agent` `agent`. A helper's call writes them between the `explore` call's `tool_requested` and its result. The helper's or reviewer's conversation isn't recorded, and these records never join the session's conversation ([Reading and recovery](#reading-and-recovery)).
- **The [builder](builder.md).** Every record of its conversation and calls has `agent` `builder` and the `parent_call_id` of the `build` call it ran for.

## Record types

| `type` | Written | Synced before Zest goes on | Holds |
|---|---|---|---|
| `config_snapshot` | when a session is created | no | `config`: a list of `{name, value}` ([Config snapshot](#config-snapshot)) |
| `user_message` | when a run starts; in a run, when the `AGENTS.md` and skills blocks are sent again after a compaction ([Compaction](config.md#compaction)), or when a new day or a switch of mode or web access has to be told | no | the message sent ([User messages](#user-messages)) |
| `assistant_message` | after a complete response, kept or discarded | no | the reply ([Replies](#replies)) |
| `tool_requested` | after `Prepare`, before the decision | no | `call_id`, `tool` and `action`, whose fields depend on its `kind` ([Action kinds](#action-kinds)) |
| `tool_rejected` | when the tool is unknown, `Prepare` rejects the input, or an edit inside the project fails its checks before approval | no | `call_id`, `result` |
| `approval_resolved` | after the decision | no | `call_id`, `allowed`, `source`, `detail` and `reason` ([Decisions](#decisions)) |
| `hook_run` | after each [hook](hooks.md) run: a `before_tool` hook's between the call's `tool_requested` and its `approval_resolved`, an `after_tool` hook's before the call's `tool_completed`, whose result holds the hook's result when it failed, a `turn_end` hook's after the `assistant_message` that ended the turn | no | `call_id` for a `before_tool` or `after_tool` hook, `hook` and `text` ([Hook runs](#hook-runs)) |
| `extension_run` | after each run of an [extension](extensions.md) on a call: a check's before the call's `approval_resolved`, a filter's or a tool's before the call's `tool_completed` and before its `after_tool` `hook_run` records | no | `call_id` and `extension` ([Extension runs](#extension-runs)). A resumed session never runs an extension again for a recorded call |
| `extension_io` | before the run's `extension_run`: each time an extension's run uses its `exec`, `http`, `model` or `user` door, ends a `net` handle, or is refused a door; once per run that used a `files` door; and once per run whose `state` folder was full | no | `call_id` and `door` ([Door uses](#door-uses)) |
| `hook_started` | before each [hook](hooks.md) runs, for a `parallel` group each before any of them starts | **yes** | `call_id` for a `before_tool` or `after_tool` hook; `started`: `event` and `command`. A resumed session whose last `hook_started` has no `hook_run` or run end after it says, on stderr or in the session, that the hook was running when Zest stopped and may still be running; nothing else changes |
| `output_limit_continue` | after a discarded `assistant_message` whose stop was `output_limit`, when Zest asks the model to continue (at most twice per run) | no | `text`, the user message Zest sent, saying the reply was cut off and discarded and asking the model to continue in smaller steps; resume puts it back in the conversation, and a resumed session's transcript in the terminal UI shows the notice the session showed, with its try count, not the message |
| `limit_summary` | when a run stopped at its turn, tool-call or cost limit, before the one request that asks the model for a summary with no tool allowed; the reply follows as an `assistant_message`, kept when it is a finished answer without tool calls, otherwise discarded (a reply asking for a tool anyway with `unexpected_stop`) | no | `text`, the user message Zest sent, saying the run reached a limit and asking for a short summary of what is done, what isn't and what to do next; resume puts it back in the conversation, and a resumed session's transcript in the terminal UI shows the notice the session showed, naming the limit from the run's end record, not the message; with no such limit, as when the run was stopped while asking, it shows nothing there |
| `usage` | when Zest counts tokens that no other record holds: each reply of the [explore](explore.md) helper and of [`/review`](review.md)'s reviewer and adjudicators and of an [agent](agent.md), whose conversations aren't journaled, and the usage a failed request reported, such as an estimate for a broken stream | no | `usage`, as on `assistant_message`; resume adds it to the session's cost, as it adds every `assistant_message`'s and `compaction`'s |
| `review` | when a [`/review`](review.md) ends, after its `usage` records; a review writes no run end record | no | `outcome` (`finished`, `stopped` by you, `limit` at the spending limit, or `failed`), `text`, the report shown, `""` unless it finished, `path`, the saved file, left out when nothing was saved, and `focus`, the text after `/review`, left out when there was none. A resumed session sends a finished review's report in front of the next prompt when no `user_message` with a `note` follows it |
| `agent` | when an [`/agent`](agent.md) run ends, after its `usage` records; it writes no run end record | no | `outcome`, as on `review`, `text`, the answer shown, `""` unless it finished, `name`, the agent's, and `task`. The undo snapshots of its commands stand around its calls as around a prompt's. A resumed session sends every finished answer in front of the next prompt when no `user_message` with a `note` follows it |
| `user_command` | when a command you ran yourself with [`!`](commands.md#your-own-shell-commands) ends; one you ran with `!!` writes nothing | no | `command`, what you typed after the `!`, and `result`, as on `tool_completed`; API keys are hidden in both. A resumed session sends the command and its output in front of the next prompt when no `user_message` with a `note` follows it, up to `shell.max_output_bytes` in all, the newest first |
| `tool_started` | after approval, before the process starts, the file is written or the MCP request is sent | **yes**, except for a command or an edit, whose `tool_launched` or `edit_writing` is synced before it runs or writes, taking this record to the disk with it | `call_id` |
| `tool_launched` | after the launch gate starts, before Zest writes `go` | **yes** | `call_id`, `pgid` (the process group, above 1), `start_time` (the leader's start time, RFC 3339 with the precision the OS gives) |
| `edit_writing` | for an edit, after its last check and immediately before the file is written | **yes** | `call_id`, `before_sha256` (the SHA-256 of the file as read, `""` for a new file) and `after_sha256` (of the content about to be written) |
| `tool_completed` | after the action ends | no: when a power loss takes it, resume recovers the call from the records before it, so nothing runs twice | `call_id`, `result`; for a command, the capped and sanitized output the model gets; for a read of an image, also `images`, a list of `{name, media_type, data}` as in `user_message`, with only those three fields, holding the image sent with the result; for a `build` call, also `report`, the builder's report as Zest checked it, with the fields of the [JSONL](jsonl.md) `action_result`'s `report`. When a `read`, `search` or `edit` entered folders below the session root for the first time, the result also has `instructions`: `folders`, the folders entered, relative to the session root with `/` between names, and, when any of them had instruction files, `files`, a list of `{path, bytes}`, and `text`, the block the model got after the result's `content`. Resume sends `text` with the result again, sends it again after a compaction, and doesn't send any of those folders' files a second time. When isolation stops after an isolated command ran (a `.git` appeared, [isolation.md](isolation.md)), the result is the command's output followed by the error, with `is_error` true, and the run ends. |
| `forked` | after the records a [`/fork`](commands.md#fork) copied from the session it came from, which come first in the same order, with new `seq` and `id` and each with its own `time` | **yes** | `text`, when files were undone: the note for the model, sent in front of the next prompt; it holds, in this order, the undo notes the session forked from hadn't sent yet at that prompt (its own fork note included), the notes of each `/undo` after that prompt that took back a task before it, and what `/fork <n> undo` took back. Resume counts the cost, context fill and undoable tasks from this record on |
| `snapshot_before` | in a session that takes [undo](commands.md#undo) snapshots, once per task (a run that started from a prompt or `/retry`), before its first command or edit starts or its first hook runs, or when the task ends if its only such call was denied | no: a synced record after it, such as `tool_launched`, `edit_writing` or `hook_started`, takes it to the disk before anything changes a file | `run_id`, the task's run; `text`, the prompt it ran for; `snapshot`, the ID of the snapshot taken before the task, left out when none could be taken; `repository`, a SHA-256 of the project repository's `HEAD` commit and index entries then, or `unknown` when git couldn't tell, left out outside a repository; `nothing_ran`, `true` when the task's only such call was denied, left out otherwise: with no `snapshot` either, `/undo` passes over the task; `continues`, the `run_id` of an earlier task, when this one is part of it: the turn that reads a [build's report](builder.md#talking-while-the-builder-works) belongs to the message that started the build |
| `snapshot_after` | after `snapshot_before`, when the task ends, just before its `run_*` record, holding the snapshot taken after the task's last group of tool calls, or one taken then when a hook or a stop partway may have changed files since; on resume, for a task Zest stopped in | no | `run_id`; `snapshot`, the ID of the task's last snapshot, left out when none could be taken; then `text`, why the task's snapshot failed, which `/undo` shows when it refuses the task |
| `background_ended` | when a background command a task started ends, in a session that takes undo snapshots | **yes** | `run_id`, the task's run; `call_id`, the call that started it; `snapshot`, the ID of the [undo](commands.md#undo) snapshot taken then, which ends the task when the task already ended, left out when none could be taken |
| `undo` | after [`/undo`](commands.md#undo) changed files | **yes** | `began`, when the undo began, while `time` is when it ended; `undone_id`, the `run_id` of the task undone; `restored`, `removed`, `brought_back`, the paths put back, removed and brought back, relative to the session root, a folder whose mode went back ending in `/`; `left`, the changed paths left alone; `failed`, paths that didn't go back, and `unchecked`, paths Zest changed but couldn't check because the check after the undo failed, each when there are any (either keeps the task the one `/undo` offers, also on resume); `not_covered`, the files the task's edits changed that undo doesn't cover, when there are any; and `text`, the note Zest sends the model in front of the next prompt, which a resumed session sends when no `user_message` with a `note` follows it. The path lists hold each name as it is on the disk, also a name that holds an API key, since undoing again needs it; `text` has the key hidden |
| `not_run` | for a call that never started | no | `call_id`, `result` with `not_run_reason` (`limit`, `cancelled`, `denied`, `no-approval-channel`, `interrupted`) |
| `model_changed` | when `/model`, `/reload` with a changed `model.id`, or `--model` when resuming, switches the session's model: at once when the conversation has messages, or else, and always after `/reload`, just before the next prompt's `user_message`, so a UI session still gets no file before its first prompt | no | `model`, the model ID used from then on; the last one in the file is the model a resumed session continues with, and the header's `model` until there is one |
| `build_ended` | in the terminal UI, when a [build](builder.md#talking-while-the-builder-works) that returned at once has ended, before its report goes to the main model | **yes** | `call_id`, the `build` call; `text`, the message that will bring the report; `result`, with `report` as on `tool_completed`; `corrections`, each `{text, read}`, where `read` is `false` for one that came too late |
| `builder_started` | when a build starts a new [builder](builder.md), before the builder's first `user_message` | no | `system` and `tools`, the builder's exact system prompt and tool specs as first sent, as in the header; a resumed builder reuses them |
| `effort` | after a `user_message` that is the first sent with another effort level than the messages before it: a conversation starts at `default`, so a session whose effort never changed from the model's own has none | no | `effort`: `default` or the level |
| `thinking_dropped` | when the API refused earlier thinking as [bound to a different conversation](../development.md#why-a-conversation-only-grows), before the request goes out again | no | nothing: from this line until the next compaction, requests ask the API to drop such thinking |
| `builder_changed` | when [builder mode](builder.md) is switched between runs: just before the next prompt's `user_message` | no | `builder`, whether builder mode is on from this line on |
| `read_only_changed` | when [read-only mode](commands.md#read-only-mode) is switched between runs (`/read-only`, `/settings`, `/reload` with a changed `agent.read_only`, or `--read-only` resuming a session left out of it): at once when the conversation has messages, or else, and always after `/reload`, just before the next prompt's `user_message` | no | `read_only`, whether the session is read-only from this line on; the last one in the file, or `config_snapshot`'s `read_only` when there is none, is the mode a resumed session starts in |
| `policy_changed` | when the approval policy changes after the session starts | no | `trigger` and the policy from this line on ([Policy changes](#policy-changes)) |
| `request_failed` | when a request to the model failed or couldn't be sent, but not when you stopped it: one record for the failure that ended the request, after the attempts Zest repeats by itself, such as after a server error. Only a [`--trace`](trace.md) file has each of those attempts. When Zest itself sends a request again, such as after its answer broke off, each one that failed has its record. Also for one of the builder, a compaction, the [explore](explore.md) helper, [`/review`](review.md), an [agent](agent.md) or an extension | no | `error_kind`, such as `billing`; `request_id`, the provider's ID for the answer, left out when there was none, as always with Google Gemini; `status`, the HTTP status, left out when no answer came or when it broke off in its stream; `message`, the provider's or Zest's words for the failure. The ID is what the provider's support asks for, and the message on the screen doesn't always say it. Resume ignores it |
| `run_completed`, `run_failed`, `run_cancelled` | at a run's terminal event | no | `reason` (the JSONL `run_end` reasons), `limit`, `exit_code`, `message`. A run that finished or stopped at a limit is `run_completed`, a cancelled one `run_cancelled`, every other `run_failed` |
| `compaction` | after an automatic compaction with Anthropic that came back without a summary, and after an on-demand compaction, successful or not, also when its request failed with an error (then `stop` is `compaction_failed` with the error in `detail`, and `usage` holds what the API reported before it failed): `/compact`, or the one Zest sends by itself, when the conversation fills up or the API refused it as too long (see [Compaction](config.md#compaction)) | no | the same fields as `assistant_message`: `blocks` (the provider's compaction block, opaque, when it succeeded), `stop` (`kind` `compacted`, or `compaction_failed` with the summarizer's `raw` stop reason and `detail`), `usage`, `disposition`: `kept`, or `discarded` with `reason` `compaction_failed`, and `left_out`, how many of the newest messages the summary doesn't cover, left out when it covers them all, and `still_sent`, `true` when those messages stand behind the summary in the rebuilt conversation, as after every compaction Zest starts by itself; without it the model no longer sees them |
| `recovery` | for each recovered call on resume | **yes** | `call_id`, `state` (the last lifecycle record found: `none`, `tool_requested`, `approval_resolved`, `tool_started`, `tool_launched`, `edit_writing`), `pending`, and for a launched command `pgid`, `start_time` and `identity` (`gone`, `same`, or `unconfirmed` when the group exists but its leader is gone or started at another time). A final record (`pending: false`) has the `result` the model gets; one the user decided also has `decided_by: user` and `choice` (`wait`, `terminate`, `carry_on`). An *outcome unknown* record for a call whose task has an [undo](commands.md#undo) snapshot also has `snapshot`, taken on resume, which the task's `snapshot_after` holds too, and `changed`, the paths changed since the task's before snapshot, a folder whose mode changed ending in `/`. A pending record (`pending: true`, no `result`) says the command may still be running and nobody decided |

A record that isn't synced reaches the disk with the next synced record or when the session's journal is closed, at the end of a `--print` run, an editor's session or the terminal UI's session. So a power loss can take a run's last answer and its end record with it; resuming then asks the model again, and no command runs twice. A failed close is an error: `--print` ends with exit code 1 and says so, and an editor gets the error.

### Config snapshot

`config` holds a fixed set of the effective settings, and no key and no key variable's name:

- `model`, `provider`, `max_output_tokens`, `shell`, `shell_timeout`, `max_output_bytes`, `compaction` and `compact_at_tokens`;
- `base_url`, with any user information and query replaced by `redacted`;
- `max_turns` and `max_tool_calls`; a limit of 0, which is off, is `off`;
- `max_run_cost_usd`, the exact amount, such as `$2.50` or `$0.000001`, or `off`;
- `retention_days`, or `unset`;
- `effort`, left out when none is set;
- `read_only`, `true` or `false`: whether the session started in [read-only mode](commands.md#read-only-mode);
- `autopilot`, `true` or `false`: whether the session started with autopilot on.

### User messages

Every field but `text` is left out when it has nothing to say.

| Field | Holds |
|---|---|
| `text` | The message as sent. In a new session's first message, and in the first after a compaction, the `AGENTS.md` block and the [skills](skills.md) block stand before the prompt. A message sent right after tool results holds the blocks alone |
| `typed` | The prompt as typed, when `text` alone doesn't show it (below) |
| `all_by_user` | `true` when the user typed all of the prompt: all of `typed`, or of `text` when there is no `typed` |
| `by_user` | The parts of `text` that the user typed, in order, when that isn't all of the prompt. What else `text` holds came along: what `note` holds, an editor's attachments, or input piped to `zest --print`. Left out when the user typed none of it, or all of it. [The older part of a conversation](read.md#who-wrote-a-line) marks lines by these two |
| `note` | What Zest itself sent in front of the prompt: an undo or fork note, the new date, a switch of read-only mode, builder mode or web access, a change of the tools, a `/review` report, an agent's answer, or, before the first task of a builder that replaces another, that it is a new one. `/export` shows it as a message from Zest |
| `from_zest` | `true` on a message nobody typed any of: the blocks sent again after a compaction, a new date or a switch told without a prompt, the news of a background command, the reminder to update the notes, or the request to a builder that ended without its report. The prompt history, the session list, transcripts and `/export` don't show it as a prompt, and [`/review`](review.md) doesn't give it to its reviewer as one |
| `shell_ended` | `true` when the message tells the model that a watched [background shell](background-shells.md) ended, so its turn counts as work for the [`turn_end` hooks](hooks.md#when-turn_end-hooks-run) after a resume too |
| `delivers` | The `call_id` of the `build` whose report this message brings. A `build` call with `started` in its result and no such message yet is told to the model with the next prompt of a resumed session |
| `date` | The day this message tells the model it is, such as `2026-12-22`, once that is no longer the day the session started or was last told |
| `mode` | The mode this message tells the model it is in from here on: `normal`, `read_only` or `builder` |
| `web_access` | `true` or `false`: this message turns the [web tools](web.md) on or off |
| `tools` | The tools that are new or changed from this message on, each whole, as in the header |
| `tools_removed` | The names of the tools that are gone from this message on |
| `instructions_hash`, `skills_hash` | A hash of the top-level instruction files, or of the skills list, that this message holds, or `none` when the message says that they are gone. A resume compares it with what is there now |
| `images` | The prompt's [images](images.md), in the order sent (below) |

A resumed session sends `text`. The prompt history, the session list, a resumed session's transcript and `/export` show `typed`, which is there for:

- a [skill command](skills.md#starting-a-skill-yourself): the line as typed, while `text` holds the skill's instructions sent in its place;
- a prompt sent with a [`/review`](review.md) report or an [agent](agent.md)'s answer in front of it, while `text` holds the `<review-report>` or `<agent-answer>` block and the prompt;
- a prompt that itself holds a line of the blocks Zest puts in front of prompts, such as a pasted `<read-only-mode>` block or a `</project-instructions>` line.

Each entry of `images` has:

| Field | Holds |
|---|---|
| `name` | The image's name |
| `media_type` | `image/png`, `image/jpeg`, `image/gif` or `image/webp` |
| `data` | The bytes as sent, after any scaling, in base64 |
| `number` | The number of its label in the prompt, such as 2 for `[image 2: shot.png, 84.2 KiB]`; left out when the prompt has no label for it |
| `path` | The path the prompt named it by, as written there; left out when it was attached another way |
| `source_sha256` | The SHA-256 of the file it was read from, before any scaling; left out for an image that came from no file |

A resumed session sends these bytes, not the file's, so it sends the same image after the file changed or was deleted, and an image from the clipboard too. `number`, `path` and `source_sha256` only tell Up and `/fork` which label or path each image belongs to.

### Replies

An `assistant_message` holds:

- `blocks`, the reply's content. An automatic compaction block is an opaque block of its response, like a thinking block, also one whose summary is missing, in a reply the API went on with after an automatic compaction that failed, which the API ignores.
- `stop`: `kind` (`finished`, `tool_use`, `output_limit`, `context_limit`, `refused`, `paused`, `compacted` for a reply that stopped at its automatic compaction, or `unexpected`), plus the provider's `raw` value and `detail`.
- `usage` ([Usage and results](#usage-and-results)).
- `web`, when the provider ran [web searches or page reads](web.md) for the reply: a list of `{id, kind, query or url, error, cost_micro_usd}`. `id` is the provider's ID for the call, `kind` is `search` or `fetch`, `query` or `url` is absent when the provider doesn't give it, and `error` is the provider's error code when it failed.
- `disposition`: `kept`, or `discarded` with `reason` (`output_limit`, `refused`, `context_limit`, `unexpected_stop`, `repeated_call_id`).

A reply that paused its turn (`stop` `kind` `paused`, Anthropic's `pause_turn`) is kept, and the next request continues it. A response that broke before it was complete is never recorded: there is nothing to replay.

### Action kinds

What the `action` of a `tool_requested` record holds for each `kind`. A field the model didn't give is left out.

| `kind` | Fields |
|---|---|
| `command` | `command`, and `background: true` for a [background shell](background-shells.md) |
| `shell` | A call on a background shell: `operation` (`output`, `stop`, `watch` or `unwatch`), `id`, and `wait_seconds` when `shell_output` waits |
| `edit` | `path` (absolute, cleaned), `location` (`inside`, `outside`, `protected`), `old_text` and `new_text` as the model sent them, and `create: true` when `old_text` is empty, except for an existing empty file inside the project, which the edit fills |
| `read` | `path` (absolute, cleaned, as the model asked for it), `location`, `offset` and `limit` ([The read tool](read.md)) |
| `search` | `path` (absolute, cleaned: the folder or file to search, the session root when the model gave none), `location`, `pattern` and `name` ([The search tool](search.md)) |
| `skill` | `skill`, the skill's name, and `file` when the call reads a file of the skill |
| `notes` | Nothing more; the call's input in its `assistant_message` holds the notes |
| `explore` | `helper`, the helper's ID such as `explore-2`, `operation` (`follow_up` for a further question to an open helper, `close` for closing one, absent for a new helper) and `question`, absent for `close` ([The explore tool](explore.md)). The helper's own calls are recorded with `parent_call_id`, outside the conversation |
| `question` | `question` and `choices`, each with `text` and, when it has one, `detail` ([The ask_user tool](ask-user.md)) |
| `mcp` | `server`, `name` (the tool's name on its server) and `arguments` (the exact JSON text the model sent). For a call made through the toolbox, `tool` is the MCP tool's `<server>__<tool>` ([MCP servers](mcp.md)) |
| `toolbox` | A toolbox lookup: `operation` (`list`, `search` or `open`), `pattern` (the search's query), `server`, `name` (the tool opened), and `offset` (the page) when past the first |
| `extension` | `server` (the extension's name), `name` (its [tool](extensions.md#tool)) and `arguments` (the exact JSON text the model sent) |
| `build` | `question` (the task), `tasks` (each with `id`, `task` and `done_when`) and `fresh` when true ([Builder mode](builder.md)) |
| `build_diff` | `path` |
| `build_message` | `question` (the correction) |
| `build_report` | Nothing more; the call's input in its `assistant_message` holds the report |

For `read` and `search`, `location` is `inside`, `outside`, or `protected` for a secret-looking name inside the project; the real path after links decides.

### Decisions

`source` says who or what decided:

| `source` | Decided |
|---|---|
| `user` | You, at a prompt |
| `allowlist` | An allowlist entry |
| `session-grant` | A command allowed for the session at an earlier prompt, with the entry in `detail` |
| `autopilot` | Autopilot |
| `no-approval-channel` | Refused: nobody could be asked |
| `cancelled` | Stopped before a decision |
| `isolated` | A command under `--isolate` |
| `read-only` | A skill load, a toolbox lookup, an explore call, or the builder's diff and report |
| `inside-project` | A read or search inside the project |
| `saved-output` | A read of this session's [saved full output](read.md#saved-full-output), or a read or search of [the older part of the conversation](read.md#the-older-part-of-a-conversation) |
| `zest-folders` | Refused: a read or search in Zest's own config and state folders that isn't of this conversation |
| `own-shell` | `shell_output`, `shell_stop` and `shell_watch` |
| `own-notes` | The `notes` tool |
| `question` | A question the model asks you, which allows nothing |
| `builder` | A `build` call, which hands the task to the [builder](builder.md), or a `build_message`, which corrects it |
| `hook` | A call a [`before_tool` hook](hooks.md) blocked, with the hook and how it ended in `detail` |
| `extension` | A call an extension's [check](extensions.md#command_check-and-edit_check) blocked or that a failed check blocked, with the extension and its reason in `detail` |
| `extension-tool` | A call of the tool of an extension that holds no door that asks and no `files` grant that reaches outside the project |
| `extension-exec` | A program an extension runs that didn't need to ask; on the `decision` of an [`extension_io`](#door-uses) record |
| `review` | A call of a [`/review`](review.md#commands-run-without-asking) reviewer or adjudicator, which never asks: allowed, or refused with the reason in `detail` |
| `deny-rule` | A command [`permissions.deny`](config.md#the-deny-list) refused, with the matching entry, `more than 4 nested shell strings` or `a command too long or too nested to check` in `detail` |

For a call allowed or denied together with others of the same reply, `detail` is `allow these N` or `deny these N`; each such call still has its own record, written at its turn. `reason` is there for a call that asked (`user`, `no-approval-channel` and `cancelled`): the line its prompt showed saying why Zest asked, such as `asks: not on your allowlist`, or `cancelled while Zest was judging it` for a command stopped before that. When a [hook asked](hooks.md#a-hook-that-asks), it holds the hook and its reason, after Zest's own reason when Zest would have asked too.

### Hook runs

`hook` holds:

- `event`: `turn_end`, `before_tool` or `after_tool`;
- `command`: the argument list; `sh`, `-c` and the line for a command given as one string;
- `status`: `passed`, `failed`, `timed_out`, `not_started`, `killed`, `cancelled`, or `asked` for a `before_tool` hook that [asked the user](hooks.md#a-hook-that-asks), whose answer is in the call's `approval_resolved`;
- `exit_code`, when it has one, and `truncated`;
- `output`: the capped and sanitized result the model gets, only for a hook that didn't pass, so whatever a passing hook prints isn't kept.

`text` is there when a failed `turn_end` hook sent the model back to work: the user message sent, on the last failed hook's record when several hooks of a `parallel` group failed. Resume puts it back in the conversation. A resumed session's transcript in the terminal UI shows the hook's run there, as the session did, not the message.

### Extension runs

`extension` holds:

- `entry`, the extension's name, and `sha256`, its pin;
- `kind`: `output_filter`, `command_check`, `edit_check` or `tool`;
- `status`: `passed`, `warned`, `blocked`, `kept`, `replaced` or `failed`;
- `reason`, with `failed` only: `exit_code`, `trap`, `timed_out`, `out_of_memory`, `output_too_large`, `bad_output`, `too_long`, `error`, `not_started`, `cancelled` or `original_not_saved`;
- `detail` and `message`, when there are any;
- `duration_ms`, and `in_bytes` and `out_bytes` when known and not 0;
- `original`, for a filter: the file that holds the unfiltered result.

### Door uses

`door` holds `entry` (the extension's name), `kind` (the run's kind), `door`, `duration_ms`, and the fields of its door:

| `door` | Fields |
|---|---|
| `exec` | `argv`, `cwd`, `stdin` (what the extension gave the command as input, left out when there was none), `exit_code` when it ran to its end, and `decision` (the approval's source) |
| `http` | `method`, `url` (without its query string, user name or password), `status`, `sent_bytes`, `received_bytes` and `remote` |
| `files.read`, `files.write` | `path` for a refused change or open; for a run's use, `files` with the paths it `read`, `created`, `changed`, `renamed` (`<from> → <to>`) and `deleted` (at most 1,000 in all) and `more` |
| `net.connect`, `net.listen` | `op`, `protocol`, `host`, `port`, `local`, `remote`, `tls_version`, `server_name`, `sent_bytes`, `received_bytes`, `datagrams_sent`, `datagrams_received`, `connections` and `ended` |
| `state` | Only the error, `nospc` with `storage full (256 MiB)` |
| `model` | `input_tokens`, `output_tokens`, `cost_micro_usd`, and `cost_unknown` when Zest doesn't know the cost |
| `user` | `op` (`show` or `ask`), `text` (the text shown or the question) and, for an answered question, `answer` |

A refused or failed use has `error` and `message`. `error` is `bad_request`, `too_large`, `timed_out`, `cancelled`, `denied`, `read_only`, `limit`, `failed`, `no_user` or, for `state`, `nospc`.

A granted `env` value of 8 bytes or more shows as `[env:<NAME>]`, and strings the extension chose are cut to 1 KiB. A record stays within 8 KiB: an `argv` that would pass it ends in `… (<n> more arguments)`, and paths that would pass it are counted in `more`.

### Policy changes

| `trigger` | When |
|---|---|
| `resume` | The session is resumed with an allowlist, allowed MCP or extension tools, autopilot or kinds it asks about that differ from its last `policy_changed` record, or it has none yet. Written after recovery, before anything is sent; a [`/fork`](commands.md#fork) writes none as it starts |
| `reload` | `/reload` changes the allowlist, the allowed MCP or extension tools, autopilot or the kinds it asks about |
| `always_allow` | *Always allow* adds an entry to the allowlist, adds an MCP tool to `permissions.allow_mcp_tools` or an extension tool to `permissions.allow_extension_tools`, or saves a changed tool's new fingerprint or SHA-256 there. Written inside the run, before that call's `approval_resolved` |
| `stop_asking` | [*Don't ask about this again*](commands.md#dont-ask-about-this-again) turns off a kind of question; `autopilot_asks` no longer has it. Written inside the run, before that call's `approval_resolved` |
| `autopilot` | Autopilot is switched in the session: Shift+Tab, `/autopilot`, `/settings` or an editor's `mode`. How the session started is in `config_snapshot` instead |

A record due before the session's first record (a `/reload` before the first prompt) is written with that first record, so it leaves no session file of its own. Its other fields give the policy in force from this line until the next `policy_changed`:

- `allow`: the whole allowlist, each entry `{"words": [...]}` with `"prefix": true` for a prefix entry.
- `allow_mcp_tools`: the names of the MCP tools allowed without asking while their servers offer them unchanged, left out when there are none. The journal doesn't keep their fingerprints.
- `allow_extension_tools`: the names of the extension tools allowed without asking while their extension's module keeps its SHA-256, left out when there are none. The journal doesn't keep the SHA-256.
- `autopilot_asks`: the [kinds of question](config.md#what-autopilot-asks-about) autopilot asks, always there, `[]` when it asks none.
- `autopilot`: whether autopilot is on, in a session root that holds the home folder only without the kind `delete-outside`.
- With `always_allow` only, one of `added` (the allowlist entry added), `added_mcp_tool` or `added_extension_tool` (the tool added, or whose new fingerprint or SHA-256 was saved).

Zest writes these records for the reader only: resume never reads them.

### Usage and results

A `usage` holds these, each left out when it is 0:

- `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_5m_tokens` and `cache_write_1h_tokens`, each including any automatic compaction's own tokens;
- `cost_micro_usd`, and `price_assumed`, `cost_unknown` and `estimated` when they are true;
- `compactions`, how many automatic compactions the reply made;
- `context_tokens`, when the API lists the model calls a reply took (its usage iterations), as after a compaction or with web searches: the context's size after the last of them, which `/context`, the row below the input and an editor show;
- after a compaction, the compaction step's own numbers as the API reported them, before Zest adds them to the totals, each at its own price: `compaction_input_tokens`, `compaction_output_tokens`, `compaction_cache_read_tokens` and `compaction_cache_write_tokens`. When the reply repeats the compaction's cache write in its own, the totals count it once.

A `result` is `status` (`completed`, `rejected`, `failed`, `timed_out`, `cancelled`, `not_run`, `outcome_unknown`), `not_run_reason`, `exit_code` when there is one, `truncated`, `content` (the exact text the model gets) and `is_error`.

A block is `kind` (`text`, `tool_call`, `tool_result`, `opaque`), its typed fields (`text`; or `call_id`, `name` and `input`, the input's exact text, for a `tool_call`; or `call_id`, `result_content`, the result's text, and `is_error`, present only when `true`, for a `tool_result`), and `provider` with `raw`, the exact JSON text the provider sent, as a string, and `model`, the model that was asked, from the providers whose reasoning only that model can use. An `input` or `raw` that isn't valid UTF-8 is kept byte for byte as `input_base64` or `raw_base64` instead. A block without `raw` is rebuilt by the provider adapter from its typed fields.

## Reading and recovery

Resuming or continuing a session with a different runner (`--isolate`, `--isolate=false` or `shell.runner`) is refused with exit code 2 before anything is recovered, sent or run, and the file is left as it was. A `--model` other than the session's current model (the last `model_changed` record's, or the header's) isn't refused: after recovery and the resume's `policy_changed` record, Zest switches the session to it as `/model` would and writes a `model_changed` record.

Zest opens a session only under its lock, and reads its journal strictly: unknown fields, repeated keys, invalid UTF-8, an unknown record type or a record without its required fields make a line corrupt.

- An incomplete last line (no line feed after it) is left out, reported on stderr, and cut from the file just before Zest appends the session's next record, so a resume refused for any reason leaves it in place. It is a record whose write a crash or a failed write (such as on a full disk) cut off, and a synced record is complete before Zest goes on, so no command ran on its strength.
- A corrupt line anywhere else, a `seq` that isn't the previous one plus 1, or a `parent_id` that doesn't name the previous record is refused with the line number. Zest changes nothing and exits 1.
- A header with a newer `schema_version` is refused the same way, as written by a newer version of Zest, never as damaged, and the message names `zest update`.
- A session in an older `schema_version` is refused too, as written by an older version of Zest, naming both versions, and the file is left as it was: Zest adds records to a session only in that session's version ([Versions](#versions)).

Then the conversation is rebuilt from:

- user messages, with their images before the text, and the user messages of `output_limit_continue` and `limit_summary` records and of `hook_run` records with `text`;
- kept assistant messages, and kept `compaction` records, as an assistant message holding the block;
- after each assistant turn with tool calls, one user message holding each call's result in call order, taken from `tool_rejected`, `not_run`, `tool_completed` or a final `recovery` record.

Discarded assistant messages, failed compactions and records with a `parent_call_id` are left out of the main conversation.

Records with a `parent_call_id` have rules of their own, and a journal that breaks one is refused as damaged:

- A nested call starts with its `tool_requested`, or has only a `tool_rejected` or `not_run` record when Zest rejected it or never ran it. Any other first record, or one after its result, is damage.
- A `call_id` the helper or reviewer uses again after its result is a new call.
- A record whose `parent_call_id` names a call of the session must come after that call's `tool_requested` and before its result.

The rebuilt history is the whole record, with a summary placed before the messages it left out when `still_sent` says that they are still sent. The provider adapter builds each request's view from it by the provider's rules, with the same function a session that never stopped uses, so a resumed session sends exactly what an uninterrupted one would. For Anthropic, a view starts at the newest compaction block, on-demand or automatic, and leaves out the messages before it, which the API would drop anyway.

The last `run_completed`, `run_failed` or `run_cancelled` record, when no user message or kept compaction follows it, tells a resumed interactive session whether `/retry` has a request to resend (its `reason` is `output_limit`, `refused`, `response_interrupted` or `unexpected_stop`; a run that failed because the API stayed unavailable can be resent with `/retry` in the session it failed in, but not after a resume, since the record's `reason` is `error`). Calls of the last assistant turn without a result are recovered:

- no `tool_requested`, or `tool_requested` or `approval_resolved` without `tool_started`, or a command with `tool_started` and no `tool_launched`: *not run (interrupted)*;
- an edit with `tool_started` and no `edit_writing`: *not run (interrupted)*, since nothing is written before `edit_writing` is synced;
- an edit with `edit_writing`: Zest hashes the file at `path`, and never writes the edit again.
  - It holds the `after_sha256` text: *completed*, saying the edit was written.
  - It holds the `before_sha256` text, or it is missing and `before_sha256` is `""`: *not run (interrupted)*, the file is unchanged.
  - Anything else, or a file Zest can't read: *outcome unknown*, saying something else changed the file.

  Before it hashes the file, Zest removes the temporary file that edit leaves beside it, `.<name>.zest-<tag>.tmp`, where `<tag>` is the first 12 hex digits of the SHA-256 of the call's ID, so another edit's temporary file, such as one another Zest is writing, stays. Recovery stops with an error if it can't be removed;
- a skill load, a read, a search, an explore question, a question to you or a `shell_output` read with `tool_started`: *not run (interrupted)*, since reading changes nothing;
- `tool_started` for any other kind of action: *outcome unknown*, such as an MCP call, which the server may have received and carried out, or a `shell_stop`, which may already have signalled the shell;
- `tool_launched`: Zest checks the process group.
  - Gone: *outcome unknown*.
  - Still there, in `--print`: Zest prints the command and its process group, appends a pending `recovery` record, runs nothing and exits 1. A pending record identical to the last one isn't written again.
  - Still there, in an interactive front end: it asks through the `RecoveryChooser` port: wait for it, terminate it, or carry on. Each ends with *outcome unknown* and records who decided and the identity checked. The terminal UI shows the command, its process group and whether its identity was confirmed, and ignores keys for 400 ms after the prompt appears and until every line of the command has been on screen. Ctrl+C records nothing for the call: the session isn't opened, and the next resume asks again.

A resumed session starts with the model the last `model_changed` record names, or the header's when there is none. Nothing about approvals comes from the journal: the allowlist and the kinds autopilot asks about are the config file's, and autopilot is on only when this start has `--autopilot` or `agent.autopilot = true` is saved, whatever `config_snapshot` or `policy_changed` records say. Read-only mode does come from the journal: a resumed session starts in the mode the last `read_only_changed` record names, or `config_snapshot`'s `read_only` when there is none, and in read-only mode whatever they say when the new invocation has `--read-only`.

The builder's records, those with `agent` `builder`, are set apart before the rebuild and rebuilt on their own into the [builder](builder.md)'s conversation, from the last `builder_started` record on, or from after the last builder run that ended at its context limit when no builder has started since: a `build` with `fresh` that was blocked, denied or stopped before it started a new builder leaves the conversation as it was; their `usage` counts in the session's, which starts from zero again at a `forked` record. The builder's calls are recovered as the main conversation's are, and their `recovery` records carry `agent` `builder` and the `build` call's `parent_call_id`. A `build` call itself with `tool_started` and no result gets *outcome unknown*.

A reviewer's, adjudicator's or [agent](agent.md)'s call, one with a `parent_call_id` and without `agent` `builder`, is recovered only when it has `tool_launched` and no result: Zest checks its process group and asks as above, the prompt and notices saying it is a `/review` reviewer's or an agent's command, and its `recovery` record has the same `parent_call_id`. Its result goes to no model, since such a conversation isn't resumed, and a reviewer's call that ended or never launched needs nothing. Its IDs can come again in a later `/review`: a `tool_requested`, `tool_rejected` or `not_run` record with another `run_id` starts a new call.

Each final result is a synced `recovery` record, so running recovery again finds every call answered and adds nothing. After recovery, a call whose action equals one that got *outcome unknown* anywhere in the session (the same command, an edit with the same path, `old_text` and `new_text`, or a call of the same MCP or extension tool with the same `arguments`) asks for approval, except an extension tool that never asks; under autopilot it asks only while the kind [`repeats`](commands.md#what-autopilot-still-asks-for) is on, and otherwise runs with a line that says it may happen twice; with no terminal it is denied as `no-approval-channel`, and in the terminal UI the approval prompt says that the call repeats such an action. A repeated `shell_stop` or notes update runs without asking, as every call on Zest's own background shells and notes does.

## Encoding

Strings are written with every control character, DEL and non-ASCII character as a `\u` escape (a surrogate pair above U+FFFF), so the file is plain ASCII and holds no raw escape sequence or bidirectional character. Decoding gives back the exact text, so a raw provider block is sent back byte for byte.

## Versions

A journal in an older version is read as far as listing, the prompt history and retention need, and a record type or field this Zest no longer writes, such as `edit_mode_changed` or `accept_edits` on `policy_changed`, doesn't make it look damaged: each such record keeps only its `seq`, `id`, `parent_id`, `time` and `type`. `zest sessions list` and `/sessions` list it, an editor connected over ACP gets its first prompt as its title, the prompt history holds its prompts, retention deletes it once it expires, and resuming it is refused as written by an older version of Zest, never as damaged.

Version 8 is the format of Zest 0.8.0. It adds `all_by_user`, `by_user`, `tools`, `tools_removed`, `instructions_hash` and `skills_hash` to a `user_message` record, `servers` to a tool, `autopilot_asks` and the trigger `stop_asking` to `policy_changed`, `zest-folders` and `review` to the sources of an approval, the `stop` kind `compacted` to an `assistant_message` that ended at an automatic compaction, a `compaction` record for an automatic compaction that came back without a summary, `still_sent` on a `compaction`, and the record types `request_failed`, with `request_id`, `error_kind`, `status` and `message`, `user_command`, with `command` and `result`, and `build_ended`, with `corrections`. It also adds `delivers` to a `user_message`, `continues` to a `snapshot_before`, `started` to a `build` call's result, the hook status `asked`, and the action kinds `question`, with `choices`, and `build_message`. `changed_files` in a `build` call's `report` also holds every changed test or build file that comes after the first 100, and `calls_after_report` there says how many calls that could change something the builder made after its last report, left out when it made none. The header's tools no longer hold `build`.

Version 7 is the format of Zest 0.7.0. It adds the `agent` record type, `agent` on the records of an agent's calls, and `nothing_ran` on `snapshot_before`. It also adds `changed_count` and `changed_files` to a `build` call's `report`: how many files in the project the build changed, and the first 100 of them, each with its `path` and its `change`: `created`, `changed` or `deleted`. These two are left out when there are none and when Zest couldn't compare its two snapshots.

Version 6 is the format of Zest 0.6.0. It added `unchanged` to a `build` call's `report`: true when the build changed no file in the project, left out otherwise. It also added `edited_outside` there: the files outside the project that the build's `edit` calls changed, left out when there are none.

The rule: a change to what is written, such as a new record type, field or value, a removed one, or a changed meaning, raises `schema_version` in the same change, unless the version it would join hasn't been released yet. Zest 0.8.0 writes version 8, so the next change makes it version 9.

A Zest resumes only journals of its own version. It refuses an older one as written by an older version of Zest and a newer one as written by a newer version, and changes neither; Zest keeps no code to continue an older version.

## Listing

Zest doesn't merge sessions. When a file-sync tool copies the state folder between machines, two copies of a session go on separately, and a file the tool renames, such as a "conflicted copy", isn't listed.

`zest sessions list`, `--continue`, `/sessions` and retention don't read every line. For each journal they read:

- the header;
- the lines from the top up to the first `user_message`, `review`, `agent` or `user_command` record: the first prompt, `/review` with its focus, `/agent` with its name and task, or `!` with the command, which is also an ACP session's title;
- from the end, the lines back to the last record of a run, one with a `run_id`. Its `time` is the session's last activity, or the header's `created` when there is none, so opening a session without running anything, which can write a `policy_changed` record, doesn't make it more recent.

A corrupt line between those shows only when the session is opened. The prompt history (Up in the terminal UI) reads every line of this folder's journals, but decodes in full only the `user_message` and `user_command` records; of the others it checks the JSON, `seq`, `id`, `parent_id`, `time` and `type`. Both read up to 8 journals at a time. A journal they can't read shows the reason in place of its first prompt, such as `(damaged: line 1: ...)` or ``(written by a newer version of Zest (journal schema version 9; this Zest reads version 8); run `zest update` to open it)``, and retention keeps it.

## Retention

With `sessions.retention_days` set to a whole number of days in the [config file](config.md), Zest deletes old sessions at startup, after it opens its own: every session whose last run, its last record with a `run_id`, is older than that, with everything saved for it: its [saved full outputs](read.md#saved-full-output) and older messages, its [saved reviews](review.md), the unfiltered results an [`output_filter`](extensions.md#output_filter) replaced, its notes and the builder's, its unsent text and its [undo](commands.md#undo) snapshots. It keeps the session it opened, one whose lock is held and one it can't read. Before it deletes one, it takes the session's lock and reads the whole journal again, and deletes it only if it reads cleanly and its last run is still older than the limit, so a session that another Zest process ran in the meantime is kept. It logs each ID it deletes.

Every start, with or without `sessions.retention_days`, also deletes the lock file and undo snapshots of each session ID that has no journal, once it can take that lock, and logs each one: a session that ended before its first prompt deletes its own, so these are left only by a crash.
