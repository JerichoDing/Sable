# Cindy 交互 PRD 原生验收

2026-12-02。在正式仓库的 Go / MyGo 窗口执行。参考稿中的账号、模型、回复、费用和转写示例均未用作产品数据。下表记录本机验证范围，旧版基础操作 1–20 的证据见[基础操作核对](cindy-prd-audit.md)。

## 开发前的核对

| 范围 | 已有实现 | 本次补齐 |
|---|---|---|
| 会话 | 独立会话对象、草稿、富文本输入、附件与引用、Pi SDK 流式事件、归档及接受发送后恢复 | 首页项目选择、多目录创建、首次发送布局、明确的发送阻断、失效模型保留 |
| 运行与历史 | 会话目录、模型 RPC、停止、按会话和运行 ID 接收事件 | 下一轮模型、迟到事件过滤、鉴权恢复、重试旧消息与新草稿隔离、重试回放与历史诊断 |
| 文件与规划 | 真实目录、Markdown、SQLite 任务、按 ID 编辑 | 跨项目目录引用、窄窗列表与预览切换、四种任务筛选、状态撤销和编辑保护 |
| 设置与视觉 | 主题、原生控件、模型和连接器编辑器、侧栏、搜索 | 居中设置、独立外观分类、右侧模型抽屉、叠层保护、中性灰焦点、8px 矩形、无槽位滚动、覆盖导航 |
| P1 | 真实服务商目录、Pi 权限和工具、Git、可选本地集成 | 最近使用与收藏、隐藏、真实仓库导入、上下文用量、缺少服务时的原因和操作 |

## 主流程与验收结果

表中的“原生端到端”指 **TestCindyProjectRunRecoveryRealSDK**。这个测试从侧栏新建会话，通过系统目录选择器适配器注入两个真实临时目录，选择或创建项目，操作输入框并发送。它连接编译后的 sidecar 和真实 Pi SDK，HTTP 服务在本机提供确定的成功流及 401 错误。测试还从 SDK 重读历史，检查用户条目、失败尝试的 ID 和模型。归档、停止、权限、队列等另有独立端到端流程。

