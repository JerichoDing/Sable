package chatcore

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var reSkillMention = regexp.MustCompile(`(?m)(?:^|\s)/skill:([a-zA-Z0-9._-]+)`)

// ExtractSkillMentions parses explicit `/skill:<slug>` tokens from prompt text,
// returning deduplicated slugs in encounter order.
func ExtractSkillMentions(text string) []string {
	matches := reSkillMention.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		slug := m[1]
		if _, ok := seen[slug]; ok {
			continue
		}
		seen[slug] = struct{}{}
		out = append(out, slug)
	}
	return out
}

// ParseTypedMentionRange detects active mention triggers `@` (member/file),
// `~` or `～` (planning todo/event), `/` (skill), and `#` (MCP server/tool).
func ParseTypedMentionRange(text string, caret int) (trigger rune, start int, query string, ok bool) {
	r := []rune(text)
	caret = min(max(caret, 0), len(r))
	for i := caret - 1; i >= 0 && !unicode.IsSpace(r[i]); i-- {
		ch := r[i]
		if ch == '@' || ch == '~' || ch == '～' || ch == '/' || ch == '#' {
			if i == 0 || unicode.IsSpace(r[i-1]) || strings.ContainsRune("（([", r[i-1]) {
				norm := ch
				if norm == '～' {
					norm = '~'
				}
				return norm, i, string(r[i+1 : caret]), true
			}
			break
		}
	}
	return 0, 0, "", false
}

// BuildTypedMentionCompletion replaces the active typed mention span at caret.
func BuildTypedMentionCompletion(text string, caret int, trigger rune, token string) (string, int, bool) {
	r := []rune(text)
	caret = min(max(caret, 0), len(r))
	got, start, _, ok := ParseTypedMentionRange(text, caret)
	if !ok || got != trigger {
		return text, caret, false
	}
	end := caret
	if end < len(r) && r[end] == ' ' {
		end++
	}
	prefix := string(trigger)
	if trigger == '/' && !strings.HasPrefix(token, "skill:") {
		prefix = "/skill:"
	}
	value := prefix + token + " "
	return string(r[:start]) + value + string(r[end:]), start + len([]rune(value)), true
}

// ParseMentionRange uses editor (rune, not byte) offsets. A mention starts at
// the beginning, after whitespace, or after an opening bracket, never in email.
func ParseMentionRange(text string, caret int) (start int, query string, ok bool) {
	r := []rune(text)
	caret = min(max(caret, 0), len(r))
	start, ok = mentionStart(r, caret)
	if !ok {
		return 0, "", false
	}
	return start, string(r[start+1 : caret]), true
}

func mentionStart(r []rune, caret int) (int, bool) {
	for i := caret - 1; i >= 0 && !unicode.IsSpace(r[i]); i-- {
		if r[i] == '@' {
			if i == 0 || unicode.IsSpace(r[i-1]) || strings.ContainsRune("（([", r[i-1]) {
				return i, true
			}
			break
		}
	}
	return 0, false
}

// BuildMentionCompletion replaces only the active span ending at caret. One
// existing ASCII space after the caret is reused; the rest of the draft stays.
func BuildMentionCompletion(text string, caret int, token string) (string, int, bool) {
	r := []rune(text)
	caret = min(max(caret, 0), len(r))
	start, ok := mentionStart(r, caret)
	if !ok {
		return text, caret, false
	}
	end := caret
	if end < len(r) && r[end] == ' ' {
		end++
	}
	value := "@" + token + " "
	return string(r[:start]) + value + string(r[end:]), start + len([]rune(value)), true
}

// InsertMentionTrigger replaces the editor selection and separates the trigger
// from the preceding word so it cannot accidentally form an email address.
func InsertMentionTrigger(text string, start, end int) (string, int) {
	r := []rune(text)
	start, end = min(max(start, 0), len(r)), min(max(end, 0), len(r))
	if start > end {
		start, end = end, start
	}
	insert := "@"
	if start > 0 && !unicode.IsSpace(r[start-1]) {
		insert = " @"
	}
	return string(r[:start]) + insert + string(r[end:]), start + len(insert)
}

type MentionOption struct {
	Token, Label string
	Bot          bool // Bot candidates become atomic inline references in the composer.
}

// MentionEngine ranks a snapshot, without indexing a directory or changing the
// roster. Members retain host order, then the primary assistant, then files.
// Files are supplied in index order, used as the tie-break within each rank.
type MentionEngine struct{ Members, Files []string }

func (e MentionEngine) Options(query string) []MentionOption {
	var out []MentionOption
	q := strings.ToLower(query)
	for _, name := range e.Members {
		if strings.TrimSpace(name) != "" && strings.Contains(strings.ToLower(name), q) {
			out = append(out, MentionOption{Token: name, Label: "@" + name + " · 团队成员", Bot: true})
		}
	}
	if strings.Contains("bot sable mygo pilot 当前助手", q) {
		out = append(out, MentionOption{Token: "bot", Label: "@bot · Sable（当前助手）", Bot: true})
	}
	const fileLimit = 12
	for _, path := range FilterMentionFiles(e.Files, query, fileLimit) {
		out = append(out, MentionOption{Token: path, Label: "文件 · " + path})
	}
	return out
}

// FilterMentionFiles ranks path prefix, basename prefix, then substring. A path
// matching two ranks is returned once; the limit applies to files, not members.
func FilterMentionFiles(paths []string, query string, limit int) []string {
	if limit <= 0 || len(paths) == 0 {
		return nil
	}
	q := strings.ToLower(strings.TrimPrefix(query, "\x00"))
	if q == "" {
		return append([]string(nil), paths[:min(limit, len(paths))]...)
	}
	var out []string
	seen := make(map[string]bool)
	for _, match := range [...]func(string) bool{
		func(p string) bool { return strings.HasPrefix(p, q) },
		func(p string) bool { return strings.HasPrefix(filepath.Base(p), q) },
		func(p string) bool { return strings.Contains(p, q) },
	} {
		for _, p := range paths {
			if !seen[p] && match(strings.ToLower(p)) {
				seen[p] = true
				out = append(out, p)
				if len(out) == limit {
					return out
				}
			}
		}
	}
	return out
}
