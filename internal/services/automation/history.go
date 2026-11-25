// 运行历史（PP-05 Task 2）：每任务一个 runs-<taskID>.jsonl，新→旧读、
// 截断保留最近 200 条、损坏行跳过。
package automation

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RunRecord 是一次运行的历史记录。
type RunRecord struct {
	SessionID     string `json:"sessionId,omitempty"`
	RunID         string `json:"runId,omitempty"`
	ProjectRoot   string `json:"projectRoot,omitempty"`
	Manual        bool   `json:"manual,omitempty"`
	SessionConfig string `json:"sessionConfig,omitempty"`
	ID            string `json:"id"` // <taskID>-<seq>
	TaskID        string `json:"taskId"`
	StartAt       int64  `json:"startAt"` // Unix 毫秒
	EndAt         int64  `json:"endAt"`
	Status        string `json:"status"` // running | done | error
	Error         string `json:"error,omitempty"`
	// Summary 是输出摘要（前 200 字符；Runner 侧注入）。
	Summary string `json:"summary,omitempty"`
}

// History 是运行历史存取。
type History struct {
	dir string
	mu  sync.Mutex
}

// NewHistory 打开历史目录（dir 空 = 与 automations.json 同级 runs/）。
func NewHistory(dir string) *History { return &History{dir: dir} }

func (h *History) file(taskID string) string {
	return filepath.Join(h.dir, fmt.Sprintf("runs-%s.jsonl", taskID))
}

const historyKeep = 200

// Append 落一条记录。
func (h *History) Append(r RunRecord) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(h.dir, 0o755); err != nil {
		return err
	}
	// 读旧行（损坏行跳过）、前置新记录、截断写回（新→旧）。
	records := readRecords(h.file(r.TaskID))
	records = append([]RunRecord{r}, records...)
	if len(records) > historyKeep {
		records = records[:historyKeep]
	}
	var b strings.Builder
	for _, rec := range records {
		line, err := json.Marshal(rec)
		if err != nil {
			continue
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return h.write(r.TaskID, []byte(b.String()))
}

// Finish 把一条 running 记录改写为终态（按 ID 整行替换）。
func (h *History) Finish(id, taskID, status, errMsg, summary string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	records := readRecords(h.file(taskID))
	for i := range records {
		if records[i].ID == id {
			records[i].Status = status
			records[i].Error = errMsg
			records[i].Summary = summary
			records[i].EndAt = time.Now().UnixMilli()
		}
	}
	var b strings.Builder
	for _, rec := range records {
		line, err := json.Marshal(rec)
		if err != nil {
			continue
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return h.write(taskID, []byte(b.String()))
}

// List 按新→旧返回（损坏行跳过）。
func (h *History) List(taskID string) []RunRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return readRecords(h.file(taskID))
}

// readRecords 读 jsonl（无文件/损坏行跳过）。
func readRecords(path string) []RunRecord {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []RunRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var r RunRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err == nil && r.ID != "" {
			out = append(out, r)
		}
	}
	return out
}

// Update keeps record position stable while binding a session or settling a run.
func (h *History) Update(record RunRecord) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	records := readRecords(h.file(record.TaskID))
	found := false
	for i := range records {
		if records[i].ID == record.ID {
			records[i] = record
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("运行记录不存在")
	}
	var b strings.Builder
	for _, r := range records {
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return h.write(record.TaskID, []byte(b.String()))
}
func (h *History) write(taskID string, data []byte) error {
	if taskID == "" || filepath.Base(taskID) != taskID || strings.ContainsAny(taskID, "/\\") || taskID == "." || taskID == ".." {
		return fmt.Errorf("无效任务 ID")
	}
	f, err := os.CreateTemp(h.dir, ".run-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), h.file(taskID))
}
