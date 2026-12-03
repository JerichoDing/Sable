// Package bizcomponents is the single page-facing entry point for controlled business presentation components.
// Domain decisions and state live in internal/business, not in these views.
package bizcomponents

import (
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business/components/agentscreen"
	"sable/internal/business/components/approval"
	"sable/internal/business/components/browserpreview"
	"sable/internal/business/components/calendargrid"
	"sable/internal/business/components/capabilitycard"
	"sable/internal/business/components/codeblock"
	"sable/internal/business/components/contextcards"
	"sable/internal/business/components/datetimepicker"
	"sable/internal/business/components/doceditor"
	"sable/internal/business/components/finetune"
	"sable/internal/business/components/insight"
	"sable/internal/business/components/loading"
	"sable/internal/business/components/messagequeue"
	"sable/internal/business/components/nativesyncpanel"
	"sable/internal/business/components/planningnav"
	"sable/internal/business/components/promptbar"
	"sable/internal/business/components/recommendation"
	"sable/internal/business/components/reminderlist"
	"sable/internal/business/components/search"
	"sable/internal/business/components/selection"
	"sable/internal/business/components/sidebarnav"
	"sable/internal/business/components/skilltreeeditor"
	"sable/internal/business/components/streaming"
	"sable/internal/business/components/taskrows"
	"sable/internal/business/components/thinking"
	"sable/internal/business/components/todorow"
	"sable/internal/business/components/toolchips"
	"sable/internal/business/components/turnrail"
	"sable/internal/business/components/vaulttree"
)

// AgentScreen
type (
	AgentScreenMode         = agentscreen.Mode
	AgentScreenAvailability = agentscreen.Availability
	AgentScreenModel        = agentscreen.Model
	AgentScreenProps        = agentscreen.Props
)

const (
	AgentScreenModeWorking  = agentscreen.ModeWorking
	AgentScreenModeLoading  = agentscreen.ModeLoading
	AgentScreenAvailable    = agentscreen.Available
	AgentScreenUnauthorized = agentscreen.Unauthorized
	AgentScreenEmpty        = agentscreen.Empty
	AgentScreenFailed       = agentscreen.Failed
)

func AgentScreen(c *ui.Context, props AgentScreenProps) ui.Element { return agentscreen.View(c, props) }

// Approval
type (
	ApprovalKind       = approval.Kind
	ApprovalOption     = approval.Option
	ApprovalDetailLine = approval.DetailLine
	ApprovalModel      = approval.Model
	ApprovalProps      = approval.Props
)

const (
	ApprovalKindAuthorization = approval.KindAuthorization
	ApprovalKindQuestion      = approval.KindQuestion
)

func Approval(c *ui.Context, props ApprovalProps) ui.Element { return approval.View(c, props) }

// CodeBlock
type (
	CodeBlockMode  = codeblock.Mode
	CodeBlockModel = codeblock.Model
	CodeBlockProps = codeblock.Props
)

const (
	CodeBlockModeCode = codeblock.ModeCode
	CodeBlockModeDiff = codeblock.ModeDiff
)

func CodeBlock(c *ui.Context, props CodeBlockProps) ui.Element { return codeblock.View(c, props) }

// ContextCards
type (
	ContextCardsCardItem = contextcards.CardItem
	ContextCardsModel    = contextcards.Model
	ContextCardsProps    = contextcards.Props
)

func ContextCards(c *ui.Context, props ContextCardsProps) ui.Element {
	return contextcards.View(c, props)
}

// FineTune
type (
	FineTuneLayoutMode = finetune.LayoutMode
	FineTuneValues     = finetune.Values
	FineTuneModel      = finetune.Model
	FineTuneProps      = finetune.Props
)

const (
	FineTuneLayoutRow    = finetune.LayoutRow
	FineTuneLayoutColumn = finetune.LayoutColumn
	FineTuneLayoutGrid   = finetune.LayoutGrid
)

func FineTune(c *ui.Context, props FineTuneProps) ui.Element { return finetune.View(c, props) }

// Insight
type (
	InsightDataPoint = insight.DataPoint
	InsightCard      = insight.Card
	InsightModel     = insight.Model
	InsightProps     = insight.Props
)

func Insight(c *ui.Context, props InsightProps) ui.Element { return insight.View(c, props) }

// Loading
type (
	LoadingStatus = loading.Status
	LoadingMode   = loading.Mode
	LoadingModel  = loading.Model
	LoadingProps  = loading.Props
)

const (
	LoadingStatusRunning = loading.StatusRunning
	LoadingStatusPaused  = loading.StatusPaused
	LoadingStatusDone    = loading.StatusDone
	LoadingStatusError   = loading.StatusError
	LoadingModeDrive     = loading.ModeDrive
	LoadingModeDots      = loading.ModeDots
	LoadingModeOrbit     = loading.ModeOrbit
)

