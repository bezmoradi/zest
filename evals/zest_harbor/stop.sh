#!/bin/sh
set -u
procs() {
	printf '%s/stat\n' /proc/[0-9]* | awk '{
		if ((getline line < $0) > 0) {
			for (j = length(line); j > 0 && substr(line, j, 1) != ")"; j--) {
			}
			split(substr(line, j + 2), f, " ")
			print line + 0, f[2], f[20], f[1]
		}
		close($0)
	}'
}
case ${1:-} in
snapshot)
	procs | awk '{ print $1 ":" $3 }'
	exit 0
	;;
stop)
	[ $# -ge 3 ] || exit 2
	;;
*)
	echo "usage: stop.sh snapshot | stop DIR SECONDS [PID:START...]" >&2
	exit 2
	;;
esac
dir=$2
wait_secs=$3
shift 3
keep="$*"
self=$$

leftovers() {
	procs | awk -v keep="$keep" -v self="$self" '
		BEGIN {
			n = split(keep, k, " ")
			for (i = 1; i <= n; i++) kept[k[i]] = 1
		}
		{ parent[$1] = $2; start[$1] = $3; state[$1] = $4 }
		END {
			depth = 0
			for (a = self; (a in parent) && depth < 4096; a = parent[a]) {
				mine[a] = 1
				depth++
			}
			for (p in parent) {
				if (p == 1 || state[p] == "Z" || (p in mine) || ((p ":" start[p]) in kept)) continue
				skip = 0
				depth = 0
				for (a = parent[p]; (a in parent) && a != 1 && depth < 4096; a = parent[a]) {
					if (a == self || ((a ":" start[a]) in kept)) {
						skip = 1
						break
					}
					depth++
				}
				if (!skip) print p
			}
		}'
}

is_zest() {
	case $1 in
	'' | *[!0-9]*) return 1 ;;
	esac
	[ "$(tr '\0' '\n' 2>/dev/null <"/proc/$1/cmdline" | head -n 1)" = "$dir/zest" ]
}

pause() {
	sleep 0.2 2>/dev/null || sleep 1
}

zest_pid=
[ ! -r "$dir/pid" ] || zest_pid=$(cat "$dir/pid" 2>/dev/null)
stuck=
if is_zest "$zest_pid"; then
	kill -INT "$zest_pid" 2>/dev/null
	ticks=0
	while is_zest "$zest_pid" && [ "$ticks" -lt $((wait_secs * 5)) ]; do
		pause
		ticks=$((ticks + 1))
	done
	if is_zest "$zest_pid"; then
		echo "zest: pid $zest_pid still running ${wait_secs}s after SIGINT"
		stuck=yes
	else
		echo "zest: pid $zest_pid exited after SIGINT"
	fi
else
	echo "zest: not running"
fi

if [ -z "$stuck" ]; then
	ticks=0
	while [ -n "$(leftovers)" ] && [ "$ticks" -lt 25 ]; do
		pause
		ticks=$((ticks + 1))
	done
fi

stopped=
rounds=0
while [ "$rounds" -lt 100 ]; do
	found=
	for p in $(leftovers); do
		case " $stopped " in
		*" $p "*) continue ;;
		esac
		kill -STOP "$p" 2>/dev/null
		stopped="$stopped $p"
		found=yes
	done
	[ -n "$found" ] || break
	rounds=$((rounds + 1))
done
for p in $stopped; do
	echo "killed: $p $(tr '\0' ' ' 2>/dev/null <"/proc/$p/cmdline" | cut -c 1-200)"
	kill -KILL "$p" 2>/dev/null
done
rm -f "$dir/pid"

ticks=0
while [ -n "$(leftovers)" ] && [ "$ticks" -lt 10 ]; do
	pause
	ticks=$((ticks + 1))
done
left=$(leftovers | tr '\n' ' ')
if [ -n "$left" ]; then
	echo "still running: $left"
	exit 1
fi
echo "clean: no process the run started is left"
