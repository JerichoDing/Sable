// Package workspace 是会话工作台服务（PP-04）：每个会话一个磁盘目录
// （~/.mygo-pilot/workspaces/<projectSlug>/<identityHash>/），承载计划、
// 生成产物与交接文件。约定对齐 docs/Proma对标规划.md PP-04——
// PP-11（压缩交接）与 PP-14（媒体白名单）复用该目录规范。
package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"mygo-pilot/internal/services/settings"
)

// Entry 是一个会话工作台目录（List 产物）。
type Entry struct {
	SessionID   string    // 展示用短 ID；身份未知的旧目录为目录名
	FullID      string    // 已验证的完整会话 ID；旧目录身份未知时为空
	ProjectRoot string    // 所属项目根（由 slug 反查不到，调用方传入）
	Path        string    // 工作台绝对路径
	Modified    time.Time // 目录 mtime
	Orphan      bool      // 会话已删（exists 闭包判定；标记不删除）
}

// Checkpoint 是一次 SDK compaction 的人类可读交接投影。
// 它不是 Agent 恢复真相源；恢复仍由 SDK session JSONL 完成。
type Checkpoint struct {
	SessionID            string
	Reason               string
	CreatedAt            time.Time
	Summary              string
	FirstKeptEntryID     string
	TokensBefore         int64
	EstimatedTokensAfter int64
	Details              any
}

// Workbench 是工作台服务；BaseRoot 可注入（测试）。
type Workbench struct{ base string }

// New 建服务；base 为空时用 ~/.sable/workspaces。
func New(base string) *Workbench {
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(settings.DataRoot(home), "workspaces")
	}
	return &Workbench{base: base}
}

// Base 返回工作台根（诊断/测试用）。
func (w *Workbench) Base() string { return w.base }

var unsafeRe = regexp.MustCompile(`[^a-zA-Z0-9-_.]+`)

// Slugify 项目根 → 安全目录名（稳定：同名清洗 + 路径哈希后缀）。
func Slugify(projectRoot string) string {
	name := unsafeRe.ReplaceAllString(projectRoot, "-")
	name = strings.Trim(name, "-.")
	if len(name) > 40 {
		name = name[:40]
	}
	if name == "" {
		name = "project"
	}
	sum := sha256.Sum256([]byte(projectRoot))
	return fmt.Sprintf("%s-%s", name, hex.EncodeToString(sum[:])[:6])
}

// shortID 只用于显示，不作为身份。
func shortID(sessionID string) string {
	if len(sessionID) <= 8 {
		return sessionID
	}
	return sessionID[:8]
}

// identity is separate from the user-editable handoff. Unknown legacy directories
// are left in place, listed as unknown, and never adopted from template text.
const identityFile = ".workspace-identity.json"

type identity struct {
	ProjectRoot string `json:"projectRoot"`
	SessionID   string `json:"sessionID"`
}

var ensureMu sync.Mutex // Serializes creation across Workbench instances in this process.