| 编号 | 测试或操作 | 实际结果 |
|---|---|---|
| A01 | TestComposerInvalidModelAndEmptyQuoteBlockBothInputs、TestComposerRequiresTextWithAttachment、TestChatIMEInput | 空白、仅引用或仅附件均无法发送。输入法组合确认保留在编辑器。 |
| A02 | TestComposerInvalidModelAndEmptyQuoteBlockBothInputs | 移除当前模型后，按钮和 Enter 同时阻断，原名称、正文、引用仍在。 |
| A03 | TestModelSelectorEmptyAndRefresh、原生端到端、TestPiSDKChatUI | 新配模型可选。有效的首次发送生成一条用户消息，成功路径可读取回复和会话标题。 |
| A04 | TestManagerSwitchPreservesBackgroundOutputDraftAndApprovals、TestWorkspaceContextReadStaysWithItsDraftWhenSwitching、TestTranscriptReadingPositionSurvivesSwitchAndStream、TestModelChangeKeepsReferenceAndSelectionWithDraft | 会话切换后草稿、附件、配置及原阅读位置由各自会话恢复。后台流式块只更新所属列表。 |
| A05 | TestProjectPickerUnavailableAndEmpty | 空目录显示“暂无项目”。损坏设置文件后显示读取失败及重试，恢复存储后能重新列举。 |
| A06 | TestProjectFormIsolationAndDirectoryPromotion、TestCindyResponsiveSettingsAndProjectActions、原生端到端 | 继续编辑保留名称和所选目录，确认放弃关闭项目表单。项目绑定保留发起者的草稿与 ID。 |
| A07 | TestProjectDirectoryRulesAndRecovery | 空白、路径分隔符、控制字符、超过 80 字均被阻止，合法名称更新自动目标路径。 |
| A08 | TestProjectFormIsolationAndDirectoryPromotion | 用户命名后选择现有目录，取消更换仍保留该路径和原名。 |
| A09 | TestProjectFormIsolationAndDirectoryPromotion、TestProjectDirectoryRulesAndRecovery | 重复选择被去重，父子目录重叠和不可访问路径给出原因。不可访问用已消失的真实目录验证。 |
| A10 | TestProjectFormIsolationAndDirectoryPromotion | 移除主目录后第一剩余目录升为主目录，清空后恢复自动路径。 |
| A11 | 原生端到端、TestProjectPickerUnavailableAndEmpty | 成功只发布一个项目，归属原会话。写入失败保留字段，并清理本次新建的空目录。侧车拒绝目标绑定时，连续提交也会撤销登记，保留原会话和草稿。 |
| A12 | TestProjectDirectoryRulesAndRecovery、TestRepositoryImportUsesGitAndCleansCancellation | 自动路径被占用时不覆盖。已绑定的主目录返回已有项目入口。Git 导入也拒绝覆盖既存目标。 |
| A13 | TestModelSelectorEmptyAndRefresh、TestModelSelectorSearchAndKeyboard、TestUIAuditModelStatusSyncToBothChats | 无模型、查询无匹配和目录读取失败各有反馈，可配置、清除搜索或重试。 |
| A14 | 原生端到端 | 第一个 HTTP 请求仍发给 First。等待时选择 Second，下一次请求才使用 Second。 |
| A15 | TestModelSelectorEmptyAndRefresh、TestProviderSelectionPreservesUnavailableDefaultAndSearchFilters | 配置或目录移除后保留原选择并阻止发送，不自动选择同名的另一供应商。 |
| A16 | TestModelSelectorTurnChoicesUseResolvedSession、TestRetryDelayAndIncompatibleEffort | 只显示当前 SDK 模型适用的档位，真实请求参数匹配选择。固定档模型不沿用上一模型的推理或速度参数。有多个档位且缺少默认档时，发送要求先选择。 |
| A17 | 原生端到端、TestTranscriptReadingPositionSurvivesSwitchAndStream、TestLongSessionStress50KBStreamConcurrentFailedToolsAndConsecutiveApprovals | 等待、增量输出和完成均来自事件。离底超过 120px 时出现“回到最新”，切回会话后阅读位置稳定。 |
| A18 | TestLateFailureAndStopStayWithOriginatingRun、TestHostRealSDKCancellationAndDisconnect | 连续停止仅发送一次 abort，保留已输出部分，终态后注入旧运行的输出无效。 |
| A19 | TestLateFailureAndStopStayWithOriginatingRun、TestManagerSwitchPreservesBackgroundOutputDraftAndApprovals | A 在后台失败只改变 A 的历史和状态，B 的草稿、消息及操作提示保持独立。 |
| A20 | 原生端到端、TestProviderRefreshCannotRetryKnownInvalidCredentials | 真实 HTTP 401 显示鉴权原因和模型配置入口。渲染、原生测试剪贴板及 SDK 回放均未包含哨兵凭据。单纯刷新模型清单不能清除已知鉴权失败。 |
| A21 | TestRetryEarlierAutomationRetainsSourceAndDismissal | 关闭提示保留历史失败，再次失败产生新提示，仍指向原消息。 |
| A22 | TestRetryEarlierAutomationRetainsSourceAndDismissal、原生端到端 | 连点重试只形成一次尝试，新草稿未提交或清空。重读历史仍只有一条原始用户消息。 |
| A23 | 原生端到端 | 改模型重试先确认，取消无请求。确认后第二个服务商模型收到一次原文，保留此前的 401。 |
| A24 | TestRetryEarlierAutomationRetainsSourceAndDismissal | 可展开和收起全文。手动重试保留触发消息及来源名称，使用原会话的 prompt 路径，不调用调度器。 |
| A25 | TestSendingArchivedSessionRestoresOnlyAfterAcceptedPrompt、TestProjectArchiveFilterRealSidecar | 校验失败或请求未接受时仍归档。接受发送后恢复活跃，同一会话历史保留。 |
| A26 | TestPlanningDraftProtectionAndShortcut、TestTeamBotFormEscapeKeepsDraftAndCopyParent、TestTeamGroupFormEscapeKeepsMembershipDraft、TestProviderDrawerKeepsIMECompositionAndDiscardsKeyOnCancel、TestConnectorEditorKeepsIMECompositionInEachPresentation、TestCindyResponsiveSettingsAndProjectActions | Escape 处理当前层，输入法候选先关闭。继续编辑保留字段，放弃只关闭编辑层。团队编辑还可选择暂存并返回。模态期间导航快捷键不能绕过保护。 |
| A27 | TestCindyResponsiveSettingsAndProjectActions、TestModelSelectorNarrowWindowInsets、原生端到端 | 850、600、375px 及 375×360 低窗口下实测设置、抽屉、项目操作区边界。375px 的失败详情与输入框同时可用。 |
| A28 | TestModelLibraryCategoryAndHiddenAvailability、TestProjectFormIsolationAndDirectoryPromotion、TestRepositoryImportUsesGitAndCleansCancellation | 分类和搜索作用于隐藏计数，隐藏模型仍可选择。仓库/本地草稿独立。真实 Git 经隔离 HTTPS 仓库克隆，取消时清理临时目录。 |
| A29 | TestComposerVoiceAndUsageWithoutData | **不可用分支通过。** 麦克风禁用并说明缺少转写服务，草稿保留。Pi 未提供用量时显示“暂无数据”。录音、取消录音与转写成功依赖尚未接入的语音服务。 |

