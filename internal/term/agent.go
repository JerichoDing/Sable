package term

import (
	"sort"
	"sync"
	"time"
	"unicode/utf8"
)

// AgentOutputStatus describes the lifecycle of one Agent-side shell command.
type AgentOutputStatus string

const (
	AgentRunning AgentOutputStatus = "running"
	AgentDone    AgentOutputStatus = "done"
	AgentFailed  AgentOutputStatus = "failed"
)

// AgentOutput is a read-only projection of a command executed by Pi's Agent
// bash tool. It is deliberately separate from the user PTY: the Agent command
// is executed in the sidecar and its output is never sent to Terminal.Send.
type AgentOutput struct {
	SessionID  string
	ToolCallID string
	Command    string
	Output     string
	Status     AgentOutputStatus
	Error      string
	Truncated  bool
	UpdatedAt  time.Time
}

// AgentOutputSink is the small write surface Chat needs to project sidecar
// bash output. AgentOutputStore implements it and is safe for event/UI
// goroutines to share.
type AgentOutputSink interface {
	Start(sessionID, toolCallID, command string)
	Update(sessionID, toolCallID, output string, truncated bool)
	Finish(sessionID, toolCallID, output string, failed bool, truncated bool, err string)
}

const maxAgentOutputBytes = 50 * 1024

// AgentOutputStore keeps a bounded, thread-safe snapshot of Agent shell runs.
// The key includes the session so split sessions cannot overwrite each other.
type AgentOutputStore struct {
	mu      sync.RWMutex
	entries map[string]AgentOutput
	order   []string
}

func NewAgentOutputStore() *AgentOutputStore {
	return &AgentOutputStore{entries: make(map[string]AgentOutput)}
}

func agentOutputKey(sessionID, toolCallID string) string {
	return sessionID + "\x00" + toolCallID
}

func boundAgentOutput(s string) (string, bool) {
	if len(s) <= maxAgentOutputBytes {
		return s, false
	}
	cut := 0
	for _, r := range s {
		n := utf8.RuneLen(r)
		if cut+n > maxAgentOutputBytes {
			break
		}
		cut += n
	}
	return s[:cut] + "\n…（输出已截断）", true
}

func (s *AgentOutputStore) Start(sessionID, toolCallID, command string) {
	if s == nil || sessionID == "" || toolCallID == "" {
		return
	}
	key := agentOutputKey(sessionID, toolCallID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[key]; !ok {
		s.order = append(s.order, key)
	}
	s.entries[key] = AgentOutput{
		SessionID: sessionID, ToolCallID: toolCallID, Command: command,
		Status: AgentRunning, UpdatedAt: time.Now(),
	}
}

func (s *AgentOutputStore) Update(sessionID, toolCallID, output string, truncated bool) {
	s.update(sessionID, toolCallID, output, AgentRunning, truncated, "")
}

func (s *AgentOutputStore) Finish(sessionID, toolCallID, output string, failed bool, truncated bool, err string) {
	status := AgentDone
	if failed {
		status = AgentFailed
	}
	s.update(sessionID, toolCallID, output, status, truncated, err)
}

func (s *AgentOutputStore) update(sessionID, toolCallID, output string, status AgentOutputStatus, truncated bool, err string) {
	if s == nil || sessionID == "" || toolCallID == "" {
		return
	}
	key := agentOutputKey(sessionID, toolCallID)
	output, bounded := boundAgentOutput(output)
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		s.order = append(s.order, key)
		entry = AgentOutput{SessionID: sessionID, ToolCallID: toolCallID}
	}
	entry.Output = output
	entry.Status = status
	entry.Truncated = truncated || bounded
	entry.Error = err
	entry.UpdatedAt = time.Now()
	s.entries[key] = entry
}

// Snapshot returns records in stable insertion order. The returned slice and
// strings are independent of the store's internal map and order list.
func (s *AgentOutputStore) Snapshot() []AgentOutput {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AgentOutput, 0, len(s.order))
	for _, key := range s.order {
		if entry, ok := s.entries[key]; ok {
			out = append(out, entry)
		}
	}
	return out
}

// RecentSnapshot returns at most limit newest records while preserving newest
// first order for the read-only terminal view.
func (s *AgentOutputStore) RecentSnapshot(limit int) []AgentOutput {
	out := s.Snapshot()
	if limit <= 0 || len(out) <= limit {
		return reverseAgentOutputs(out)
	}
	return reverseAgentOutputs(out[len(out)-limit:])
}

func reverseAgentOutputs(in []AgentOutput) []AgentOutput {
	out := append([]AgentOutput(nil), in...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// Clear forgets only the read-only projection. It does not touch sidecar
// sessions or user PTYs.
func (s *AgentOutputStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.entries = make(map[string]AgentOutput)
	s.order = nil
	s.mu.Unlock()
}
