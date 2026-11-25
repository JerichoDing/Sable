package collab

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"sable/internal/protocol"
)

const (
	// DefaultPreviewBudget is the default total rune budget distributed fairly
	// across completed delegation previews.
	DefaultPreviewBudget = 12_000
	// MaxFullResultChars caps single-ID full result retrieval.
	MaxFullResultChars = 50_000
	// MaxBlockerChars reserves an independent budget for blocked child questions
	// so they are never starved by completed child results.
	MaxBlockerChars = 4_000
	// StoredPreviewChars caps the lightweight result_preview stored per row.
	StoredPreviewChars = 500
)

// ResultItem is one formatted delegation result entry returned to the parent Agent.
type ResultItem struct {
	ID             string `json:"id"`
	ChildSessionID string `json:"childSessionId,omitempty"`
	Title          string `json:"title,omitempty"`
	Role           string `json:"role,omitempty"`
	Status         Status `json:"status"`
	Text           string `json:"text,omitempty"`
	Error          string `json:"error,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
	TotalChars     int    `json:"totalChars,omitempty"`
	AllocatedChars int    `json:"allocatedChars,omitempty"`
}

// BlockedItem summarizes a child delegation waiting on ask_user.
type BlockedItem struct {
	DelegationID   string              `json:"delegationId"`
	ChildSessionID string              `json:"childSessionId,omitempty"`
	Title          string              `json:"title,omitempty"`
	QuestionID     string              `json:"questionId"`
	Questions      []protocol.Question `json:"questions"`
	CreatedAt      int64               `json:"createdAt"`
}

// AllocateFairWaterline computes per-item character budgets using a water-filling
// algorithm: shorter items keep their full length without truncation, while longer
// items split the remaining budget equally (remainder distributed +1 to earlier items).
func AllocateFairWaterline(lengths []int, totalBudget int) []int {
	n := len(lengths)
	if n == 0 {
		return nil
	}
	alloc := make([]int, n)
	if totalBudget <= 0 {
		return alloc
	}

	type indexed struct {
		idx int
		len int
	}
	sorted := make([]indexed, n)
	for i, l := range lengths {
		if l < 0 {
			l = 0
		}
		sorted[i] = indexed{idx: i, len: l}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].len == sorted[j].len {
			return sorted[i].idx < sorted[j].idx
		}
		return sorted[i].len < sorted[j].len
	})

	remainingBudget := totalBudget
	for i, item := range sorted {
		remainingCount := n - i
		fairShare := remainingBudget / remainingCount
		if item.len <= fairShare {
			alloc[item.idx] = item.len
			remainingBudget -= item.len
			continue
		}
		rem := remainingBudget % remainingCount
		for j := i; j < n; j++ {
			share := fairShare
			if j-i < rem {
				share++
			}
			alloc[sorted[j].idx] = share
		}
		break
	}
	return alloc
}

func truncateRunes(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 {
		return "", utf8.RuneCountInString(s) > 0
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s, false
	}
	runes := []rune(s)
	return string(runes[:maxRunes]), true
}

// FormatPreviewResults applies fair-waterline budgeting across delegations.
func FormatPreviewResults(items []Delegation, totalBudget int) []ResultItem {
	if len(items) == 0 {
		return nil
	}
	if totalBudget <= 0 {
		totalBudget = DefaultPreviewBudget
	}
	lengths := make([]int, len(items))
	for i, d := range items {
		lengths[i] = utf8.RuneCountInString(d.ResultText)
	}
	budgets := AllocateFairWaterline(lengths, totalBudget)

	out := make([]ResultItem, len(items))
	for i, d := range items {
		total := lengths[i]
		text, truncated := truncateRunes(d.ResultText, budgets[i])
		if truncated {
			text = fmt.Sprintf("%s\n...[truncated %d/%d chars; call get_delegation_results(ids=[%q], full=true) for full text]", text, budgets[i], total, d.ID)
		}
		out[i] = ResultItem{
			ID:             d.ID,
			ChildSessionID: d.ChildSessionID,
			Title:          d.Title,
			Role:           d.Role,
			Status:         d.Status,
			Text:           text,
			Error:          d.Error,
			Truncated:      truncated,
			TotalChars:     total,
			AllocatedChars: budgets[i],
		}
	}
	return out
}

// FormatFullResult returns a single delegation's full text capped at MaxFullResultChars.
func FormatFullResult(d Delegation) ResultItem {
	total := utf8.RuneCountInString(d.ResultText)
	text, truncated := truncateRunes(d.ResultText, MaxFullResultChars)
	if truncated {
		text = fmt.Sprintf("%s\n...[truncated at %d/%d chars max full result limit]", text, MaxFullResultChars, total)
	}
	return ResultItem{
		ID:             d.ID,
		ChildSessionID: d.ChildSessionID,
		Title:          d.Title,
		Role:           d.Role,
		Status:         d.Status,
		Text:           text,
		Error:          d.Error,
		Truncated:      truncated,
		TotalChars:     total,
		AllocatedChars: min(total, MaxFullResultChars),
	}
}

// FormatBlockers formats blocked delegations within the independent blocker budget.
func FormatBlockers(items []Delegation, budget int) (string, []BlockedItem) {
	if budget <= 0 {
		budget = MaxBlockerChars
	}
	blocked := make([]BlockedItem, 0, len(items))
	rawBlocks := make([]string, 0, len(items))
	lengths := make([]int, 0, len(items))

	for _, d := range items {
		if d.Status != StatusBlocked || d.Blocker == nil {
			continue
		}
		blocked = append(blocked, BlockedItem{
			DelegationID:   d.ID,
			ChildSessionID: d.ChildSessionID,
			Title:          d.Title,
			QuestionID:     d.Blocker.QuestionID,
			Questions:      d.Blocker.Questions,
			CreatedAt:      d.Blocker.CreatedAt,
		})
		var sb strings.Builder
		fmt.Fprintf(&sb, "[%s] %s (questionId=%s):", d.ID, d.Title, d.Blocker.QuestionID)
		for qi, q := range d.Blocker.Questions {
			fmt.Fprintf(&sb, "\n  Q%d: %s", qi+1, q.Question)
			if len(q.Options) > 0 {
				opts := make([]string, 0, len(q.Options))
				for _, o := range q.Options {
					if o.Description != "" {
						opts = append(opts, fmt.Sprintf("%s (%s)", o.Label, o.Description))
					} else {
						opts = append(opts, o.Label)
					}
				}
				fmt.Fprintf(&sb, " [options: %s]", strings.Join(opts, " | "))
			}
		}
		s := sb.String()
		rawBlocks = append(rawBlocks, s)
		lengths = append(lengths, utf8.RuneCountInString(s))
	}
	if len(blocked) == 0 {
		return "", nil
	}

	budgets := AllocateFairWaterline(lengths, budget)
	formatted := make([]string, len(rawBlocks))
	for i, blk := range rawBlocks {
		t, truncated := truncateRunes(blk, budgets[i])
		if truncated {
			t += "..."
		}
		formatted[i] = t
	}
	return strings.Join(formatted, "\n\n"), blocked
}

func makeStoredPreview(text string) string {
	p, truncated := truncateRunes(strings.TrimSpace(text), StoredPreviewChars)
	if truncated {
		return p + "..."
	}
	return p
}
