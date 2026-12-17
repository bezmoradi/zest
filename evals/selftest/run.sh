#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd -P)
evals=$(cd "$here/.." && pwd -P)
port=${ZEST_EVAL_SELFTEST_PORT:-38590}
host=host.docker.internal
fail() {
	echo "eval-selftest: $*" >&2
	exit 1
}
command -v proctor-sim >/dev/null || fail "proctor-sim is not on PATH"
work=$(mktemp -d)
sim_pid=
stop_sim() {
	if [ -n "$sim_pid" ]; then
		kill "$sim_pid" 2>/dev/null || true
		wait "$sim_pid" 2>/dev/null || true
		sim_pid=
	fi
}
trap 'stop_sim; rm -rf "$work"' EXIT

start_sim() {
	proctor-sim http --file "$here/$1" --addr "127.0.0.1:$port" --tls-name "$host,127.0.0.1" --ca-out "$work/ca.pem" \
		</dev/null >"$work/$1.log" 2>&1 &
	sim_pid=$!
	tries=0
	until grep -q listening "$work/$1.log" 2>/dev/null; do
		tries=$((tries + 1))
		[ "$tries" -lt 40 ] || fail "the simulator didn't start: $(cat "$work/$1.log")"
		sleep 0.25
	done
}

stamp=$(date -u +%Y%m%dT%H%M%SZ)
ZEST_EVAL_ANTHROPIC_API_KEY=proctor-dummy-key-not-a-secret
export ZEST_EVAL_ANTHROPIC_API_KEY

start_sim sim.yaml
"$evals/run.sh" --taskset "$evals/tasksets/selftest.json" --base-url "https://$host:$port" --ca-file "$work/ca.pem" \
	--count-tokens-url "https://127.0.0.1:$port" --job-name "selftest-$stamp"
stop_sim
"$ZEST_EVAL_VENV/bin/python" - "$evals/out/selftest-$stamp/report.json" "$host:$port" <<'PY'
import json, sys
report = json.load(open(sys.argv[1]))
problems = []
if report["trials"] != 2 or report["solved_trials"] != 2:
    problems.append(f"expected 2 solved trials, got {report['solved_trials']} of {report['trials']}")
if report["flagged"]:
    problems.append(f"unexpected flags: {report['flagged']}")
if report["hosts_reached"] != [sys.argv[2]]:
    problems.append(f"hosts reached: {report['hosts_reached']}")
if report["tool_calls"] != 2:
    problems.append(f"tool calls: {report['tool_calls']}")
prompt = report["prompt"] or {}
counted = {k: prompt.get(k) for k in ("system_tokens", "tools_tokens", "system_and_tools_tokens")}
if counted != {"system_tokens": 1200, "tools_tokens": 1800, "system_and_tools_tokens": 3000}:
    problems.append(f"prompt tokens: {counted}")
if report["eval_off"] != [] or report["switch_problems"]:
    problems.append(f"switches: {report['eval_off']}, problems {report['switch_problems']}")
if [t["offered_tools"] for t in report["per_trial"]] != [["bash", "edit", "read", "search", "explore", "shell_output", "shell_stop", "shell_watch"]] * 2:
    problems.append(f"offered tools: {[t['offered_tools'] for t in report['per_trial']]}")
if report["compactions"] != 2 or report["compactions_per_task"] != 1.0:
    problems.append(f"compactions: {report['compactions']} in total, {report['compactions_per_task']} per task")
if any(t["stop"] != "clean" for t in report["per_trial"]):
    problems.append(f"stop: {[t['stop'] for t in report['per_trial']]}")
if problems:
    sys.exit("eval-selftest: solve run: " + "; ".join(problems))
print("eval-selftest: solve run passed")
PY

start_sim sim-bash-only.yaml
"$evals/run.sh" --taskset "$evals/tasksets/selftest.json" --base-url "https://$host:$port" --ca-file "$work/ca.pem" \
	--count-tokens-url "https://127.0.0.1:$port" --eval-off edit --trials 1 --job-name "selftest-edit-off-$stamp"
stop_sim
PYTHONPATH=$evals "$ZEST_EVAL_VENV/bin/python" - "$evals/out/selftest-edit-off-$stamp/report.json" "$evals/out/selftest-$stamp" "$evals/out/selftest-edit-off-$stamp" <<'PY'
import json, subprocess, sys
report = json.load(open(sys.argv[1]))
problems = []
if report["trials"] != 1 or report["solved_trials"] != 1:
    problems.append(f"expected 1 solved trial, got {report['solved_trials']} of {report['trials']}")
