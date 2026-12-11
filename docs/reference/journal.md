# Session journal format

The journal is Zest's private record of a session, used for resume and crash recovery. It is not a public contract: scripts should read `--output jsonl` instead ([jsonl.md](jsonl.md)). It has its own `schema_version`, separate from the JSONL output's. Its encoder and strict decoder are `internal/adapters/journals/jsonl`.

## File

One JSONL file per session in Zest's state folder (`sessions/<session-id>.jsonl`), folder mode 0700, file mode 0600, with an exclusive, non-blocking `flock` on `sessions/<session-id>.lock` for the life of the process. A second process that finds the lock held fails at once, naming the session as in use by another Zest process; `zest sessions rm` refuses such a session too. On a network filesystem (NFS, SMB, CIFS, AFS and 9P on Linux; NFS, SMB, AFP and WebDAV on macOS) Zest warns that the lock may not hold. The header is synced, then the folder, when a session file is created.

A `--print` run creates its session's file at start. The interactive UI creates it at the session's first record, the first prompt's `user_message`, so opening `zest` and quitting without a prompt leaves no empty session behind; from then until the session ends (`/new`, `/resume <id>` or quitting) the UI holds its lock. A session the UI resumes is locked from the moment it is opened, before recovery runs.

A session ID is 1 to 128 letters, digits, `-`, `_` and `.`, starting with a letter or digit and without `..`; Zest makes them as `<UTC date>-<UTC time>-<8 hex digits>`, so they sort by creation time.

The first line is the header:

