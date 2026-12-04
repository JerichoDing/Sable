# Sable Beautiful UI 组件文档索引

会话页面组合：[多目录项目创建](business/project-creation.md) · [回复失败与重试](business/reply-failure.md) · [对话阅读区与会话内查找](business/conversation-transcript.md) · [输入区](business/promptbar.md) · [会话模型选择器](business/model-selector.md) · [消息队列](business/messagequeue.md) · [侧栏](business/sidebarnav.md)。

> 版本：`v1.0`（2026-11-24）  
> 视觉规范单一来源：[`docs/design-tokens.md`](../design-tokens.md) · Token 代码单一来源：[`internal/theme`](../../internal/theme)  
> 参考采集矩阵：[`docs/references/beautifului/reference-matrix.md`](../references/beautifului/reference-matrix.md) · 页面盘点与接线表：[`docs/references/beautifului/page-inventory.md`](../references/beautifului/page-inventory.md)  
> 视觉与交互参考：[Beautiful UI](https://www.beautifului.dev/)（[MIT License](https://www.beautifului.dev/license)，`Copyright (c) 2026 Shane Levine`）；全部组件均为 MyGo 原生代码重新实现，无外部远程资源依赖。

各组件的适用场景和状态矩阵见[基础组件](foundation/)与[业务组件](business/)。页面通过[三个门面](facades.md)接入。缺少真实后端数据时，样例留在 Gallery。

## 预览 Gallery 与统一验收命令

```bash
# 基础组件 Gallery 行为测试 + 明暗/常规/窄窗截图生成
go test ./internal/components/... -count=5

# 业务组件 Gallery（组件交互测试 + 明暗/常规/窄窗截图生成）
go test ./internal/business/... -count=5

# 主题对比度（WCAG AA）与全量编译
go test ./internal/theme/... -count=5 && go build ./...
```

- 基础组件 Gallery 源码：[`internal/components/gallery/gallery.go`](../../internal/components/gallery/gallery.go)（截图位于 `docs/references/beautifului/verification/foundation-{light,dark}-{normal,narrow}.png`）
- 业务组件 Gallery 源码：[`internal/business/components/gallery/gallery.go`](../../internal/business/components/gallery/gallery.go)（截图位于 `docs/references/beautifului/verification/business-{light,dark}-{normal,narrow}.png`）