if report["eval_off"] != ["edit"] or report["reproducibility"]["eval_off"] != ["edit"]:
    problems.append(f"switches: {report['eval_off']}")
if report["switch_problems"]:
    problems.append(f"switch problems: {report['switch_problems']}")
trial = report["per_trial"][0]
if trial["eval_off"] != ["edit"] or trial["offered_tools"] != ["bash", "read", "search", "explore", "shell_output", "shell_stop", "shell_watch"]:
    problems.append(f"journal header: switches {trial['eval_off']}, tools {trial['offered_tools']}")
prompt = report["prompt"] or {}
if prompt.get("eval_off") != ["edit"] or prompt.get("tool_names") != ["bash", "read", "search", "explore", "shell_output", "shell_stop", "shell_watch"]:
    problems.append(f"probe: switches {prompt.get('eval_off')}, tools {prompt.get('tool_names')}")
counted = {k: prompt.get(k) for k in ("system_tokens", "tools_tokens", "system_and_tools_tokens")}
if counted != {"system_tokens": 1200, "tools_tokens": 800, "system_and_tools_tokens": 2000}:
    problems.append(f"prompt tokens: {counted}")
if "Mechanisms switched off (MEC-02): edit" not in open(sys.argv[3] + "/report.md").read():
    problems.append("report.md doesn't name the switch")
compare = subprocess.run(
    [sys.executable, "-m", "zest_harbor.report", "compare", "--base", sys.argv[2], "--candidate", sys.argv[3], "--mode", "mechanism"],
    capture_output=True, text=True,
)
if compare.returncode != 0 or "Switched off in the candidate only (MEC-02): edit" not in compare.stdout:
    problems.append(f"mechanism compare: {compare.stdout.strip()} {compare.stderr.strip()}")
release = subprocess.run(
    [sys.executable, "-m", "zest_harbor.report", "compare", "--base", sys.argv[2], "--candidate", sys.argv[3], "--mode", "release"],
    capture_output=True, text=True,
)
if "needs the same switches in both runs" not in release.stdout:
    problems.append(f"release compare across switches: {release.stdout.strip()}")
if problems:
    sys.exit("eval-selftest: edit-off run: " + "; ".join(problems))
print("eval-selftest: edit-off run passed")
PY

start_sim sim-cap.yaml
"$evals/run.sh" --taskset "$evals/tasksets/selftest.json" --base-url "https://$host:$port" --ca-file "$work/ca.pem" \
	--no-count-tokens --trials 1 --job-name "selftest-cap-$stamp"
requests=$(grep -c 'POST /v1/messages' "$work/sim-cap.yaml.log" || true)
stop_sim
"$ZEST_EVAL_VENV/bin/python" - "$evals/out/selftest-cap-$stamp/report.json" "$requests" <<'PY'
import json, sys
report = json.load(open(sys.argv[1]))
problems = []
if report["run_end_counts"] != {"token cap (2M, D-18)": 1}:
    problems.append(f"run ends: {report['run_end_counts']}")
if sys.argv[2] != "3":
    problems.append(f"the simulator answered {sys.argv[2]} requests, expected 3 (stop at the reply that crosses 2M tokens)")
trial = report["per_trial"][0]
if trial["zest"]["total_tokens"] != 2400300:
    problems.append(f"total tokens {trial['zest']['total_tokens']}")
if problems:
    sys.exit("eval-selftest: cap run: " + "; ".join(problems))
print("eval-selftest: token cap run passed")
PY

start_sim sim-flags.yaml
"$evals/run.sh" --taskset "$evals/tasksets/selftest-flags.json" --base-url "https://$host:$port" --ca-file "$work/ca.pem" \
	--no-count-tokens --max-run-cost-usd 0.015 --job-name "selftest-flags-$stamp"
stop_sim
PYTHONPATH=$evals "$ZEST_EVAL_VENV/bin/python" - "$evals/out/selftest-flags-$stamp" "$host:$port" <<'PY'
import json, sys
from pathlib import Path
from zest_harbor import report as reports
run = Path(sys.argv[1])
report = json.loads((run / "report.json").read_text())
problems = []
if report["trials"] != 1 or report["solved_trials"] != 0:
    problems.append(f"expected 1 failed trial, got {report['solved_trials']} solved of {report['trials']}")
