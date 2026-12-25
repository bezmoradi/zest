#!/bin/sh
set -eu
umask 022
tag=${1:?usage: build-image.sh TAG CHECKOUT}
checkout=$(cd "${2:?usage: build-image.sh TAG CHECKOUT}" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)
fail() {
	echo "build-image: $*" >&2
	exit 1
}
missing=
for tool in docker go; do
	command -v "$tool" >/dev/null || missing="$missing $tool"
done
[ -z "$missing" ] || fail "these aren't on PATH:$missing"
arch=$(docker version --format '{{.Server.Arch}}') || fail "can't ask Docker which architecture it runs"
ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
GOOS=linux GOARCH="$arch" "$here/programs.sh" build "$ctx/bin" "$checkout"
"$here/wasm.sh" "$ctx/wasm" >/dev/null
chmod 0755 "$ctx/wasm"
chmod 0444 "$ctx/wasm"/*
cp "$here/../environments/image/Dockerfile" "$ctx/Dockerfile"
docker build --quiet --tag "$tag" "$ctx" >/dev/null
docker image inspect --format '{{.Id}}' "$tag"
