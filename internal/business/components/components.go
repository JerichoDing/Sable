// Package bizcomponents is the single page-facing entry point for controlled business presentation components.
// Domain decisions and state live in internal/business, not in these views.
package bizcomponents

import (
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business/components/agentscreen"
	"mygo-pilot/internal/business/components/approval"
	"mygo-pilot/internal/business/components/codeblock"
	"mygo-pilot/internal/business/components/contextcards"
	"mygo-pilot/internal/business/components/finetune"
	"mygo-pilot/internal/business/components/insight"
	"mygo-pilot/internal/business/components/loading"
	"mygo-pilot/internal/business/components/promptbar"
	"mygo-pilot/internal/business/components/recommendation"
	"mygo-pilot/internal/business/components/search"
	"mygo-pilot/internal/business/components/selection"
	"mygo-pilot/internal/business/components/sidebarnav"
	"mygo-pilot/internal/business/components/streaming"
	"mygo-pilot/internal/business/components/taskrows"
	"mygo-pilot/internal/business/components/thinking"
	"mygo-pilot/internal/business/components/toolchips"
	"mygo-pilot/internal/business/components/turnrail"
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

// TurnRail
type (
	TurnRailTurn  = turnrail.Turn
	TurnRailModel = turnrail.Model
	TurnRailState = turnrail.State
	TurnRailProps = turnrail.Props
)

func NewTurnRailState() TurnRailState { return turnrail.NewState() }

func TurnRail(c *ui.Context, props TurnRailProps) ui.Element { return turnrail.View(c, props) }
