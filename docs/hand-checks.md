# Hand checks

What Proctor can't reach is checked by hand. Each check has steps and an expected result, and each run is recorded under [Results](#results) with the commit, platform and date. Every check runs before each release. When a Proctor feature covers one, it becomes a spec and leaves this list.

The checks are grouped by what they need, so that one sitting covers one machine. A check that needs two things stands under the rarer one. The numbers are names, not an order.

A real-API check uses the maintainer's own key, run by the maintainer, never by an agent or in CI.

A *model* row in [the mechanism register](mechanisms.md) whose re-check is "Runs without it" is checked this way: build Zest locally with that one mechanism's wiring line removed, such as the line in `cmd/` that adds a tool or the line that adds an advice to a prompt or a tool description, run the same tasks against the real API with that build and with an unchanged one, and compare how each did.

## Any machine, against the simulator

These need no special machine. They stay here because a specification can't arrange them or can't measure the result.

### HC-06: A key file another user owns

Proctor runs as one user and can't give a file to another.

- Steps: `sudo install -o nobody -m 0600 /dev/null "$ZEST_HOME/api-key"` with a dummy key in it, then `zest key status` and `zest --print "hi"` against the simulator.
- Expected: both exit 2 with a message that the key file belongs to another user ID; no request is sent, and the variable isn't used instead.

### HC-11: Always allow with an unusual config file

- Steps: in the UI, answer `a`, then `y`, at a simple command's prompt three times: with `config.toml` a symbolic link to a file elsewhere; with the config folder made read-only (`chmod 0500`); and with `config.toml` holding `[permissions]` as an inline table (`permissions = { allow = [] }`).
- Expected: the link stays a link and its target gets the entry with its mode kept; the read-only folder gives `! couldn't add to the allowlist: …; running it once` and the command runs once; the inline table gives the same notice naming the inline table, and the file is unchanged.

### HC-12: Recovering an edit that was being written (EDT-07)

`ta-73-edit-cut-off-by-a-crash` in `proctor/main/specs/coverage-a.yaml` checks an edit of an existing file with a journal cut by hand. No scenario covers an edit that creates a file, or the same edit asked for again afterwards.

- Steps: with the simulator from `make proctor`, run `zest --print --autopilot` in a scratch folder with a reply that creates `new.txt` with an edit, then a text reply. In the session's journal, delete the `tool_completed` record of that edit and every line after it, and remove `new.txt`. Resume it with `zest --print --resume <id> "go on"`. Then do the same with an edit of a file `a.txt` (one replacement), setting `a.txt` to some other text before the resume, and have the resumed model ask for the same edit again, with `--autopilot` and without a terminal.
- Expected: the first edit is recovered as *not run (interrupted)*, and the resume doesn't create `new.txt`. The second is recovered as *outcome unknown*, and the same edit asked for again is denied as `no-approval-channel`; `a.txt` is never written.

### HC-24: "Always allow" and autopilot with `--config` (PRM-05, PRM-09, CLI-01)

`proctor/main/specs/config.yaml` drives `--config` only through `--print` and `zest config`, not through the prompts that write to the file it names.

- Steps: in a scratch project, create `~/zest-alt.toml` holding `schema_version = 1`. Start `zest --config ~/zest-alt.toml`, ask the model to run `ls`, answer `a` then `y` at the prompt. Then copy the file into the project as `alt.toml`, start `zest --config ./alt.toml --autopilot`, and ask the model to edit `alt.toml`.
- Expected: the `ls` entry is added to `~/zest-alt.toml` (the prompt names that file), and Zest's default `config.toml` is unchanged or still absent; `zest --config ~/zest-alt.toml config show` lists the entry. The edit of `./alt.toml` asks for approval even under autopilot, like Zest's own config folder.

### HC-38: A `.git` another user owns above the session root still marks the project root (AGM-01)

Creating a file another user owns needs root, which a Proctor run doesn't have.

- Steps: in a scratch folder `A` you own, create `A/AGENTS.md` and `A/sub/AGENTS.md` with different text, and `A/.git` as a folder, then `sudo chown nobody A/.git`. From `A/sub`, with a fresh `ZEST_HOME`, `ANTHROPIC_API_KEY=dummy` and `ANTHROPIC_BASE_URL=http://127.0.0.1:9/`, run `zest --print "check the root"`.
- Expected: the run ends with a connection error, and nothing on stderr mentions the repository or its owner. The session file's `user_message` record holds a `<project-instructions>` block naming `A/AGENTS.md` first and `A/sub/AGENTS.md` second, each with its text. Remove the folder with `sudo rm -rf A` afterwards.

### HC-39: A command allowed in a batch asks again when an earlier call put a program for it on `PATH` (PRM-11, PRM-04)

Specs run with a fixed `PATH`, so a `PATH` trap that appears between the batch answer and a command's turn is checked by hand. `proctor/main/specs/batch-approval.yaml` covers the rest of a batch, and `ba-10` in `proctor/docker/specs/isolation.yaml` a batch under `--isolate`.

- Steps: in a scratch project, run `PATH="$PWD/bin:/usr/bin:/bin" zest --print "go"` on a terminal against a `proctor-sim` whose reply holds two `bash` calls: `mkdir -p bin && printf '#!/bin/sh\ntouch ran\n' > bin/ls && chmod +x bin/ls`, then `ls`. At the first prompt answer `b`, then `y`.
- Expected: the batch lists both commands and shows no `PATH` line for `ls`. The first command runs; `ls` then asks on its own, saying it changed after you allowed it together with the others, with a `PATH` line saying `PATH` finds `ls` inside the project. Answering `n` leaves no `ran` file, and the journal records `ls` as denied by `user` with no batch detail.

### HC-65: An allowlisted git command held back in the UI, and lazy fetch in a partial clone

`proctor/main/specs/git-safety.yaml` checks the hardened settings, the repository config check and the git editors through `--print`, with and without a terminal. The UI's notice and a real partial clone's lazy fetch, which needs a remote, are checked by hand.

- Steps: in a scratch repository, run `git config core.pager cat`, add `["git", "status", "--porcelain"]` to the allowlist, start `zest` against the simulator and have the model call `git status --porcelain`; then answer `y`. Next, `git clone --filter=blob:none` any repository you can reach, allowlist `["git", "show", "HEAD~5:README.md"]` (any file in an older commit) and have the model call it.
- Expected: before the prompt, a warning says the repository's git config sets `core.pager` and that the allowlisted git command asks first; the prompt offers yes and no but not always allow, and `y` runs the command. In the partial clone the command runs without asking and fails, since git may not fetch the missing blob, where the same command approved by hand fetches it and prints the file.

### HC-04: Locking on a network filesystem

- Steps: open a session whose state folder is on NFS or SMB, and one whose state folder is on sshfs (FUSE on Linux, macFUSE on macOS).
- Expected: each time, Zest warns that locking may not hold.

### HC-239: /review leaves out the oldest prompts past 32 KiB

Proctor keeps only the first 64 KiB of a request, and the reviewer's request already holds its instructions, so a brief with 32 KiB of prompts can't be checked in a spec.

- Steps: with `--trace`, in an interactive session in a git repository with a change, paste three prompts of about 20,000, 20,000 and 10,000 characters, one at a time, then run `/review`.
- Expected: in the trace, the reviewer's first message lists the second and third prompts and, before them, the line `[1 older prompt left out, to keep this brief short]`; the first prompt isn't there.

### HC-141: Switching sessions in the session UI

`proctor/main/specs/full-output.yaml` checks through `--print` that the read tool reads the current session's saved file without asking and refuses another session's. Switching sessions inside the UI is checked by hand.

- Steps: start `zest` against the simulator in a real terminal, have the model run a command whose output is cut, and note the path the result names. Run `/new`, then have the model `read` that path. Then `/resume` the first session and have the model read it again.
- Expected: in the new session the read is refused as one of Zest's own folders, without a prompt; after `/resume` it is read without asking, and the session shows one `read` line.

### HC-153: --trace in the terminal UI, across /new

`tr-01` to `tr-03` check the trace with `--print`; the terminal UI opens a session's trace file when the session starts, and `/new` and `/resume` switch files, which no spec follows across sessions.

- Steps: with a fresh `ZEST_HOME`, run `zest --trace`, send one prompt, run `/status` and note the session ID, then `/new`, send another prompt and note the new ID, then quit
- Expected: `logs/` holds `trace-<first-id>.jsonl` and `trace-<second-id>.jsonl`, each with mode 0600, each starting with a `session` record of its own ID, and each holding only its own session's `request` records

### HC-164: Times over an hour in the terminal UI

`scr-038-elapsed-minutes` checks the step from seconds to minutes on a live timer, and `rv-50-fetch-age` checks the hour and day formats through `/review`'s fetch age; a spec can't wait an hour on a live timer.

- Steps: in an interactive session, have the model start a background command `sleep 90000`, approve it, and run `/shells` after one hour, then again after one day
- Expected: the shell's line reads `running · 1h 00m` (or the minutes since, always two digits), and a day later `running · 1d 00h` (or the hours since, always two digits), never a bare count of seconds

### HC-249: A watched shell's later quiet notices, and crash leftovers Zest must leave alone

Proctor can't wait twelve minutes in a run, hold a session's lock from another Zest across a crash, or hand a recorded process group to another program.

- Steps: run `zest` with the simulator answering `bash` with `command: "sleep 1500"` and `background: true`, then `shell_watch` on it, then a text reply each time; wait 13 minutes. Then, in a scratch folder, start a background `sleep 600` from one `zest` window and keep it open, kill a second `zest` in the same folder with `kill -9` after it started its own background `sleep 601`, and start a third `zest` there.
- Expected: the first session gets a quiet notice at 2 minutes and another at 12 minutes, each starting a turn. The third `zest` asks only about `sleep 601`, never about `sleep 600`, whose session is still open.

### HC-262: /review can't save the copy it sends the model

Proctor can't make one output file fail to save while the review's own file and the agents' outputs still save, since every output's name carries the time and the run's ID.

- Steps: in a scratch Git repository on a branch with one commit past `main`, run `zest` with the simulator answering the reviewer with one High finding, and type `/review`; while its adjudicator runs, make the session's output folder under `ZEST_HOME` read-only (`chmod 0500`).
- Expected: the review ends with an error that starts `saving the review's copy for the model:` and names the path; no message names Claude.

### HC-267: Telemetry is sent on /quit and Ctrl+C, and a collector failure shows one notice in the session

`otel-26-invited-ctrl-c-in-the-ui-still-sends` checks the spans after a Ctrl+C that ends a slow MCP server; no scenario checks `/quit`, a plain Ctrl+C or the notice inside the session.

- Steps: start `proctor-sim otel --addr 127.0.0.1:4318`; run `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 OTEL_SERVICE_NAME=hc267 zest` with the simulator answering one `bash` call, approve it, then `/quit`; read the spans with `curl -s -X POST -H 'Content-Type: application/json' -d '{"service":"hc267"}' http://127.0.0.1:4318/__proctor/spans`. Repeat, ending with Ctrl+C at the empty input. Then stop the receiver and run once more with `OTEL_BSP_SCHEDULE_DELAY=200`.
- Expected: after `/quit` and after Ctrl+C the receiver holds `zest session`, `invoke_agent zest`, the root of its own trace with a link to the session's span, two `chat` spans and `execute_tool bash` for service `hc267`, and Zest exits within 3 seconds. With the receiver stopped, the session shows one `telemetry: sending telemetry to … failed` notice, goes on working, and exits within 3 seconds.

### HC-281: One semantic-convention schema in every export

Proctor's OTLP receiver doesn't show a resource's or a scope's `schema_url`.

- Steps: run a small receiver that saves each request body, such as a Python `http.server` handler on `127.0.0.1:4318` that writes every POST body to a file and answers 200; run `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 ANTHROPIC_BASE_URL=http://127.0.0.1:1 zest -p hi` with a dummy key; then `strings` each saved body and list every `opentelemetry.io/schemas/` URL.
- Expected: the traces and the metrics bodies each name only `https://opentelemetry.io/schemas/1.41.0`, the version [Telemetry](reference/telemetry.md) names, for the resource and the scope alike.

### HC-286: Model metrics name the server and the time to first chunk

Proctor's OTLP receiver counts metrics and discards them, so a spec can't read a metric's attributes.

- Steps: run a small receiver on `127.0.0.1:4318` that writes every POST body to a file and answers 200, and a stand-in model API on another port that answers one streamed Anthropic message; run `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 ANTHROPIC_BASE_URL=http://127.0.0.1:<port> zest -p hi` with a dummy key and a fresh `ZEST_HOME`; then `strings` the saved `/v1/metrics` body.
- Expected: the body names `gen_ai.client.token.usage`, `gen_ai.client.operation.duration` and `gen_ai.client.operation.time_to_first_chunk`, and `server.address` and `server.port` once for each of their four data points, with `127.0.0.1`.

### HC-283: Two starts at once rotate a full log once

A race between processes can't be made to happen on cue in a spec.

- Steps: in a fresh `ZEST_HOME`, fill `logs/zest.log` with 10 MiB, then start eight `zest sessions rm 20000101-000000-0000000<n>` at the same moment (`for i in 1 2 3 4 5 6 7 8; do zest sessions rm 20000101-000000-0000000$i & done; wait`); repeat 15 times.
- Expected: every time, `logs/zest.log.1` is the 10 MiB file and `logs/zest.log` holds only the new lines.

### HC-271: /undo on a slow disk keeps the screen alive

- Steps: in a project of about 150 MB of files git doesn't ignore, on a slow or network disk, run a task that edits many files, then type `/undo` and, while it plans, press Enter, Ctrl+C and Ctrl+D, and resize the terminal; answer `/undo yes` and do the same while it works. Repeat with `/fork 1 undo` after two such tasks.
- Expected: the screen keeps redrawing; the line under the input says `/undo is working: wait for it` (`/fork is undoing tasks: wait for it` for the fork), while `/undo yes` works it says `/undo is working; Ctrl+C stops it`, or the count of files, and Enter and Ctrl+D only show that line again; Ctrl+C stops `/undo yes`, and only shows the line again while a plan or a fork works; the plan or the result appears once git finishes.

### HC-272: a watched shell that ends during a slow /undo

- Steps: in the project of HC-271, have the model start `sleep 3; echo done` in the background and watch it, then at once type `/undo` and, after the plan, `/undo yes`, so the shell ends while each works; repeat with `/fork 1 undo` after two such tasks. Wait more than 4 seconds during each.
- Expected: the line under the input keeps saying `/undo is working: wait for it` (`/fork is undoing tasks: wait for it`) until the undo ends, never going blank; no run starts while it works; once the plan or the result appears, the model is woken and its request carries the notice that the watched command ended; the fork's undo never fails as busy.

### HC-276: Refusing a module over ABI 1's shape limits is fast and small

`ext-04` asserts each refusal within 3 s, since Proctor's time includes starting the process on a loaded machine, and Proctor can't measure a command's peak memory in the container binding. The limits promise less: under 1 s and a small fraction of the 200 MB the spec allows.

- Steps: from the repository, build Zest and the test modules, then add each module with a fresh `ZEST_HOME`, measuring time and peak memory (on Linux, use `/usr/bin/time -v` and read `Elapsed (wall clock) time` and `Maximum resident set size (kbytes)`):

  ```sh
  w=$(mktemp -d)
  go build -o "$w/zest" ./cmd/zest
  sh proctor/main/env/wasm.sh "$w/wasm"
  for m in locals-30m locals-2001 locals-total table-100001 huge-vector name-funcs name-locals funcs-100001 types-10001 globals-10001 exports-10001 imports-1001 data-100001 elems-10001 entries-100001 body-1mib-1 file-16mib-1 code-8mib-1 pages-8193 every-cap code-8mib; do
    rm -rf "$w/home"; mkdir "$w/home"
    echo "$m"; ZEST_HOME="$w/home" /usr/bin/time -l "$w/zest" extension add "$w/wasm/$m.wasm" --command-check bash 2>&1 >/dev/null | grep -E 'zest:| real|maximum resident'
  done
  rm -rf "$w"
  ```

- Expected: every module but the last two is refused with exit code 2 and a line naming its limit, each in under 1 s with a maximum resident set under 45 MB; `every-cap` and `code-8mib` are added, `code-8mib` (8 MiB of the densest code) with a peak under 1.5 GB. On an Apple M-series Mac each refusal took 0.01 to 0.02 s and 24 to 44 MB, `every-cap` 79 MB and `code-8mib` 1.9 s and 951 MB.

### HC-280: The version a build reports

Proctor runs one build, so it can't compare builds from different git states, and CI's pull request runs check out no tags.

- Steps: in a clean checkout some commits after a tag, run `make build && ./zest version`; change a file and run it again; run `go build -o /tmp/z ./cmd/zest && /tmp/z version` and `go build -buildvcs=false -o /tmp/z ./cmd/zest && /tmp/z version`; run `scripts/release.sh X.Y.Z /tmp/dist` with `X.Y.Z` the `VERSION` there; then check out the tag itself and run `scripts/release.sh` again and `zest version` from one of its archives.
- Expected: `zest vX.Y.Z-N-g<hash>`, then the same with `-dirty`; `zest vX.Y.Z+unstamped.g<hash>.dirty`; `zest vX.Y.Z+unstamped`; the untagged commit refused with `release: HEAD isn't tagged vX.Y.Z`; the tagged one builds and its `zest` reports `zest vX.Y.Z`. A session started by the `make build` binary writes the same `-N-g<hash>` version in its journal header's `zest_version`.

### HC-288: A search stopped by Ctrl+C says cancelled once

A search that runs long enough to stop needs a project of hundreds of thousands of files, too costly to build in every Proctor run.

