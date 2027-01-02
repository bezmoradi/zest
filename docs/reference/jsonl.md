# JSONL output

`zest --print --output jsonl "<prompt>"` writes the run to stdout as JSON Lines: one JSON object per line, nothing else. Use it from scripts and CI. Prompts, warnings and notices go to stderr or the terminal, never to stdout. The machine-readable schema is [jsonl.schema.json](jsonl.schema.json).

The stream describes outcomes, not mechanisms: what the model said, which action it asked for, who decided and how, what happened when the action ran, what it cost, and how the run ended. The session journal is a separate, private format ([journal.md](journal.md)); don't read it from scripts.

## Stability

Every record has `schema_version` (`1`) and `type`. Within version 1, Zest only adds:

- new record types,
- new optional fields,
- new values of string fields, such as a new `source` or `reason`.

So a consumer must ignore record types and fields it doesn't know, and must accept string values it doesn't know. Any other change, such as removing or renaming a field or changing its type, needs `schema_version: 2`. Zest writes only version 1 today and has no flag to choose a version.

## Reading the stream

A stream with no `run_end` record means Zest was killed, such as by `SIGKILL` or for lack of memory: the run didn't finish, and a command it had started can still be running. Don't run a `command` field again from a script: it shows invisible characters as visible escapes, so it isn't always the exact text that ran.

- The output starts with one `session` record and ends with a `run_end` record, whose `exit_code` is the process exit code. There is one `run_end`, unless the model watches a [background shell](background-shells.md): then each turn the shell's news starts ends with one of its own, and so does a wait that a signal stops, with reason `cancelled`. A run refused before it starts, such as one with an unknown flag, a prompt too large for the context window or more than 1 MiB on stdin, writes nothing to stdout: it exits with code 2 and says why on stderr. A `/review` that can't start writes `session` and a `run_end` with reason `error` and exit code 2. A resumed session's `recovery` records, if any, come right after `session`.
- Each action the model asks for gets an `action_id`. A shown action has `action_requested`, then `decision`, then `action_result`, all with the same `action_id`. When a run stops before some of a reply's calls start (Ctrl+C at an approval, a limit, a journal error), each of those calls still gets `action_requested` with its action, then, with no `decision`, an `action_result` with status `not_run` and its `not_run_reason`, such as `cancelled`; one whose input is invalid gets only the `action_result`. An action whose input was invalid was never shown for approval, so it has only an `action_result` with status `rejected`. So has a call its tool refuses before approval: an edit inside the project that fails its checks (no match, several matches, a file that exists or doesn't, a link, a large or binary file), whose `output` starts `edit failed, nothing written:` and a space, then the reason; a read or search of a path that doesn't exist, that isn't a file or folder they read, or that Zest never reads, such as its own folders, whose `output` starts `read refused:` or `search refused:`; a `shell_output`, `shell_stop` or `shell_watch` call naming no background shell of the session; and a call to an [MCP server](mcp.md) whose connection broke earlier, whose `output` starts `not sent:`.
- A `usage` record follows each model reply.
- In [builder mode](builder.md), the builder's `action_requested`, `decision`, `action_result`, `hook_run`, `usage` and `assistant_text` records come between the `build` call's `decision` and `action_result`, each with `parent_action_id` naming the `build` call. The builder's `assistant_text` is its closing line, not an answer to you, and its report comes as a `build_report` action and as `report` on the `build` call's `action_result`; the run's own answer is the last `assistant_text` without `parent_action_id`.
- Streamed text isn't written. The text of each reply Zest kept arrives once, as `assistant_text`. A reply Zest discarded (for example, cut off at the output limit) has no `assistant_text`; a reply cut off at the output limit that Zest asked the model to continue after is followed by its `usage` and an `output_limit_continue` record. When a run stops at its turn, tool-call or cost limit, Zest asks the model for a short summary with no tool allowed: that reply's `usage` and, if Zest kept it, its `assistant_text` come just before `run_end`, so the summary is the run's last `assistant_text`.

Every string is sanitized before it's written, so no record carries a terminal escape sequence:

