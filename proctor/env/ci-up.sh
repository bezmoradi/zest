#!/bin/sh
set -eu
umask 077
fail() {
	echo "ci-up: $*" >&2
	exit 1
}
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
shared=${PROCTOR_SHARED_DIR:?PROCTOR_SHARED_DIR is not set}
name=${PROCTOR_INSTANCE_NAME:?PROCTOR_INSTANCE_NAME is not set}
index=${PROCTOR_INSTANCE:?PROCTOR_INSTANCE is not set}
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)
q() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"; }
suite=${ZEST_SUITE_DIR:-$here/..}
case ${ZEST_DOCKER_SOCKET:-} in
'' | 1) ;;
*) fail "ZEST_DOCKER_SOCKET is '$ZEST_DOCKER_SOCKET'; it must be 1 or unset" ;;
esac
compose() {
	if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
		docker compose --project-name "$name" --file "$here/../environments/compose.yaml" --file "$here/../environments/compose.docker.yaml" "$@"
	else
		docker compose --project-name "$name" --file "$here/../environments/compose.yaml" "$@"
	fi
}

missing=
for tool in curl docker proctor; do
	command -v "$tool" >/dev/null || missing="$missing $tool"
done
[ -z "$missing" ] || fail "these aren't on PATH:$missing"

if [ -n "${ZEST_IMAGE:-}" ]; then
	image=$ZEST_IMAGE
	if [ "$(pwd -P)" != "$checkout" ] && [ -z "${ZEST_BUILT_DIGEST:-}" ]; then
		fail "no ZEST_BUILT_DIGEST: the workflow passes the ID of the image the build job built with --environment-var"
	fi
else
	[ "$(pwd -P)" = "$checkout" ] || fail "no ZEST_IMAGE: the workflow passes the image the build job built with --environment-var"
	[ -f "$shared/image" ] || fail "$shared has no image name; prepare.sh builds the image"
	image=$(cat "$shared/image")
fi
built=$(docker image inspect --format '{{.Id}}' "$image") || fail "can't read the ID of $image"
if [ -n "${ZEST_BUILT_DIGEST:-}" ] && [ "$built" != "$ZEST_BUILT_DIGEST" ]; then
	fail "$image is $built, not $ZEST_BUILT_DIGEST, the image the build job built"
fi

host=${DOCKER_HOST:-}
[ -n "$host" ] || host=$(docker context inspect --format '{{.Endpoints.docker.Host}}') || fail "can't read the Docker context's endpoint"
case $host in
unix://*) socket=${host#unix://} ;;
*) fail "Docker is reached at '$host'; the cli driver needs Docker's Unix socket" ;;
esac
[ -S "$socket" ] || fail "$socket isn't a socket"

