# Sable

- 用最小的端到端流程验证设计。先查现有依赖和成熟产品的做法；替换过时实现时直接删除旧入口。
- Agent 执行交给 Pi sidecar。协议先在 Go 侧设计，再同步 TypeScript。MyGo 升级须评审原生窗口、焦点和输入行为。
- UI 用 MyGo 原生实现。视觉与控件参考 Beautiful UI，业务流程参考 DS-Bot，保持 Sable 自己的品牌。判断当前产品优先级看 [DS-Bot 对齐进度](docs/ds-bot-alignment.md)。
- 交互测试从用户输入验证可观察结果。新主流程纳入端到端验收；不稳定用例要修复或删除。
