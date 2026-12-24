#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
guests=proctor/tools/wasmguests/
found=$(git ls-files --cached --others --exclude-standard -- go.mod '*/go.mod') || exit 2
dirs=$(printf '%s\n' "$found" | sed 's|^go\.mod$|.|; s|/go\.mod$||')
case ${1:-} in
host) dirs=$(printf '%s\n' "$dirs" | grep -v "^$guests") ;;
wasm) dirs=$(printf '%s\n' "$dirs" | grep "^$guests") ;;
*)
	echo "usage: scripts/go-modules.sh host|wasm" >&2
	echo "  lists the folders of the Go modules that run on this machine, or of the WebAssembly guests" >&2
	exit 2
	;;
esac
[ -n "$dirs" ] || {
	echo "go-modules: git lists no $1 module" >&2
	exit 1
}
printf '%s\n' "$dirs"
