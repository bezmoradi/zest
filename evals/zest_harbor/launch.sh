#!/bin/sh
set -u
dir=${ZEST_EVAL_DIR:?}
logs=${ZEST_EVAL_LOG_DIR:?}
cap=${ZEST_EVAL_TOKEN_CAP:?}
model=${ZEST_EVAL_MODEL:?}
budget=${ZEST_EVAL_MAX_RUN_COST_USD:?}
switches=${ZEST_EVAL_SWITCHES:-}
unset ZEST_EVAL_SWITCHES
key_file="$dir/key"
if [ ! -r "$key_file" ]; then
	echo "zest-eval: the key file is missing" >&2
	exit 2
fi
ANTHROPIC_API_KEY=$(cat "$key_file")
rm -f "$key_file"
export ANTHROPIC_API_KEY
work=$(mktemp -d /tmp/zest-eval.XXXXXX)
ZEST_HOME="$work/zest-home"
export ZEST_HOME
mkdir -p "$ZEST_HOME"
printf 'schema_version = 1\n\n[agent]\nmax_run_cost_usd = %s\n' "$budget" >"$ZEST_HOME/config.toml"
cp "$ZEST_HOME/config.toml" "$logs/zest-config.toml"
awk_mode=
if awk -W version 2>&1 | grep -q mawk; then
	awk_mode=interactive
fi
set --
for name in $switches; do
	set -- "$@" --eval-off "$name"
done
date +%s >"$logs/zest.started"
sh -c 'echo $$ >"$1"; shift; exec "$@"' sh "$dir/pid" "$dir/zest" --print --autopilot --output jsonl --model "$model" "$@" <"$dir/instruction.txt" 2>"$logs/zest.stderr" |
	awk ${awk_mode:+-W "$awk_mode"} -v cap="$cap" -v pidfile="$dir/pid" -v capfile="$logs/token-cap.json" -f "$dir/cap.awk" >"$logs/zest.jsonl"
rm -f "$dir/pid"
date +%s >"$logs/zest.finished"
for journal in "$ZEST_HOME"/sessions/*.jsonl; do
	if [ -f "$journal" ]; then
		head -n 1 "$journal" >"$logs/journal-header.json"
	fi
	break
done
exit 0
