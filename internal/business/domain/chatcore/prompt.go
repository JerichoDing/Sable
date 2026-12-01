package chatcore

import "strings"

// PromptPolicy describes the execution state shared by the composer and model
// selector. A team chat can send when otherwise ready, but cannot change its
// execution model through the conversation's selector.
type PromptPolicy struct {
	HasTeam, Streaming, Compacting bool
}

// SendPreconditions is a snapshot; the policy never reads the session, clears a
// draft, or waits on replay. Standalone chats do not require managed readiness.
type SendPreconditions struct {
	PromptPolicy
	Draft              string
	Queued             bool // group or automation context owned by the host
	TeamBlocked        bool // busy or an unresolved run
	ReadOnly           bool // Pilot archive or history-only reader
	Deleting           bool
	SessionUnready     bool // managed session has not finished a successful replay
	LoadingAttachments bool
	UnsupportedImages  bool
}

func CanSend(in SendPreconditions) bool {
	return !in.Streaming && !in.TeamBlocked && in.DraftReady()
}

// DraftReady checks the content and session gates shared by sending and queueing.
func (in SendPreconditions) DraftReady() bool {
	return !in.Queued && !in.ReadOnly && !in.Deleting && !in.SessionUnready &&
		!in.Compacting && !in.LoadingAttachments && !in.UnsupportedImages &&
		strings.TrimSpace(in.Draft) != ""
}
