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
if [t["offered_tools"] for t in report["per_trial"]] != [["bash", "edit"]] * 2:
    problems.append(f"offered tools: {[t['offered_tools'] for t in report['per_trial']]}")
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
if trial["eval_off"] != ["edit"] or trial["offered_tools"] != ["bash"]:
    problems.append(f"journal header: switches {trial['eval_off']}, tools {trial['offered_tools']}")
prompt = report["prompt"] or {}
if prompt.get("eval_off") != ["edit"] or prompt.get("tool_names") != ["bash"]:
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
