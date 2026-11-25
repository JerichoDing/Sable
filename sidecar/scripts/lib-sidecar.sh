#!/bin/bash
# 混合模式辅助：bash 起 sidecar（绕开 bun spawn 环境问题），端口写 stdout。
set -e
cd "$(dirname "$0")/.."
./dist/pi-sidecar &
SPID=$!
trap "kill $SPID 2>/dev/null" EXIT
wait $SPID