func LoadingFormatElapsed(d time.Duration) string { return loading.FormatElapsed(d) }

func Loading(c *ui.Context, props LoadingProps) ui.Element { return loading.View(c, props) }

// PromptBar
type (
	PromptBarMode           = promptbar.Mode
	PromptBarAttachmentChip = promptbar.AttachmentChip
	PromptBarModel          = promptbar.Model
	PromptBarProps          = promptbar.Props
	PromptBarShellOptions   = promptbar.ShellOptions
)

const (
	PromptBarModePill    = promptbar.ModePill
	PromptBarModeRounded = promptbar.ModeRounded
)

func PromptBarShell(c *ui.Context, opts PromptBarShellOptions, content func()) ui.Element {
	return promptbar.Shell(c, opts, content)
}

func MentionTokens(c *ui.Context, names []string, onRemove func(int)) {
	promptbar.MentionTokens(c, names, onRemove)
}

func PromptBar(c *ui.Context, props PromptBarProps) ui.Element { return promptbar.View(c, props) }

// Recommendation
type (
	RecommendationStatus = recommendation.Status
	RecommendationOption = recommendation.Option
	RecommendationModel  = recommendation.Model
	RecommendationProps  = recommendation.Props
)

const (
	RecommendationStatusReady = recommendation.StatusReady
	RecommendationStatusBusy  = recommendation.StatusBusy
	RecommendationStatusDone  = recommendation.StatusDone
	RecommendationStatusEmpty = recommendation.StatusEmpty
	RecommendationStatusError = recommendation.StatusError
)

func Recommendation(c *ui.Context, props RecommendationProps) ui.Element {
	return recommendation.View(c, props)
}

// Search
type (
	SearchQueryGuard = search.QueryGuard
	SearchItem       = search.Item
	SearchModel      = search.Model
	SearchProps      = search.Props
)

func SearchEmptyState(c *ui.Context, title, hint string) ui.Element {
	return search.EmptyState(c, title, hint)
}

func Search(c *ui.Context, props SearchProps) ui.Element { return search.View(c, props) }

// SelectionActions
type (
	SelectionActionsAction = selection.Action
	SelectionActionsModel  = selection.Model
	SelectionActionsProps  = selection.Props
)

func SelectionActionsDefaultActions() []SelectionActionsAction { return selection.DefaultActions() }

func SelectionActions(c *ui.Context, props SelectionActionsProps) ui.Element {
	return selection.View(c, props)
}

// SidebarNav
type (
	SidebarNavNavItem    = sidebarnav.NavItem
	SidebarNavSection    = sidebarnav.Section
	SidebarNavModel      = sidebarnav.Model
	SidebarNavProps      = sidebarnav.Props
	SidebarNavRowOptions = sidebarnav.RowOptions
)

func SidebarNavRow(c *ui.Context, opts SidebarNavRowOptions) ui.Element {
	return sidebarnav.NavRow(c, opts)
}

func SidebarNav(c *ui.Context, props SidebarNavProps) ui.Element { return sidebarnav.View(c, props) }

// Streaming
type (
	StreamingStatus = streaming.Status
	StreamingSource = streaming.Source
	StreamingAction = streaming.Action
	StreamingModel  = streaming.Model
	StreamingProps  = streaming.Props
)

const (
	StreamingStatusStreaming = streaming.StatusStreaming
	StreamingStatusDone      = streaming.StatusDone
	StreamingStatusError     = streaming.StatusError
	StreamingStatusCancelled = streaming.StatusCancelled
)

func Streaming(c *ui.Context, props StreamingProps) ui.Element { return streaming.View(c, props) }

// TaskRows
type (
	TaskRowsStatus = taskrows.Status
	TaskRowsStep   = taskrows.Step
	TaskRowsRow    = taskrows.Row
	TaskRowsModel  = taskrows.Model
	TaskRowsProps  = taskrows.Props
)

const (
	TaskRowsStatusRunning   = taskrows.StatusRunning
	TaskRowsStatusDone      = taskrows.StatusDone
	TaskRowsStatusFailed    = taskrows.StatusFailed
	TaskRowsStatusWaiting   = taskrows.StatusWaiting
	TaskRowsStatusCancelled = taskrows.StatusCancelled
)

func TaskRows(c *ui.Context, props TaskRowsProps) ui.Element { return taskrows.View(c, props) }

// Thinking
type (
	ThinkingMode         = thinking.Mode
	ThinkingStatus       = thinking.Status
	ThinkingStepItem     = thinking.StepItem
	ThinkingSearchSource = thinking.SearchSource
	ThinkingCodingAction = thinking.CodingAction
	ThinkingCodingEvent  = thinking.CodingEvent
	ThinkingModel        = thinking.Model
	ThinkingProps        = thinking.Props
)

