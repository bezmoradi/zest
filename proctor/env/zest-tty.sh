#!/bin/sh
set -u
line=zest
for arg in "$@"; do
	line="$line '$(printf '%s' "$arg" | sed "s/'/'\\\\''/g")'"
done
if [ -n "${ZEST_TTY_ROWS:-}" ]; then
	case ${ZEST_TTY_ROWS}x${ZEST_TTY_COLS:-} in *[!0-9x]* | x* | *x) echo "zest-tty: ZEST_TTY_ROWS and ZEST_TTY_COLS must be whole numbers" >&2; exit 64;; esac
	line="stty rows $ZEST_TTY_ROWS cols $ZEST_TTY_COLS && exec $line"
fi
if script --version >/dev/null 2>&1; then
	script -q -e -c "$line" /dev/null
else
	script -q /dev/null /bin/sh -c "$line"
fi
echo "zest-exit=$?"
