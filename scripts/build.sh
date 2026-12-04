#!/usr/bin/env bash

# Sable 一键构建入口：准备 sidecar 后构建桌面应用。
#
#   scripts/build.sh                 生产包：Sable / tech.bestfulfill.sable，数据 ~/.sable
#   scripts/build.sh --env test ...  测试包：Sable Test / tech.bestfulfill.sable.test，数据 ~/.sable-test
#
#   scripts/build.sh --env test -platform windows/amd64   Windows x64 测试安装包（需 makensis）
#
# 开发环境用 scripts/dev.sh（mygo dev 自动生成 "Sable Dev" / <identifier>.dev，数据 ~/.sable-dev）。
# 其余参数原样传给 `go tool mygo build`。
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

ENV_NAME="production"
ARGS=()
BUILD_TARGET=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    -platform|--platform) BUILD_TARGET="${2:?缺少构建平台}"; ARGS+=("$1" "$2"); shift 2 ;;
    -platform=*|--platform=*) BUILD_TARGET="${1#*=}"; ARGS+=("$1"); shift ;;
    --env) ENV_NAME="${2:-}"; shift 2 ;;
    --env=*) ENV_NAME="${1#--env=}"; shift ;;
    *) ARGS+=("$1"); shift ;;
  esac
done
case "$ENV_NAME" in
  production|prod) ENV_NAME="production" ;;
  test) ;;
  *) echo "错误：--env 只支持 production 或 test（开发环境请用 scripts/dev.sh）。" >&2; exit 1 ;;
esac

if ! command -v go >/dev/null 2>&1; then
  echo "错误：未找到 go，请先安装 Go 1.27+。" >&2
  exit 1
fi

if ! command -v bun >/dev/null 2>&1; then
  echo "错误：未找到 bun，请先安装 Bun。" >&2
  exit 1
fi

export SABLE_BUILD_TARGET="$BUILD_TARGET"
echo "准备 sidecar 依赖..."
(
  cd "$ROOT_DIR/sidecar"
  bun install --frozen-lockfile
  bun run build
)

cd "$ROOT_DIR"
export SABLE_BUILD_ENV="$ENV_NAME"
if [[ "$ENV_NAME" == "test" ]]; then
  # MyGo config supplies the test-only name, bundle identifier and URL scheme.
  export MYGO_LDFLAGS="${MYGO_LDFLAGS:-} -X sable/internal/appenv.buildEnv=test"
  echo "构建 Sable Test（数据目录 ~/.sable-test）..."
  go tool mygo build ${ARGS[@]+"${ARGS[@]}"}
else
  echo "构建 Sable（数据目录 ~/.sable）..."
  exec go tool mygo build ${ARGS[@]+"${ARGS[@]}"}
fi