const (
	ThinkingModeSteps     = thinking.ModeSteps
	ThinkingModeReasoning = thinking.ModeReasoning
	ThinkingModeSearch    = thinking.ModeSearch
	ThinkingModeCoding    = thinking.ModeCoding
	ThinkingStatusRunning = thinking.StatusRunning
	ThinkingStatusDone    = thinking.StatusDone
	ThinkingStatusFailed  = thinking.StatusFailed
	ThinkingCodingRead    = thinking.CodingRead
	ThinkingCodingEdit    = thinking.CodingEdit
	ThinkingCodingCommand = thinking.CodingCommand
)

func Thinking(c *ui.Context, props ThinkingProps) ui.Element { return thinking.View(c, props) }

func ReasoningBody(c *ui.Context, prose string) { thinking.ReasoningBody(c, prose) }

// ToolChips
type (
	ToolChipsStatus   = toolchips.Status
	ToolChipsToolItem = toolchips.ToolItem
	ToolChipsModel    = toolchips.Model
	ToolChipsProps    = toolchips.Props
)

const (
	ToolChipsStatusRunning   = toolchips.StatusRunning
	ToolChipsStatusSuccess   = toolchips.StatusSuccess
	ToolChipsStatusFailed    = toolchips.StatusFailed
	ToolChipsStatusCancelled = toolchips.StatusCancelled
)

func HumanActionLabel(name string) string { return toolchips.HumanActionLabel(name) }

func ToolChips(c *ui.Context, props ToolChipsProps) ui.Element { return toolchips.View(c, props) }

func ToolRows(c *ui.Context, props ToolChipsProps) ui.Element { return toolchips.Rows(c, props) }

// TurnRail
type (
	TurnRailTurn  = turnrail.Turn
	TurnRailModel = turnrail.Model
	TurnRailState = turnrail.State
	TurnRailProps = turnrail.Props
)

func NewTurnRailState() TurnRailState { return turnrail.NewState() }

func TurnRail(c *ui.Context, props TurnRailProps) ui.Element { return turnrail.View(c, props) }

// BrowserPreview
type (
	BrowserPreviewModel = browserpreview.Model
	BrowserPreviewProps = browserpreview.Props
)

func BrowserPreview(c *ui.Context, props BrowserPreviewProps) ui.Element {
	return browserpreview.View(c, props)
}

// CalendarGrid
type (
	CalendarGridMode      = calendargrid.Mode
	CalendarGridEntryKind = calendargrid.EntryKind
	CalendarGridEntry     = calendargrid.Entry
	CalendarGridModel     = calendargrid.Model
	CalendarGridProps     = calendargrid.Props
)

const (
	CalendarGridModeWeek       = calendargrid.ModeWeek
	CalendarGridModeMonth      = calendargrid.ModeMonth
	CalendarGridKindEvent      = calendargrid.KindEvent
	CalendarGridKindTodo       = calendargrid.KindTodo
	CalendarGridKindAutomation = calendargrid.KindAutomation
)

func CalendarGridComputeLanes(entries []CalendarGridEntry) map[string]int {
	return calendargrid.ComputeLanes(entries)
}

func CalendarGrid(c *ui.Context, props CalendarGridProps) ui.Element {
	return calendargrid.View(c, props)
}

// CapabilityCard
type (
	CapabilityCardKind   = capabilitycard.Kind
	CapabilityCardStatus = capabilitycard.Status
	CapabilityCardModel  = capabilitycard.Model
	CapabilityCardProps  = capabilitycard.Props
)

const (
	CapabilityCardKindMCP         = capabilitycard.KindMCP
	CapabilityCardKindSkill       = capabilitycard.KindSkill
	CapabilityCardKindCLI         = capabilitycard.KindCLI
	CapabilityCardStatusOK        = capabilitycard.StatusOK
	CapabilityCardStatusError     = capabilitycard.StatusError
	CapabilityCardStatusDisabled  = capabilitycard.StatusDisabled
	CapabilityCardStatusNeedsAuth = capabilitycard.StatusNeedsAuth
)

func CapabilityCard(c *ui.Context, props CapabilityCardProps) ui.Element {
	return capabilitycard.View(c, props)
}

// DateTimePicker
type (
	DateTimePickerModel = datetimepicker.Model
	DateTimePickerProps = datetimepicker.Props
)

func DateTimePickerNextMonday(now time.Time) time.Time { return datetimepicker.NextMonday(now) }

func DateTimePicker(c *ui.Context, props DateTimePickerProps) ui.Element {
	return datetimepicker.View(c, props)
}

// DocEditor
type (
	DocEditorMode      = doceditor.Mode
	DocEditorSaveState = doceditor.SaveState
	DocEditorModel     = doceditor.Model
	DocEditorProps     = doceditor.Props
)

