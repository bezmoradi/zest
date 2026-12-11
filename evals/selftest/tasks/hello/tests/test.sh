#!/bin/sh
if [ "$(cat /app/hello.txt 2>/dev/null)" = "hello from zest" ]; then
	echo 1 >/logs/verifier/reward.txt
else
	echo 0 >/logs/verifier/reward.txt
fi
