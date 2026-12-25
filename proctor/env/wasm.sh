#!/bin/sh
set -eu
umask 077
out=${1:?usage: wasm.sh FOLDER}
here=$(cd "$(dirname "$0")" && pwd -P)
guests="$here/../tools/wasmguests"
mkdir -p "$out"
guest() {
	name=$1
	shift
	CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -C "$guests/describer" -trimpath "$@" -o "$out/$name.wasm.part" .
	mv -f "$out/$name.wasm.part" "$out/$name.wasm"
}
guest filter
guest mem16 -tags bigdata -ldflags "-X main.variant=mem16"
guest c-shared -buildmode=c-shared
guest exec-undeclared -tags zestexec
for variant in spin-slow unknown-kind all-kinds min99 built-missing built-below-min no-kind mem4096 timeout601 bad-tool-name tools33 tools32 envelope-noise loop exit1 alloc400 alloc600 probe big keep-failures keep tag-a tag-b guard spin oom bad error exit3 say-exit3 too-long json-tools echo-input every-source hostile key-probe rm-hint check-warn check-block check-echo chatty tagged-tool search-schema; do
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
guest grants-state -ldflags "-X main.doors=state,files.read:{project}"
guest door-exec -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec"
guest door-exec-env -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec,env:GITHUB_TOKEN"
guest door-files-read -ldflags "-X main.variant=door-runner -X main.doors=files.read:{project}"
guest door-files-write -ldflags "-X main.variant=door-runner -X main.doors=files.write:{project}"
guest door-files-root -ldflags "-X main.variant=door-runner -X main.doors=files.read:/"
guest door-isolate -tags zestexec -ldflags "-X main.variant=door-runner -X main.doors=exec,files.write:{project},files.write:~/notes"
guest door-esc -ldflags "-X main.variant=door-runner -X main.doors=files.read:/tmp/zest-wx-esc$(printf '\033')]0;pwned$(printf '\007')"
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
CGO_ENABLED=0 go build -C "$here/../tools/wasmgen" -trimpath -o "$out/zest-wasmgen.part" .
"$out/zest-wasmgen.part" "$out"
rm -f "$out/zest-wasmgen.part"
echo "wasm: built the test modules into $out"
