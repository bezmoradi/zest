#!/bin/sh
set -eu
fail() {
	echo "undo-pair: $*" >&2
	exit 2
}
usage="usage: undo-pair shell PAIR COMMAND | remove PAIR | start PAIR | resume PAIR | ask PAIR TEXT | said PAIR SIDE | files PAIR SIDE | contents PAIR SIDE | lost PAIR SIDE CONTENTS"
[ $# -ge 2 ] || fail "$usage"
op=$1
pair=$2
shift 2
case $pair in
'' | *[!A-Za-z0-9-]*) fail "a pair's name is letters, digits and -, not '$pair'" ;;
esac
tmux=$(dirname "$0")/zest-tmux
open() {
	(cd project && "$tmux" start-in-home "u-$1-$pair" 1000 50 "undo-$1-$pair" "undo-$1-$pair" --autopilot ${2:+"$2"})
}
paths() {
	find . -path ./.git -prune -o ! -type d -print | LC_ALL=C sort
}
mode() {
	ls -ld "$1" | cut -c 1-10
}
content() {
	if [ -h "$1" ]; then
		printf 'link to %s\n' "$(readlink "$1")"
	elif [ -r "$1" ]; then
		tr '\n' '|' <"$1"
		echo
	else
		echo closed
	fi
}
folders() {
	while read -r file; do
		while [ "$file" != . ]; do
			file=$(dirname "$file")
			echo "$file"
		done
	done | LC_ALL=C sort -u
}
contents() {
	(
		cd "$1"
		paths | while read -r file; do
			[ ! -h "$file" ] && [ ! -r "$file" ] || content "$file"
		done
	)
}
case $op in
said | files | contents | lost)
	[ $# -ge 1 ] || fail "$usage"
	case $1 in
	live | back) side=$1 ;;
	*) fail "a side is live or back, not '$1'" ;;
	esac
	shift
	project=project/undo-$side-$pair
	;;
esac
case $op in
shell)
	[ $# -eq 1 ] || fail "$usage"
	for side in live back; do
		mkdir -p "project/undo-$side-$pair"
		(cd "project/undo-$side-$pair" && sh -c "$1" >/dev/null 2>&1) || echo "the command ended with an error in undo-$side-$pair"
	done
	;;
remove)
	for side in live back; do
		for folder in "project/undo-$side-$pair" "zest-home/keys/undo-$side-$pair"; do
			[ ! -d "$folder" ] || chmod -R u+rwX "$folder"
			rm -rf "$folder"
		done
	done
	;;
start)
	open live
	open back
	;;
resume)
	open back --continue
	;;
ask)
	[ $# -eq 1 ] || fail "$usage"
	for side in live back; do "$tmux" type "u-$side-$pair" "$1"; done
	sleep 0.1
	for side in live back; do "$tmux" keys "u-$side-$pair" Enter; done
	;;
said)
	"$tmux" history "u-$side-$pair" | awk '
		/^─/ { on = 0 }
		/^› \/undo$/ { on = 1; said = "" }
		on { said = said $0 "\n" }
		END { printf "%s", said }' | sed -e 's/[0-9]\{4\}-[0-9][0-9]-[0-9][0-9] [0-9:]\{8\} UTC/TIME/' -e 's|/[^ ]*/kept/|KEPT/|g'
	;;
files)
	cd "$project"
	covered=$(paths | grep -vx ./ignored.txt)
	printf '%s\n' "$covered" | folders | while read -r name; do echo "$(mode "$name") $name/"; done
	printf '%s\n' "$covered" | while read -r name; do echo "$(mode "$name") $name = $(content "$name")"; done
	;;
contents)
	contents "$project" | LC_ALL=C sort -u
	;;
lost)
	[ $# -eq 1 ] || fail "$usage"
	there=$(
		contents "$project"
		for kept in "zest-home/keys/undo-$side-$pair"/snapshots/*/kept; do
			[ ! -d "$kept" ] || contents "$kept"
		done
	)
	printf '%s\n' "$1" | while read -r content; do
		printf '%s\n' "$there" | grep -qxF -- "$content" || [ -z "$content" ] || echo "neither in the project nor kept: $content"
	done
	echo compared
	;;
*)
	fail "$usage"
	;;
esac
