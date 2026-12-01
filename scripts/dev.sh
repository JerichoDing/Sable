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
export SABLE_BUILD_ENV=dev
export SABLE_ENV=dev
cd "$ROOT_DIR"
if [[ "$OSTYPE" == darwin* ]]; then
  # security -v 仍可能列出已撤销的证书。MyGo 0.10.0 会忽略名称后的错误标记。
  # 只在列表包含异常开发身份时接管选择，其余情况沿用 MyGo 的签名策略。
  dev_sign=$(security find-identity -v -p codesigning | awk '
    /"(Apple Development|Mac Developer): / {
      if ($0 !~ /"[[:space:]]*$/) invalid = 1
      else if (!identity) identity = $2
    }
    END { if (invalid) print (identity ? identity : "-") }
  ')
  if [[ -n "$dev_sign" ]]; then
    # Go flag 使用最后一个值，调用者显式传入的 -sign 仍然优先。
    set -- -sign "$dev_sign" "$@"
  fi
fi
exec go tool mygo dev "$@"
