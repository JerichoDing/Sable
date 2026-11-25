package state

import (
	"slices"
	"strings"
)

// HistoryQueue keeps exact user-entered queries (trimmed, most recent first).
// Empty and unchanged queries do not trigger another settings write.
type HistoryQueue []string

// Restore normalizes an existing settings snapshot without aliasing it.
func (h *HistoryQueue) Restore(entries []string, limit int) {
	*h = prependUnique(nil, entries, limit)
}

func prependUnique(next HistoryQueue, rest []string, limit int) HistoryQueue {
	for _, prior := range rest {
		if len(next) >= limit {
			break
		}
		if prior = strings.TrimSpace(prior); prior != "" && !slices.Contains(next, prior) {
			next = append(next, prior)
		}
	}
	return next
}

func (h *HistoryQueue) Remember(query string, limit int) bool {
	q := strings.TrimSpace(query)
	if q == "" || limit <= 0 {
		return false
	}
	next := make(HistoryQueue, 1, min(limit, len(*h)+1))
	next[0] = q
	next = prependUnique(next, *h, limit)
	if slices.Equal(*h, next) {
		return false
	}
	*h = next
	return true
}

// DirectoryIndex normalizes the query once. Exact titles beat prefixes,
// substrings, then secondary fields. Equal matches retain their source order.
type DirectoryIndex struct{ query string }

func NewDirectoryIndex(query string) DirectoryIndex {
	return DirectoryIndex{strings.ToLower(strings.TrimSpace(query))}
}
func (d DirectoryIndex) Score(title string, fields ...string) (int, bool) {
	if d.query == "" {
		return 0, true
	}
	t := strings.ToLower(strings.TrimSpace(title))
	switch {
	case t == d.query:
		return 0, true
	case strings.HasPrefix(t, d.query):
		return 1, true
	case strings.Contains(t, d.query):
		return 2, true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), d.query) {
			return 3, true
		}
	}
	return 0, false
}

// SearchCoordinator combines separately owned sources (including callbacks in
// T). It ranks within each section but never changes section priority.
type SearchCoordinator[T any] struct {
	Index  DirectoryIndex
	groups []searchGroup[T]
}
type searchGroup[T any] struct {
	key   string
	ranks [4][]T
}

func (s *SearchCoordinator[T]) Add(group, title string, item T, fields ...string) {
	s.AddLazy(group, title, func() T { return item }, fields...)
}

// AddLazy builds expensive row projections (avatars, statuses, callbacks) only
// for entries selected by the index, not for every keypress × entire roster.
func (s *SearchCoordinator[T]) AddLazy(group, title string, build func() T, fields ...string) {
	rank, ok := s.Index.Score(title, fields...)
	if !ok {
		return
	}
	item := build()
	for i := range s.groups {
		if s.groups[i].key == group {
			s.groups[i].ranks[rank] = append(s.groups[i].ranks[rank], item)
			return
		}
	}
	g := searchGroup[T]{key: group}
	g.ranks[rank] = []T{item}
	s.groups = append(s.groups, g)
}

// Results returns at most limit items (zero means all matches).
func (s *SearchCoordinator[T]) Results(limit int) []T {
	var out []T
	for _, g := range s.groups {
		for _, bucket := range g.ranks {
			if limit > 0 && len(out)+len(bucket) >= limit {
				return append(out, bucket[:limit-len(out)]...)
			}
			out = append(out, bucket...)
		}
	}
	return out
}
