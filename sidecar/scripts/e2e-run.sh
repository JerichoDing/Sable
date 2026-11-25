#!/bin/bash
# e2e 运行器（混合模式）：bash 起 sidecar，PORT 传给 bun 脚本。
# 用法：scripts/e2e-run.sh <script.ts>
set -e
cd "$(dirname "$0")/.."
./dist/pi-sidecar > /tmp/e2e-sidecar.txt 2>/dev/null &
SPID=$!
trap 'kill $SPID 2>/dev/null' EXIT
sleep 1.5
PORT=$(python3 -c "import json;print(json.load(open('/tmp/e2e-sidecar.txt'))['port'])")
PI_SIDECAR_PORT=$PORT bun run "$1"