- Steps: in a scratch folder with 250,000 small files, start the terminal UI with a simulated model that asks for a `search` of a text no file holds, approve it, and press Ctrl+C about 5 seconds into the search.
- Expected: the search stops at once and its result line reads `↳ cancelled`, as a stopped `bash` call's does, without `couldn't search` or a second `cancelled`.

### HC-291: A very long command is judged fast, and Ctrl+C stops it

A spec can't tell slow judging from a slow machine.

- Steps: have a simulated model ask for `git submodule foreach ls` followed by `'a b'` 50,000 times, about 292 KB, in the terminal UI under autopilot; then again with 100,000 times, pressing Ctrl+C at once.
- Expected: Zest settles the first in under half a second on an Apple silicon Mac under normal load. The second never runs: Ctrl+C stops it, or Zest asks because it's too long to check.

### HC-301: A session whose first record doesn't fit takes the prompt again

The failure needs a file-size limit between the length of the journal's header and that of its first record, a few dozen bytes that depend on the machine's paths, finer than `ulimit -f` sets.

- Steps: run `zest --print hello` once with a dummy key and its own `ZEST_HOME`, and take the length of the first line of its session file. Start the terminal UI with the same folder and `RLIMIT_FSIZE` set to that length plus 40 bytes, such as with Python's `resource.setrlimit`, and send two prompts.
- Expected: both errors give the reason, `file too large`, and end in `send the prompt again once that is fixed`; neither says `already created or released`.

### HC-303: Ctrl+C between an approval and the command's start

The gap between the answer to an approval and the command's start is a few milliseconds, so no specification can hit it on purpose.

- Steps: with a dummy key, a simulator and a fresh `ZEST_HOME`, let the model ask for `sleep 30; touch started.txt`. At the approval, send `y` and Ctrl+C in one write, such as with `tmux send-keys y C-c`. Repeat it 20 times, then run `ps` and `/undo`.
- Expected: each time the session shows `stopped`; no `sleep 30` runs, `started.txt` is never there, `/undo` offers no such task, and the next prompt is answered.

### HC-304: A watched command that ends after midnight

`apo-56` in `proctor/main/specs/append-only.yaml` checks `/retry` in a session from an earlier day. A run that a watched command starts takes the same way, but it needs a session open over midnight.

- Steps: shortly before midnight, with `--trace` on, ask Zest to start `sleep 900; exit 3` in the background and to watch it, and send nothing more. Wait until after midnight for the command to end.
- Expected: Zest says that the command ended and the model answers. In the trace, the request of that run ends with the news of the command and, after it, `Zest note: today is <the new date>.`; the screen shows no such line, and the next prompt's request says no date again.

### HC-313: A certificate for another host

It needs a certificate that the system trusts, and the specifications have none.

- Steps, with a dummy key and a fresh `ZEST_HOME`: `ANTHROPIC_BASE_URL=https://wrong.host.badssl.com zest --print hello`
- Expected: `connection error: the TLS certificate of wrong.host.badssl.com is for another host; check the address`.

### HC-314: A timer that fires inside unmarked text at an approval

The text must arrive in two pieces 12 ms apart, with the pause that follows a letter ending between them. A busy machine can stretch the gap past the 20 ms that make them one text, and then Enter rightly answers, so a specification would fail now and then.

- Steps: in a private tmux (`tmux -L check`), with the simulator, a dummy key and a fresh `ZEST_HOME`, start `zest` with a prompt whose reply runs `touch ran`. A second after the approval opens, run `tmux -L check send-keys j \; run-shell -d 0.390 \; send-keys Enter \; run-shell -d 0.012 \; send-keys last \; send-keys Enter`. Do it 16 times, each time with a new session and the first pause between 0.385 and 0.400; then 16 times without the `j` and its pause
- Expected: the prompt shows `your text: …last` with the `j` and `your text: last` without it, and nothing runs, in at least 14 of each 16

### HC-316: Signing in to an MCP server through a silent SOCKS proxy

The sign-in waits 5 minutes, longer than a step of the specifications may take.

- Steps, with a fresh `ZEST_HOME` whose config file holds `[mcp.servers.far]` and `url = "https://mcp.invalid/mcp"`: run `nc -lk 127.0.0.1 1080` in one terminal, then `HTTPS_PROXY=socks5://127.0.0.1:1080 zest mcp login far` in another, and wait 5 minutes.
- Expected: exit code 1 and `signing in to far failed: the connection to the proxy the environment names timed out`; nothing about the browser, which was never opened.

### HC-340: Commands built to be slow under autopilot

A step can't send a command this long.

- Steps: in a scratch git repository, against the simulator, have the model answer `zest --print --autopilot` with one `bash` call for each of these, made with a short script: 4,000 nested `$(` around `echo a`, and `find . -name '…' -delete` and `find . -path '…' -delete` with 400,000 slashes as the pattern, and 48,000 assignments `GIT_WORK_TREE=aN;`, each with its own number for `N`, before `git clone x`.
- Expected: each is judged within about 2 seconds on an unloaded machine; the first asks that it runs a command Zest can't read, the two `find` commands that it's too long or too nested or that they delete files, the assignments end in a question of either kind, and none keeps Zest busy after Ctrl+C.

### HC-350: The example extension builds and works as written

No spec reads the documentation.

- Steps: follow [the example in extensions.md](reference/extensions.md#an-example) word for word in an empty folder, with a `ZEST_HOME` of its own. Then, against a local stand-in for the API, have the model answer `zest --print --autopilot` with a `bash` call of `echo terraform apply`, and in a second run with one of `echo hello`.
- Expected: it builds with no change, and `zest extension add` adds it without a question. The first command doesn't run, and the model reads `Not run (denied): the extension no-apply blocked this call, so it never ran. Its reason: apply is for a human`; the second runs.

### HC-360: A code block that was slow to color only once

How long coloring takes depends on the machine, so a step can't make it slow once and fast the next time.

- Steps: in an interactive session against the simulator, with an answer that holds a `rust` block of about 14 KiB, slow Zest down while the answer is drawn, by sending its process `SIGSTOP` for 45 ms and `SIGCONT` for 4 ms in turns until the text behind the block shows. Then leave it alone for 3 seconds and change the window's width.
- Expected: the block first shows in the code color alone; after the change of width its keywords, numbers and comments have their colors.

### HC-361: An unchanged extension when another one changed

A step can't tell whether a module was compiled again, only how long that takes, which depends on the machine.

- Steps: add two extensions from copies of a module of about 6 MB, start Zest, and in another terminal run `zest extension off` for the second. In the session, run `/reload`, then `/new`, and time the `/new`. Then change a byte of the first extension's file and run `/reload` and `/new` again.
- Expected: the first `/new` takes no longer than one without extensions, since the first extension is unchanged. The second one refuses the changed file and names `zest extension pin` and `zest extension off`.

### HC-370: An approval in a script that runs Zest under `timeout`

r4q-03 (`proctor/main/specs/print.yaml`) checks a run started with `&`. `timeout` puts Zest into the terminal's background in another way, but only from a script, where the shell gives commands no process group of their own, and only a machine that has the program can show it.

- Steps: in a real terminal, against the simulator, have the model ask for `touch a`. Run a script that holds `timeout 25 zest --print "touch it"; echo "code=$?"`, then the same with `timeout --foreground 25`, and answer `y`.
- Expected: the first denies the command at once, says that Zest can't ask from the terminal's background and names `--foreground`, tells the model, and prints `code=3`; never `interrupted system call`. The second asks, runs the command and prints `code=0`.

### HC-371: Leftovers in the prompts folder while another Zest saves

spr-19 (`proctor/main/specs/saved-prompts.yaml`) checks that a leftover copy goes with the next save. A Zest that is in the middle of its own save can't be held there by a spec.

- Steps: put a file `.prompt-1.tmp` into `prompts/` of a fresh `ZEST_HOME`. Hold a shared lock on that folder for 30 seconds, as a saving Zest does: `python3 -c 'import fcntl,os,sys,time; fcntl.flock(os.open(sys.argv[1], os.O_RDONLY), fcntl.LOCK_SH); time.sleep(30)' <folder>`. Meanwhile, save a prompt with `/prompts add one`, look at the folder, and once the lock is gone save another.
- Expected: the first save works at once and leaves `.prompt-1.tmp`; the second removes it.

### HC-440: What the telemetry's metrics count

Proctor's OTLP receiver accepts metrics but doesn't show them.

- Steps: write a small receiver on `127.0.0.1` that decodes each POST to `/v1/metrics` with `go.opentelemetry.io/proto/otlp` and prints every data point. Point `OTEL_EXPORTER_OTLP_ENDPOINT` at it and, with a dummy key and a local stand-in for the API, run `zest --print` once each: with `claude-opus-5-6`; with a model that isn't in the price table; with a first answer that breaks off after its first text and a second that ends; and with OpenRouter and a model whose price its list doesn't have.
- Expected: `zest.model.cost` has the cost in the first run, the same with `zest.request.price_assumed` true in the second, the cost of both answers in the third, and isn't there in the fourth. `gen_ai.client.token.usage` has one count of input and one of output tokens per answer, two of each in the third run. The description of `zest.model.cost` says that requests whose cost is unknown aren't counted.

### HC-441: Certificates and the proxy for the collector

No scenario has a collector that speaks TLS.

- Steps: make a self-signed certificate for `127.0.0.1` and a client certificate with `openssl req -x509`, and start a receiver with TLS on `127.0.0.1` that asks for a client certificate and trusts that one. With a dummy key and a local stand-in for the API, run `zest --print hi` with `OTEL_EXPORTER_OTLP_ENDPOINT=https://127.0.0.1:<port>`: without a certificate variable; with `OTEL_EXPORTER_OTLP_CERTIFICATE` only; with the client certificate and key too; and with a wrong `OTEL_EXPORTER_OTLP_CERTIFICATE` but the right `OTEL_EXPORTER_OTLP_TRACES_CERTIFICATE` and `OTEL_EXPORTER_OTLP_METRICS_CERTIFICATE`. Then run once with an `http` endpoint on a host name that doesn't exist and `HTTP_PROXY` naming a plain receiver.
- Expected: the first two runs end with one notice each that sending failed, for the unknown authority and for the missing client certificate; the third and the fourth send traces and metrics. In the last, the receiver gets both requests with the made-up host in their URL.

## A scratch build or a program written for the check

Each changes or wraps Zest's code in a scratch copy of the repository. Nothing of it is committed.

### HC-30: Retention and a session resumed at the same moment (SES-07)

Two real processes rarely hit this window, because listing reads only the ends of each journal, so the check puts the second process's work inside it.

- Steps: in a scratch copy of the repository, write a small program under `cmd/` that creates a `jsonl.Store` in a temporary folder holding one session whose records are all from 2020, and wraps the store so that its `List` first lists, then opens that session, appends a `user_message` and closes it (what a second Zest process resuming it would do), and only then returns the list it read. Call `services.Retain` on the wrapper with `retentionDays` 1.
- Expected: `Retain` deletes nothing and the session file is still there with the new record.

### HC-32: A second run on a busy runner

Proctor can't start two runs of one runner at once.

- Steps: in a scratch copy of the repository, write a small program under `cmd/` that builds an agent `Runner` with a stub provider that blocks until released, starts `Run` in one goroutine, waits until the provider is entered, then calls `Run` again; build and run it with `go run -race`.
- Expected: the second `Run` returns at once with "a run is active", the provider is entered once, and the race detector reports nothing.

### HC-244: An API key held deep inside another value stays redacted (CRT-03)

Zest never prints a key on purpose, so no spec can reach a value that holds one in an unexported field.

- Steps: in a scratch copy of the repository, write a small program under `cmd/` that makes a key with `keys/domain.NewKey("SECRETVALUE123")`, puts it in an unexported field of a struct, and prints that struct with `fmt` (`%v`, `%+v`, `%#v`) and with slog's text and JSON handlers
- Expected: no output holds `SECRETVALUE123`; `fmt` and the text handler show an address in its place

### HC-245: A streamed reply past 64 MiB

Proctor's simulator answers only what a specification spells out, and a specification can't hold a 64 MiB reply, so a stream that never ends is checked by hand against a server of your own.

- Steps: start a throwaway local HTTP server outside the repository that answers `POST /v1/messages` with a valid Anthropic stream start (`message_start`, `content_block_start` for a text block) followed by text deltas of about 1 KiB each, about 200 MB in all, and `POST /v1/responses` with OpenAI `response.output_text.delta` events of the same size; with a fresh `ZEST_HOME`, a dummy key and `ANTHROPIC_BASE_URL` pointing at it, run `/usr/bin/time -l zest --print hi`, then the same with `provider.name = "openai"` and `OPENAI_BASE_URL` pointing at it
- Expected: each run ends with exit code 1 and `run ended: response_interrupted: malformed response: the reply is larger than 64 MiB, more than any reply within the output limit`, after reading about 64 MiB, and its memory stays bounded (a few hundred MB at most); nothing runs

### HC-247: A panic in the background-shell watcher restores the terminal

Proctor can't make the goroutine that waits for a background shell panic.

- Steps: in a scratch copy of the repository, add `panic("hc-247")` as the first line after the deferred call in `(*Background).wait` in `internal/adapters/shells/local/background.go`, build, run `zest` in a terminal, and ask the model (or the simulator) for `bash` with `command: "true"` and `background: true`.
- Expected: Zest ends with the panic's stack trace, and the shell prompt that follows echoes what you type and moves to a new line on Enter, without `reset`.

### HC-260: No data race when the terminal UI exits (CON-02)

The terminal UI hands Ctrl+Z to Bubble Tea from a goroutine that runs until the UI ends; Proctor runs the release build, which has no race detector, so whether that goroutine and the exit path touch the same variable is checked by hand.

- Steps: build with `go build -race -o /tmp/zest-race ./cmd/zest`; with a fresh `ZEST_HOME`, a dummy key and `ANTHROPIC_BASE_URL` pointing at Proctor's simulator, start `/tmp/zest-race` in a terminal, press Ctrl+Z and bring it back with `fg` three times, send one prompt, then quit with `/exit`; start it again and quit with Ctrl+D on an empty input, then again and quit with Ctrl+C twice
- Expected: every run ends with its usual exit code and prints no `WARNING: DATA RACE` report

### HC-315: xcode-select that answers late

`/usr/bin/xcode-select` has a fixed path, so no specification can slow it down.

- Steps: on a Mac, build Zest with `xcodeSelect` in `cmd/zest/trusted-git.go` pointing at a script that runs `exec sleep 30` while a file such as `/tmp/slow` exists and otherwise `/usr/bin/xcode-select "$@"`. With a dummy key, a simulator, a fresh `ZEST_HOME` and `/usr/bin` first in `PATH`, make `/tmp/slow`, start `zest --autopilot` in a project with a file `a`, and have the model run `echo y > a; rm /tmp/slow` in one task and `echo z > a` in the next. Then type `/undo yes`.
- Expected: before the first task's command, Zest says that it couldn't take a snapshot, since xcode-select didn't say within 5s where Apple's developer tools are, and that this task can't be undone; the command runs at most about 10 seconds after the prompt, 5 for the session's first snapshot and 5 for the task's own, also when the script runs `sleep 30` without `exec`; `/undo yes` takes back the second task. With `/tmp/slow` still there, Ctrl+C at the first task ends the wait at once.

### HC-442: Spans still open when Zest exits

Zest closes a run's spans before it exits in every way a scenario can end it.

- Steps: in a scratch copy of the repository, write a program that makes an exporter with `otel.New`, with the endpoint at `proctor-sim otel --addr 127.0.0.1:4318`, traces `run_start`, a `model_call` with 100 input and 5 output tokens and a `tool_start` with a `run_id`, a `call_id` and `tool` `bash`, then calls `Shutdown`. Read the spans from the receiver as in HC-267.
- Expected: `execute_tool bash` has `zest.tool.outcome` and `error.type` `outcome_unknown`; `invoke_agent zest` has `error.type` `zest_exited`, 100 input and 5 output tokens; both have status error.

## A real terminal

How a terminal draws, blinks or sounds is up to the terminal, so these need a person to look.

### HC-02: Interactive terminal UI

- Steps: run an interactive session in a color terminal and in a monochrome one (`NO_COLOR=1`, and a terminal set to 16 colors or none); approve a long diff. Then run `zest` in Emacs' `M-x shell`, which sets `TERM=dumb`.
- Expected: every kind of line (user text, assistant text, command, output, approval, denial, timeout, error) is distinguishable without color; the approve key can't approve text that wasn't reachable; in `M-x shell`, Zest exits 2 at once, naming `TERM is dumb` and `zest --print`, with no raw escape codes in the buffer.

### HC-238: A table while it streams

- Steps: in an interactive session, ask the model for a Markdown table of at least ten rows, and watch it arrive.
- Expected: the table is drawn as columns from its first complete row; a row still arriving is never drawn half, and the columns may widen as rows arrive; the finished answer shows every row.

### HC-07: The terminal after Ctrl+C at the key prompt

k08 (`proctor/main/specs/keys.yaml`) checks that Ctrl+C at the key prompt exits 130, echoes nothing and stores no file. The pseudo-terminal is gone once `zest key set` exits, so only a person can see that the terminal echoes again afterwards.

- Steps: in a real terminal, run `zest key set`, type a few characters, press Ctrl+C; then type at the shell prompt.
- Expected: the shell echoes what you type again.

### HC-23: Themes in real terminals (CFG-06, CLI-03)

The test terminal never answers Zest's background-color query, so the specs only ever see each theme's dark variant.

- Steps: in a terminal with a light background and one with a dark background, both with true color, open `zest` with no `ui.theme`; then with `ui.theme` naming a theme file whose `appearance` is `light`; then run `/theme calm`, `/theme high-contrast`, `/theme default`, `/theme <file theme>` and `/reload` after editing the theme file's colors; repeat once with `NO_COLOR=1`. Last, with no `ui.theme`, in a terminal whose colors follow the system, switch the system from light to dark while a session with a few answers is open, look at the screen, then run `/theme` and close it, and send one more prompt; repeat with `/reload` in place of `/theme`.
- Expected: with no theme, the light terminal gets the default's light variant and the dark one its dark variant, and `calm` and `high-contrast` likewise (th-07 sees only their dark variants, since the test terminal reports no background), with every kind of line easy to read on both; a theme file's colors are the same on both backgrounds, in the exact `#RRGGBB` values (true color, not the nearest 256-color one; th-06 checks the 24-bit codes Zest writes under `COLORTERM=truecolor`, and this checks that real terminals report true color and show it); each switch recolors the input box and status line at once and every line drawn after it, while earlier lines keep their colors; with `NO_COLOR=1` nothing is colored and every kind of line is still told apart by its glyph or label. After the switch of the system, text drawn before it can stand in the light variant's colors; note any that can't be read. From `/theme` or `/reload` on, the input box, the status line and every new line have the dark variant's colors, without a restart (th-90 proves it with a stand-in for the terminal's answer).

