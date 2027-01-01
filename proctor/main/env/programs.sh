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
names() {
	echo zest
	for helper in $helpers; do
		echo "${helper%%=*}"
	done
}
sums() {
	(cd "$out" && names | xargs sha256sum)
}
build() {
	program=$1 module=$2
	shift 2
	CGO_ENABLED=0 go build -C "$module" -trimpath "$@" -o "$out/$program"
}
case ${1:-} in
names)
	[ $# -eq 1 ] || fail "$usage"
	names
	;;
build)
	[ $# -eq 3 ] || fail "$usage"
	mkdir -p "$2"
	out=$(cd "$2" && pwd -P)
	checkout=$(cd "$3" && pwd -P)
	here=$(cd "$(dirname "$0")" && pwd -P)
	if [ ! -s "$out.sums" ] || [ "$(sums 2>/dev/null)" != "$(cat "$out.sums")" ]; then
		(cd "$out" && names | xargs rm -rf)
	fi
	stamp=$(git -C "$checkout" describe --tags --match 'v[0-9]*' --dirty 2>/dev/null) || stamp="v$(sh "$checkout/scripts/newest-release.sh")-untagged"
	build zest "$checkout/cmd/zest" -tags grpcnotrace -ldflags "-X main.stamp=$stamp"
	for helper in $helpers; do
		build "${helper%%=*}" "$here/../tools/${helper#*=}" -buildvcs=false
	done
	sums >"$out.sums"
	;;
*)
	fail "$usage"
	;;
esac
