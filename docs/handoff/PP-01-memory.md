# PP-01 记忆系统 交接（2026-11-09）

## 状态与验收

- ✅ 格式规范冻结 v1：`docs/memory-format.md`（路径/预算/快照/归档语义；schema 标记读侧容错）
- ✅ 协议 additive 扩展：listMemory/readMemory/writeMemory/archiveMemory 四方法（双侧类型测试；方法表快照 14→18）；readMemory 带 `version` 可选参数读历史快照
- ✅ sidecar 存储层：`sidecar/src/memory/store.ts`（路径白名单、rev 乐观锁、写前快照、预算警告、归档幂等；15 项单测）
- ✅ Agent 工具：memory_read/memory_write/memory_search 常驻 customTools（计划模式只挂读工具）
- ⚠️ **跨会话 e2e 未跑通（环境阻塞，非代码）**：脚本 `sidecar/scripts/e2e-memory.ts` 就绪，但本机 deepseek key 401、Proma 直连额度不足、`ANTHROPIC_*` 环境也指向死渠道。渠道恢复后直接 `cd sidecar && bun run scripts/e2e-memory.ts` 补验
- ✅ Go 客户端：pi.Client 四方法 + `internal/memory` 哨兵错误（ErrRevConflict/-32001、ErrNotFound/-32002）；集成测试打真实 sidecar（PILOT_MEMORY_ROOT 隔离）
- ✅ 记忆管理页：侧栏「记忆」入口、双栏（文件列表+TextArea 编辑器）、超预算红点、冲突横幅（放弃/覆盖）、历史版本抽屉（只读预览+恢复）；UI 测试 ×3（-count=5 通过）

## 与计划的偏差

- Task 2/5 之外新增：RPC 错误码（-32001/-32002，Go 侧按码分类）；`PILOT_MEMORY_ROOT` 环境变量（e2e/测试隔离）；`readMemory.version` 扩展（Task 9 顺带，避免新方法）。均为 additive。
- **修复存量 bug（重要）**：bun `--compile` 下 `import { Type }` 在完整依赖图里被改名 `Type2` 且定义丢失 → 运行时 ReferenceError（JS bundle 模式正常，compile 独有）。工具层 import 改别名 `TypeBox` 绕开。**后续任何新工具文件 import Type 都要用别名**，或升级 bun 后回归验证。
- Go 侧计数口径：chars 为 UTF-16 码元（JS length），Go 测试用 RuneCountInString 对照（BMP 内等价）。

## 遗留与风险

- e2e 待补跑（见上）；补跑通过前，「验收 1：跨会话引用」标记为未完成。
- 记忆页数据刷新是拉取式（进页/保存后刷新），无事件推送——Agent 在会话里写记忆后需手动刷新列表。升级点：sidecar 写操作推事件（协议 additive `memory-updated`）。
- bun compile 改名 bug 未上报上游；如升级 bun 需回归 `probe2.ts`（createSession 冒烟）。

## 下一计划前置确认

- PP-02（AskUser）可直接开工；建议复用：`rpc/memory.ts` 的错误码透传手法（coded()）、`permissions.ts` pending map 模式。
- 全量回归基线：`go test ./internal/...` 全绿、sidecar 112 tests 全绿、`go tool mygo build` DMG 产出正常（updates 签名需发布机密钥，本机报缺 key 属预期）。

## 关键提交（pp-01-memory 分支）

- 538ef2f docs: freeze memory file format v1
- 145c0b7 feat(protocol): memory RPC types (additive, v1)
- ade8569 feat(sidecar): memory store with history and budget checks
- bc0b681 feat(sidecar): memory RPC routes
- 3b9604a feat(sidecar): memory tools for agent sessions（含 TypeBox 别名修复）
- de07c39 test(e2e): memory persists across sessions（脚本；渠道阻塞）
- f5c77c9 feat(go): memory rpc client with typed conflict errors
- d8d6355 feat(ui): memory management page
- e435e0c feat(ui): memory version history viewer
