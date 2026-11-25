# PP-12 Skills 安装流实施计划

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 在现有 Skills 扫描页上增加本地目录/直接 `SKILL.md` URL 导入、文件校验、作用域选择和启用/禁用控制，使安装后的 Skill 能被新 Agent 会话按 SDK 默认资源加载器发现。

**Architecture:** sidecar 负责来源读取、`SKILL.md` 校验、目标路径安全与安装/启停，Go 侧只提供表单和状态刷新。全局目标为 `getAgentDir()/skills/<slug>/`，项目目标为 `<projectRoot>/.pi/skills/<slug>/`；禁用通过将 `SKILL.md` 原子改名为 `SKILL.md.disabled`，让 SDK 默认 loader 不加载，扫描仍保留可恢复状态。首版支持本地目录/文件与返回 Markdown 的直接 URL，不做市场检索、Git clone 或 eval。

**Tech Stack:** Go、MyGo UI、Bun/TypeScript、Pi SDK `DefaultResourceLoader`、JSON-RPC v1 additive。

---

### Task 1: sidecar Skills 安装/启停能力

**Files:**
- Modify: `sidecar/src/protocol.ts`
- Modify: `sidecar/src/rpc/resources.ts`
- Test: `sidecar/src/rpc/resources.test.ts`
- Modify: `sidecar/src/rpc/routes.test.ts`

**Step 1: Write failing tests**

- 安装本地目录中的 `SKILL.md` 到 project scope，返回 `SkillInfo`。
- 安装直接 Markdown URL 时使用注入 fetch，拒绝非 Markdown/缺 `SKILL.md` 内容。
- 缺文件、非法 skill name/path traversal、目标重名时返回明确错误。
- disabled 切换将 `SKILL.md` ↔ `SKILL.md.disabled`，listSkills 返回 `enabled` 状态。
- route snapshot 新增 `installSkill`、`setSkillEnabled`。

**Step 2: Run tests to verify failure**

Run: `cd sidecar && bun test src/rpc/resources.test.ts src/rpc/routes.test.ts`
Expected: FAIL because routes and SkillInfo fields do not exist。

**Step 3: Implement**

- `SkillInfo` 增加 `enabled?: boolean`；保持老响应可解码。
- `InstallSkillRequest`：`source/projectRoot/scope`；scope 仅 `global|project`。
- local source 支持目录或 `SKILL.md` 文件；URL 仅接受 `http(s)`，读取响应文本并要求内容可解析为 Skill。
- 校验 `SKILL.md` 存在、文件大小上限、frontmatter name（缺失时用目录 basename）、name 归一化为安全 slug；目标路径不能逃逸。
- 复制目录中的 `SKILL.md` 和同目录静态资源；不执行任何文件。
- `setSkillEnabled` 使用同目录临时文件 + rename，禁用名为 `SKILL.md.disabled`，启用恢复为 `SKILL.md`。
- `listSkills` 同时扫描两个文件名，返回 enabled/source/path。
- 把 `fetch` 抽成可测试依赖；不跟随重定向到非 http(s)，不支持 HTML 页面/Git clone。

**Step 4: Run tests**

Run: `cd sidecar && bun test src/rpc/resources.test.ts src/rpc/routes.test.ts && bun run typecheck`
Expected: PASS。

**Step 5: Commit**

```bash
git add sidecar/src/protocol.ts sidecar/src/rpc/resources.ts sidecar/src/rpc/resources.test.ts sidecar/src/rpc/routes.test.ts
git commit --trailer "Made With: Pilot" -m "feat: add sidecar skill install routes"
```

---

### Task 2: Go 协议/client/Chat 能力面

**Files:**
- Modify: `internal/protocol/protocol.go`
- Create: `internal/protocol/protocol_skills_test.go`
- Modify: `internal/pi/client.go`
- Modify: `internal/chat/chat.go`
- Modify: `internal/chat/chat_test.go`
- Modify: `internal/app/app.go`

**Step 1: Write failing tests**

