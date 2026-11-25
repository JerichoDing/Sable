# PP-15 模型深度能力交接（2026-11-10）

## 状态

- ✅ 新会话支持 `thinkingLevel`：off/minimal/low/medium/high/xhigh/max，SDK 按模型能力 clamp。
- ✅ 已有会话支持 `setThinkingLevel` RPC；Chat 头部「思考」按钮循环档位，实际档位经 RPC/事件回填。
- ✅ 新会话支持 `efficiencyMode`；sidecar prompt extension 追加轻量效率规范，保持必要验证和结果摘要。
- ✅ 委派工具支持可选 `model`，子会话 spawn 时透传指定模型；registry 和看板保留模型字段。
- ✅ 计划模式、Vault、compaction、委派等既有能力保持兼容。

## 关键边界

### Thinking level

- `SessionRequest.thinkingLevel` 仅影响新会话初始档位。
- `setThinkingLevel` 修改当前会话，SDK `AgentSession.setThinkingLevel` 负责模型能力裁剪。
- UI 显示实际返回档位；不存在真实模型或模型不支持时，不伪造能力。
- 首版不持久化为全局默认，也不新增模型能力探测页。

### Efficiency mode

- `SessionRequest.efficiencyMode` 只对新会话生效。
- prompt extension 追加行为规范：减少不必要的解释和重复确认，但保留必要验证和最终摘要。
- 不改变模型 API 参数，不宣称可测量的速度/成本提升。

### Delegation model

- `delegate_agent` 和 `delegate_agents` 的项目参数增加可选 `model`。
- 子会话继承父会话的 projectRoot/readOnly/attachedDirs/VaultRoot 等请求字段，同时以委派指定 model 覆盖父 model。
- 指定模型解析失败由子会话正常返回失败，不在工具层猜测或回退到假模型。

## 新增协议

- `SessionRequest.thinkingLevel`
- `SessionRequest.efficiencyMode`
- `SetThinkingLevelRequest/Response`
- `setThinkingLevel` RPC
- `thinking-level-changed` 事件
- `DelegationInfo.model`
- delegation tool item 的 `model` 参数

全部为 additive，协议版本仍为 v1。

## 验证

- `go test ./internal/... -count=1`：通过。
- `go vet ./internal/...`：通过。
- `cd sidecar && bun test`：**206 pass / 0 fail**。
- `cd sidecar && bun run typecheck`：通过。
- `cd sidecar && bun run build`：通过。
- `go tool mygo build`：通过，DMG codesign 验证通过。

## 已知边界

- thinking 档位切换只在当前会话和新会话请求内生效，不写全局设置。
- efficiency mode 不提供独立持久化设置入口。
- 指定委派模型需要该模型已存在于当前 sidecar 可解析的真实渠道配置中。
- 未实现模型市场、模型能力图表或按 provider 的 thinking 档位预览。