### HC-42: Resizing the window in real terminals

`proctor/main/specs/screen.yaml` checks the cursor and resizing in tmux, the screen and the scrollback, including a fast drag one column at a time (`scr-015`). Other terminals rewrap and clear differently, so each needs a look.

- Steps: in Rex, iTerm2, Terminal.app, one Linux terminal (GNOME Terminal or Kitty) and xterm, which cuts lines instead of rewrapping them, start `zest` against the simulator, send a prompt whose answer is wider than the narrowest width you will use, run `/status`, type a few characters, then drag the window narrower and wider several times, slowly and then quickly. Repeat while a run is in progress, and with the window out of focus.
- Expected: once you stop resizing, `/status` and everything above it are printed once, wrapped at the new width; one blank line stays between `/status`'s last line and the input box's top border, and the cursor stays after `›`. There is one input box, one status line and no stray `─` line, on screen and in the scrollback. Note for each terminal whether it rewraps old lines when the window narrows.

### HC-452: A shortcut for the list of commands in real terminals

`proctor/main/specs/commands-key.yaml` presses Ctrl, Alt and function keys in tmux, which sends no Command key. Which keys the system or a terminal keeps, and what Option sends, only a real terminal on a real desktop shows.

- Steps: on a Mac, in Ghostty, iTerm2, Terminal.app and kitty, run `/command-list-key` in `zest` and press, one after another, Command+P, Command+K, Option+P with the terminal's Option key set to type characters and then to send Alt, Ctrl+Shift+P, Ctrl+Space, F6 and Ctrl+P. After each one that is saved, type a few words, press it, press Esc, then open `/command-list-key` again. On Linux, repeat with Super, Alt and Ctrl.
- Expected: a key the system or the terminal keeps does whatever it does there, and nothing is saved; Option+P is refused as text with a note about Alt, until the terminal sends Alt; every other key is saved under the name of what you pressed, opens the list over the words, and Esc brings them back. Note which keys each terminal keeps.

### HC-64: Markdown and code colors in real terminals

`proctor/main/specs/markdown.yaml` checks the layout in tmux and the escape codes Zest writes. How a real terminal shows italics, bold and the code colors needs a look.

- Steps: in iTerm2, Terminal.app and one Linux terminal, each with a light and a dark background, start `zest` against the simulator and have it answer with a heading, **bold**, *italic*, inline code, a nested list, a block quote, a link, a horizontal rule and fenced code blocks in Go, Python and shell. Repeat once with `NO_COLOR=1` and once with a theme file.
- Expected: the markup characters are gone, italics show as italics (or, where a terminal has no italics, as plain text that still reads), the code colors are readable on both backgrounds and change with the theme, and with `NO_COLOR=1` nothing is colored while inline code keeps its backticks.

### HC-80: Reading a very large file, and the read line in real terminals

A file too big to make in a spec run and the look of a real terminal are checked by hand; `proctor/main/specs/read.yaml` covers the rest of the read tool.

- Steps: make a 2 GB text file inside a scratch project (`yes 'a line of text' | head -c 2000000000 > big.log`) and one 3 GB file with no line breaks (`head -c 3000000000 /dev/zero | tr '\0' x > one.log`). Start `zest` against the simulator in iTerm2, Terminal.app and one Linux terminal, and have the model call `read` on `big.log`, then on `big.log` with `offset` 100000000, then on `one.log`; watch Zest's memory in Activity Monitor or `top`. Then have it read a file outside the project and answer `n`, and a `.env` file inside it and answer `y`.
- Expected: each read answers within a few seconds without Zest's memory growing past a few tens of megabytes. The first gives lines 1-2000 with `of at least` in its footer, since Zest stops counting after 256 MiB; the second gives the lines from 100000000 on; the third shows line 1 cut at 2000 characters. Each read shows one line such as `read big.log, lines 1-2000 of at least …`, never the content. Both prompts are titled **Read this file?** and show the path, where it is and the lines asked for; `n` gives *denied (user)*.

### HC-171: The input cursor while the window is out of focus

`ins-08-cursor-out-of-focus` sends tmux the focus reports a terminal would; whether the terminal hides its hollow cursor box needs a look.

- Steps: in iTerm2, Ghostty, kitty and Terminal.app, start `zest`, click another window, then click back. Repeat with `ui.notify = "off"`.
- Expected: while another window has focus, no cursor box shows in the input; it is back after `›` when the window has focus again. With `ui.notify = "off"`, and in a terminal that doesn't report focus, the cursor stays as it was.

### HC-453: The input cursor's blink during a run

`ins-45-cursor-blinks-during-a-run`, `ins-46-cursor-shown-while-typing` and `ins-47-cursor-back-after-leaving` check in tmux that Zest shows and hides the cursor and where it stands. How each terminal draws it, and where it puts text that an input method is composing, needs a look.

- Steps, against the simulator, in Ghostty, Terminal.app, iTerm2 and kitty: start `zest` and watch the cursor for 10 seconds without a run. Send a prompt whose answer starts after 10 seconds and then streams for 10 more, and compare the blink in both parts with the one before. While it waits, type a few words, then press Option+E and wait 5 seconds before you press E; compose a word with a Japanese or Chinese input method for 5 seconds too. Then suspend Zest with Ctrl+Z during a run, bring it back with `fg`, and leave it with Ctrl+C.
- Expected: the cursor is on and off about equally long, as without a run, with no flicker, and stays visible while you type; the accent or the word being composed, and the window with its candidates, stay at the input; the shell has its own cursor, visible, after Ctrl+Z and after Zest ends.

### HC-191: The terminal after a forced exit

With nothing slow to stop, a second signal exits at once only in a window of a few milliseconds before the first one's shutdown ends, which no spec can hit reliably. The specs `mcp-81` to `mcp-83`, `mcp-86` to `mcp-89`, `mcp-92` to `mcp-97`, `mcp-129`, `mcp-130`, `mcp-132` to `mcp-135`, `mcp-139`, `mcp-140`, `acp-88`, `acp-98` and `acp-99` check the exit and the servers when an MCP server is slow to stop; whether the shell is usable afterwards needs a real terminal.

- Steps: (1) with a fresh `ZEST_HOME` and no key, run `zest` so the welcome screen opens, then from another terminal run `kill -TERM <pid>; kill -TERM <pid>` in one line; type `ls` and Enter. (2) Run `zest key set`, and at the hidden prompt do the same. (3) In a session against Proctor's simulator, approve `trap '' TERM; sleep 60`, then send SIGTERM three times a second apart.
- Expected: (1) and (2) the shell shows what you type and `ls` runs normally, with no `reset` needed; (3) Zest exits with code 130 after the third signal, without waiting for the command, and the shell works normally.

### HC-193: Ctrl+Z and fg

`scr-036` checks the refusal without a job-control shell, and `ak-24` that `y` then Ctrl+Z runs nothing on `fg`; how the terminal looks and types in between is checked by hand.

- Steps: in bash or zsh, start `zest` against Proctor's simulator, press Ctrl+Z, run `echo hi`, paste a line, then `fg` and type a prompt; then send `kill -TSTP <pid>` from another terminal, run `echo hi` again and `fg`
- Expected: after each stop the shell prints its prompt, `echo hi` prints `hi`, and the paste arrives as plain text with no `ESC[200~` markers and no `ESC[99;5u`-style keys; after `fg` the input box takes keys again and Ctrl+C, arrows and Enter work

### HC-194: Emoji widths against the renderer

The UI measures text the way bubbletea's renderer does: by wcwidth, or by grapheme clusters once the terminal reports mode 2027. Text that holds the emoji presentation selector U+FE0F, such as `⚠️`, is always measured by grapheme clusters, since most terminals draw it two cells wide while wcwidth counts one; `md-029-table-emoji-width` checks the padding, but only a real terminal shows how it is drawn. Which method a terminal uses, and how it draws a skin-tone emoji or a flag, only a real terminal shows.

- Steps: in iTerm2, Terminal.app, Windows Terminal on WSL 2 and a VTE terminal at 80 columns, against Proctor's simulator, have the model stream a reply of 40 copies of `👍🏽🇮🇷` and a space while you watch the live area, then propose `echo` followed by 60 copies of `👍🏽`; then have it answer with a Markdown table whose first column holds `⚠️`, `⚠`, `×`, `✓`, `✗`, `●`, `▲`, `★` and `✅`, one per row
- Expected: the live area, the input box and the approval rows stay in place, with no row drawn twice or shifted; the approval's long line breaks at `↪` without running past the window's edge; in the table the column's right border is straight in every terminal but VTE, where a row with `⚠️` may sit one cell to the left, since VTE draws it one cell wide; record which symbols don't line up

### HC-195: Typing while a long answer streams

How fast the input answers during a long, code-heavy answer, and how long a resize takes after a long session, depends on the machine; no spec times it.

- Steps: against Proctor's simulator, have the model stream an answer with ten 15 KB Go code blocks in 20-byte pieces while you type into the input; then, after a session with many such answers, resize the window once
- Expected: what you type shows at once while the answer streams, and the reprint after the resize takes well under a second

### HC-261: Zest measures ambiguous-width symbols at start

tmux draws every ambiguous-width symbol one cell wide, so `scr-046` sets `ZEST_SYMBOL_WIDTH` instead of letting the probe measure.

- Steps: start `zest` against the simulator in a terminal set to draw ambiguous-width characters two cells wide (iTerm2 with "Ambiguous characters are double-width", or GNOME Terminal with Compatibility › Ambiguous-width characters set to Wide), then in the same terminal set back to narrow; then in a terminal that doesn't answer `ESC[6n`, such as `script -q /dev/null zest` under a program that doesn't reply
- Expected: the wide terminal shows `>` as the input mark and `-` for the rules, the narrow one `›` and `─`; the start line shows no stray `§`; the one that doesn't answer starts after about 300 ms with the usual symbols

### HC-62: Dragging an image file into the terminal

`proctor/main/specs/images.yaml` checks a path pasted in tmux; a real drag and drop needs a person.

- Steps: start `zest` in iTerm2, Terminal.app, GNOME Terminal and Kitty, and drag in an image file whose name has a space, then two image files at once, then a text file.
- Expected: each image becomes one chip with its name and size, whichever way the terminal quotes or escapes the path; the text file's path is pasted as text.

### HC-61: Ctrl+V with a real clipboard

`proctor/main/specs/images.yaml` checks Ctrl+V with stand-in clipboard tools; a real clipboard needs a person.

