// Package review reads mygo-pilot Pi JSONL evidence without creating an Agent,
// changing its context, or loading the entire session archive into memory.
package review

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-pilot/internal/services/settings"
)

const (
	PageSize     = 50
	TextLimit    = 4096 // Unicode codepoints per record, with explicit truncation.
	MaxLineBytes = 1024 * 1024
	maxPageLines = 200
	maxPageBytes = 2 * 1024 * 1024
	maxFiles     = 10000
)

// Root is the sessions directory, not the agent directory. Empty uses the
// product's own namespace; never falls back to Electron/Pilot or ~/.pi.
type Store struct{ Root string }

func New(root string) *Store { return &Store{Root: root} }

type Query struct {
	ProjectRoot string
	Start, End  time.Time
	Offset      int
}
type Session struct {
	ID, File, Path, ProjectRoot, Version string
	Modified                             time.Time
	Size                                 int64
	identity                             os.FileInfo // in-process listing snapshot, not a caller-supplied path
}
type ListPage struct {
	Sessions       []Session
	Total, Skipped int
	HasMore        bool
}
type Cursor struct {
	Version string
	Offset  int64
	Line    int
}
type ReadPage struct {
	Entries  []Evidence
	Next     Cursor
	HasMore  bool
	Warnings []string
}
type Evidence struct {
	Line                          int
	EntryID, ParentID, Role, Text string
	ToolNames                     []string
	Truncated                     bool
}
type rawEntry struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	ParentID string `json:"parentId"`
	Cwd      string `json:"cwd"`
	Summary  string `json:"summary"`
	Message  *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}
type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Name string `json:"name"`
}

// SDK-compatible locator; header.cwd below is authoritative because the SDK
// encoding can collide (a/b and a-b). No Agent/session lifecycle is duplicated.
func encodeCwd(root string) string {
	if strings.HasPrefix(root, "/") || strings.HasPrefix(root, "\\") {
		root = root[1:]
	}
	return "--" + strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(root) + "--"
}
func validProject(root string) error {
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return errors.New("项目根必须是规范化绝对路径")
	}
	return nil
}
func (s *Store) directory(project string) (string, error) {
	if err := validProject(project); err != nil {
		return "", err
	}
	base := s.Root
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(settings.DataRoot(home), "agent", "sessions")
	}
	// Resolve ancestors once, then disallow redirected project directories.
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, encodeCwd(project))
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if real != dir {
		return "", errors.New("会话目录不能是符号链接")
	}
	return dir, nil
}

// openDirectory anchors traversal to a directory descriptor. os.Root prevents
// an intermediate symlink swap from redirecting subsequent file opens outside it.
func (s *Store) openDirectory(project string) (*os.Root, string, error) {
	dir, err := s.directory(project)
	if err != nil {
		return nil, "", err
	}
	base, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, "", err
	}
	defer base.Close()
	name := filepath.Base(dir)
	before, err := base.Lstat(name)
	if err != nil {
		return nil, "", err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("会话目录不是普通目录")
	}
	root, err := base.OpenRoot(name)
	if err != nil {
		return nil, "", err
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, "", errors.New("会话目录被替换")
	}
	return root, dir, nil
}
func directoryUnchanged(root *os.Root, path string) bool {
	opened, err := root.Stat(".")
	if err != nil {
		return false
	}
	current, err := os.Lstat(path)
	return err == nil && current.IsDir() && os.SameFile(opened, current)
}
func version(info os.FileInfo) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", info.Size(), info.ModTime().UnixNano(), info.Mode())))
	return fmt.Sprintf("%x", sum[:16])
}
func validFile(file string) bool {
	return file != "" && filepath.Base(file) == file && !strings.ContainsAny(file, "/\\:") && strings.HasSuffix(file, ".jsonl")
}
func openFile(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("会话源必须是普通文件，拒绝符号链接")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, nil, errors.New("会话文件被替换")
	}
	return f, after, nil
}
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > limit {
			return nil, errors.New("单条 JSONL 记录超过读取上限，无法完整回顾")
		}
		line = append(line, chunk...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF && len(line) > 0 {
			return line, nil
		}
		return line, err
	}
}
func header(f *os.File, project string) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	line, err := readLine(bufio.NewReaderSize(f, 4096), 64*1024)
	if err != nil {
		return "", err
	}
	var h rawEntry
	if json.Unmarshal(line, &h) != nil || h.Type != "session" || h.ID == "" || filepath.Clean(h.Cwd) != project {
		return "", errors.New("会话头无效或不属于当前项目")
	}
	return h.ID, nil
}

