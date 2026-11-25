package chatcore

import (
	"strings"
	"time"
	"unicode/utf8"
)

// ExtractToolPreview is a short hint, not an authorization preview. Keep the
// existing field priority and tolerate partial tool input during streaming.
func ExtractToolPreview(inputJSON string) string {
	preview := inputJSON
	for _, key := range [...]string{`"path"`, `"command"`, `"pattern"`, `"url"`} {
		_, rest, ok := strings.Cut(inputJSON, key)
		if !ok {
			continue
		}
		_, rest, ok = strings.Cut(rest, `"`)
		if ok {
			if value, _, found := strings.Cut(rest, `"`); found {
				preview = value
				break
			}
		}
	}
	const byteLimit = 72
	if len(preview) > byteLimit {
		end := byteLimit
		for end > 0 && !utf8.RuneStart(preview[end]) {
			end--
		}
		return preview[:end] + "…"
	}
	return preview
}

// ShouldStartTimeGroup uses stored timestamps only; a zero previous timestamp
// also represents the first message. The caller supplies the design's time gap.
func ShouldStartTimeGroup(prev, at time.Time, gap time.Duration) bool {
	if at.IsZero() {
		return false
	}
	return prev.IsZero() || at.Sub(prev) >= gap || !sameLocalDay(prev, at)
}

func sameLocalDay(a, b time.Time) bool {
	a, b = a.Local(), b.Local()
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

func FormatMessageTime(at, now time.Time) string {
	at = at.Local()
	switch {
	case at.IsZero():
		return ""
	case sameLocalDay(at, now):
		return "今天 " + at.Format("15:04")
	case at.Year() != now.Local().Year():
		return at.Format("2006-01-02 15:04")
	default:
		return at.Format("01-02 15:04")
	}
}

// ActivityState is presentation-neutral. Its strings also identify the avatar
// states in the page adapter, without importing an animated widget here.
type ActivityState string

const (
	ActivityIdle      ActivityState = "idle"
	ActivityThinking  ActivityState = "thinking"
	ActivitySearching ActivityState = "searching"
	ActivityWorking   ActivityState = "working"
	ActivitySending   ActivityState = "sending"
	ActivityWaiting   ActivityState = "waiting"
	ActivityAlert     ActivityState = "alert"
)

// ActivitySnapshot contains only evidence for this conversation's current run.
// An unrelated historical run must not override a newly submitted prompt.
type ActivitySnapshot struct {
	AwaitingUser, Compacting, Streaming, HasText bool
	TeamRunState                                 string
	RunningTool                                  *string // latest running tool; a nameless running tool is still work
}

func (s ActivitySnapshot) State() ActivityState {
	switch {
	case s.AwaitingUser:
		return ActivityAlert
	case s.Compacting:
		return ActivityThinking
	}
	switch s.TeamRunState {
	case "accepted", "interrupted", "needs_attention":
		return ActivityWaiting
	case "failed":
		if !s.Streaming {
			return ActivityAlert
		}
	case "running", "cancelling":
		if !s.Streaming {
			return ActivityWorking
		}
	}
	if !s.Streaming {
		return ActivityIdle
	}
	if s.RunningTool != nil {
		name := strings.ToLower(*s.RunningTool)
		switch name {
		case "message_bot", "stop_bot", "create_bot", "update_bot", "create_group", "update_group", "delete_group", "post_to_group":
			return ActivitySending
		}
		for _, word := range [...]string{"search", "fetch", "browse", "read", "grep", "glob", "list", "recall"} {
			if strings.Contains(name, word) {
				return ActivitySearching
			}
		}
		return ActivityWorking
	}
	if s.HasText {
		return ActivityWorking
	}
	return ActivityThinking
}

// ResolveActivityPhase is the first-token status label. Idle or an unknown
// avatar state during that wait uses the existing thinking fallback.
func ResolveActivityPhase(state ActivityState) string {
	switch state {
	case ActivitySearching:
		return "正在查找…"
	case ActivityWorking:
		return "运行中…"
	case ActivitySending:
		return "正在协作…"
	case ActivityWaiting:
		return "等待运行…"
	case ActivityAlert:
		return "等待处理…"
	default:
		return "正在思考…"
	}
}

type TranscriptIndicator uint8

const (
	IndicatorHidden TranscriptIndicator = iota
	IndicatorStaticDot
	IndicatorActivity
)

// TranscriptProjector decides whether a reply even needs an activity/clock
// lookup. Visible reasoning or tools take over the empty reply; once text is
// present the mark must be static (no self-scheduled frames on long streams).
type TranscriptProjector struct {
	Done, HasText, HasThinking, ShowThinking, HasTools bool
}

func (p TranscriptProjector) Indicator() TranscriptIndicator {
	switch {
	case p.Done:
		return IndicatorHidden
	case p.HasText:
		return IndicatorStaticDot
	case p.HasTools || (p.HasThinking && p.ShowThinking):
		return IndicatorHidden
	default:
		return IndicatorActivity
	}
}