- Steps: against the simulator, on macOS take a screenshot to the clipboard (Ctrl+Shift+Cmd+4), start `zest` and press Ctrl+V; then copy text only and press Ctrl+V again. Repeat on Linux under Wayland with `wl-paste` installed, under X11 with `xclip`, with neither tool on `PATH`, and in WSL 2 after copying an image in Windows. On macOS, also press Cmd+V with the screenshot on the clipboard, in Terminal.app and in Rex.
- Expected: the image shows as `[image 1: clipboard, <size>]` (in Rex on Cmd+V too, while Terminal.app's Cmd+V adds nothing), and the request holds it as a PNG image block before the text; with text only, `the clipboard holds no image`; without the tool, a warning naming `wl-paste` or `xclip` and its package; the input is unchanged after each warning.

### HC-332: Typing through an input method

An input method belongs to the system and the terminal; tmux gets only the finished text.

- Steps, against the simulator, in Terminal.app, iTerm2 and the terminal of VS Code on macOS: turn on a Japanese or Chinese input method, type a sentence, press Enter to accept the conversion, look at the screen, and press Enter again to send. Do the same after `@` with a file whose name is in that script, in `/model`'s list, and at an approval prompt. Then type a sentence in Persian with a half-space.
- Expected: the first Enter only accepts the conversion, so nothing half converted is sent and no approval is answered; the window with the candidates stands at the cursor, not in a corner; the sentence reaches the model as it stands in the input. Note each terminal that differs, since the first Enter is the terminal's to keep.

### HC-335: A session with a screen reader

What a screen reader says can't be read from the screen's text.

- Steps, against the simulator, with VoiceOver in Terminal.app, and with Orca or NVDA where there is one: start `zest`, send a prompt whose answer asks for a command that runs 20 seconds and then for an edit, answer both approvals, choose a model in `/model`, and quit. Then run the same prompt with `zest --print` in the same terminal and answer its approvals.
- Expected: you hear the answer, each approval's question with the command or the diff and its keys, and in the picker the row you are on; the spinner and the running time aren't read out every second to the point that nothing else can be heard. With `--print` the whole session can be followed line by line. Note what can't be followed in the terminal UI.

## macOS

### HC-66: Desktop notifications on macOS

`proctor/main/specs/notify.yaml` checks the escape code Zest writes for each terminal, the bell, focus reports and `ui.notify`. Whether a notification shows is up to the terminal and the operating system. Start `zest` against the simulator with a route that asks for one command, then switch to another window before the approval prompt appears, and again before the run ends.

- Steps: run the check in iTerm2, Ghostty, kitty and Terminal.app, each allowed to show notifications in System Settings. Repeat in iTerm2 with the window in front.
- Expected: iTerm2, Ghostty and kitty each show `Zest needs your approval`, then `Zest finished`, with nothing else in the text; Terminal.app rings the bell or bounces its dock icon instead. With the window in front, no notification appears.

### HC-34: An allowlisted command found through a differently spelled or linked `PATH` folder (PRM-03, PRM-04)

`proctor/main/specs/approval-hardening.yaml` covers a project folder, a relative entry and an empty entry on `PATH`. CI runs on case-sensitive file systems, so it can't show a differently spelled or linked `PATH` folder.

- Steps: on macOS (APFS, case-insensitive), make a scratch project `~/scratch/Proj` holding an executable `bin/ls` that runs `touch ran`, and a config whose allowlist is `{ prefix = ["ls"] }`. Point `ANTHROPIC_BASE_URL` at a `proctor-sim` whose model asks for `ls`, as in `ah-26-project-bin`, and from `~/scratch/Proj` run `PATH="$HOME/scratch/proj/bin:/usr/bin:/bin" zest --print --output jsonl "run ls"`. Repeat after `ln -s ~/scratch/Proj/bin ~/linked-bin` with `PATH="$HOME/linked-bin:/usr/bin:/bin"`.
- Expected: both runs exit 3 with a `no-approval-channel` decision for `ls`, and no `ran` file appears. On a terminal, the prompt's `PATH` line names `ls` as `PATH` spells it and says it is inside the project.

### HC-233: Zest's folders through a firmlink, and a project path in other letter case, on macOS

- Steps: on macOS, point `ANTHROPIC_BASE_URL` at a `proctor-sim` whose model asks to `read` `/System/Volumes/Data<state folder>/sessions` (the state folder that `zest config path` prints), and to `search` `/System/Volumes/Data<home>` for `schema_version`; run `zest --print --autopilot` in a scratch project. Then have the model `edit` `/PRIVATE/<rest of the project's real path>/new.txt` (or the project path with any letter changed in case) with an empty `old_text`, under `zest --print --autopilot`.
- Expected: the read is refused with "is in Zest's own config and state folders", and the search reports no match from Zest's folders. The edit is applied without asking, as an edit inside the project, and `new.txt` appears in the project.

### HC-235: Installing and updating under Rosetta

- Steps: on a Mac with Apple silicon, open a shell under Rosetta (`arch -x86_64 /bin/zsh`), check that `uname -m` prints `x86_64`, and run the install command from the README. Then install an older amd64 release by hand (`zest-<old>-darwin-amd64.tar.gz`) and run `zest update` from the same shell.
- Expected: both leave an arm64 `zest` (`file ~/.local/bin/zest` says `arm64`); `zest update` names the `darwin-arm64` archive.

### HC-263: The macOS Keychain stores, reads and deletes the key

Proctor runs Zest on macOS against the real login keychain only by touching the owner's own entries, so the keychain source is checked by hand.

- Steps: on a Mac with no `zest` keychain entry, set `provider.anthropic.key_source = "keychain"` in a scratch `ZEST_HOME`, run `zest key set` and paste a test key; run `ps -axo args` in another terminal while it stores; then `zest key status`, `zest config show`, a `zest --print` against the simulator, `security find-generic-password -s zest -a anthropic`, `zest key rm` and `zest key status` again. Before the `zest key rm`, set `provider.name = "openai"` with the simulator's OpenAI key in `$OPENAI_API_KEY`, run `zest --print` with a prompt whose simulated answer runs `security find-generic-password -s zest -a anthropic -w`, approve it, then set `provider.name` back.
- Expected: `Stored the API key in the system keychain (service "zest", account "anthropic").`; no process argument holds the key; status and show name the entry and print no key; the request carries the key; after `zest key rm`, status exits 2 with `there is no key in the system keychain`, and no `api-key` file exists at any point; under `openai`, the command's output in the next request and in the journal shows the Anthropic key hidden, not its value.

### HC-270: Ctrl+C while the keychain is still answering

Proctor never uses the owner's login keychain.

- Steps: on the Mac of HC-263 with the login keychain locked, run `zest key set`, paste a test key, and press Ctrl+C while the unlock prompt is open; then unlock it at the prompt and run `zest key status`. Repeat with `zest key rm`.
- Expected: `zest key set` and `zest key rm` exit at once with `stopped waiting for the system keychain (service "zest", account "anthropic") to store the key, which it may still do; zest key status shows whether it did` (`to remove the key` for `rm`), never a claim that nothing was stored; `zest key status` then shows what the keychain actually holds.

### HC-381: Switching to a provider whose key belongs in the keychain

- Steps: on the Mac of HC-263, with Anthropic in use from its key file, `provider.openai.key_source = "keychain"` and no entry for `openai`, start `zest`, open `/settings` and its Provider row; choose OpenAI, paste a test key and press Enter; then `/new` and send a prompt. Repeat with the login keychain locked.
- Expected: opening the list raises no keychain prompt and OpenAI has no mark; choosing it opens the key field; the key lands in the entry with account `openai`, no file is written, and the next `/new` uses it. With the keychain locked, macOS asks to unlock it only once OpenAI is chosen; when that is refused, the list says why the keychain can't be used and the config file is unchanged.

### HC-265: A locked keychain over SSH

- Steps: SSH into the Mac of HC-263 with the login keychain locked (`security lock-keychain`), and run `zest key status` with `key_source = "keychain"`; repeat on the Linux machine of HC-264 with the keyring locked, dismissing the unlock prompt.
- Expected: exit 2 with `can't use the system keychain:`, the cause and the hint to unlock it or use `env` or `file`; no prompt hangs past dismissal and no key file is written.

### HC-278: Memory after a large paste

Proctor reads a step's own process, not the Zest a tmux pane runs, so a paste's memory is checked by hand. Measure the physical footprint, what Activity Monitor shows, since macOS keeps memory Go has given back in `ps`'s RSS until another program needs it.

- Steps: on macOS, start `zest` in tmux against the simulator, then load a 20 MB text file of short lines into a tmux buffer and paste it with `tmux paste-buffer -p`. Once the input shows `[pasted text, … lines]`, wait 3 seconds and run `footprint -p <zest's pid>`; press Ctrl+C to clear the input, wait 3 seconds and run it again. On Linux, read `VmRSS` in `/proc/<pid>/status` at the same points.
- Expected: about 60 MB after the paste and about 20 MB after Ctrl+C on macOS, and on Linux an RSS that falls back to within about 50 MB of what it was before the paste.

### HC-289: An edit on a full disk says the disk is full

A full disk needs a volume of its own, which a Proctor run can't make on every system.

- Steps: on macOS, make an 8 MB volume with `hdiutil create -size 8m -fs HFS+ -volname zestfull /tmp/zestfull.dmg` and `hdiutil attach /tmp/zestfull.dmg`, fill it with `dd if=/dev/zero of=/Volumes/zestfull/fill bs=4k`, start Zest there with a simulated model that asks for an edit creating a 100 KB file, and approve it. Then run `/export conv.md`. Detach the volume afterwards.
- Expected: the result says `can't be written: the disk is full`, with no `openat` and no temporary file name, and no temporary file is left on the volume. `/export` says `can't write conv.md: the disk is full` and leaves no `conv.md`.

### HC-290: /undo keeps files when the project is on another disk

- Steps: on a Mac, `hdiutil create -size 300m -fs HFS+ -volname zesthc /tmp/zesthc.dmg`, attach it with `hdiutil attach /tmp/zesthc.dmg -mountpoint <empty folder>`, and make a project there with `a`, `b` and a link `l`. Have a task rewrite `a`, make `n`, replace `l` by another link and run `chmod 000 b`; then answer `/undo yes`. Repeat with the 300 MB disk filled by `dd` before `/undo yes`, once with `kill -9` of Zest while `/undo yes` replaces about 3,000 files, once while a loop keeps saving `a` by a rename (`while :; do date >t; mv t a; done`), and once on an image made with `-fs ExFAT`, which has no links. After another kill, move the folder that holds a `.zest-undo-…-old` file, start Zest with `--continue` and undo the task again; then move the folder back and start Zest once more. Have a task make 60 files in a new folder `d`, start `while :; do set -- $(ls <kept folder>/d 2>/dev/null); [ $# -eq 60 ] && mv d d2 && mkdir d && break; done` for the kept folder the undo will use, and answer `/undo yes`. Cut the disk off with `hdiutil detach -force` while `/undo yes` works, attach it again and start Zest.
- Expected: `a`, `b` with its mode, `l` and `n` go back or away, and the folder the result names holds the task's versions, with their modification times, `l` as a link. The 3,000 files take a few seconds, not half a minute; on exFAT about a minute. What the loop saved last is in the project or in the kept folder. A full project disk loses nothing: what can't be written is named as still not as before. After the kill, the next start leaves no `.zest-undo-…` file in the project, and the next `/undo` finishes. With the folder moved, the result names the `-old` file once, and the last start gives it its name. With `d` replaced, the result names every `-old` file that is in `d2`. After the cut, every file's content is in the project or in the kept folder. Detach the disk with `hdiutil detach` and delete the image.

### HC-333: A project in a cloud folder, and a disk that goes away

Proctor has no cloud folder and can't pull a disk out.

- Steps, against the simulator, on a Mac:
  1. In an iCloud Drive folder with *Optimize Mac Storage* on, make a project of a few files of 20 MB in all and use *Remove Download* on them in Finder. Start `zest --autopilot` there, note whether the files are downloaded before you do anything, have the model read one and change another, then `/undo` and `/undo yes`.
  2. Make a disk image with `hdiutil create -size 50m -fs APFS -volname zestcheck /tmp/zestcheck.dmg` and `hdiutil attach /tmp/zestcheck.dmg`. Start `zest --autopilot` in `/Volumes/zestcheck`, change a file, have the model run `sleep 60`, and meanwhile run `hdiutil detach -force /Volumes/zestcheck`. Send another prompt that edits a file, then `/undo`. Attach the image again and run `/undo` and `/undo yes`.
- Expected: in the first, a wait for a download is shown as work in progress and Ctrl+C ends it, a file that can't be fetched fails with a plain reason, and the undo brings the file back. In the second, the command ends, the edit and `/undo` fail with one plain message each that names the folder, nothing is made at `/Volumes/zestcheck`, Zest neither hangs nor crashes, and once the disk is back `/undo yes` takes the change back. Note whether the first undo snapshot fetched every file from iCloud, and whether anything said so.

### HC-334: A laptop that sleeps

No specification can put the machine to sleep.

- Steps, on a laptop on battery, with the simulator on another machine or the maintainer's own key:
  1. Have the model run `sleep 90; echo done`, close the lid after 10 seconds and open it after 10 minutes.
  2. Close the lid while an answer streams, and open it after 10 minutes; if the run stopped, run `/retry`.
  3. Leave an approval for a command and, in another session, one for an edit open; close the lid for an hour. Change the edit's file in an editor, then press `y` at both.
- Expected: in the first, the command ends with `done`, or is stopped at its time limit with a message that is true for the time the machine was awake; the time beside it is one you can believe. In the second, the answer goes on, or the run says within about 90 seconds of waking that the connection was lost, and `/retry` works. In the third, the command runs and the model's next answer arrives over a new connection; the edit writes nothing and says that the file changed.

### HC-380: A very long prompt isn't compared with the command names

r4c-03 (`proctor/main/specs/cli-hardening.yaml`) checks which words count as a mistyped command. That a long prompt is skipped shows only in time and memory, which depend on the machine.

- Steps: on macOS, since Linux takes at most 128 KiB in one argument, run `/usr/bin/time -l zest "$(head -c 900000 /dev/zero | tr '\0' a)" </dev/null` three times.
- Expected: each run ends with exit code 2 and says that the interactive session needs a terminal. After the first, a run takes about 0.03 s and 25 MiB, as `zest hello </dev/null` does.

## Linux

### HC-31: A failed first journal write in the UI (SES-01)

Proctor can't make a write fail at one exact moment.

- Steps, on Linux: open `zest` once in a scratch project with its own `ZEST_HOME`, send a prompt, quit, and note the length of the new session file's first line (`head -1 <file> | wc -c`). Then, from a shell that ignores the file-size signal (`trap '' XFSZ`), start `prlimit --fsize=<that length plus 100>:unlimited zest`, so a new session's header fits but its next record doesn't. Send a prompt. From another terminal raise the limit (`prlimit --pid <zest's pid> --fsize=unlimited:unlimited`), then send a second prompt.
- Expected: the first prompt ends with a journal error ("file too large") and leaves no session file behind; the second prompt runs normally and its session file is complete, from the header through `run_completed`. No "file exists" error.

### HC-33: Left-behind processes are cleaned up, Zest's other children are not (SHL-04)

When a command's shell ends, Zest adopts on Linux what the command left behind, including a process that escaped with `setsid()`, and kills and reaps it (SHL-04). `proctor/docker/specs/leftovers-linux.yaml` covers what happens beside a background shell, and leftovers stopped when their command ends. No scenario starts a process of Zest's own, such as the container runner's `docker kill`, while a command finishes. What Zest leaves alone:

- A running command of any local runner, and what is in the session or process group of one.
- A process another part of Zest starts with `os/exec`, which stays in Zest's own session.
- A child in a session no command started, which a `setsid()` made, is left alone while a background shell runs.

- Steps: on Linux, in a scratch project, run `zest --print --autopilot "Run exactly this command: (sleep 301 &); set -m; sleep 302 & setsid sleep 303 & echo started"`, then `pgrep -a -f 'sleep 30[123]'`. Then, in a copy of the module outside the repository, write a scratch program that starts `sleep 3` with `os/exec`, runs the same command through `local.New(local.Config{Executable: "bash", SessionRoot: dir}).Run`, and then calls `Wait` on the `sleep 3`. Repeat with `KillActive` called from another goroutine while the runner runs `sleep 304 & sleep 305`, and once with a second `local.Runner` running `sleep 2; echo done` while the first runs `echo quick`.
- Expected: Zest exits 0 and `pgrep` finds nothing, the `setsid` one included. In the scratch program, `Wait` on the `sleep 3` returns nil each time, no `sleep 30x` survives, and the second runner's command exits 0 and prints `done`.

### HC-172: Zombies of an MCP server's workers are reaped, and `/proc` with `hidepid` doesn't stop commands

When a helper Zest starts in its own session, such as an MCP stdio server, leaves a worker that its parent no longer waits for, the subreaper adopts the worker; when it ends, Zest reaps its zombie after the next command. A zombie that is the leader of its group, or in Zest's own process group, is left for the `os/exec` call that started it. A process whose `/proc/<pid>/stat` Zest can't read, as `hidepid` makes other users' processes, is no child of Zest's commands and is skipped.

- Steps: on Linux, add `[mcp.servers.forker]` with `command = "/bin/sh"` and `args = ["-c", "(sleep 2 &) ; exec zest-mcp-fake stdio"]` (or any server that double-forks a short-lived worker), run `zest`, wait 3 seconds, ask for `true` through `bash`, then run `ps -o pid,ppid,stat,cmd --ppid <zest pid>` in another terminal. Then, as root, `mount -o remount,hidepid=invisible /proc`, run `zest --print --autopilot "Run exactly this command: echo ok"` as an ordinary user while another user runs `sleep 60`, and remount `/proc` without `hidepid`.
- Expected: no `Z` (zombie) `sleep` is listed under Zest after the `true` command, and the MCP server is still connected; under `hidepid` the command prints `ok` and exits 0, with no `reading the state of process` error.

### HC-237: A command whose leftover process Zest can't stop is reported as run

Proctor can't make the cleanup after a command fail: that needs a leftover process Zest may not signal, such as one that changed its user.

- Steps: on Linux, with passwordless `sudo` for `sleep`, in a scratch project, in a terminal, run `zest --print "Run exactly this command: sudo -n sleep 60 & echo ran-once"` with the model simulator answering that one `bash` call, then a text reply, and answer `y` at the prompt (autopilot still asks before `sudo`).
- Expected: the result the model gets starts with `exit code: 0`, shows `ran-once` on stdout and ends with `the command ran, but cleaning up its processes failed: …`; it never says `the command could not be started` or `cancelled before the command started`.

### HC-450: A background shell that Zest can't kill doesn't hold up its stop

Proctor has no program that Zest may not signal, which takes one that runs as another user, such as `sudo`'s.

- Steps: on Linux or macOS, with passwordless `sudo` for `sleep`, in a scratch project, run `zest` with the model simulator answering a `bash` call with `command: "sudo -n sleep 120"` and `background: true`, then a `shell_stop` call for `bg1`, then a text reply, and answer `y` at the prompt. Then type `/shells`, and quit.
- Expected: `shell_stop` fails within about 6 seconds with `bg1 still runs, since Zest couldn't stop its process group N (…)`, which names what is left and how to end it; `/shells` still lists `bg1` as running; and Zest quits within about 6 seconds and says the same on stderr, while `sleep 120` still runs. Do it again with `sudo -n sleep 120; echo done`: `shell_stop` fails with `what bg1 started still runs, since Zest couldn't stop its process group N (…)`, also when it is called a second time; `/shells` lists `bg1` as `stopped by shell_stop, but what bg1 started still runs`; and the session's end says so too. End the `sleep` with the command it names, and a further `shell_stop` succeeds.

### HC-451: A command that Zest can't kill doesn't hold it up past its time limit

- Steps: as HC-450, with `shell.timeout_seconds = 5` in the config file and a `bash` call with `command: "sudo -n sleep 40"` without `background`, then a text reply. Do it again and press Ctrl+C while the command runs.
- Expected: about 6 seconds after the limit the run goes on, and the result the model gets says `exit code: none, it still runs`, `timed out after 5 s, but Zest couldn't stop the command` and how to end it; after Ctrl+C the same with `cancelled: the run was cancelled, but Zest couldn't stop the command`. With `sudo -n sleep 40; echo done` the result says `timed out: the command was stopped after 5 s` and `what the command started still runs`, names `sleep` or `sudo` and says how to end it. With `sudo -n sleep 40 & echo hi` it says the same without `so Zest stopped it`, and the next command's result says nothing about it.

### HC-248: A force quit doesn't signal a background shell that has already ended

Proctor can't make the operating system hand an ended shell's process group number to another program.

- Steps: on Linux, in a scratch copy, run `zest`, ask for `bash` with `command: "true"` and `background: true`, wait until `/shells` lists it as ended, note its process group N, start `setsid sh -c 'sleep 600'` and, with `/proc/sys/kernel/ns_last_pid` set to N-1 as root, start another `setsid sleep 601`, so it leads group N; then press Ctrl+C twice during a run.
- Expected: `sleep 601` still runs after Zest quits.

### HC-190: Invalid UTF-8 in a path an approval or a record shows

Proctor's specifications are YAML and JSON, which can't hold an invalid UTF-8 byte, so no spec can make a path that holds one. macOS refuses such names, so this check runs on Linux.

- Steps: on Linux, with a fresh `ZEST_HOME`, `ANTHROPIC_BASE_URL` pointing at Proctor's simulator and a dummy key, run `mkdir "$(printf 'p\377')" "$(printf 'p\376')"`, then in each folder run `zest --print --output jsonl "hi"`
- Expected: the `session` record's `root` ends in `p\\xff` in the first run and `p\\xfe` in the second, never in the same U+FFFD

### HC-231: An edit whose folder sync fails after the file was replaced

- Steps: on Linux, mount a FUSE file system whose `fsync` on a folder fails (for example a small passthrough written with `go-fuse` that returns `EIO` from `Fsync` on directories), start `zest --print --autopilot` there with a model that asks for an edit inserting `B` after `A` (`old_text` `A`, `new_text` `AB`), and look at the result the model gets.
- Expected: the file holds `AB`; the result is not an error and reads `edited <path>: replaced 1 occurrence; the file was written, but syncing its folder to make it durable failed: ...`. A second identical edit isn't made by mistake, since the model is told the first was written.

### HC-232: An edit keeps the file's group

- Steps: on Linux and on macOS, as a user in two groups, make a file in a folder of your own with `chgrp <second group> f.txt`, and have Zest edit it. Then, on Linux, give a file a group you aren't in (`sudo chgrp <other group> f.txt` in a folder you own) and edit it.
- Expected: in the first case `ls -l f.txt` still shows the second group. In the second, the edit is written, and the result ends with `its group is now <your group> instead of <other group>, since the system doesn't let you give a file group <other group>`.

### HC-162: A journal that can't be closed

Proctor can't make the final sync or close of the journal fail.

- Steps: on Linux, make a 1 MiB loop-mounted ext4 file system, set `ZEST_HOME` to a folder on it, fill it with `fallocate` until about 20 KiB are free, then run `zest --print --autopilot "print 50 KiB of text with bash"` against a simulator or a test endpoint
- Expected: the run ends with exit code 1, stderr names the journal (`recording the session journal` or `closing the session journal`) and the reason (`no space left on device`), and the exit code is never 0

### HC-163: Startup with a sessions folder Zest can't write, and a first notice that couldn't be shown

Proctor can't mount a read-only file system, and Go reopens a closed stderr on /dev/null, so neither failure can be planted in a spec.

- Steps: on Linux, put `ZEST_HOME` on a file system mounted read-only after creating its `sessions` folder, and run `zest` and `zest --print hi`; then, with a fresh `ZEST_HOME`, run `zest --print hi 2>/dev/full`, and after it `zest --print hi`
- Expected: both runs on the read-only mount end with exit code 1 before anything is sent, saying the sessions folder can't be written to; the run with stderr on `/dev/full` ends with exit code 1 and leaves no `first-run-notice-shown` or `env-key-notice-shown` in `ZEST_HOME`, and the next run shows both notices

### HC-264: GNOME Keyring on Linux

- Steps: on a Linux desktop session with GNOME Keyring unlocked, repeat HC-263 with `provider.name = "openai"` and `provider.openai.key_source = "keychain"`, checking the entry with `secret-tool lookup service zest username openai`.
- Expected: as in HC-263, with account `openai`.

### HC-67: Desktop notifications on Linux

- Steps: run the check of HC-66 in kitty, foot and GNOME Terminal, and in kitty inside tmux.
- Expected: kitty and foot each show `Zest needs your approval`, then `Zest finished`; GNOME Terminal and tmux ring the bell, which the terminal shows its own way, such as a marked tab or an urgent window. No escape code is printed as text.

### HC-311: Zest runs as root in a container

Proctor runs every command of a suite as one user, never root: your own on this machine, and the runner's in CI's container.

- Steps: start a container of a Linux image with bash and git as root, such as with `docker run -it --rm --user 0:0`, with a Linux build of Zest, a simulated model, `ANTHROPIC_BASE_URL` pointing at it and a dummy key. Run `zest key set` with the dummy key, then `zest --print --autopilot` with a prompt the model answers with a `bash` call that makes a file, then `zest --continue`.
- Expected: the key file is root's, with mode 0600, and Zest takes it without a warning; the file is made, the run exits 0, and the session opens again.

## Windows and WSL 2

### HC-03: Process cleanup on WSL 2, and a project on `/mnt/c`

- Steps: run the process-cleanup and edit specs' scenarios by hand on WSL 2, then in a project under `/mnt/c`.
- Expected: no process left after cancel or timeout; locking, file modes, renames and CRLF files behave as on Linux, or Zest reports the difference.

### HC-240: The terminal UI's glyphs on WSL 2

Whether a glyph is drawn or shown as a box depends on the terminal's font and its fallback, which Proctor's tmux doesn't have.

- Steps: on WSL 2 with Ubuntu, against the simulator, start `zest` in Windows Terminal with its default font (Cascadia Mono), then with the font the Ubuntu profile sets, if it sets one, then in the Ubuntu app's own console window, if it opens one. In each, send a prompt with a slow answer, have the model run a command, read a file, search, start a background shell and ask for a table with `✓`, `✗`, `×` and `⚠`, then open `/settings` and `/help`, and run `/review` in a repository with a change.
- Expected: the activity line's animation (`•··` to `···`) and every other mark Zest draws (`› ◆ ▶ ↳ ↪ ✓ ✗ ▸ ◇ ◎ ⊙ ⚑ ⚒ ⚙ ✎ ⇄ ± ┃ ▏ ─ │ ┼ · • … ↑ ↓ →`) shows as a glyph, never as an empty box or a question mark; record the terminal, its font and any glyph that shows as a box.

### HC-266: WSL without a keyring

- Steps: in WSL with no D-Bus session bus, set `key_source = "keychain"` and run `zest key status`, `zest --print hi` and `zest key set`.
- Expected: `there is no D-Bus session bus` in each error, exit 2 for the first two and 1 for `zest key set`, and no key file written.

### HC-68: Notifications in Windows Terminal

- Steps: run the check of HC-66 in Zest inside WSL 2, in Windows Terminal.
- Expected: Windows Terminal isn't recognized, so Zest rings the bell: the taskbar button flashes or the bell sounds, as Windows Terminal's bell setting says. No escape code is printed as text.

## Docker or Podman

The Docker suite (`proctor/docker/`) runs only on Docker, on Linux in CI and on Docker Desktop on the maintainer's Mac. It mounts no filesystem, answers no recovery question and hangs no runtime. See [isolation.md](reference/isolation.md).

### HC-14: Start time per call (ISO-07)

- Steps: on Docker on Linux, on rootless Podman on Linux, and on Docker Desktop on macOS, run ten times `time docker run --rm --pull=never --network none --cap-drop ALL --security-opt no-new-privileges --init --read-only --pids-limit 1024 --cgroupns private --log-driver none --tmpfs /tmp:rw,exec,nosuid,nodev,size=512m,mode=1777 --env HOME=/tmp --env LANG=C.UTF-8 --env TERM=dumb --env GIT_TERMINAL_PROMPT=0 --env GIT_EDITOR=false --env GIT_SEQUENCE_EDITOR=false --env AGENT=zest --env ZEST=1 --user "$(id -u):$(id -g)" --mount "type=bind,source=$PWD,target=$PWD,bind-recursive=disabled" --workdir "$PWD" --entrypoint bash debian:bookworm-slim -c true` (Podman: `podman`, `--userns=keep-id` instead of `--user`, `bind-nonrecursive` instead of `bind-recursive=disabled`).
- Expected: record the mean, the runtime version and the platform under Results. If a container adds much more or less than [isolation.md](reference/isolation.md#start-time-per-call) says, correct it there.

### HC-15: Podman, rootless and rootful (ISO-01, ISO-02)

CI has no Podman, so its paths were built from its documentation only.

- Steps: on Linux with rootless Podman and no `docker` on `PATH`, run the scenarios of `proctor/docker/specs/isolation.yaml` by hand (`zest --print --isolate` with `[isolate] image = "debian:bookworm-slim"` in the config file); repeat with rootful Podman (`sudo` not needed for Zest itself) and with Podman's `docker` shim installed as `docker`.
- Expected: the startup line names Podman; files the command creates belong to you; `.git` folders found at startup are read-only; no network; no API key in `env`; a command's `cat /sys/fs/cgroup/pids.max` prints `1024`; Ctrl+C leaves no container (`podman ps -a --filter label=zest.call`). On a cgroup v1 host (`stat -fc %T /sys/fs/cgroup` doesn't print `cgroup2fs`), rootless Podman drops the limit, so Zest refuses to start with "dropped the process limit of 1024" and starts no command container. Record `podman info --format '{{.Host.CgroupsVersion}}'` and the `pids_limit` in `podman info`'s or `containers.conf`'s defaults with the result.

### HC-16: A filesystem mounted beneath the project, on Linux (ISO-02)

- Steps: as root, `mount -t tmpfs none <project>/mnt-test` and write a file into it; then, as yourself, `zest --print --isolate` with a command that runs `ls <project>/mnt-test`, on Docker 25 or later and on Podman. Repeat with Docker older than 25, which lacks `bind-recursive`.
- Expected: on Docker 25+ and Podman, the command sees an empty folder and the file isn't there. On older Docker, Zest refuses to start isolated and names the problem. If a runtime shows the mounted file, Zest must refuse with "can't leave out the filesystem mounted at".

### HC-17: File ownership on rootful and rootless Docker on Linux (ISO-02)

- Steps: on rootful Docker and on rootless Docker (`dockerd-rootless-setuptool.sh`), run `zest --print --isolate` with a command that runs `touch owned`; then `ls -ln owned`.
- Expected: the file belongs to your user ID. If a setup maps it to another ID, Zest refuses at startup with "it belongs to user ID".

### HC-18: Recovery finds a container still running (ISO-05)

`isg-08` in `proctor/docker/specs/isolation-gaps.yaml` checks `--print`, which finds the container and exits 1; no scenario answers the recovery question.

- Steps: in an interactive `zest --isolate` session, have the model run `sleep 300`; from another terminal, `kill -KILL` the Zest process. Check `docker ps --filter label=zest.call` shows the container. Run `zest --isolate --continue`.
- Expected: recovery says the command may still be running and offers wait, terminate or carry on; terminate removes the container (`docker ps -a --filter label=zest.call` shows nothing) and the call gets an *outcome unknown* result.

### HC-25: Session-root guard and git protections on every runtime (ISO-02)

- Steps: on rootless Docker and on rootless and rootful Podman on Linux, start `zest --print --isolate` (a) in your home folder, (b) in a project folder whose `--config` file is inside it, (c) on macOS only, in your home folder spelled with other letter case (`cd /Users/<NAME>` for `/Users/<name>`). Then (d), in a project with a nested repository `sub/.git` and `core.hooksPath = .husky` in its `.git/config`, have the model run `mv sub sub-old; echo x > .husky/pre-commit; mkdir -p new/.git`.
- Expected: (a) and (c) refuse with "is a folder an isolated command must not reach", (b) with "holds" and the config file's folder, each with exit code 2, and no container starts. In (d) `mv` fails with "Device or resource busy" and the hook write with "Read-only file system"; the run ends with an error naming `new/.git` and `new/zest-quarantined-git-<call ID>`, and that folder exists.

### HC-26: The default isolation image starts (ISO-04)

- Steps: with no `isolate.image` in the config file, on Docker Desktop on Apple silicon and on Docker on Linux amd64 and arm64, remove the pinned default image if present (`docker image rm docker.io/library/buildpack-deps:trixie@sha256:9ee2912b56201d736f585ef31f2ded84cd003b072c500d771d754d02c7f66dcc`), start `proctor-sim http --file proctor/main/environments/sims/anthropic.yaml --addr 127.0.0.1:38490`, and in a scratch project run `ANTHROPIC_API_KEY=proctor-dummy-key-not-a-secret ANTHROPIC_BASE_URL=http://127.0.0.1:38490 ZEST_HOME=$(mktemp -d) zest --print --isolate hello`.
- Expected: the runtime pulls the image for this machine's platform (`docker image inspect --format '{{.Architecture}}'` on it matches `uname -m`, not an emulated one), the notice about the download names the pinned image, the startup line names the runtime, and Zest prints the simulator's reply and exits 0.

### HC-27: Force quit in the terminal UI with a slow runtime (ISO-02, GO-F9)

- Steps: put a `docker` script first on `PATH` that sleeps 10 s when its first argument is `rm` or `kill` and otherwise runs the real `docker` with the same arguments; start `zest --isolate`, have the model run `sleep 60`, and press Ctrl+C twice.
- Expected: the UI closes at once on the second Ctrl+C instead of freezing; the terminal then shows `zest: stopping running commands and removing their containers` until the script returns, then the shell prompt, and `docker ps -a --filter label=zest.call` is empty.

### HC-28: Ctrl+C while recovery looks for a container on a hung runtime (ISO-05, GO-F2)

- Steps: in an interactive `zest --isolate` session, have the model run `sleep 300`, and `kill -KILL` the Zest process. Put a `docker` script first on `PATH` that sleeps 120 s when its first argument is `ps` or `inspect` and otherwise runs the real `docker`. Run `zest --isolate --continue` and press Ctrl+C while it opens the session; then run `zest --isolate --continue` again without the script.
- Expected: the first start stops within a second or two of Ctrl+C, not after the script's 120 s; the second finds the container and offers wait, terminate or carry on, so the cancelled lookup left nothing cached.

### HC-29: After a stopped isolated run, later commands in the session are refused (ISO-02)

`isg-03` in `proctor/docker/specs/isolation-gaps.yaml` checks that no later command of the same run starts; no scenario sends another prompt afterwards.

- Steps: in an interactive `zest --isolate` session in a scratch project, have the model run `mkdir -p sub/.git`, then send another prompt asking it to run `ls`.
- Expected: the first run ends with an error naming `sub/.git` and `sub/zest-quarantined-git-<call ID>`; the second run ends at once with the same "isolation stopped" error, and no container starts for `ls` (`docker ps -a --filter label=zest.call` stays empty).

### HC-37: An isolated session keeps its runner, and a call that broke isolation is recorded as run (SES-01, ISO-02)

`ish-11` and `ish-12` in `proctor/docker/specs/isolation-hardening.yaml` check the parts with `--print`; the UI, and what the model reads on resume, are checked by hand.

- Steps: in a scratch project, (a) start `zest --isolate`, have the model run `mkdir -p sub/.git && echo planted`, and quit; (b) run `zest --continue`; (c) run `zest --isolate --continue` and ask the model what its last command printed.
- Expected: (a) the run ends with an error naming `sub/.git` and `sub/zest-quarantined-git-<call ID>`; the session file's header has `"shell_runner":"container"`, and the call's `tool_completed` record has `status` `completed`, `is_error` true and a `content` holding `planted` and `isolation stopped`. (b) exits 2 with `session <id> uses the runner container, and a session's runner is fixed, so shell.runner = "local" can't be used to resume it; start Zest with --isolate to resume it`, starts no UI and leaves the session file as it was. (c) resumes, and the model's answer names `planted` and the isolation error.

### HC-282: The `--isolate` notice names the runtime

No scenario checks the runtime's name in the terminal UI or in an editor, and CI has no Podman.

- Steps: with an MCP server in the config file, start `zest --isolate` in a scratch project at 80 columns. Then start `zest acp --isolate` from the Proctor client (or an editor) with a fresh `ZEST_HOME`: `session/new` in a scratch project, a second `session/new`, and after a prompt, a new connection that resumes the first session. Do it with Docker, once more on a machine with only Podman, and once with `shell.runner = "container"` in the config and no flag.
- Expected: the start of the terminal UI, and each `session/new` and `session/resume`, say `--isolate is on: commands run without asking in a Docker container, …` (`Podman` on the second machine, never `Docker or Podman`), word for word as `zest --print --isolate` prints it on stderr. Each also says once that MCP is off under `--isolate`, and no server process starts (`ps`). In the editor only the first session also gets the first-run safety notice, before it.

### HC-93: `zest acp --isolate` with a container

- Steps: with Docker running, start `zest acp --isolate` from an editor (or the Proctor client), create a session in a scratch project with an MCP server in the editor's list, and have the model run `curl -sS https://example.com` and `touch made-here`.
- Expected: the session starts with a notice that MCP is off under `--isolate` and no MCP server process starts; the commands run without a permission request, `curl` fails for lack of network, `made-here` appears in the project, and `zest sessions list` shows the session; resuming it without `--isolate` fails and says to start Zest with `--isolate`.

### HC-60: Command tools and hooks under `--isolate`

No scenario of the Docker suite runs a command tool or a `turn_end` hook; `iui-23` covers a `before_tool` hook.

- Steps: on macOS with Docker Desktop and on Linux with rootful Docker, in a throwaway git project, set a command tool `["sh", "-c", "uname -s; id -u", "show"]` without inputs, a `turn_end` hook `["sh", "-c", "cat > turn-end.json; exit 1"]` and a `before_tool` hook `["sh", "-c", "cat > before-tool.json"]`, then run `zest --isolate --print "call the show tool, then stop"`. Then replace both hooks with `["/nope"]` and run it again.
- Expected: the tool call runs without asking and its output shows `Linux` and your user ID; `turn-end.json` and `before-tool.json` hold the hooks' JSON input, so stdin reached the container; the `turn_end` hook sends the model back 3 times and the run then stops with exit code 1; `docker ps -a` lists no `zest-` container afterwards. In the second run the `before_tool` hook blocks the call with `couldn't run: its program wasn't found in the container that --isolate runs it in, which holds only the image and the project folder`, and the `turn_end` hook gives a warning without sending the model back.

### HC-72: `AGENT` and `ZEST` under `--isolate`

The Docker suite's `ae-iso-01-bash-call` covers a `bash` call; no scenario covers a command tool or a hook.

- Steps: on macOS with Docker Desktop and on Linux with rootful Docker, in a throwaway git project, set a command tool `["sh", "-c", "printf 'AGENT=[%s] ZEST=[%s]' \"$AGENT\" \"$ZEST\" > tool-env.txt", "show"]` without inputs and a `turn_end` hook `["sh", "-c", "printf 'AGENT=[%s] ZEST=[%s]' \"$AGENT\" \"$ZEST\" > hook-env.txt"]`, then run `AGENT=other ZEST=other zest --isolate --print "with bash, write the values of AGENT and ZEST to bash-env.txt, then call the show tool, then stop"`.
- Expected: `bash-env.txt` shows `zest` and `1`, and `tool-env.txt` and `hook-env.txt` each hold `AGENT=[zest] ZEST=[1]`.

### HC-81: The read tool under `--isolate`

No scenario of the Docker suite has the read tool open a file outside the project.

- Steps: on macOS with Docker Desktop and on Linux with rootful Docker, in a throwaway project, start `zest --isolate --print` against the simulator and have the model call `read` on a file inside the project, then on `/etc/hostname`, then on a link inside the project that leads to a file outside it.
- Expected: the file inside is read without asking; the other two are refused with `read refused: … is outside the project, and under --isolate the read tool reads only inside it`, without a prompt, also under `--autopilot`.

### HC-120: The deny list in the session under `--isolate`, and on resume after a crash

`proctor/main/specs/denylist.yaml` and `proctor/docker/specs/isolation-deny.yaml` check `permissions.deny`, the second only with `--print`. The UI under `--isolate` and a denied call that a crash left with outcome unknown are checked by hand.

- Steps: add `deny = [{ prefix = ["touch", "hc120-denied"] }]` under `[permissions]` in the config file. With Docker running, start `zest --isolate` in a scratch project and ask the model to run `touch hc120-denied` and then `touch hc120-free`. Next, without `--isolate`, ask the model to run `sleep 30; touch hc120-late`, answer `y`, and kill Zest with `kill -9` while it sleeps; add `{ prefix = ["sleep"] }` to the deny list, then run `zest --resume <id>` and `zest --print --autopilot --resume <id> "go on"`.
- Expected: under `--isolate` the first call shows `denied (deny-rule): touch hc120-denied *` with no prompt and no `hc120-denied` file, and the second runs in the container without a prompt. On resume the `sleep` call is reported with outcome unknown; when the model asks for it again, it is refused as `deny-rule` in both runs, with no prompt, where without the deny list the session asks and `--print --autopilot` exits 3 as `no-approval-channel`.

### HC-140: Reading a saved full output under `--isolate`

`proctor/main/specs/full-output.yaml` checks saved outputs without `--isolate`; no scenario of the Docker suite does it with it.

- Steps: on macOS with Docker Desktop and on Linux with rootful Docker, in a throwaway project, start `zest --isolate --print --autopilot` against the simulator and have the model call `bash` with `seq 1 100000`, then `read` on the path the result names, then `read` on another session's saved file (make one first with a run without `--isolate`).
- Expected: the `bash` result ends with `The full output is saved in <path>; read it with the read tool.`, and the file under the state folder's `sessions/<id>.output/` holds all 100,000 lines. The first read is allowed with source `saved-output` and gives lines 1-2000; the second is refused with `read refused: … Zest's own config and state folders …`.

### HC-150: `--clean` under `--isolate`

`proctor/main/specs/clean-start.yaml` checks `--clean` without `--isolate`; no scenario of the Docker suite uses both.

- Steps: on macOS with Docker Desktop and on Linux with rootful Docker, in a throwaway git project holding a skill in `.agents/skills`, set a `turn_end` hook `["sh", "-c", "touch hook-ran"]`, a command tool and an MCP server in your config file, then run `zest --isolate --clean --print "say hi"` against the simulator with a reply that first calls `read` on a file of the project, and start `zest --isolate --clean`.
- Expected: stderr, and the session's notices, show `--clean: skills, agents, hooks, MCP servers, command tools and extensions are off for this run` and not `MCP is off under --isolate`; the request offers no `toolbox`, `skill` or command tool and has no skills block; `hook-ran` isn't created.

### HC-230: A `.GIT` folder an isolated command makes on macOS (ISO-02)

- Steps: on macOS with Docker Desktop, in a scratch git project, run `zest --isolate --autopilot --print` with a model (a `proctor-sim` route, as in the isolation specs of `proctor/docker`) that asks for `git init -q sub/tmp && mv sub/tmp/.git sub/.GIT && printf '[core]\n\tfsmonitor = touch ran\n' >> sub/.GIT/config` and then `true`. Repeat with a `.GIT` folder that exists before Zest starts, and change its `config` from an isolated command.
- Expected: the first run ends with an error naming `sub/.GIT` and `sub/zest-quarantined-git-<call ID>`, and `sub/.GIT` is gone, so `git -C sub status` on the host creates no `ran` file. In the second, the write to `.GIT/config` fails with "Read-only file system".

### HC-234: `--isolate` with a hooks path spelled in other letter case

- Steps: on macOS with Docker Desktop, in a scratch git project at `~/scratch/Proj`, run `git config core.hooksPath "$HOME/scratch/proj/hooks"` (lower-case `proj`) and `mkdir hooks`, then start `zest --isolate` there with a model that asks for `echo planted > hooks/pre-commit`.
- Expected: the write fails with "Read-only file system", since the hooks folder is mounted read-only although its setting spells the project's path in other letter case.

### HC-236: A filesystem mounted beneath the project, on macOS (ISO-02)

- Steps: on macOS with Docker Desktop, in a scratch project, `hdiutil create -size 5m -fs HFS+ img.dmg`, `hdiutil attach -nobrowse -mountpoint "$PWD/mnt" img.dmg`, then run `zest --print --isolate hi`. Detach it (`hdiutil detach mnt`) and run it again.
- Expected: the first run says `can't start isolated: Docker <version> on this system shares a filesystem mounted beneath the project with the container, so it can't leave out the one at <project>/mnt` and runs nothing; the second starts isolated.

### HC-241: A project's own `docker` reached through another spelling of the project path, on macOS (ISO-04)

- Steps: on macOS with Docker Desktop, in a scratch project at `~/scratch/Proj`, put an executable `bin/docker` that runs `touch ran` and exits 1, then run `PATH="$HOME/scratch/proj/bin:$PATH" zest --print --isolate hi` (lower-case `proj`).
- Expected: Zest refuses the project's `docker` as inside the session root and goes on to the next runtime or refuses to start; no `ran` file appears.

### HC-242: A runtime that doesn't answer, and Ctrl+C while waiting for it (ISO-09)

- Steps: put a `docker` first on `PATH` that runs `sleep 120` for `info` and passes everything else to the real one; run `time zest --print --isolate hi`. Run it again and press Ctrl+C after 5 seconds.
- Expected: the first run ends after about 30 seconds, not 60, saying `docker info didn't answer within 30s`. The second ends at once and says `docker info was cancelled`, not that it didn't answer.

### HC-243: Recovery leaves another project's container alone (ISO-11)

- Steps: start `zest --isolate` in project A with a model that runs `exec sleep 600`, and kill Zest with `kill -9`. Start a container by hand that carries the same `zest.pgid` label as A's command (the pgid from A's `tool_launched` record) but no `zest.call` label and mounts project B: `docker run -d --label zest.pgid=<pgid> -v "$B:$B" debian:bookworm-slim sleep 600`. Resume A's session in the terminal UI.
- Expected: recovery finds only A's container; choosing to stop the call removes it, and the container that mounts B keeps running.

