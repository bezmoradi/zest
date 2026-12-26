#!/bin/sh
set -eu
usage='usage: programs.sh names | programs.sh build FOLDER CHECKOUT'
fail() {
	echo "programs: $*" >&2
	exit 1
}
helpers='zest-jsonl-check=jsonlcheck
zest-mcp-fake=mcpfake
zest-acp-client=acpclient
zest-split-proxy=splitproxy
zest-tls-echo=tlsecho
zest-login-fake=loginfake'
build() {
	program=$1 module=$2
	shift 2
	CGO_ENABLED=0 go build -C "$module" -trimpath "$@" -o "$out/$program.part"
	mv -f "$out/$program.part" "$out/$program"
}
case ${1:-} in
names)
	[ $# -eq 1 ] || fail "$usage"
	echo zest
	for helper in $helpers; do
		echo "${helper%%=*}"
	done
	;;
build)
	[ $# -eq 3 ] || fail "$usage"
	mkdir -p "$2"
	out=$(cd "$2" && pwd -P)
	checkout=$(cd "$3" && pwd -P)
	here=$(cd "$(dirname "$0")" && pwd -P)
	build zest "$checkout/cmd/zest" -ldflags "-X main.stamp=$(git -C "$checkout" describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)"
	for helper in $helpers; do
		build "${helper%%=*}" "$here/../tools/${helper#*=}"
	done
	;;
*)
	fail "$usage"
	;;
esac
