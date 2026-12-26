#!/bin/sh
set -eu
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
ZEST_PROCTOR_TOPOLOGY=container
ZEST_DOCKER_SOCKET=1
ZEST_SUITE_DIR=$checkout/proctor/docker
export ZEST_PROCTOR_TOPOLOGY ZEST_DOCKER_SOCKET ZEST_SUITE_DIR
exec "$checkout/proctor/main/env/prepare.sh"
