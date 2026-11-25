# Proma & EverMe REA 深度设计审计与 Sable 集成方案

> 审计日期：2026-11-24\
> 分析工具：`rea@6.9.0`（静态桌面目录、Electron Fuses、ASAR 工件图谱、定向解包与 Go 构建信息分析；未执行目标应用，运行时动态行为保持标注为未知）\
> 目标集成对象：Sable（`mygo-pilot`，MyGo 原生桌面 + Beautiful UI 设计体系 + Pi Agent Sidecar）

---

## 1. 分析目标与 REA 证据索引

所有结论严格区分 **静态观察（Observed）**、**设计归纳（Inferred）** 与 **未知边界（Unknown）**。

| 应用 | 路径与版本 | REA 关键 Evidence IDs | 关键校验摘要（SHA-256） |
|---|---|---|---|
| **Proma** | `/Applications/Proma.app` (`v0.22.110`) | `ev_02b3d33a4598b2afdff875d36f15578444cfef10864d61425d23dcb04b6f609b`（桌面目录 1303 项）<br>`ev_4ec8008989a51712e54ba05ea47de4468d3e1f5c0d3999e253359260ffa33f13`（Electron Fuses）<br>`ev_dd99ee4b5edf08066cd22a893427a3689cb119c8c057f344d4649b21b36e8d03`（`app.asar` 全量清单 12,638 文件）<br>`ev_3562a7401e93a2f7bbdccf44dbda8f1b255205950b370d2057cb04ed188508fc`（JS 清单）<br>`ev_04f7da93432667fa7209fe4812eae5b3a48cea673d8e93d5be50aed695b3eece`（19 个核心 CSS/HTML/Renderer/Preload 定向提取） | `app.asar`: `0acdce72353d94c9dbf97d67bbcd91dffa5a622a0c63214f587c5df86d358393`<br>（含 10 个已签名解包原生二进制的 ASAR 完整性差异，已按 `--integrity-policy record-and-continue` 如实保留） |
| **EverMe** | `/Applications/EverMe.app` (`v0.0.50`) | `ev_50fe2c7269b070a5e86a78244cc595cace7552def48a70a3730a3d33887fc23d`（桌面目录 10,603 项）<br>`ev_05d9d5f5597ad956dcdfe98f46538ba969e1fb718ee7d4a946d0ebda41a7e12b`（Electron Fuses）<br>`ev_b39480eeae973b5b0acae1fcdd9a3ad3aadfb4f827733db07b79e4d5024c499f`（`app.asar` 全量清单 38,547 文件）<br>`ev_1cbce6cd6c195492287c24ace78394947ae09aac65f1449cba3852fcd20269b3`（JS 清单）<br>`ev_958f6a6a59122b52c5c06a2f0e049d16097cae74c48b18e35eeb0eba6db091ad`（75 个核心 CSS/HTML/i18n/Electron 壳文件定向提取）<br>`ev_915b68f2e2aaf26583211c8a45a30833e8fcee62ba601d29ad5466bb09a226c5`（`everme-bridge` Go 1.25.0）<br>`ev_cc64933a394144d526a56bd90e2b1820a8464d5e5c3b6c816732d44c64eb07fe`（`everme-desktop-helper` Go 1.25.0） | `app.asar`: `73f1cd72a7d0ca52bfc48f9077afb8fd94a042e6e4992404fce07be83766eee6`<br>`everme-bridge`: `6b5b26be9a26df00e8608bd53ea2203f948dd71e188378daf2cf114c67e2ac5d`<br>`everme-desktop-helper`: `27e0dff0bf66c5496f11e41da1e851e3090bfbe6d2defca144c7a2e4997c7e05` |

### 范围与未知说明
- 本报告基于已交付 `.app` 产物静态分析（未运行目标进程，不声称观测到运行时网络请求、真实渲染帧或外部服务响应）。
- 沙箱环境中 `xcrun swiftc` 无法写入系统 Clang ModuleCache，因此 `inspect_plist` 与依赖 macOS 进程归属辅助编译的深层 AST 阶段留为受限，已改用 `inspect-desktop-application`、`inspect-artifact`、`extract-artifact`、`inspect-electron-fuses` 与 `inspect-go-binary` 获得完整静态工件证据。

