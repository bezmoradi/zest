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
	CGO_ENABLED=0 go build -C "$checkout" -trimpath -o "$shared/bin/zest.part" ./cmd/zest
	mv -f "$shared/bin/zest.part" "$shared/bin/zest"
	echo "prepare: built $("$shared/bin/zest" version) into $shared/bin"
	;;
*)
	fail "ZEST_PROCTOR_TOPOLOGY is '$ZEST_PROCTOR_TOPOLOGY'; it must be loopback or container"
	;;
esac
