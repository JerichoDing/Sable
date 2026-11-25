package business

import (
	"time"

	"mygo-pilot/internal/business/domain/teamcore"
	"mygo-pilot/internal/team"
)

func TranslateTeamError(err error) string { return teamcore.TranslateTeamError(err) }

func UsageSinceMillis(rangeIdx int, now time.Time) int64 {
	return teamcore.UsageSinceMillis(rangeIdx, now)
}
func UsageWindowLabels() []string { return teamcore.UsageWindowLabels() }
func UndatedUsageNotice(rangeIdx int, undated int64) string {
	return teamcore.UndatedUsageNotice(rangeIdx, undated)
}

type UsageFormat = teamcore.UsageFormat
type UsageRowFormat = teamcore.UsageRowFormat

func FormatUsageTotals(t team.UsageTotals) UsageFormat      { return teamcore.FormatUsageTotals(t) }
func FormatUsageRow(r team.UsageOverviewRow) UsageRowFormat { return teamcore.FormatUsageRow(r) }

type FrameMetrics = teamcore.FrameMetrics
type FrameBudgetInput = teamcore.FrameBudgetInput
type FrameBudget = teamcore.FrameBudget

func ResolveFrameBudget(cfg FrameBudgetInput) FrameBudget { return teamcore.ResolveFrameBudget(cfg) }

type SidecarState = teamcore.SidecarState
type TrayBadgeKind = teamcore.TrayBadgeKind
type TraySession = teamcore.TraySession
type TrayActivity = teamcore.TrayActivity
type TrayAggregateInput = teamcore.TrayAggregateInput
type TrayAggregate = teamcore.TrayAggregate

const (
	SidecarOffline     = teamcore.SidecarOffline
	SidecarConnecting  = teamcore.SidecarConnecting
	SidecarOnline      = teamcore.SidecarOnline
	SidecarFailed      = teamcore.SidecarFailed
	TrayBadgeNone      = teamcore.TrayBadgeNone
	TrayBadgeAction    = teamcore.TrayBadgeAction
	TrayBadgeError     = teamcore.TrayBadgeError
	TrayBadgeCompleted = teamcore.TrayBadgeCompleted
	TrayBadgeOffline   = teamcore.TrayBadgeOffline
)

func AggregateTrayStatus(in TrayAggregateInput) TrayAggregate {
	return teamcore.AggregateTrayStatus(in)
}

type DelegationTone = teamcore.DelegationTone
type DelegationStatus = teamcore.DelegationStatus
type DelegationResults = teamcore.DelegationResults

const (
	DelegationNeutral = teamcore.DelegationNeutral
	DelegationAccent  = teamcore.DelegationAccent
	DelegationSuccess = teamcore.DelegationSuccess
	DelegationDanger  = teamcore.DelegationDanger
)

func DelegationMeta(status string) DelegationStatus { return teamcore.DelegationMeta(status) }
