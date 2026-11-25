#!/usr/bin/env bash

# Sable 一键构建入口：准备 sidecar 后构建桌面应用。
#
#   scripts/build.sh                 生产包：Sable / tech.bestfulfill.sable，数据 ~/.sable
#   scripts/build.sh --env test ...  测试包：Sable Test / tech.bestfulfill.sable.test，数据 ~/.sable-test
#
# 开发环境用 scripts/dev.sh（mygo dev 自动生成 "Sable Dev" / <identifier>.dev，数据 ~/.sable-dev）。
# 其余参数原样传给 `go tool mygo build`。
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

ENV_NAME="production"
ARGS=()
while [[ $# -gt 0 ]]; do
  case "$1" in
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

echo "准备 sidecar 依赖..."
(
  cd "$ROOT_DIR/sidecar"
  bun install --frozen-lockfile
  bun run build
)

cd "$ROOT_DIR"
if [[ "$ENV_NAME" == "test" ]]; then
  # 测试包：独立名称与 Bundle ID（可与生产版并存），并在二进制中固化测试环境。
  # 构建期间临时改写 mygo.json，退出（含失败/中断）时恢复。
  cp mygo.json mygo.json.build-backup
  trap 'mv -f "$ROOT_DIR/mygo.json.build-backup" "$ROOT_DIR/mygo.json"' EXIT
  python3 - <<'PY'
import json
with open("mygo.json") as f:
    cfg = json.load(f)
cfg["name"] = cfg["name"] + " Test"
cfg["identifier"] = cfg["identifier"] + ".test"
cfg["slug"] = cfg.get("slug", "sable") + "-test"
with open("mygo.json", "w") as f:
    json.dump(cfg, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY
  export MYGO_LDFLAGS="${MYGO_LDFLAGS:-} -X mygo-pilot/internal/appenv.buildEnv=test"
  echo "构建 Sable Test（数据目录 ~/.sable-test）..."
  go tool mygo build ${ARGS[@]+"${ARGS[@]}"}
else
  echo "构建 Sable（数据目录 ~/.sable）..."
  exec go tool mygo build ${ARGS[@]+"${ARGS[@]}"}
fi
