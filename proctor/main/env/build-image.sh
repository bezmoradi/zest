#!/bin/sh
set -eu
umask 022
tag=${1:?usage: build-image.sh TAG CHECKOUT}
checkout=$(cd "${2:?usage: build-image.sh TAG CHECKOUT}" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)
label=zest-proctor.checkout
fail() {
	echo "build-image: $*" >&2
	exit 1
}
remove_image() {
	docker image rm --no-prune "$1" >&2 || echo "build-image: couldn't remove $1, a test image of an earlier build; perhaps a container still uses it" >&2
}
remove_old_images() {
	labelled=$(docker image ls --all --quiet --no-trunc --filter "label=$label") || fail "can't list the test images of earlier builds"
	for id in $(printf '%s\n' "$labelled" | sort -u); do
		origin=$(docker image inspect --format "{{index .Config.Labels \"$label\"}}" "$id") || continue
		tags=$(docker image inspect --format '{{range .RepoTags}}{{println .}}{{end}}' "$id") || continue
		if [ -z "$tags" ]; then
			if [ "$origin" = "$checkout" ] || [ ! -d "$origin" ]; then
				remove_image "$id"
			fi
		elif [ ! -d "$origin" ]; then
			for old in $tags; do
				remove_image "$old"
			done
		fi
	done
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
docker build --label "$label=$checkout" --tag "$tag" "$ctx" >&2
remove_old_images
docker image inspect --format '{{.Id}}' "$tag"
