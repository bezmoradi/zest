#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd -P)
home=${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}
name=${PROCTOR_INSTANCE_NAME:?PROCTOR_INSTANCE_NAME is not set}
SIMS_DIR=/unused SIM_USER=0:0 ZEST_IMAGE=unused ZEST_USER=0:0 ZEST_RUN_DIR=/unused ZEST_SIM_ROUTES=/unused ANTHROPIC_SIM_PUBLISH=8443 GITHUB_SIM_PUBLISH=8443 \
	docker compose --project-name "$name" --file "$here/../environments/compose.yaml" \
	down --volumes --remove-orphans --timeout 5
unlock() {
	if [ -d "$1" ] && [ ! -h "$1" ]; then
		find "$1" -type d ! -perm -700 -exec chmod u+rwx {} \;
	fi
}
if [ -f "$home/vm-root" ]; then
	root=$(cat "$home/vm-root")
	case $root in "${ZEST_VM_SHARE:?}"/?*)
		unlock "$root"
		rm -rf "$root"
		;;
	esac
fi
unlock "${home:?}/run"
rm -rf "${home:?}/vm-root" "${home:?}/run" "${home:?}/ca" "${home:?}/github-ca" "${home:?}/bin" "${home:?}/binding.yaml" "${home:?}/topology"
echo "ci-down: removed the containers of $name and what ci-up.sh made in $home"
