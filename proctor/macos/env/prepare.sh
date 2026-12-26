#!/bin/sh
set -eu
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
ZEST_MACOS_SUITE=1
ZEST_SUITE_DIR=$checkout/proctor/macos
export ZEST_MACOS_SUITE ZEST_SUITE_DIR
exec "$checkout/proctor/main/env/prepare.sh"
