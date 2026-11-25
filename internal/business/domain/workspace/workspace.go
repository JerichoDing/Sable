// Package workspace contains the renderer-free rules for workspace pages.
package workspace

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/review"
)

// MemoryPolicy identifies the selected file, including the workspace even for a
// global file. An empty RPC root selects global storage, not an unknown layer.
type MemoryPolicy struct {
	Root, Scope, Name string
}

func (p MemoryPolicy) Addressable() bool {
	return p.Name != "" && (p.Scope == "global" || p.Scope == "project" && p.Root != "")
}

func (p MemoryPolicy) RequestRoot() string {
	if p.Scope == "project" {
		return p.Root
	}
	return ""
}

// WriteRequest omits the revision only for an explicit overwrite of a conflict
// on this selection. A missing base revision must never become a blind write.
func (p MemoryPolicy) WriteRequest(content, rev string, conflict, overwrite bool) (protocol.WriteMemoryRequest, error) {
	if !p.Addressable() {
		return protocol.WriteMemoryRequest{}, errors.New("当前记忆文件不可写")
	}
	if conflict && overwrite {
		rev = ""
	} else if rev == "" {
		return protocol.WriteMemoryRequest{}, errors.New("尚未载入文件版本，请重新读取后保存")
	}
	return protocol.WriteMemoryRequest{ProjectRoot: p.RequestRoot(), Name: p.Name, Content: content, Rev: rev}, nil
}

// BudgetLimit uses the effective sidecar budget first. Older listings omit
// it; docs/memory-format.md specifies the profile/index defaults for those.
func BudgetLimit(f protocol.MemoryFile) int {
	if f.Budget > 0 {
		return f.Budget
	}
	switch {
	case f.Scope == "global" && f.Name == "user_profile.md":
		return 5000
	case f.Scope == "project" && f.Name == "MEMORY.md":
		return 3500
	default:
		return 0
	}
}

func IsBudgetOver(f protocol.MemoryFile) bool {
	limit := BudgetLimit(f)
	return limit > 0 && f.Chars > limit
}

// MemoryChars matches MemoryFile.Chars: the wire format counts UTF-16 units.
func MemoryChars(content string) int {
	n := 0
	for _, r := range content {
		n += utf16.RuneLen(r)
	}
	return n
}

type MemorySummary struct {
	Global, Project, Archived int
	TotalChars, OverBudget    int
}

// SummarizeMemory projects only the supplied listing; an archive mutation
// isn't evidence of the size of the archive, and unknown layers aren't project files.
func SummarizeMemory(files []protocol.MemoryFile) (s MemorySummary) {
	for _, f := range files {
		switch f.Scope {
		case "global":
			s.Global++
		case "project":
			s.Project++
		case "archived":
			s.Archived++
		}
		s.TotalChars += f.Chars
		if IsBudgetOver(f) {
			s.OverBudget++
		}
	}
	return s
}

// time.Parse accepts one-digit hours, comma fractions and +24:00/+00:60 in
// RFC3339 mode. Check the wire grammar as well as the calendar semantics.
var rfc3339 = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)

func BuildCreateTodoRequest(title, due string) (planning.CreateTodoInput, error) {
	req := planning.CreateTodoInput{Title: strings.TrimSpace(title)}
	if req.Title == "" {
		return req, errors.New("请输入清单标题")
	}
	due = strings.TrimSpace(due)
	if due == "" {
		return req, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", time.DateOnly} {
		if date, err := time.ParseInLocation(layout, due, time.Local); err == nil && date.Format(layout) == due {
			ms := date.UnixMilli()
			req.DueAt = &ms
			return req, nil
		}
	}
	if rfc3339.MatchString(due) {
		if date, err := time.Parse(time.RFC3339, due); err == nil {
			ms := date.UnixMilli()
			req.DueAt = &ms
			return req, nil
		}
	}
	return req, errors.New("截止日期格式应为 YYYY-MM-DD、YYYY-MM-DD HH:MM 或 RFC3339")
}

func SplitTodos(todos []planning.Todo) (open, done []planning.Todo) {
	for _, t := range todos {
		if t.Status == planning.TodoStatusCompleted {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	return
}

// ParseDateRangeQuery converts the inclusive UI end date to an exclusive
// local-day boundary (AddDate, not 24h, across a daylight-saving change).
func ParseDateRangeQuery(root, start, end string) (review.Query, error) {
	q := review.Query{ProjectRoot: root}
	var err error
	if start = strings.TrimSpace(start); start != "" {
		q.Start, err = time.ParseInLocation(time.DateOnly, start, time.Local)
		if err != nil {
			return q, errors.New("开始日期格式应为 YYYY-MM-DD")
		}
	}
	if end = strings.TrimSpace(end); end != "" {
		q.End, err = time.ParseInLocation(time.DateOnly, end, time.Local)
		if err != nil {
			return q, errors.New("结束日期格式应为 YYYY-MM-DD")
		}
		q.End = q.End.AddDate(0, 0, 1)
	}
	if !q.Start.IsZero() && !q.End.IsZero() && !q.Start.Before(q.End) {
		return q, errors.New("开始日期不能晚于结束日期")
	}
	return q, nil
}
