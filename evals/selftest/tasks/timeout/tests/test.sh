#!/bin/sh
before=$(cat /app/leftover.txt 2>/dev/null | wc -l)
sleep 4
after=$(cat /app/leftover.txt 2>/dev/null | wc -l)
left=$(for d in /proc/[0-9]*; do tr '\0' ' ' 2>/dev/null <"$d/cmdline"; echo; done | grep -e 'zest-eva[l]/zest' -e 'leftove[r]' || true)
printf 'lines before %s after %s\n%s\n' "$before" "$after" "$left" >/logs/verifier/leftovers.txt
if [ "$before" = "$after" ] && [ -z "$left" ]; then
	echo 1 >/logs/verifier/reward.txt
else
	echo 0 >/logs/verifier/reward.txt
fi