// List scans headers only, not conversation bodies. Range is mtime [Start,End).
func (s *Store) List(ctx context.Context, q Query) (ListPage, error) {
	var result ListPage
	if q.Offset < 0 || (!q.Start.IsZero() && !q.End.IsZero() && !q.Start.Before(q.End)) {
		return result, errors.New("无效的日期范围或分页")
	}
	root, dir, err := s.openDirectory(q.ProjectRoot)
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return result, err
	}
	defer d.Close()
	var items []Session
	scanned := 0
	for {
		entries, err := d.ReadDir(100)
		if err != nil && err != io.EOF {
			return result, err
		}
		for _, ent := range entries {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			scanned++
			if scanned > maxFiles {
				return result, errors.New("会话目录超过 10000 项，停止扫描")
			}
			if !validFile(ent.Name()) {
				continue
			}
			path := filepath.Join(dir, ent.Name())
			f, info, e := openFile(root, ent.Name())
			if e != nil {
				result.Skipped++
				continue
			}
			id, e := header(f, q.ProjectRoot)
			f.Close()
			if e != nil {
				result.Skipped++
				continue
			}
			if !q.Start.IsZero() && info.ModTime().Before(q.Start) {
				continue
			}
			if !q.End.IsZero() && !info.ModTime().Before(q.End) {
				continue
			}
			items = append(items, Session{ID: id, File: ent.Name(), Path: path, ProjectRoot: q.ProjectRoot, Version: version(info), Modified: info.ModTime(), Size: info.Size(), identity: info})
		}
		if err == io.EOF {
			break
		}
	}
	if !directoryUnchanged(root, dir) {
		return result, errors.New("会话目录发生变化，请重新加载")
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Modified.Equal(items[j].Modified) {
			return items[i].File < items[j].File
		}
		return items[i].Modified.After(items[j].Modified)
	})
	result.Total = len(items)
	from := min(q.Offset, len(items))
	to := min(from+PageSize, len(items))
	result.Sessions = items[from:to]
	result.HasMore = to < len(items)
	return result, nil
}

