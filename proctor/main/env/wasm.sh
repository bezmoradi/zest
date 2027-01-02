#!/bin/sh
set -eu
umask 077
export GOWORK=off
out=${1:?usage: wasm.sh FOLDER}
here=$(cd "$(dirname "$0")" && pwd -P)
guests="$here/../tools/wasmguests"
cache=$(dirname "$(go env GOCACHE)")/zest-test-modules
fail() {
	echo "wasm: $*" >&2
	exit 1
}
command -v sha256sum >/dev/null || fail "sha256sum isn't on PATH"
sources() {
	(cd "$guests/describer" && go version && GOOS=wasip1 GOARCH=wasm go env -changed) && (cd "$here/.." && find env/wasm.sh tools/wasmguests tools/wasmgen tools/ownitems ../../internal/adapters/frontends/parts ../../internal/core/screen/domain -type f -exec sha256sum {} +)
}
sums() {
	(cd "$1" && sha256sum ./*.wasm)
}
intact() {
	[ -s "$1/SHA256SUMS" ] && [ "$(sums "$1" 2>/dev/null)" = "$(cat "$1/SHA256SUMS")" ]
}
hand_over() {
	mkdir -p "$out"
	"$here/clone.sh" "$1"/*.wasm "$out/"
	echo "wasm: $2 the test modules in $1 and put them into $out"
	exit 0
}
mkdir -p "$cache"
find "$cache" -mindepth 1 -maxdepth 1 -mtime +2 -exec rm -rf {} +
made_from=$(sources) || fail "can't read what the test modules are made from"
key=$(printf '%s\n' "$made_from" | LC_ALL=C sort | sha256sum | cut -c 1-32)
for kept in "$cache/$key".*; do
	if intact "$kept"; then
		touch "$kept"
		hand_over "$kept" found
	fi
	rm -rf "$kept"
done
built=$(mktemp -d "$cache/building.XXXXXX")
trap 'rm -rf "$built"' EXIT
trap 'exit 1' HUP INT TERM
at_once=4
building=
finish() {
	for pid in $building; do
		wait "$pid"
	done
	building=
}
compile() {
	name=$1
	shift
	CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -C "$guests/describer" -trimpath -buildvcs=false "$@" -o "$built/$name.wasm" .
}
guest() {
	compile "$@" &
	building="$building $!"
	[ "$(echo $building | wc -w)" -lt "$at_once" ] || finish
}
guest filter
guest mem16 -tags bigdata -ldflags "-X main.variant=mem16"
guest panel -tags zesthttp,zestuser,zestmodel -ldflags "-X main.variant=panel -X main.doors=files.read:{project},http:127.0.0.1,clock,user,model"
guest panel-hangs -ldflags "-X main.variant=panel-hangs -X main.doors=clock"
guest c-shared -buildmode=c-shared
guest exec-undeclared -tags zestexec
for variant in spin-slow unknown-kind min99 built-missing built-below-min no-kind mem4096 timeout601 bad-tool-name tools33 tools32 tool-text8193 tool-schema65537 input65535 envelope-noise loop exit1 exit1-command alloc400 alloc600 probe big keep-failures keep tag-a tag-b guard spin oom bad error exit3 say-exit3 too-long json-tools echo-input every-source hostile key-probe rm-hint check-warn check-block check-echo chatty tagged-tool search-schema; do
	guest "$variant" -ldflags "-X main.variant=$variant"
done
guest doors-probe -ldflags "-X main.variant=doors-probe -X main.doors=env:GITHUB_TOKEN,clock,random"
guest no-doors-probe -ldflags "-X main.variant=doors-probe"
guest sleep5 -ldflags "-X main.variant=sleep5 -X main.doors=clock"
guest sleep5-fake -ldflags "-X main.variant=sleep5"
guest sleep-day-fake -ldflags "-X main.variant=sleep-day"
guest door-tcp -ldflags "-X main.doors=tcp"
guest exec -tags zestexec -ldflags "-X main.doors=exec"
guest exec-state -tags zestexec -ldflags "-X main.doors=exec,state"
guest exec-state-v2 -tags zestexec -ldflags "-X main.doors=exec,state -X main.variant=v2"
guest net-words -ldflags "-X main.doors=net.connect:*,net.listen:127.0.0.1,net.listen:*,http:netfake.test"
guest words -ldflags "-X main.doors=files.read:{project},files.write:/srv/data,http:api.github.com,http:192.0.2.7,net.connect:db.internal.example,net.listen:[::1],net.listen:192.0.2.10,exec,env:GITHUB_TOKEN,state,model,user,clock,random"
guest door-spaces -ldflags "-X 'main.doors=files.read:/srv/my  notes'"
guest grants-same -ldflags "-X main.doors=files.read:{project},files.write:{project}"
guest grants-nested -ldflags "-X main.doors=files.write:/tmp/zest-wx,files.read:/tmp/zest-wx/y"
guest grants-home -ldflags "-X main.doors=files.write:~,files.read:{project}"
guest grants-project -ldflags "-X main.doors=files.read:{project}"
guest door-exec -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec"
guest door-exec-env -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec,env:GITHUB_TOKEN"
guest door-files-read -ldflags "-X main.variant=door-runner -X main.doors=files.read:{project}"
guest door-files-write -ldflags "-X main.variant=door-runner -X main.doors=files.write:{project}"
guest door-files-root -ldflags "-X main.variant=door-runner -X main.doors=files.read:/"
guest door-isolate -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec,files.write:{project},files.write:~/notes"
guest door-esc -ldflags "-X main.variant=door-runner -X main.doors=files.read:/tmp/zest-wx-esc$(printf '\033')]0;pwned$(printf '\007')"
guest door-files-spelled -ldflags "-X main.variant=door-runner -X main.doors=files.write:~/Ze$(printf '\314\201')st/sessions"
guest door-files-work -ldflags "-X main.variant=door-runner -X main.doors=files.write:~/we$(printf '\314\201')rk"
guest door-files-home -ldflags "-X main.variant=door-runner -X main.doors=files.write:~/wx-repos"
guest door-tool-files -ldflags "-X main.variant=door-tool -X main.doors=files.write:{project}"
guest door-tool-notes -ldflags "-X main.variant=door-tool -X main.doors=files.read:~/notes"
guest door-tool-model -tags zestmodel -ldflags "-X main.variant=door-tool -X main.doors=model"
guest door-tool-user -tags zestuser -ldflags "-X main.variant=door-tool -X main.doors=user -X main.seconds=2"
guest door-tool-state -ldflags "-X main.variant=door-tool -X main.doors=state"
guest door-tool-net -tags zestnet -ldflags "-X main.variant=door-tool -X main.doors=net.connect:127.0.0.1,net.listen:127.0.0.1"
guest door-tool-exec -tags zestexec -ldflags "-X main.variant=door-tool -X main.doors=exec"
guest door-tool-exec-1s -tags zestexec -ldflags "-X main.variant=door-tool -X main.doors=exec -X main.seconds=1"
guest door-tool-exec-5s -tags zestexec -ldflags "-X main.variant=door-tool -X main.doors=exec -X main.seconds=5"
guest door-tool-misuse -tags zestexec,zesthttp -ldflags "-X main.variant=door-tool -X main.doors=exec,http:127.0.0.1"
guest door-tool-senders -tags zestexec,zestnet -ldflags "-X main.variant=door-tool -X main.doors=exec,net.listen:127.0.0.1"
guest door-tool-all -tags zestexec,zestnet,zestmodel,zestuser -ldflags "-X main.variant=door-tool -X main.doors=exec,files.write:{project},net.connect:127.0.0.1,net.listen:127.0.0.1,model,user"
guest door-http-env -tags zesthttp -ldflags "-X main.variant=door-runner -X main.doors=http:127.0.0.1,env:GITHUB_TOKEN"
guest door-net -tags zestnet -ldflags "-X main.variant=door-runner -X main.doors=net.connect:127.0.0.1,net.listen:127.0.0.1"
guest door-net-ipv6 -tags zestnet -ldflags "-X main.variant=door-runner -X main.doors=net.connect:[::1],net.listen:[::1]"
guest door-net-read -tags zestnet -ldflags "-X main.variant=door-runner -X main.doors=net.connect:127.0.0.1,files.read:{project}"
guest door-http -tags zesthttp -ldflags "-X main.variant=door-runner -X main.doors=http:127.0.0.1,http:anthropic-sim,http:api.example.test"
guest door-http-sites -tags zesthttp -ldflags "-X main.variant=door-runner -X main.doors=http:127.0.0.1,http:site.test,http:*.granted.test"
guest door-mapped -ldflags "-X main.doors=net.listen:[::ffff:127.0.0.1]"
guest door-wild-address -ldflags "-X main.doors=http:*.169.254"
guest door-refusals -tags zestmodel,zestnet,zestuser -ldflags "-X main.variant=door-runner -X main.doors=model,user,net.connect:127.0.0.1,net.listen:127.0.0.1"
guest door-http-other -tags zesthttp -ldflags "-X main.variant=door-runner -X main.doors=http:other.test"
guest door-tool-closed -tags zestexec,zesthttp,zestnet -ldflags "-X main.variant=door-tool -X main.doors=exec,files.write:{project},http:127.0.0.1,net.connect:127.0.0.1,net.listen:127.0.0.1"
finish
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -C "$here/../../.." -trimpath -buildvcs=false -o "$built/own.wasm" ./proctor/main/tools/ownitems
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -C "$guests/drawer" -trimpath -buildvcs=false -o "$built/draws.wasm" .
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -C "$guests/drawer" -trimpath -buildvcs=false -ldflags "-X 'main.kinds=\"command\":{\"commands\":[{\"name\":\"tickets\",\"about\":\"Your open tickets\"},{\"name\":\"board\",\"about\":\"The board\"}]},\"completion\":{\"sign\":\"#\"}'" -o "$built/brings.wasm" .
CGO_ENABLED=0 go run -C "$here/../tools/wasmgen" . "$built"
[ "$(sources)" = "$made_from" ] || fail "a source of the test modules changed while they were built; start again"
sums "$built" >"$built/SHA256SUMS"
kept=$cache/$key.${built##*.}
mv "$built" "$kept"
ls -dt "$cache"/*.?????? | sed '/\/building/d' | tail -n +6 | while IFS= read -r old; do
	rm -rf "$old"
done
hand_over "$kept" built
