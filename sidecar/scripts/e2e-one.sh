#!/bin/bash
# 巡检辅助：跑一个 self-spawn e2e 脚本，轮询日志直到出现 RESULT: 行（不等进程退出）。
# 用法：scripts/e2e-one.sh <script-name> [max_wait_seconds]
set -u
NAME="$1"
MAXW="${2:-300}"
cd "$(dirname "$0")/.."
LOG="/tmp/e2e-${NAME}.log"
rm -f "$LOG"
bun run "scripts/${NAME}.ts" > "$LOG" 2>&1 &
BPID=$!
DEADLINE=$(( $(date +%s) + MAXW ))
while [ "$(date +%s)" -lt "$DEADLINE" ]; do
  if grep -q 'RESULT:' "$LOG" 2>/dev/null; then
    sleep 1
    break
  fi
  if ! kill -0 "$BPID" 2>/dev/null; then
    break
  fi
  sleep 3
done
if grep -q 'RESULT:' "$LOG" 2>/dev/null; then
  grep 'RESULT:' "$LOG" | tail -1
  grep -q 'RESULT: PASS' "$LOG" && RC=0 || RC=1
else
  echo "${NAME}: NO-RESULT (timeout or crash, waited ${MAXW}s)"
  RC=2
fi
# 清理：脚本进程 + 可能残留的 sidecar（仅限本脚本启动的形态）
kill "$BPID" 2>/dev/null
sleep 0.3
tail -4 "$LOG" 2>/dev/null
exit $RC
