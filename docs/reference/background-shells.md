# Background shells

A command Claude starts in the background, such as a dev server, a watcher or a long build, keeps running while Claude goes on working, instead of holding up the turn until it ends.

## How Claude uses them

- **Starting one:** the `bash` tool takes `background: true`. The command needs the same approval as any other: the prompt is titled **Run this command in the background?** and says that it keeps running after the reply. The allowlist and autopilot apply as usual, and it is never part of an "allow these N" prompt. The call returns at once with the shell's ID: `Started in the background as bg1 (process group 4242). …`. IDs count up from `bg1` for each project folder in a Zest process, and for each session under [`zest acp`](acp.md); a resumed session goes on after the highest ID its conversation already names, so an ID never means two shells.
- **Reading its output:** `shell_output` with `id` gives what the shell printed since the last read, stdout and stderr together, and whether it still runs and for how long (`bg1 is still running after 12 s.`) or how it ended (`bg1 ended: exit code 0.`, `… killed by SIGTERM.`, `… stopped by shell_stop.`, or `… stopped with /shells stop.` when you stopped it). With nothing new it says `[no new output]`. It returns at once, unless `wait_seconds` (1 to 60) is set: then it waits until the shell ends or that many seconds pass, and gives everything printed meanwhile in one read, so Claude can wait on a build without a `sleep` command, which would need approval, and a busy command costs one read a minute instead of one each time it prints a line. The tool's description tells Claude to use 60 while it waits on a long command, and a few seconds for a line it expects soon, such as a server saying it is ready. Since the result gives how long the shell has run, waiting on a quiet shell again and again isn't taken for a [repeated call](../mechanisms.md); the run's turn and tool-call limits still apply.
- **Stopping it:** `shell_stop` with `id` sends SIGTERM to the shell's whole process group, then SIGKILL after 2 seconds, and gives the output it printed since the last read.
- `shell_output` and `shell_stop` run without asking, since they only touch shells this session started; the journal records them with the approval source `own-shell`. An ID that isn't one of this session's shells is refused, also when another editor session on the same folder started it.

## Limits

- **Output:** each shell keeps its last 1 MiB of output, and lets go of it once the shell has ended and its output has been read. A read gives at most the last 32 KiB of what is new, and starts with `[N bytes of older output left out: a read gives at most the last 32 KiB of new output]` when it leaves some out.
- **No time limit:** a background command isn't stopped by `shell.timeout_seconds`.
- **When the session ends**, Zest stops every background shell it started, the same way `shell_stop` does: when Zest exits, after `--print` finishes, when `/new` or `/resume` switch sessions, and when the editor closes or deletes a session under `zest acp`. A `/reload` that changes a `shell.*` setting doesn't stop them: they keep running, `/shells` still lists them, and they stop with the session. A stopped shell's output is gone with it. A second Ctrl+C while a run is stopping, or a second interrupt or SIGTERM to Zest, sends SIGKILL at once to every command and background shell still running, without the 2 seconds' grace, and quits.
- **After a crash**, Zest isn't there to stop them: a background shell keeps running. The journal's `tool_launched` record for the `bash` call names its process group, so you can stop it yourself (`kill -TERM -<pgid>`).
- **Under `--isolate`**, the `bash` tool doesn't offer `background`, a background command is refused, and `shell_output` and `shell_stop` aren't offered.

## Where they show

- **The terminal UI:** the line under the input counts the running shells in plain text, such as `1 shell` or `2 shells`, before the cost. `/shells` lists them, each with its ID, whether it runs and for how long, or how it ended, and its command; `/shells stop <id>` stops one. Each call shows one line with its result, such as `↳ shell_output bg1, running, 2048 bytes`. Reads of the same shell in a row share one line, which changes in place as they come and counts them, such as `↳ shell_output bg1, running, 32768 bytes, read 7 times`; the next other line, or the end of the run, leaves it in the scrollback as it stands.
- **`--print`:** a background command's line is followed by `(in the background)`, and its result says `started in the background as bg1`.
- **JSON Lines and the journal:** a background command is `kind` `command` with `background: true`; `shell_output` and `shell_stop` are `kind` `shell` with `operation` (`output` or `stop`) and `id` ([JSON Lines](jsonl.md), [the journal](journal.md)).
- **A [`before_tool` hook](hooks.md)** gets the same action.
