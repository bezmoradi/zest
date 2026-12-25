#!/bin/sh
set -eu
umask 077
here=$(cd "$(dirname "$0")" && pwd -P)
fail() {
	echo "up: $*" >&2
	exit 1
}
case ${ZEST_SLOW_GIT:-} in
'' | 1) ;;
*) fail "ZEST_SLOW_GIT is '$ZEST_SLOW_GIT'; it must be 1 or unset" ;;
esac
if [ -z "${ZEST_SUITE_DIR:-}" ]; then
	instance_path=$(cd "${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}" && pwd -P)
	macos_shape=/xxxxxxx/xxx/xxxxxxx/xx/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx/x/xxxxxxxxxxxxxxxxx/xxxx/xx/xxxxx
	shape=$(printf '%s' "$instance_path" | sed 's/[^/]/x/g')
	[ "$shape" = "$macos_shape" ] || fail "$instance_path doesn't have its slashes where a Mac's path has them, so long lines on the screen would wrap elsewhere; on a Mac, leave TMPDIR as the system sets it; on Linux, create /private/var/folders/zz/a-folder-named-just-like-macos/T with sudo, owned by you and with mode 700, and set TMPDIR to it"
fi
if [ -n "${ZEST_IMAGE:-}" ] || [ "${ZEST_PROCTOR_TOPOLOGY:-loopback}" = container ]; then
	[ -z "${ZEST_SLOW_GIT:-}" ] || fail "ZEST_SLOW_GIT works on loopback only"
	exec "$here/ci-up.sh"
fi
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
shared=${PROCTOR_SHARED_DIR:?PROCTOR_SHARED_DIR is not set}
name=${PROCTOR_INSTANCE_NAME:?PROCTOR_INSTANCE_NAME is not set}
index=${PROCTOR_INSTANCE:?PROCTOR_INSTANCE is not set}
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
suite=${ZEST_SUITE_DIR:-$here/..}
case ${ZEST_MACOS_SUITE:-} in
1) first_port=38480 ;;
'') first_port=38400 ;;
*) fail "ZEST_MACOS_SUITE is '$ZEST_MACOS_SUITE'; it must be 1 or unset" ;;
esac
q() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"; }

[ "${ZEST_PROCTOR_TOPOLOGY:-loopback}" = loopback ] || fail "ZEST_PROCTOR_TOPOLOGY is '$ZEST_PROCTOR_TOPOLOGY'; it must be loopback or container"
[ "$(pwd -P)" = "$checkout" ] || fail "no ZEST_IMAGE: an authoritative run tests the image the build job built, in containers"
missing=
for tool in curl proctor-sim; do
	command -v "$tool" >/dev/null || missing="$missing $tool"
done
[ -z "$missing" ] || fail "these aren't on PATH:$missing"
[ -f "$shared/wasm/filter.wasm" ] || fail "$shared/wasm has no WebAssembly test modules; prepare.sh builds them"
for program in zest zest-jsonl-check zest-mcp-fake zest-acp-client zest-split-proxy zest-tls-echo zest-login-fake; do
	[ -x "$shared/bin/$program" ] || fail "$shared/bin has no $program build; prepare.sh builds it"
done

printf 'loopback\n' >"$home/topology"
mkdir -p "$home/bin" "$home/run/home" "$home/run/zest-home" "$home/run/project" "$home/run/hostile" "$home/run/schemas" "$home/run/docs" "$home/run/bin"
cp "$shared/bin/zest" "$shared/bin/zest-jsonl-check" "$shared/bin/zest-mcp-fake" "$shared/bin/zest-acp-client" "$shared/bin/zest-split-proxy" "$shared/bin/zest-tls-echo" "$shared/bin/zest-login-fake" "$home/bin/"
if [ -n "${ZEST_SLOW_GIT:-}" ]; then
	real_git=$(command -v git) || fail "git isn't on PATH"
	printf '%s\n' '#!/bin/sh' 'for word in "$@"; do' '	[ "$word" != add ] || sleep 1.5' 'done' "exec \"$real_git\" \"\$@\"" >"$home/bin/git"
	chmod 755 "$home/bin/git"
fi
cp "$here/../schemas/jsonl-v1.strict.schema.json" "$home/run/schemas/"
cp "$checkout/docs/guides/install.md" "$home/run/docs/"
cp "$here/zest-tty.sh" "$home/run/bin/zest-tty"
cp "$here/zest-tmux.sh" "$home/run/bin/zest-tmux"
rm -rf "$home/run/wasm"
cp -R "$shared/wasm" "$home/run/wasm"
"$here/fixtures.sh" "$home/run/zest-home/sessions" "$(cd "$home/run/project" && pwd -P)"

