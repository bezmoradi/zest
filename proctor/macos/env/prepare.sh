#!/bin/sh
set -eu
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
ZEST_SMALL_SUITE=macos
ZEST_SUITE_DIR=$checkout/proctor/macos
export ZEST_SMALL_SUITE ZEST_SUITE_DIR
exec "$checkout/proctor/main/env/prepare.sh"
