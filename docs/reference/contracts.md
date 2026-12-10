# What the core contracts mean

The types under `internal/core/*/domain` and the ports in `*.interface.go` are the contracts every adapter and service is built against. Code can't carry comments here, so this page gives each value that could be read two ways one meaning and one owner. When the code and this page disagree, fix one of them in the same change.

## Ending a run

`agent/domain.RunEnd.Reason`, its JSONL `run_end.reason`, and its exit code (CLI-05):

| `EndReason` | JSONL `reason` | Exit code | When |
|---|---|---|---|
| `EndFinished` | `finished` | 0, or 3 if any call was denied for lack of an approval channel | The model's final answer (`end_turn`, `stop_sequence`) |
| `EndLimit` | `limit` | 4 | A turn, tool-call or cost limit (`RunEnd.Limit` names it) |
| `EndOutputLimit` | `output_limit` | 1 | Stop reason `max_tokens`: the response is discarded and no tool runs |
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
- The agent service forwards every delta as an `EventTextDelta`, and emits one `EventTextDelta` with `Discard: true` itself when it discards a complete response: output limit, refusal, context limit, an unexpected stop reason and a repeated tool call ID. A discarded response is never added to the conversation. So for each discarded response, exactly one discard event follows its text.
- `EventAssistantText` carries the text of a **kept** response only, once, after the response is complete.

## Who sanitizes

- **Front ends and the prompter** sanitize everything they show (`contracts.Sanitizer`). Prose and output (assistant text, command output, error and provider messages) go through `Sanitize`, which removes escape sequences. **What the user approves or what runs** (commands, paths, diffs, IDs) goes through `Reveal`, which removes nothing and shows every control character and every character that renders invisibly or changes direction (Unicode format characters, variation selectors, Hangul fillers) as a visible escape, the same set `Sanitize` escapes: removing an escape sequence from a command would hide text that bash still runs (`\x1b]0;;rm -rf ~\x07echo hi` would show as `echo hi`), against PRM-01. JSONL output is cleaned the same way before encoding, so it carries no escape sequence.
- **Tools** sanitize the model-facing output they put in `Outcome.Content` (SHL-06), because that text also goes to the model and the journal.
- **Providers and the agent service** sanitize nothing.

## Tool calls

- `Tool.Prepare` returns an error when the input is invalid (BSH-01, AGT-06). The agent service then gives the call an error result with `Outcome{Status: StatusRejected, IsError: true}` and the error's text; it was never shown for approval. An unknown tool name gets the same treatment from the service.
- `Tool.Execute` returns an `Outcome` for everything that happens to the action: a nonzero exit is `StatusCompleted` with the exit code (BSH-04); a timeout is `StatusTimedOut`; a cancel is `StatusCancelled`; a command that couldn't be started at all (the shell is missing, the session root is gone) is `StatusFailed` with `IsError`.
- `Tool.Execute` returns an **error** only when Zest itself can't keep its guarantees, such as the `Launched` hook failing (from M2, the journal couldn't record `tool_launched`). The command didn't start. The agent service gives the call *not run (interrupted)* and ends the run with `EndError`.
- Not-run reasons are exactly AGT-07's: `limit`, `cancelled`, `denied`, `no-approval-channel`, `interrupted`.
- `ExecHooks.Launched` is called by the shell runner, synchronously, after the launch gate starts and before it writes `go` (SES-03). In M1 the agent service passes a hook that returns nil; M2 makes it write and sync `tool_launched`.

## Provider errors

- A stream that delivers nothing for 90 seconds (PRV-11) is `ErrorTransport`, like a dropped connection, so `--print` resends it once (`ResendableAfterStreamStart`).
- The 60-minute total cap is `ErrorTimeout`, which is not resent.
- `ProviderError.Usage` holds what a broken stream cost so far, with `Estimated` set (AGT-08).
- A model missing from the price table is counted at the table's highest price with `Usage.PriceAssumed` set. The agent service shows one `EventNotice` saying so after the first reply in which it sees the flag.

## Command output

`RunOptions.MaxOutputBytes` is the combined cap (SHL-05). Each of stdout and stderr keeps at most half of it: a head of a quarter of the cap and a tail of a quarter, so the two together never exceed the cap. `Captured.Total` counts every byte the stream produced; the rest is discarded, never saved (D-21).

## Events and the journal

`EventSink` is for display and the JSONL output only. The journal (M2) gets its own port in `session/ports` and is written at fixed points in the agent loop, not from events: after `Prepare`, after the decision, before `Execute` (`tool_started`, synced), inside the `Launched` hook (`tool_launched`, synced) and after `Execute` (`tool_completed`, synced). An error from `EventSink.Emit` ends the run with `EndError`; it can't stop a command that already started.

## Ports grow by adding

- `Prompter.Ask` returns an `Answer` struct, so M3 can add the "always allow" entry as a field.
- M2 adds a way to check and stop a launched process; the runner will then own an opaque identity in `Launch`, and `RunOptions.CallID` names the container in M5 (ISO-02).
- A new action kind (M3's edit) adds fields to `permission/domain.Action` and a value to `ActionKind`.