---

## 2. Proma (`v0.22.110`) 核心设计亮点（静态观察与提炼）

1. **Turn Rail 对话轮次导航轨（`dist/renderer/assets/index-CSoEYxO5.js`, `index-CbdZdlY8.css`）**
   - 观察事实：消息区左侧悬浮极窄导航轨（`.turn-rail` / `.turn-rail-mark`），每轮对话渲染一条 `20px × 2px` 圆角刻度线；默认 `scaleX(0.6)` 低透明，预览态 `scaleX(0.9)`，当前视口激活态 `scaleX(1)`，流式忙碌末轮执行 `turn-rail-busy` 呼吸动画；悬停或聚焦刻度时在右侧浮出 `role="tooltip"` 轮次预览卡（含轮次号、用户提问 2 行预览与回复摘要），支持点击跳转及 `ArrowUp`/`ArrowDown`/`Home`/`End` 键盘导航。
   - 设计价值：在不占用横向消息阅读空间的前提下，解决长对话回溯与跳转痛点。

2. **时段问候欢迎台（`.welcome-greeting-title`, `.welcome-greeting-artwork`）**
   - 观察事实：空会话依据本地时间区分 `night`（夜深了）/ `morning`（早上好）/ `afternoon`（下午好）/ `evening`（晚上好），搭配极简线性天象图符（晨光、晴日、晚霞、月相 `warm/full/cool`）并尊重 `prefers-reduced-motion`。
   - 设计价值：赋予工具型桌面 Agent 温和而克制的“开场仪式感”，同时保留零干扰的留白构图。

3. **快捷键优先与独立阅读字号缩放（`lm` 快捷键注册表 + `--content-font-delta` / `--code-font-delta`）**
   - 观察事实：`Cmd+N` 新建任务、`Cmd+B` 切换侧栏、`Cmd+,` 设置、`Cmd+Plus`/`Cmd+Minus`/`Cmd+0` 专门缩放正文、代码与终端字号而保持 UI 控件尺寸不变；按钮右侧内嵌轻量化 `<kbd>` 键帽提示。
   - 设计价值：高频键盘用户的核心流畅感来源，且字号缩放不破坏原生桌面布局密度。

4. **低饱和度克制氛围主题（`.theme-forest-*`, `.theme-ocean-*`, `.theme-slate-*`）**
   - 观察事实：除默认明暗外，提供多套低饱和度、区分内容区（`--content-area`）与侧栏（`--sidebar-surface`）层次的氛围色板，长时间阅读不易视觉疲劳。

5. **工作区记忆双模编辑器（`WorkspaceMemoryWindowApp-DuKmG2w7.js`）**
   - 观察事实：提供「预览 / 编辑」分段切换（Markdown 渲染预览 vs 等宽源码编辑）、`Cmd/Ctrl+S` 快捷保存、未保存变更状态保护、外部修改冲突警示条（含一键「重新载入」）及文件体积/字符统计。

6. **排队/插队可视化与脱敏诊断导出（`dist/preload.cjs`）**
   - 观察事实：暴露 `agent:cancel-queued-message`、`network:diagnostics-check/export/preview`、`tray:create-session` 等桌面级可靠性能力。

---

## 3. EverMe (`v0.0.50`) 核心设计亮点（静态观察与提炼）

1. **工具调用“人话化”与卡滞安全感知（`dist/assets/zh-CN-CE4Sz18M.js`: `agentChat.agentTask.tool.*` & `stuck`）**
   - 观察事实：将技术向工具名映射为直观中文动词短语（如 `读取 {file}`、`修改 {file}`、`删除 {file}`、`运行命令`、`获取 {file}`），并附带步骤计数（`第 N 步`）；当任务启动/执行等待时间偏长时给出温和可操作提示（可随时停止后重试）。
   - 设计价值：显著降低非代码或长链路 Agent 任务中的认知负担与等待焦虑。

2. **暖纸墨色设计体系与角色微光环动效（`styles-CFXxYsHr.css`, `main-BLayUuyH.css`）**
   - 观察事实：采用温暖纸面基调（`--paper: #fffefc`, `--paper-warm: #faf8f0`, `--paper-warmer: #f2f1e9`, `--amber-deep: #d8a035`）配细腻卡片阴影（`--shadow-card`, `--shadow-lift`）；为运行中的 Agent 头像提供旋转锥形光环（`.ac-working-ring`）与等待态呼吸环（`.ac-breathing-ring`），并全部在 `prefers-reduced-motion` 下优雅降级。

