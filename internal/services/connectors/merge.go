package connectors

import (
	"encoding/json"
	"fmt"
	"mygo-pilot/internal/protocol"
)

// EqualConfig treats omitted and empty optional maps/slices alike. JSON keys
// are sorted; values are compared locally and are never included in errors.
func EqualConfig(a, b protocol.McpServerConfig) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

// MergeEdits applies only the user's delta to a fresh resource snapshot. Other
// entries survive a stale/initially empty UI cache. Concurrent edits to the same
// entry are rejected instead of silently overwriting another view's changes.
func MergeEdits(base, next, current []protocol.McpServerConfig) ([]protocol.McpServerConfig, error) {
	index := func(items []protocol.McpServerConfig) (map[string]protocol.McpServerConfig, error) {
		out := map[string]protocol.McpServerConfig{}
		for _, item := range items {
			if _, ok := out[item.Name]; ok {
				return nil, fmt.Errorf("MCP 配置包含重复名字，请先刷新")
			}
			out[item.Name] = item
		}
		return out, nil
	}
	old, err := index(base)
	if err != nil {
		return nil, err
	}
	changed, err := index(next)
	if err != nil {
		return nil, err
	}
	fresh, err := index(current)
	if err != nil {
		return nil, err
	}
	conflict := func() ([]protocol.McpServerConfig, error) {
		return nil, fmt.Errorf("MCP 配置已被修改，请刷新后重试；当前草稿已保留")
	}
	out := make([]protocol.McpServerConfig, 0, len(current)+len(next))
	for _, item := range current {
		previous, wasPresent := old[item.Name]
		edited, keep := changed[item.Name]
		if !wasPresent {
			if keep && !EqualConfig(edited, item) {
				return conflict()
			}
			out = append(out, item)
			continue
		}
		if !keep {
			if !EqualConfig(previous, item) {
				return conflict()
			}
			continue
		}
		if EqualConfig(edited, previous) {
			out = append(out, item)
			continue
		}
		if !EqualConfig(item, previous) && !EqualConfig(item, edited) {
			return conflict()
		}
		out = append(out, edited)
	}
	for _, item := range next {
		if _, exists := fresh[item.Name]; exists {
			continue
		}
		if previous, existed := old[item.Name]; existed {
			if !EqualConfig(item, previous) {
				return conflict()
			}
			continue
		}
		out = append(out, item)
	}
	return out, nil
}
