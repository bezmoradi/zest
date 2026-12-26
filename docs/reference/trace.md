# The trace file

`zest --trace` writes everything that happens under the hood of a session to one file, so you can check afterwards what Zest sent, how long each step took and why it decided what it did. It is for debugging Zest itself; the [session journal](journal.md) is the record Zest needs to resume a session, and the trace adds what the journal leaves out.

```sh
zest --trace
zest --print --trace "fix the failing test"
```

The file is `logs/trace-<session-id>.jsonl` in Zest's state folder ([Where Zest keeps its files](files.md)), with mode 0600, in a folder with mode 0700. `/new` and `/resume` start the next session's file; resuming a traced session appends to its file, starting on a new line if the last one was cut off by a crash, and doesn't write again the messages the file already holds. The file is kept as long as its session: `zest sessions rm`, an editor's delete over `zest acp` and `sessions.retention_days` delete it with the session, and a session that ends before its first prompt or [`/review`](review.md), which leaves no session behind ([journal.md](journal.md#file)), leaves no trace file either. `zest acp` has no `--trace`.

**The file holds file contents and command output, as the journal does, and the full text of every request**, so treat it like the session itself before attaching it to a bug report. It never holds the API key or any request header.

## What a line holds

When Zest ends, its last line names the trace file and says that it holds your prompts and the contents of the files the model read: read it before you attach it to an issue.

Each line is one JSON object with `time` (UTC, RFC 3339 with nanoseconds), `kind` and `session_id`, then the fields of its kind. A record from inside a run has `run_id`; one from inside the [explore helper](explore.md) also has `parent_call_id`, the ID of the `explore` call it answers (a follow-up's own call), so the helper's work sits under that call. A record from inside a [`/review`](review.md) has `parent_call_id` too, though no call has that ID: `review-<n>` for row `<n>` of the review's panel: 1 is the reviewer, and the adjudicators follow. A message several of them send, such as the adjudicators' instructions, is written once, under the first that sent it.

| `kind` | Written | Fields |
|---|---|---|
| `session` | first, when the file opens | `zest_version`, `model`, `provider`, `root` |
| `message` | before the first request that sends a message, or a system prompt or tool list; each is written once per file | `hash` (`sha256:` and the hex digest of its exact JSON, without a `cache_control` mark, which moves from request to request), `message` (that JSON) |
| `request` | before each attempt to send a request | `attempt` (from 1), `body`: the exact request body Zest sends, with each entry of `messages` (Anthropic) or `input` (every other provider), the system prompt (`system` with Anthropic, `system_instruction` with Google Gemini, `instructions` with Grok and Ollama) and `tools`, replaced by its `hash`, or for a message that carries a cache mark in this request by an object with `hash` and `cache_control`, so a long session's file doesn't hold the conversation, the system prompt and the tool list again with every request |
| `response` | when an attempt's answer is complete | `attempt`, `request_id` (not with Google Gemini, here and in the next two rows), `status`, `first_byte_ms` (until the answer's headers), `first_event_ms` (until its first streamed event), `duration_ms`, `stop`, `input_tokens`, `output_tokens` |
| `retry` | when an attempt failed and Zest sends the request again | `attempt`, `status`, `request_id`, `wait_ms`, `error` |
| `request_failed` | when an attempt failed and Zest doesn't send it again | `attempt`, `status`, `request_id`, `first_byte_ms`, `duration_ms`, `error` |
| `resend` | when a stream broke after it started and Zest sends the request once more | `error`, `wait_ms` |
| `decision` | when the provider decides something about the next request, such as compacting before it | `decision`, and its reason, such as `context_tokens` and `trigger_tokens` |
| `compaction` | when a compaction starts | `reason`, and `focus` for `/compact <focus>` |
| `approval` | after each call's decision | `call_id`, `tool`, `allowed`, `denied` (true when the call was refused, by you, the approval policy or a `permissions.deny` rule, rather than cancelled, left without anyone to approve it or failed to get a decision; such a call gets no `tool` record), `source` and `detail` as the journal records them (such as the allowlist or deny entry that matched), `waited_ms` (how long the decision took, including waiting for your answer) |
| `tool_start` | just before each approved call runs | `call_id`, `tool` |
| `tool` | after each call ran, or was refused or not run without running, except a `denied` one (status `rejected` or `not_run`, `duration_ms` 0) | `call_id`, `tool` (`(unknown)` for a tool Zest doesn't have; the name the model sent is in the `message` record of its reply, written when the next request sends that reply back), `status`, `duration_ms` |
| `build_report` | when a [builder](builder.md) build ends, before its `tool` record | `call_id` (the `build` call), `tasks` (how many the handoff gave), `outcome` (`complete` or `incomplete`), `received` (whether the builder sent a report), `sent_back` (whether Zest sent one back), `unchanged` (whether Zest saw that the build changed no file in the project; `false` also when it couldn't compare its two snapshots), `changed_files` (how many files in the project changed during the build, 0 also when it couldn't compare), `edited_outside` (how many files outside the project its `edit` calls changed) |
| `run_start` | when a run starts | `session_id`, `provider`, `model`, and `parent_run_id`, the `run_id` of the run that started this one, for an explore helper, the builder and the agents of a `/review` |
| `run_end` | when a run has ended | `reason` (as in `--output jsonl`'s `run_end`), `exit_code`, `duration_ms` |
| `model_call` | after each model request, its retries included | `purpose` (`turn`, `summary`, `compaction` or `extension`, an extension's `model` door), `provider`, `server_address` and `server_port` (the host and port of the provider's base URL), `model`, `max_output_tokens` (the limit sent; absent when Zest sends none), `duration_ms`; after an answer `response_model`, `response_id` (the provider's ID for the answer), `request_id`, `first_chunk_ms` (from sending the attempt that answered to its first streamed event), `stop`, `input_tokens`, `output_tokens`, `reasoning_tokens` (the output tokens spent on reasoning, when the provider reports them, else 0), `cache_read_tokens`, `cache_write_tokens` and `cost_micro_usd`, counting a compaction's own tokens, or `cost_unknown` (`true`) in place of `cost_micro_usd` when Zest doesn't know the cost; `price_assumed` and `estimated` (`true`) as in [JSON Lines](jsonl.md); after a failure `error_kind` and `error`, with the tokens and the cost when the provider had started to answer |
| `snapshot` | after each [undo snapshot](commands.md#undo) of the project is taken | `of` (`the project as the session opened`, `before this task`, `after this task`, `the project after these calls`, `the project before the build`, `the project after the build` or `the project after the checks`; `the repository's HEAD and index` and `the files the build changed` only when reading them failed), `ok` (false when it failed), `duration_ms`; for the last two also `error`, why git couldn't tell |
| `hook` | after each [hook](hooks.md) ran | `call_id` for `before_tool` and `after_tool`, `event`, `command`, `status`, `duration_ms` |
| `extension_io` | each time an extension's door use is recorded, as the journal's `extension_io` record | `call_id`, `extension`, `kind`, `door`, `grant` (the grant that allowed it, empty when refused before it started or ambiguous), `error`, `duration_ms`, `sent_bytes`, `received_bytes`; for `http` `status`, `transport`, `url` and `remote`; for `net` `op`, `transport`, `host`, `port`, `local`, `remote` and `tls_version`; for `exec` `argv` and `exit_code` when it ran to its end; for `user` `op`; for `model` `input_tokens` and `output_tokens`; `paths` for `files` |
| `extension_run` | after each run of an extension, as the journal's `extension_run` record | `call_id`, `extension`, `kind`, `status`, `reason`, `duration_ms` |
| `repeat_stop` | when a run stops at a repeated call | `call_id`, `tool`, `reason` |
| `mcp` | for each message to or from an [MCP server](mcp.md) | `server`, `direction` (`send` or `receive`), `message` (the JSON-RPC message, with `…` for each [key of a sign-in](mcp.md#keys-a-remote-server-repeats)) |
| `mcp_stderr` | for each line a local MCP server writes to stderr, a last one without a line feed included, up to 1 MiB per server; then one line, `[Zest traces no more of this server's standard error: it wrote more than 1 MiB]` | `server`, `line` |
| `mcp_error` | when reading from or writing to a server fails | `server`, `direction`, `error` |
| `trace_error` | when a request body can't be split into messages, or a record can't be written | `error`; after a body that can't be split, the `request` record that follows keeps the whole body, messages included |

The same records feed [telemetry](telemetry.md) when it is on, with or without `--trace`.

Records written before the session's file opens, such as an MCP server starting, are kept and written just after the `session` record, up to 4 MiB of them; past that a `trace_dropped` record counts what was left out.

Text that isn't valid UTF-8, such as a line an MCP server writes to standard error in another encoding, is written with each bad byte replaced by `�` (U+FFFD). If writing the file fails, Zest stops writing it and says so when it exits, with the file's path; the session itself goes on, and `/new` and `/resume` start the next file as usual.
