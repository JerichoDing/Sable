# DS-Bot 对齐进度

## 五阶段开发计划

| 阶段 | 验收范围 | 仍需独立验证 |
|---|---|---|
| W1 工作面板 | macOS 上的文件与图片、Shell/PTY、分栏、窄窗和应用内浏览器。 | 原生边界与外部平台的操作体验。 |
| W2 团队运行 | SQLite 持久化、独占、对账、备份恢复和 scoped 会话。 | 跨平台及断电恢复。 |
| W3 Bot 操作 | 管理、私聊、记忆、人工处置、形象与模型选择。 | 系统输入法和跨平台原生输入。 |
| W4 群与自动化 | 群成员与 Admin、@ 投递、Goal、群内 Handoff、Bot 定时任务。 | 跨群交接与历史分页。 |
| W5 扩展与发行 | 零工具侧边问答、按 Run 的用量、能力库批准与撤销。 | scoped MCP 显式 OAuth、历史用量回填、跨上下文聚合、后台计量和跨平台发行。 |

W5 的 OAuth 设计需要明确授权者、配置修订、撤销和取消的先后关系。真实厂商账户、签名、公证、读屏和系统输入法各需对应环境的验收。

## 最近的产品验收

- 会话、项目、模型和失败恢复的验收项及外部依赖见 [Cindy 工作流](cindy-workflow-acceptance.md)。
- 桌面 UI 的优先级、回归和仍待实机核对的项目见 [12 月 4 日评审](desktop-ui-review-2026-12-04.md)。
- 视觉参考的采集、组件映射与接线缺口见 [Beautiful UI 交接](references/beautifului/handover-report.md)。团队数据的设计取舍见[运行与恢复](team-runtime-design.md)。

复核早期 T01–T18 和 W1–W5 某批的实机证据、限制或当时的后续建议，可按阶段名查询[完整历史记录](https://github.com/JerichoDing/Sable/blob/3e6f9c434375cf5ee16f226750744d9211942059/docs/ds-bot-alignment.md)。本地同一版本可用 `git show 3e6f9c434375:docs/ds-bot-alignment.md` 读取。
