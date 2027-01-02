#!/bin/sh
set -eu
cd "$(dirname -- "$0")/.."
heading=$(sed -n -e '/^## Unreleased$/d' -e '/^## /{p;q;}' CHANGELOG.md)
newest=$(printf '%s\n' "$heading" | sed -n -E 's/^## ([0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?) \([0-9]{4}-[0-9]{2}-[0-9]{2}\)$/\1/p')
[ -n "$newest" ] || {
	echo "newest-release: the first release section of CHANGELOG.md must read '## X.Y.Z (YYYY-MM-DD)', not '$heading'" >&2
	exit 1
}
echo "$newest"
