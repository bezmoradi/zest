# What the core contracts mean

The types under `internal/core/*/domain` and the ports in `*.interface.go` are the contracts every adapter and service is built against. Code can't carry comments here, so this page gives each value that could be read two ways one meaning and one owner. When the code and this page disagree, fix one of them in the same change.

## Ending a run

`agent/domain.RunEnd.Reason`, its JSONL `run_end.reason`, and its exit code (CLI-05):

| `EndReason` | JSONL `reason` | Exit code | When |
|---|---|---|---|
| `EndFinished` | `finished` | 0, or 3 if any call was denied for lack of an approval channel | The model's final answer (`end_turn`, `stop_sequence`) |
| `EndLimit` | `limit` | 4 | A turn, tool-call or cost limit, or a tool call repeated too often (`RunEnd.Limit` names it; `LimitRepeats` is `repeated_tool_call`) |
| `EndOutputLimit` | `output_limit` | 1 | Stop reason `max_tokens` for the third time in the run, or the first with `--eval-off output-limit-continue`: the response is discarded and no tool runs. The first two times, the response is discarded too, and the run goes on with a user message asking Claude to continue in smaller steps (`EventOutputLimitContinue`, a journal `output_limit_continue` record), unless a limit is reached first |
| `EndRefused` | `refused` | 5 | Stop reason `refusal` |
| `EndContextLimit` | `context_limit` | 5 | Stop reason `model_context_window_exceeded` (and, from M4, a failed compaction) |
| `EndResponseInterrupted` | `response_interrupted` | 1 | The response stream broke after it started (an `error` event, a dropped connection, 90 s of silence) and wasn't resent, or the resend failed too |
| `EndUnexpectedStop` | `unexpected_stop` | 1 | An unknown or unexpected stop reason, such as `pause_turn` |
| `EndError` | `error` | 1 | Any other failure: a provider error before streaming (`RunEnd.Message` names its kind and request ID), the 60-minute request cap, a failed write to stdout, a harness failure from `Execute`, a tool-use response that repeats a tool call ID (discarded, no tool runs) |
| `EndCancelled` | `cancelled` | 130 | Ctrl+C or another cancellation of the run's context |

When several apply, CLI-05's order decides: 130, 2, 1, 5, 4, 3, 0. "Interrupted" in a not-run reason (below) is a different thing: the session ended before the call was decided or started.

## Text and discards

- The provider passes **raw** text: `onText` deltas and `Block.Text` are exactly what the model sent. They are not sanitized, because the same text is replayed to the API.
- The adapter sends a `TextDelta{Discard: true}` only when it throws away a response itself: the stream broke after text was shown. It never sends one for a complete response.
- The agent service forwards every delta as an `EventTextDelta`, and emits one `EventTextDelta` with `Discard: true` itself when it discards a complete response: output limit, refusal, context limit, a failed automatic compaction, an unexpected stop reason and a repeated tool call ID. A discarded response is never added to the conversation. So for each discarded response, exactly one discard event follows its text.
- `EventAssistantText` carries the text of a **kept** response only, once, after the response is complete.

## Who sanitizes

- **Front ends and the prompter** sanitize everything they show (`contracts.Sanitizer`). Prose and output (assistant text, command output, error and provider messages) go through `Sanitize`, which removes escape sequences. **What the user approves or what runs** (commands, paths, diffs, IDs) goes through `Reveal`, which removes nothing and shows every control character and every character that renders invisibly or changes direction (Unicode format characters, variation selectors, Hangul fillers) as a visible escape, the same set `Sanitize` escapes: removing an escape sequence from a command would hide text that bash still runs (`\x1b]0;;rm -rf ~\x07echo hi` would show as `echo hi`), against PRM-01. JSONL output is cleaned the same way before encoding, so it carries no escape sequence.
- **Tools** sanitize the model-facing output they put in `Outcome.Content` (SHL-06), because that text also goes to the model and the journal.
- **Providers and the agent service** sanitize nothing.

## Tool calls

