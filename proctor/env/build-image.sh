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
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$checkout" -trimpath -ldflags "-X main.stamp=$(git -C "$checkout" describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)" -o "$ctx/zest" ./cmd/zest
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/jsonlcheck" -trimpath -o "$ctx/zest-jsonl-check" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/mcpfake" -trimpath -o "$ctx/zest-mcp-fake" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/acpclient" -trimpath -o "$ctx/zest-acp-client" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/splitproxy" -trimpath -o "$ctx/zest-split-proxy" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/tlsecho" -trimpath -o "$ctx/zest-tls-echo" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$here/../tools/loginfake" -trimpath -o "$ctx/zest-login-fake" .
"$here/wasm.sh" "$ctx/wasm" >/dev/null
cp "$here/../environments/image/Dockerfile" "$ctx/Dockerfile"
docker build --quiet --tag "$tag" "$ctx" >/dev/null
docker image inspect --format '{{.Id}}' "$tag"
