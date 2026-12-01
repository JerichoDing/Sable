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

图片上下文的名称与文本附件一样随真实会话持久化：普通发送和插队发送均在实时消息与历史回放中保留名称，团队范围的历史读取也会脱敏。真实 SDK 与回放覆盖分别见 `native image prompt survives the real SDK and session history`、`steered text attachment follows the delivered SDK message` 和 `TestPiSDKChatUI`。

消息菜单的分享入口提供真实消息预览及复制原文，复制失败可重试。原型的入口文案为“分享为图片”，但原型本身仅提供预览；当前应用尚不生成分享图片，因此入口称为“分享预览”。`TestMessageShareCopiesSelectedTextAndReportsFailure` 覆盖复制与失败状态。

会话回复头部显示静态角色头像、真实 Bot 名称和消息时间，长回复仅在首个分块显示一次；助手正文默认平铺，用户可选择气泡，流式完成不会替换 Markdown 内容。正文和单会话输入区共用紧凑的居中列宽。`TestAssistantHeadingTracksRealBotAndMessageTime`、`TestAssistantHeadingAppearsOnceForSplitReply`、`TestChatMainResizeKeepsTranscriptAndComposerBounds` 和 `TestStreamingMarkdownSelectionSurvivesCompletion` 覆盖身份、分块、布局与输入选择。

排队发送和历史回放会保留附件的工作区选择身份；发送未被接受而恢复草稿后，再打开上下文选择器仍能识别已选文件，并按实际内容计算附件预算。`TestPresentationRestoresWorkspaceSelectionAndAttachmentBudget` 和真实 SDK 的主流程覆盖这些数据。

会话移动只修改所属项目分组，不改变 Pi 的工作目录；上下文选择器始终显示实际读取目录，在分组和目录不同时明确说明，文件引用候选也标出实际目录。`TestMovedSessionContextUsesOriginalWorkingDirectory` 使用两个含同名文件的项目验证移动后的草稿和选中文件内容。

规划任务抽屉和日程弹窗打开时聚焦标题；标题、备注及时间字段在输入法组合期间将 Escape 留给输入法。`TestPlanningEditorsKeepIMECompositionInsideForm` 覆盖各字段的组合取消和随后关闭表单。

输入 `@` 时的文件候选在每次打开或返回会话时异步读取真实工作区，支持深层文件、删除后刷新及读取失败重试；加载期间 Bot 候选仍可使用。`TestMentionFilesRefreshAfterWorkspaceChanges`、`TestMentionFilesShowErrorAndRetryWithoutLosingDraft` 和 `TestMentionFilesRefreshAsynchronouslyAcrossSessionSwitch` 覆盖这些状态。

会话重命名或移动提交后，即使菜单已关闭或被另一操作接替，失败仍会显示且不会被误判为连接故障，晚到结果不会关闭新菜单；项目会话置顶成功也会更新所属侧栏。应用中的后台失败以可关闭的提示显示在当前页面，独立 Chat 使用输入区提示。对应回归为 `TestRenameSessionReportsFailureAfterMenuDismissal`、`TestMoveSessionReportsFailureAfterMenuDismissal`、`TestSidebarActionFailureRemainsVisibleOnOtherPages`、`TestActionFailureVisibleWithSettingsAndCollapsedSidebar` 和 `TestProjectArchiveFilterRealSidecar`。

搜索或新建会话需要切换侧栏筛选时，即使设置文件无法保存，也会在当前窗口显示目标会话并单独提示设置写入失败。`TestSidebarSearchRevealsSessionWhenSettingsCannotBeSaved` 覆盖活跃和归档两个方向，`TestNewSessionRemainsVisibleWhenFilterCannotBeSaved` 覆盖按钮和快捷键入口。

侧栏添加项目使用真实的系统目录选择器；选择器报错或选中的目录已失效时提示原因并保留当前项目，取消不改变状态。项目折叠按钮的无障碍名称随展开状态变化。`TestSidebarProjectPickerReportsErrorsAndPreservesCurrentProject` 和 `TestSidebarProjectDisclosureKeepsSelection` 覆盖这些行为。

回顾页对已载入会话目录的记录显示真实会话名称，选择和查看操作使用名称并附带会话 ID 供无障碍识别；目录中尚无对应记录时保留真实 ID，不猜测名称。`TestReviewUsesRealSessionTitleAndAccessibleActions` 覆盖选择、证据展开与焦点返回。

文件页与会话文件预览共用原位刷新入口，读取失败后可重试；切换文件后的迟到结果不会替换新的选择。`TestFilePreviewRefreshAndRetry` 和 `TestFilePreviewLateRefreshDoesNotReplaceNewSelection` 覆盖修改、删除恢复及异步顺序。

规划任务和回顾列表分别区分首次加载、加载失败、真实空列表与筛选无结果；回顾分页失效时提示返回上一页。规划的手动刷新会清除上次错误并重新读取。`TestPlanningListDistinguishesLoadingFailureAndEmptyFilters` 和 `TestReviewListDistinguishesLoadingFailureAndDateFilter` 覆盖状态与重试入口。