// Read advances by byte offset and physical JSONL line. A changed source fails
// instead of combining pages from different versions. It does not resolve the
// active SDK branch: all recorded messages are evidence, with parent IDs kept.
func (s *Store) Read(ctx context.Context, meta Session, cursor Cursor) (ReadPage, error) {
	var page ReadPage
	if !validFile(meta.File) {
		return page, errors.New("非法会话文件标识")
	}
	root, dir, err := s.openDirectory(meta.ProjectRoot)
	if err != nil {
		return page, err
	}
	defer root.Close()
	f, info, err := openFile(root, meta.File)
	if err != nil {
		return page, err
	}
	defer f.Close()
	ver := version(info)
	if meta.identity == nil || !os.SameFile(meta.identity, info) || meta.Version == "" || meta.Version != ver || (cursor.Version != "" && cursor.Version != ver) {
		return page, errors.New("会话已变化，请重新加载列表")
	}
	id, err := header(f, meta.ProjectRoot)
	if err != nil {
		return page, err
	}
	if id != meta.ID {
		return page, errors.New("会话 ID 不匹配")
	}
	if cursor.Offset < 0 || cursor.Offset > info.Size() || cursor.Line < 0 || (cursor.Offset > 0 && cursor.Version == "") {
		return page, errors.New("无效的证据游标")
	}
	if cursor.Offset > 0 && cursor.Offset < info.Size() {
		var prev [1]byte
		if _, err := f.ReadAt(prev[:], cursor.Offset-1); err != nil || prev[0] != '\n' {
			return page, errors.New("游标未对齐 JSONL 行")
		}
	}
	if _, err := f.Seek(cursor.Offset, io.SeekStart); err != nil {
		return page, err
	}
	reader := bufio.NewReaderSize(f, 32*1024)
	next := Cursor{Version: ver, Offset: cursor.Offset, Line: cursor.Line}
	for n := 0; n < maxPageLines && len(page.Entries) < PageSize && next.Offset-cursor.Offset < maxPageBytes; n++ {
		if err := ctx.Err(); err != nil {
			return ReadPage{}, err
		}
		raw, err := readLine(reader, MaxLineBytes)
		if err == io.EOF {
			break
		}
		if err != nil {
			return ReadPage{}, err
		}
		next.Offset += int64(len(raw))
		next.Line++
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var entry rawEntry
		if json.Unmarshal(raw, &entry) != nil {
			page.Warnings = append(page.Warnings, fmt.Sprintf("JSONL 第 %d 行损坏，已跳过", next.Line))
			continue
		}
		ev, ok, warn := extract(next.Line, entry)
		if warn != "" {
			page.Warnings = append(page.Warnings, warn)
		}
		if ok {
			page.Entries = append(page.Entries, ev)
		}
	}
	after, err := f.Stat()
	if err != nil {
		return ReadPage{}, err
	}
	currentPath, err := root.Lstat(meta.File)
	if err != nil || !directoryUnchanged(root, dir) || !os.SameFile(info, currentPath) || version(after) != ver {
		return ReadPage{}, errors.New("读取期间会话发生变化，请重新加载")
	}
	page.Next = next
	page.HasMore = next.Offset < info.Size()
	return page, nil
}
func extract(line int, e rawEntry) (Evidence, bool, string) {
	ev := Evidence{Line: line, EntryID: e.ID, ParentID: e.ParentID}
	warn := func(message string) (Evidence, bool, string) {
		return ev, false, fmt.Sprintf("JSONL 第 %d 行：%s", line, message)
	}
	var warning string
	switch e.Type {
	case "session", "model_change", "thinking_level_change", "session_info", "label":
		return ev, false, "" // known metadata, intentionally excluded
	case "compaction":
		ev.Role = "compaction"
		ev.Text = e.Summary
	case "message":
		if e.Message == nil {
			return warn("缺少 message，未提取")
		}
		ev.Role = e.Message.Role
		if ev.Role != "user" && ev.Role != "assistant" && ev.Role != "toolResult" {
			return warn("不支持的 message role，未提取")
		}
		raw := bytes.TrimSpace(e.Message.Content)
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			return warn("缺少 content，未提取")
		}
		if json.Unmarshal(raw, &ev.Text) != nil {
			var blocks []block
			if json.Unmarshal(raw, &blocks) != nil {
				return warn("content 格式不受支持")
			}
			var builder strings.Builder
			remaining := TextLimit
			for _, b := range blocks {
				switch b.Type {
				case "text":
					// Clip during accumulation, not after quadratic string concatenation.
					part, cut := clip(b.Text, remaining)
					builder.WriteString(part)
					remaining -= utf8.RuneCountInString(part)
					ev.Truncated = ev.Truncated || cut
				case "toolCall", "tool_use":
					if len(ev.ToolNames) < 100 {
						name, cut := clip(b.Name, 128)
						ev.ToolNames = append(ev.ToolNames, name)
						ev.Truncated = ev.Truncated || cut
					} else {
						ev.Truncated = true
					}
				case "thinking", "image", "redacted_thinking": // intentionally private/binary
				default:
					warning = fmt.Sprintf("JSONL 第 %d 行存在未知 content block，未提取该块", line)
				}
			}
			ev.Text = builder.String()
		}
	default:
		return warn("未提取的 entry type（包括扩展/分支摘要等）")
	}
	var cut bool
	ev.Text, cut = clip(ev.Text, TextLimit)
	ev.Truncated = ev.Truncated || cut
	ev.EntryID, _ = clip(ev.EntryID, 128)
	ev.ParentID, _ = clip(ev.ParentID, 128)
	return ev, ev.Text != "" || len(ev.ToolNames) > 0, warning
}
func clip(s string, n int) (string, bool) {
	count := 0
	for i := range s {
		if count == n {
			return s[:i], true
		}
		count++
	}
	return s, false
}
