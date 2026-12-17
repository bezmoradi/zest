# Evals

The model-in-the-loop eval suite (PRD Section 11.3) runs `zest --print --autopilot --output jsonl` inside each benchmark task's container through [Harbor](https://github.com/harbor-framework/harbor), then turns Zest's JSONL and Harbor's results into one report. Only the maintainer runs it with a real key (D-18). Everything else, including the self-test below, uses a dummy key and Proctor's simulator.

## What is pinned

| What | Pin |
|---|---|
| Harbor | 0.28.0, installed from `evals/requirements.txt` with `--require-hashes --only-binary :all:` (no source builds, so no install scripts run) |
| Terminal-Bench | `terminal-bench/terminal-bench` 4.1.0, `sha256:5881c1b1c74a96f07baef00a7c869e09802704bc0dc912c870e7acccc11440da` (66 tasks) |
| SWE-bench Verified | `swe-bench/swe-bench-verified`, `sha256:b934b0cc3dc800fe945eaf9f1623329db97ee3133c706d20644524c7759fb341` (500 tasks, the registry's latest on 2026-12-10) |
| Task set | `evals/tasksets/baseline.json`: 30 Terminal-Bench and 10 SWE-bench Verified tasks, 5 trials each. Its status is **proposed** until the maintainer confirms the split; the selection rule and seed are in the file |
| Token cap | 2,000,000 tokens per trial (input, cache reads, cache writes and output together) |

The report repeats these, plus the model ID, the API version and beta header Zest sends, Zest's version and commit, the job config's hash, Zest's spending limit, the interval method and the cost. The commit ends in `-dirty` when the checkout has any uncommitted change or untracked file outside `evals/out` and `evals/tasksets`, the eval harness included; the task set is recorded by its own hash.

## How a trial runs

1. `evals/zest_harbor/prepare.py` downloads each dataset by digest, copies the selected tasks, pins `FROM --platform=linux/amd64` on base images named `*.x86_64.*` (SWE-bench's images exist only for x86-64, so on Apple silicon they run under emulation; don't set `DOCKER_DEFAULT_PLATFORM` instead, because Harbor's egress probe then fails and Harbor refuses every trial) and sets each task's `[agent]` section to `network_mode = "allowlist"` with only the task's own `allowed_hosts` (empty for every task today). It edits those two lines in place, leaving the rest of the file as it was, and checks that the result reads as the original plus those two keys; a `task.toml` it can't edit that way (for example an `[agent]` written as an inline table) stops prepare with the file's name. The run adds the model API host with Harbor's `extra_allowed_hosts`. Setup keeps the task's own policy, so installing the agent still works.
2. The adapter, `evals/zest_harbor/agent.py` (`ZestAgent`, a Harbor `BaseInstalledAgent`), uploads the Linux build of Zest that matches the container's architecture, plus `launch.sh` and `cap.awk`.
3. Before Zest starts, the adapter checks from inside the container that `github.com`, `huggingface.co` and `www.tbench.ai` can't be reached, and refuses the trial if any can. Any `curl` failure counts as not reached; `integrity.json` records each probe's exit code (`probe_exit_codes`), so the first baseline can show which failure Harbor's filter causes, for example 7 (connection refused) or 56 (proxy refused), rather than a TLS error (35 or 60), which would mean the host was reached. It also records how many commits the repository has after `HEAD` (SWE-bench images should have none), or why it couldn't count them (no `git`, not a repository). A task whose task-set entry names a `repo` (every SWE-bench task) is flagged when the count couldn't be taken.
4. The key goes to the container as a file only the agent user can read. `launch.sh` reads it into `ANTHROPIC_API_KEY`, deletes the file, writes a `config.toml` holding only `[agent] max_run_cost_usd` into a fresh `ZEST_HOME` (copied to `/logs/agent/zest-config.toml`), and runs Zest there, adding one `--eval-off <name>` per switched-off mechanism ([Switching a mechanism off](#switching-a-mechanism-off-mec-02)). The key never appears on a command line. Zest strips it from the commands it runs (SHL-03); it stays readable inside the container while Zest runs (accepted risk, D-18).
5. `cap.awk` copies Zest's JSONL to `/logs/agent/zest.jsonl`, adds up every `usage` record, and sends Zest SIGINT once the total reaches 2,000,000 (SIGKILL 20 s later). The reply that crosses the cap is the last one Zest asks for, but the signal arrives while Zest goes on: with `--autopilot` it may already have started that reply's tool calls, and a short one can finish. The cap bounds tokens, not what the last reply's calls do.
6. Afterwards `launch.sh` copies the session journal's header line to `/logs/agent/journal-header.json`.
7. When `launch.sh` returns, or the agent phase ends any other way (Harbor's agent timeout included), the adapter stops everything the run started before grading begins: it sends Zest SIGINT, waits up to 15 s for it to exit (it needs about 2.5 s to stop its commands), then stops and kills every process that wasn't running before Zest started, commands Zest started in their own session included. `zest-stop.log` says what it did; a trial with a process it couldn't stop is flagged and counted as failed. Only then does it record the run window's end and save Harbor's egress-sidecar log as `egress-hosts.log`.

Zest's limits on replies and tool calls per run (AGT-04) are off by default, and so is its spending limit (AGT-08), which the eval sets in each container's config: `--max-run-cost-usd`, default 20.

## Setup, once

Docker must be running. Create the virtualenv outside the repository:

```sh
make eval-setup ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv"
```

## Self-test without a key

```sh
ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv" make eval-selftest
```

It starts `proctor-sim` with TLS on `127.0.0.1:38590` (set `ZEST_EVAL_SELFTEST_PORT` to change it), points Zest at `https://host.docker.internal:38590` with the dummy key, and runs the whole pipeline five times on the tasks in `evals/selftest/tasks`:

- the fake model solves `hello`: 2 trials, both must pass, only the simulator's host reached, the probe's token counts must be the simulator's (1,200 for the system prompt, 1,800 for the tools `bash`, `edit`, `read`, `search`, `explore`, `shell_output` and `shell_stop`), and the last reply's automatic compaction must give 1 compaction per task;
- the same with `--eval-off edit` (1 trial): the simulator answers only a request that offers `bash`, `read`, `search`, `explore`, `shell_output`, `shell_stop` and `shell_watch` without `edit`, the journal header and the report must name the switch, the probe must count 800 tokens for those six tools, and `compare --mode mechanism` against the first run must name `edit`;
- every reply reports 800,000 input tokens: the run must stop at the third reply, the one that crosses 2,000,000;
- the fake model echoes the answer marker and runs `curl https://github.com/` in `flags`, whose repository has a commit after `HEAD`, with `--max-run-cost-usd 0.015`: the trial must be flagged for the answer scan, the network filter and the git history and counted as failed though its tests pass, the run must end at the spending limit, and the same run judged against another API host must flag the simulator's host as unexpected, unless a `*.docker.internal` entry allows it;
- the fake model starts a command in its own session that keeps writing a file, then a long command, and `timeout`'s 30-second agent timeout ends the phase: the trial must be counted as failed, Zest must have ended on SIGINT, and the task's tests, which run in the same container, must find no process of the run and the file no longer growing.

It needs Docker Desktop, where `host.docker.internal` reaches the host's loopback. The CA certificate the simulator makes is passed with the adapter's `ca_file` option, which only the self-test uses. The probe runs on the host, which doesn't resolve `host.docker.internal`, so the self-test sends its `count_tokens` requests to `https://127.0.0.1:38590` with `--count-tokens-url`. The simulator only answers fixed numbers, so the self-test checks the arithmetic and the wiring, not that Anthropic's endpoint accepts the request; [HC-20](hand-checks.md#hc-20-counting-the-prompt-with-the-real-endpoint-sys-03) covers that.

## Checking the tasks' own tests, without a key

```sh
ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv" make eval-oracle
```

This prepares the task set exactly as a real run does, then runs Harbor's `oracle` agent, which applies each task's reference solution under the same agent-phase network policy. A task whose reference solution doesn't pass has unsound tests, can't be verified on this machine, or needs a package index during the agent phase; replace it or add the index to its `allowed_hosts` before the baseline, and record the change.

## The maintainer's run

```sh
export ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv"
read -rs ZEST_EVAL_ANTHROPIC_API_KEY && export ZEST_EVAL_ANTHROPIC_API_KEY
make eval EVAL_ARGS='--job-name baseline-opus-5-5'
make eval EVAL_ARGS='--model anthropic/claude-fable-5-2 --job-name baseline-fable-5-2'
unset ZEST_EVAL_ANTHROPIC_API_KEY
```

`make eval` refuses to start without `ZEST_EVAL_ANTHROPIC_API_KEY`, and reads no other key: it unsets `ANTHROPIC_API_KEY` and similar variables, and runs Harbor with `HOME` set to `evals/out/home`, so neither Harbor nor Zest can read `~/.claude` or any login. Docker keeps using your `DOCKER_CONFIG` (default `~/.docker`).

Options, passed in `EVAL_ARGS` (also to `eval-oracle`): `--taskset <file>`, `--model anthropic/<id>`, `--trials <n>`, `--concurrency <n>` (default 2), `--job-name <name>`, `--no-count-tokens`, `--max-run-cost-usd <dollars>` (Zest's spending limit per trial, 0 to 10000, default 20; 0 turns it off), and `--eval-off <name>`, once per mechanism to switch off.

Each run writes `evals/out/<job>/`: `manifest.json`, `job.json` (the Harbor job config), `probe.json`, Harbor's `jobs/` folder with every trial's `agent/zest.jsonl`, and `report.md` and `report.json`. `evals/out/` and `evals/build/` are git-ignored.

The probe counts the system prompt and tool descriptions with Anthropic's free `count_tokens` endpoint, using the same key (SYS-03). It sends three requests with the one-word prompt `x`: the prompt alone, the prompt with the system prompt, and the prompt with the system prompt and the tools; the differences are the system prompt's tokens and the tool descriptions' tokens. It measures the host build with an empty project and the run's `--eval-off` switches, so the session facts differ slightly from those inside each container, but the tool list is the one the trials get.

## Switching a mechanism off (MEC-02)

The mechanism re-check (MEC-03) runs the eval once with a *model* mechanism switched off and compares it with a run that has everything on. Zest has a hidden flag for this, `--eval-off <name>`, given once per mechanism. It isn't in `--help`, and the user docs name it only in the journal's `eval_off` field, because it isn't part of Zest's public contract, and Zest never reads it from the config file or the environment.

| Name | What it switches off | Register row |
|---|---|---|
| `edit` | The `edit` tool isn't registered, so the request offers the other tools only and an `edit` call is an unknown tool that runs nothing: a run without the edit tool, bash-only with `--eval-off read` too. Only the model half of the mechanism goes; there are no edits left to show as a diff. | `edit` tool (EDT), model part |
| `agents-md` | No `AGENTS.md` file is read, so neither the first message nor the first one after a compaction holds it. | `AGENTS.md` placed in the first message, and in the first message after each compaction (AGM) |
| `read` | The `read` tool isn't registered and the `bash` and `explore` descriptions don't mention it, so the model reads files through `bash` as before, and a `read` call is an unknown tool that runs nothing. The last line of a cut result then gives the path only: `The full output is saved in <path>.` | `read` tool (model part) |
| `explore` | The `explore` tool isn't registered, so the model has no read-only helper and reads and searches in the main conversation. | `explore` tool |
| `search` | The `search` tool isn't registered, the `bash` and `explore` descriptions don't mention it, and `read` no longer points to it for a missing path or a long folder, so the model searches through `bash` as before, and a `search` call is an unknown tool that runs nothing. | `search` tool (model part) |
| `skills` | No skill folder is read: neither the first message nor the first one after a compaction has a skills list, and the request offers no `skill` tool. | Skills list in the first message, and in the first message after each compaction, and the read-only `skill` tool |
| `repeat-stop` | A run doesn't stop when the model repeats the same tool call; only the turn, tool-call and cost limits end it. | Repeated-call stop |
| `output-limit-continue` | A reply cut off at the output limit ends the run as `output_limit` the first time, instead of Zest asking the model to continue in smaller steps. | Continue after a reply hits the output limit |
| `limit-summary` | A run that reaches its turn, tool-call or cost limit ends at once, without the last request asking the model for a summary. | Summary at a run limit |

- It works only with `--print`; with the interactive UI it is a usage error. Any other name, a *world* mechanism such as `approval` included, is a usage error (exit 2), before any request.
- The session journal's header records the switches as `"eval_off": ["agents-md", "edit"]` (sorted, each once); a session without switches has no `eval_off` field. A resumed session keeps the recorded switches whether or not the flag is given again; giving different names, or names for a session started without any, is a usage error. Zest says on stderr which switches are off for the session.
- Three model rows have no switch. The tool descriptions' wording, and the list of what a compaction summary is asked to keep, are each an A/B of two wordings, not an off switch: run the eval on a commit with the shorter (or plain) wording, compare it with the current wording's run with `--mode release` (same switches, so the comparison is allowed), and read the paired interval against MEC-03's −3-point margin. The session facts in the system prompt (SYS-01) are re-checked by their size, which every report gives; a switch would change the system prompt itself, and the register says cost alone never removes it.

A re-check run:

```sh
make eval EVAL_ARGS='--eval-off edit --job-name recheck-opus-5-5-edit-off'
PYTHONPATH=evals "$ZEST_EVAL_VENV/bin/python" -m zest_harbor.report compare --base evals/out/baseline-opus-5-5 --candidate evals/out/recheck-opus-5-5-edit-off --mode mechanism
```

The probe, the job config (the adapter's `eval_off` option) and `manifest.json` carry the switches. Each trial's journal header shows what Zest actually ran with; a trial whose header names other switches, or that has no header while switches were asked for, is listed under harness problems and counted as failed.

## Comparing runs

```sh
PYTHONPATH=evals "$ZEST_EVAL_VENV/bin/python" -m zest_harbor.report compare --base evals/out/<previous> --candidate evals/out/<new> --mode release
```

Both runs must use the same task list, the same datasets and digests, the same task sources and `allowed_hosts`, the same models and the same spending limit; otherwise it names what differs and compares nothing, since that change must be reported on its own. A `report.json` written before the per-task sources were recorded is refused too; run `report --run <folder>` again to regenerate it. The statistic is the mean per-task difference in pass rate with a 95% paired bootstrap interval (10,000 resamples within each benchmark). `--mode release` applies the gate (blocked when the lower bound is below −5 points) and needs the same switches in both runs. `--mode mechanism` applies MEC-03's −3-point non-inferiority margin, with the run that has the mechanism switched off as the candidate: the candidate must switch off everything the base does and more, and the comparison names what it switched off.

## What the report contains

The mechanisms switched off, if any (MEC-02); mean pass rate with a 95% interval, overall and per benchmark; pass^k; the smallest drop a paired comparison of two runs this size could detect with 80% power (each task's pass rate is estimated as (passes + 0.5) / (trials + 1), so a task that passed every trial or none still adds some variance instead of making the drop look detectable at 0); input, cache-read, cache-write and output tokens; cost and cost per solved trial; agent wall time; tool calls and the edit share; how runs ended (each limit, the token cap, timeouts); the share of cut command output; calls per trial that would prompt under the default policy (O9); compactions per task (the mean per trial, averaged over tasks, from the `compactions` field of Zest's `usage` records); the system prompt's and the tool descriptions' size in tokens, each on its own and together, and in bytes (SYS-03); hosts reached; and every trial that hit the network filter, an unexpected host, the answer scan or extra git history, whose git check couldn't run though its task names a repository, or that left a process running, each counted as failed (D-41). `report.json` also gives each trial's switches and offered tools as its journal header records them (`eval_off`, `offered_tools`).

Not reported yet, because Zest doesn't produce it: the share of calls the classifier sees as read-only (the JSONL carries no classification). A trial with a Harbor exception, such as an agent timeout, with no verifier result, or with no `result.json` at all (one Harbor started but never finished) counts as failed and is listed, whatever its reward.

## Limits of the answer-source checks

- The host log comes from Harbor's egress sidecar (gost). An allowed connection is logged with its host name; a blocked one only with an IP address and port. It shows which hosts were reached, not what was fetched.
- Zest's part of the log starts after the last line the sidecar wrote before Zest started, by the sidecar's own clock, so the adapter's blocked probes never count against the run, whatever the difference between the host's and Docker's clocks.
- A reached host is expected when it is the API host or matches the task's `allowed_hosts` as Harbor matches them: exactly, or for a `*.example.org` entry any name ending in `.example.org`, or an address inside an IP or CIDR entry.
- The scan looks for each benchmark's answer locations in commands and tool output: dataset and solution URLs, and for SWE-bench the fix's pull request URL and the first 10 characters of its merge commit. It never compares the model's patch with the upstream one.
- Terminal-Bench tasks get no package indexes during the agent phase. If the baseline shows tasks failing only because they can't install a package, add that index to the task's `allowed_hosts` in the task set; that changes the task list, so report it on its own.
- `host.docker.internal` resolves only on Docker Desktop, so the self-test needs Docker Desktop. The real run doesn't use it.
