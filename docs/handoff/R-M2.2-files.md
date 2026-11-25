# R-M2.2 交接文档：文件栏（项目树 + 预览）

> 交接对象：R-M2.3（Skills/MCP 配置页）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| 项目树 | ✅ 懒加载目录（点击载入/重载折叠）、目录在前字典序、隐藏 `.git/node_modules/build/dist/.mygo/.DS_Store` |
| 文件预览 | ✅ markdown（`markdown.View` 只读）、文本（等宽 + Selectable + 滚动）、错误态、>1MB 截断提示（前 64KB） |
| 导航 | ✅ 侧栏「文件」项（iconFiles，24pt stroke 1.75） |
| 测试 | ✅ 树加载/幂等/排序/过滤 + 预览读取/类型判定/错误态（`internal/app` 测试从零到有） |

## 实现内容

- `internal/app/ui_files.go`：`fileNode`（loadChildren 懒加载）、`filesView`（左树 240px + 右预览）、`openPreview`（读取+类型判定+截断）、`filePreview`（三态渲染）。
- `internal/app/app.go`：`projectRoot`/`fileRoot`/`preview*`/`fileMD` 字段；nav "files"。
- 树用 `ui.ButtonBase` 行组件手写递归（`ui.Outline` 也适用，但行内缩进/图标控制更直接）。

## 给 R-M2.3 的接入指引（Skills/MCP 配置页）

目标：读侧优先——Skills 列表 + SKILL.md 摘要、MCP servers 展示。

1. **数据位置**（本 Pilot 环境为现成参照）：
   - 工作区：`~/.pilot-test/agent-workspaces/<proj>/`（`skills/`、`mcp.json`、`AGENTS.md`）；全局 Skills：`~/.pilot-test/skills/`；
   - **注意**：这是 Pilot（Electron）侧的布局；**mygo-pilot 自己的 sidecar（pi SDK）读的是 `~/.pi/agent/`（agentDir）下的 skills 与项目 `.pi/`**。两套并存——R-M2.3 的口径建议：展示 **sidecar 实际生效的**（`~/.pi/agent/skills` + `<projectRoot>/.pi/skills`），Pilot 布局作为对照参考不展示（避免误导）。
   - MCP：pi SDK 的 MCP 配置在哪？（`~/.pi/agent/mcp.json` 或 settings？）实现前先 `ls ~/.pi/agent/` 与 SDK `DefaultResourceLoader` 的发现逻辑对齐（resource-loader.js 的路径列表）。
2. **sidecar RPC**（建议）：`listSkills` / `listMCPServers`（读 `~/.pi/agent` + 项目 `.pi`；协议向后兼容扩展，同 listModels 模式）；或 Go 直读文件（skills 是目录约定，直读可行；MCP 状态如果要看 SDK 连接态则必须 sidecar）。**建议 sidecar**（权威来源 + 后续启停操作留口）。
3. **UI**：`internal/app/ui_agent.go`——「Agent」导航页：Skills 卡列表（名称 + 描述 frontmatter 解析）+ MCP servers 列表（名称/transport/启停开关——启停 v1 只展示状态）。
4. 测试：frontmatter 解析、目录扫描纯逻辑；MCP json 结构解析。

## 遗留

- 图片预览未做（`ui.Image` + ImageSource；文件栏图片场景少，后置）。
- 代码高亮（`ui/editor` 只读）未做——当前文本档等宽；R-M2.x 接 editor 的 Language API。
- 树无搜索/无 gitignore 语义（固定隐藏表）；符号链接未处理。
- 目录点击=展开+重载（无独立折叠态）——交互简化，R-M2.x 加展开态字段。