3. **Memory Hub 可感知与可审计体验（`zh-CN-CE4Sz18M.js`: `memoryHub.*`, `timeline.*`, `knowledge.*`）**
   - 观察事实：明确展示记忆数量、分类/来源、字符计数与上限（`{current}/{max}`）、编辑状态与并发变更提醒（"已在别处修改，已显示最新版本"），并清晰区分只读/读写边界。

4. **一键隐私安全脱敏诊断包（`electron/diagnostics-bundle.cjs`）**
   - 观察事实：在单一可审计模块中组装诊断信息：强制将用户主目录替换为 `~`、截断超长行（`MAX_LINE=1024`）、显式剔除密钥尾部与敏感内容（绝不收集 API Key、消息正文、记忆正文），支持一键复制或导出，方便排障又不泄露隐私。

5. **桌面级生命周期护栏与菜单栏透明性（`electron/confirm-surface.cjs`, `electron/quit-confirm.cjs`, `electron/tray.cjs`）**
   - 观察事实：确认卡贴合输入区底部（不打断上方对话阅读）；托盘菜单直接呈现后台运行状态与快捷入口，让常驻应用的状态可见、可控。

---

## 4. 集成到 Sable 的落地矩阵

遵循 Sable 既有架构约束（MyGo 原生 UI、Beautiful UI 双品牌设计系统、单向依赖 `theme ← components ← business/components ← chat/app`、Protocol v2 零破坏、真实数据零伪造）：

| 编号 | 集成亮点 | 汲取来源 | Sable 落点 | 验证策略 |
|---|---|---|---|---|
| **I-01** | 3 套精选氛围主题预设（`forest` 森境、`ocean` 深海、`warmpaper` 暖纸） | Proma + EverMe | `internal/theme/presets.go`, `docs/design-tokens.md` | `internal/theme` WCAG AA（≥4.5:1）全组合单测 `-count=5` |
| **I-02** | **Turn Rail** 业务组件（轮次刻度轨 + 悬停/聚焦预览卡 + 点击/键盘跳转）+ 回到底部浮钮 | Proma `.turn-rail` | `internal/business/components/turnrail/`, `internal/chat/chat_view.go`, `docs/components/business/turnrail.md` | 组件交互与状态矩阵单测 + 聊天集成单测 `-count=5` |
| **I-03** | 空会话时段问候欢迎台 + 快捷键提示 + 真实 `EventQueueUpdate` 排队/插队横幅 | Proma 欢迎台与队列 UX | `internal/chat/chat_view.go`, `internal/chat/chat.go` | 时段问候纯逻辑单测 + 队列事件渲染单测 `-count=5` |
| **I-04** | 工具调用人话动词映射 + 运行步骤与温和长耗时提示 | EverMe `agentTask.tool.*` | `internal/business/components/toolchips/`, `internal/chat/chat_view.go` | 工具动词格式化单测 + Tool Chips 行为回归 `-count=5` |
| **I-05** | 记忆工作台升级：Memory Health 指标与预算条 + 「编辑 / 预览」双模切换 + `Cmd+S` 保存 + 脏状态标识 | Proma `WorkspaceMemoryWindowApp` + EverMe `Memory Hub` | `internal/app/ui_memory.go` | `TestMemory*` 既有回归 + 新增双模切换/健康条/快捷键测试 `-count=5` |
| **I-06** | 桌面效率壳增强：`⌘N`/`⌘B`/`⌘+`/`⌘-`/`⌘0` 全局快捷键、托盘「新建会话」、设置高级页「一键脱敏诊断摘要（复制/导出）」 | Proma 快捷键/字号缩放 + EverMe `diagnostics-bundle.cjs` & `tray.cjs` | `internal/diagnostics/`, `internal/app/app.go`, `internal/app/shell.go`, `internal/app/ui_settings_dialog.go` | 脱敏诊断单测（验证 `$HOME` 替换与密钥零泄露）+ 快捷键缩放 UI 测试 `-count=5` |
