# Evals

The model-in-the-loop eval suite (PRD Section 11.3) runs `zest --print --yes --output jsonl` inside each benchmark task's container through [Harbor](https://github.com/harbor-framework/harbor), then turns Zest's JSONL and Harbor's results into one report. Only the maintainer runs it with a real key (D-18). Everything else, including the self-test below, uses a dummy key and Proctor's simulator.

## What is pinned

| What | Pin |
|---|---|
| Harbor | 0.28.0, installed from `evals/requirements.txt` with `--require-hashes --only-binary :all:` (no source builds, so no install scripts run) |
| Terminal-Bench | `terminal-bench/terminal-bench` 4.1.0, `sha256:5881c1b1c74a96f07baef00a7c869e09802704bc0dc912c870e7acccc11440da` (66 tasks) |
| SWE-bench Verified | `swe-bench/swe-bench-verified`, `sha256:b934b0cc3dc800fe945eaf9f1623329db97ee3133c706d20644524c7759fb341` (500 tasks, the registry's latest on 2026-12-10) |
| Task set | `evals/tasksets/baseline.json`: 30 Terminal-Bench and 10 SWE-bench Verified tasks, 5 trials each. Its status is **proposed** until the maintainer confirms the split; the selection rule and seed are in the file |
| Token cap | 2,000,000 tokens per trial (input, cache reads, cache writes and output together) |

The report repeats these, plus the model ID, the API version and beta header Zest sends, Zest's version and commit, the job config's hash, the interval method and the cost.

## How a trial runs

1. `evals/zest_harbor/prepare.py` downloads each dataset by digest, copies the selected tasks, pins `FROM --platform=linux/amd64` on base images named `*.x86_64.*` (SWE-bench's images exist only for x86-64, so on Apple silicon they run under emulation; don't set `DOCKER_DEFAULT_PLATFORM` instead, because Harbor's egress probe then fails and Harbor refuses every trial) and rewrites each task's `[agent]` section to `network_mode = "allowlist"` with only the task's own `allowed_hosts` (empty for every task today). The run adds the model API host with Harbor's `extra_allowed_hosts`. Setup keeps the task's own policy, so installing the agent still works.
2. The adapter, `evals/zest_harbor/agent.py` (`ZestAgent`, a Harbor `BaseInstalledAgent`), uploads the Linux build of Zest that matches the container's architecture, plus `launch.sh` and `cap.awk`.
3. Before Zest starts, the adapter checks from inside the container that `github.com`, `huggingface.co` and `www.tbench.ai` can't be reached, and refuses the trial if any can. It also records whether the repository has commits after `HEAD` (SWE-bench images should have none).
4. The key goes to the container as a file only the agent user can read. `launch.sh` reads it into `ANTHROPIC_API_KEY`, deletes the file, and runs Zest with a fresh `ZEST_HOME`, adding one `--eval-off <name>` per switched-off mechanism ([Switching a mechanism off](#switching-a-mechanism-off-mec-02)). The key never appears on a command line. Zest strips it from the commands it runs (SHL-03); it stays readable inside the container while Zest runs (accepted risk, D-18).
5. `cap.awk` copies Zest's JSONL to `/logs/agent/zest.jsonl`, adds up every `usage` record, and sends Zest SIGINT once the total reaches 2,000,000 (SIGKILL 20 s later). The reply that crosses the cap is the last one; none of its tool calls run.
6. Afterwards `launch.sh` copies the session journal's header line to `/logs/agent/journal-header.json`, and the adapter saves Harbor's egress-sidecar log as `egress-hosts.log`.

Zest's own limits still apply: 100 replies, 100 tool calls and the $20 spending limit per run (AGT-04, AGT-08). There is no config file yet, so the eval can't change them per container.

## Setup, once

Docker must be running. Create the virtualenv outside the repository:

```sh
make eval-setup ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv"
```

## Self-test without a key

```sh
ZEST_EVAL_VENV="$HOME/.local/share/zest-evals/venv" make eval-selftest
```

It starts `proctor-sim` with TLS on `127.0.0.1:38590` (set `ZEST_EVAL_SELFTEST_PORT` to change it), points Zest at `https://host.docker.internal:38590` with the dummy key, and runs the whole pipeline three times on `evals/selftest/tasks/hello`:

- the fake model solves the task: 2 trials, both must pass, only the simulator's host reached, and the probe's token counts must be the simulator's (1,200 for the system prompt, 1,800 for `bash` and `edit`);
- the same with `--eval-off edit` (1 trial): the simulator answers only a request that offers `bash` alone, the journal header and the report must name the switch, the probe must count 800 tokens for `bash` alone, and `compare --mode mechanism` against the first run must name `edit`;
- every reply reports 800,000 input tokens: the run must stop at the third reply, the one that crosses 2,000,000.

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

Options, passed in `EVAL_ARGS` (also to `eval-oracle`): `--taskset <file>`, `--model anthropic/<id>`, `--trials <n>`, `--concurrency <n>` (default 2), `--job-name <name>`, `--no-count-tokens`, and `--eval-off <name>`, once per mechanism to switch off.

Each run writes `evals/out/<job>/`: `manifest.json`, `job.json` (the Harbor job config), `probe.json`, Harbor's `jobs/` folder with every trial's `agent/zest.jsonl`, and `report.md` and `report.json`. `evals/out/` and `evals/build/` are git-ignored.

The probe counts the system prompt and tool descriptions with Anthropic's free `count_tokens` endpoint, using the same key (SYS-03). It sends three requests with the one-word prompt `x`: the prompt alone, the prompt with the system prompt, and the prompt with the system prompt and the tools; the differences are the system prompt's tokens and the tool descriptions' tokens. It measures the host build with an empty project and the run's `--eval-off` switches, so the session facts differ slightly from those inside each container, but the tool list is the one the trials get.

## Switching a mechanism off (MEC-02)

The mechanism re-check (MEC-03) runs the eval once with a *model* mechanism switched off and compares it with a run that has everything on. Zest has a hidden flag for this, `--eval-off <name>`, given once per mechanism. It isn't in `--help` or the user docs, because it isn't part of Zest's public contract, and Zest never reads it from the config file or the environment.

| Name | What it switches off | Register row |
|---|---|---|
| `edit` | The `edit` tool isn't registered, so the request offers `bash` only and an `edit` call is an unknown tool that runs nothing: a bash-only run. Only the model half of the mechanism goes; there are no edits left to show as a diff. | `edit` tool with a diff (EDT) |
| `agents-md` | No `AGENTS.md` file is read, and the first message holds only the prompt. | `AGENTS.md` placed in the first message (AGM) |

- It works only with `--print`; with the interactive UI it is a usage error. Any other name, a *world* mechanism such as `approval` included, is a usage error (exit 2), before any request.
- The session journal's header records the switches as `"eval_off": ["agents-md", "edit"]` (sorted, each once); a session without switches has no `eval_off` field. A resumed session keeps the recorded switches whether or not the flag is given again; giving different names, or names for a session started without any, is a usage error. Zest says on stderr which switches are off for the session.
- Two model rows have no switch. The tool descriptions' wording is an A/B of two wordings, not an off switch: run the eval on a commit with the shorter wording, compare it with the current wording's run with `--mode release` (same switches, so the comparison is allowed), and read the paired interval against MEC-03's −3-point margin. The session facts in the system prompt (SYS-01) are re-checked by their size, which every report gives; a switch would change the system prompt itself, and the register says cost alone never removes it.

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

Both runs must use the same task list; otherwise it says so and compares nothing. The statistic is the mean per-task difference in pass rate with a 95% paired bootstrap interval (10,000 resamples within each benchmark). `--mode release` applies the gate (blocked when the lower bound is below −5 points) and needs the same switches in both runs. `--mode mechanism` applies MEC-03's −3-point non-inferiority margin, with the run that has the mechanism switched off as the candidate: the candidate must switch off everything the base does and more, and the comparison names what it switched off.

## What the report contains

The mechanisms switched off, if any (MEC-02); mean pass rate with a 95% interval, overall and per benchmark; pass^k; the smallest drop a paired comparison of two runs this size could detect with 80% power; input, cache-read, cache-write and output tokens; cost and cost per solved trial; agent wall time; tool calls and the edit share; how runs ended (each limit, the token cap, timeouts); the share of cut command output; calls per trial that would prompt under the default policy (O9); the system prompt's and the tool descriptions' size in tokens, each on its own and together, and in bytes (SYS-03); hosts reached; and every trial that hit the network filter, an unexpected host, the answer scan or extra git history, each counted as failed (D-41). `report.json` also gives each trial's switches and offered tools as its journal header records them (`eval_off`, `offered_tools`).

Not reported yet, because Zest doesn't produce them: the share of calls the classifier sees as read-only (the JSONL carries no classification) and compactions per task (compaction isn't built). A trial with a Harbor exception or no verifier result counts as failed and is listed.

## Limits of the answer-source checks

- The host log comes from Harbor's egress sidecar (gost). An allowed connection is logged with its host name; a blocked one only with an IP address and port. It shows which hosts were reached, not what was fetched.
- The scan looks for each benchmark's answer locations in commands and tool output: dataset and solution URLs, and for SWE-bench the fix's pull request URL and the first 10 characters of its merge commit. It never compares the model's patch with the upstream one.
- Terminal-Bench tasks get no package indexes during the agent phase. If the baseline shows tasks failing only because they can't install a package, add that index to the task's `allowed_hosts` in the task set; that changes the task list, so report it on its own.
- `host.docker.internal` resolves only on Docker Desktop, so the self-test needs Docker Desktop. The real run doesn't use it.