Bot 和群聊的创建、编辑、复制、删除或归档写入成功后，即使团队列表刷新失败也会结束对应表单并明确提示刷新失败，避免误将已保存的操作再次提交。`TestTeamSavedFormCompletesWhenRosterRefreshFails` 覆盖真实数据库写入、刷新失败、重新读取及写入失败的区别。

提交团队表单后切离页面会暂存草稿；写入成功只清理对应 Bot 或群聊的暂存草稿，不关闭后来打开的其他表单。写入失败保留草稿，离开团队页后仍能看到操作错误。`TestTeamSavedFormClearsOnlyItsSuspendedDraft` 和 `TestTeamFailedSaveKeepsSuspendedGroupDraft` 覆盖这些异步顺序。

跨团队切换后，Bot、群聊及副本操作按原团队和表单身份处理迟到结果；写入已完成但刷新失败时仍清理对应已保存草稿并在当前页面提示。`TestTeamSaveAfterSwitchDoesNotReplaceOtherTeamForm`、`TestTeamCopyAfterSwitchKeepsNewCopyDraft` 和 `TestTeamCommittedWriteAfterSwitchFinishesDespiteRefreshFailure` 覆盖这些情况。

附加的 Bot 侧栏样式与收起头像由 `TestSidebarBotDisplayAndCollapsedAvatars` 和 `TestSidebarBotIconsWrapAtMinimumWidth` 覆盖。界面回归使用 MyGo Tester；部分明暗主题和窄窗口已离屏检查，不能证明原生窗口视觉、系统中文输入法、VoiceOver 或系统文件选择器的体验。原型与真实原生应用的逐项实机对照尚未完成，不能据此宣称 20 项整体验收通过。

项目 Bot 引用保存会在同一数据库事务内比较编辑时的原始引用，防止另一个窗口或较晚完成的旧操作覆盖新选择；冲突时提示重新读取，后台失败不会静默消失。`TestProjectBotReferencesRejectStaleReplacement`、`TestProjectBotPickerRejectsExternalChangeAndReloads` 和 `TestProjectBotSaveCompletesAfterLeavingAndReturning` 覆盖并发、重试及切换项目后的结果。

尚未创建团队时，项目页说明前置条件并可直接进入团队创建；团队读取失败可重试，服务不可用时不会沿用旧 Bot 引用。团队刷新期间禁止提交引用和新建会话，同时保留未提交的选择。`TestProjectWithoutTeamOffersTeamCreation` 覆盖从项目创建团队并引用 Main，`TestProjectTeamReadErrorCanRetry`、`TestProjectTeamUnavailableClearsStaleReferencesAndRecovers` 和 `TestProjectPickerKeepsDraftWhileTeamIsRefreshing` 覆盖恢复边界。

项目页及侧栏的后台任务绑定发起时的团队服务；服务变化后不会把旧结果写入当前页面，已发出的保存仍由原服务处理。创建或打开项目会话失败时，即使用户已切换页面也会收到操作提示。`TestProjectReadRejectsReplacedTeamService`、`TestProjectSaveSettlesWhenTeamServiceChanges`、`TestProjectSidebarRejectsReplacedTeamService` 和 `TestProjectSessionFailureAfterNavigationIsVisible` 覆盖这些情况。

文件搜索遇到不可读取的项目时，侧栏和完整搜索均可原位重试；扫描期间保留当前搜索词、焦点和已找到的部分结果。
新的搜索或结果选择会取消旧文件结果的待完成打开；隐藏 Bot 和归档群聊在搜索中标明状态。`TestNewSearchCancelsPendingFileOpen`、`TestPendingFileOpenSurvivesItsSearchClosing` 和 `TestSearchMarksHiddenBotsAndArchivedGroups` 覆盖这些边界。

群聊消息空态，以及群详情预览的消息、目标和交接空态，使用图标、标题和真实状态说明；实际消息写入后会移除空态。项目会话读取错误与重试入口保持紧凑并适应窄窗口。`TestTeamGroupMessageUIQueuesOnceKeepsDraftAndReloads`、`TestGroupInlinePreviewUsesStoredMessagesAndGoal` 和 `TestProjectStatusErrorKeepsRetryCompact` 覆盖数据与布局边界；这些 MyGo 离屏检查不替代原生窗口验收。

群聊目录区分真实空列表与搜索无结果，不绘制空白列表卡片；群聊搜索的输入法组合期间 Escape 不会折叠已展开的群聊。`TestGroupListDistinguishesEmptyFromSearchNoResults` 和 `TestGroupSearchIMEKeepsExpandedGroupAndFocus` 覆盖这些状态。

团队状态变化后，已展开的群聊预览会重新读取消息、目标和交接，并保留当前标签；读取期间发生更新或团队服务变化时会丢弃过期结果。团队列表仅在成功读取为空后显示创建引导，加载或失败不会误显示为空。`TestGroupInlinePreviewRefreshesAfterTeamChanges`、`TestGroupInlinePreviewReloadsAfterChangeDuringRead`、`TestGroupInlinePreviewRejectsReplacedService`、`TestTeamHubWaitsForRealEmptyState` 和 `TestTeamHubDoesNotPresentReadFailureAsEmpty` 覆盖这些状态。

