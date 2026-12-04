# Cindy PRD 逐项核对

对照本机 `Sable-prd/PRD-Cindy-交互细节.md` 的 20 项。下表列出当前自动化证据入口，不把测试存在等同于完整验收：测试范围以各测试实际断言为准。`scripts/e2e.sh` 最近一次通过 30 条流程，其中 `TestPiSDKChatUI` 和 `TestProjectArchiveFilterRealSidecar` 使用真实 Pi SDK、本地假模型与隔离数据，项目创建团队流程使用隔离的团队存储。最近一次 `go test ./internal/...` 通过，部分包使用 Go 测试缓存；加强隔离与断言后的 `TestListSkills` 实际运行通过。此前该测试超时的具体原因未能从日志确认。

| PRD | 交互 | 主要自动化证据 |
|---|---|---|
| 1 | 快速新建和输入焦点 | `TestSidebarNewSessionIsVisibleWhenSectionsAreCollapsed`、`TestNewSessionRevealsActiveRowFromArchiveFilter`、`TestNewSessionButtonFocusesNewComposer` |
| 2 | Bot 个人会话和项目会话隔离 | `TestSidebarBotShortcutKeepsProjectAndDirectDraftsSeparate`、`TestBotShortcutDoesNotSelectAutomationConversation`、`TestBotWelcomeLinkBeforeFirstPromptRealSidecar` |
| 3 | 项目分组、选中和展开 | `TestSidebarProjectDisclosureKeepsSelection`、`TestProjectDetailAndSessionReturn` |
| 4 | 置顶与归档取消置顶 | `TestPinnedSessionMenuAndArchive`、`TestSessionPinReturnsFocusToMovedRow`、`TestProjectArchiveFilterRealSidecar` |
| 5 | 活跃、归档、全部筛选 | `TestSidebarDisplayFilterAndPreference`、`TestSidebarFilterPreviewAndRestore`、`TestProjectArchiveFilterRealSidecar` |
| 6 | 紧凑和预览 | `TestSidebarFilterPreviewAndRestore`、`TestProjectPageShowsPreviewWithCompactSidebar`、`TestPiSDKChatUI` |
| 7 | 重命名与空名称校验 | `TestSessionRenamePopoverValidationAndSave`、`TestSessionRenameFailureAndLateCompletion`、`TestPiSDKChatUI` |
| 8 | 移动会话并保留草稿 | `TestMoveSessionPreservesDraftAndUpdatesProjectGroups`、`TestMoveSessionFailureAndLateDismissal`、`TestProjectArchiveFilterRealSidecar` |
| 9 | 归档就地确认和取消 | `TestSidebarSessionArchiveConfirmation`、`TestArchiveMenuFailureRetryAndRestore`、`TestProjectArchiveFilterRealSidecar` |
| 10 | 恢复和发送时恢复 | `TestSidebarArchivedSessionOpensComposerAndRestoresOnSend`、`TestSearchOpensConversationForSending`、`TestProjectArchiveFilterRealSidecar` |
| 11 | 搜索会话、Bot 和文件，标记归档 | `TestSidebarSearchFindsArchivedAndRevealsSelection`、`TestBotQuickSearchFindsOrdinaryAndArchivedSessions`、`TestSidebarFileResultOpensPreview`、`TestSidebarSearchShowsEmptyStateAndUpdatesResults`、`TestFileSearchRetryKeepsQueryAndPartialResults` |
| 12 | 项目详情及会话返回项目 | `TestProjectDetailAndSessionReturn`、`TestProjectHeadingLongPathFitsNarrowWindow`、`TestPiSDKChatUI` |
| 13 | 引用 Bot、取消与历史保留 | `TestProjectBotPickerAndIndependentConversation`、`TestProjectBotPickerEscapeWhileSaving`、`TestProjectPickerCanRemoveHiddenBotReference` |
| 14 | 会话草稿、上下文、标题和摘要 | `TestMoveSessionPreservesDraftAndUpdatesProjectGroups`、`TestWorkspaceContextReadStaysWithItsDraftWhenSwitching`、`TestPiSDKChatUI` |
| 15 | 多选上下文、移除和发送展示 | `TestWorkspaceContextSelectionAndSend`、`TestWorkspaceContextKeyboardSelectionExposesCheckedState`、`TestWorkspaceContextDistinguishesSameNamedFiles`、`TestWorkspaceContextWaitsForOverlappingAttachmentRead`、`TestPiSDKChatUI` |
| 16 | 引用消息并保留草稿 | `TestQuoteMessagePreservesDraftAndSurvivesSend`、`TestNarrowTopicReplyReturnsToDraft` |
| 17 | 分享、话题、链接和删除 | `TestMessageSharePreviewAndTopicValidation`、`TestTopicMessageActionsAndDraft`、`TestMessageLinkReadOnlyRealSidecar`、`TestMessageDeleteConfirmationAndFailure` |
| 18 | 模型分组、搜索和当前选择 | `TestModelSelectorSearchAndKeyboard`、`TestModelSelectorEmptyAndRefresh`、`TestModelSelectorExistingConversationIsPreserved` |
| 19 | 自动和计划模式 | `TestComposerModeKeepsConversationAndDraft`、`TestBotComposerModeAppliesToNextRun`、`TestPiSDKChatUI` |
| 20 | 发送、换行和 Escape | `TestDSChromeComposerGrowsAndSendsMultiline`、`TestComposerRequiresTextWithAttachment`、`TestComposerModeKeepsConversationAndDraft`、`TestPiSDKChatUI` |

