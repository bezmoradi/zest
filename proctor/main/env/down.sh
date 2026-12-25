#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd -P)
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
if [ "$(cat "$home/topology" 2>/dev/null || true)" = container ]; then
	exec "$here/ci-down.sh"
fi
for sim in anthropic-sim github-sim otel-sim; do
	if [ -f "$home/$sim.pid" ]; then
		pid=$(cat "$home/$sim.pid")
		case $pid in
		'' | *[!0-9]*) ;;
		*) kill "$pid" 2>/dev/null || true ;;
		esac
	fi
	rm -f "${home:?}/$sim.pid" "${home:?}/$sim.log"
done
if [ -d "${home:?}/run" ] && [ ! -h "${home:?}/run" ]; then
	find "${home:?}/run" -type d ! -perm -700 -exec chmod u+rwx {} \;
fi
rm -rf "${home:?}/bin" "${home:?}/run" "${home:?}/binding.yaml" "${home:?}/topology"
echo "down: stopped the simulators and removed what up.sh made in $home"
