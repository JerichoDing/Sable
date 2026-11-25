// Package sessions 是 Pilot 旧会话（Electron 版 ~/.mygo-pilot/agent-sessions）
// 的只读兼容层（R-M1.5）：读兼容、不做双向写。mygo-pilot 自身的会话
// 由 Pi SDK SessionManager 落盘（sidecar 侧），不经本包。
package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Store 是旧会话仓库（目录默认 ~/.mygo-pilot/agent-sessions）。
type Store struct {
	sessionsDir string // 会话 JSONL 目录
	indexPath   string // 索引 agent-sessions.json
}

// New 是自定义位置的仓库构造（测试与迁移工具用）。
func New(sessionsDir, indexPath string) *Store {
	return &Store{sessionsDir: sessionsDir, indexPath: indexPath}
}

// DefaultStore 返回 ~/.mygo-pilot 下的默认仓库。
func DefaultStore() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".mygo-pilot")
	return &Store{
		sessionsDir: filepath.Join(root, "agent-sessions"),
		indexPath:   filepath.Join(root, "agent-sessions.json"),
	}, nil
}

// index 是 agent-sessions.json 的结构（只取列表页需要的字段）。
type index struct {
	Sessions []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		ChannelID string `json:"channelId"`
		ModelID   string `json:"modelId"`
		CreatedAt int64  `json:"createdAt"`
		UpdatedAt int64  `json:"updatedAt"`
	} `json:"sessions"`
}

// Summary 是旧会话列表项。
type Summary struct {
	ID        string
	Title     string
	Model     string
	UpdatedAt time.Time
}

// List 列出旧会话（按更新时间倒序）。索引缺失返回空列表（未使用过
// Pilot 的机器属正常）。
func (s *Store) List() ([]Summary, error) {
	data, err := os.ReadFile(s.indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.sessionsDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := make([]Summary, 0, len(idx.Sessions))
	for _, sess := range idx.Sessions {
		// 只列会话文件存在的（索引可能领先于清理）。
		if !validID(sess.ID) {
			continue
		}
		if info, err := root.Stat(sess.ID + ".jsonl"); err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, Summary{
			ID:        sess.ID,
			Title:     sess.Title,
			Model:     sess.ModelID,
			UpdatedAt: time.UnixMilli(sess.UpdatedAt),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// IDs are single path components, never paths from an imported index.
func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\\x00")
}

func (s *Store) file(id string) string { return filepath.Join(s.sessionsDir, id+".jsonl") }

// Message 是旧会话消息的投影（渲染需要的最小面）。
type Message struct {
	Role string // user | assistant
	Text string
	// Thinking 是 assistant 思考块合并（可折叠显示）。
	Thinking string
	// Tools 是 assistant 消息里的工具调用（name + 入参 JSON）。
	Tools []ToolUse
}

// ToolUse 是旧格式 tool_use 块。
type ToolUse struct {
	ID    string
	Name  string
	Input string
}

// rawLine 是 jsonl 一行的宽松解析（字段按需提取，未知字段忽略）。
type rawLine struct {
	Type    string `json:"type"` // user | assistant | toolResult | …
	Message *struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Think string          `json:"thinking"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

// Read 读一个旧会话的消息流（user/assistant；其余行忽略）。
// 文件不存在返回 os.ErrNotExist 包装。
func (s *Store) Read(id string) ([]Message, error) {
	if !validID(id) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(s.sessionsDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Root also rejects symlinks that escape the legacy session directory.
	data, err := root.ReadFile(id + ".jsonl")
	if err != nil {
		return nil, err
	}
	var out []Message
	for index, line := range splitLines(data) {
		if len(line) == 0 {
			continue
		}
		var raw rawLine
		if err := json.Unmarshal(line, &raw); err != nil {
			return nil, fmt.Errorf("会话记录第 %d 行损坏: %w", index+1, err)
		}
		if raw.Message == nil {
			continue
		}
		switch raw.Type {
		case "user", "assistant":
		default:
			continue
		}
		m := Message{Role: raw.Type}
		for _, b := range raw.Message.Content {
			switch b.Type {
			case "text":
				m.Text += b.Text
			case "thinking":
				if m.Thinking != "" {
					m.Thinking += "\n"
				}
				m.Thinking += b.Think
			case "tool_use":
				input := string(b.Input)
				if input == "" {
					input = "{}"
				}
				m.Tools = append(m.Tools, ToolUse{ID: b.ID, Name: b.Name, Input: input})
			}
		}
		out = append(out, m)
	}
	return out, nil
}

func splitLines(data []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			out = append(out, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}
