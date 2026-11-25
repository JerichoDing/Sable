# DS-Bot 首批交付文件清单

范围：T01–T03及集成验证中发现的最小修复；不代表团队MVP完成。以下均为本批新增或修改文件，原项目既有其他改动没有混入。

## 项目文件（44项）

- [AGENTS.md](/Users/jerichoding/Desktop/mygo-pilot/AGENTS.md)
- [docs/design-audit-ds-bot.md](/Users/jerichoding/Desktop/mygo-pilot/docs/design-audit-ds-bot.md)
- [docs/design-tokens.md](/Users/jerichoding/Desktop/mygo-pilot/docs/design-tokens.md)
- [docs/ds-bot-alignment.md](/Users/jerichoding/Desktop/mygo-pilot/docs/ds-bot-alignment.md)
- [docs/ds-bot-batch1-files.md](/Users/jerichoding/Desktop/mygo-pilot/docs/ds-bot-batch1-files.md)
- [docs/previews/dsbot-identity-false.png](/Users/jerichoding/Desktop/mygo-pilot/docs/previews/dsbot-identity-false.png)
- [docs/previews/dsbot-identity-true.png](/Users/jerichoding/Desktop/mygo-pilot/docs/previews/dsbot-identity-true.png)
- [internal/app/app.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/app.go)
- [internal/app/icons.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/icons.go)
- [internal/app/ui_attached.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/ui_attached.go)
- [internal/app/ui_bot_identity.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/ui_bot_identity.go)
- [internal/app/ui_bot_identity_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/ui_bot_identity_test.go)
- [internal/app/ui_kit.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/ui_kit.go)
- [internal/app/ui_visual_regression_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/app/ui_visual_regression_test.go)
- [internal/chat/bench_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/chat/bench_test.go)
- [internal/chat/chat_layout_regression_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/chat/chat_layout_regression_test.go)
- [internal/chat/chat_ui_audit_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/chat/chat_ui_audit_test.go)
- [internal/chat/chat_view.go](/Users/jerichoding/Desktop/mygo-pilot/internal/chat/chat_view.go)
- [internal/theme/dsbot.go](/Users/jerichoding/Desktop/mygo-pilot/internal/theme/dsbot.go)
- [internal/theme/dsbot_test.go](/Users/jerichoding/Desktop/mygo-pilot/internal/theme/dsbot_test.go)
- [internal/theme/tokens.go](/Users/jerichoding/Desktop/mygo-pilot/internal/theme/tokens.go)
- [scripts/sqlite-poc/README.md](/Users/jerichoding/Desktop/mygo-pilot/scripts/sqlite-poc/README.md)
- [scripts/sqlite-poc/go.mod](/Users/jerichoding/Desktop/mygo-pilot/scripts/sqlite-poc/go.mod)
- [scripts/sqlite-poc/go.sum](/Users/jerichoding/Desktop/mygo-pilot/scripts/sqlite-poc/go.sum)
- [scripts/sqlite-poc/poc.go](/Users/jerichoding/Desktop/mygo-pilot/scripts/sqlite-poc/poc.go)
- [scripts/sqlite-poc/poc_test.go](/Users/jerichoding/Desktop/mygo-pilot/scripts/sqlite-poc/poc_test.go)
- [sidecar/src/main.permissions.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/main.permissions.test.ts)
- [sidecar/src/main.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/main.ts)
- [sidecar/src/memory/paths.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/paths.ts)
- [sidecar/src/memory/plan.security.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/plan.security.test.ts)
- [sidecar/src/memory/store.security.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/store.security.test.ts)
- [sidecar/src/memory/store.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/store.ts)
- [sidecar/src/memory/tools.security.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/tools.security.test.ts)
- [sidecar/src/memory/tools.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/memory/tools.ts)
- [sidecar/src/permissions.boundary.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/permissions.boundary.test.ts)
- [sidecar/src/permissions.security.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/permissions.security.test.ts)
- [sidecar/src/permissions.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/permissions.ts)
- [sidecar/src/rpc/sessions.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/rpc/sessions.test.ts)
- [sidecar/src/rpc/sessions.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/rpc/sessions.ts)
- [sidecar/src/runtime/session.preflight.sdk.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/runtime/session.preflight.sdk.test.ts)
- [sidecar/src/runtime/toolchain.sdk.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/runtime/toolchain.sdk.test.ts)
- [sidecar/src/runtime/toolchain.test.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/runtime/toolchain.test.ts)
- [sidecar/src/runtime/toolchain.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/runtime/toolchain.ts)
- [sidecar/src/session.ts](/Users/jerichoding/Desktop/mygo-pilot/sidecar/src/session.ts)

## 构建产物

- [sidecar/dist/pi-sidecar](/Users/jerichoding/Desktop/mygo-pilot/sidecar/dist/pi-sidecar) — 本机构建的可执行文件，不是跨平台发布包。

## Pilot 持久入口（2项）

- [工作区 AGENTS.md](/Users/jerichoding/.pilot-test/agent-workspaces/mygo-pilot/AGENTS.md)
- [UI 验证记忆](/Users/jerichoding/.pilot-test/agent-workspaces/mygo-pilot/.pi/memory/mygo-ui-verify.md)

## 说明

临时profile、测试日志、隔离工作树、逐文件备份和hash manifest保存在会话工作台，不混入项目源码。未自动git commit/push/release。