- `Tool.Prepare` returns an error when the input is invalid (BSH-01, AGT-06). The agent service then gives the call an error result with `Outcome{Status: StatusRejected, IsError: true}` and the error's text; it was never shown for approval. An unknown tool name gets the same treatment from the service.
- `Tool.Execute` returns an `Outcome` for everything that happens to the action: a nonzero exit is `StatusCompleted` with the exit code (BSH-04); a timeout is `StatusTimedOut`; a cancel is `StatusCancelled`; a command that couldn't be started at all (the shell is missing, the session root is gone) is `StatusFailed` with `IsError`.
- `Tool.Execute` returns an **error** only when Zest itself can't keep its guarantees, such as the `Launched` hook failing because the journal couldn't record `tool_launched`. The command didn't start. The agent service gives the call *not run (interrupted)* and ends the run with `EndError`.
- Not-run reasons are exactly AGT-07's: `limit`, `cancelled`, `denied`, `no-approval-channel`, `interrupted`. A call a `before_tool` hook blocked is `denied`.
- `ExecHooks.Launched` is called by the shell runner, synchronously, after the launch gate starts and before it writes `go` (SES-03). The agent service's hook writes and syncs `tool_launched`; an error from it makes the gate exit 125, so the command never runs.
- A `Prepare` error that is an `agent/domain.RejectedError` is the tool's own refusal, not invalid input: the service gives the call its `Text` unchanged as a `StatusRejected` result. The edit tool uses it for an edit inside the project that fails its checks before approval (EDT-04), with text starting `edit failed, nothing written:` and a space, then the reason.

## Edits

- `Prepare` decodes the input, resolves the path against the session root and asks `execution/ports.FileEditor.Locate` where it is. Inside the project it reads the file through `os.Root`, checks it (type, size, NUL bytes, UTF-8, then exactly one match of `old_text`, with `\n` read as `\r\n` in a CRLF file), and returns the action with its `Location` (`LocationInside`, or `LocationProtected` for the paths that always ask) and the go-udiff `Diff`, plus `PreparedCall.Edit`, the `execution/domain.EditPlan`: the file's state as read and the exact content to write. Outside the project it reads nothing: the action has `LocationOutside`, no diff, and a plan with the location only.
- `Execute` writes exactly the plan. For an outside path it first reads and checks the file as `Prepare` does inside. It then calls `ExecHooks.Writing` with the SHA-256 of the file as read (`""` for a new file) and of the new content; the agent service's hook writes and syncs `edit_writing`, and an error from it means nothing is written and `Execute` returns the error. `FileEditor.Write` writes a temporary file in the same folder with the old file's mode, re-reads the target immediately before the rename, and returns `execution/domain.ErrFileChanged` when its type, mode, device, inode or SHA-256 differ from the plan's (EDT-03). Every refusal is `StatusFailed` with `IsError`, its text starting `edit failed, nothing written:` and a space, then the reason.
- `ApprovalRequest.EditMode` is set by the agent service on every request: `EditModeAcceptFlag` while `--accept-edits` is in force, `EditModeAccept` while the session's mode is on (`EditModeSwitch.SetEditMode`, journaled as `edit_mode_changed` and restored on resume through `Config.AcceptEdits`), `EditModeAsk` otherwise. When both are on, the session's mode wins. `SetEditMode(false)` also turns off the flag's mode for the rest of the invocation. A decision with source `accept-edits` made under `EditModeAcceptFlag` is journaled as `accept-edits-flag`.
- `permission/services.Policy` carries out the effects of an answer. It sets `ApprovalRequest.Offer` (always allow, with the allowlist's path, for a simple command with no `PATH` trap that the allowlist doesn't already match, when an allowlist store exists; accept edits for an edit inside the project when an edit-mode switch is set), writes `Answer.Entry` through `AllowlistStore.Add`, turns the mode on through `permission/ports.EditModeSwitch` (the runner, given by `Policy.UseEditMode`), and tells the front end the outcome through `Prompter.Report`. It records each change to the approval policy through `permission/ports.PolicyRecorder` (the runner, given by `Policy.UseRecorder`): after *always allow* adds an entry, and before accept edits goes from off to on; `Policy.Record(ctx, trigger)` records the current state for a resume and for a `/reload` that changes the allowlist. The runner journals each as `policy_changed`. With `PolicyConfig.RootHoldsHome` it refuses accept edits (`ErrAcceptEditsAtHome`), asks again with `ApprovalRequest.Notice` set, and never accepts an edit automatically. Front ends get the session's edit mode through the policy. The `--isolate` no-ask rule is `container.Approver`, outside the policy.
- An allowlisted command whose first word is `git` runs without asking only when every key `permission/ports.GitConfig.RepositoryKeys` returns for the session root is one `permission/domain.HarmlessGitKey` accepts; then the decision has `HardenGit` set, the agent service copies it to `PreparedCall.HardenGit`, and the `bash` tool runs the command with the environment `execution/domain.HardenGit` returns. Otherwise, or when the keys can't be read, the policy asks with `ApprovalRequest.Notice` saying why, and a decision for want of a channel carries that notice in its detail.
- An MCP call (`ActionMCP`) runs without asking only when `permission/ports.MCPAllowlistStore.MCPTools` holds its tool with the same fingerprint as `MCPCall.Fingerprint`, which the MCP adapter computes when it lists the server's tools. When the tool is listed with another fingerprint, the policy asks with `ApprovalRequest.Notice` saying the tool changed since it was allowed, and a decision for want of a channel carries that notice in its detail. *Always allow* on an MCP call writes the tool and the call's fingerprint through `MCPAllowlistStore.AllowMCPTool`, which adds the item, replaces a changed fingerprint (`EffectAllowlistUpdated`) or reports it already there.
- Batch approval (PRM-11): before deciding a call, the agent service prepares the later calls of the same response (`Tool.Prepare` only, at most 9, skipping unknown tools and refused input) and passes them as `ApprovalRequest.Batch`. When the policy asks, it narrows `Batch` to the calls that would also ask and may be batched (not under `--yes`, not allowlisted or accepted, not a protected-path edit, not an outcome-unknown repeat, not already answered), and to none when the current call itself may not be batched. A prompter offers "all N" only when `Batch` is non-empty and answers `ChoiceAllowBatch` or `ChoiceDenyBatch`; the policy returns an error for either when nothing was offered. The current call is decided at once (source `user`, detail `allow these N` or `deny these N`), and the policy keeps the same decision for each other call, keyed by call ID. Every call is still decided by `Approver.Decide` at its own turn and journaled on its own. A kept denial is used as is; a kept allowance only when the call's freshly prepared action and its `PATH` trap equal the ones shown, otherwise the call asks again on its own with `ApprovalRequest.Notice` set. Each kept decision is used once. `container.Approver` removes commands from `Batch`, since under `--isolate` they never ask.