模型服务商抽屉在同一次编辑中按厂商保留未保存的地址、密钥和模型选择；切换时隔离请求，关闭抽屉清除未保存密钥。`TestProviderDrawerRetainsIsolatedDraftsAcrossVendorSwitches` 覆盖预设、自定义厂商及晚到的检查结果。

服务商保存成功后关闭抽屉，并在 sidecar 返回该配置时展开其详情；取消添加后焦点回到添加入口。自定义服务商保存也清除本次编辑的其他未保存密钥，旧保存结果不会关闭新打开的同内容表单。相关边界由 `TestCustomProviderSaveClosesEditorAndClearsDrafts`、`TestModelProviderAddCancelAndBusySelection` 和 `TestProviderSaveDoesNotDismissIdenticalNewEditor` 覆盖。

连接器的 popover、命令 drawer、OAuth 弹窗，以及模型服务商 drawer，在输入法组合期间不会因 Escape 提前关闭；组合结束后的 Escape 回到原入口。连接器草稿保留，服务商未保存密钥按取消语义清除。`TestConnectorEditorKeepsIMECompositionInEachPresentation` 和 `TestProviderDrawerKeepsIMECompositionAndDiscardsKeyOnCancel` 使用 MyGo 的组合输入模拟覆盖这些行为。

首次保存自定义服务商时，如果尚无默认模型，会从 sidecar 返回的可用模型中选择该服务商的第一个模型；已有默认选择不会被替换。新增及编辑服务商时焦点进入首个配置控件，切换服务商时焦点随表单变化。`TestCustomProviderSaveSelectsFirstModelOnlyWhenNeeded` 和 `TestProviderOverviewExpandsAndConfirmsRemovalAtEntry` 覆盖这些交互。

记忆页按工作区保留编辑草稿和进行中的保存；切回时仍以编辑开始时的版本检测外部修改。`TestMemoryWorkspaceDraftAndPendingSaveStayWithTheirOwner`、`TestMemoryWorkspaceRestoresDraftWhileSaveIsPending` 和 `TestMemoryWorkspaceDraftKeepsOriginalRevision` 覆盖切换、后台完成与版本冲突。新建记忆的草稿也按工作区隔离，真实 Sidecar 创建与归档由 `TestMemoryCreateAndArchiveRealSidecar` 覆盖。

记忆存在冲突时，保存快捷键不会静默覆盖远端版本，须使用明确的覆盖操作；恢复历史版本会在替换未保存草稿前就地确认，未解决冲突时不可恢复。相关交互由 `TestMemoryConflictingSaveRequiresExplicitOverwrite`、`TestMemoryRestoreVersionConfirmsReplacingDraft` 和 `TestMemoryRestoreVersionWaitsForConflictResolution` 覆盖。

后台记忆更新按项目或全局范围通知已缓存的编辑器：干净的编辑器在返回工作区时重新读取，草稿和历史预览保留并提示版本变化；保存期间收到更新也会在操作结束后处理。`TestMemoryChangeRefreshesInactiveWorkspaceWithoutLosingDraft`、`TestGlobalMemoryChangeReachesEveryWorkspaceEditor`、`TestMemoryChangeDuringSaveRechecksAfterCompletion` 和 `TestMemoryChangeDuringSaveKeepsNewerEdit` 覆盖这些边界。

用户消息现可在操作按钮旁编辑；保存更新 Pi 的后续模型上下文，保留引用和附件，不重新生成已有回复。编辑使用原始文本检测并发修改，写入中断后在会话恢复或下次发送前补齐上下文投影；项目 Bot 通过 Host 校验会话权限，只读历史也可保存。`TestMessageEditCancelFailureAndSave`、`TestMessageLinkReadOnlyRealSidecar`、`TestProjectBotRealSDKUsesSeparateProjectContexts` 及 sidecar 的 `message-edit.test.ts` 覆盖交互、持久化、权限和恢复。模型上下文按 Pi 分支生效，已有回复仍反映编辑前的输入。

消息编辑在意图已记录、上下文写入中断后，重试相同内容会先恢复并成功完成，而不同内容仍会触发并发冲突。编辑或删除在关闭浮层、切换会话后失败时，通过操作提示显示，不冒充连接故障；超出 64 KiB 的编辑在提交前提示。对应 `TestMessageEditFailureRemainsVisibleAfterNavigation`、`TestMessageDeleteFailureRemainsVisibleAfterNavigation`、`TestMessageEditRejectsOversizedUTF8WithoutSending` 与 sidecar 的恢复测试。

设置中的消息渠道页按原型展示飞书入口，但明确标明消息接收和 Bot 绑定尚未实现；现有飞书 CLI 作为独立的工作区工具显示其真实探测状态和启用开关，不把它视作消息渠道。CLI 状态按工作区及连接代次隔离，切回时会在旧写入完成后重新读取。`TestIMSettingsDistinguishesChannelFromRealWorkspaceCLI`、`TestCLIIntegrationsRejectStaleWorkspaceResults` 和 `TestCLIWriteReconcilesAfterReturningToWorkspace` 覆盖这些边界。