- In `text`, `output`, `detail` and `message`, escape sequences such as colors or OSC 52 are removed. A string sequence (OSC, DCS, SOS, PM or APC) that reaches the end of a line, or 4096 bytes, without its terminator is cut there and shown as `\u001b` followed by its text. Any other sequence, such as `ESC [` followed by endless digits, that reaches 4096 bytes without ending is cut there the same way, so a sequence that never ends can't hold up the output or fill memory.
- In every string, other control characters (except tab and newline), DEL, C1 controls, every Unicode format character (category Cf: bidirectional controls such as U+202E, zero-width characters such as U+200B, the soft hyphen U+00AD and the tag characters U+E0000 to U+E007F), the line and paragraph separators U+2028 and U+2029, the braille blank U+2800, variation selectors (U+FE00 to U+FE0F, U+E0100 to U+E01EF, U+180B to U+180D and U+180F) and the other characters Unicode marks as default-ignorable, such as the combining grapheme joiner U+034F and the Hangul fillers U+115F, U+1160, U+3164 and U+FFA0, appear as visible text: a backslash, `u` and four lowercase hex digits, for example `\u202e`, or above U+FFFF a backslash, `U` and eight lowercase hex digits, for example `\U000e0041`. In JSON that backslash is itself escaped, so the line contains `\\u202e`. A carriage return in `text`, `output`, `detail` or `message` is dropped from `\r\n` and shown as `\u000d` elsewhere, except in the `output` of a `bash` call, a command tool or `shell_output`: there a line a command redrew with carriage returns, such as a progress bar, holds only its last non-empty frame, as the model gets it ([read.md](read.md#saved-full-output)).
- In `command`, `path`, `old_text`, `new_text`, `diff` and IDs nothing is removed: the escape character itself is shown as `\u001b` and every carriage return as `\u000d`, so the command you read is the command that ran. These fields, which are what approval prompts show, also escape the characters that look like others: every space but the ASCII space (such as U+00A0 and U+3000), the third and later of combining marks stacked on one character, and, in a word that holds an ASCII letter, every Cyrillic, Greek, Armenian, Cherokee or other look-alike letter, such as the `о` in `githubuserc\u043entent`. A word written all in one such script, such as `привет`, is kept as written. Invalid UTF-8 is shown as `\x` and two lowercase hex digits per byte, such as `\xff`.
- Elsewhere, invalid UTF-8 is replaced with U+FFFD.

## Records

### `session`

The session this run belongs to.

| Field | Type | Meaning |
|---|---|---|
| `session_id` | string | the session's ID |
| `model` | string | the model the run uses |
| `provider` | string | the model provider, such as `anthropic` |
| `root` | string | the canonical session root, where commands start |
| `zest_version` | string | the version of Zest that wrote the stream, as `zest version` prints it, with its `v`: `v0.4.0` for a release, or such as `v0.4.0-66-gf35bd16` for a build after it |
| `shell_path` | string, optional | the absolute path of the shell commands run in |
| `shell_version` | string, optional | that shell's version |
| `read_only` | boolean | whether the run is in [read-only mode](commands.md#read-only-mode) |

```json
{"schema_version":1,"type":"session","session_id":"20261219-142530-3f9a0c1e","model":"claude-opus-5-6","provider":"anthropic","root":"/work/proj","zest_version":"v0.4.0","shell_path":"/bin/bash","shell_version":"5.2.37(1)-release","read_only":false}
```

### `recovery`

A call that a resumed or continued session (`--resume` or `--continue`) found unfinished, because Zest stopped while it was being decided or run ([Reading and recovery](journal.md#reading-and-recovery)). Each such call gets one, right after `session` and before anything is sent. When a command may still be running, the run ends there: its record has status `still_running`, `run_end` follows with reason `error` and exit code 1, and nothing is sent or run.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | the call, as the earlier run's `action_id` named it |
| `parent_action_id` | string, optional | for a command of a `/review` reviewer or adjudicator, `review-<n>`, its row in the review's panel, where 1 is the reviewer; for one of an [agent](agent.md), `agent-1`; for a [builder](builder.md)'s call, the `build` call it ran for; for an `extension_run` or `extension_io` record of an `explore` helper's call, the `explore` call |
| `status` | string | `completed` (an edit Zest found written), `not_run`, `outcome_unknown` (it may have run completely, partly or not at all; check its effects) or `still_running` |
| `not_run_reason` | string, optional | with status `not_run`, why it didn't run, such as `interrupted` |
| `process_group` | integer, optional | with status `still_running`, the process group the command may still be running in |

```json
{"schema_version":1,"type":"recovery","action_id":"toolu_07","status":"outcome_unknown"}
```

### `user_message`

The prompt the user sent. `text` is the prompt; for a [skill command](skills.md#starting-a-skill-yourself), the line as typed, such as `/write-docs the README`, while the model gets the skill's instructions.

```json
{"schema_version":1,"type":"user_message","text":"list the files"}
```

### `assistant_text`

The text of one kept model reply. `text` is the reply's text; the last one in the run is usually the final answer.

```json
{"schema_version":1,"type":"assistant_text","text":"The files are a and b."}
```

### `action_requested`

The model asked for an action.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | identifies the action in later records |
| `tool` | string | the tool that would carry it out, such as `bash`, `edit`, `read`, `search`, `explore`, `shell_output` or `skill` |
| `action.kind` | string | what kind of action: `command`, `edit`, `read` for reading a file or folder ([The read tool](read.md)), `search` for searching files ([The search tool](search.md)), `explore` for a question to the read-only helper ([The explore tool](explore.md)), `shell` for reading or stopping a background shell ([Background shells](background-shells.md)), `skill` for loading a skill ([Skills](skills.md)), `notes` for replacing the session's notes ([Session notes](config.md#session-notes)), or `mcp` for a call of an MCP server's tool, also through the toolbox ([MCP servers](mcp.md)), `toolbox` for a toolbox lookup, `build` for a task for the [builder](builder.md), `build_diff` for its changes, `build_message` for a correction handed to the builder, `build_report` for the builder's report, or `extension` for a call of an [extension's tool](extensions.md#tool) |
| `action.command` | string | for `command`, the exact command, in full |
| `action.path` | string | for `edit` and `read`, the absolute path of the file; for `search`, of the folder or file searched |
| `action.location` | string | for `edit`, `read` and `search`, where the file is: `inside` the project, `outside` it, or `protected` (a protected path, which, when it asks, is asked on its own and never in a batch: for an edit, such as `.git/` or a `Makefile`; for a read, a secret-looking name such as `.env`). For a read and a search, the real path after links decides |
| `action.pattern`, `action.name` | string, optional | for `search`, the regular expression and the file name pattern the model gave; at least one is there |
| `action.background` | boolean, optional | for `command`, `true` when the command runs in the background ([Background shells](background-shells.md)) |
| `action.operation`, `action.id` | string | for `shell`, `output`, `stop`, `watch` or `unwatch`, and the shell's ID, such as `bg1` |
| `action.wait_seconds` | integer, optional | for a `shell` `output`, the seconds the model asked `shell_output` to wait, 1 to 60; absent when it didn't ask to wait and the read returns at once |
| `action.helper` | string | for `explore`, the helper's ID, such as `explore-2`; left out for a question that never ran, since no helper was started for it |
| `action.operation` | string | for `explore`, `follow_up` for a further question to an open helper or `close` for closing one; left out for a question that starts a new helper |
| `action.question` | string | for `explore`, the question the model asked, left out for `close`; the helper's own calls get no records, and its answer is the `action_result` output |
| `action.operation`, `action.query`, `action.server`, `action.name`, `action.page` | string, integer, optional | for `toolbox`, the lookup, `list`, `search` or `open`, and when given, the search's words, the server it is narrowed to, the tool opened and the page past the first |
| `action.text` | string | for `notes`, the whole new text of the session's notes |
| `action.task` | string | for `build`, the task the main conversation gave the builder; the builder's report is the `action_result` output, in the form the main conversation reads, and its `report` |
| `action.tasks` | array | for `build`, the numbered tasks, each with `id`, `task` and `done_when`, what shows it is done |
| `action.text` | string | for `build_message`, the correction for the builder |
| `action.fresh` | boolean | for `build`, true when the build starts a new builder with a new conversation |
| `action.tasks`, `action.decisions`, `action.found`, `action.outside_changes` | arrays | for `build_report`, the builder's report as it sent it: each task's `id`, `status` (`done`, `not_done` or `blocked`) and `evidence`, then lists of text |
| `action.path` | string, optional | for `build_diff`, the file or folder to show, relative to the project; absent for every change |
| `action.offset`, `action.limit` | integer, optional | for `read`, the first line and the number of lines the model asked for; absent when it didn't give them |
| `action.create` | boolean | for `edit`, `true` if the edit creates a new file |
| `action.old_text`, `action.new_text` | string | for `edit`, the text to replace and its replacement, as the model sent them; `old_text` is empty for a new file or to fill an empty one |
| `action.diff` | string, optional | for an `inside` or `protected` edit, the unified diff shown for approval; an `outside` file, and a `protected` one with a secret-looking name or in Zest's own folders, isn't read before approval, so it has none |
| `action.name` | string | for `skill`, the skill's name; for `mcp`, the tool's name on its server (`tool` is `<server>__<name>`); for `extension`, the tool's name in the extension (`tool` is `x_<extension>__<name>`) |
| `action.file` | string, optional | for `skill`, the file to read, relative to the skill's folder; absent when the call loads the skill's `SKILL.md` |
| `action.server` | string | for `mcp`, the server's name from the config file; for `extension`, the extension's name |
| `action.arguments` | string | for `mcp` and `extension`, the arguments as the exact JSON text the model sent |

```json
{"schema_version":1,"type":"action_requested","action_id":"toolu_01","tool":"bash","action":{"kind":"command","command":"ls -la"}}
{"schema_version":1,"type":"action_requested","action_id":"toolu_03","tool":"skill","action":{"kind":"skill","name":"write-docs","file":"references/style.md"}}
{"schema_version":1,"type":"action_requested","action_id":"toolu_04","tool":"github__search_issues","action":{"kind":"mcp","server":"github","name":"search_issues","arguments":"{\"query\":\"is:open\"}"}}
{"schema_version":1,"type":"action_requested","action_id":"toolu_05","tool":"read","action":{"kind":"read","path":"/work/proj/src/main.go","location":"inside","offset":201,"limit":200}}
{"schema_version":1,"type":"action_requested","action_id":"toolu_02","tool":"edit","action":{"kind":"edit","path":"/work/proj/a.txt","location":"inside","create":false,"old_text":"one","new_text":"two","diff":"--- /work/proj/a.txt\n+++ /work/proj/a.txt\n@@ -1 +1 @@\n-one\n+two\n"}}
```

### `decision`

Whether the action may run, and who decided.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | the action decided on |
| `allowed` | boolean | `true` if the action may run |
| `source` | string | who or what decided (values below) |
| `detail` | string, optional | a short explanation, mostly for denials |
| `reason` | string, optional | why the action needed a decision, as the approval policy gives it, such as `asks: not on your allowlist`; on every denial the policy gave a reason for |

```json
{"schema_version":1,"type":"decision","action_id":"toolu_02","allowed":false,"source":"no-approval-channel","detail":"asks: autopilot is off; approval is unavailable: no terminal to ask on (`--autopilot` or agent.autopilot turns autopilot on)"}
```

### `action_result`

What happened to the action. Every action the model asked for gets exactly one.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | the action |
| `status` | string | what happened (values below) |
| `not_run_reason` | string, optional | with status `not_run`, why it didn't run (values below) |
| `exit_code` | integer, optional | the command's exit code, when it has one |
| `truncated` | boolean | `true` if the output was cut: for `bash`, a command tool or an MCP tool, to the output cap, keeping its start and end, and the output then ends with a line naming the file that holds the whole output ([read.md](read.md#saved-full-output)), unless saving it failed or an [`output_filter`](extensions.md#output_filter) ran on the call, whose `extension_run` record names the original instead; for `read` and `search`, when the result shows only part of what was asked: a page of a file or lines cut to `read.max_line_chars`, the first entries of a large folder, or the first matches; the footer says what was left out, such as `[lines 1-2000 of 3000, …]`, and nothing is saved, since the files themselves hold the rest |
| `output` | string | what the model was given: the command's output, or an error message |
| `report` | object, optional | for a `build` call, the builder's report as Zest checked it: `outcome` (`complete` when every task has a status with evidence, else `incomplete`), `received` (false when the builder sent none), `sent_back` (true when Zest sent a report back once), `unchanged` (optional: true when the build changed no file in the project, as far as [`/undo`](commands.md#undo) covers it; absent when it changed one, and when Zest couldn't compare its two snapshots), `changed_count` (optional: how many files in the project changed during the build, as far as `/undo` covers them; absent when none did, and when Zest couldn't compare) and `changed_files` (optional, beside it: the first 100 of them, deleted ones first and then by name, and every further test or build file, each with `path` and `change`, which is `created`, `changed` or `deleted`), `edited_outside` (optional: the files outside the project that the build's `edit` calls changed, each once, in the order edited; what a command wrote there isn't known), `calls_after_report` (optional: how many calls that [could change something](builder.md#the-report) the builder made after its last report, so the report's evidence may be out of date; absent when it made none, and when there is no report), `tasks` as the builder sent them (`id`, `status`, `evidence`), the task IDs it `missing`, the `unknown` and `repeated` IDs, those with `no_evidence`, and `decisions`, `found` and `outside_changes` |

A command that exits nonzero still has status `completed`; check `exit_code`.

```json
{"schema_version":1,"type":"action_result","action_id":"toolu_01","status":"completed","exit_code":0,"truncated":false,"output":"a\nb\n"}
```

### `hook_run`

A [hook](hooks.md) that ran or tried to run. A `before_tool` hook's record comes between its call's `action_requested` and `decision`; an `after_tool` hook's before its call's `action_result`; a `turn_end` hook's after the reply's `assistant_text`.

| Field | Type | Meaning |
|---|---|---|
| `event` | string | `turn_end`, `before_tool` or `after_tool` |
| `action_id` | string, optional | with `before_tool` and `after_tool`, the action the hook ran for |
| `command` | array of strings | the hook's program and arguments, from the config; `["sh", "-c", <line>]` for a command given as one string |
| `status` | string | how it ended (values below) |
| `exit_code` | integer, optional | its exit code, when it has one |
| `truncated` | boolean | `true` if its output was cut to the output cap |
| `output` | string | its result as the model gets it when it fails: exit code, stdout and stderr |

```json
{"schema_version":1,"type":"hook_run","event":"turn_end","command":["make","check"],"status":"failed","exit_code":2,"truncated":false,"output":"exit code: 2\nstdout:\nFAIL ./internal/...\nstderr: empty"}
```

### `extension_run`

One run of an [extension](extensions.md) on a call: a check before the call's `decision`, a filter or a tool before its `action_result`, and before the call's `after_tool` `hook_run` records. A run on a call an `explore` helper made comes before the `explore` call's `action_result`, with that call's ID in `parent_action_id`.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | the call it ran on |
| `extension` | string | the extension's name |
| `kind` | string | `output_filter`, `command_check`, `edit_check` or `tool` |
| `status` | string | `passed` (a check, or a tool that answered), `warned` or `blocked` (a check), `kept` or `replaced` (a filter), or `failed` |
| `reason` | string, optional | with `failed`, why: `exit_code`, `trap`, `timed_out`, `out_of_memory`, `output_too_large`, `bad_output`, `too_long`, `error`, `not_started`, `cancelled` or `original_not_saved` |
| `detail` | string, optional | with `failed`, what happened, such as `timed out after 30 s` |
| `message` | string, optional | a check's warning or reason |
| `duration_ms` | integer | how long the run took |
| `in_bytes`, `out_bytes` | integer, optional | for a filter, the bytes of the result before and after it; for a tool, of its input and its result; left out when 0 |
| `original` | string, optional | for a filter, the file that holds the call's unfiltered result, before any filter, for you, never sent to the model |

```json
{"schema_version":1,"type":"extension_run","action_id":"toolu_01","extension":"go-test-failures","kind":"output_filter","status":"replaced","duration_ms":182,"in_bytes":1310720,"out_bytes":24,"original":"/home/me/.local/state/zest/originals/20261219-101500-1a2b3c4d/toolu_01.txt"}
```

### `extension_io`

One use of a door by an extension's run ([what the doors give](extensions.md#what-the-doors-give)), as it happens, so before that run's `extension_run`; on a call an `explore` helper made, it comes with that run's `extension_run` before the `explore` call's `action_result`, with that call's ID in `parent_action_id`; for the `files` doors, one record per run listing the files it read and changed, and one for each change that was refused. Strings the extension chose are cut to 1 KiB, a record stays within 8 KiB (an `argv` that would pass it ends with `… (<n> more arguments)`, and paths that would pass it are counted in `more`), and a granted `env` value of 8 bytes or more shows as `[env:<NAME>]`.

| Field | Type | Meaning |
|---|---|---|
| `action_id` | string | the call the run was for |
| `extension` | string | the extension's name |
| `kind` | string | the run's kind, as in `extension_run` |
| `door` | string | `exec`, `http`, `files.read`, `files.write`, `net.connect`, `net.listen`, `state`, `model` or `user` |
| `error` | string, optional | when the use was refused or failed: `bad_request`, `too_large`, `timed_out`, `cancelled`, `denied`, `read_only`, `limit`, `no_user` (for `user`: nobody can answer) or `failed`; for `state`, `nospc` when a write would pass the folder's 256 MiB, once per run |
| `message` | string, optional | with `error`, why |
| `argv`, `cwd` | array of strings, string, optional | for `exec`, the command and its folder, relative to the session root |
| `stdin` | string, optional | for `exec`, what the extension gave the command as input, when it gave any |
| `exit_code` | integer, optional | for `exec`, when the command ran to its end |
| `decision` | string, optional | for `exec`, the source of the approval decision, such as `allowlist`, `user`, `hook` or `deny-rule` |
| `method`, `url` | string, optional | for `http`; the URL without its query string, user name or password |
| `status` | integer, optional | for `http`, the answer's status |
| `sent_bytes`, `received_bytes` | integer, optional | for `http`, the bodies' sizes; for `net`, the bytes the handle moved |
| `remote` | string, optional | for `http` and `net`, the address reached |
| `op`, `protocol`, `host`, `port` | strings and integer, optional | for `net`, one record per handle when it ends, and one per refused operation: the op that opened it (`connect`, `listen` or `accept`), `tcp` or `udp`, and the host or address and port as requested |
| `local`, `tls_version`, `server_name` | string, optional | for `net`, the local address, and the TLS version and server name when the handle used TLS |
| `datagrams_sent`, `datagrams_received`, `connections` | integer, optional | for `net`, a UDP handle's datagrams and the connections a TCP listener accepted |
| `ended` | string, optional | for `net`, how the handle ended: `closed`, `peer_closed`, `timed_out`, `error` or `request_end` |
| `path` | string, optional | for a refused `files` change or open, the path the extension asked for |
| `files` | object, optional | for a `files` door, the run's files: `read`, `created`, `changed`, `renamed` (each `<from> → <to>`) and `deleted`, each an array of paths after links are followed, at most 1,000 paths in all, and `more`, how many more there were |
| `op`, `text`, `answer` | strings, optional | for `user`, `show` or `ask`, the text shown or the question asked, and for an answered question the answer, the chosen choice or the text typed |
| `input_tokens`, `output_tokens`, `cost_usd`, `cost_unknown` | integer, integer, number, boolean, optional | for `model`, the side request's tokens and cost; `cost_unknown` (`true`) as in the [usage record](#usage) |
| `duration_ms` | integer | how long the use took |

```json
{"schema_version":1,"type":"extension_io","action_id":"toolu_01","extension":"go-tools","kind":"output_filter","door":"exec","argv":["go","test","./..."],"cwd":".","exit_code":1,"decision":"allowlist","duration_ms":4120}
{"schema_version":1,"type":"extension_io","action_id":"toolu_02","extension":"go-tools","kind":"output_filter","door":"files.write","files":{"created":["/home/me/src/app/notes.md"]},"duration_ms":0}
```

### `output_limit_continue`

A reply hit the output token limit, so Zest discarded it (none of its actions ran) and asked the model to continue in smaller steps. Zest does this at most twice per run; the third time, the run ends with `output_limit`. Each continue is a new request, so it counts toward the run's turn and cost limits.

| Field | Type | Meaning |
|---|---|---|
| `try` | integer | which continue this is in the run, from 1 |
| `max_tries` | integer | how many continues a run gets: 2 |

```json
{"schema_version":1,"type":"output_limit_continue","try":1,"max_tries":2}
```

### `web`

A web search or page read the provider ran while it wrote a reply ([Web search and page reading](web.md)), written as it happens, before that reply's `usage`. It needs no approval, so it has no `action_id`, `decision` or `action_result`.

| Field | Type | Meaning |
|---|---|---|
| `kind` | string | `search` or `fetch` |
| `query` | string, optional | for a search, the query, shown as `command` is; absent when the provider doesn't give it |
| `url` | string, optional | for a fetch, the URL, shown as `command` is; absent when the provider doesn't give it |
| `error` | string, optional | the provider's error code when it failed, such as `max_uses_exceeded` or `url_not_accessible` |
| `cost_usd` | number | what the provider charges for it beyond tokens: 0.01 for a search that ran, 0 otherwise; the reply's `usage` includes it |

```json
{"schema_version":1,"type":"web","kind":"search","query":"go 1.27 release notes","cost_usd":0.01}
```

### `usage`

Tokens and cost of one model reply.

| Field | Type | Meaning |
|---|---|---|
| `input_tokens` | integer | input tokens not read from or written to the cache |
| `output_tokens` | integer | output tokens |
| `cache_read_tokens` | integer | input tokens read from the prompt cache |
| `cache_write_5m_tokens` | integer | input tokens written to the 5-minute cache; with OpenAI, the input tokens it reports as written to its cache; with Google Gemini, from January 12, 2027, the uncached input it charges as a cache write; with a server you added, the input tokens it reports as written to the cache |
| `cache_write_1h_tokens` | integer | input tokens written to the 1-hour cache |
| `cost_usd` | number | this reply's cost in US dollars; 0 with `cost_unknown` when Zest doesn't know it |
| `run_cost_usd` | number | the run's cost so far, this reply included |
| `run_cost_at_least` | boolean, optional | `true` once a reply of the run had `cost_unknown`: the run cost at least `run_cost_usd`. Absent otherwise |
| `estimated` | boolean | `true` if the reply broke off and the counts are what arrived before it did |
| `price_assumed` | boolean | `true` if the model's price isn't available and the reply was counted at the price of the provider's middle model |
| `cost_unknown` | boolean, optional | `true` if nothing says what the reply costs, as with [your ChatGPT plan](openai.md#your-chatgpt-plan) or a server that names no price: `cost_usd` is then 0 without the reply being free, and a spending limit doesn't count it. Absent otherwise |
| `compactions` | integer, optional | present when the provider compacted the conversation while producing this reply (automatic compaction): how many times. The token counts and cost include the compaction's own tokens. A conversation that starts with a `/compact` block, or that the API refused as too long, compacts by a request of its own instead (see [Compaction](config.md#compaction)); that request's `usage` record has `compactions` 1, and stderr says the conversation was compacted automatically, or why it wasn't |
| `purpose` | string, optional | `extension` for an extension's side request through its `model` door; absent for the conversation's own requests |

Costs are Zest's estimate from list prices, not the bill.

```json
{"schema_version":1,"type":"usage","input_tokens":1200,"output_tokens":40,"cache_read_tokens":0,"cache_write_5m_tokens":0,"cache_write_1h_tokens":0,"cost_usd":0.0056,"run_cost_usd":0.0056,"estimated":false,"price_assumed":false}
```

### `agent`

How an [`/agent`](agent.md#with---print) run ended, right before `run_end`. Each of its replies has a `usage` record; their texts and tool calls aren't written. stderr says what it does, such as each command it runs and each denied call.

| Field | Type | Meaning |
|---|---|---|
| `outcome` | string | `finished`, also when it stopped at its limit of replies or tool calls and answered from what it had; `limit` (it stopped at the spending limit), `stopped` (interrupted) or `failed` |
| `name` | string | the agent's name |
| `summary` | string | the closing line, with the time and the cost, or why there is no answer |
| `answer` | string, optional | the answer, as Markdown; left out unless the outcome is `finished` |

```json
{"schema_version":1,"type":"agent","outcome":"finished","name":"log-check","summary":"log-check answered in 42s, $0.08","answer":"Two errors:\n…"}
```

### `review`

How a [`/review`](review.md#with---print) ended, right before `run_end`. The reviewer's and the adjudicators' replies each have a `usage` record; their texts and tool calls aren't written.

| Field | Type | Meaning |
|---|---|---|
| `outcome` | string | `finished`, `limit` (it stopped at the spending limit), `stopped` (interrupted) or `failed` |
| `summary` | string | the closing line, with the counts, the time and the cost |
| `serious_findings` | integer | how many Critical and High findings their adjudicators didn't refute; 0 unless the outcome is `finished` |
| `report` | string, optional | the report, as Markdown; left out unless the outcome is `finished` |
| `path` | string, optional | the saved file; left out when nothing was saved |

A finished review can still be incomplete, such as when an adjudicator failed: then `run_end` has reason `error` and says what is missing.

```json
{"schema_version":1,"type":"review","outcome":"finished","summary":"review finished: 1 finding (1 fix now, 0 your decision, 0 won't fix) in 42s, $0.31","serious_findings":1,"report":"# Review report\n…","path":"/home/me/.local/state/zest/reviews/20261226-101500-1a2b3c4d/20261226-101542.md"}
```

### `run_end`

How a run ended. The last record of the output is one ([Reading the stream](#reading-the-stream)).

| Field | Type | Meaning |
|---|---|---|
| `reason` | string | why the run ended (values below) |
| `limit` | string, optional | with reason `limit`, which limit stopped it (values below) |
| `exit_code` | integer | Zest's exit code |
| `message` | string, optional | a human-readable explanation, such as a provider error |
| `check_files_changed` | array of strings, optional | when a `turn_end` hook ran, the files, relative to the session root, the model changed in the task before it that the check may depend on, sorted ([hooks.md](hooks.md#when-the-model-changed-what-a-check-reads)); left out when there are none |

```json
{"schema_version":1,"type":"run_end","reason":"limit","limit":"max_turns","exit_code":4,"message":"the run stopped at its limit of model replies (max_turns = 2)"}
```

## Known values

These are the values version 1 writes. Expect new ones.

`decision.source`:

| Value | Meaning |
|---|---|
| `user` | the user answered the approval prompt; `detail` is `allow these N` or `deny these N` when one answer covered N calls of the same reply |
| `allowlist` | an allowlist entry in the user's config matched, or for an `mcp` call, the tool is in `permissions.allow_mcp_tools` with the fingerprint its server offers, or for an `extension` call, the tool is in `permissions.allow_extension_tools` with its module's SHA-256; `detail` names the entry or the tool |
| `session-grant` | the user allowed this exact command for the session with `S` at an earlier prompt ([commands.md](commands.md#allowing-a-command-for-this-session)); `detail` names the entry |
| `autopilot` | [autopilot](commands.md#autopilot) was on, from `--autopilot` or the session's switch, and [nothing stopped the action](autopilot.md#what-still-stops-it); `detail` is there only for a tool that [isn't as you allowed it any more](mcp.md#fingerprints) and says so |
| `no-approval-channel` | nobody could be asked (no terminal, or Zest in the terminal's background, and no `--autopilot` or an action it asks about), so the action was denied; `detail` says why it needed asking |
| `cancelled` | the approval prompt was cancelled, for example with Ctrl+C |
| `isolated` | the command ran without a prompt in a container under `--isolate` ([isolation.md](isolation.md)) |
| `read-only` | a call that changes nothing, so it never asks: a `skill` call, which only reads files inside a skill's folder, an `explore` call, whose helper only reads and searches inside the project, a `toolbox` lookup, or the builder's `build_diff` and `build_report` ([skills.md](skills.md), [explore.md](explore.md), [mcp.md](mcp.md), [builder.md](builder.md)) |
| `inside-project` | a `read` or `search` inside the project that doesn't look like a secret, which never asks ([read.md](read.md), [search.md](search.md)) |
| `saved-output` | a `read` of a file where this session saved the full output of a cut result, or a `read` or `search` of the older part of the conversation; neither asks ([read.md](read.md#saved-full-output)) |
| `zest-folders` | a `read` or `search` reached into Zest's own config and state folders, outside this conversation's own files, so it was refused without asking, also under autopilot; the tool refuses such a path first, so this source shows only if that check misses one |
| `own-shell` | a `shell_output`, `shell_stop` or `shell_watch` call on a background shell this session started, which never asks ([background-shells.md](background-shells.md)) |
| `own-notes` | a `notes` call, which only replaces this session's own notes in Zest's state folder and never asks |
| `builder` | a `build` or `build_message` call, which never asks itself: the builder asks for each of its own calls ([builder.md](builder.md)) |
| `hook` | a [`before_tool` hook](hooks.md) failed or couldn't run, so the call was blocked without asking; `detail` names the hook and how it ended |
| `extension` | an extension's [`command_check` or `edit_check`](extensions.md#command_check-and-edit_check) blocked the call or failed; `detail` names the extension and its reason |
| `extension-tool` | a call of an extension's tool, whose extension holds [no door that asks](extensions.md#tool) and no `files` grant that reaches outside the project, so it never asks |
| `deny-rule` | an entry in [`permissions.deny`](config.md#the-deny-list) matched a command in the call, so it was refused without asking; `detail` names the entry, or is `more than 4 nested shell strings` for a call nesting shell strings deeper than the list checks, or `a command too long or too nested to check` |

A `decision` for a call that asked (`user`, `no-approval-channel` or `cancelled`) also has `reason`, the line its prompt showed saying why Zest asked, such as `asks: not on your allowlist` or `autopilot asks: git push * is on your ask list (permissions.ask)`, and the hook and its reason when a [hook asked](hooks.md#a-hook-that-asks).

`action_result.status`:

| Value | Meaning |
|---|---|
| `completed` | the command ran to the end; see `exit_code`. For an edit, the file was written; for a skill or a read, it was read, and `output` is what the model got; for an `mcp` call, the server answered, and `output` is its result, which may be the tool's own error |
| `rejected` | the model's input was invalid or named an unknown tool, an edit inside the project failed its checks before approval, the read tool refused the path before approval (missing, a special file, outside the project under `--isolate`, or Zest's own folders), the call went to an [MCP server](mcp.md#results) whose connection broke earlier (its `output` starts `not sent:`), or it named a background shell ID that no shell has; nothing ran |
| `failed` | the command couldn't be started, or an approved edit failed its checks or its write, and nothing was written; or the skill or read tool refused or couldn't read the file, such as a binary file; or the MCP server refused the call or answered it with an error, or never got it; or an extension's tool failed that couldn't have acted |
| `timed_out` | the command ran past its timeout and was stopped; for an `mcp` call, the server didn't answer within `call_timeout_seconds`, and may still carry it out |
| `cancelled` | the command was stopped because the run was cancelled |
| `not_run` | the action never started; see `not_run_reason` |
| `outcome_unknown` | the action failed, but may have run completely or partly; check its effects: an `mcp` call whose connection broke, or that the server answered with anything but a result, an error or a refusal, and a failed tool of an extension that can act (see [extensions](extensions.md)) |

`hook_run.status`:

| Value | Meaning |
|---|---|
| `passed` | the hook exited 0 |
| `failed` | the hook exited non-zero; see `exit_code` |
| `timed_out` | the hook ran past its `timeout_seconds` and was stopped |
| `not_started` | the hook's program wasn't found or couldn't start |
| `killed` | a signal ended the hook |
| `cancelled` | the run was cancelled while the hook ran |
| `asked` | a `before_tool` hook exited 199 to [ask the user](hooks.md#a-hook-that-asks); the call's `decision` has the answer |

`action_result.not_run_reason`:

| Value | Meaning |
|---|---|
| `limit` | a turn, action or cost limit was reached first, or the call repeated an earlier one too often (`repeated_tool_call`) |
| `cancelled` | the run was cancelled first |
| `denied` | the action was denied |
| `no-approval-channel` | nobody could be asked for approval |
| `interrupted` | the session ended before the action was decided or started |

`run_end.reason`, with the exit code each gives:

| Value | Exit code | Meaning |
|---|---|---|
| `finished` | 0, or 3 if an action was denied because nobody could approve it or a [`/review`](review.md#with---print) refused one, or 6 if a `/review` has a serious finding that wasn't refuted | the model or the [agent](agent.md) gave its final answer, or the review is complete |
| `limit` | 4 | a limit stopped the run; `limit` names it. At `max_turns`, `max_tool_calls` or `max_run_cost_usd`, Zest first asks the model for a short summary, with no tool allowed, which is the last `assistant_text`; that request can take the run past `max_run_cost_usd`, and `message` counts its cost. Zest says on stderr when it asks, and when no summary came and why |
| `output_limit` | 1 | a reply hit the output token limit for the third time in the run; it was discarded and none of its actions ran. The first two times, Zest discards the reply and asks the model to continue in smaller steps (`output_limit_continue`), so the run usually goes on |
| `refused` | 5 | the model refused |
| `context_limit` | 5 | the conversation no longer fits the model's context window: the API refused the request as too long or too large and [compacting it once](config.md#compaction) didn't help or wasn't possible (`message` holds its error, says why and points at `/compact`), or the reply filled the window and was discarded, and none of its actions ran; `message` says which |
| `response_interrupted` | 1 | the reply broke off while streaming and couldn't be completed |
| `unexpected_stop` | 1 | the model stopped for a reason Zest doesn't handle |
| `error` | 1, or 2 if a `/review` or an agent can't start | any other failure, or a `/review` that isn't complete; `message` says what |
| `cancelled` | 130 | the run was interrupted, for example with Ctrl+C |
| `compaction_failed` | 5 | compaction asked for on demand came back without a summary; `message` says why. Only the interactive session's `/compact` asks for it today, so `--print` doesn't write it yet |

`run_end.limit`:

| Value | Meaning |
|---|---|
| `max_turns` | the run reached its maximum number of model replies |
| `max_tool_calls` | the run reached its maximum number of actions |
| `max_run_cost_usd` | the run's cost reached its budget |
| `repeated_tool_call` | the model asked for the same tool call, with the same input, a 6th time within its last 10 tool calls, after the first 5 all got the same result, apart from the shell or helper ID a background start or an `explore` call gives; the 6th didn't run, and `message` names the tool |
