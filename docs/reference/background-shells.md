# Background shells

A command the model starts in the background, such as a dev server, a watcher or a long build, keeps running while the model goes on working, instead of holding up the turn until it ends.

## How the model uses them

- **Starting one:** the `bash` tool takes `background: true`. The command needs the same approval as any other: the prompt is titled **Run this command in the background?** and says that it keeps running after the reply. The allowlist and autopilot apply as usual, and it is never part of an "allow these N" prompt. The call returns at once with the shell's ID: `Started in the background as bg1 (process group 4242). …`. IDs count up from `bg1` for each project folder in a Zest process, and for each session under [`zest acp`](acp.md); a resumed session goes on after the highest ID its conversation already names, so an ID never means two shells.
- **Reading its output:** `shell_output` with `id` gives what the shell printed since the last read, stdout and stderr together, and whether it still runs and for how long, or how it ended ([below](#reading-a-shells-output)).
- **Stopping it:** `shell_stop` with `id` sends SIGTERM to the shell's whole process group, then SIGKILL after 2 seconds, and gives the output it printed since the last read.
- **Watching it:** `shell_watch` with `id` and `watch: true` lets the model end its turn while a command it needs the end of runs, such as a build, a test run or a CI check, instead of waiting on it with `shell_output` ([below](#watching-a-shell)).
- `shell_output`, `shell_stop` and `shell_watch` run without asking, since they only touch shells this session started; the journal records them with the approval source `own-shell`. An ID that isn't one of this session's shells is refused, also when another editor session on the same folder started it.

### Reading a shell's output

The result starts with the shell's state:

- running: `bg1 is still running after 12 s.`;
- ended: `bg1 ended: exit code 0.`, `… killed by SIGTERM.`, `… stopped by shell_stop.`, or `… stopped with /shells stop.` when you stopped it;
- ended, with processes it left running that Zest then stopped: `bg1 ended: exit code 0; Zest stopped a process it left running: sleep.` or `… 2 processes it left running: sleep, tail.`, up to five names, without their arguments, since those can hold a password. On macOS Zest neither finds nor stops a process that moved to a session or process group of its own, so the end doesn't name it.

With nothing new it says `[no new output]`.

It returns at once, unless `wait_seconds` (1 to 60) is set. Then it waits until the shell ends, that many seconds pass or you [send a message](commands.md#messages-during-a-run), and gives everything printed meanwhile in one read. After a message, `Stopped waiting because the user sent a message; it comes next.` follows the line saying it still runs, and your message is in the same request.

So the model can wait on a build without a `sleep` command, which would need approval, and a busy command costs one read a minute instead of one each time it prints a line. The tool's description tells the model to use 60 while it waits on a long command, and a few seconds for a line it expects soon, such as a server saying it is ready. Waiting on a quiet shell again and again isn't taken for a [repeated call](../mechanisms.md); the run's turn and tool-call limits still apply.

### Watching a shell

When a watched shell ends, Zest tells the model how it ended in a `<zest-notice>` block: with the next request if a run is going, or by starting a new turn by itself if Zest is idle, in the terminal UI and with `--print`, which waits for every watched shell before it exits. Under `zest acp`, a notice waits for the next request of a run, since an editor starts every turn, so a watched shell never spends anything there by itself.

**When the news waits:**

| It comes | The model gets it |
|---|---|
| while `/compact` or `/review` works | in a turn that starts once that ends |
| while the list of `/sessions` or `/fork` is open | in a turn that starts once you close the list |
| during a turn that failed, or during anything you stopped | with your next message, or with `/retry` where Zest offers it, such as after an answer that broke off |
| once the conversation no longer fits the context window | in a turn that starts after `/compact`, or with your next message after you switched to another model with `/model` |
| once the run's limits are reached (below) | with your next message, or in a turn that starts when you raise that limit |

The terminal UI says so and why. After a turn that failed or that you stopped, no other command, such as `/undo`, `/compact` or a session in `/sessions` that can't be opened, starts a turn for the news, nor does later news.

**What it can cost:** these turns count toward the same `agent.max_turns`, `agent.max_tool_calls` and `agent.max_run_cost_usd` as your last message ([The limits of a run](config.md#the-limits-of-a-run)). Once they are at one of these limits (for tool calls, once a call wasn't run because of it), or stopped because the model kept repeating a tool call, no further turn starts. The terminal UI says which limit it is, once, and leaves the shells running. Your next message starts a new count; raising the limit in `/settings` or with `/reload` starts the turn at once, but news of a turn you stopped, or of one that failed, still waits for your next message then. `--print` ends with exit code 4.

**The exit code of `--print`** ([exit codes](commands.md#exit-codes)) covers all these turns:

- an action nobody could approve in any of them gives 3;
- a [`turn_end` hook](hooks.md#a-check-that-didnt-finish) that didn't finish counts only in the last round; one that still fails after it sent the model back 3 times is a final answer and ends the wait with 1;
- a signal while Zest waits gives 130.

**A shell that prints nothing:** Zest tells the model once after 2 minutes and again after each further 10 minutes (`shell.watch_notice_seconds` and `shell.watch_repeat_seconds`, which the `shell_watch` description states as set). The model can then check the shell, stop it, or stop watching it with `watch: false`, which leaves it running. `shell_stop` stops watching too. A watch that starts later counts the silence before it and sends nothing for the times already past: watched first after 5 quiet minutes, a shell has its next notice at 12. A shell nobody watches, such as a dev server, never wakes the model.

## Limits

- **Output:** each shell keeps its last 1 MiB of output, and lets go of it once the shell has ended and its output has been read. A read gives at most the last 32 KiB of what is new, half of `shell.max_output_bytes`, and starts with `[N bytes of older output left out: a read gives at most the last 32 KiB of new output]` when it leaves some out.
- **No time limit:** a background command isn't stopped by `shell.timeout_seconds`.
- **When the session ends**, Zest stops every background shell it started, the same way `shell_stop` does: when Zest exits, after `--print` finishes, when `/new`, `/sessions` or `/fork` switches sessions, and when the editor closes or deletes a session under `zest acp`. A `/reload` that changes a `shell.*` setting doesn't stop them: they keep running, `/shells` still lists them, and they stop with the session. It says how many were still running, such as `stopped 1 background shell`: on stderr as Zest exits, and under the new session's line after a switch. A stopped shell's output is gone with it. On Linux, a program a command detached with `setsid`, such as `redis-server --daemonize yes` or `pg_ctl start`, keeps running while any background shell still runs, and is stopped when the last one ends or the session ends. A second Ctrl+C while a run is stopping, or a second interrupt or SIGTERM to Zest, sends SIGKILL at once to every command and background shell still running, without the 2 seconds' grace, and exits. A shell Zest isn't allowed to stop, such as `sudo -n sleep 600`, is given up on after about 6 seconds: `shell_stop`, `/shells stop` and the session's end say that it still runs, name its processes and say how to end it yourself. The same goes for a part of a command, such as the `sudo` in `sudo -n sleep 600; echo done`: the rest stops, and `/shells` says what still runs.
- **After a crash**, Zest isn't there to stop them: a background shell keeps running. The next time Zest starts in the same folder, it looks through that folder's sessions for background commands still running: it counts one only when its session's lock is free, so a session open in another window keeps its commands, and when its process still has the start time recorded at launch, so a process number another program has taken since is never touched. The terminal UI names them and asks once whether to stop them (`Y`, SIGTERM then SIGKILL after 2 seconds) or leave them running (`N`). The question stays until you answer it: when the first run asks for an approval meanwhile, that prompt comes first and the question comes back after it. `--print` and `zest acp` stop nothing: they print one line naming them, on stderr or in the log, with how to stop them yourself (`kill -TERM -<process group>`). A session started with `--isolate` doesn't look for them. A session whose journal can't be read is skipped, with a line in the log. On a network filesystem, where the lock may not hold, a session open on another machine can look crashed.
- **Under `--isolate`**, a background command runs in a container of its own with the same settings as every other isolated command ([Container isolation](isolation.md)). `shell_stop`, `/shells stop` and the session's end remove the container, and when the shell has ended Zest checks the project's `.git` entries again, as after every isolated command.

## Where they show

- **The terminal UI:** the line above the input counts the running shells at its right, such as `1 shell` or `2 shells`. `/shells` lists them, each with its ID, whether it runs and for how long, or how it ended, and its command; `/shells stop <id>` stops one, both also during a run. Each call shows one line with its result, such as `↳ shell_output bg1, running, 2048 bytes`. Reads of the same shell in a row share one line, which changes in place as they come and counts them, such as `↳ shell_output bg1, running, 32768 bytes, read 7 times`; the next other line, or the end of the run, leaves it in the scrollback as it stands.
- **`--print`:** a background command's line is followed by `(in the background)`, and its result says `started in the background as bg1`.
- **JSON Lines and the journal:** a background command is `kind` `command` with `background: true`; `shell_output`, `shell_stop` and `shell_watch` are `kind` `shell` with `operation` (`output`, `stop`, or `watch` and `unwatch` for `shell_watch`) and `id` ([JSON Lines](jsonl.md), [the journal](journal.md)).
- **A [`before_tool` hook](hooks.md)** gets the same action.
