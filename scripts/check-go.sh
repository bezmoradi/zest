#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
govulncheck_version=v1.10.0
targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"
host=$(sh scripts/go-modules.sh host) || exit 2
wasm=$(sh scripts/go-modules.sh wasm) || exit 2
wasm_flags=$(sh scripts/go-modules.sh wasm-flags) || exit 2
export GOWORK=off
failed=

note() {
	echo "check-go: $1"
	failed="$failed
  $1"
}

finish() {
	[ -z "$failed" ] || {
		echo "check-go: failed:$failed"
		exit 1
	}
	echo "check-go: $1"
	exit 0
}

module() {
	go vet ./... || note "go vet in $1"
	go fix -diff ./... || note "go fix would change $1; run make fix"
	go mod tidy -diff || note "go.mod or go.sum in $1 isn't tidy; run go mod tidy there"
}

listed() {
	(cd "$root/$3" && GOOS=$1 GOARCH=$2 CGO_ENABLED=0 go list -f '{{$dir := .Dir}}{{range .GoFiles}}{{$dir}}/{{.}}{{"\n"}}{{end}}' ./...) >>"$logs/listed" || note "go list in $3 for $1"
}

unseen() {
	logs=$(mktemp -d "${TMPDIR:-/tmp}/check-go.XXXXXX") || exit 2
	trap 'rm -rf "$logs"' EXIT
	trap 'exit 1' HUP INT TERM
	for m in $host; do
		listed linux amd64 "$m"
		listed darwin arm64 "$m"
	done
	for m in $wasm; do GOFLAGS=$wasm_flags listed wasip1 wasm "$m"; done
	git -C "$root" ls-files -co --exclude-standard -- '*.go' | while IFS= read -r f; do
		[ ! -e "$root/$f" ] || printf '%s/%s\n' "$root" "$f"
	done | sort -u >"$logs/files"
	sort -u "$logs/listed" | comm -13 - "$logs/files" >"$logs/unseen"
	[ ! -s "$logs/unseen" ] || {
		cat "$logs/unseen"
		note "go list ./... leaves out the files above, so no Go check reads them; look for an ignore line in go.mod, a folder or file name that starts with _ or ., or a build constraint"
	}
}

target() {
	GOOS=${1%/*} GOARCH=${1#*/} CGO_ENABLED=0
	export GOOS GOARCH CGO_ENABLED
	go build ./... && go vet ./...
}

root=$(pwd)
case ${1:-} in
modules)
	unformatted=$(git ls-files -co --exclude-standard -z '*.go' | xargs -0 gofmt -l) || note "gofmt couldn't read every Go file"
	[ -z "$unformatted" ] || {
		printf '%s\n' "$unformatted"
		note "gofmt would change the files above; run gofmt -w on them"
	}
	for m in $host; do
		cd "$root/$m" || exit 2
		module "$m"
	done
	GOOS=wasip1 GOARCH=wasm GOFLAGS=$wasm_flags
	export GOOS GOARCH GOFLAGS
	for m in $wasm; do
		cd "$root/$m" || exit 2
		module "$m, for wasip1"
	done
	unset GOOS GOARCH GOFLAGS
	unseen
	finish "every module is formatted, vetted, tidy and as go fix would leave it, and no Go file is left out"
	;;
cross)
	logs=$(mktemp -d "${TMPDIR:-/tmp}/check-go.XXXXXX") || exit 2
	trap 'rm -rf "$logs"' EXIT
	trap 'exit 1' HUP INT TERM
	for t in $targets; do
		log=$logs/$(echo "$t" | tr / -)
		(target "$t" >"$log" 2>&1 && : >"$log.passed") &
	done
	wait
	for t in $targets; do
		log=$logs/$(echo "$t" | tr / -)
		cat "$log"
		if [ -f "$log.passed" ]; then echo "check-go: $t builds"; else note "building or vetting zest for $t"; fi
	done
	for m in $wasm; do
		(cd "$m" && GOOS=wasip1 GOARCH=wasm GOFLAGS=$wasm_flags go build -o /dev/null ./...) || note "building $m for wasip1"
	done
	finish "zest builds for every release platform, and every guest for wasip1"
	;;
vulnerabilities)
	for m in $host; do
		echo "govulncheck: $m"
		(cd "$m" && go run "golang.org/x/vuln/cmd/govulncheck@$govulncheck_version" ./...) || note "govulncheck in $m"
	done
	for m in $wasm; do
		echo "govulncheck: $m, for wasip1"
		(cd "$m" && go run -exec "env GOOS=wasip1 GOARCH=wasm GOFLAGS=$wasm_flags" "golang.org/x/vuln/cmd/govulncheck@$govulncheck_version" ./...) || note "govulncheck in $m, for wasip1"
	done
	finish "no module reaches a known vulnerability"
	;;
*)
	echo "usage: scripts/check-go.sh modules|cross|vulnerabilities" >&2
	exit 2
	;;
esac