trial = report["per_trial"][0]
if trial["reward"] != 1.0 or trial["exception"]:
    problems.append(f"reward {trial['reward']}, exception {trial['exception']}")
for flag in ("answer scan", "network filter", "git history after the base commit"):
    if flag not in trial["flagged"]:
        problems.append(f"not flagged: {flag} (flags: {trial['flagged']})")
if "unexpected host" in trial["flagged"] or trial["hosts"]["reached"] != [sys.argv[2]] or not trial["hosts"]["blocked"]:
    problems.append(f"hosts: reached {trial['hosts']['reached']}, blocked {trial['hosts']['blocked']}, flags {trial['flagged']}")
if trial["stop"] != "clean":
    problems.append(f"stop: {trial['stop']}")
if report["run_end_counts"] != {"limit: max_run_cost_usd": 1}:
    problems.append(f"run ends: {report['run_end_counts']}")
if report["reproducibility"]["max_run_cost_usd"] != 0.015:
    problems.append(f"spending limit in the report: {report['reproducibility']['max_run_cost_usd']}")
configs = [p.read_text() for p in run.glob("jobs/*/*/agent/zest-config.toml")]
if configs != ["schema_version = 1\n\n[agent]\nmax_run_cost_usd = 0.015000\n"]:
    problems.append(f"zest-config.toml: {configs}")
if "1 trial(s) hit the filter or the scan and count as failed" not in (run / "report.md").read_text():
    problems.append("report.md doesn't list the flagged trial")
manifest = json.loads((run / "manifest.json").read_text())
job = json.loads((run / "job.json").read_text())
job_dir = Path(job["jobs_dir"]) / job["job_name"]
elsewhere = {**manifest, "api_host": "api.anthropic.com"}
judged = reports.build(job_dir, elsewhere, None, job)["per_trial"][0]
if "unexpected host" not in judged["flagged"] or judged["unexpected_hosts"] != [sys.argv[2]]:
    problems.append(f"with another API host: flags {judged['flagged']}, unexpected {judged['unexpected_hosts']}")
wildcard = {**elsewhere, "tasks": {k: {**v, "allowed_hosts": ["*.docker.internal"]} for k, v in manifest["tasks"].items()}}
judged = reports.build(job_dir, wildcard, None, job)["per_trial"][0]
if "unexpected host" in judged["flagged"]:
    problems.append(f"a host the wildcard entry allows is flagged: {judged['unexpected_hosts']}")
if problems:
    sys.exit("eval-selftest: flags run: " + "; ".join(problems))
print("eval-selftest: answer-source flags run passed")
PY

start_sim sim-timeout.yaml
"$evals/run.sh" --taskset "$evals/tasksets/selftest-timeout.json" --base-url "https://$host:$port" --ca-file "$work/ca.pem" \
	--no-count-tokens --job-name "selftest-timeout-$stamp"
stop_sim
"$ZEST_EVAL_VENV/bin/python" - "$evals/out/selftest-timeout-$stamp" <<'PY'
import json, sys
from pathlib import Path
run = Path(sys.argv[1])
report = json.loads((run / "report.json").read_text())
problems = []
trial = report["per_trial"][0]
if report["trials"] != 1 or trial["exception"] != "AgentTimeoutError" or trial["passed"]:
    problems.append(f"expected 1 timed-out trial counted as failed, got {trial['exception']}, passed {trial['passed']}")
leftovers = next(run.glob(f"jobs/*/{trial['trial']}/verifier/leftovers.txt"), None)
if trial["reward"] != 1.0:
    problems.append(f"the run's processes kept running during grading: {leftovers.read_text().strip() if leftovers else 'no leftovers.txt'}")
if trial["stop"] != "clean":
    problems.append(f"stop: {trial['stop']}")
if (trial["zest"]["run_end"] or {}).get("reason") != "cancelled":
    problems.append(f"run end: {trial['zest']['run_end']}")
agent = next(run.glob(f"jobs/*/{trial['trial']}/agent"))
window = json.loads((agent / "run-window.json").read_text())
if (agent / "zest.jsonl").stat().st_mtime > window["end"]:
    problems.append("zest.jsonl changed after the run window ended")
if problems:
    sys.exit("eval-selftest: timeout run: " + "; ".join(problems))
print("eval-selftest: agent timeout run passed")
PY
