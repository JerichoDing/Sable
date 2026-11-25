# Pi SDK 1.6.0：Sable 桌面端升级与回归

**范围**：`@earendil-works/pi-coding-agent`、`pi-ai`、`pi-agent-core` 从锁定的 0.85.1 升到精确的 1.6.0。官方不再从 `pi-ai/compat` 导出 `Type`，工具 schema 改为直接导入同版本依赖图中的 `typebox@1.3.27`。不升级 Bun、MyGo 或 Sable 的 JSON-RPC/WebSocket v2，不注册 Pi CLI 的 codemode、tool search 或第二个 MCP 客户端。

## 本次放行结论（2026-11-24）

**macOS arm64 测试候选通过；未发布生产。** 已从空依赖目录按锁文件安装，再以 `tech.bestfulfill.sable.test` 打包并深度验签。以下数据来自随包的 `Contents/Resources/pi-sidecar`，而不是 echo 会话或开发目录中碰巧存在的二进制。Go 只接受精确的 SDK **1.6.0** 与协议 **v2**。旧包和候选曾留在本地 `build/pi-sdk-1.6.0-regression/{previous,Sable Test.app}`（已清理，不纳入 Git）；原始记录已移至 `docs/evidence/pi-sdk-1.6.0/`。

| 最终验证 | 实测结果 |
|---|---|
| 调用者当前工作树（含原有 UI 改动） | `go build`、`go vet`、Bun 冻结安装与 TypeScript 检查通过；Bun **434 通过 / 0 失败**；Go 启用截图预览夹具后 **1,301 通过 / 0 失败 / 0 跳过**。 |
| UI 与取消 | UI tester 连接签名成品，`-race -count=5` 五轮通过：看见流式回复后停止、实际 HTTP 请求取消、再发送、拒绝写入、计划模式隐藏写工具、重启后继续旧会话。另实启原生窗口并验证二次启动唤回同一实例；未授予系统 AX 或录屏权限。 |
| 工具、OAuth 与持久化 | 普通/只读/Bot 权限、参数归一化和脱敏回归通过。本地 OAuth 服务端实录：仅主动授权一次、换 token 一次；reload 复用 token，配置未写入 access token。跨版本数据及回退结果见下节。 |
| 平台范围 | 在 macOS 运行了签名包。Windows/Linux x64 主程序及 sidecar 分别交叉编译为 PE/ELF；**没有这两个系统上的原生运行或安装器验收**。没有使用真实云模型密钥。 |

### 性能调查：冷进程的第一轮有可复现回退

同机 Bun 1.3.11、相同回环 HTTP 模型和项目，两个签名包交错各启动 60 次，每进程 3 轮（后续轮共 120 个样本/版本）。P95 指第 95 百分位；创建会话、冷首字、后续首字分别计时，不把进程启动混入模型响应。下表是本机结果，不是生产 SLA。

| 指标 | 0.85.1 → 1.6.0 | 变化 |
|---|---:|---:|
| 进程启动至认证握手 P95 | 881.54 → 875.32 ms | −0.7% |
| 创建会话 P95 | 23.70 → 29.69 ms | +5.99 ms（+25.3%） |
| 冷进程首轮，提交至首字 P95 | 34.28 → 44.29 ms | **+10.01 ms（+29.2%）** |
| 同会话后续轮，提交至首字 P95 | 9.03 → 10.17 ms | +1.14 ms（+12.6%） |
| 短进程峰值 RSS 的 P95 | 348.78 → 351.42 MiB | +0.8% |
| 长会话重复恢复/关闭 128 次的峰值 RSS | 454.44 → 486.08 MiB | +7.0%；两版各检查点直属子进程均为 0 |
| 侧车二进制 | 69.07 → 71.26 MiB | +3.2% |

初测 20 次时首字 P95 已增加 22.0%；扩大样本后仍超过 20% 调查线。冷轮「提交→模型桩收到请求」P95 是 30.15 → 38.97 ms，「模型收到→UI 协议首字」是 4.36 → 6.50 ms（各段单独取 P95，不应相加）。另用纯合成数据仅在夹具中关闭出站脱敏做 32 次对照，冷首字仍是 31.06 → 40.99 ms：差异主要在本机向 provider 发出请求前，不能归因于真实模型、网络或单独的出站脱敏。**没有关闭产品隐私/审批功能来换取更好的数字。**

RSS 上升不等于会话一直被引用。另在两个隔离的源码进程各恢复/关闭同一条 12 回合历史 **2,048 次**，用正控、弱引用和受测连接的 abort 监听器计数核对。1.6.0 在第 512 次的即时采样还能看到最后一个已关闭会话，下一批即消失；最终空闲后两版的 **PiSession / AgentSession / 连接取消监听器都是 0**。新版强制回收后的 JS 堆从第 512 次的 26.97 MiB 到第 2,048 次的 27.58 MiB。这是对会话对象保留的诊断，不代表原生分配或其他负载绝无泄漏。测试候选可用；生产放行还需接受上述首轮代价或优化后再测，以及通过对应平台的实际验收。

## 两个不能只看「测试为绿」的行为

