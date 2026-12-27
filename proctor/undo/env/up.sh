#!/bin/sh
set -eu
checkout=$(cd "${PROCTOR_CHECKOUT:?PROCTOR_CHECKOUT is not set}" && pwd -P)
ZEST_SMALL_SUITE=undo
ZEST_SUITE_DIR=$checkout/proctor/undo
export ZEST_SMALL_SUITE ZEST_SUITE_DIR
mkdir -p "${PROCTOR_INSTANCE_DIR:?PROCTOR_INSTANCE_DIR is not set}/run/bin"
cp "$checkout/proctor/undo/env/undo-pair.sh" "$PROCTOR_INSTANCE_DIR/run/bin/undo-pair"
exec "$checkout/proctor/main/env/up.sh"
