package review

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxReportBytes = 32 * 1024 * 1024
const maxReportPages = 512

// FileURL encodes local paths as links; raw paths are never interpolated into
// Markdown URL syntax or fed to a shell.
func FileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}
func fence(text string) string {
	longest, run := 0, 0
	for _, c := range text {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	delim := strings.Repeat("`", max(3, longest+1))
	return delim + "text\n" + text + "\n" + delim + "\n\n"
}

type boundedWriter struct {
	io.Writer
	n   int64
	err error
}

func (w *boundedWriter) put(text string) {
	if w.err != nil {
		return
	}
	if w.n+int64(len(text)) > maxReportBytes {
		w.err = fmt.Errorf("报告超过 32 MiB，请缩小选择范围")
		return
	}
	n, err := io.WriteString(w.Writer, text)
	w.n += int64(n)
	w.err = err
}

// Export reads every evidence page before publishing a unique report in the
// selected project root. Failure leaves no published/partial report. Selection
// uses file mtime; the report includes all recorded branches, not just the SDK's
// current leaf context. It performs no LLM inference or external transmission.
func (s *Store) Export(ctx context.Context, q Query, sessions []Session) (path string, err error) {
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = validProject(q.ProjectRoot); err != nil {
		return "", err
	}
	if len(sessions) == 0 || len(sessions) > 20 {
		return "", fmt.Errorf("请选择 1–20 个会话")
	}
	seen := map[string]bool{}
	for _, m := range sessions {
		if m.ProjectRoot != q.ProjectRoot || !validFile(m.File) || seen[m.File] {
			return "", fmt.Errorf("会话选择包含错配、无效或重复项")
		}
		if (!q.Start.IsZero() && m.Modified.Before(q.Start)) || (!q.End.IsZero() && !m.Modified.Before(q.End)) {
			return "", fmt.Errorf("会话不在所选时间范围")
		}
		seen[m.File] = true
	}
	tmp, err := os.CreateTemp(q.ProjectRoot, ".session-review-*.tmp")
	if err != nil {
		return "", err
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	w := &boundedWriter{Writer: tmp}
	w.put("# 会话证据回顾\n\n")
	w.put("本报告离线生成，未调用模型、未执行历史工具。日期范围筛选会话文件最后更新时间；所选会话的正文读取完整记录范围，包含所有已记录分支，不等同于当前 Agent 上下文。\n\n")
	w.put("**证据局限：** 助手陈述与工具输出未独立验证；不会据此判断任务已完成。thinking、工具参数、图片二进制不导出。正文每条最多 4096 字符，超限明确标注。报告可能包含敏感业务文本，请核对后再分享。\n\n")
	w.put(fence("项目：" + q.ProjectRoot + "\n生成：" + time.Now().Format(time.RFC3339) + "\n会话更新时间筛选：[" + dateBound(q.Start) + ", " + dateBound(q.End) + ")"))
	total, warnings, cut := 0, 0, 0
	counts := map[string]int{}
	for i, meta := range sessions {
		w.put(fmt.Sprintf("## 会话 %d\n\n", i+1))
		// Reconstruct the trusted source locator; don't trust a caller-supplied Path.
		dir, e := s.directory(meta.ProjectRoot)
		if e != nil {
			return "", e
		}
		source := FileURL(filepath.Join(dir, meta.File))
		w.put(fmt.Sprintf("[打开原始 JSONL](%s)\n\n", source))
		w.put(fence("Session ID: " + meta.ID + "\n更新时间：" + meta.Modified.Format(time.RFC3339)))
		var cursor Cursor
		for pages := 0; ; pages++ {
			if pages >= maxReportPages {
				return "", fmt.Errorf("单会话超过 %d 页，请缩小回顾范围", maxReportPages)
			}
			page, e := s.Read(ctx, meta, cursor)
			if e != nil {
				return "", e
			}
			for _, ev := range page.Entries {
				total++
				counts[ev.Role]++
				w.put(fmt.Sprintf("### %s · JSONL 行 %d\n\n[源文件（定位第 %d 行）](%s)\n\n", ev.Role, ev.Line, ev.Line, source))
				w.put(fence("Entry ID: " + ev.EntryID + "\nParent ID: " + ev.ParentID + "\n工具调用名称：" + strings.Join(ev.ToolNames, ", ")))
				if ev.Text != "" {
					w.put(fence(ev.Text))
				}
				if ev.Truncated {
					cut++
					w.put("> 本条证据已截断，请按行号核对原始 JSONL。\n\n")
				}
			}
			for _, warning := range page.Warnings {
				warnings++
				w.put(fence("读取警告：" + warning))
			}
			if w.err != nil {
				return "", w.err
			}
			if !page.HasMore {
				break
			}
			if page.Next.Offset <= cursor.Offset {
				return "", fmt.Errorf("证据游标未推进")
			}
			cursor = page.Next
		}
	}
	w.put(fmt.Sprintf("## 可核对的观察结果\n\n已遍历 %d 个所选会话，提取 %d 条证据：用户 %d，助手 %d，工具结果 %d，压缩摘要 %d。\n\n读取警告 %d 条，截断证据 %d 条。计数仅指本报告的投影记录，不代表任务完成数。\n\n", len(sessions), total, counts["user"], counts["assistant"], counts["toolResult"], counts["compaction"], warnings, cut))
	w.put("## 待核验事项\n\n- 助手关于完成、通过或发布的陈述，需要对应工具结果及当前项目状态验证。\n- 警告和截断位置必须回到原始 JSONL 检查；不能据此断言缺失记录不存在。\n- 本报告不将不同分支的陈述合并为当前有效决策。\n")
	if w.err != nil {
		return "", w.err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	// Recheck every source at publication, including files finished earlier.
	// This is an optimistic local snapshot, not a lock on externally writable files.
	for _, meta := range sessions {
		if _, e := s.Read(ctx, meta, Cursor{Version: meta.Version, Offset: meta.Size}); e != nil {
			return "", e
		}
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return "", err
	}
	path = filepath.Join(q.ProjectRoot, fmt.Sprintf("session-review-%s-%x.md", time.Now().Format("20060102-150405"), nonce))
	// Hard-link publish is atomic and fails if the destination exists. Both files
	// reside on the same filesystem; no overwrite window or partial final file.
	if err = os.Link(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}
func dateBound(t time.Time) string {
	if t.IsZero() {
		return "不限"
	}
	return t.Format(time.RFC3339)
}
