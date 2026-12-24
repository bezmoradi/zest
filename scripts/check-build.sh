#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
home=$(mktemp -d "${TMPDIR:-/tmp}/check-build.XXXXXX") || exit 2
trap 'rm -rf "$home"' EXIT
trap 'exit 1' HUP INT TERM

tree() {
	git status --porcelain --untracked-files=all && git diff HEAD | git hash-object --stdin
}

before=$(tree) || exit 2
make --no-print-directory build || exit 1
declared=$(sed -n 's/^const VERSION = "\(v[^"]*\)"$/\1/p' cmd/zest/version.go)
tagged=$(git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)
got=$(ZEST_HOME="$home" ./zest version) || exit 1
echo "$got"
case $tagged:$got in
"$tagged:zest $tagged" | ":zest $declared+unstamped"*) ;;
*)
	echo "check-build: zest reports '$got', but this commit is '${tagged:-$declared+unstamped}'"
	exit 1
	;;
esac
after=$(tree) || exit 2
[ "$before" = "$after" ] || {
	printf '%s\n' "$after"
	echo "check-build: the build changed or added files in the checkout"
	exit 1
}
