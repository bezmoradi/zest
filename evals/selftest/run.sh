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
	proctor-sim http --file "$here/$1" --addr "127.0.0.1:$port" --tls-name "$host" --ca-out "$work/ca.pem" \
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
	--no-count-tokens --job-name "selftest-$stamp"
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
if problems:
    sys.exit("eval-selftest: solve run: " + "; ".join(problems))
print("eval-selftest: solve run passed")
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
