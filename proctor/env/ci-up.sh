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
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)
q() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"; }
compose() { docker compose --project-name "$name" --file "$here/../environments/compose.yaml" "$@"; }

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
run="$home/run"
mkdir -p "$home/ca" "$home/github-ca" "$run/home" "$run/zest-home" "$run/project" "$run/hostile" "$run/schemas" "$run/bin"
cp "$here/../schemas/jsonl-v1.strict.schema.json" "$run/schemas/"
cp "$here/zest-tty.sh" "$run/bin/zest-tty"
"$here/fixtures.sh" "$run/zest-home/sessions" "$run/project"
printf 'ANTHROPIC_BASE_URL=https://anthropic-sim:8443/decoy\n' >"$run/hostile/.env"
SIMS_DIR=$(proctor sims download --platform "linux/$(docker version --format '{{.Server.Arch}}')") || fail "proctor sims download found no Linux simulator"
SIM_USER="$(id -u):$(id -g)"
ZEST_USER=$SIM_USER
ZEST_IMAGE=$image
ZEST_RUN_DIR=$run
PROCTOR_INSTANCE_DIR=$home
export SIMS_DIR SIM_USER ZEST_USER ZEST_IMAGE ZEST_RUN_DIR PROCTOR_INSTANCE_DIR

compose up --detach --wait --wait-timeout 60 anthropic-sim
port=$(compose port anthropic-sim 8443 | sed -n 's/.*:\([0-9][0-9]*\)$/\1/p')
[ -n "$port" ] || fail "can't read the port Docker published for the Anthropic simulator"
endpoint="https://127.0.0.1:$port"
tries=0
until [ -s "$home/ca/ca.pem" ] && curl -fsS --noproxy '*' -o /dev/null --max-time 2 --cacert "$home/ca/ca.pem" "$endpoint/__proctor/routes" 2>/dev/null; do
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
until [ -s "$home/github-ca/ca.pem" ] && curl -fsS --noproxy '*' -o /dev/null --max-time 2 --cacert "$home/github-ca/ca.pem" "$releases/__proctor/routes" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		compose logs --no-color github-sim >&2 || true
		fail "the GitHub simulator didn't answer on $releases within 15 s"
	fi
	sleep 0.5
done

compose up --detach --wait --wait-timeout 60 zest
cid=$(compose ps -q zest)
[ -n "$cid" ] || fail "the zest container didn't start"
running=$(docker inspect --format '{{.Image}}' "$cid") || fail "can't read the image the zest container runs"
[ "$running" = "$built" ] || fail "the zest container runs $running, not $built"
version=$(docker exec "$cid" zest version) || fail "zest doesn't run in its container"
docker exec "$cid" sh -c 'command -v bash && command -v zest-jsonl-check' >/dev/null || fail "the test image has no bash or no zest-jsonl-check"

cat >"$home/binding.yaml.part" <<YAML
environment: $(q "$name")
drivers:
  zest:
    container: { name: $(q "$cid"), socket: $(q "$socket") }
    values: { ANTHROPIC_BASE_URL: "https://anthropic-sim:8443", HTTPS_PROXY: "https://anthropic-sim:8443", NO_PROXY: "anthropic-sim,github-sim", ZEST_RELEASES_URL: "https://github-sim:8443/repos/bezmoradi/zest/releases/latest" }
  anthropic: { endpoint: $(q "$endpoint"), ca_bundle: $(q "$home/ca/ca.pem") }
  github: { endpoint: $(q "$releases"), ca_bundle: $(q "$home/github-ca/ca.pem") }
  files:
    roots: { project: $(q "$run/project"), state: $(q "$run/zest-home"), hostile: $(q "$run/hostile") }
image: { built_digest: $(q "$built"), running_digest: $(q "$running") }
YAML
mv -f "$home/binding.yaml.part" "$home/binding.yaml"
echo "ci-up: $version in container $cid of $built, the Anthropic simulator at $endpoint"