## 全局 UI

| 编号 | 测试或操作 | 实际结果 |
|---|---|---|
| U01 | TestNativeRectanglesFocusAndScrollbars；查看侧栏、设置及模型抽屉截图 | 常用矩形 token 统一 8px，当前侧栏行有圆角矩形选中底，状态点、头像和开关保留语义形状。 |
| U02 | TestNativeRectanglesFocusAndScrollbars、TestCindyFiltersKeepKeyboardFocusAndTargetSize | 明暗主题和自定义强调色下仍使用中性灰焦点，键盘切换筛选并重绘后焦点跟随选中项。 |
| U03 | TestNativeRectanglesFocusAndScrollbars、TestTranscriptReadingPositionSurvivesSwitchAndStream、TestDSChromeLongToolsMenuScrollsToTail | 隐藏两个轴及各交互态的滚动条。长会话滚轮和长菜单键盘可达末尾。触摸屏真机手势未实测。 |
| U04 | TestCindyResponsiveSettingsAndProjectActions、TestChatMainResizeKeepsTranscriptAndComposerBounds、TestWorkspaceNavigationShortcutsRespectModals | 桌面默认侧栏 264px，阅读列上限 800px。设置最大 1040×760、分类栏 220、抽屉 480。≤850 使用覆盖导航，≤600 使用分类选择框和 12px 外边距。 |
| U05 | TestCindyFiltersKeepKeyboardFocusAndTargetSize、TestSidebarSessionArchiveConfirmation、TestPlanningTodoDeleteConfirmationAndBusy、原生端到端 | 桌面/粗指针筛选按 36/44px 布局，标题按 24/22px。重试及归档为常规确认，删除和放弃修改为危险操作。 |

## 复现与证据

2026-12-02 在 macOS 上验证通过：`go build ./...` 构建成功，`go test ./internal/...` 全部通过，`scripts/e2e.sh` 的 32 条流程全部通过。受影响的原生交互回归连续运行五次通过。Sidecar TypeScript 类型检查通过，Bun 测试 539 项通过、0 项失败。

在正式仓库根目录执行。SDK 场景由端到端脚本登记，缺失或跳过会使脚本失败。

```sh
go build ./...
go test ./internal/...
SABLE_WORKFLOW_SCREENSHOTS="$PWD/docs/references/cindy-workflow" scripts/e2e.sh
SABLE_WORKFLOW_SCREENSHOTS="$PWD/docs/references/cindy-workflow" go test -count=5 ./internal/app -run TestCindyResponsiveSettingsAndProjectActions
```

原生窗口渲染样本：[新会话输入框](references/cindy-workflow/light-new-composer.png)、[双目录表单](references/cindy-workflow/light-project-form.png)、[首页与草稿](references/cindy-workflow/light-project.png)、[正常完成](references/cindy-workflow/light-completed.png)、[深色鉴权失败](references/cindy-workflow/dark-recovery.png)、[375px 失败详情](references/cindy-workflow/narrow-recovery.png)、[375×360 设置](references/cindy-workflow/narrow-settings.png)、[深色模型抽屉](references/cindy-workflow/dark-model-drawer.png)。

### 输入框与会话浏览器复核

