#!/bin/sh
set -eu
fail() {
	echo "zest-tmux: $*" >&2
	exit 2
}
command -v tmux >/dev/null 2>&1 || fail "tmux isn't on PATH; the screen specs run Zest inside tmux (macOS: brew install tmux)"
id=${ZEST_TMUX_ID:?ZEST_TMUX_ID is not set}
name=$(printf '%s' "$id" | cksum)
name="zest-${name%% *}"
t() {
	tmux -L "$name" "$@"
}
number() {
	case $1 in
	'' | *[!0-9]*) fail "$2 must be a whole number, not '$1'" ;;
	esac
}
size() {
	[ $# -eq 2 ] || fail "a size is COLUMNS ROWS"
	number "$1" columns
	number "$2" rows
}
session() {
	case $1 in
	'' | *[!A-Za-z0-9_-]*) fail "a session name is letters, digits, - and _, not '$1'" ;;
	esac
	pane=$1
}
gone() {
	tries=0
	while kill -0 "$1" 2>/dev/null; do
		tries=$((tries + 1))
		[ "$tries" -lt 500 ] || fail "process $1 of the session before $pane is still there after 10 s"
		sleep 0.02
	done
}
fresh() {
	tries=0
	until t list-sessions >/dev/null 2>&1; do
		tries=$((tries + 1))
		[ "$tries" -lt 100 ] || fail "the tmux server $name didn't answer within 10 s; start it with the server step first"
		sleep 0.1
	done
	if t has-session -t "=$pane" 2>/dev/null; then
		before=$(t display-message -p -t "=$pane:" '#{pane_pid}')
		before="$before $(pgrep -P "$before" || true)"
		t kill-session -t "=$pane"
		for process in $before; do
			gone "$process"
		done
	fi
}
op=${1:-}
[ $# -gt 0 ] && shift
if [ "$op" != server ] && [ "$op" != hold ]; then
	[ $# -ge 1 ] || fail "usage: $op SESSION ..."
	session "$1"
	shift
fi
case $op in
server | start*)
	: "${ANTHROPIC_BASE_URL:?ANTHROPIC_BASE_URL is not set}" "${OPENAI_BASE_URL:?OPENAI_BASE_URL is not set}" "${GOOGLE_GEMINI_BASE_URL:?GOOGLE_GEMINI_BASE_URL is not set}"
	;;
esac
case $op in
hold)
	status=0
	zest "$@" || status=$?
	sleep 2
	exit "$status"
	;;