消息菜单的分享入口提供真实消息预览及复制原文，复制失败可重试。原型的入口文案为“分享为图片”，但原型本身仅提供预览；当前应用尚不生成分享图片，因此入口称为“分享预览”。`TestMessageShareCopiesSelectedTextAndReportsFailure` 覆盖复制与失败状态。

回顾页对已载入会话目录的记录显示真实会话名称，选择和查看操作使用名称并附带会话 ID 供无障碍识别；目录中尚无对应记录时保留真实 ID，不猜测名称。`TestReviewUsesRealSessionTitleAndAccessibleActions` 覆盖选择、证据展开与焦点返回。

2026-11-30 用户要求侧栏 Bot 始终显示头像和名称，因此取消原型中的 Bot 折叠及显示样式切换；`TestSidebarBotsRemainVisible` 覆盖入口。界面回归使用 MyGo Tester；部分明暗主题和窄窗口已离屏检查，不能证明原生窗口视觉、系统中文输入法、VoiceOver 或系统文件选择器的体验。原型与真实原生应用的逐项实机对照尚未完成。

尚未创建团队时，项目页说明前置条件并可直接进入团队创建；团队读取失败可重试，服务不可用时不会沿用旧 Bot 引用。团队刷新期间禁止提交引用和新建会话，同时保留未提交的选择。`TestProjectWithoutTeamOffersTeamCreation` 覆盖从项目创建团队并引用 Main，`TestProjectTeamReadErrorCanRetry`、`TestProjectTeamUnavailableClearsStaleReferencesAndRecovers` 和 `TestProjectPickerKeepsDraftWhileTeamIsRefreshing` 覆盖恢复边界。

文件搜索遇到不可读取的项目时，侧栏和完整搜索均可原位重试；扫描期间保留当前搜索词、焦点和已找到的部分结果。

首次保存自定义服务商时，如果尚无默认模型，会从 sidecar 返回的可用模型中选择该服务商的第一个模型；已有默认选择不会被替换。新增及编辑服务商时焦点进入首个配置控件，切换服务商时焦点随表单变化。`TestCustomProviderSaveSelectsFirstModelOnlyWhenNeeded` 和 `TestProviderOverviewExpandsAndConfirmsRemovalAtEntry` 覆盖这些交互。

记忆页按工作区保留编辑草稿和进行中的保存；切回时仍以编辑开始时的版本检测外部修改。`TestMemoryWorkspaceDraftAndPendingSaveStayWithTheirOwner`、`TestMemoryWorkspaceRestoresDraftWhileSaveIsPending` 和 `TestMemoryWorkspaceDraftKeepsOriginalRevision` 覆盖切换、后台完成与版本冲突。新建记忆的草稿也按工作区隔离，真实 Sidecar 创建与归档由 `TestMemoryCreateAndArchiveRealSidecar` 覆盖。

设置中的消息渠道页按原型展示飞书入口，但明确标明消息接收和 Bot 绑定尚未实现；现有飞书 CLI 作为独立的工作区工具显示其真实探测状态和启用开关，不把它视作消息渠道。CLI 状态按工作区及连接代次隔离，切回时会在旧写入完成后重新读取。`TestIMSettingsDistinguishesChannelFromRealWorkspaceCLI`、`TestCLIIntegrationsRejectStaleWorkspaceResults` 和 `TestCLIWriteReconcilesAfterReturningToWorkspace` 覆盖这些边界。