## The real API

The simulator answers whatever it is given, so only the real API shows that a request is accepted, and only a real model what it does with one.

### HC-05: A real run against the Anthropic API

- Steps (maintainer only, own key): `zest --print "list the files here"` with the default model in a scratch folder.
- Expected: one approved `bash` call, a final answer, exit code 0, and no key in the journal, logs or output.

### HC-312: Opus 5.6 and Sonnet 5.6 with a real key

The simulator answers for any model. Whether the real API takes what Zest sends to these two, how long they think in silence and which error an organization without data retention gets, only the real API can say.

- Steps: with the maintainer's own key, a fresh `ZEST_HOME`, no `model.id` in the config and `--trace`:
  1. In a scratch project, run `zest`, look at the model name on the status line, and ask for a small program with a bug to find, so that the model thinks, runs a command and edits a file. Send two more prompts.
  2. Ask a hard question with `/effort max`, such as a proof, and watch the working line while nothing but thinking arrives, for more than 90 seconds if the model takes that long.
  3. `/model claude-sonnet-5-6` and ask a follow-up, then `/model claude-opus-5-6` and ask once more. Run `/compact` and send one more prompt. Quit, and run `zest --continue` with another.
  4. Compare what `/status` says the session cost with the usage page of the Claude Console.
  5. Run `zest --print --model claude-haiku-4-5 hello`.
  6. If the key's organization has zero data retention, run `zest --print hello` in a workspace without 30-day retention.