server)
	[ $# -eq 0 ] || fail "usage: server"
	t kill-server >/dev/null 2>&1 || true
	exec tmux -L "$name" -f /dev/null -D
	;;
start)
	[ $# -ge 2 ] || fail "usage: start SESSION COLUMNS ROWS [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	shift 2
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- zest "$@"
	;;
start-shell)
	[ $# -eq 2 ] || fail "usage: start-shell SESSION COLUMNS ROWS"
	size "$1" "$2"
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$1" -y "$2" -c "$PWD" -- env "PS1=\$ " bash --norc --noprofile -i
	;;
start-symbols)
	[ $# -ge 3 ] || fail "usage: start-symbols SESSION COLUMNS ROWS WIDTH [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	width=$3
	shift 3
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -e "ZEST_SYMBOL_WIDTH=$width" -- zest "$@"
	;;
start-one-cpu | start-stalled)
	[ $# -ge 3 ] || fail "usage: $op SESSION COLUMNS ROWS HOME [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | *[!A-Za-z0-9_-]*) fail "a home name is letters, digits, - and _, not '$3'" ;;
	esac
	home="${ZEST_HOME:?ZEST_HOME is not set}/$3"
	shift 3
	fresh
	if [ "$op" = start-one-cpu ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -e "ZEST_HOME=$home" -e GOMAXPROCS=1 -- zest "$@"
	else
		[ $# -eq 0 ] || fail "start-stalled takes no Zest arguments"
		inner='zest; echo "exit code $?" >"$ZEST_HOME/exit-code"'
		if [ "$(uname -s)" = Linux ]; then
			set -- script -q -e -c "$inner" /dev/null
		else
			set -- script -q /dev/null sh -c "$inner"
		fi
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -e "ZEST_HOME=$home" -- zest-mcp-fake unread-stdout "$@"
	fi
	;;
start-in | start-in-with-tools)
	[ $# -ge 3 ] || fail "usage: $op SESSION COLUMNS ROWS FOLDER [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | /* | .. | ../* | */.. | */../*) fail "a folder is a path below the project folder, not '$3'" ;;
	esac
	dir="$PWD/$3"
	[ -d "$dir" ] || fail "no folder $3"
	shift 3
	fresh
	path=$PATH
	[ "$op" = start-in ] || path="$dir.tools:$PATH"
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env "PATH=$path" zest "$@"
	;;
start-in-home | start-with-tools | start-gateway | start-gateway-closed)
	[ $# -ge 4 ] || fail "usage: $op SESSION COLUMNS ROWS FOLDER HOME [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | /* | .. | ../* | */.. | */../*) fail "a folder is a path below the project folder, not '$3'" ;;
	esac
	case $4 in
	'' | *[!][A-Za-z0-9_-]*) fail "a home name is letters, digits, -, _, [ and ], not '$4'" ;;
	esac
	dir="$PWD/$3"
	[ -d "$dir" ] || fail "no folder $3"
	home="${ZEST_HOME:?ZEST_HOME is not set}/keys/$4"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 4
	mkdir -p "$home"
	fresh
	path=$PATH
	[ "$op" = start-in-home ] || path="$dir.tools:$PATH"
	[ ! -f "$home/zone" ] || set -- "TZ=:$home/zone" "$self" hold "$@"
	[ -f "$home/zone" ] || set -- "$self" hold "$@"
	[ "$op" != start-gateway-closed ] || set -- OPENAI_BASE_URL=http://127.0.0.1:9 "$@"
	case $op in start-gateway*) set -- GATEWAY_KEY=proctor-gateway-key-not-a-secret "BROWSER=browser" "$@" ;; esac
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env "PATH=$path" "ZEST_HOME=$home" "$@"
	;;
start-file-limit)
	[ $# -ge 4 ] || fail "usage: start-file-limit SESSION COLUMNS ROWS FOLDER KIB [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | *[!A-Za-z0-9_-]*) fail "a folder name is letters, digits, - and _, not '$3'" ;;
	esac
	number "$4" KIB
	dir="$PWD/$3"
	[ -d "$dir" ] || fail "no folder $3"
	home="${ZEST_HOME:?ZEST_HOME is not set}/keys/$3"
	kib=$4
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 4
	mkdir -p "$home"
	(
		trap '' XFSZ
		ulimit -f 1
		head -c 2048 /dev/zero >"$home/unit" 2>/dev/null
	) || true
	unit=$(($(wc -c <"$home/unit")))
	rm -f "$home/unit"
	[ "$unit" -gt 0 ] || fail "this shell's ulimit -f let nothing be written"
	blocks=$((kib * 1024 / unit))
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env "ZEST_HOME=$home" sh -c 'trap "" XFSZ; ulimit -f "$1"; shift; exec "$@"' start-file-limit "$blocks" "$self" hold "$@"
	;;
start-own-folders | start-below-own-home)
	[ $# -ge 3 ] || fail "usage: $op SESSION COLUMNS ROWS FOLDER [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | /* | .. | ../* | */.. | */../*) fail "a folder is a path below the project folder, not '$3'" ;;
	esac
	dir="$PWD/$3"
	[ -d "$dir" ] || fail "no folder $3"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 3
	fresh
	if [ "$op" = start-own-folders ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env -u ZEST_HOME "XDG_CONFIG_HOME=$dir.zest" "XDG_STATE_HOME=$dir.zest" "$self" hold "$@"
	else
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env "ZEST_HOME=$(dirname "$dir")" "$self" hold "$@"
	fi
	;;
start-default-home)
	[ $# -ge 4 ] || fail "usage: start-default-home SESSION COLUMNS ROWS HOME FOLDER [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | /* | .. | ../* | */.. | */../*) fail "a home is a path below the project folder, not '$3'" ;;
	esac
	case $4 in
	'' | /* | .. | ../* | */.. | */../*) fail "a folder is a path below the home folder, not '$4'" ;;
	esac
	home="$PWD/$3"
	dir="$home/$4"
	[ -d "$dir" ] || fail "no folder $3/$4"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 4
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- env -u ZEST_HOME -u XDG_CONFIG_HOME -u XDG_STATE_HOME "HOME=$home" "$self" hold "$@"
	;;
start-under-home)
	[ $# -ge 3 ] || fail "usage: start-under-home SESSION COLUMNS ROWS FOLDER [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | /* | .. | ../* | */.. | */../*) fail "a folder is a path below the home folder, not '$3'" ;;
	esac
	dir="${HOME:?HOME is not set}/$3"
	mkdir -p "$dir"
	shift 3
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$dir" -- zest "$@"
	;;
start-wx | pin-wx)
	[ $# -ge 3 ] || fail "usage: $op SESSION COLUMNS ROWS HOME [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | *[!A-Za-z0-9._-]*) fail "a home name is letters, digits, ., - and _, not '$3'" ;;
	esac
	home="${ZEST_HOME:?ZEST_HOME is not set}/wx/$3"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 3
	[ "$op" = start-wx ] || set -- extension pin "$@"
	mkdir -p "$home"
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env "ZEST_HOME=$home" "$self" hold "$@"
	;;
start-home | start-jobs | start-local | start-nocolor | start-nokey | start-own-address | start-truecolor)
	[ $# -ge 3 ] || fail "usage: $op SESSION COLUMNS ROWS FOLDER [ZEST ARGUMENTS...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | *[!A-Za-z0-9_-]*) fail "a folder name is letters, digits, - and _, not '$3'" ;;
	esac
	home="${ZEST_HOME:?ZEST_HOME is not set}/keys/$3"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 3
	mkdir -p "$home"
	fresh
	if [ "$op" = start-nokey ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env -u ANTHROPIC_API_KEY "ZEST_HOME=$home" "$self" hold "$@"
	elif [ "$op" = start-own-address ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env -u ANTHROPIC_API_KEY -u ANTHROPIC_BASE_URL HTTPS_PROXY=http://127.0.0.1:9 NO_PROXY=anthropic-sim BROWSER=/usr/bin/true "ZEST_HOME=$home" "$self" hold "$@"
	elif [ "$op" = start-local ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env -u ANTHROPIC_API_KEY "ZEST_HOME=$home" zest-split-proxy --local "$home/config.toml" -- env -u ANTHROPIC_BASE_URL HTTPS_PROXY=http://127.0.0.1:9 "$self" hold "$@"
	elif [ "$op" = start-jobs ]; then
		line=zest
		for word; do
			case $word in
			*"'"*) fail "an argument of start-jobs holds no single quote, not $word" ;;
			esac
			line="$line '$word'"
		done
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env -u ENV "ZEST_HOME=$home" "PS1=shell> " /bin/sh -i
		t send-keys -t "$pane" -l -- "$line" \; send-keys -t "$pane" -- Enter
	elif [ "$op" = start-nocolor ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env NO_COLOR=1 "ZEST_HOME=$home" "$self" hold "$@"
	elif [ "$op" = start-truecolor ]; then
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env TERM=xterm-256color COLORTERM=truecolor "ZEST_HOME=$home" "$self" hold "$@"
	else
		t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env "ZEST_HOME=$home" "$self" hold "$@"
	fi
	;;
start-login)
	[ $# -ge 3 ] || fail "usage: start-login SESSION COLUMNS ROWS FOLDER [NAME=VALUE...]"
	size "$1" "$2"
	cols=$1
	rows=$2
	case $3 in
	'' | *[!A-Za-z0-9_-]*) fail "a folder name is letters, digits, - and _, not '$3'" ;;
	esac
	home="${ZEST_HOME:?ZEST_HOME is not set}/keys/$3"
	self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
	shift 3
	for setting; do
		case $setting in
		BROWSER=* | SSH_CONNECTION=* | OPENAI_API_KEY=*) ;;
		*) fail "start-login sets only BROWSER, SSH_CONNECTION and OPENAI_API_KEY" ;;
		esac
	done
	mkdir -p "$home"
	fresh
	t set-option -g remain-on-exit on \; new-session -d -s "$pane" -x "$cols" -y "$rows" -c "$PWD" -- env -u OPENAI_BASE_URL -u ANTHROPIC_API_KEY HTTPS_PROXY=http://127.0.0.1:9 BROWSER=/usr/bin/true "$@" "ZEST_HOME=$home" "$self" hold
	;;
kill)
	[ $# -eq 0 ] || fail "usage: kill SESSION"
	pkill -KILL -P "$(t display-message -p -t "$pane" '#{pane_pid}')"
	;;
terminate)
	[ $# -eq 0 ] || fail "usage: terminate SESSION"
	pkill -TERM -P "$(t display-message -p -t "$pane" '#{pane_pid}')"
	;;
record)
	[ $# -eq 1 ] || fail "usage: record SESSION FILE"
	case $1 in
	'' | *[!A-Za-z0-9_.-]*) fail "a file name is letters, digits, dots, - and _, not '$1'" ;;
	esac
	mkdir -p "${ZEST_HOME:?ZEST_HOME is not set}/tab"
	t pipe-pane -O -t "$pane" "exec cat >'$ZEST_HOME/tab/$1'"
	;;
type-then-stop)
	[ $# -eq 1 ] || fail "usage: type-then-stop SESSION TEXT"
	t send-keys -t "$pane" -l -- "$1"
	pkill -TERM -P "$(t display-message -p -t "$pane" '#{pane_pid}')"
	;;
type)
	[ $# -eq 1 ] || fail "usage: type SESSION TEXT"
	t send-keys -t "$pane" -l -- "$1"
	;;
keys)
	[ $# -ge 1 ] || fail "usage: keys SESSION KEY..."
	t send-keys -t "$pane" -- "$@"
	;;
keys-once-recorded)
	[ $# -ge 3 ] || fail "usage: keys-once-recorded SESSION FOLDER TYPE KEY..."
	case $1 in
	'' | *[!A-Za-z0-9_-]*) fail "a folder name is letters, digits, - and _, not '$1'" ;;
	esac
	case $2 in
	'' | *[!a-z_]*) fail "a record type is lowercase letters and _, not '$2'" ;;
	esac
	sessions="${ZEST_HOME:?ZEST_HOME is not set}/keys/$1/sessions"
	record="\"type\":\"$2\""
	shift 2
	tries=0
	until grep -qs -- "$record" "$sessions"/*.jsonl; do
		tries=$((tries + 1))
		[ "$tries" -lt 750 ] || fail "no $record in $sessions within 15 s"
		sleep 0.02
	done
	t send-keys -t "$pane" -- "$@"
	;;
repeat)
	[ $# -eq 2 ] || fail "usage: repeat SESSION COUNT KEY"
	number "$1" count
	t send-keys -t "$pane" -N "$1" -- "$2"
	;;
type-slowly)
	[ $# -eq 2 ] || fail "usage: type-slowly SESSION MILLISECONDS TEXT"
	number "$1" milliseconds
	pause=$(printf '%d.%03d' $(($1 / 1000)) $(($1 % 1000)))
	rest=$2
	set --
	while [ -n "$rest" ]; do
		after=${rest#?}
		letter=${rest%"$after"}
		[ "$letter" != ";" ] || letter='\;'
		set -- "$@" send-keys -t "$pane" -l -- "$letter" ";" run-shell -d "$pause" ";"
		rest=$after
	done
	t "$@"
	;;
type-stalled | type-after-stall)
	[ $# -eq 4 ] || fail "usage: $op SESSION MILLISECONDS SHOWN FIRST REST"
	number "$1" milliseconds
	stop=$(printf '%d.%03d' $(($1 / 1000)) $(($1 % 1000)))
	pid=$(pgrep -P "$(t display-message -p -t "$pane" '#{pane_pid}')") || fail "$pane runs no program below its shell"
	t send-keys -t "$pane" -l -- "$3"
	until t capture-pane -p -t "$pane" | grep -qF -- "$2"; do
		[ $# -lt 24 ] || fail "$pane never showed $2"
		set -- "$@" waited
		sleep 0.01
	done
	kill -STOP "$pid"
	[ "$op" = type-after-stall ] || t send-keys -t "$pane" -l -- "$4"
	sleep "$stop"
	kill -CONT "$pid"
	[ "$op" = type-stalled ] || t send-keys -t "$pane" -l -- "$4"
	;;
press-in-jerks)
	[ $# -eq 2 ] || fail "usage: press-in-jerks SESSION COUNT KEY"
	number "$1" count
	pid=$(pgrep -P "$(t display-message -p -t "$pane" '#{pane_pid}')") || fail "$pane runs no program below its shell"
	t send-keys -t "$pane" -- "$2"
	left=$1
	while [ "$left" -gt 0 ]; do
		sleep 0.01
		kill -STOP "$pid"
		sleep 0.3
		kill -CONT "$pid"
		left=$((left - 1))
	done
	t capture-pane -p -t "$pane"
	;;
tap | tap-cursor)
	[ $# -eq 3 ] || fail "usage: $op SESSION MILLISECONDS COUNT KEY"
	number "$1" milliseconds
	number "$2" count
	pause=$(printf '%d.%03d' $(($1 / 1000)) $(($1 % 1000)))
	left=$2
	key=$3
	set --
	while [ "$left" -gt 0 ]; do
		set -- "$@" send-keys -t "$pane" -- "$key" ";" run-shell -d "$pause" ";"
		[ "$op" = tap ] || set -- "$@" display-message -p -t "$pane" 'cursor-visible=#{cursor_flag}' ";"
		left=$((left - 1))
	done
	t "$@"
	;;
press)
	[ $# -ge 2 ] || fail "usage: press SESSION MILLISECONDS KEY..."
	number "$1" milliseconds
	pause=$(printf '%d.%03d' $(($1 / 1000)) $(($1 % 1000)))
	shift
	left=$#
	while [ "$left" -gt 0 ]; do
		key=$1
		shift
		set -- "$@" send-keys -t "$pane" -- "$key" ";" run-shell -d "$pause" ";"
		left=$((left - 1))
	done
	t "$@" capture-pane -p -t "$pane" | LC_ALL=C.UTF-8 expand
	;;
pages)
	[ $# -eq 2 ] || fail "usage: pages SESSION COUNT KEY"
	number "$1" count
	left=$1
	seen=$(t capture-pane -p -t "$pane")
	while :; do
		printf '%s\n' "$seen" | LC_ALL=C.UTF-8 expand
		[ "$left" -gt 0 ] || break
		left=$((left - 1))
		t send-keys -t "$pane" -- "$2"
		tries=0
		while now=$(t capture-pane -p -t "$pane") && [ "$now" = "$seen" ] && [ "$tries" -lt 60 ]; do
			tries=$((tries + 1))
			sleep 0.05
		done
		[ "$now" != "$seen" ] || break
		until [ "$now" = "$seen" ]; do
			seen=$now
			sleep 0.05
			now=$(t capture-pane -p -t "$pane")
		done
	done
	;;
hex)
	[ $# -ge 1 ] || fail "usage: hex SESSION BYTE..."
	for byte in "$@"; do
		case $byte in
		[0-9a-f][0-9a-f]) ;;
		*) fail "a byte is two lowercase hex digits, not '$byte'" ;;
		esac
	done
	t send-keys -t "$pane" -H -- "$@"
	;;
hex-string)
	[ $# -eq 1 ] || fail "usage: hex-string SESSION HEX"
	case $1 in
	'' | *[!0-9a-f]*) fail "a hex string is lowercase hex digits, not '$1'" ;;
	esac
	[ $((${#1} % 2)) -eq 0 ] || fail "a hex string has an even number of digits"
	hex=$1
	set --
	while [ -n "$hex" ]; do
		rest=${hex#??}
		set -- "$@" "${hex%"$rest"}"
		hex=$rest
	done
	t send-keys -t "$pane" -H -- "$@"
	;;
paste)
	[ $# -eq 1 ] || fail "usage: paste SESSION TEXT"
	t set-buffer -b zest-paste -- "$1"
	t paste-buffer -p -d -b zest-paste -t "$pane"
	;;
type-file)
	[ $# -eq 1 ] || fail "usage: type-file SESSION FILE"
	case $1 in
	'' | /* | .. | ../* | */.. | */../*) fail "a file is a path below the project folder, not '$1'" ;;
	esac
	[ -f "$PWD/$1" ] || fail "no file $1"
	t send-keys -t "$pane" -l -- "$(cat "$PWD/$1")"
	;;
paste-file | paste-file-plain | paste-in-pieces)
	[ $# -eq 1 ] || fail "usage: $op SESSION FILE"
	case $1 in
	'' | /* | .. | ../* | */.. | */../*) fail "a file is a path below the project folder, not '$1'" ;;
	esac
	[ -f "$PWD/$1" ] || fail "no file $1"
	t load-buffer -b zest-paste -- "$PWD/$1"
	if [ "$op" = paste-file ]; then
		t paste-buffer -p -d -b zest-paste -t "$pane"
		exit
	fi
	if [ "$op" = paste-in-pieces ]; then
		t set-buffer -b zest-piece -- "$(printf '\rpiece-of-the-text')"
		left=12
		while [ "$left" -gt 0 ]; do
			t paste-buffer -r -b zest-piece -t "$pane"
			sleep 0.02
			left=$((left - 1))
		done
		t delete-buffer -b zest-piece
	fi
	t paste-buffer -r -d -b zest-paste -t "$pane"
	;;
resize)
	size "$@"
	t resize-window -t "$pane" -x "$1" -y "$2"
	;;
screen)
	[ $# -eq 0 ] || fail "usage: screen SESSION"
	t display-message -p -t "$pane" '#{cursor_x},#{cursor_y},#{pane_dead},#{pane_dead_status},#{cursor_flag},#{cursor_blinking}' \; capture-pane -p -t "$pane" |
		LC_ALL=C.UTF-8 expand | LC_ALL=C awk '
		NR == 1 { split($0, state, ","); next }
		{ line[NR - 2] = $0 }
		$0 != "" { last = NR - 2 }
		/^  (•··|••·|•••|·••|··•|···) |\/undo is (working|stopping)|\/diff is reading|\/undo: [0-9]+ of [0-9]+;|\/fork is undoing/ { busy = 1 }
		/⊞ builder: / && !/⊞ builder: (finished|stopped (by|at|with)|failed)/ { busy = 1 }
		END {
			if (NR == 0) exit 1
			row = line[state[2] + 0]
			if (index(row, "› /") == 1) busy = 1
			print "cursor=" state[1] "," state[2]
			print "cursor-row=" row
			print "exited=" state[3]
			print "exit-code=" state[4]
			print "cursor-visible=" state[5]
			print "cursor-blinking=" state[6]
			print "busy=" (busy ? "yes" : "no")
			print "screen:"
			for (i = 0; i <= last; i++) print line[i]
		}'
	;;
colors)
	[ $# -eq 0 ] || fail "usage: colors SESSION"
	t capture-pane -p -e -t "$pane" | LC_ALL=C.UTF-8 expand
	;;
history)
	[ $# -eq 0 ] || fail "usage: history SESSION"
	t capture-pane -p -S - -E - -t "$pane" | LC_ALL=C.UTF-8 expand
	;;
*)
	fail "usage: zest-tmux server | start SESSION COLUMNS ROWS [ARGS...] | start-shell SESSION COLUMNS ROWS | start-symbols SESSION COLUMNS ROWS WIDTH [ARGS...] | start-one-cpu SESSION COLUMNS ROWS HOME [ARGS...] | start-stalled SESSION COLUMNS ROWS HOME | start-in SESSION COLUMNS ROWS FOLDER [ARGS...] | start-in-with-tools SESSION COLUMNS ROWS FOLDER [ARGS...] | start-in-home SESSION COLUMNS ROWS FOLDER HOME [ARGS...] | start-with-tools SESSION COLUMNS ROWS FOLDER HOME [ARGS...] | start-own-folders SESSION COLUMNS ROWS FOLDER [ARGS...] | start-below-own-home SESSION COLUMNS ROWS FOLDER [ARGS...] | start-default-home SESSION COLUMNS ROWS HOME FOLDER [ARGS...] | start-gateway SESSION COLUMNS ROWS FOLDER HOME [ARGS...] | start-gateway-closed SESSION COLUMNS ROWS FOLDER HOME [ARGS...] | start-file-limit SESSION COLUMNS ROWS FOLDER KIB [ARGS...] | start-under-home SESSION COLUMNS ROWS FOLDER [ARGS...] | start-home SESSION COLUMNS ROWS FOLDER [ARGS...] | start-jobs SESSION COLUMNS ROWS FOLDER [ARGS...] | start-local SESSION COLUMNS ROWS FOLDER [ARGS...] | start-nocolor SESSION COLUMNS ROWS FOLDER [ARGS...] | start-nokey SESSION COLUMNS ROWS FOLDER [ARGS...] | start-own-address SESSION COLUMNS ROWS FOLDER [ARGS...] | start-truecolor SESSION COLUMNS ROWS FOLDER [ARGS...] | start-login SESSION COLUMNS ROWS FOLDER [NAME=VALUE...] | start-wx SESSION COLUMNS ROWS HOME [ARGS...] | pin-wx SESSION COLUMNS ROWS HOME [ARGS...] | kill SESSION | terminate SESSION | record SESSION FILE | type SESSION TEXT | type-then-stop SESSION TEXT | keys SESSION KEY... | keys-once-recorded SESSION FOLDER TYPE KEY... | repeat SESSION COUNT KEY | type-slowly SESSION MILLISECONDS TEXT | type-stalled SESSION MILLISECONDS SHOWN FIRST REST | type-after-stall SESSION MILLISECONDS SHOWN FIRST REST | press-in-jerks SESSION COUNT KEY | type-file SESSION FILE | tap SESSION MILLISECONDS COUNT KEY | tap-cursor SESSION MILLISECONDS COUNT KEY | press SESSION MILLISECONDS KEY... | pages SESSION COUNT KEY | hex SESSION BYTE... | hex-string SESSION HEX | paste SESSION TEXT | paste-file SESSION FILE | paste-file-plain SESSION FILE | paste-in-pieces SESSION FILE | resize SESSION COLUMNS ROWS | screen SESSION | colors SESSION | history SESSION"
	;;
esac
