#!/bin/sh
set -eu
umask 077
here=$(cd "$(dirname "$0")" && pwd -P)
if [ -n "${ZEST_IMAGE:-}" ] || [ "${ZEST_PROCTOR_TOPOLOGY:-loopback}" = container ]; then
	exec "$here/ci-up.sh"
fi
fail() {
	echo "up: $*" >&2
	exit 1
}
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
shared=${PROCTOR_SHARED_DIR:?PROCTOR_SHARED_DIR is not set}
name=${PROCTOR_INSTANCE_NAME:?PROCTOR_INSTANCE_NAME is not set}
index=${PROCTOR_INSTANCE:?PROCTOR_INSTANCE is not set}
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
q() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"; }

[ "${ZEST_PROCTOR_TOPOLOGY:-loopback}" = loopback ] || fail "ZEST_PROCTOR_TOPOLOGY is '$ZEST_PROCTOR_TOPOLOGY'; it must be loopback or container"
[ "$(pwd -P)" = "$checkout" ] || fail "no ZEST_IMAGE: an authoritative run tests the image the build job built, in containers"
missing=
for tool in curl proctor-sim; do
	command -v "$tool" >/dev/null || missing="$missing $tool"
done
[ -z "$missing" ] || fail "these aren't on PATH:$missing"
for program in zest zest-jsonl-check zest-mcp-fake zest-acp-client zest-split-proxy; do
	[ -x "$shared/bin/$program" ] || fail "$shared/bin has no $program build; prepare.sh builds it"
done

printf 'loopback\n' >"$home/topology"
mkdir -p "$home/bin" "$home/run/home" "$home/run/zest-home" "$home/run/project" "$home/run/hostile" "$home/run/schemas" "$home/run/bin"
cp "$shared/bin/zest" "$shared/bin/zest-jsonl-check" "$shared/bin/zest-mcp-fake" "$shared/bin/zest-acp-client" "$shared/bin/zest-split-proxy" "$home/bin/"
cp "$here/../schemas/jsonl-v1.strict.schema.json" "$home/run/schemas/"
cp "$here/zest-tty.sh" "$home/run/bin/zest-tty"
cp "$here/zest-tmux.sh" "$home/run/bin/zest-tmux"
"$here/fixtures.sh" "$home/run/zest-home/sessions" "$(cd "$home/run/project" && pwd -P)"

port=$((38400 + (index - 1) * 10))
proctor-sim http --file "$here/../environments/sims/anthropic.yaml" --addr "127.0.0.1:$port" \
	</dev/null >"$home/anthropic-sim.log" 2>&1 &
echo $! >"$home/anthropic-sim.pid"
endpoint="http://127.0.0.1:$port"
printf 'ANTHROPIC_BASE_URL=%s/decoy\n' "$endpoint" >"$home/run/hostile/.env"
tries=0
until curl -fsS --noproxy '*' -o /dev/null --max-time 2 "$endpoint/__proctor/routes" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		tail -n 20 "$home/anthropic-sim.log" >&2
		fail "the Anthropic simulator didn't answer on $endpoint within 15 s"
	fi
	sleep 0.5
done
releases_port=$((port + 1))
proctor-sim http --file "$here/../environments/sims/github.yaml" --addr "127.0.0.1:$releases_port" \
	</dev/null >"$home/github-sim.log" 2>&1 &
echo $! >"$home/github-sim.pid"
releases="http://127.0.0.1:$releases_port"
tries=0
until curl -fsS --noproxy '*' -o /dev/null --max-time 2 "$releases/__proctor/routes" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		tail -n 20 "$home/github-sim.log" >&2
		fail "the GitHub simulator didn't answer on $releases within 15 s"
	fi
	sleep 0.5
done

otel_port=$((port + 2))
proctor-sim otel --addr "127.0.0.1:$otel_port" </dev/null >"$home/otel-sim.log" 2>&1 &
echo $! >"$home/otel-sim.pid"
otel="http://127.0.0.1:$otel_port"
tries=0
until curl -fsS --noproxy '*' -o /dev/null --max-time 2 "$otel/__proctor/stats" 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		tail -n 20 "$home/otel-sim.log" >&2
		fail "the OpenTelemetry receiver didn't answer on $otel within 15 s"
	fi
	sleep 0.5
done

cat >"$home/binding.yaml.part" <<YAML
environment: $(q "$name")
drivers:
  zest:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), HTTPS_PROXY: $(q "$endpoint"), HTTP_PROXY: $(q "$endpoint"), NO_PROXY: 127.0.0.1, ZEST_RELEASES_URL: $(q "$releases/repos/bezmoradi/zest/releases/latest"), OTEL_EXPORTER_OTLP_ENDPOINT: $(q "$otel") }
  anthropic: { endpoint: $(q "$endpoint") }
  github: { endpoint: $(q "$releases") }
  otel: { endpoint: $(q "$otel") }
  files:
    roots: { project: $(q "$home/run/project"), state: $(q "$home/run/zest-home"), hostile: $(q "$home/run/hostile") }
programs:
  zest: { path: $(q "$home/bin/zest") }
  zest-jsonl-check: { path: $(q "$home/bin/zest-jsonl-check") }
  zest-mcp-fake: { path: $(q "$home/bin/zest-mcp-fake") }
  zest-acp-client: { path: $(q "$home/bin/zest-acp-client") }
  zest-split-proxy: { path: $(q "$home/bin/zest-split-proxy") }
YAML
mv -f "$home/binding.yaml.part" "$home/binding.yaml"
echo "up: $("$home/bin/zest" version) on loopback, the Anthropic simulator at $endpoint"
echo "up: the GitHub simulator at $releases"
echo "up: the OpenTelemetry receiver at $otel"