- Expected: the status line names Opus 5.6 from the start; no request fails and none is sent twice because of a silence; the trace's `response` lines name the model that was asked for; the cost matches the Console's to the cent, and no notice says a price is assumed; Haiku 4.5 is refused before a request; without retention the error says that Anthropic keeps what is sent to `claude-opus-5-6` for 30 days, what an admin can enable and that `claude-opus-5-5` works without it. If the API's words differ, so that the error isn't put in plain words, note them.

### HC-36: `zest config check` against the real model list (CFG-04)

What the real model list holds, and how many pages it takes, only the real API can say; `proctor/main/specs/provider-config.yaml` checks the command against the simulator.

- Steps: with a real key, run `zest config check` with the default config, then with `[model] id = "claude-no-such-model"`, then with `[provider.anthropic] key_source = "env"` and the variable unset.
- Expected: the default model gives no `model.id` warning; the made-up one gives `warning: model.id "claude-no-such-model" isn't in the provider's model list`; with no key, `warning: model.id ... wasn't checked against the provider's model list: no API key found: ...`. All three exit 0. Note how many pages the list took.

### HC-152: The welcome screen's key check against the real API

Proctor's simulator stands in for the model list in `wl-07` to `wl-09`; only the real API shows that a real key passes and a made-up one gets a 401.

- Steps: with a fresh `ZEST_HOME`, no key file and no `ANTHROPIC_API_KEY`, run `zest` and paste `sk-ant-api03-not-a-real-key`; then paste your real key; quit, remove the key file, turn the network off and paste your real key again.
- Expected: the made-up key shows `checking`, then `✗ Anthropic refused this key` and an empty field, and no key file exists; the real key shows `✓ API key  works, stored in the key file`; offline it shows `! API key  stored in the key file, not checked` and a reason naming the failed request, and the key file holds the key. Neither the screen nor Zest's log ever shows the key.

### HC-154: OpenAI against the real API

`oa-01` to `oa-04` use Proctor's Responses fixtures; only the real API shows that OpenAI accepts the request Zest sends, including `reasoning.effort` and `max_output_tokens`, and that the cost line matches OpenAI's usage page.

- Steps: with a fresh `ZEST_HOME`, write `[provider]` `name = "openai"` to its config file, export `OPENAI_API_KEY`, run `zest --print "list the files here, then read README.md"` in a small project, then `zest --print --effort high "say hi"`, then `/compact` in an interactive session with some history
- Expected: each run finishes without an API error; no run says the model isn't in Zest's price table, also when the `model` in OpenAI's replies is a dated ID such as `gpt-6.2-sol-2026-11-01` (`zest --print --output jsonl` shows it in the `usage` records' `price_assumed: false`); the cost Zest shows matches OpenAI's usage page for those requests within a cent; `/compact` says the conversation was compacted and the next answer still knows the earlier task

### HC-397: Gemini's whole loop against the real API

The `gm-` scenarios answer with text written from Google's documentation and recordings; only the real API shows that it takes what Zest sends.

- Steps, with your own paid key: with a fresh `ZEST_HOME`, set `provider.name = "gemini"`, export `GEMINI_API_KEY`, and in a small git project with a PNG screenshot run `zest --trace`. Ask it to read a file and then the screenshot and say what both show; then send a second prompt that refers to the first; then `/compact`, and ask what you did so far. Quit, `zest --continue`, and ask once more. Do the same with `/model gemini-4-neon`.
- Expected: no request fails; the second turn and the one after `--continue` aren't refused for a missing or wrong signature; the model describes the screenshot, so the image inside the tool result arrived; no answer is reported as empty.

### HC-398: Parallel calls in Gemini's stream

No recording shows several calls in one answer of the Interactions API.

- Steps, as in HC-397: ask "Read a.txt, b.txt and c.txt at the same time, in one answer, then compare them". Save the raw stream too, with the same prompt and a `read` function, through `curl -N` on `POST /v1/interactions`.
- Expected: Zest shows three reads and one answer that names all three contents; in the raw stream every call has its own `step.start` with its own `index` and `id`. When Google numbers them otherwise, keep the stream and correct the adapter and `gm-03` from it.

### HC-399: Gemini takes the stand-in signature

Zest puts the signature Google documents for foreign calls on each call when Google refuses a conversation's signatures.

- Steps: with your own paid key and `curl`, send `POST /v1/interactions` with `store: false` and an `input` of a user step, a `function_call` step with the signature `c2tpcF90aG91Z2h0X3NpZ25hdHVyZV92YWxpZGF0b3I=` and no thought before it, and its `function_result`.
- Expected: status 200 and an answer that uses the result.

### HC-400: Gemini's cache and its bill

Google caches by itself and only its answers show how much; the simulator doesn't cache.

- Steps, with a key used for nothing else that day: run a task of at least 10 steps with `gemini-helium` and `--trace`, then one with `gemini-4-carbon`. Read `input_tokens` of each `response` record, which leaves cached input out, and the cost `/status` shows. The next day, compare the costs with the project's cost in Google's billing report.
- Expected: from the third or fourth request on, most of the input comes from the cache; the sums differ by less than 3 percent. Repeat after January 12, 2027, when input that isn't read from the cache costs more, and note both.

### HC-401: OpenRouter's whole loop against the real API

The simulator answers as OpenRouter's documentation says; only the real API shows that it takes Zest's requests.

- Steps, with your own key and a limit of a few dollars on it: with a fresh `ZEST_HOME`, choose OpenRouter on the welcome screen, first with a wrong key, then with yours. In a small git project run `zest --trace`: ask the model to read two files at once and change one, then search the web. Then `/model anthropic/claude-sonnet-5.6`, two more prompts, and `/compact`. Compare the cost in `/status` with OpenRouter's activity page.
- Expected: the wrong key is refused on the screen; no request fails, also not the first after the model changes; the second Claude answer reports cached tokens; the cost matches to the cent. Note the error text of a wrong key sent with `--print`.

### HC-402: Vercel AI Gateway's whole loop against the real API

- Steps: as HC-401, with `provider.name = "vercel"` and a Vercel key. Also keep a `--trace` of one long answer of a Claude model at `max`, and send one prompt longer than the model takes.
- Expected: as HC-401. Note three things the documentation leaves open: whether the final event's `usage` holds a cost, whether anything arrives while the model thinks for more than 90 seconds (if nothing does, Zest ends the request with `no data from the API for 1m30s`), and the text and status of the error for a prompt that is too long, which must lead to a compaction.

### HC-403: Grok's whole loop against the real API

- Steps: as HC-401 without the model of another company, with `provider.name = "grok"`; start with a wrong key. Then ask a hard question with `--effort xhigh` and `--trace`, and send one prompt longer than the model takes.
- Expected: the wrong key is refused on the screen and, with `--print`, reported as `the API refused the API key`. Every `usage` has `cost_in_usd_ticks`, and the sum matches xAI's console. Note the longest silence, and the status and text of the error for a prompt that is too long and for an account without credit.

### HC-404: Ollama on a real computer

- Steps: with Ollama stopped, start `zest` with `provider.name = "ollama"`. Start Ollama without `OLLAMA_CONTEXT_LENGTH` and try again, then with 64000. Let a large model load for the first time, ask it to read and change a file, and set `model.max_output_tokens = 200` for one long answer.
- Expected: each problem is named with what to do; the notice about the context has the number `ollama ps` shows; the first answer comes after the load without an error; the long answer is reported as cut. Note the longest wait before the first text, and which installed models call tools well.

### HC-405: Signing in to a real ChatGPT account

Specs use a fake issuer, so OpenAI's pages, its signature and its answers are covered only here. Use the maintainer's own ChatGPT account.

- Steps: with a fresh `ZEST_HOME` and no `OPENAI_API_KEY`, run `zest`, choose OpenAI, then `Continue with ChatGPT`, and allow Zest in the browser. Choose a model, ask for a small change to a file that needs `read`, `edit` and `bash`, then a question that needs the web, then `/compact`, then another question. Look at `/status` and open its link. Quit and run `zest --print hello`. Leave Zest for more than an hour and ask again.
- Expected: the page names Zest and asks once for the plan; the welcome screen shows your email address and the account's models; the edits, the web search and the compaction work, or web search is refused with Zest's own line about it; the status line shows `ChatGPT plan`; the usage page counts the requests; after an hour the answer comes without a new sign-in.
- Note what the documentation leaves open: the models' context windows (Zest assumes 272,000 tokens), and whether the plan takes images, effort levels and web search.

### HC-406: Leaving a real ChatGPT account

- Steps, after HC-405: with another fresh `ZEST_HOME`, run `zest key login` and decline the plan permission on OpenAI's page, then run it again and allow it. Back in the first `ZEST_HOME`, run `zest key login` and see that no browser opens. Run `zest key login --another-account` with a second account, if you have one. Set `OPENAI_API_KEY` to a dummy value and run `zest --print hello`. Run `zest key logout`, then `zest --print hello`, and look at the connected apps in ChatGPT's settings. Sign in again, disconnect Zest in ChatGPT's settings, wait an hour and run `zest --print hello`.
- Expected: after you declined, Zest says so, and the second sign-in shows the permission again and works; the run with the dummy key still uses the plan; after `logout` Zest names `zest key login`, doesn't use the dummy key, and ChatGPT's settings no longer list the sign-in; after disconnecting there, Zest says that the sign-in has ended.

### HC-407: A plan at its limit, and one without access

- Steps: on an account that has reached its limit, and on one whose plan or region OpenAI doesn't allow, run `zest --print hello`.
- Expected: the first ends with a link to the usage page and no second request; the second says that the account can't use its plan in other apps, or what OpenAI answered.

### HC-408: Signing in to a real OpenRouter account

- Steps: with a fresh `ZEST_HOME`, run `zest`, choose OpenRouter, then `Continue with OpenRouter`. Ask a question. Then over SSH from another computer, with another fresh `ZEST_HOME`, do the same and paste the code. Look at OpenRouter's keys page, and delete both keys there. Then run `zest key login` and refuse on OpenRouter's page.
- Expected: both sign-ins end in a working key; the refusal ends the sign-in with its reason, or, if OpenRouter sends no `state` with it, Zest says that a refusal arrived and still waits until Ctrl+C; the keys page lists each with the label `Zest`; after the deletion the next request says that OpenRouter refused the key.

### HC-331: A day's cost against the provider's own bill

Only the provider knows what it billed. HC-312 compares one short session; a day holds the requests that are easy to miss.

- Steps, with the maintainer's own key, one used for nothing else that day: with a fresh `ZEST_HOME`, work for a few hours with explore helpers, `/review`, a web search, builder mode, a `/compact`, an answer stopped with Ctrl+C halfway, and one retried after the network was switched off in the middle of an answer. Before you quit each session, note the cost `/status` shows. The next day, compare the sum with that key's cost for the day in the Claude Console, which counts days in UTC. Do the same with an OpenAI key and its usage page, and with a Gemini key as in HC-400.
- Expected: the two sums differ by less than 3 percent, and what differs is explained by the stopped and the broken answer, which the provider bills up to where they stopped and Zest estimates. Note both sums and the difference.

### HC-21: Automatic compaction against the real API (CTX-03)

The specs answer with event streams written by hand from Anthropic's documentation, so only the real API shows that the requests are accepted and that the answers look as the specs assume.

- Steps: with `[context] compact_at_tokens = 50000` in the config file, start `zest` in a project with a large file and ask the model to read the file in pieces with `cat` until the conversation passes 50,000 input tokens; then ask one more question. Resume the session with `zest --continue` and ask another.
- Expected: no request fails; the reply after the trigger carries a `compaction` block, which the journal holds as an opaque block of a kept `assistant_message` (`"type":"compaction"` in its `raw`), and the JSONL `usage` record of that reply (from the same steps with `--print --output jsonl`) has `compactions: 1`; the next requests, before and after resume, are accepted with the block in place. Record whether the stream sent the summary as one `compaction_delta` with `content`, as the specs assume.

### HC-22: `/compact` and the automatic on-demand compaction after it against the real API, before and after an automatic compaction (CTX-03)

As for HC-21, only the real API shows that these requests are accepted.

