# PP-12 Skills 安装流交接（2026-11-10）

## 状态与验收

- ✅ Agent 页增加 Skill 来源输入、全局/项目作用域和安装按钮。
- ✅ sidecar 支持本地 Skill 目录或 `SKILL.md` 文件导入。
- ✅ sidecar 支持直接返回 Markdown 的 `http(s)` URL 导入；URL fetch 可测试替换。
- ✅ 安装前校验来源存在、`SKILL.md` 存在且非空、目标 scope 合法、Skill ID 无路径穿越；重名拒绝。
- ✅ 本地目录中的静态资源随 Skill 一起复制；不执行安装文件。
- ✅ Skill 启停通过 `SKILL.md` ↔ `SKILL.md.disabled` 原子改名实现。禁用后 Pi SDK 默认 `DefaultResourceLoader` 不会加载，新会话自然不触发该 Skill。
- ✅ listSkills 返回 `id/enabled`，兼容旧 sidecar 响应；旧响应按路径推断启用状态。
- ✅ 协议方法表 38→40，协议版本仍为 v1。
- ✅ Go/Bun 全量回归：Go 全量通过；sidecar 203 pass / 0 fail；typecheck、bundle build 通过。

## 关键边界

### 支持的来源

1. **本地目录**：目录内必须有 `SKILL.md`；目录内其他静态参考文件会复制到安装目录。
2. **本地文件**：路径 basename 必须为 `SKILL.md`，只安装该文件。
3. **直接 `http(s)` URL**：响应正文直接作为 `SKILL.md`；HTTP 非 2xx 或空正文失败。

首版不做：市场搜索、Git clone、仓库分支/子目录推断、HTML 页面解析、Skill eval 平台和在线安全扫描。

### 目标路径

- 全局：`<PiAgentDir>/skills/<skill-id>/`
- 项目：`<projectRoot>/.pi/skills/<skill-id>/`

Skill ID 来自 frontmatter `name`，没有时使用目录名/URL basename，并规范为安全的 `[a-z0-9._-]` 目录名。目标目录不会接受 `..`、路径分隔符或越界路径。

### 启用语义

- enabled：`SKILL.md` 存在；SDK 默认资源加载器可发现。
- disabled：`SKILL.md.disabled` 存在；listSkills 仍可展示和恢复，但 SDK 默认资源加载器不会把它作为 Skill 加载。

启停只影响后续资源扫描/新会话，不改已经创建的 Agent 会话上下文。

## 协议与调用链

```text
Agent UI
  → Go Client.InstallSkill / SetSkillEnabled
  → JSON-RPC installSkill / setSkillEnabled
  → sidecar resourceRoutes
  → 校验/复制/原子改名
  → 返回 SkillInfo
  → App 刷新 listSkills
```

新增协议数据：

- `SkillInfo.id`、`SkillInfo.enabled`
- `InstallSkillRequest/Response`
- `SetSkillEnabledRequest`
- `installSkill`、`setSkillEnabled`

新增方法和可选字段均为 additive，不升级 v1。

## 测试

- `sidecar/src/rpc/resources.test.ts`
  - listSkills 全局/项目扫描
  - 本地目录安装与静态文件复制
  - URL fetch 注入
  - 启用/禁用回读
  - 重名、路径穿越、非法 scheme
- `sidecar/src/rpc/routes.test.ts`
  - 方法表 40 项和资源域归属
- `internal/protocol/protocol_skills_test.go`
  - 请求与 SkillInfo JSON roundtrip
- `internal/app/ui_skills_test.go`
  - 输入、作用域、安装入口和空值校验渲染

## 已知边界

- URL 导入只保证“正文就是 SKILL.md”的直链；GitHub 项目主页等 HTML 地址会按非目标内容/缺失 frontmatter 处理，不会自动猜测 raw URL。
- 启用/禁用是文件级语义；不会从已经运行的会话动态卸载 Skill，需要新会话或 SDK 资源重新加载后生效。
- 当前未提供覆盖安装按钮；重名需要先删除目标目录或使用不同 Skill name。
- 没有新增 Skill 删除/回滚 RPC，避免把安装副作用扩大到本轮范围。
