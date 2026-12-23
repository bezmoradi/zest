#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd -P)
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
if [ "$(cat "$home/topology" 2>/dev/null || true)" = container ]; then
	exec "$here/ci-down.sh"
fi
if [ -f "$home/anthropic-sim.pid" ]; then
	pid=$(cat "$home/anthropic-sim.pid")
	case $pid in
	'' | *[!0-9]*) ;;
	*) kill "$pid" 2>/dev/null || true ;;
	esac
fi
if [ -f "$home/github-sim.pid" ]; then
	pid=$(cat "$home/github-sim.pid")
	case $pid in
	'' | *[!0-9]*) ;;
	*) kill "$pid" 2>/dev/null || true ;;
	esac
fi
if [ -f "$home/otel-sim.pid" ]; then
	pid=$(cat "$home/otel-sim.pid")
	case $pid in
	'' | *[!0-9]*) ;;
	*) kill "$pid" 2>/dev/null || true ;;
	esac
fi
rm -f "${home:?}/github-sim.pid" "${home:?}/otel-sim.pid"
if [ -d "${home:?}/run" ] && [ ! -h "${home:?}/run" ]; then
	find "${home:?}/run" -type d ! -perm -700 -exec chmod u+rwx {} \;
fi
rm -rf "${home:?}/bin" "${home:?}/run" "${home:?}/anthropic-sim.pid" "${home:?}/binding.yaml" "${home:?}/topology"
echo "down: stopped the simulators and removed what up.sh made in $home"
