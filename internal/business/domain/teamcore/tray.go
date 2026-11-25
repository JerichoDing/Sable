package teamcore

import "mygo-pilot/internal/team"

type SidecarState uint8

const (
	SidecarOffline SidecarState = iota
	SidecarConnecting
	SidecarOnline
	SidecarFailed
)

const (
	sidecarOfflineLabel    = "Agent 未连接"
	sidecarConnectingLabel = "连接中…"
)

func (s SidecarState) Label() string {
	switch s {
	case SidecarConnecting:
		return sidecarConnectingLabel
	case SidecarOnline:
		return "Agent 已连接"
	case SidecarFailed:
		return "连接失败，点击重试"
	default:
		return sidecarOfflineLabel
	}
}

type TrayBadgeKind uint8

const (
	TrayBadgeNone TrayBadgeKind = iota
	TrayBadgeAction
	TrayBadgeError
	TrayBadgeCompleted
	TrayBadgeOffline
)

type TraySession struct {
	Active, AwaitingUser, AwaitingReconciliation, Unread bool
	LastOutcome                                          string
}

// TrayActivity folds an arbitrary number of session snapshots into four flags.
// It retains neither the snapshots nor UI objects; its zero value is idle.
type TrayActivity struct{ working, needsAction, failed, completed bool }

func (a TrayActivity) WithSession(s TraySession) TrayActivity {
	a.working = a.working || s.Active
	a.needsAction = a.needsAction || s.AwaitingUser || s.AwaitingReconciliation
	if s.Unread {
		switch s.LastOutcome {
		case "failed":
			a.failed = true
		case "succeeded":
			a.completed = true
		}
	}
	return a
}

type TrayAggregateInput struct {
	Activity                                        TrayActivity
	SecretRequests                                  []team.SecretRequest
	Connection                                      SidecarState
	HasSessionSource, CompletedUnread, FailedUnread bool
}

type TrayAggregate struct {
	Working, ClearCompletedUnread bool
	BadgeKind                     TrayBadgeKind
	Tooltip                       string
}

// AggregateTrayStatus makes one decision for both the in-app activity icon and
// the native tray. Only the host applies the requested transient-unread clear.
func AggregateTrayStatus(in TrayAggregateInput) TrayAggregate {
	out := TrayAggregate{Working: in.Activity.working}
	needsAction := in.Activity.needsAction
	for _, req := range in.SecretRequests {
		if req.State == "pending" {
			needsAction = true
			break
		}
	}
	out.ClearCompletedUnread = out.Working && in.CompletedUnread
	switch {
	case needsAction:
		out.BadgeKind, out.Tooltip = TrayBadgeAction, "Sable · 需要用户操作"
	case in.Activity.failed || in.FailedUnread || in.Connection == SidecarFailed:
		out.BadgeKind, out.Tooltip = TrayBadgeError, "Sable · 运行异常"
	case in.Activity.completed || (in.CompletedUnread && !out.Working):
		out.BadgeKind, out.Tooltip = TrayBadgeCompleted, "Sable · 任务已完成"
	case out.Working:
		out.Tooltip = "Sable · Agent 运行中"
	case in.HasSessionSource && in.Connection == SidecarOffline:
		out.BadgeKind, out.Tooltip = TrayBadgeOffline, "Sable · "+sidecarOfflineLabel
	case in.HasSessionSource && in.Connection == SidecarConnecting:
		out.BadgeKind, out.Tooltip = TrayBadgeOffline, "Sable · "+sidecarConnectingLabel
	default:
		out.Tooltip = "Sable"
	}
	return out
}