answers() {
	curl -fsS --noproxy '*' -o /dev/null --max-time 2 "$1" 2>/dev/null
}
start_sim() {
	label=$1 log=$2 probe=$3
	shift 3
	! answers "$probe" || fail "something already answers on $probe, perhaps $label left by an earlier run; stop it first"
	proctor-sim "$@" </dev/null >"$home/$log.log" 2>&1 &
	pid=$!
	echo "$pid" >"$home/$log.pid"
	tries=0
	until answers "$probe"; do
		tries=$((tries + 1))
		if ! kill -0 "$pid" 2>/dev/null; then
			tail -n 20 "$home/$log.log" >&2
			fail "$label exited before it answered on $probe"
		fi
		if [ "$tries" -ge 30 ]; then
			tail -n 20 "$home/$log.log" >&2
			fail "$label didn't answer on $probe within 15 s"
		fi
		sleep 0.5
	done
	kill -0 "$pid" 2>/dev/null || fail "$label exited, yet something else answers on $probe"
}

port=$((first_port + (index - 1) * 10))
endpoint="http://127.0.0.1:$port"
start_sim "the Anthropic simulator" anthropic-sim "$endpoint/__proctor/routes" http --file "$suite/environments/sims/anthropic.yaml" --addr "127.0.0.1:$port"
printf 'ANTHROPIC_BASE_URL=%s/decoy\n' "$endpoint" >"$home/run/hostile/.env"
releases_port=$((port + 1))
releases="http://127.0.0.1:$releases_port"
start_sim "the GitHub simulator" github-sim "$releases/__proctor/routes" http --file "$here/../environments/sims/github.yaml" --addr "127.0.0.1:$releases_port"
otel_port=$((port + 2))
otel="http://127.0.0.1:$otel_port"
start_sim "the OpenTelemetry receiver" otel-sim "$otel/__proctor/stats" otel --addr "127.0.0.1:$otel_port"

values="ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint"), ZEST_RELEASES_URL: $(q "$releases/repos/bezmoradi/zest/releases/latest")"
main_suite_bindings=
if [ -z "${ZEST_MACOS_SUITE:-}" ]; then
	values="$values, HTTPS_PROXY: $(q "$endpoint"), HTTP_PROXY: $(q "$endpoint"), NO_PROXY: 127.0.0.1"
	main_suite_bindings="  telemetry:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint"), ZEST_RELEASES_URL: $(q "$releases/repos/bezmoradi/zest/releases/latest"), OTEL_EXPORTER_OTLP_ENDPOINT: $(q "$otel") }
  gemini:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint") }
  services:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint") }
  logins:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint") }
  releases:
    values: { ANTHROPIC_BASE_URL: $(q "$endpoint"), OPENAI_BASE_URL: $(q "$endpoint/v1"), GOOGLE_GEMINI_BASE_URL: $(q "$endpoint"), ZEST_RELEASES_URL: $(q "$releases/repos/bezmoradi/zest/releases/latest") }
  github: { endpoint: $(q "$releases") }
  otel: { endpoint: $(q "$otel") }"
fi
cat >"$home/binding.yaml.part" <<YAML
environment: $(q "$name")
drivers:
  zest:
    values: { $values }
  anthropic: { endpoint: $(q "$endpoint") }
$main_suite_bindings
  files:
    roots: { project: $(q "$home/run/project"), state: $(q "$home/run/zest-home"), hostile: $(q "$home/run/hostile") }
programs:
  zest: { path: $(q "$home/bin/zest") }
  zest-jsonl-check: { path: $(q "$home/bin/zest-jsonl-check") }
  zest-mcp-fake: { path: $(q "$home/bin/zest-mcp-fake") }
  zest-acp-client: { path: $(q "$home/bin/zest-acp-client") }
  zest-split-proxy: { path: $(q "$home/bin/zest-split-proxy") }
  zest-tls-echo: { path: $(q "$home/bin/zest-tls-echo") }
  zest-login-fake: { path: $(q "$home/bin/zest-login-fake") }
YAML
mv -f "$home/binding.yaml.part" "$home/binding.yaml"
echo "up: $("$home/bin/zest" version) on loopback, the Anthropic simulator at $endpoint"
echo "up: the GitHub simulator at $releases"
echo "up: the OpenTelemetry receiver at $otel"