- **停止**：1.6.0 在预检期间已经 busy，`preflightResult` 改为分派状态；在其中抛错可能跳过 SDK 清理。`PiSession` 先撤销执行资格、关闭权限和提问，在 SDK 的请求准备与模型流入口再次检查。未进入 provider 的挂起回合不阻塞停止；已派发的调用等待 SDK 中止。旧回合结算前不重开。第三方扩展自行发起的 I/O 不能被追溯撤销；永不返回的预检不会被伪报为已结算。关闭了 SDK 独立发起的后台预热请求，不改用户磁盘配置，也不禁用正常请求的 provider 提示缓存。
- **历史与模型**：文件头同为 v3 不代表语义相同。`SessionManager` 构建模型投影；UI 读取原始用户和助手对话，过滤内部 system/usage 条目，并按分支关联工具结果。历史、旁问和回执使用只读快照，不用可改写文件的 `SessionManager.open()` 执行只读展示。恢复与重复导入核对实际文件头的 cwd 和 ID。旧模型若不可用，不把历史默默发送至另一个 provider；已有 Azure 配置不会被批量改写，请显式选择重配后的模型。旧文本导入没有模型身份时仍可用默认模型继续。

## 可重复的验收

使用**独立临时 HOME/USERPROFILE 和合成项目**，不使用生产 auth、Keychain、团队库或真实模型。`~/.sable-test` 只隔离全局根；项目级 `.sable` 在不同环境间共享，不能拿真实工作目录试迁移。下面的 `OLD_SIDECAR_DIR` 指 0.85.1 检出的 `sidecar/` 源码（有其独立冻结安装），`OLD_BIN` 指其已归档二进制。命令从仓库根执行。

```bash
(cd sidecar && bun install --frozen-lockfile && bun run typecheck && bun test)
(cd sidecar && bun scripts/history-cross-version.ts "$OLD_SIDECAR_DIR")
go build ./... && go vet ./internal/...
./scripts/build.sh --env test -skip-dmg  # macOS；脚本临时改 mygo.json，在独立工作树执行
# 示例为 macOS arm64；使用上述命令实际生成的测试包。
APP="$PWD/build/darwin-arm64/Sable Test.app"
export SABLE_ENV=test MYGO_PI_SIDECAR="$APP/Contents/Resources/pi-sidecar" MYGO_PI_EXPECT_SDK_VERSION=1.6.0
codesign --verify --deep --strict "$APP"
go test -count=1 ./internal/...
go test -race -count=5 -run '^TestPiSDKChatUI$' ./internal/chat
(cd sidecar && bun scripts/e2e-mcp-oauth.ts "$MYGO_PI_SIDECAR")
(cd sidecar && bun scripts/compare-pi-binaries.ts "$OLD_BIN" 0.85.1 "$MYGO_PI_SIDECAR" 1.6.0 60)
(cd sidecar && bun scripts/check-pi-retention.ts "$OLD_SIDECAR_DIR" && bun scripts/check-pi-retention.ts)
```

`MYGO_PI_EXPECT_SDK_VERSION` 是发布门禁，不是产品配置。打开后必须给出存在的绝对二进制路径；漏参、版本不符不能算通过。`TestPiSDKChatUI` 通过 MyGo 的 UI tester 按无障碍标签操作真实 Chat，与包内 sidecar 和本机 HTTP 模型桩往返；不是操作系统 AX 或截图测试。OAuth 脚本使用本地授权端点与测试凭据后端，验证仅在请求登录时授权，以及 reload 后复用凭据。性能脚本在 macOS/Linux 使用 `ps`，交替启动两版，各排除一次预热；测启动至认证 hello、提交至第一个真实文本增量，以及进程峰值 RSS；另建 12 回合长会话并重复恢复/关闭 128 次。

## 回退：不要让 0.85.1 原地续写 1.6.0 的数据

五阶段离线演练使用同一项目绝对路径、各阶段独立的数据副本。新版恢复个人 14 条、团队 2 条、仅 user 的旧导入 1 条 entry；按原 ID、内容与父链核对，不只是「能打开」。新版写入后，旧版能打开 22 条原始记录，却忽略 `context_edit`，也不保留相同的 system 语义；在副本追加 2 条后，新版能读回 24 条，**但接续推理的上下文已经不同**。旧版 + 升级前快照的恢复已演练，封存的 8 个文件摘要不变。

1. 生产首写之前停写，备份对应环境的数据根与相关项目记忆，保留权限，按 SQLite 一致性备份规则处理团队数据库和 WAL；记录原项目路径、旧应用/sidecar 与快照摘要。不要把真实快照进 Git。
2. 候选从未写入生产数据时，可以换回旧签名应用。若已写入，先停写并另存新版完整状态和增量，**不要让旧 SDK 直接打开唯一副本**。
3. 在独立目录组合旧应用与升级前快照，核对模型、会话、分支、团队回执和项目记忆。升级后新增记录保留在新版副本并做对账；无法无损对账，不开放旧版对原数据写入，不删除原件。

**发布边界**：测试包为本机 ad-hoc 签名，不是公证发行包。生产发布、真实账户登录及 Windows/Linux 原生验收须单独放行。上游依据：[1.6.0 CHANGELOG](https://cdn.jsdelivr.net/npm/@earendil-works/pi-coding-agent@1.6.0/CHANGELOG.md)、[嵌入式 SDK](https://cdn.jsdelivr.net/npm/@earendil-works/pi-coding-agent@1.6.0/docs/sdk.md)、[会话格式](https://cdn.jsdelivr.net/npm/@earendil-works/pi-coding-agent@1.6.0/docs/session-format.md)。
