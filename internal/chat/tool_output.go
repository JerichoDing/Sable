package chat

import (
	"encoding/json"
)

// AgentOutputSink is implemented by the terminal page's read-only Agent
// projection. Chat owns the only Client.Events consumer and forwards snapshots
// here; the terminal page must never read the sidecar event channel itself.
type AgentOutputSink interface {
	Start(sessionID, toolCallID, command string)
	Update(sessionID, toolCallID, output string, truncated bool)
	Finish(sessionID, toolCallID, output string, failed bool, truncated bool, err string)
}

type agentToolOutput struct {
	Text      string
	Truncated bool
}

type agentToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text,omitempty"`
	} `json:"content"`
	Details *struct {
		Truncation json.RawMessage `json:"truncation,omitempty"`
	} `json:"details,omitempty"`
}

// shellToolOutput extracts the human-readable text returned by Pi's bash and
// powershell tools. Pi 0.85.1 returns MCP-like content blocks, not stdout and
// stderr fields. Invalid/non-standard results intentionally fall back to the
// original JSON so other tools retain their existing diagnostics.
func shellToolOutput(raw string) agentToolOutput {
	if raw == "" {
		return agentToolOutput{}
	}
	var result agentToolResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Content == nil {
		return agentToolOutput{Text: raw}
	}
	var text string
	for _, block := range result.Content {
		if block.Type == "text" {
			text += block.Text
		}
	}
	if text == "" && len(result.Content) > 0 {
		return agentToolOutput{Text: raw}
	}
	truncated := result.Details != nil && len(result.Details.Truncation) > 0 && string(result.Details.Truncation) != "null"
	return agentToolOutput{Text: text, Truncated: truncated}
}

func isShellTool(name string) bool {
	return name == "bash" || name == "powershell"
}

func shellCommand(input string) string {
	var args struct {
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(input), &args) == nil && args.Command != "" {
		return args.Command
	}
	return input
}
