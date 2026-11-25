package business

import (
	"time"

	"sable/internal/business/domain/chatcore"
)

// Chat decisions and projections. Keep page adapters independent of the
// implementation packages and keep rendering types out of the decision API.
type (
	QuestionDecision    = chatcore.QuestionDecision
	PermissionDecision  = chatcore.PermissionDecision
	PromptPolicy        = chatcore.PromptPolicy
	SendPreconditions   = chatcore.SendPreconditions
	MentionEngine       = chatcore.MentionEngine
	MentionOption       = chatcore.MentionOption
	ActivityState       = chatcore.ActivityState
	ActivitySnapshot    = chatcore.ActivitySnapshot
	TranscriptProjector = chatcore.TranscriptProjector
	TranscriptIndicator = chatcore.TranscriptIndicator
)

const (
	PermissionDeny  = chatcore.PermissionDeny
	PermissionAllow = chatcore.PermissionAllow

	ActivityIdle      = chatcore.ActivityIdle
	ActivityThinking  = chatcore.ActivityThinking
	ActivitySearching = chatcore.ActivitySearching
	ActivityWorking   = chatcore.ActivityWorking
	ActivitySending   = chatcore.ActivitySending
	ActivityWaiting   = chatcore.ActivityWaiting
	ActivityAlert     = chatcore.ActivityAlert

	IndicatorHidden    = chatcore.IndicatorHidden
	IndicatorStaticDot = chatcore.IndicatorStaticDot
	IndicatorActivity  = chatcore.IndicatorActivity
)

func FormatPermissionPreview(raw string) string   { return chatcore.FormatPermissionPreview(raw) }
func TruncateChatText(s string, limit int) string { return chatcore.TruncateChatText(s, limit) }
func CanSend(in SendPreconditions) bool           { return chatcore.CanSend(in) }
func ShouldRecreateOnModelSwitch(hasTeam, streaming, compacting bool, msgCount int) bool {
	return chatcore.ShouldRecreateOnModelSwitch(hasTeam, streaming, compacting, msgCount)
}

func ParseMentionRange(text string, caret int) (int, string, bool) {
	return chatcore.ParseMentionRange(text, caret)
}
func ParseTypedMentionRange(text string, caret int) (rune, int, string, bool) {
	return chatcore.ParseTypedMentionRange(text, caret)
}
func BuildMentionCompletion(text string, caret int, token string) (string, int, bool) {
	return chatcore.BuildMentionCompletion(text, caret, token)
}
func BuildTypedMentionCompletion(text string, caret int, trigger rune, token string) (string, int, bool) {
	return chatcore.BuildTypedMentionCompletion(text, caret, trigger, token)
}
func ExtractSkillMentions(text string) []string {
	return chatcore.ExtractSkillMentions(text)
}
func InsertMentionTrigger(text string, start, end int) (string, int) {
	return chatcore.InsertMentionTrigger(text, start, end)
}
func FilterMentionFiles(paths []string, query string, limit int) []string {
	return chatcore.FilterMentionFiles(paths, query, limit)
}

func ExtractToolPreview(inputJSON string) string { return chatcore.ExtractToolPreview(inputJSON) }
func ShouldStartTimeGroup(prev, at time.Time, gap time.Duration) bool {
	return chatcore.ShouldStartTimeGroup(prev, at, gap)
}
func FormatMessageTime(at, now time.Time) string      { return chatcore.FormatMessageTime(at, now) }
func ResolveActivityPhase(state ActivityState) string { return chatcore.ResolveActivityPhase(state) }