- JSON roundtrip 固定 install request、set-enabled request 与 SkillInfo.enabled。
- fake Client 收到安装/启停参数。
- `pi.Client`/Chat/App interface 具备两个新方法。

**Step 2: Run tests to verify failure**

Run: `go test ./internal/protocol ./internal/chat ./internal/app -run Skill -count=1`
Expected: FAIL because methods/types do not exist。

**Step 3: Implement additive surfaces**

- 新增 `InstallSkillRequest/Response`、`SetSkillEnabledRequest`。
- 新增 `InstallSkill`、`SetSkillEnabled` client 方法，分别调用 sidecar RPC。
- 同步 Chat Client 与 `PI()`/App `piClientRef` 面；现有 fake 添加空实现。
- 安装/启停成功后由 App 刷新 Skills，错误仅显示页面错误状态。

**Step 4: Run tests**

Run: `go test ./internal/protocol ./internal/chat ./internal/app ./internal/pi -run Skill -count=5`
Expected: PASS。

**Step 5: Commit**

```bash
git add internal/protocol internal/pi/client.go internal/chat internal/app/app.go
git commit --trailer "Made With: Pilot" -m "feat: expose skill install client API"
```

---

### Task 3: Agent 页安装/启停 UI

**Files:**
- Modify: `internal/app/ui_agent.go`
- Create: `internal/app/ui_skills_test.go`

**Step 1: Write failing UI tests**

- Agent 页出现来源输入、作用域选择和安装按钮。
- 安装按钮将 source/scope 透传 fake client，成功后刷新列表。
- enabled Skill 显示「禁用」，disabled Skill 显示「启用」；点击透传 name/scope/enabled。
- 空输入不发 RPC；错误文案可见。

**Step 2: Run test to verify failure**

Run: `go test ./internal/app -run Skill -count=1`
Expected: FAIL because Skills form/actions do not exist。

**Step 3: Implement token-compliant UI**

- Skills 区上方增加来源输入（路径或 `https://…`）、global/project 分段和「安装 Skill」按钮。
- Skill 卡片显示 enabled 状态、来源和路径；启停按钮使用既有 ghost/button kit 与 a11y label。
- 使用现有 Palette/token，不写新魔法尺寸；操作期间显示安装中/错误状态。
- 安装/启停异步调用 sidecar，回到主线程刷新 `agentSkills`。

**Step 4: Run UI tests**

Run: `go test ./internal/app -run Skill -count=5`
Expected: PASS。

**Step 5: Commit**

```bash
git add internal/app/ui_agent.go internal/app/ui_skills_test.go
 git commit --trailer "Made With: Pilot" -m "feat(ui): add skill install controls"
```

---

### Task 4: 全量回归与交接

**Files:**
- Create: `docs/handoff/PP-12-skills-install.md`
- Modify: `docs/plans/batch-2/00-总控与交接.md`
- Modify: `docs/Proma对标规划.md`
- Modify: `docs/执行计划.md`

**Step 1: Validation**

Run:

- `gofmt -w internal/...`
- `go test ./internal/... -count=1`
- `go test ./internal/app ./internal/chat -count=5`
- `go vet ./internal/...`
- `go build ./...`
- `cd sidecar && bun test`
- `cd sidecar && bun run typecheck`
- `cd sidecar && bun run build`
- `go tool mygo build`
- `git diff --check`

Expected: all pass；DMG 可构建。

**Step 2: Handoff/status**

记录支持的来源边界、校验规则、目标目录、禁用文件语义、SDK 新会话加载行为、未做市场/eval/git clone 的边界；更新 batch-2、对标矩阵和执行计划。下一项进入批次三或按用户反馈裁剪。

**Step 3: Commit**

```bash
git add docs/handoff/PP-12-skills-install.md docs/plans/batch-2/00-总控与交接.md docs/Proma对标规划.md docs/执行计划.md
git commit --trailer "Made With: Pilot" -m "docs: complete PP-12 skills handoff"
```