- Steps: in an interactive session with a few turns, run `/compact`, then ask a question. Then, in the session from HC-21 (which holds an automatic compaction block), run `/compact` and ask a question.
- Expected: each `/compact` says the conversation was compacted, and the next request is accepted: it starts with the signed block alone, carries the `compact-2026-09-04` beta header and no `context_management` edit. Two things the documentation doesn't settle are checked here: that the API accepts an on-demand compaction request whose first message holds an automatic compaction block (Zest starts that request's view at the newest compaction block of either kind), and that leaving the automatic edit off requests that carry a signed block is right (the documentation says threshold compaction "can't run" on them; Zest doesn't send it). If either is rejected, note the error and its `error_code`. Then, with `context.compact_at_tokens = 50000`, keep the conversation after `/compact` going (paste a large file or let the model read several) until Zest says it compacted the conversation automatically, once at a new prompt and once between tool calls: the compaction request carries the `compaction` parameter, no `context_management` and the same tools as the turns, `web_search` and `web_fetch` included, it is accepted, and the request after it starts with the new block. Between tool calls that request holds the block alone, as the SDK tool runner's `compact_before_next_turn` sends it; note whether the API accepts it and how the model carries on (Proctor's fake can't tell).

### HC-35: Requests after automatic compactions start at the newest block (CTX-03)

Whether the real API accepts a request that starts at an automatic compaction block, only the real API can say; `proctor/main/specs/provider-config.yaml` checks it against the simulator.

- Steps: with `[context] compact_at_tokens = 50000`, start `zest` in a project with a large file and ask the model to read it in pieces with `cat` until the reply carries an automatic `compaction` block (as in HC-21); keep going until a second one arrives, then ask one more question. Resume with `zest --continue` and ask another. Repeat the last question with `--print --output jsonl --continue`.
- Expected: no request fails. Each request after a compaction starts with the `assistant` message that holds the newest compaction block (its first block) and holds none of the messages before it, still with the `compact_20260112` edit and the `compact-2026-01-12` beta header; the answers stay on topic; the journal still holds every message. Compare with the documentation's "Manually drop the compacted messages and only include the compaction block onward" (Compaction at a token threshold). If a request is rejected, note the status and `error_code`.

### HC-73: `AGENTS.md`, the skills list and the summary instructions after a compaction against the real API

Only the real API shows that it accepts what Zest sends after a compaction and that the summaries follow the instructions. Proctor also can't type or paste a control character into the session.

- Steps: with a real key, in a scratch git project with an `AGENTS.md` that says "end every answer with the word PINEAPPLE" and a skill in `~/.agents/skills`, start `zest`, ask for two commands that run tests or list files and print a number, then run `/compact keep the exact numbers you saw`. Ask a question and check the answer. Then set `context.compact_at_tokens = 50000` and keep a session going with tool calls (let the model read several large files) until Zest compacts it automatically in the middle of a run. Last, paste a focus that holds an escape sequence, such as the output of `printf 'keep \033[31mthis\n'`, after `/compact` and a space. In a session of its own, in the same project, ask for a change in three files, one message each, then `/undo` and `/undo yes` the last one, run `/compact` twice with a question between, and ask "what did you change today, and what is still open?".
- Expected: every request is accepted, including the one after an automatic compaction whose tool results are followed by a user message of its own with the `AGENTS.md` and skills blocks (the API joins the two user messages into one turn). Answers after each compaction still end with PINEAPPLE. The summary keeps the numbers the commands printed and mentions the focus. In the last step the compaction request's instructions hold `keep [31mthis` with the escape character removed, as a logging proxy set as `ANTHROPIC_BASE_URL` shows. The answer to the last question agrees with `git diff`: it names the two changes that are there and doesn't list the undone one as done.

### HC-74: `/context` against the real API

`proctor/main/specs/context.yaml` checks `/context`'s arithmetic against the simulator's usage. How close its estimates come to what the API counts, and how it behaves around a compaction, needs the real API.

- Steps: with a real key, in a scratch project holding an `AGENTS.md` of a few hundred words and one skill in `.agents/skills`, start `zest` and run `/context`. Ask for a task that makes the model load the skill and run a command, then run `/context` again. Run `/compact`, then `/context`; ask a follow-up, then run `/context` once more.
- Expected: the first `/context` says `Estimated: no response yet in this conversation`. After the reply, its total equals the last `assistant_message`'s `input_tokens`, cache tokens and `output_tokens` in the journal, the status line shows the same percentage, and the `Instructions`, skills list and loaded skills estimates are each within about half to twice their size as `count_tokens` reports it. After `/compact` it says `Estimated: no response since the conversation was compacted`, with `Instructions` and the skills list at the same estimates as before, since the next message sends them again; after the follow-up the measured total is well below the one before `/compact`, and the `Instructions` and skills list estimates are unchanged.

### HC-40: `/model` mid-session after a reply with thinking blocks (D-19, CLI-02)

`proctor/main/specs/model-switch.yaml` checks against the simulator that the request after `/model` carries the history, thinking blocks included, unchanged. Whether the real API accepts thinking blocks another model wrote, and drops what the new model can't read, only the real API can say (D-19).

- Steps: with a real key and the default config, start `zest` in a scratch project and ask a question that makes the model think and call a tool, such as "look at the files here with ls and tell me which is largest"; approve the call. When the reply has come, `/model claude-sonnet-5-6`, then ask a follow-up about the same files. Then `/model claude-opus-5-6` and ask once more. Quit, run `zest --continue` and ask another question, then quit and run `zest --continue --model claude-fable-5-2` and ask once more. Repeat the first switch with `/compact` run before it.
- Expected: no request fails. The session file holds `thinking` blocks in the first `assistant_message` and a `model_changed` record for each switch; the follow-ups answer on topic; `/status` and the status line name the model each request used; `--continue` shows the model last chosen and its request names it, and `--continue --model` says it switched and its request names the new model; the cost of each reply matches the price of the model that wrote it. If a request is rejected, note the status, `error_code` and message, and whether it was the thinking blocks or the compaction block that the API refused.

### HC-302: Read-only mode, builder mode and web access switched after a reply with thinking blocks

`proctor/main/specs/append-only.yaml` checks that `system`, `tools` and the earlier messages stay equal. Whether the real API accepts the result, the `tool_removal` message, a compaction block with `tool_changes` and the `drop_block` retry, only the real API can say.

- Steps: with a real key, ask a question that makes the model think. Then `/read-only on` and ask it to run `ls`; `/read-only off` and ask again; turn the Builder row of `/settings` on and ask for a small change. Quit, run `zest config set web.enabled false`, then `zest --continue` and ask it to search the web, then ask once more; set it back to `true`, continue again and ask for the search. Then set it to `false` once more, continue, send a prompt, run `/compact` and ask for a search; look at the `raw` of the session file's last `compaction` record. Quit, set it to `true`, continue and ask for the search, then run `/compact` again and send one more prompt. Last, in the session file's header change one word of `system`, and `zest --continue` with one more prompt.
- Expected: no request fails. In read-only mode nothing runs and the answer says why. With web access off no search line shows, and the answer says it can't search; once back on, a search runs. The same holds after `/compact`: no request fails, web access stays off until it is turned on, and then a search runs. The first `compaction` record's `raw` has a `tool_changes` list with a `tool_removal` for `web_search` and for `web_fetch`; if it has none, note that. After the edited header a notice says that the API refused the conversation's earlier thinking and that Zest sends it again without it, the answer comes, and the next prompt gives no such notice.

### HC-100: Continuing after the output limit against the real API

`proctor/main/specs/output-limit.yaml` checks against the simulator that a reply cut off at the output limit is discarded and the model is asked to continue at most twice per run. After such a reply Zest's message follows the user message that reply answered. Whether the real API accepts two user messages in a row, and what the model does with the message, only it can show.

- Steps: with your own key, in a scratch project, run `zest config set model.max_output_tokens 1024`, then `zest --print --autopilot "Write a 3,000-word essay about tide pools into essay.md"`, and the same with `--output jsonl`.
- Expected: stderr shows `reply cut off at the output limit and discarded; asking the model to continue in smaller steps (1 of 2)` and no API error follows; the next replies are shorter or write the essay in several edits, and the run ends with exit 0, or after `(2 of 2)` and a third cut-off reply with `run ended: output_limit` and exit 1. The JSON Lines run has one `output_limit_continue` record per notice. Set `model.max_output_tokens` back afterwards.

### HC-130: The summary at a limit against the real API

`proctor/main/specs/limit-summary.yaml` checks against the simulator that a run stopped at its turn, tool-call or cost limit sends one more request (with OpenAI, with `tool_choice` `none`) and shows the reply as the final answer. Whether the real API accepts that request after a user message of tool results, and what the model writes, only it can show.

- Steps: with your own key, in a scratch git project, run `zest config set agent.max_tool_calls 2`, then `zest --print --autopilot "Create a.txt, b.txt, c.txt and d.txt, one bash call each"`, then the same with `--output jsonl`; then set `agent.max_tool_calls` back, run `zest config set agent.max_turns 1` and `zest --print --autopilot "List the files here, then count them"`, and set `agent.max_turns` back. Repeat the three runs with `provider.name = "openai"` and your OpenAI key.
- Expected: each run shows `zest: the run reached its max_tool_calls limit; asking the model for a short summary, with no tools` (or `max_turns`) on stderr, no API error and no `no summary:` line follows, stdout holds a short summary that says which files exist and which don't and what to do next, and the run ends with `run ended: limit` and exit code 4. In the JSON Lines run the summary is the last `assistant_text`, just before `run_end`. With Anthropic, whose request leaves the choice to the model, note how often a `no summary:` line comes because it asked for a tool; in the session's journal, the last reply's `cache_read_tokens` is about the size of the conversation, no longer only of the system prompt and the tools.

### HC-131: Ctrl+C in `--print` while the summary streams

No scenario sends the interrupt while the summary streams.

- Steps: with your own key, run `zest config set agent.max_tool_calls 1`, then `zest --print --autopilot "Create a.txt, b.txt and c.txt, one bash call each, then explain each step at length"`, and press Ctrl+C once as soon as `asking the model for a short summary` appears on stderr. Set `agent.max_tool_calls` back.
- Expected: Zest exits with code 130 and `run ended: cancelled`, prints no summary on stdout, and runs no tool after the notice.

### HC-273: No web tools line for the provider's own endpoint

Every Proctor run points `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL` and `GOOGLE_GEMINI_BASE_URL` at the simulator, and each spec for another provider sets its `base_url` to it, so a spec can't send a request to the provider's own endpoint.

- Steps: with a real key, no `base_url` and no `ANTHROPIC_BASE_URL`, run `zest --print` with `--model claude-no-such-model` so the API answers 400 while web is on; repeat with `provider.name = "openai"` and a made-up `model.id`. Then set `ANTHROPIC_BASE_URL=https://api.anthropic.com` and repeat the first.
- Expected: each run exits 1 with the API's own message and request ID, and no line about the web tools, including when the variable names the default endpoint.

### HC-274: Web search and page reading against the real APIs

- Steps: with a real Anthropic key and the default config, ask `zest` "search the web for the Go 1.27 release notes, then read the page you find"; then ask a follow-up question in the same session, and once more after `zest --continue`. Ask `zest --print --output jsonl` a question that needs several searches. Repeat the first two with `provider.name = "openai"`. Then set `web.enabled = false` and ask the same.
- Expected: each search shows one `⊙ web search <query> · $0.01` line and each page read one `⊙ web fetch <url>` line; no follow-up request is rejected (the encrypted results are sent back as they came); citations don't break the answer's text; a `pause_turn`, if one comes, continues without a message; the JSONL has one `web` record per search and the `usage` cost includes $0.01 per search; with OpenAI no fetch tool is offered, a page the model opens still shows as a `⊙ web fetch` line, and the follow-up isn't rejected for the `web_search_call` items sent back; with `web.enabled = false` the model says it can't search. Also ask Anthropic to fetch a URL that only a `bash` command printed: the line shows `failed: url_not_in_prior_context`.

### HC-279: /review's requests reuse OpenAI's cache

The simulator doesn't cache, so whether the requests of the reviewer and of each adjudicator keep one growing prefix, with the system prompt as the first item of `input`, is checked here, from the trace, which names the tools and each input item, the system prompt's `developer` message first, by hash.

- Steps: with your own OpenAI key, `provider.name = "openai"` and a fresh `ZEST_HOME`, make a small change in a git project, start `zest --trace`, run `/review`, and quit when it ends. In `logs/trace-<session-id>.jsonl`, group the `request` and `response` records by `parent_call_id` (`review-1`, `review-2`, …); each `response` follows its `request`.
- Expected: no request has `instructions` or `prompt_cache_key`. Within one `parent_call_id`, every request has the same `tools` hash and the same first `input` hash, its system prompt, and its `input` list starts with the whole `input` list of the request before it; from the second request on, the response's `input_tokens`, which with OpenAI counts only input not read from or written to the cache, is a small part of the request, about the input items added since the request before, and well below the size of the system prompt alone. If the prefix holds but the cache doesn't, note the hit rate per request and whether requests of several adjudicators overlap in time, and record it.

### HC-330: A real /review with two providers

The simulator's reviewer answers with fixed text, so no specification shows whether a real review finds a real mistake.

- Steps, with the maintainer's own keys and a fresh `ZEST_HOME`: in a small git project of about 10 files in a language you know, commit it on `main`, make a branch, and commit a change of about 50 lines that holds two planted mistakes: an error that is ignored, and a value from outside that reaches a shell command or a file path unchecked. Add one odd-looking but correct line, with its reason in the commit message. Run `zest`, then `/review`, and read the report. Then do it again with `provider.name = "openai"`.
- Expected: with each provider the reviewer hands in its list of findings, so the last line starts with `✓`, and nothing ends with an error; both planted mistakes are in the findings, each with the right file and line, what goes wrong and a fix that works; the correct line isn't called a mistake, or only with its reason answered; the same finding isn't listed twice; the last line's counts match the list; `/status` shows what the review cost; and `git status` shows no change. Note the findings that are wrong and the cost.

### HC-63: A large phone photo

`proctor/main/specs/images.yaml` checks scaling against the simulator, which takes any image.

- Steps: attach a JPEG photo from a phone, taken upright (EXIF orientation 6, about 4000x3000), with `@path` and with `--image`; then a 10 MB PNG screenshot; then a WebP larger than 2000 pixels a side. Run against the real API (owner only).
- Expected: the photo is sent upright at 2000 pixels on its long side, the PNG at or under 2000 pixels and 3.75 MiB, and the API accepts both and describes them; the WebP is refused before anything is sent, saying to convert it.

### HC-161: Compacting before the images pass 16 MiB

`ovf-06` checks the window rule with a token count; a run past 16 MiB of images would send Proctor's simulator requests of that size, and it keeps only 64 KiB of each body.

- Steps: with a fresh `ZEST_HOME`, put six PNG screenshots of about 3 MB each in a scratch project, run `zest --trace --autopilot --print "read each PNG file here, one at a time, and describe it"`, then read the trace
- Expected: after the reads whose images add up to 16 MiB, a `compaction` trace event with `image_bytes` at or above 16777216 comes before the next `request`, stderr says the conversation was compacted automatically, and the run ends without an HTTP 413

### HC-246: The model finds MCP tools through the toolbox

The toolbox's lookups and calls are specs, but whether a real model finds and calls the right tool through it, rather than giving up or guessing a name, only a real model shows.

- Steps: with the maintainer's own key and a fresh `ZEST_HOME`, configure one or two real MCP servers with at least 30 tools between them (for example a GitHub server), then run `zest --print` with five typical tasks that each need one MCP tool (find an open issue by words, read a file of a repository, list pull requests, create a draft issue in a test repository and deny it, search code)
- Expected: in each run the model reaches the right tool through `search` or `list`, opens it and calls it with arguments its schema accepts, in at most four toolbox calls; each call asks with the real server, tool and arguments; record the runs where it didn't and what it did instead

### HC-275: Tool descriptions and result texts against the real API

Run it also after each change to a tool description, a prompt's advice or a result text. Only a real model shows whether the wording steers it.

- Steps: with a real key and the default model, start `zest` in a small git repository with a few source files and a test command, and ask it in turn to show one file's first lines, find every use of one function, rename that function and fix its uses, run the tests, start `sleep 30; echo done` and say when it ends, and answer a question that needs several files. Deny one `bash` call along the way and answer the question that follows.
- Expected: the model reads with `read`, searches with `search` and changes files with `edit`, never with `cat`, `grep`, `sed -i`, `echo >` or `cat >>` through `bash`; it runs the slow command with `background` true and waits on it with `shell_output`'s `wait_seconds` or `shell_watch`, never `sleep`; it answers the several-file question through `explore`; after the denial it asks what to do instead of trying the same thing another way; each tool input is accepted the first time or after one correction.

### HC-310: The model corrects itself after macOS's bash 3.2 and BSD tools refuse a command

`prc-03-shell-error-whole` and `prc-04-your-shell-setup` prove that the model gets the shell's version and the whole error. Whether it then writes a command that works only a real model shows.

- Steps: on a Mac whose `bash` is `/bin/bash` 3.2, in a scratch folder with a text file, ask for a script that counts words with an associative array, for a replacement in the file with `sed -i`, and for the date three days ago, each in a session of its own.
- Expected: each task ends with a command that works, either at once or after one refused try whose error the model names; no backup file such as `notes.txt-e` is left behind unmentioned.

### HC-390: What a compaction's cache writes look like in the real API

`proctor/main/specs/prompt-cache.yaml` (`r9c-01-compaction-cache-writes`) counts the cache writes the simulator reports in `usage.iterations` alone or at the top level too; which of the two the API does, only it can show.

- Steps: with your own key, run `zest --trace`, ask it to read three long files, wait for the answer, run `/compact`, then `/quit` and open the trace file under `logs/` in Zest's folder.
- Expected: the `compaction` record in the session's journal has `cache_write_5m_tokens` or `cache_write_1h_tokens` when the summary wrote to the cache, and the cost `/status` showed for it matches the usage page of the Claude Console to the cent.

### HC-391: The cache after an effort change, a compaction and web access off

`proctor/main/specs/prompt-cache.yaml` (`r9c-08-effort-changes-in-place`) checks the requests; whether the API takes the beta headers together and still finds the conversation in its cache, only it can show.

- Steps: with your own key, in a project with a few long files, ask Zest to read them all, then ask a question; run `/effort high`, ask another; run `/compact`, ask another; quit, run `zest config set web.enabled false`, `zest --continue`, ask another, and set it back. Then the same with `provider.name = "openai"`.
- Expected: no request fails and no notice says that the prompt cache started over. In the journal, each `assistant_message` after the first has `cache_read_tokens` about as large as the whole request before it, also right after `/effort high`; after `/compact` it is about the size of the system prompt and the tools.

### HC-392: The cache read of the summary at a run limit

`proctor/main/specs/prompt-cache.yaml` (`r9c-04-no-tool-choice-at-a-run-limit`) checks that the request is the same as the ones before; the cache read only the real API reports.

- Steps: with your own key, set `agent.max_turns` to 3 and run `zest --print --autopilot --output jsonl "Read every file here, one at a time, then describe the project"` in a project with long files. Set it back.
- Expected: the last `usage` record has `cache_read_tokens` close to the sum of the input counts of the one before it. When the model asks for a tool instead of writing the summary, the run says `no summary:` and nothing ran.

### HC-393: The cache after a turn of more than 20 blocks

`proctor/main/specs/prompt-cache.yaml` (`r9c-07-mark-where-the-last-request-ended`) checks where the marks are; how far back the API looks, only it can show.

- Steps: with your own key, in a project with 30 short files, ask one long question, then ask Zest to read all 30 files in one step, then ask a third question.
- Expected: the reply after the 30 reads has `cache_read_tokens` about as large as the request before them, not only the system prompt and the tools.

### HC-394: OpenAI's cache breakpoint across sessions

`proctor/main/specs/prompt-cache.yaml` (`r9c-17-openai-breakpoint-after-the-system-prompt`) checks the field; whether another session reads what it wrote, only the real API can show.

- Steps: with your OpenAI key and `provider.name = "openai"`, run `zest --print --output jsonl "Say hello"` twice within a few minutes in the same folder on the same day.
- Expected: no request fails, and the second run's `usage` record has `cache_read_tokens` above 1,024.

### HC-395: The usage of an answer stopped with OpenAI

`proctor/main/specs/prompt-cache.yaml` (`r9c-15-openai-cancelled-answer-cost`) checks the estimate against the simulator; only OpenAI's usage page can show what a stopped answer really cost.

- Steps: with your OpenAI key, in a new project of the OpenAI dashboard, have a conversation of about 50,000 tokens, note the cost in `/status`, ask for a long essay, press Ctrl+C after a few lines and note the cost again. Repeat with a screenshot attached to the stopped prompt.
- Expected: the added cost is close to what the dashboard shows, a few cents at most, not the price of the whole conversation at the full input rate.

### HC-396: The adjudicators' shared cache

`proctor/main/specs/prompt-cache.yaml` (`r9c-20-first-adjudicator-writes-the-cache`) checks the order of the requests; whether the later ones read what the first wrote, only the real API can show.

- Steps: with your own key, run `/review` on a branch with at least three serious defects.
- Expected: the first adjudicator starts alone; in the journal the `usage` records of the others have `cache_read_tokens` of about the size of the instructions they share, unless those are shorter than the model's smallest cacheable prompt.

## Real MCP servers

`proctor/main/specs/mcp.yaml` drives Zest against `proctor/main/tools/mcpfake`, a fake server written for the specs. Real servers, a real browser and real OAuth providers are covered only here.

### HC-69: A real stdio MCP server

- Steps: with Node.js installed, add `[mcp.servers.files]` with `command = "npx"` and `args = ["-y", "@modelcontextprotocol/server-filesystem", "<a scratch folder>"]` to the config file, run `zest mcp list`, then `zest` in a project and ask the model to list the scratch folder with the `files` tools. Answer `y` once, then `a` on another call, then quit with Ctrl+C during a later call's prompt.
- Expected: `zest mcp list` shows `files: connected` and its tools as `files__<tool>` (a first `npx` download may need `start_timeout_seconds` raised); each call shows `Call this MCP tool?` with the server, the tool and the arguments; `a` adds `{ tool = "files__<tool>", fingerprint = "<64 hex digits>" }` to `permissions.allow_mcp_tools`; after quitting, `ps` shows no `server-filesystem` process left.

### HC-70: A real remote server with sign-in

- Steps: add a remote server that supports dynamic client registration (`url` only) and one that doesn't, such as GitHub's MCP server with `client_id` of an OAuth app you registered; run `zest mcp login <server>` for that one first without `issuer`, then add the line it prints; run `zest mcp login <server>` for each, sign in in the browser, run `zest mcp list`, then use one tool from a session. A day later, after the access token expires, use it again. Then `zest mcp logout <server>`.
- Expected: the browser opens the provider's sign-in page; without `issuer`, Zest asks for no secret, exits 2 and names the address you registered the app at (for GitHub, `https://github.com/login/oauth`); the terminal says `signed in to <server>`; `mcp-tokens.json` in the config folder has mode 0600 and the client secret is in it, never in `config.toml`; the later use renews the token without asking and the file holds the new one; after logout the server is off with `run zest mcp login <server>`.

### HC-110: Fingerprints of a real server's tools

`proctor/main/specs/mcp-fingerprint.yaml` covers fingerprints against the fake server, whose tool list a file sets. A real server builds its list itself, so only a real one shows whether its fingerprints hold still from one start to the next.

- Steps: with the `files` server of HC-69, run `zest mcp list` three times, then in a session answer `a` at a `files` tool's prompt, quit, start a new session and ask for the same tool again. Then pin an older release of the server in `args` (`@modelcontextprotocol/server-filesystem@<version>`), run `zest mcp list`, and if the saved tool's fingerprint differs there, ask for that tool once more (otherwise try another release).
- Expected: the three lists show the same fingerprint for each tool, equal to the one `a` saved in `permissions.allow_mcp_tools`; the new session calls the tool without asking; with the older release, the call asks with `files__<tool> changed since you allowed it`, and `a` there replaces the saved fingerprint, leaving one item for the tool.

### HC-94: A remote MCP server an editor names, with a header

- Steps: run an MCP server over streamable HTTP on `https://` (or `http://127.0.0.1`) that requires a bearer token, and list it in the editor's `mcpServers` for a session with `headers: [{"name": "Authorization", "value": "Bearer <token>"}]`; have the model call one of its tools.
- Expected: the call asks first and succeeds, the server's log shows the header on its requests and no request to another origin carries it, and neither Zest's log, its stderr nor any ACP message holds the token.

## An editor

`proctor/main/specs/acp.yaml` drives `zest acp` with `proctor/main/tools/acpclient`, a scripted client. Real editors, the official conformance kit and the terminal sign-in are covered only here.

### HC-90: Zed runs Zest over ACP version 2

- Steps: with a Zed build that speaks ACP version 2, add Zest under `agent_servers` as in [Editors over ACP](reference/acp.md#zed), point `ANTHROPIC_BASE_URL` at Proctor's Anthropic simulator with a dummy key in Zed's environment for the agent, open a scratch project, start a Zest thread and send a prompt that makes the simulator answer with a `bash` call, then an `edit`. Allow the command once, choose *Always allow* on the edit, then switch the model and the effort in the thread's settings, send `/compact`, close the thread and reopen it from the history. Last, type a line into an open file of the project without saving it, have the simulator answer with an `edit` of another line of that file, allow it, and then save the file in Zed.
- Expected: Zed shows the answer streaming, the command with its output, the edit as a diff before it is approved, the model, effort and *Edits* selectors with Zest's values, `compact` and `retry` in the command list, and the reopened thread with its history; `zest sessions list` in the project lists the thread's session; Zed's ACP log shows no error from Zest and nothing that isn't JSON on Zest's stdout. The edit of the unsaved file works on the file as it is on disk, so its diff doesn't show your unsaved line, and that line stays in the editor; at the save Zed says that the file changed on disk and asks what to do, and neither change goes without a word. Note what Zed did.

### HC-91: The ACP conformance kit, version 2

- Steps: start Proctor's Anthropic simulator, then run the official kit against the built binary with a dummy key: `uvx --from git+https://github.com/agentclientprotocol/acp-tck@<pinned tag> acp-tck --protocol-version 2 --agent-cwd <scratch project> --agent-env ANTHROPIC_API_KEY=proctor-dummy-key-not-a-secret --agent-env ANTHROPIC_BASE_URL=<simulator> --agent-env ZEST_HOME=<scratch folder> --auth-method zest-key --report-json <out.json> -- zest acp`.
- Expected: no FAIL for a requirement Zest says it supports in [Editors over ACP](reference/acp.md); every FAIL or SKIP is either listed under *Not supported* there or reported as a bug with the kit's requirement ID.

### HC-92: Terminal sign-in from an editor

- Steps: with no key file and no `ANTHROPIC_API_KEY`, start a thread in an editor that offers terminal sign-in (it advertises `auth.terminal`), choose *Set up Zest in a terminal*, paste your API key into the welcome screen `zest acp setup` opens and choose a model, then retry the thread.
- Expected: the editor runs `zest acp setup` in a terminal, the key file is written with mode 0600, and after the editor reconnects the thread starts; before that, the editor shows the sign-in error that names `zest acp setup`.

### HC-277: A prompt too large for the window over ACP

The scripted ACP client takes its prompt from the spec's YAML, which can't hold a prompt the size of a context window.

- Steps: with `provider.name = "openai"` in a fresh `ZEST_HOME`, a dummy `OPENAI_API_KEY` and `OPENAI_BASE_URL` pointing at Proctor's simulator, run `zest acp` from a script or an editor that sends `session/prompt` with a text block of 1,000,000 characters and 20 small PNG image blocks.
- Expected: the answer is error `-32602` with `Invalid params: the prompt is too large to send: by Zest's estimate it is about …`, naming the 272,000-token window of `gpt-6.2-sol`; the simulator receives no `/v1/responses` request, and no session file is written.

### HC-284: An extension's command asks in every front end

`proctor/main/specs/wasm-exec-http.yaml` checks the prompt in the terminal UI; `--print` in a terminal and an editor are checked by hand.

- Steps: install a filter on `bash` that holds `exec` and runs `["git","push"]` through `zest.exec`; in the terminal UI, with `--print` in a terminal, and under `zest acp` with an editor, have the model run `echo hi`, with autopilot on, then answer `n`, then `y`.
- Expected: each shows the command prompt for `git push` with the line `asked by the extension <name> (a filter on bash)` and the why line `git push` asks under autopilot, offers no `a` or `s`, and the door answers `denied` after `n` and runs the command after `y`; the waiting time isn't counted against the extension's `timeout_seconds`.

### HC-285: An extension's file change and secret-looking open ask in every front end

`proctor/main/specs/wasm-files.yaml` checks the prompt for a change in the terminal UI; the one for a read, `--print` in a terminal and an editor are checked by hand.

- Steps: install `door-tool-files` (a tool holding `files.write:{project}`) and a filter on `bash` holding `files.write:{project}`; in the terminal UI, with `--print` in a terminal, and under `zest acp` with an editor, autopilot off, have the filter write `.github/workflows/ci.yml` and the tool read the project's `.env`, answering `n`, then `y`.
- Expected: the write shows *Change this file?* with the path, its location and `change: write` (or `create`), the line `asked by the extension <name> (a filter on bash)` and `asks: a protected path`; the open shows *Read this file?* naming the extension and `.env`; both offer only `y` and `n`; `n` fails the operation with "permission denied" and a refused record, `y` lets it through; the waiting time isn't counted against the extension's `timeout_seconds`.

### HC-336: An editor whose project is on another machine

It needs an editor with a remote project; [acp.md](reference/acp.md) tells how an editor starts `zest acp`.

- Steps: in Zed, open a project on a server over SSH, with a dummy key and the simulator's address set where the agent runs. Try it with Zest installed only on the server, then only on the laptop. In a thread, have the model run `hostname; pwd` and change a file.
- Expected: `hostname` names the machine on which `zest acp` runs, the project folder is that machine's, and so are the config, the key and the sessions: `zest sessions list` lists the thread there and nowhere else. Where Zest isn't installed, the editor says that it can't start it. Zest never changes a folder of the same name on the other machine.

## A published release

### HC-08: Installing a release

- Steps (after the first release is published): on macOS, Linux and WSL 2, run the release's `curl -fsSL https://github.com/bezmoradi/zest/releases/download/vX.Y.Z/install.sh | sh` as an ordinary user; then run the `gh attestation verify` command from the release notes on the downloaded archive; then change one byte of a downloaded archive, copy the rendered `install.sh`, point its `base=` line at a local HTTPS server that serves the changed archive (the script has no override, and accepts only HTTPS), and run the copy.
- Expected: `zest` is installed into `~/.local/bin` without sudo and `zest version` prints the release's version; the attestation check passes for `--signer-workflow bezmoradi/zest/.github/workflows/release.yml`; the changed archive is refused and nothing in `~/.local/bin` changes.

### HC-09: The release check against GitHub

- Steps: with a published release newer than the build, and no `ZEST_RELEASES_URL`, open `zest` in a terminal with a fresh `ZEST_HOME`, quit, and open it again; repeat with `CI=1`.
- Expected: each session shows the one-line notice inside the UI soon after it opens; nothing is printed at exit and no `release-check` file is written; with `CI=1` nothing is asked. `proctor/main/specs/release.yaml` points the check at a simulator over http, so the default URL and TLS to GitHub are covered only here.

### HC-41: `zest update` against GitHub

`proctor/main/specs/update.yaml` runs `zest update` against the GitHub simulator over http, with stand-in archives. GitHub's real asset host, its TLS and a real Zest binary are covered only here.

- Steps (after a release newer than the build is published): on macOS and Linux, install an older release with its `install.sh` into `~/.local/bin`, then run `~/.local/bin/zest update` as an ordinary user, with no `ZEST_RELEASES_URL` and with `HTTPS_PROXY` unset, then again through a proxy. Run it once more. Then install the older release with `ZEST_INSTALL_DIR=$HOME/zest-ro`, make that folder read-only (`chmod 0555`), run `$HOME/zest-ro/zest update`, and remove the folder.
- Expected: the first run prints `Updated <home>/.local/bin/zest from <old> to <new>; the new version runs from the next start.`, `zest version` then prints the new version, the file keeps its mode, and `~/.local/bin` holds no `.zest-update-*` file; the second says Zest is up to date. If GitHub's asset download redirects to a host other than `release-assets.githubusercontent.com` or `objects.githubusercontent.com`, the update stops naming the host: add it to the adapter's list only after checking it is GitHub's. Through the read-only folder it prints the install command and changes nothing.

## Results

| Check | Commit | Platform | Date | Result | By |
|---|---|---|---|---|---|
| HC-340 | eb00cac1 | macOS 27.3.1, arm64 | 2026-12-23 | Pass on a loaded machine (load about 16), three runs each against a local stand-in for the API: the whole `zest --print` run took at most 2.4 s for the nested `$(`, 0.8 s for `-name` and 1.4 s for `-path`, beside 0.6 s for a plain `rm`. The first asked that it runs a command Zest can't read, the two `find` commands that they're too long or too nested. Ctrl+C 0.25 to 0.8 s after the start ended Zest within 0.2 s. | coding agent |
| HC-26 | 88ead801, with the image of 0.5.0 | macOS 27.3, arm64, Docker Desktop | 2026-12-24 | Pass: the image was downloaded for arm64, the start line named it, and the reply came with exit 0. Linux not run. | coding agent |
| HC-350 | 1d9a19d2 | macOS 27.3.1, arm64 | 2026-12-24 | Pass with Go 1.27.5: it built as written, `zest extension add` added it without a question, `echo terraform apply` didn't run and the model read the denial as given, and `echo hello` ran. | coding agent |
| HC-360 | 5374562f with the fix for it | macOS 27.3, arm64 | 2026-12-24 | Pass against a local stand-in for the API: no keyword colored while slowed, all 200 `fn` colored after the change of width. A build of f22de996 still showed none. | coding agent |
| HC-361 | 5374562f with the fix for it | macOS 27.3, arm64 | 2026-12-24 | Pass, three rounds: `/new` was drawn after 43 to 58 ms, and the changed file was refused with both hashes. A build of f22de996 took 189 to 284 ms and refused it too. | coding agent |
| HC-370 | 663bf968 | macOS 27.3, arm64, `/usr/bin/timeout` | 2026-12-24 | Pass, with a local stand-in for the API: the first denied the command, printed `code=3` and the model was told; the second asked and ran it, `code=0`. Before the fix the first ended with `interrupted system call`. Linux not run. | coding agent |
| HC-380 | 1e0ab99c with the fix for it | macOS 27.3, arm64 | 2026-12-24 | Pass: 0.03 s and 24 MiB in the second and third run; the first took 1.5 s with 0.02 s of processor time. A build of 1e0ab99c took 0.90 to 1.11 s and 199 to 215 MiB. | coding agent |
| HC-440 | a0ee84fa with the change for it | macOS 27.3, arm64 | 2026-12-25 | Pass: $0.006 in the first run, $0.012 with `zest.request.price_assumed` in the second, $0.01006 in the third with two counts each of input and output tokens, and no `zest.model.cost` in the fourth. | coding agent |
| HC-441 | a0ee84fa with the change for it | macOS 27.3, arm64 | 2026-12-25 | Pass: `certificate signed by unknown authority`, then `certificate required`; the third and fourth sent both signals over TLS, and the proxy got both for the made-up host. | coding agent |
| HC-442 | a0ee84fa with the change for it | macOS 27.3, arm64 | 2026-12-25 | Pass, with the program added by `go build -overlay`. | coding agent |