const (
	DocEditorModeRead    = doceditor.ModeRead
	DocEditorModeEdit    = doceditor.ModeEdit
	DocEditorSaveSaved   = doceditor.SaveSaved
	DocEditorSaveSaving  = doceditor.SaveSaving
	DocEditorSaveDirty   = doceditor.SaveDirty
	DocEditorSaveErrored = doceditor.SaveErrored
)

func DocEditorPreprocessWikiLinks(raw string) string { return doceditor.PreprocessWikiLinks(raw) }
func DocEditorParseWikiLinkURL(raw string) (target, heading string, ok bool) {
	return doceditor.ParseWikiLinkURL(raw)
}
func DocEditor(c *ui.Context, props DocEditorProps) ui.Element { return doceditor.View(c, props) }

// MessageQueue
type (
	MessageQueueItem  = messagequeue.Item
	MessageQueueModel = messagequeue.Model
	MessageQueueProps = messagequeue.Props
)

func MessageQueue(c *ui.Context, props MessageQueueProps) ui.Element {
	return messagequeue.View(c, props)
}

// NativeSyncPanel
type (
	NativeSyncAuthStatus     = nativesyncpanel.AuthStatus
	NativeSyncConnectionItem = nativesyncpanel.ConnectionItem
	NativeSyncConflictItem   = nativesyncpanel.ConflictItem
	NativeSyncPanelModel     = nativesyncpanel.Model
	NativeSyncPanelProps     = nativesyncpanel.Props
)

const (
	NativeSyncAuthNotDetermined = nativesyncpanel.AuthNotDetermined
	NativeSyncAuthAuthorized    = nativesyncpanel.AuthAuthorized
	NativeSyncAuthDenied        = nativesyncpanel.AuthDenied
	NativeSyncAuthUnsupported   = nativesyncpanel.AuthUnsupported
)

func NativeSyncPanel(c *ui.Context, props NativeSyncPanelProps) ui.Element {
	return nativesyncpanel.View(c, props)
}

// PlanningNav
type (
	PlanningNavSmartFilter = planningnav.SmartFilter
	PlanningNavGroupItem   = planningnav.GroupItem
	PlanningNavTagItem     = planningnav.TagItem
	PlanningNavCounts      = planningnav.Counts
	PlanningNavModel       = planningnav.Model
	PlanningNavProps       = planningnav.Props
)

const (
	PlanningNavFilterAll       = planningnav.FilterAll
	PlanningNavFilterPending   = planningnav.FilterPending
	PlanningNavFilterActive    = planningnav.FilterActive
	PlanningNavFilterToday     = planningnav.FilterToday
	PlanningNavFilterWeek      = planningnav.FilterWeek
	PlanningNavFilterCompleted = planningnav.FilterCompleted
)

func PlanningNav(c *ui.Context, props PlanningNavProps) ui.Element {
	return planningnav.View(c, props)
}

// ReminderList
type (
	ReminderListPreset = reminderlist.Preset
	ReminderListItem   = reminderlist.Item
	ReminderListModel  = reminderlist.Model
	ReminderListProps  = reminderlist.Props
)

func ReminderListDefaultPresets() []ReminderListPreset { return reminderlist.DefaultPresets() }
func ReminderList(c *ui.Context, props ReminderListProps) ui.Element {
	return reminderlist.View(c, props)
}

// SkillTreeEditor
type (
	SkillTreeEditorFileEntry = skilltreeeditor.FileEntry
	SkillTreeEditorModel     = skilltreeeditor.Model
	SkillTreeEditorProps     = skilltreeeditor.Props
)

func SkillTreeEditorSortFiles(in []SkillTreeEditorFileEntry) []SkillTreeEditorFileEntry {
	return skilltreeeditor.SortFiles(in)
}
func SkillTreeEditor(c *ui.Context, props SkillTreeEditorProps) ui.Element {
	return skilltreeeditor.View(c, props)
}

// TodoRow
type (
	TodoRowPriority = todorow.Priority
	TodoRowModel    = todorow.Model
	TodoRowProps    = todorow.Props
)

const (
	TodoRowPriorityNone   = todorow.PriorityNone
	TodoRowPriorityLow    = todorow.PriorityLow
	TodoRowPriorityMedium = todorow.PriorityMedium
	TodoRowPriorityHigh   = todorow.PriorityHigh
)

func TodoRow(c *ui.Context, props TodoRowProps) ui.Element { return todorow.View(c, props) }

// VaultTree
type (
	VaultTreeOption = vaulttree.VaultOption
	VaultTreeNode   = vaulttree.Node
	VaultTreeModel  = vaulttree.Model
	VaultTreeProps  = vaulttree.Props
)

func VaultTree(c *ui.Context, props VaultTreeProps) ui.Element { return vaulttree.View(c, props) }
