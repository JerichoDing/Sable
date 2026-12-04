# Recommendation Card（业务组件 #08）

## 目的、适用场景与边界

实现 Beautiful UI 的 **Recommendation Card**：展示一条主建议、可选的真实置信度标签（仅在调用方传入真实文本时展示，**绝不编造分数**）、可展开备选方案切换抽屉，以及接受/忽略/重试回调。

- **适用**：后端明确提供结构化推荐项与备选方案的辅助决策场景。
- **不适用**：无结构化建议来源的普通文本对话（不可用正则硬猜或伪造“94% 置信度”）。

[查看包定义](../../../internal/business/components/recommendation/)。

## 调用示例

[Gallery 中的实际调用](../../../internal/business/components/gallery/gallery.go)。

## 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`StatusReady`（主建议 + 可展开备选抽屉 + 接受/忽略）/ `StatusBusy`（禁用操作防重复提交）/ `StatusDone`（`Success` 勾号反馈）/ `StatusEmpty`（居中空态提示）/ `StatusError`（`Danger` 错误信息 + 可选重试）。
- **无障碍**：备选抽屉触发器带 `RoleDisclosure` + `Expanded`，所有操作支持键盘聚焦与激活。
- **音效**：展开/切换备选 `EventTick`，采用建议 `EventPulse`，忽略 `EventRelease`。

## 异步、生命周期、安全与性能边界

- 接受建议后应将 `Status` 切至 `StatusBusy` 防止重复提交；失败时切 `StatusError` 并保留 `Primary` 供重试。

## 生产接线状态、数据缺口与来源许可

- **当前状态**：**仅组件 + 离线 Fixture/Gallery + 接线契约交付（生产未挂载）**。
- **真实数据缺口**：当前 Pi sidecar 协议（Protocol v2）与后端 Store 不输出结构化建议列表与置信度字段；按项目护栏不在生产 UI 中伪造推荐或数值置信度。待后端提供真实结构化推荐事件后，可直接按上述 `Model`/`Props` 接线。
- **参考与许可**：[Beautiful UI `#recommendation-card`](https://www.beautifului.dev/#recommendation-card)（MIT License）；截图见 `docs/references/beautifului/screenshots/recommendation-card-{light,dark}.png`。

## 测试与验证命令

```bash
go test ./internal/business/components/gallery/... -count=5
```