func identityName(projectRoot, sessionID string) string {
	data, _ := json.Marshal(identity{projectRoot, sessionID})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readIdentity(root *os.Root, rel string) (identity, error) {
	var id identity
	fi, err := root.Lstat(filepath.Join(rel, identityFile))
	if err != nil {
		return id, err
	}
	if !fi.Mode().IsRegular() {
		return id, fmt.Errorf("identity is not a regular file")
	}
	data, err := root.ReadFile(filepath.Join(rel, identityFile))
	if err != nil {
		return id, err
	}
	err = json.Unmarshal(data, &id)
	return id, err
}

// Ensure creates a full-hash workbench without adopting or overwriting unknown
// data. A pre-existing legacy directory is reused only with exact structured
// identity. An interrupted/cross-process in-flight identity creation may return
// an error; retry is safe once the creator finishes, but unknown data stays put.
func (w *Workbench) Ensure(projectRoot, sessionID string) (string, error) {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, "/\\\x00") {
		return "", fmt.Errorf("invalid session ID")
	}
	if err := os.MkdirAll(w.base, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(w.base)
	if err != nil {
		return "", err
	}
	defer root.Close()
	project := Slugify(projectRoot)
	if err := root.MkdirAll(project, 0700); err != nil {
		return "", err
	}
	want := identity{projectRoot, sessionID}
	rel := filepath.Join(project, identityName(projectRoot, sessionID))
	legacy := filepath.Join(project, shortID(sessionID))
	// Never follow a directory symlink when choosing an identity.
	if fi, err := root.Lstat(legacy); err == nil && fi.IsDir() {
		if id, err := readIdentity(root, legacy); err == nil && id == want {
			rel = legacy
		}
	}
	if _, err := root.Lstat(rel); errors.Is(err, os.ErrNotExist) {
		stage := filepath.Join(project, ".workspace-"+rand.Text())
		if err := root.Mkdir(stage, 0700); err != nil {
			return "", err
		}
		defer root.RemoveAll(stage)
		data, err := json.Marshal(want)
		if err != nil {
			return "", err
		}
		if err := root.WriteFile(filepath.Join(stage, identityFile), data, 0600); err != nil {
			return "", err
		}
		if err := root.Rename(stage, rel); err != nil {
			if _, existsErr := root.Lstat(rel); existsErr != nil {
				return "", err
			}
		}
	}
	fi, err := root.Lstat(rel)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("invalid workbench directory: %s", rel)
	}
	id, err := readIdentity(root, rel)
	if err != nil || id != want {
		return "", fmt.Errorf("unknown or conflicting workbench identity: %s", rel)
	}
	if err := root.Chmod(rel, 0700); err != nil {
		return "", err
	}
	if err := root.Chmod(filepath.Join(rel, identityFile), 0600); err != nil {
		return "", err
	}
	dir := filepath.Join(w.base, rel)
	for _, sub := range []string{"plans", "generated", filepath.Join("generated", "checkpoints"), filepath.Join("generated", "media")} {
		if err := root.MkdirAll(filepath.Join(rel, sub), 0o700); err != nil {
			return "", err
		}
	}
	handoff := filepath.Join(rel, "handoff.md")
	// Exclusive creation preserves edits even when concurrent Ensure calls race.
	f, err := root.OpenFile(handoff, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		content := fmt.Sprintf("# 会话工作台 %s\n\n> PP-04：本目录是该会话的计划/产物/交接落点。\n\n"+
			"- 项目：%s\n- 会话：%s\n- 创建：%s\n\n## plans/\n\n执行计划存放处。\n\n## generated/\n\n生成产物存放处。\n",
			shortID(sessionID), projectRoot, sessionID, time.Now().Format(time.RFC3339))
		_, writeErr := f.WriteString(content)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return dir, nil
}

// WriteCheckpoint 将一次成功 compaction 追加到 generated/checkpoints。
// 路径由 projectRoot/sessionID 重新 Ensure，避免 Chat 的异步工作台
// 回调尚未完成时丢失摘要。相同 session/reason/entry/summary 幂等，首次发布胜出。
// 旧时间戳命名 checkpoint 原样保留、不解析或迁移；升级后首次重试可能
// 额外生成一个稳定命名文件，此后不再重复（不能从可编辑 Markdown 可靠认定身份）。
func (w *Workbench) WriteCheckpoint(projectRoot, sessionID string, cp Checkpoint) (string, error) {
	if cp.SessionID != "" && cp.SessionID != sessionID {
		return "", fmt.Errorf("checkpoint session does not match target")
	}
	dir, err := w.Ensure(projectRoot, sessionID)
	if err != nil {
		return "", err
	}
	if cp.SessionID == "" {
		cp.SessionID = sessionID
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now()
	}
	root, err := os.OpenRoot(w.base)
	if err != nil {
		return "", err
	}
	defer root.Close()
	rel, err := filepath.Rel(w.base, dir)
	if err != nil {
		return "", err
	}
	checkpointDir := filepath.Join(rel, "generated", "checkpoints")
	if err := root.MkdirAll(checkpointDir, 0o700); err != nil {
		return "", err
	}
	body, err := formatCheckpoint(cp)
	if err != nil {
		return "", err
	}
	stable, _ := json.Marshal([]string{cp.SessionID, cp.Reason, cp.FirstKeptEntryID, cp.Summary})
	sum := sha256.Sum256(stable)
	name := "checkpoint-" + hex.EncodeToString(sum[:]) + ".md"
	target := filepath.Join(checkpointDir, name)
	if fi, err := root.Lstat(target); err == nil {
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("checkpoint target is not a regular file")
		}
		return filepath.Join(w.base, target), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	tmpName := filepath.Join(checkpointDir, ".checkpoint-"+rand.Text()+".tmp")
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(tmpName)
	if _, err := tmp.WriteString(body); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := root.Link(tmpName, target); err != nil {
		if errors.Is(err, os.ErrExist) {
			if fi, statErr := root.Lstat(target); statErr == nil && fi.Mode().IsRegular() {
				return filepath.Join(w.base, target), nil
			}
		}
		return "", err
	}
	return filepath.Join(w.base, target), nil
}

func formatCheckpoint(cp Checkpoint) (string, error) {
	var b strings.Builder
	b.WriteString("# Context checkpoint\n\n")
	fmt.Fprintf(&b, "- Session: %s\n- Reason: %s\n- Created: %s\n- First kept entry: %s\n- Tokens before: %d\n- Estimated tokens after: %d\n\n", cp.SessionID, cp.Reason, cp.CreatedAt.Format(time.RFC3339), cp.FirstKeptEntryID, cp.TokensBefore, cp.EstimatedTokensAfter)
	b.WriteString("## Summary\n\n")
	b.WriteString(cp.Summary)
	b.WriteString("\n")
	if cp.Details != nil {
		details, err := json.MarshalIndent(cp.Details, "", "  ")
		if err != nil {
			return "", err
		}
		b.WriteString("\n## Details\n\n```json\n")
		b.Write(details)
		b.WriteString("\n```\n")
	}
	return b.String(), nil
}

// List 列出某项目的全部工作台目录（mtime 降序）。exists 用于孤儿标记
// （nil = 全部不标孤儿）。
func (w *Workbench) List(projectRoot string, exists func(sessionID string) bool) ([]Entry, error) {
	root, err := os.OpenRoot(w.base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	project := Slugify(projectRoot)
	fi, err := root.Lstat(project)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("project is not a directory")
	}
	f, err := root.Open(project)
	if err != nil {
		return nil, err
	}
	dirents, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, d := range dirents {
		if !d.IsDir() {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		rel := filepath.Join(project, d.Name())
		e := Entry{SessionID: d.Name(), ProjectRoot: projectRoot, Path: filepath.Join(w.base, rel), Modified: fi.ModTime()}
		id, err := readIdentity(root, rel)
		if err == nil && id.ProjectRoot != projectRoot {
			continue
		} // A legacy slug can collide.
		if err == nil && id.ProjectRoot == projectRoot && id.SessionID != "" {
			e.FullID = id.SessionID
			e.SessionID = shortID(id.SessionID)
			if exists != nil {
				e.Orphan = !exists(id.SessionID)
			}
		} else {
			// Unknown legacy data remains visible but never resolves to a live session.
			e.Orphan = true
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}
