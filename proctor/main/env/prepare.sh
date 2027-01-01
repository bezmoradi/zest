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
	"$here/programs.sh" build "$shared/bin" "$checkout"
	for run in "$shared"/run-*; do
		kill -0 "${run##*-}" 2>/dev/null || rm -rf "$run"
	done
	run=$shared/run-$PPID
	rm -rf "$run"
	mkdir "$run"
	"$here/clone.sh" -R "$shared/bin" "$run/bin"
	"$here/wasm.sh" "$run/wasm"
	echo "prepare: $("$run/bin/zest" version), its helper programs and the WebAssembly test modules are in $run"
	;;
*)
	fail "ZEST_PROCTOR_TOPOLOGY is '$ZEST_PROCTOR_TOPOLOGY'; it must be loopback or container"
	;;
esac
