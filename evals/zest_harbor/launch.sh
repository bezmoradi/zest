#!/bin/sh
set -u
dir=${ZEST_EVAL_DIR:?}
logs=${ZEST_EVAL_LOG_DIR:?}
cap=${ZEST_EVAL_TOKEN_CAP:?}
model=${ZEST_EVAL_MODEL:?}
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
set --
if awk -W version 2>&1 | grep -q mawk; then
	set -- -W interactive
fi
date +%s >"$logs/zest.started"
sh -c 'echo $$ >"$1"; shift; exec "$@"' sh "$work/pid" "$dir/zest" --print --yes --output jsonl --model "$model" <"$dir/instruction.txt" 2>"$logs/zest.stderr" |
	awk "$@" -v cap="$cap" -v pidfile="$work/pid" -v capfile="$logs/token-cap.json" -f "$dir/cap.awk" >"$logs/zest.jsonl"
date +%s >"$logs/zest.finished"
exit 0
