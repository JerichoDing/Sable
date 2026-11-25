# SC-1 交接文档：内置提示词收敛（system prompt 锚点手术）

> 交接对象：父会话（收敛接线）；关联：SC-2（session 组装 extensionFactories）、SC-3
> 完成时间：2026-11-07 · 验收状态：**通过**（bun test 14/14 全绿；`bunx tsc --noEmit` 全仓零报错）

## 目标

SDK 默认 system prompt 的身份头是 `You are an expert coding assistant operating inside pi, a coding agent harness...`，与 mygo-pilot 产品身份不符，且无产品行为规范。本任务把「内置提示词收敛」收敛到单一高内聚模块 `sidecar/src/prompt.ts`，不触碰 session.ts / main.ts / protocol.ts 等任何其他文件。

## 验收结果

| 验收项 | 结果 |
|---|---|
| 身份头替换（pi harness → Pilot Agent） | ✅ 锚点手术，接缝结构与原版一致（身份段 + 空行 + `Available tools:`） |
| 中间段逐字保留 | ✅ `Available tools:` → cwd 行之前的整个中间区域（工具清单/Guidelines/pi 文档/appendSystemPrompt/`<project_context>`/skills）逐字节不变（测试用 `out.includes(MIDDLE)` 强断言） |
| 规范段追加 + sentinel 幂等 | ✅ `## mygo-pilot 行为规范` + `<!-- mygo-pilot:converged -->`，二次收敛逐字节不变 |
| cwd 行保持最后一行 | ✅ 规范段插在 cwd 行之前，SDK「串尾定位锚」惯例不破坏 |
| readOnly 差异 | ✅ 计划模式追加两条只读约束（不得写删文件/不得副作用命令/产出计划为主） |
| 无锚点兜底 | ✅ custom prompt / 乱码 / 空串 / 正文夹带假锚点均不抛异常、原文不丢、走尾部追加 |
| 扩展接线 | ✅ `buildPromptExtension` 返回 InlineExtension，before_agent_start 返回 `{ systemPrompt }` 整串替换 |

## 设计决策

1. **锚点手术 vs 重组装**：`buildSystemPrompt` 未从 SDK 包根导出（已验证），重组装必须复制 SDK 内部拼装逻辑、SDK 升级即碎。选锚点手术：只动两处（头部替换、规范段插入），其余全部交给 SDK 原样产出，升级容忍度最高。注入点用扩展事件 `before_agent_start`——payload 携带 SDK 已组装好的完整 `systemPrompt`，handler 返回 `{ systemPrompt }` 即整串替换（多扩展时 SDK 自动链式合并）。
2. **锚点判定双保险**：`Available tools:` 必须位于**行首**且**后随换行**才认定为 SDK 真实分节。裸 `indexOf` 会把 custom prompt 正文里夹带的半句话（如 `I can show Available tools: on request.`）误当锚点导致头部被误切。误判的代价不对称：假阳性手术会毁用户内容，假阴性只是走保守兜底（头部不动、尾部补身份说明）。
3. **幂等策略：sentinel-only**：幂等标记只用 `<!-- mygo-pilot:converged -->`（收敛动作专用指纹），**不**用小节标题做标记——标题字符串可能撞上用户 project_context 里的同名文字导致误跳过。sentinel 存在即原样返回，优先级高于 opts 差异（一个会话一个模式、扩展实例 opts 固定，跨模式重收敛不是真实场景；宁可少追加也不能叠加）。
4. **规范段插在 cwd 行之前而非串尾**：SDK 惯例把 `Current working directory` 放串尾作模型的就近定位锚；规范段插在它前面，cwd 仍是模型读到的最后一行。无 cwd 行（custom prompt 变形/兜底路径无 cwd）时退化为纯尾部追加。cwd 判定同样要求行首（`lastIndexOf`，取最后一个，避免正文中小写 `current working directory` 干扰）。
5. **空行归一**：拼接处统一一个空行分隔（`joinWithBlankLine`），不产生三连空行也不粘连；被收敛串的原文（含 project_context/skills）一律逐字保留，绝不重排。
6. **规范段内容**（中文、4 条通用 + readOnly 时 2 条只读，共 ≤20 行）：默认中文回复保留术语；直接行动少确认（低风险可逆操作不反复请求确认）；最终回答列出本轮生成/修改文件路径；如实汇报工具结果不夸大。计划模式：不得写入/修改/删除文件、不得执行有副作用的命令，以调研分析与计划产出为主。

