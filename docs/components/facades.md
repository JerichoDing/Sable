# 页面装配：三个入口

| 页面导入 | 用途 | 不归它管 |
|---|---|---|
| `mygo-pilot/internal/components`（`components`） | MyGo 基础控件、音效、动效和表面，例如 `MenuItem`、`Checkbox`、`StylePopoverPanel`、`ListRowsSkeleton` | 项目、会话、RPC 和持久化 |
| `mygo-pilot/internal/business/components`（`bizcomponents`） | 17 个受控业务展示组件，例如 `Approval`、`Thinking`、`PromptBar`、`TurnRail`；每个构造器使用同名前缀的 `Props` / `Model` | 自行加载业务数据、调用 Store、推断权限 |
| `mygo-pilot/internal/business`（`business`） | 不依赖渲染器的 `state` 状态机与 `chatcore` / `workspace` / `teamcore` 规则和投影 | 绘制、焦点、线程调度、执行 Agent |

门面提供类型别名和类型安全的函数转发，不保存第二份状态，也不用可被重写的包级函数变量。基础/业务组件子包仍是实现与 Gallery 独立测试的位置；页面使用门面。`internal/uimotion` 保留旧调用签名，转发到基础组件的动效实现，不再有自己的计时和动画状态。

## 页面、任务和草稿

- 一个 App 或 Chat 实例拥有自己的控制器。界面在主线程调用 `StartLoad(scope)`，只把票据和不可变请求参数交给后台任务；在主线程调用 `FinishSuccess` / `FinishError`。返回 `false` 表示任务已经过期，**不得再修改草稿、错误、焦点或当前页面**。切项目时 `EnsureScope`；切换时即使没有发起新请求也须使旧任务失效。
- 同一作用域刷新失败，`AsyncResource` 保留最近成功的 `Data`，错误与空列表不是同一种状态。读列表和写表单使用不同的票据，不以一次读完成来解除写操作的锁。
- `DraftForm.Open` 建立基线；`Start` 校验并捕获提交时的值。失败保留草稿，成功仅确认当初提交的值。用户在途中作的新编辑仍是脏的。`Discard` 或重新 `Open` 会作废旧提交。状态机不自行重试请求。
- `RouteHistory` 仅保存展示快照。浏览器式导航用 `Back/Forward`；团队子页回到父页用 `DiscardTop`，避免保存已关闭表单作为前进项。设置跳转使用独立的父链，`Parents/Restore` 复制栈，Epoch 不随返回而倒退。
- `DirectoryIndex` 在单次查询中规范化文本；`SearchCoordinator` 保持来源分组顺序，在组内按标题完全匹配、前缀、包含、次要字段排序，同级保留输入顺序。只呈现实有路由和当前允许的操作，不创建会话或执行搜索结果中的指令。

## 接线示例

```go
// 源数据与能否确认由宿主决定；Busy 或 CanConfirm=false 时按钮不会放行。
bizcomponents.Approval(c, bizcomponents.ApprovalProps{
    Model: bizcomponents.ApprovalModel{
        Kind: bizcomponents.ApprovalKindAuthorization,
        Title: title, Busy: busy, CanConfirm: canConfirm,
    },
    OnConfirm: allow, OnReject: deny,
})
```

各控件的 default / hover / press / focus / selected / disabled 与减少动效矩阵仍以[各组件文档](README.md)为准；门面不另定义一份。

## 如何复核页面接线

| 修改的位置 | 要验证的行为 | 可直接运行的回归用例 |
|---|---|---|
| 门面与导入 | 页面不绕过三入口，也不直接引用旧 `uimotion`；业务规则不经间接依赖拉入渲染器 | `TestPagesUseFacades`、`TestBusinessFacadeIsHeadless`；两侧 Gallery 的 `TestFoundationImportBoundary`、`TestBusinessComponentsImportBoundary` |
| 复制、浮层与分组菜单 | 减少动效后再开启不会重播已打开的浮层；方向键能从核心工作区进入扩展工具台，关闭后回焦 | `TestRestoringMotionDoesNotReplayAlreadyMountedPopup`、`TestSidebarWorkspaceMenuKeyboardCrossesGroups` |
| 工作区、表单与返回 | A→B→A 后旧回包不能覆盖当前页面；失败保留草稿；返回设置不会复活已丢弃的表单 | `TestPlanningWorkspaceSwitchFencesMemoryPlanningReviewABA`、`TestChannelsAndMCPRejectWorkspaceABACompletions`、`TestPlanningFailedCreateRetainsDraftAndCachedLists`、`TestSettingsReturnDoesNotReviveDiscardedSourceDraft` |
| 委派全文 | `business.DelegationResults` 区分失败、加载中和成功的空文本。即使两次会话切换之间没有绘制，旧请求也不能锁住或写入新看板 | `TestDelegationFullManagedSelectionABABetweenFrames`、`TestDelegationFullSessionABAAndRetry`、`TestDelegationResultsRejectOtherOwnersAndRetriedTickets` |
| 聊天输入与权限 | IME 组合时不确认 `@` 候选；组合态 Escape 不关闭设置；关闭权限弹层按拒绝处理 | `TestComposerMentionDuringIME`、`TestSettingsSearchCompositionKeepsDialogOpen`、`TestPermissionFlow`（检查 Escape 和遮罩点击回送的 RPC） |
| 托盘与隐藏会话 | 后台会话仍计入徽标；读取受管会话时不为每帧复制列表。分别测真实 App 调用和纯领域聚合，不用聚合的数字代替整窗内存 | `TestTrayManagedRunsClearOnlyTransientCompletion`、`TestTrayManagedAggregationAllocations`、`TestTraySessionFoldDoesNotAllocate` |

从仓库根目录运行；成品 sidecar 集成测试使用临时 HOME、合成项目、隔离凭据存储及已有测试包的签名二进制（通过 `MYGO_PI_SIDECAR` 指定，`MYGO_PI_EXPECT_SDK_VERSION` 锁定预期版本），不使用生产数据。

```sh
go build ./... && go vet ./internal/...
go test -count=5 ./internal/business/... ./internal/components/... ./internal/theme/... ./internal/uimotion/...
go test -count=5 ./internal/app ./internal/chat
go test -count=1 ./internal/...
git diff --check HEAD
```
