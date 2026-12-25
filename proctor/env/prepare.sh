#!/bin/sh
set -eu
umask 077
fail() {
	echo "prepare: $*" >&2
	exit 1
}
shared=${PROCTOR_SHARED_DIR:?PROCTOR_SHARED_DIR is not set}
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)

if [ -n "${ZEST_IMAGE:-}" ]; then
	echo "prepare: testing $ZEST_IMAGE, which was built before the run"
	exit 0
fi
[ "$(pwd -P)" = "$checkout" ] || fail "no ZEST_IMAGE: an authoritative run tests the image the build job built, which the workflow passes with --environment-var"

case ${ZEST_PROCTOR_TOPOLOGY:-loopback} in
container)
	tag="zest-proctor:local-$(printf '%s' "$checkout" | cksum | cut -d ' ' -f 1)"
	id=$("$here/build-image.sh" "$tag" "$checkout")
	printf '%s\n' "$tag" >"$shared/image.part"
	mv -f "$shared/image.part" "$shared/image"
	echo "prepare: built $tag, $id"
	;;
loopback)
	command -v go >/dev/null || fail "go isn't on PATH"
	mkdir -p "$shared/bin"
	CGO_ENABLED=0 go build -C "$checkout" -trimpath -ldflags "-X main.stamp=$(git -C "$checkout" describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)" -o "$shared/bin/zest.part" ./cmd/zest
	CGO_ENABLED=0 go build -C "$here/../tools/jsonlcheck" -trimpath -o "$shared/bin/zest-jsonl-check.part" .
	CGO_ENABLED=0 go build -C "$here/../tools/mcpfake" -trimpath -o "$shared/bin/zest-mcp-fake.part" .
	CGO_ENABLED=0 go build -C "$here/../tools/acpclient" -trimpath -o "$shared/bin/zest-acp-client.part" .
	CGO_ENABLED=0 go build -C "$here/../tools/splitproxy" -trimpath -o "$shared/bin/zest-split-proxy.part" .
	CGO_ENABLED=0 go build -C "$here/../tools/tlsecho" -trimpath -o "$shared/bin/zest-tls-echo.part" .
	CGO_ENABLED=0 go build -C "$here/../tools/loginfake" -trimpath -o "$shared/bin/zest-login-fake.part" .
	mv -f "$shared/bin/zest.part" "$shared/bin/zest"
	mv -f "$shared/bin/zest-jsonl-check.part" "$shared/bin/zest-jsonl-check"
	mv -f "$shared/bin/zest-mcp-fake.part" "$shared/bin/zest-mcp-fake"
	mv -f "$shared/bin/zest-acp-client.part" "$shared/bin/zest-acp-client"
	mv -f "$shared/bin/zest-split-proxy.part" "$shared/bin/zest-split-proxy"
	mv -f "$shared/bin/zest-tls-echo.part" "$shared/bin/zest-tls-echo"
	mv -f "$shared/bin/zest-login-fake.part" "$shared/bin/zest-login-fake"
	"$here/wasm.sh" "$shared/wasm"
	echo "prepare: built $("$shared/bin/zest" version), zest-jsonl-check, zest-mcp-fake, zest-acp-client, zest-split-proxy, zest-tls-echo and zest-login-fake into $shared/bin, and the WebAssembly test modules into $shared/wasm"
	;;
*)
	fail "ZEST_PROCTOR_TOPOLOGY is '$ZEST_PROCTOR_TOPOLOGY'; it must be loopback or container"
	;;
esac
