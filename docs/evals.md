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
4. The key goes to the container as a file only the agent user can read. `launch.sh` reads it into `ANTHROPIC_API_KEY`, deletes the file, and runs Zest with a fresh `ZEST_HOME`. The key never appears on a command line. Zest strips it from the commands it runs (SHL-03); it stays readable inside the container while Zest runs (accepted risk, D-18).
5. `cap.awk` copies Zest's JSONL to `/logs/agent/zest.jsonl`, adds up every `usage` record, and sends Zest SIGINT once the total reaches 2,000,000 (SIGKILL 20 s later). The reply that crosses the cap is the last one; none of its tool calls run.
6. Afterwards the adapter saves Harbor's egress-sidecar log as `egress-hosts.log`.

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

It starts `proctor-sim` with TLS on `127.0.0.1:38590` (set `ZEST_EVAL_SELFTEST_PORT` to change it), points Zest at `https://host.docker.internal:38590` with the dummy key, and runs the whole pipeline twice on `evals/selftest/tasks/hello`: once where the fake model solves the task (2 trials, both must pass, only the simulator's host reached), once where every reply reports 800,000 input tokens (the run must stop at the third reply, the one that crosses 2,000,000). It needs Docker Desktop, where `host.docker.internal` reaches the host's loopback. The CA certificate the simulator makes is passed with the adapter's `ca_file` option, which only the self-test uses.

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

Options, passed in `EVAL_ARGS` (also to `eval-oracle`): `--taskset <file>`, `--model anthropic/<id>`, `--trials <n>`, `--concurrency <n>` (default 2), `--job-name <name>`, `--no-count-tokens`.

Each run writes `evals/out/<job>/`: `manifest.json`, `job.json` (the Harbor job config), `probe.json`, Harbor's `jobs/` folder with every trial's `agent/zest.jsonl`, and `report.md` and `report.json`. `evals/out/` and `evals/build/` are git-ignored.

The probe counts the system prompt and tool descriptions with Anthropic's free `count_tokens` endpoint, using the same key (SYS-03). It measures the host build with an empty project, so the session facts differ slightly from those inside each container.

## Comparing runs

```sh
PYTHONPATH=evals "$ZEST_EVAL_VENV/bin/python" -m zest_harbor.report compare --base evals/out/<previous> --candidate evals/out/<new> --mode release
```

Both runs must use the same task list; otherwise it says so and compares nothing. The statistic is the mean per-task difference in pass rate with a 95% paired bootstrap interval (10,000 resamples within each benchmark). `--mode release` applies the gate (blocked when the lower bound is below −5 points). `--mode mechanism` applies MEC-03's −3-point non-inferiority margin, with the run that has the mechanism switched off as the candidate.

## What the report contains

Mean pass rate with a 95% interval, overall and per benchmark; pass^k; the smallest drop a paired comparison of two runs this size could detect with 80% power; input, cache-read, cache-write and output tokens; cost and cost per solved trial; agent wall time; tool calls and the edit share; how runs ended (each limit, the token cap, timeouts); the share of cut command output; calls per trial that would prompt under the default policy (O9); the system prompt and tool sizes (SYS-03); hosts reached; and every trial that hit the network filter, an unexpected host, the answer scan or extra git history, each counted as failed (D-41).

Not reported yet, because Zest doesn't produce them: the share of calls the classifier sees as read-only (the JSONL carries no classification) and compactions per task (compaction isn't built). A trial with a Harbor exception or no verifier result counts as failed and is listed.

## Limits of the answer-source checks

- The host log comes from Harbor's egress sidecar (gost). An allowed connection is logged with its host name; a blocked one only with an IP address and port. It shows which hosts were reached, not what was fetched.
- The scan looks for each benchmark's answer locations in commands and tool output: dataset and solution URLs, and for SWE-bench the fix's pull request URL and the first 10 characters of its merge commit. It never compares the model's patch with the upstream one.
- Terminal-Bench tasks get no package indexes during the agent phase. If the baseline shows tasks failing only because they can't install a package, add that index to the task's `allowed_hosts` in the task set; that changes the task list, so report it on its own.
- `host.docker.internal` resolves only on Docker Desktop, so the self-test needs Docker Desktop. The real run doesn't use it.
