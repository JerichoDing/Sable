// Package chatcore projects existing chat events and editor input into decisions.
// It has no renderer, clock, connection or agent runtime of its own.
package chatcore

import (
	"encoding/json"
	"strings"

	"mygo-pilot/internal/protocol"
)

// QuestionDecision is the selection for one AskUser request. Identical labels in
// different questions are independent. Its zero value starts with nothing picked.
type QuestionDecision map[int]map[string]bool

func (d *QuestionDecision) ToggleOption(qIdx int, label string, multi bool) {
	if *d == nil {
		*d = make(QuestionDecision)
	}
	picks := (*d)[qIdx]
	if picks == nil {
		picks = make(map[string]bool)
		(*d)[qIdx] = picks
	}
	was := picks[label]
	if !multi {
		clear(picks)
	}
	if was {
		delete(picks, label)
	} else {
		picks[label] = true
	}
}

func (d QuestionDecision) Selected(qIdx int, label string) bool { return d[qIdx][label] }

func (d QuestionDecision) AllAnswered(questions []protocol.Question) bool {
	for i, q := range questions {
		answered := false
		for _, opt := range q.Options {
			if d.Selected(i, opt.Label) {
				answered = true
				break
			}
		}
		if !answered {
			return false
		}
	}
	return true
}

// BuildAnswers returns nil for an incomplete decision. The wire format uses
// the question text as key and declaration order (not click or map order).
func (d QuestionDecision) BuildAnswers(questions []protocol.Question) map[string]string {
	answers := make(map[string]string, len(questions))
	for i, q := range questions {
		var labels []string
		for _, opt := range q.Options {
			if d.Selected(i, opt.Label) {
				labels = append(labels, opt.Label)
			}
		}
		if len(labels) == 0 {
			return nil
		}
		answers[q.Question] = strings.Join(labels, ",")
	}
	return answers
}

// PermissionDecision is deliberately binary: only the explicit confirm action
// produces PermissionAllow. Reject, Escape and backdrop dismissal all deny.
type PermissionDecision bool

const (
	PermissionDeny  PermissionDecision = false
	PermissionAllow PermissionDecision = true
)

func (d PermissionDecision) Request(sessionID, requestID string) protocol.ResolvePermissionRequest {
	req := protocol.ResolvePermissionRequest{SessionID: sessionID, RequestID: requestID, Allow: bool(d)}
	if !req.Allow {
		req.Reason = "用户阻止了此次工具调用"
	}
	return req
}

// FormatPermissionPreview only reformats known, already-redacted string
// summaries. Unknown safety fields, non-string values and malformed JSON must
// remain visible rather than being silently dropped by a partial decoder.
func FormatPermissionPreview(raw string) string {
	const limit = 4000
	var values map[string]*string
	if json.Unmarshal([]byte(raw), &values) != nil || len(values) == 0 {
		return TruncateChatText(raw, limit)
	}
	fields := [...]struct{ key, label string }{
		{"action", "操作"}, {"path", "路径"}, {"command", "命令"}, {"script", "脚本"},
		{"content", "内容"}, {"input", "输入"}, {"impact", "影响"},
	}
	var lines []string
	for _, f := range fields {
		if value := values[f.key]; value != nil {
			lines = append(lines, f.label+"："+*value)
			delete(values, f.key)
		}
	}
	if len(values) != 0 {
		return TruncateChatText(raw, limit)
	}
	return TruncateChatText(strings.Join(lines, "\n"), limit)
}

// TruncateChatText keeps complete runes and makes omission explicit (both
// expanded and collapsed permission previews, and quoted fork context).
func TruncateChatText(s string, limit int) string {
	n := 0
	for i := range s {
		if n >= limit {
			return s[:i] + "\n…（截断）"
		}
		n++
	}
	return s
}
