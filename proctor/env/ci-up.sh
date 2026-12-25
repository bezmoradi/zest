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
programs=$("$here/programs.sh" names)
mkdir -p "$root/ca" "$root/github-ca" "$root/bin" "$run/home" "$run/zest-home" "$run/project" "$run/hostile" "$run/schemas" "$run/docs" "$run/bin"
cp "$here/../schemas/jsonl-v1.strict.schema.json" "$run/schemas/"
cp "$checkout/docs/guides/install.md" "$run/docs/"
cp "$here/zest-tty.sh" "$run/bin/zest-tty"
cp "$here/zest-tmux.sh" "$run/bin/zest-tmux"
for program in $programs; do
	ln -sf "/usr/local/bin/$program" "$root/bin/$program"
done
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

start_sim() {
	label=$1 service=$2 scheme=$3 port=$4 probe=$5 ca=${6:-}
	compose up --detach --wait --wait-timeout 60 "$service"
	published=$(compose port "$service" "$port" | sed -n 's/.*:\([0-9][0-9]*\)$/\1/p')
	[ -n "$published" ] || fail "can't read the port Docker published for $label"
	address="$scheme://127.0.0.1:$published"
	tries=0
	until { [ -z "$ca" ] || [ -s "$ca" ]; } && curl -fsS --noproxy '*' -o /dev/null --max-time 2 ${ca:+--cacert "$ca"} "$address$probe" 2>/dev/null; do
		tries=$((tries + 1))
		if [ "$tries" -ge 30 ]; then
			compose logs --no-color "$service" >&2 || true
			fail "$label didn't answer on $address within 15 s"
		fi
		sleep 0.5
	done
}
start_sim "the Anthropic simulator" anthropic-sim https 8443 /__proctor/routes "$root/ca/ca.pem"
endpoint=$address
start_sim "the GitHub simulator" github-sim https 8443 /__proctor/routes "$root/github-ca/ca.pem"
releases=$address
if [ -z "${ZEST_DOCKER_SOCKET:-}" ]; then
	start_sim "the OpenTelemetry receiver" otel-sim http 4318 /__proctor/stats
	otel=$address
fi

compose up --detach --wait --wait-timeout 60 zest
cid=$(compose ps -q zest)
[ -n "$cid" ] || fail "the zest container didn't start"
running=$(docker inspect --format '{{.Image}}' "$cid") || fail "can't read the image the zest container runs"
[ "$running" = "$built" ] || fail "the zest container runs $running, not $built"
version=$(docker exec "$cid" zest version) || fail "zest doesn't run in its container"
for program in bash $programs; do
	docker exec "$cid" sh -c 'command -v "$1"' sh "$program" >/dev/null || fail "the test image has no $program"
done
if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
	docker exec "$cid" docker version --format '{{.Server.Version}}' >/dev/null || fail "the zest container can't reach Docker through its socket"
fi

api='ANTHROPIC_BASE_URL: "https://anthropic-sim:8443", OPENAI_BASE_URL: "https://anthropic-sim:8443/v1", GOOGLE_GEMINI_BASE_URL: "https://anthropic-sim:8443"'
api_and_releases="$api, ZEST_RELEASES_URL: \"https://github-sim:8443/repos/bezmoradi/zest/releases/latest\""
driver() {
	printf '  %s:\n    container: { name: %s, socket: %s }\n    values: { %s }\n' "$1" "$(q "$cid")" "$(q "$socket")" "$2"
}
if [ -n "${ZEST_DOCKER_SOCKET:-}" ]; then
	drivers=$(driver zest "$api")
else
	drivers=$(
		driver zest "$api_and_releases, HTTPS_PROXY: \"https://anthropic-sim:8443\", HTTP_PROXY: \"https://anthropic-sim:8443\", NO_PROXY: \"anthropic-sim,github-sim\""
		driver telemetry "$api_and_releases, OTEL_EXPORTER_OTLP_ENDPOINT: \"http://otel-sim:4318\""
		driver releases "$api_and_releases"
		for api_driver in gemini services logins; do
			driver "$api_driver" "$api"
		done
		printf '  otel: { endpoint: %s }\n' "$(q "$otel")"
	)
fi
cat >"$home/binding.yaml.part" <<YAML
environment: $(q "$name")
drivers:
$drivers
  anthropic: { endpoint: $(q "$endpoint"), ca_bundle: $(q "$root/ca/ca.pem") }
  github: { endpoint: $(q "$releases"), ca_bundle: $(q "$root/github-ca/ca.pem") }
  files:
    roots: { project: $(q "$run/project"), state: $(q "$run/zest-home"), hostile: $(q "$run/hostile") }
image: { built_digest: $(q "$built"), running_digest: $(q "$running") }
YAML
mv -f "$home/binding.yaml.part" "$home/binding.yaml"
echo "ci-up: $version in container $cid of $built, the Anthropic simulator at $endpoint"