## Reads

- The read tool's `Prepare` resolves the path with every link followed and returns an `ActionRead` action whose `permission/domain.FileRead` holds the path as asked (absolute, cleaned), `Shown` (relative to the session root when the path is under it, else the path), `Real` (the real path), `Linked` (a link, other than one above the session root, leads elsewhere) and `Location`, from `permission/domain.ReadLocation`: `LocationOutside` when the real path isn't under the session root's real path, `LocationProtected` for a secret-looking name (`permission/domain.SecretName`, on the path or the real path), `LocationInside` otherwise. It refuses with a `RejectedError` a path in Zest's own folders (compared without case), a missing path, a path outside the project under `--isolate`, and inside the project a special file; it reads no content.
- `permission/services.Policy` allows a read without asking only when `FileRead.RunsWithoutAsking` holds (`LocationInside` and no secret-looking name) and `PolicyConfig.RootHoldsHome` doesn't, with source `inside-project`, before `--yes` and the outcome-unknown check, as for a skill load. Every other read asks, or is allowed by `--yes`; it never offers *always allow*, and `ApprovalRequest.Batchable` is false for it.
- `Execute` resolves the path again and refuses one whose real path changed, checks the type with `Lstat` before it opens anything, opens with `O_NONBLOCK` and `O_NOFOLLOW` (through `os.Root` on the session root's real path for a read inside the project), and checks that the open file is the one it checked. A file it refuses after approval is `StatusFailed` with text starting `read failed:`; a refusal in `Prepare` starts `read refused:`.
- `Outcome.Images` holds an image the tool returns; the agent service copies it to `conversation/domain.ToolResult.Images`, the journal keeps it in the result, and the Anthropic adapter sends a tool result with images as a list of blocks, the text first. `Outcome.Summary` is a short status for front ends, such as `lines 1-200 of 640`; it is not sent to the model or journaled.

## Provider errors

- A stream that delivers nothing for 90 seconds (PRV-11) is `ErrorTransport`, like a dropped connection, so `--print` resends it once (`ResendableAfterStreamStart`).
- The 60-minute total cap is `ErrorTimeout`, which is not resent.
- `ProviderError.Usage` holds what a broken stream cost so far, with `Estimated` set (AGT-08).
- A model missing from the price table is counted at the table's highest price with `Usage.PriceAssumed` set. The agent service shows one `EventNotice` saying so after the first reply in which it sees the flag.

## Command tools and hooks

- A command tool's `Prepare` returns an `ActionCommand` action whose `Command` is `execution/domain.CommandLine` of the argument list, each argument quoted for a POSIX shell where needed, and the list itself in `PreparedCall.Args`. The rendering is one to one, so the approval policy, the allowlist and the journal see exactly what runs; `Execute` refuses a call whose `Args` no longer render to the approved `Command`.
- `RunOptions` holds either `Command`, a line for `bash -c`, or `Args`, an argument list started with `exec` and no shell; `Stdin` is the input bytes, or nil for empty stdin. With `Args`, a program that wasn't found or couldn't start is an error wrapping `execution/domain.ErrCannotStart`, told apart from a program that exited 127 by a random marker only the starting shell prints.
- `agent/ports.HookRunner.Run` runs one hook and returns a `HookRun`: `HookPassed` or `HookFailed` for a hook that ran and exited; `HookTimedOut`, `HookNotStarted` or `HookKilled` for one that couldn't run; `HookCancelled` when the run's context ended. It returns an error only when Zest can't keep its guarantees, such as isolation stopping; the run then ends with `EndError`. A hook can't allow a call: the agent service runs `before_tool` hooks before `Approver.Decide` and only ever denies, with `permission/domain.SourceHook`.
- A `turn_end` hook's failure becomes a user message the service adds to the conversation and records in the `hook_run` record's `text`, so `session/domain.Rebuild` puts it back on resume.

## Command output

`RunOptions.MaxOutputBytes` is the combined cap (SHL-05). Each of stdout and stderr keeps at most half of it: a head of a quarter of the cap and a tail of a quarter, so the two together never exceed the cap. `Captured.Total` counts every byte the stream produced; the rest is discarded, never saved (D-21).

## Events and the journal

`EventSink` is for display and the JSONL output only. The journal is `session/ports.Journal`, given to the agent service in `Deps.Journal`, and written at fixed points in the agent loop, not from events ([journal.md](journal.md)): the user message when a run starts; each complete response, kept or discarded, before it is acted on; `tool_requested` after `Prepare`; `approval_resolved` after the decision; `tool_started`, synced, before `Execute`; `tool_launched`, synced, inside the `Launched` hook; `edit_writing`, synced, inside the `Writing` hook; `edit_mode_changed` when `EditModeSwitch.SetEditMode` changes the session's mode; `policy_changed` when `PolicyRecorder.RecordPolicy` is called; `hook_run` after each hook run, before its `EventHookRun`; `output_limit_continue` after a reply cut off at the output limit is discarded, before its `EventOutputLimitContinue`; each call's result (`tool_completed`, synced, after `Execute`; `tool_rejected` or `not_run` otherwise), before its `EventActionResult`; and the run's end record before `EventRunEnd`. An error from `EventSink.Emit` ends the run with `EndError`; it can't stop a command that already started.

A failed journal write ends the run with `EndError`, and its message says the journal couldn't be written:

- before `Execute` (`tool_requested`, `approval_resolved`, `tool_started`): the call gets *not run (interrupted)* and nothing runs;
- inside the `Launched` hook: the gate exits 125, the command never runs, and the call gets *not run (interrupted)*;
- after `Execute`: the command has run, so its result still goes to the model in memory, and the run ends;
- once a write fails, the journal takes no more records, so a half-written line can never sit in the middle of the file. A failure at the end record turns any end but `EndCancelled` into `EndError`.

`Deps.Journal` may be nil, for a front end that keeps its conversation in memory only; nothing is recorded and nothing can be recovered then. `zest --print` and the terminal UI always give one; the UI's journal for a new session creates its file on the first record.

A resumed session gives the runner `Config.Tools` and `Config.System` from the header, unchanged (CTX-01), `Config.History` rebuilt from the journal after recovery, and `Config.AskAgain`, the actions that got *outcome unknown*. A call whose action equals one of them is decided with `ApprovalRequest.OutcomeUnknownRepeat` set, which makes the approval policy ask even under `--yes`; without a terminal it is denied as `no-approval-channel` (SES-05).

## Images

- `agent/ports.Runner.Run` takes the prompt's images with its text. The runner records them in the `user_message` and sends them as `BlockImage` blocks of the user message, before its `BlockText` block (`conversation/domain.UserMessage`); rebuilding a session from the journal puts them back the same way.
- `conversation/domain.Image` is an image as sent: a display name, a media type (`image/png`, `image/jpeg`, `image/gif` or `image/webp`) and its bytes. The core never shows the bytes; a provider adapter encodes them in its own wire format (Anthropic: a `base64` image source).
- `conversation/domain.PrepareImage` reads the media type from the content, never the name, and scales a PNG, JPEG or GIF image down to the provider's `ImageLimits`, which the provider adapter defines and `cmd/zest` passes in; it refuses a WebP image above them.
- `agent/services.Attachments` finds and loads images for a front end: a file, the clipboard, the paths written in a prompt (`agent/domain.PromptImagePaths`) or a dropped paste (`agent/domain.DroppedPaths`). It reads through two ports, `agent/ports.ImageFiles` (`ReadImage` returns `fs.ErrNotExist`, `ErrNotFile`, `ErrNotImage` or `ErrFileTooBig` from `conversation/domain` for a path that holds no image it can read) and `agent/ports.Clipboard` (`ReadImage` returns the clipboard's image bytes or an error that says why there are none). A written path that holds no image is left as text; any other error is returned, so no image is dropped silently.

## Recovery

- `execution/ports.ProcessInspector` checks a recorded launch: `Inspect` returns `ProcessGone`, `ProcessSame` (the group exists and its leader has the recorded start time) or `ProcessUnconfirmed` (the group exists, but its leader is gone or started at another time). `Terminate` sends SIGTERM to the group, waits a grace period, then SIGKILL, like the shell runner. Both refuse a process group of 1 or less and Zest's own.
- `session/services.Recover` classifies an edit that reached `edit_writing` by hashing its file through `RecoveryConfig.Files` (EDT-07): the after hash is *completed*, the before hash (or a missing file for a new one) *not run (interrupted)*, anything else *outcome unknown*.
- `session/services.Recover` never terminates a process unless a person chose to through `session/ports.RecoveryChooser`. Without a chooser, a launch whose group still exists leaves the session blocked: a pending recovery record, nothing run, and the caller exits 1.
- The terminal UI implements `RecoveryChooser`. `Choose` returns an error wrapping `context.Canceled` when the user presses Ctrl+C or the UI closes, and `Recover` then records nothing for that call and returns the error.
- `session/ports.JournalStore.Open` takes the lock first, so recovery never runs beside another writer, and returns `ErrLocked`, `ErrNotFound`, `ErrNewerSchema` or `ErrDamaged` (with the line) from `session/domain`.

## Ports grow by adding

- `Prompter.Ask` returns an `Answer` struct whose `Entry` carries the chosen allowlist entry; `Prompter.Report` was added for the effects.
- Batch approval added `ApprovalRequest.Batch` and the choices `ChoiceAllowBatch` and `ChoiceDenyBatch`; `Approver` and `Prompter` kept their methods.
- `execution/domain.Launch` holds the process group and the leader's start time, which the journal records and `ProcessInspector` checks. M5's container runner, whose process lives in a container named from `RunOptions.CallID` (ISO-02), adds what it needs to identify it as new fields of `Launch`, so the port keeps its shape.
- A new action kind (M3's edit, the skill load, the read) adds fields to `permission/domain.Action` and a value to `ActionKind`.