## 导出接口（sidecar/src/prompt.ts）

```ts
/** 每会话的提示词选项。 */
export interface PromptOptions {
  /** 只读模式（计划模式）——规范段给更保守的工具约束提醒。 */
  readOnly?: boolean;
}

/** 收敛 SDK 默认 system prompt（纯函数、幂等）。 */
export function convergeSystemPrompt(systemPrompt: string, opts?: PromptOptions): string;

/** InlineExtension：before_agent_start 时做收敛。name = "mygo-pilot-prompt"。 */
export function buildPromptExtension(opts?: PromptOptions): {
  name: string;
  factory: (api: import("@earendil-works/pi-coding-agent").ExtensionAPI) => void;
};
```

零外部依赖：不 import 任何本地模块（protocol.ts 也不需要），只 type-import SDK 的 `BeforeAgentStartEvent` / `ExtensionAPI`。

## 测试结论

- `cd sidecar && bun test src/prompt.test.ts`：**14 pass / 0 fail**（44 断言）。
- 夹具按 `dist/core/system-prompt.js` 真实结构手工构造（身份头/工具清单/Guidelines/pi 文档/appendSystemPrompt/`<project_context>`/skills/cwd 全段含 SDK 的空行怪癖，如 `</project_context>` 与 skills 段之间双空行、`</available_skills>` 紧贴 cwd 行）。
- `bunx tsc --noEmit`：**全仓零报错**（本次运行时并行子任务的文件无中间态类型错误，无需忽略项）。
- 未跑 `bun run build`（全局 bundle 依赖他人中间态，按任务约定跳过）。

## 给父会话的接线说明

SC-2 会在 `session.ts` 组装 `extensionFactories` 处留 `// [SC-1 seam]` 锚点注释。收敛时接线只需两行：

```ts
import { buildPromptExtension } from "./prompt";
// ...
extensionFactories: [
  buildPermissionExtension(permissions).factory,
  buildPromptExtension({ readOnly: req.readOnly }).factory, // [SC-1 seam]
],
```

- `readOnly` 取 createSession 请求里的计划模式标志（与 `options.tools = ["read", "grep", "ls", "find"]` 同源），工具层白名单 + 提示词层规范双保险。
- 多扩展链式语义：权限扩展返回 tool_call 拦截、本扩展返回 systemPrompt 替换，互不冲突；若未来还有其他扩展也改 systemPrompt，SDK 按注册顺序链式合并，本扩展的 sentinel 幂等保证链中重复收敛安全。
- `convergeSystemPrompt` 是纯函数，如需在 Go 侧/其他入口复用（如预览 system prompt 的调试面板）可直接 import。

## 遗留 / 边界

- 规范段文本是 v1 口径（中文 4+2 条）；若产品侧要调整文案，只改 `prompt.ts` 顶部的 `COMMON_RULES` / `READONLY_RULES` 常量，测试断言的是行为（包含关系、幂等、结构）而非逐字文案，改文案不会破坏测试。
- 幂等以 sentinel 短路：已收敛串换 opts 再收敛是 no-op（见设计决策 3）；若未来需要「同会话动态切换 readOnly 重写规范段」，需要改为「先剥离旧规范段再重追加」策略，当前无此场景。
- 身份头/身份说明为英文、规范段为中文：与被保留的英文中间段（工具清单/Guidelines/pi 文档）语言一致，混合中文规范段为任务指定口径。
