#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(cd "$here/.." && pwd -P)
fail() {
	echo "eval: $*" >&2
	exit 2
}

taskset=$here/tasksets/baseline.json
model=anthropic/claude-opus-5-5
trials=
job=
concurrency=2
base_url=
count_url=
ca_file=
count_tokens=--count-tokens
oracle=
eval_off=
max_cost=20
while [ $# -gt 0 ]; do
	case $1 in
	--taskset) taskset=$2; shift 2 ;;
	--model) model=$2; shift 2 ;;
	--trials) trials=$2; shift 2 ;;
	--job-name) job=$2; shift 2 ;;
	--concurrency) concurrency=$2; shift 2 ;;
	--base-url) base_url=$2; shift 2 ;;
	--count-tokens-url) count_url=$2; shift 2 ;;
	--ca-file) ca_file=$2; shift 2 ;;
	--no-count-tokens) count_tokens=; shift ;;
	--oracle) oracle=yes; shift ;;
	--max-run-cost-usd)
		printf '%s\n' "$2" | grep -Eq '^[0-9]{1,5}(\.[0-9]{1,6})?$' || fail "--max-run-cost-usd takes a number of dollars such as 20 or 0.5, got '$2'"
		max_cost=$2
		shift 2
		;;
	--eval-off)
		case $2 in
		'' | *[!a-z0-9-]*) fail "--eval-off takes a mechanism name such as edit, got '$2'" ;;
		esac
		eval_off="$eval_off $2"
		shift 2
		;;
	*) fail "unknown argument: $1" ;;
	esac
done

[ -n "$oracle" ] || [ -n "${ZEST_EVAL_ANTHROPIC_API_KEY:-}" ] || fail "ZEST_EVAL_ANTHROPIC_API_KEY is not set; set it to the key this eval may spend (D-18). No other key or login is read."
venv=${ZEST_EVAL_VENV:-}
[ -n "$venv" ] || fail "ZEST_EVAL_VENV is not set; create the virtualenv with: make eval-setup ZEST_EVAL_VENV=<folder outside the repository>"
[ -x "$venv/bin/harbor" ] || fail "$venv has no harbor; run: make eval-setup ZEST_EVAL_VENV=$venv"
version=$("$venv/bin/python" -c 'from importlib.metadata import version; print(version("harbor"))')
[ "$version" = 0.28.0 ] || fail "$venv has harbor $version; evals are pinned to 0.28.0"
command -v docker >/dev/null || fail "docker is not on PATH"
[ -f "$taskset" ] || fail "no task set at $taskset"

api_host=api.anthropic.com
if [ -n "$base_url" ]; then
	api_host=$(printf '%s\n' "$base_url" | sed -E 's#^https://([^/:]+).*$#\1#')
	[ "$api_host" != "$base_url" ] || fail "--base-url must be an https URL"
fi
job=${job:-$(basename "$taskset" .json)-$(date -u +%Y%m%dT%H%M%SZ)}
out=$here/out/$job
[ ! -e "$out" ] || fail "$out already exists; pick another --job-name"

make -C "$repo" --no-print-directory eval-build
commit=$(git -C "$repo" rev-parse --short=12 HEAD)
if [ -n "$(git -C "$repo" status --porcelain --untracked-files=all -- . ':(exclude)evals/out' ':(exclude)evals/tasksets')" ]; then
	commit="$commit-dirty"
fi

mkdir -p "$out" "$here/out/home"
DOCKER_CONFIG=${DOCKER_CONFIG:-$HOME/.docker}
HOME=$here/out/home
PYTHONPATH=$here
export DOCKER_CONFIG HOME PYTHONPATH
if [ -n "$base_url" ]; then
	ZEST_EVAL_BASE_URL=$base_url
	export ZEST_EVAL_BASE_URL
else
	unset ZEST_EVAL_BASE_URL
fi
unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN ANTHROPIC_BASE_URL CLAUDE_CONFIG_DIR CLAUDE_CODE_OAUTH_TOKEN XDG_CONFIG_HOME XDG_STATE_HOME XDG_CACHE_HOME

set -- --taskset "$taskset" --out "$out" --harbor "$venv/bin/harbor" --model "$model" --api-host "$api_host" \
	--binaries-dir "$here/build" --zest-commit "$commit" --job-name "$job" --concurrency "$concurrency" --max-run-cost-usd "$max_cost"
[ -z "$trials" ] || set -- "$@" --trials "$trials"
[ -z "$ca_file" ] || set -- "$@" --ca-file "$ca_file"
for name in $eval_off; do
	set -- "$@" --eval-off "$name"
done
"$venv/bin/python" -m zest_harbor.prepare "$@"
if [ -n "$oracle" ]; then
	unset ZEST_EVAL_ANTHROPIC_API_KEY
	"$venv/bin/python" - "$out/job.json" <<'PY'
import json, sys
job = json.load(open(sys.argv[1]))
job["agents"] = [{"name": "oracle"}]
job["n_samples"] = 1
json.dump(job, open(sys.argv[1], "w"), indent=2)
PY
	harbor_status=0
	"$venv/bin/harbor" run -c "$out/job.json" -y || harbor_status=$?
	"$venv/bin/python" - "$out/jobs/$job" <<'PY'
import json, sys
from pathlib import Path
failed = []
for trial in sorted(p.parent for p in Path(sys.argv[1]).glob("*/config.json")):
    path = trial / "result.json"
    if not path.is_file():
        print(f"{trial.name}: no result")
        failed.append(trial.name)
        continue
    result = json.loads(path.read_text())
    rewards = (result.get("verifier_result") or {}).get("rewards") or {}
    reward = rewards.get("reward", next(iter(rewards.values()), None))
    error = (result.get("exception_info") or {}).get("exception_type")
    print(f"{result['task_name']}: reward {reward}{', ' + error if error else ''}")
    if reward is None or reward < 1:
        failed.append(result["task_name"])
print(f"eval-oracle: {len(failed)} task(s) where the reference solution doesn't pass under the eval's network policy: {', '.join(failed) or 'none'}")
PY
	exit "$harbor_status"
fi
set -- --zest "$here/build/zest-host" --model "${model#*/}" --out "$out/probe.json"
[ -z "$count_tokens" ] || set -- "$@" "$count_tokens"
count_url=${count_url:-$base_url}
[ -z "$count_url" ] || set -- "$@" --base-url "$count_url"
[ -z "$ca_file" ] || set -- "$@" --ca-file "$ca_file"
for name in $eval_off; do
	set -- "$@" --eval-off "$name"
done
"$venv/bin/python" -m zest_harbor.probe "$@"
harbor_status=0
"$venv/bin/harbor" run -c "$out/job.json" -y || harbor_status=$?
"$venv/bin/python" -m zest_harbor.report report --run "$out" --probe "$out/probe.json"
echo "eval: report in $out/report.md"
if [ "$harbor_status" -ne 0 ]; then
	echo "eval: harbor run exited with status $harbor_status; the report covers the trials it wrote" >&2
	exit "$harbor_status"
fi
