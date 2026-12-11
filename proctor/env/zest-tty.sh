#!/bin/sh
set -u
if script --version >/dev/null 2>&1; then
	line=zest
	for arg in "$@"; do
		line="$line '$(printf '%s' "$arg" | sed "s/'/'\\\\''/g")'"
	done
	script -q -e -c "$line" /dev/null
else
	script -q /dev/null zest "$@"
fi
echo "zest-exit=$?"