| Field | Meaning |
|---|---|
| `schema_version` | `1` |
| `type` | `header` |
| `session_id`, `created` | ID and creation time (RFC 3339, UTC) |
| `root` | canonical session root |
| `model`, `provider` | as first used; `/model` records a later model as `model_changed` |
| `shell_path`, `shell_version` | the resolved shell |
| `shell_runner` | where the session's commands run: `local` on this machine, or `container` under `--isolate` or `shell.runner = "container"`. A resumed session keeps it (below). A version 1 header without it is a `local` session |
| `zest_version` | the writing binary's version |
| `system`, `tools` | the exact system prompt and tool specs as first sent; resume reuses them unchanged. Each tool is `name`, `description`, `input_schema` (the schema's JSON text, as a string) and `native` (`shell`, `text_editor`, or absent) |

Every later line starts with `seq` (1 for the first record, then each one more than the last), `id` (16 hex digits), `parent_id` (the previous record's `id`, `""` for the first; always the previous one in v1, reserved for branching), `time` (RFC 3339, UTC), `type` and, inside a run, `run_id`. Then come the fields of its type.

## Record types

| `type` | Written | Synced before Zest goes on | Holds |
|---|---|---|---|
| `config_snapshot` | when a session is created | no | `config`: a list of `{name, value}`, the effective settings, then `yes` and `accept_edits` (`true` or `false`), whether `--yes` and `--accept-edits` were given to the invocation that created the session; no key, and no key variable's name |
| `user_message` | when a run starts | no | `text`, the message sent: the prompt as given, after the `AGENTS.md` block and the [skills](skills.md) block in a new session's first message; and, when the prompt has [images](images.md), `images`: a list of `{name, media_type, data}`, each the image as sent (after any scaling), in the order sent, with `media_type` one of `image/png`, `image/jpeg`, `image/gif` and `image/webp` and `data` its bytes in base64. The journal keeps the bytes, not the file's path, so a resumed session sends the same image after the file changed or was deleted, and an image from the clipboard can be resumed too. A record without `images` has none |
| `assistant_message` | after a complete response, kept or discarded | no | `blocks`, `stop` (`kind`: `finished`, `tool_use`, `output_limit`, `context_limit`, `refused`, `compaction_failed` or `unexpected`, plus the provider's `raw` value and `detail`), `usage`, and `disposition`: `kept`, or `discarded` with `reason` (`output_limit`, `refused`, `context_limit`, `unexpected_stop`, `repeated_call_id`, `compaction_failed`; `interrupted` is reserved). A response that broke before it was complete is never recorded: there is nothing to replay. A response holding a compaction block whose summary is missing (an automatic compaction that failed) is discarded with `compaction_failed`. An automatic compaction block that succeeded is an opaque block of a kept response, like a thinking block |
| `tool_requested` | after `Prepare`, before the decision | no | `call_id`, `tool`, `action`: `kind` `command` with `command`, or `kind` `edit` with `path` (absolute, cleaned), `location` (`inside`, `outside`, `protected`), `create` (true when `old_text` is empty, absent otherwise), `old_text` and `new_text` as the model sent them, or `kind` `skill` with `skill`, the skill's name, and `file` when the call reads a file of the skill |
| `tool_rejected` | when the tool is unknown, `Prepare` rejects the input, or an edit inside the project fails its checks before approval (EDT-04) | no | `call_id`, `result` |
| `approval_resolved` | after the decision | no | `call_id`, `allowed`, `source` (the PRM-08 values: `user`, `allowlist`, `accept-edits` for the session mode, `accept-edits-flag` for `--accept-edits`, `yes-flag`, `no-approval-channel`, `cancelled`, `isolated` for a command under `--isolate`, `read-only` for a skill load, and `hook` for a call a [`before_tool` hook](hooks.md) blocked, with the hook and how it ended in `detail`), `detail` (for a call allowed or denied together with others of the same reply, `allow these N` or `deny these N`; each such call still has its own record, written at its turn) |
| `hook_run` | after each [hook](hooks.md) run: a `before_tool` hook's between the call's `tool_requested` and its `approval_resolved`, a `turn_end` hook's after the `assistant_message` that ended the turn | no | `call_id` for a `before_tool` hook; `hook`: `event` (`turn_end`, `before_tool`), `command` (the argument list), `status` (`passed`, `failed`, `timed_out`, `not_started`, `killed`, `cancelled`), `exit_code` when it has one, `truncated` and `output` (the capped and sanitized result Claude gets when it fails); and `text` when a failed `turn_end` hook sent Claude back to work: the user message sent, which resume puts back in the conversation |
| `tool_started` | after approval, before the process starts or the file is written | **yes** | `call_id` |
| `tool_launched` | after the launch gate starts, before Zest writes `go` | **yes** | `call_id`, `pgid` (the process group, above 1), `start_time` (the leader's start time, RFC 3339 with the precision the OS gives) |
| `edit_writing` | for an edit, after its last check and immediately before the file is written | **yes** | `call_id`, `before_sha256` (the SHA-256 of the file as read, `""` for a new file) and `after_sha256` (of the content about to be written) |
| `tool_completed` | after the action ends | **yes** | `call_id`, `result`; for a command, the capped and sanitized output the model gets. When isolation stops after an isolated command ran (a `.git` appeared, [isolation.md](isolation.md)), the result is the command's output followed by the error, with `is_error` true, and the run ends |
| `not_run` | for a call that never started | no | `call_id`, `result` with `not_run_reason` (`limit`, `cancelled`, `denied`, `no-approval-channel`, `interrupted`) |
| `model_changed` | when `/model`, or `--model` when resuming, switches the session's model: at once when the conversation has messages, or else just before the next prompt's `user_message`, so a UI session still gets no file before its first prompt | no | `model`, the model ID used from then on; the last one in the file is the model a resumed session continues with, and the header's `model` until there is one |
| `edit_mode_changed` | when the session's accept-edits mode changes (`/accept-edits`, or `e` at an edit prompt); `--accept-edits` lasts one invocation and is never recorded here (`config_snapshot` and `policy_changed` record it) | no | `accept_edits` (`true` or `false`); the last one in the file is the mode a resumed session starts with |
| `policy_changed` | when the approval policy changes after the session starts: `trigger` `resume` each time the session is resumed (after recovery, before anything is sent); `reload` when `/reload` changes `permissions.allow`; `always_allow` when *always allow* adds an entry to the allowlist (inside the run, before that call's `approval_resolved`); `accept_edits` when accepted edits go from off to on (`/accept-edits on` or `e` at an edit prompt), just before its `edit_mode_changed`. A record due before the session's first record (a `/reload` before the first prompt) is written with that first record, so it leaves no session file of its own | no | `trigger`; `allow`, the whole allowlist in force from this line on, each entry `{"words": [...]}` with `"prefix": true` for a prefix entry; `added`, the entry *always allow* added (`always_allow` only); `accept_edits`, whether an edit inside the project is applied without asking from this line on (the session's mode or `--accept-edits`, and never when the session root holds the home folder); `yes`, whether `--yes` is in force for this invocation. The policy holds until the next `policy_changed`, or `edit_mode_changed` for accepted edits. Zest writes it for the reader only: resume never reads it |
| `run_completed`, `run_failed`, `run_cancelled` | at a run's terminal event | no | `reason` (the JSONL `run_end` reasons), `limit`, `exit_code`, `message`. A run that finished or stopped at a limit is `run_completed`, a cancelled one `run_cancelled`, every other `run_failed` |
| `compaction` | after an on-demand compaction, successful or not: `/compact`, or the one Zest sends by itself when a conversation that starts with a `/compact` block fills up again (see [Compaction](config.md#compaction)) | no | the same fields as `assistant_message`: `blocks` (the provider's compaction block, opaque, when it succeeded), `stop` (`kind` `compacted`, or `compaction_failed` with the summarizer's `raw` stop reason and `detail`), `usage`, and `disposition`: `kept`, or `discarded` with `reason` `compaction_failed` |
| `recovery` | for each recovered call on resume | **yes** | `call_id`, `state` (the last lifecycle record found: `none`, `tool_requested`, `approval_resolved`, `tool_started`, `tool_launched`, `edit_writing`), `pending`, and for a launched command `pgid`, `start_time` and `identity` (`gone`, `same`, or `unconfirmed` when the group exists but its leader is gone or started at another time). A final record (`pending: false`) has the `result` the model gets; one the user decided also has `decided_by: user` and `choice` (`wait`, `terminate`, `carry_on`). A pending record (`pending: true`, no `result`) says the command may still be running and nobody decided |

A `result` is `status` (`completed`, `rejected`, `failed`, `timed_out`, `cancelled`, `not_run`, `outcome_unknown`), `not_run_reason`, `exit_code` when there is one, `truncated`, `content` (the exact text the model gets) and `is_error`.

A block is `kind` (`text`, `tool_call`, `tool_result`, `opaque`), its typed fields (`text`; or `call_id`, `name` and `input`, the input's exact text), and `provider` with `raw`, the exact JSON text the provider sent, as a string. An `input` or `raw` that isn't valid UTF-8 is kept byte for byte as `input_base64` or `raw_base64` instead. A block without `raw` is rebuilt by the provider adapter from its typed fields.

## Reading and recovery

Resuming or continuing a session with a different runner (`--isolate`, `--isolate=false` or `shell.runner`) is refused with exit code 2 before anything is recovered, sent or run, and the file is left as it was. A `--model` other than the session's current model (the last `model_changed` record's, or the header's) isn't refused: after recovery and the resume's `policy_changed` record, Zest switches the session to it as `/model` would and writes a `model_changed` record (D-19).

Zest reads a journal only under its lock, and strictly: unknown fields, repeated keys, invalid UTF-8, an unknown record type or a record without its required fields make a line corrupt.

- An incomplete last line (no line feed after it) is dropped, reported on stderr, and cut from the file before Zest appends. It can only be a record whose write a crash interrupted, and a synced record is complete before Zest goes on, so no command ran on its strength.
- A corrupt line anywhere else, a `seq` that isn't the previous one plus 1, or a `parent_id` that doesn't name the previous record is refused with the line number. Zest changes nothing and exits 1.
- A header with a newer `schema_version` is refused the same way, as written by a newer version of Zest, never as damaged.
- A session in an older `schema_version` is refused too, naming both versions, and the file is left as it was: Zest adds records to a session only in that session's version. Version 1 is the only one so far.

Then the conversation is rebuilt: user messages (with their images, before the text), kept assistant messages, kept `compaction` records (as an assistant message holding the block), and after each assistant turn with tool calls one user message holding each call's result in call order, taken from `tool_rejected`, `not_run`, `tool_completed` or a final `recovery` record. Discarded assistant messages and failed compactions are left out. The rebuilt history is the whole record; the provider adapter builds each request's view from it by the provider's rules (CTX-03), with the same function a session that never stopped uses, so a resumed session sends exactly what an uninterrupted one would. For Anthropic, a view starts at the newest compaction block, on-demand or automatic, and leaves out the messages before it, which the API would drop anyway.

The last `run_completed`, `run_failed` or `run_cancelled` record, when no user message or kept compaction follows it, tells a resumed interactive session whether `/retry` has a request to resend (its `reason` is `output_limit`, `refused`, `context_limit`, `response_interrupted` or `unexpected_stop`). Calls of the last assistant turn without a result are recovered (SES-05):

- no `tool_requested`, or `tool_requested` or `approval_resolved` without `tool_started`, or a command with `tool_started` and no `tool_launched`: *not run (interrupted)*;
- an edit with `tool_started` and no `edit_writing`: *not run (interrupted)*, since nothing is written before `edit_writing` is synced;
- an edit with `edit_writing` (EDT-07): Zest hashes the file at `path`. It holds the `after_sha256` text: *completed*, saying the edit was written. It holds the `before_sha256` text, or it is missing and `before_sha256` is `""`: *not run (interrupted)*, the file is unchanged. Anything else, or a file Zest can't read: *outcome unknown*, saying something else changed the file. The edit is never written again;
- a skill load with `tool_started`: *not run (interrupted)*, since reading a skill changes nothing;
- `tool_started` for any other kind of action: *outcome unknown*;
- `tool_launched`: Zest checks the process group. Gone: *outcome unknown*. Still there: in `--print`, Zest prints the command and its process group, appends a pending `recovery` record, runs nothing and exits 1; a pending record identical to the last one isn't written again. An interactive front end asks through the `RecoveryChooser` port: wait for it, terminate it, or carry on; each ends with *outcome unknown* and records who decided and the identity checked. The terminal UI shows the command, its process group and whether its identity was confirmed, ignores keys for 400 ms after the prompt appears and until every line of the command has been on screen, and records nothing for the call if the user presses Ctrl+C instead: the session isn't opened, and the next resume asks again.

A resumed session starts with accept edits on when the last `edit_mode_changed` record says `true`, and with the model the last `model_changed` record names, or the header's when there is none. Nothing else about approvals comes from the journal: the allowlist is the config file's, and `--yes` and `--accept-edits` are the new invocation's, whatever `config_snapshot` or a `policy_changed` record says.

Each final result is a synced `recovery` record, so running recovery again finds every call answered and adds nothing. After recovery, a call whose action equals one that got *outcome unknown* anywhere in the session (the same command, or an edit with the same path, `old_text` and `new_text`) asks for approval even under `--yes`; with no terminal it is denied as `no-approval-channel`, and in the terminal UI the approval prompt says that the call repeats such an action.

## Encoding

Strings are written with every control character, DEL and non-ASCII character as a `\u` escape (a surrogate pair above U+FFFF), so the file is plain ASCII and holds no raw escape sequence or bidirectional character. Decoding gives back the exact text, so a raw provider block is sent back byte for byte.

## Versions

`shell_runner`, the `policy_changed` and `model_changed` records and `config_snapshot`'s `accept_edits` setting joined version 1 before Zest's first release, so a version 1 journal may lack them. From the first release on, any change to what is written, such as a new record type, a new field or value, or a changed meaning, raises `schema_version`, even one an older Zest might seem able to skip: the strict decoder would report the unknown field as a damaged line. An older Zest refuses a journal with a newer version as written by a newer version of Zest, and changes nothing. The release checklist in [development.md](../development.md) checks this before each release.

## Listing

`zest sessions list`, `--continue`, `/sessions` and retention don't read every line. For each journal they read the header, the lines from the top up to the first `user_message` (the first prompt), and the last complete line (the last activity). A corrupt line between those shows only when the session is opened.

## Retention

With `sessions.retention_days` set to a whole number of days in the [config file](config.md), Zest deletes at startup, after it opens its own session, every session whose last record is older than that, except the session it opened, one whose lock is held and one it can't read. Before it deletes one, it takes the session's lock and reads the whole journal again, and deletes it only if it reads cleanly and its last record is still older than the limit, so a session that another Zest process resumed in the meantime is kept. It logs each ID it deletes.