- `TestComposerWelcomeAndConversationToolbars` 在 280、375、900 DIP 宽度和明暗主题下核对编辑区、底部操作和会话用量栏。新会话最低 152 DIP，对话中最低 104 DIP。输入区切换及添加附件后草稿与焦点均保留。
- `TestPressAndReleasePaintImmediately`、`TestKeyboardActivationPaintsNewSelectionImmediately` 验证按压和键盘激活的反馈在当帧绘制。编辑器焦点使用整张输入卡的中性灰外框。
- 在独立 macOS 测试窗口，从「设置 → 浏览器」输入本机服务地址，观察到 WKWebView 加载首页，点击页内链接进入第二页，使用后退返回首页。窗口缩至 600×620 后仍显示同一网页。[桌面实机截图](references/cindy-workflow/browser-workspace-macos.png) · [窄窗实机截图](references/cindy-workflow/browser-narrow-macos.png)
- 在 macOS 通过受管浏览器的 `new_tab` 打开百度首页。修复前，后台视口为 0×0，自动聚焦后横向偏移 43、纵向偏移 209。修复后初始视口为 520×568，展开面板后为 519×574，两次滚动偏移均为零。未接管时首页标识和搜索框完整可见。窗口隐藏时，本机测试页也在脚本执行之初读到了非零视口。[百度首页与侧栏展开按钮实机截图](references/cindy-workflow/browser-agent-viewport-macos.png)
- `TestSidebarRestoreClearsTrafficLightsInRailAndNarrowHeader` 核对展开入口与窗口按钮的间距和窄窗抽屉。 `TestBrowserInitialLayoutWaitsForEachPageBeforeNavigation` 验证每个新标签先完成布局再导航。 `TestBrowserReadOnlyPageKeepsContrastAndTakesOverOnClick` 对比接管前后的原生页面区域并验证首次点击接管。
- `TestSettingsBrowserDelayedCreationKeepsFirstNavigation` 覆盖启动失败后的原地址重试和关闭后迟到的创建结果。`TestBrowserAddressSearchRedirectDraftAndExternalHandoff` 使用测试宿主核对搜索、地址全选、新草稿保护、默认浏览器收到的 URL 和打开失败的反馈。
- `TestDetailBrowserActiveTabRevealedAndAdjacentAfterClose` 覆盖多标签、缩窄、收起重开及关闭后的焦点。`TestBrowserPresentationKeepsSettingsAndOtherConversation` 验证后台网页呈现时保留当前设置和会话。

## 外部能力与验证边界

- 麦克风尚无转写后端，界面提供明确原因。飞书 IM 尚无接收消息及绑定 Bot 的网关，设置页展示状态，并可检测已有 CLI 工具。
- 测试使用真实 Pi SDK、Git 和 SQLite。线上模型计费、真实供应商凭据、私有仓库 SSH 身份、第三方 OAuth 浏览器登录均需实际账号。正式产品从服务读取模型及授权状态。
- 截图来自 macOS 上 MyGo 的原生视图测试渲染器。系统目录选择器由适配器返回隔离目录；实体触屏、系统 TCC 授权弹窗、Windows 和 Linux 桌面外壳未做真机验收。

## 浮动预览与每轮执行记录

- macOS 电脑控制浮窗从主窗口所在显示器的工作区右上角出现。实机拖动标题后，窗口左上角从 (1136, 54) 移至 (1041, 117)。紧急停止按钮由 `TestUIComputerOnboardingAndHUDStops` 验证。
- 安静模式浏览器预览从聊天区右上角出现。实机用本地网页验证了标题拖动。`TestFloatingPreviewDragBoundsAndControls` 验证拖动后刷新、点击缩略图、展开面板、隐藏以及缩窄窗口时的可见边界。
- 每个用户轮次只有一个思考与工具记录入口。macOS 隔离实例回放两个工具步骤，初始只见汇总、失败数和助手正文，点击后两段思考及对应工具均可查看。见[收起截图](references/cindy-workflow/turn-trace-collapsed-macos.png)和[展开截图](references/cindy-workflow/turn-trace-expanded-macos.png)。`TestTurnTraceGroupsReplayAndStreamingSteps` 同时覆盖后续流式步骤、第二轮独立折叠、单工具详情、消息链接和显示偏好。
