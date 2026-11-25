#!/usr/bin/env bash

# Sable 开发启动入口：准备 sidecar 后启动 Go/MyGo 热重载（数据目录 ~/.sable-dev）。
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

if ! command -v go >/dev/null 2>&1; then
  echo "错误：未找到 go，请先安装 Go 1.27+。" >&2
  exit 1
fi

if ! command -v bun >/dev/null 2>&1; then
  echo "错误：未找到 bun，请先安装 Bun。" >&2
  exit 1
fi

echo "准备 sidecar 依赖..."
(
  cd "$ROOT_DIR/sidecar"
  bun install --frozen-lockfile
  bun run build
)

echo "启动 Sable 开发环境（Ctrl-C 退出）..."
cd "$ROOT_DIR"
exec go tool mygo dev "$@"
