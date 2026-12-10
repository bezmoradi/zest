# Session journal format

The journal is Zest's private record of a session, used for resume and crash recovery. It is not a public contract: scripts should read `--output jsonl` instead ([jsonl.md](jsonl.md)). It has its own `schema_version`, separate from the JSONL output's. M2 builds the journal; this file fixes its record types first, so the agent loop's order of writes is known in advance.

## File

One JSONL file per session in Zest's state folder (`sessions/<session-id>.jsonl`), folder mode 0700, file mode 0600, with an exclusive `flock` on `sessions/<session-id>.lock` for the life of the process. The folder is synced after a session file is created.

The first line is the header:

| Field | Meaning |
|---|---|
| `schema_version` | `1` |
| `type` | `header` |
| `session_id`, `created` | ID and creation time (RFC 3339, UTC) |
| `root` | canonical session root |
| `model`, `provider` | as first used |
| `shell_path`, `shell_version` | the resolved shell |
| `zest_version` | the writing binary's version |
| `system`, `tools` | the exact system prompt and tool specs as first sent; resume reuses them unchanged |

Every later line has `seq` (strictly increasing from 1), `id`, `time`, `type`, `parent_id` (always the previous entry's `id` in v1, reserved for branching) and, inside a run, `run_id`.

## Record types

| `type` | Written | Synced before Zest goes on | Holds |
|---|---|---|---|
| `user_message` | when the user sends a message | no | the text |
| `assistant_message` | after a complete response, or a discarded one | no | each block's provider name and raw JSON, the stop reason, usage, and `disposition`: `kept`, or `discarded` with `reason` (`output_limit`, `refused`, `interrupted`, `context_limit`, `compaction_failed`) |
| `tool_requested` | after `Prepare`, before the decision | no | call ID, tool, the action as shown (command, or path and diff) |
| `tool_rejected` | when `Prepare` rejects the input | no | call ID, the error result |
| `approval_resolved` | after the decision | no | call ID, allowed, `source` (the PRM-08 values), detail |
| `snapshot_taken` | after the before snapshot (M3) | no | call ID, snapshot ID |
| `tool_started` | after approval, before the process starts or the file is written | **yes** | call ID |
| `tool_launched` | after the launch gate starts, before Zest writes `go` | **yes** | call ID, process group ID, the leader's start time |
| `tool_completed` | after the action ends | **yes** | call ID, outcome, exit code, the capped and sanitized output the model gets, edit hashes, after-snapshot ID |
| `not_run` | for a call that never started | no | call ID, reason (`limit`, `cancelled`, `denied`, `no-approval-channel`, `interrupted`) |
| `edit_mode_changed` | on `/accept-edits` (M3) | no | on or off, and who changed it |
| `run_completed`, `run_failed`, `run_cancelled` | at a run's terminal event | no | end reason, limit, exit code, message |
| `compaction` | after a compaction (M4) | no | the opaque compaction block |
| `recovery` | for each recovered call on resume | yes | call ID, the lifecycle state found, the result given |
| `config_snapshot` | at session start and on `/reload` | no | the effective config, secrets redacted |

## Recovery

`tool_started` without `tool_launched` means the command never ran. `tool_launched` without `tool_completed` means it may still be running: recovery checks the recorded process group and the leader's start time. The full rules are in the requirements (SES-05); nothing is ever run again automatically.

## Encoding

Strings are written with every control, non-ASCII and invisible character as a `\u` escape, so the file holds no raw escape sequence or bidirectional character; a raw provider block's parsed value is unchanged by this, which is what the API compares.