printf 'container\n' >"$home/topology"
root=$home
if [ -n "${ZEST_VM_SHARE:-}" ]; then
	case $ZEST_VM_SHARE in /*) ;; *) fail "ZEST_VM_SHARE is '$ZEST_VM_SHARE', not an absolute path" ;; esac
	case ${ZEST_VM_PORT_BASE:-} in '' | *[!0-9]*) fail "ZEST_VM_SHARE is set without a numeric ZEST_VM_PORT_BASE" ;; esac
	[ -d "$ZEST_VM_SHARE" ] || fail "$ZEST_VM_SHARE, the folder shared with Docker's VM, isn't there"
	root="$ZEST_VM_SHARE/$name"
	rm -rf "$root"
	mkdir -p "$root"
	printf '%s\n' "$root" >"$home/vm-root"
fi
run="$root/run"
mkdir -p "$root/ca" "$root/github-ca" "$root/bin" "$run/home" "$run/zest-home" "$run/project" "$run/hostile" "$run/schemas" "$run/docs" "$run/bin"
cp "$here/../schemas/jsonl-v1.strict.schema.json" "$run/schemas/"
cp "$checkout/docs/guides/install.md" "$run/docs/"
cp "$here/zest-tty.sh" "$run/bin/zest-tty"
cp "$here/zest-tmux.sh" "$run/bin/zest-tmux"
ln -sf /usr/local/bin/zest "$root/bin/zest"
ln -sf /usr/local/bin/zest-jsonl-check "$root/bin/zest-jsonl-check"
ln -sf /usr/local/bin/zest-mcp-fake "$root/bin/zest-mcp-fake"
ln -sf /usr/local/bin/zest-acp-client "$root/bin/zest-acp-client"
ln -sf /usr/local/bin/zest-split-proxy "$root/bin/zest-split-proxy"
ln -sf /usr/local/bin/zest-tls-echo "$root/bin/zest-tls-echo"
ln -sf /usr/local/bin/zest-login-fake "$root/bin/zest-login-fake"
if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
	ZEST_DOCKER_GID=$(docker run --rm --pull never --network none --entrypoint stat -v /var/run/docker.sock:/var/run/docker.sock:ro "$image" -c %g /var/run/docker.sock) || fail "can't read the group of the Docker socket the daemon serves"
	export ZEST_DOCKER_GID
fi
docker run --rm --pull never --network none --user "$(id -u):$(id -g)" --entrypoint cp -v "$run:/out" "$image" -R /usr/local/share/zest-wasm /out/wasm || fail "can't copy the WebAssembly test modules out of $image"
chmod -R u+w,go-w "$run/wasm"
"$here/fixtures.sh" "$run/zest-home/sessions" "$home/run/project"
printf 'ANTHROPIC_BASE_URL=https://anthropic-sim:8443/decoy\n' >"$run/hostile/.env"
SIMS_DIR=$(proctor sims download --platform "linux/$(docker version --format '{{.Server.Arch}}')") || fail "proctor sims download found no Linux simulator"
ZEST_SIM_ROUTES="$suite/environments/sims"
ANTHROPIC_SIM_PUBLISH=127.0.0.1::8443
GITHUB_SIM_PUBLISH=127.0.0.1::8443
if [ "$root" != "$home" ]; then
	mkdir -p "$root/sims" "$root/routes"
	cp "$SIMS_DIR/proctor-sim" "$root/sims/proctor-sim"
	cp -R "$suite/environments/sims/." "$root/routes/"
	SIMS_DIR="$home/sims"
	ZEST_SIM_ROUTES="$home/routes"
	port=$((ZEST_VM_PORT_BASE + 2 * (index - 1)))
	ANTHROPIC_SIM_PUBLISH="0.0.0.0:$port:8443"
	GITHUB_SIM_PUBLISH="0.0.0.0:$((port + 1)):8443"
	docker run --rm --pull never --network none --user 0:0 --entrypoint sh -v /:/vm "$image" -c 'if [ -e "/vm$1" ] && [ ! -L "/vm$1" ]; then echo "$1 is already a real folder where Docker runs" >&2; exit 1; fi; mkdir -p "/vm$(dirname "$1")" && ln -sfn "$2" "/vm$1"' link "$home" "$root" || fail "can't link $home to $root where Docker runs; ZEST_VM_SHARE is only for a Docker that doesn't see this machine's files"
fi
SIM_USER="$(id -u):$(id -g)"
ZEST_USER=$SIM_USER
ZEST_IMAGE=$image
ZEST_RUN_DIR=$home/run
PROCTOR_INSTANCE_DIR=$home
export SIMS_DIR SIM_USER ZEST_USER ZEST_IMAGE ZEST_RUN_DIR PROCTOR_INSTANCE_DIR ZEST_SIM_ROUTES ANTHROPIC_SIM_PUBLISH GITHUB_SIM_PUBLISH

compose up --detach --wait --wait-timeout 60 anthropic-sim
port=$(compose port anthropic-sim 8443 | sed -n 's/.*:\([0-9][0-9]*\)$/\1/p')
[ -n "$port" ] || fail "can't read the port Docker published for the Anthropic simulator"
endpoint="https://127.0.0.1:$port"
tries=0
until [ -s "$root/ca/ca.pem" ] && curl -fsS --noproxy '*' -o /dev/null --max-time 2 --cacert "$root/ca/ca.pem" "$endpoint/__proctor/routes" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		compose logs --no-color anthropic-sim >&2 || true
		fail "the Anthropic simulator didn't answer on $endpoint within 15 s"
	fi
	sleep 0.5
done

compose up --detach --wait --wait-timeout 60 github-sim
releases_port=$(compose port github-sim 8443 | sed -n 's/.*:\([0-9][0-9]*\)$/\1/p')
[ -n "$releases_port" ] || fail "can't read the port Docker published for the GitHub simulator"
releases="https://127.0.0.1:$releases_port"
tries=0
until [ -s "$root/github-ca/ca.pem" ] && curl -fsS --noproxy '*' -o /dev/null --max-time 2 --cacert "$root/github-ca/ca.pem" "$releases/__proctor/routes" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		compose logs --no-color github-sim >&2 || true
		fail "the GitHub simulator didn't answer on $releases within 15 s"
	fi
	sleep 0.5
done

otel_binding=
if [ -z "${ZEST_DOCKER_SOCKET:-}" ]; then
	compose up --detach --wait --wait-timeout 60 otel-sim
	otel_port=$(compose port otel-sim 4318 | sed -n 's/.*:\([0-9][0-9]*\)$/\1/p')
	[ -n "$otel_port" ] || fail "can't read the port Docker published for the OpenTelemetry receiver"
	otel="http://127.0.0.1:$otel_port"
	tries=0
	until curl -fsS --noproxy '*' -o /dev/null --max-time 2 "$otel/__proctor/stats" 2>/dev/null; do
		tries=$((tries + 1))
		if [ "$tries" -ge 30 ]; then
			compose logs --no-color otel-sim >&2 || true
			fail "the OpenTelemetry receiver didn't answer on $otel within 15 s"
		fi
		sleep 0.5
	done
	otel_binding="  otel: { endpoint: $(q "$otel") }"
fi

compose up --detach --wait --wait-timeout 60 zest
cid=$(compose ps -q zest)
[ -n "$cid" ] || fail "the zest container didn't start"
running=$(docker inspect --format '{{.Image}}' "$cid") || fail "can't read the image the zest container runs"
[ "$running" = "$built" ] || fail "the zest container runs $running, not $built"
version=$(docker exec "$cid" zest version) || fail "zest doesn't run in its container"
docker exec "$cid" sh -c 'command -v bash && command -v zest-jsonl-check && command -v zest-mcp-fake && command -v zest-acp-client && command -v zest-split-proxy && command -v zest-tls-echo && command -v zest-login-fake' >/dev/null || fail "the test image has no bash, zest-jsonl-check, zest-mcp-fake, zest-acp-client, zest-split-proxy, zest-tls-echo or zest-login-fake"
if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
	docker exec "$cid" docker version --format '{{.Server.Version}}' >/dev/null || fail "the zest container can't reach Docker through its socket"
fi

values='{ ANTHROPIC_BASE_URL: "https://anthropic-sim:8443", OPENAI_BASE_URL: "https://anthropic-sim:8443/v1", GOOGLE_GEMINI_BASE_URL: "https://anthropic-sim:8443", HTTPS_PROXY: "https://anthropic-sim:8443", HTTP_PROXY: "https://anthropic-sim:8443", NO_PROXY: "anthropic-sim,github-sim", ZEST_RELEASES_URL: "https://github-sim:8443/repos/bezmoradi/zest/releases/latest" }'
telemetry_binding="  telemetry:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: \"https://anthropic-sim:8443\", OPENAI_BASE_URL: \"https://anthropic-sim:8443/v1\", GOOGLE_GEMINI_BASE_URL: \"https://anthropic-sim:8443\", ZEST_RELEASES_URL: \"https://github-sim:8443/repos/bezmoradi/zest/releases/latest\", OTEL_EXPORTER_OTLP_ENDPOINT: \"http://otel-sim:4318\" }"
releases_binding="  releases:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: \"https://anthropic-sim:8443\", OPENAI_BASE_URL: \"https://anthropic-sim:8443/v1\", GOOGLE_GEMINI_BASE_URL: \"https://anthropic-sim:8443\", ZEST_RELEASES_URL: \"https://github-sim:8443/repos/bezmoradi/zest/releases/latest\" }"
gemini_binding="  gemini:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: \"https://anthropic-sim:8443\", OPENAI_BASE_URL: \"https://anthropic-sim:8443/v1\", GOOGLE_GEMINI_BASE_URL: \"https://anthropic-sim:8443\" }"
services_binding="  services:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: \"https://anthropic-sim:8443\", OPENAI_BASE_URL: \"https://anthropic-sim:8443/v1\", GOOGLE_GEMINI_BASE_URL: \"https://anthropic-sim:8443\" }"
logins_binding="  logins:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: \"https://anthropic-sim:8443\", OPENAI_BASE_URL: \"https://anthropic-sim:8443/v1\", GOOGLE_GEMINI_BASE_URL: \"https://anthropic-sim:8443\" }"
if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
	values='{ ANTHROPIC_BASE_URL: "https://anthropic-sim:8443", OPENAI_BASE_URL: "https://anthropic-sim:8443/v1", GOOGLE_GEMINI_BASE_URL: "https://anthropic-sim:8443" }'
	telemetry_binding=
	releases_binding=
	gemini_binding=
	services_binding=
	logins_binding=
fi
cat >"$home/binding.yaml.part" <<YAML
environment: $(q "$name")
drivers:
  zest:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: $values
$telemetry_binding
$releases_binding
$gemini_binding
$services_binding
$logins_binding
  anthropic: { endpoint: $(q "$endpoint"), ca_bundle: $(q "$root/ca/ca.pem") }
  github: { endpoint: $(q "$releases"), ca_bundle: $(q "$root/github-ca/ca.pem") }
$otel_binding
  files:
    roots: { project: $(q "$run/project"), state: $(q "$run/zest-home"), hostile: $(q "$run/hostile") }
image: { built_digest: $(q "$built"), running_digest: $(q "$running") }
YAML
mv -f "$home/binding.yaml.part" "$home/binding.yaml"
echo "ci-up: $version in container $cid of $built, the Anthropic simulator at $endpoint"
