#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
root=$(pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/rehearse-release.XXXXXX") || exit 2
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

commit=$(git rev-parse HEAD) || exit 2
echo "rehearse-release: releasing $commit in a temporary clone, whose tag stays there"
git clone --quiet --no-tags "$root" "$work/clone" && cd "$work/clone" && git checkout --quiet --detach "$commit" || exit 1
version=$(sed -n 's/^const VERSION = "v\([^"]*\)"$/\1/p' cmd/zest/version.go)
[ -n "$version" ] || {
	echo "rehearse-release: cmd/zest/version.go declares no VERSION"
	exit 1
}
git tag "v$version" || exit 1
scripts/release-notes.sh "$version" bezmoradi/zest "$commit" "$work/notes.md" || exit 1
scripts/release.sh "$version" "$work/dist" && scripts/check-release.sh "$version" "$work/dist"
