# R-M4.2 交接文档：自动更新集成（本会话收官）

> 交接对象：后续会话（R-M3 未启动项：CDP/飞书；R-M4 灰度运营）
> 完成时间：2026-11-07 · 验收状态：**通过**（本地口径：密钥/配置/构建/客户端流程全通；feed 托管端文档化）

## 验收结果

| 验收项 | 结果 |
|---|---|
| keygen 密钥对 | ✅ Ed25519（`mygo-update.key` 已 gitignore；`.pub` 内容进 mygo.json） |
| updates 配置 | ✅ `publicKey` + `url`（feed 根，占位待正式域名）+ `privateKey`（本地签名） |
| 构建产物含更新面 | ✅ `update-darwin-arm64.json`（版本/URL/大小/签名 manifest）、签名 tar.gz、SHA256SUMS、install.sh |
| 客户端流程 | ✅ 设置页「检查更新」：`Updater.Check → Install → Relaunch`；未启用构建/网络错误的降级文案 |
| 回归 | ✅ 8 测试包全绿 |

## 实现内容

- `internal/app/ui_settings.go`：`updateRow`/`checkUpdate`（后台 Check + 主线程状态更新 + 安装重启）。
- `docs/release.md`：更新流完整章节（密钥保管警告、发布新版步骤、feed 托管三选项——静态 URL/GitHub Releases/S3+upload、灰度口径）。
- 执行计划 §9：R-M4 核心完成。

## 本会话总账（R-M0 → R-M4）

| 里程碑 | 任务数 | 关键验收 |
|---|---|---|
| R-M0 双 PoC | 6 | 真实多轮工具调用、p99=2ms、Chat 60fps、终端冒烟、fork 决策 |
| R-M1 MVP | 7 | 协议 v1、Chat 完整页、历史回放、渠道/设置、DMG 可分发 |
| R-M2 Agent 工作台 | 8 | 权限确认、计划模式、文件栏、Skills、并排/分叉 |
| R-M3 批次一/二 | 4 | 终端多 Tab、**MCP 桥接（真实调用）**、Automation、数学/Mermaid决策 |
| R-M4 核心 | 2 | 旧数据迁移全链路、自动更新构建链路 |

26 个任务、28 个提交、23 份交接文档；回归 8 测试包 + 10 个 e2e 脚本。

## 给后续会话的启动点

1. **R-M3 CDP**（需 Chrome 本体 spike）：见 R-M3.6 交接指引。
2. **R-M3 飞书桥接**（P2）：oapi-sdk-go + Pilot 应用凭据对齐。
3. **R-M4 灰度**：feed 侧运营配置（macOS 内部 → Windows）；prereleases 开关。
4. **持续项**：三平台 QA 冒烟（各里程碑交接文档均有清单）；MCP 写 UI/热重载；Cmd+Q 应用菜单；R-M1.7 正式签名公证（证书到位后按 release.md）。

## 遗留

- feed URL 是占位域名（正式发布替换）；启动时自动检查未做（手动按钮已够 v1）。
- Windows/Linux 更新包路径未实测（本机只验了 darwin-arm64 产物结构）。
- `mygo-update.key` 若丢失已安装应用无法更新（release.md 有警告）。
