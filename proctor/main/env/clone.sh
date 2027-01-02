#!/bin/sh
set -eu
case $(uname -s) in
Darwin) exec cp -c "$@" ;;
*) exec cp "$@" ;;
esac
