package collab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"sable/internal/pi"
	"sable/internal/protocol"
)

// NativeHost exposes capability "collab" over NativeBridge v2.
// Team Bot sessions (scope.Scope != nil) and child delegation sessions
// (scope.TriggeredBy == "delegation") are strictly forbidden from spawning delegations.
type NativeHost struct {
	coord *Coordinator
}

// NewNativeHost constructs a NativeHost backed by coord.
func NewNativeHost(coord *Coordinator) *NativeHost {
	return &NativeHost{coord: coord}
}

func isReadOnlyAction(action string) bool {
	switch action {
	case "list", "list_delegations",
		"get", "get_delegation_results",
		"status",
		"models", "list_available_agent_models":
		return true
	default:
		return false
	}
}

func decodeArgs[T any](raw any) (T, error) {
	var v T
	if raw == nil {
		return v, nil
	}
	var data []byte
	switch r := raw.(type) {
	case json.RawMessage:
		if len(r) == 0 {
			return v, nil
		}
		data = r
	case []byte:
		if len(r) == 0 {
			return v, nil
		}
		data = r
	default:
		var err error
		data, err = json.Marshal(raw)
		if err != nil {
			return v, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return v, nil
}

// Handle implements pi.NativeHandler for capability "collab".
func (h *NativeHost) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if h == nil || h.coord == nil {
		return nil, errors.New("collaboration coordinator unavailable")
	}
	if call.Capability != "collab" {
		return nil, fmt.Errorf("%w: unsupported capability %q", ErrForbidden, call.Capability)
	}
	// Team Bot sessions must use team collaboration tools (group_handoff / message_bot / group_goal),
	// never single-chat delegations.
	if scope.Scope != nil {
		return nil, ErrTeamBotForbidden
	}
	// Prevent recursive delegation from child sessions.
	if scope.TriggeredBy == "delegation" {
		return nil, ErrRecursiveDelegation
	}

	action := strings.TrimSpace(call.Action)
	if scope.ReadOnly && !isReadOnlyAction(action) {
		return nil, fmt.Errorf("%w: plan mode forbids collab.%s", ErrForbidden, action)
	}

	switch action {
	case "models", "list_available_agent_models":
		models, err := h.coord.ListModels(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"models": models}, nil

	case "delegate", "delegate_agent":
		in, err := decodeArgs[struct {
			ToolCallID     string `json:"toolCallId,omitempty"`
			Task           string `json:"task"`
			Title          string `json:"title,omitempty"`
			Role           string `json:"role,omitempty"`
			ExpectedOutput string `json:"expectedOutput,omitempty"`
			ModelID        string `json:"modelId,omitempty"`
			Model          string `json:"model,omitempty"`
			ThinkingLevel  string `json:"thinkingLevel,omitempty"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		modelID := strings.TrimSpace(in.ModelID)
		if modelID == "" {
			modelID = strings.TrimSpace(in.Model)
		}
		d, err := h.coord.Start(ctx, StartRequest{
			ParentSessionID: scope.SessionID,
			ProjectRoot:     scope.ProjectRoot,
			AttachedDirs:    scope.AttachedDirs,
			ParentReadOnly:  scope.ReadOnly,
			ToolCallID:      in.ToolCallID,
			Item: StartItem{
				Task:           in.Task,
				Title:          in.Title,
				Role:           in.Role,
				ExpectedOutput: in.ExpectedOutput,
				ModelID:        modelID,
				ThinkingLevel:  in.ThinkingLevel,
			},
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"delegation": d}, nil

	case "delegate_batch", "delegate_agents":
		in, err := decodeArgs[struct {
			ToolCallID    string `json:"toolCallId,omitempty"`
			SharedContext string `json:"sharedContext,omitempty"`
			Items         []struct {
				Task           string `json:"task"`
				Title          string `json:"title,omitempty"`
				Role           string `json:"role,omitempty"`
				ExpectedOutput string `json:"expectedOutput,omitempty"`
				ModelID        string `json:"modelId,omitempty"`
				Model          string `json:"model,omitempty"`
				ThinkingLevel  string `json:"thinkingLevel,omitempty"`
			} `json:"items"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		items := make([]StartItem, len(in.Items))
		for i, it := range in.Items {
			modelID := strings.TrimSpace(it.ModelID)
			if modelID == "" {
				modelID = strings.TrimSpace(it.Model)
			}
			items[i] = StartItem{
				Task:           it.Task,
				Title:          it.Title,
				Role:           it.Role,
				ExpectedOutput: it.ExpectedOutput,
				ModelID:        modelID,
				ThinkingLevel:  it.ThinkingLevel,
			}
		}
		list, err := h.coord.StartBatch(ctx, StartBatchRequest{
			ParentSessionID: scope.SessionID,
			ProjectRoot:     scope.ProjectRoot,
			AttachedDirs:    scope.AttachedDirs,
			ParentReadOnly:  scope.ReadOnly,
			ToolCallID:      in.ToolCallID,
			SharedContext:   in.SharedContext,
			Items:           items,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"delegations": list}, nil

	case "wait", "wait_for_delegations":
		in, err := decodeArgs[WaitRequest](call.Args)
		if err != nil {
			return nil, err
		}
		in.ParentSessionID = scope.SessionID
		return h.coord.Wait(ctx, in)

	case "list", "list_delegations":
		in, err := decodeArgs[ListRequest](call.Args)
		if err != nil {
			return nil, err
		}
		in.ParentSessionID = scope.SessionID
		return h.coord.List(ctx, in)

	case "get", "get_delegation_results":
		in, err := decodeArgs[GetResultsRequest](call.Args)
		if err != nil {
			return nil, err
		}
		in.ParentSessionID = scope.SessionID
		return h.coord.GetResults(ctx, in)

	case "set_thinking_level", "set_delegation_thinking_level":
		in, err := decodeArgs[struct {
			ID            string `json:"id"`
			ThinkingLevel string `json:"thinkingLevel"`
			Level         string `json:"level"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		level := strings.TrimSpace(in.ThinkingLevel)
		if level == "" {
			level = strings.TrimSpace(in.Level)
		}
		return h.coord.SetThinkingLevel(ctx, scope.SessionID, in.ID, level)

	case "stop", "stop_delegation":
		in, err := decodeArgs[struct {
			ID string `json:"id"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		d, err := h.coord.Stop(ctx, scope.SessionID, in.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"delegation": d}, nil

	case "stop_batch", "stop_delegations":
		in, err := decodeArgs[struct {
			IDs []string `json:"ids"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		res, err := h.coord.StopBatch(ctx, scope.SessionID, in.IDs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"results": res}, nil

	case "answer", "answer_delegation_question":
		in, err := decodeArgs[AnswerQuestionRequest](call.Args)
		if err != nil {
			return nil, err
		}
		in.ParentSessionID = scope.SessionID
		d, err := h.coord.AnswerQuestion(ctx, in)
		if err != nil {
			return nil, err
		}
		return map[string]any{"delegation": d}, nil

	case "continue", "continue_delegation":
		in, err := decodeArgs[ContinueRequest](call.Args)
		if err != nil {
			return nil, err
		}
		in.ParentSessionID = scope.SessionID
		d, err := h.coord.Continue(ctx, in)
		if err != nil {
			return nil, err
		}
		return map[string]any{"delegation": d}, nil

	case "boundary":
		in, err := decodeArgs[BoundaryRequest](call.Args)
		if err != nil {
			return nil, err
		}
		return h.coord.Boundary(ctx, scope.SessionID, in)

	case "status":
		return h.coord.Status(ctx, scope.SessionID)

	default:
		return nil, fmt.Errorf("%w: unknown collab action %q", ErrInvalid, action)
	}
}
