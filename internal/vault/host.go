package vault

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"sable/internal/pi"
	"sable/internal/protocol"
)

const (
	// CapabilityVault is the native RPC capability name handled by NativeHost.
	CapabilityVault = "vault"
	// ActionOpen is the native action name for Agent-initiated document presentation.
	ActionOpen = "open"
)

// OpenArgs defines the payload accepted by native capability "vault", action "open".
type OpenArgs struct {
	RelativePath string `json:"relativePath,omitempty"`
	Path         string `json:"path,omitempty"`
	Kind         string `json:"kind,omitempty"` // "file" (default) | "folder"
	Heading      string `json:"heading,omitempty"`
}

// NativeHost implements pi.NativeHandler for the "vault" capability.
type NativeHost struct {
	service *Service
}

// NewNativeHost constructs a NativeHost backed by service.
func NewNativeHost(service *Service) *NativeHost {
	return &NativeHost{service: service}
}

// Handler returns the pi.NativeHandler function bound to this NativeHost.
func (h *NativeHost) Handler() pi.NativeHandler {
	return h.Handle
}

// Handle dispatches native RPC calls for capability "vault".
// Action "open" rejects automation and delegation triggers, validates the
// active vault and document path, and performs the 8s UI presentation handshake.
func (h *NativeHost) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if call.Capability != CapabilityVault {
		return nil, fmt.Errorf("%w: unsupported native capability %q", ErrPermissionDenied, call.Capability)
	}
	if h == nil || h.service == nil {
		return nil, fmt.Errorf("%w: vault service is unavailable", ErrVaultUnavailable)
	}

	switch call.Action {
	case ActionOpen:
		return h.handleOpen(ctx, scope, call)
	default:
		return nil, fmt.Errorf("%w: unsupported vault native action %q", ErrInvalidPath, call.Action)
	}
}

func (h *NativeHost) handleOpen(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if isRejectedTrigger(scope.TriggeredBy) {
		return nil, fmt.Errorf("%w: vault.open is disabled for %q sessions", ErrPermissionDenied, strings.TrimSpace(scope.TriggeredBy))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	args, err := decodeOpenArgs(call.Args)
	if err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "file"
	}
	rel := strings.TrimSpace(args.RelativePath)
	if rel == "" {
		rel = strings.TrimSpace(args.Path)
	}

	var normRel string
	switch kind {
	case "file":
		if rel == "" {
			return nil, fmt.Errorf("%w: relativePath is required", ErrInvalidPath)
		}
		normRel, err = NormalizeRelativePath(rel)
		if err != nil {
			return nil, err
		}
		if !hasMarkdownExt(normRel) {
			return nil, fmt.Errorf("%w: vault.open only supports .md notes", ErrInvalidPath)
		}
	case "folder":
		if rel != "" {
			normRel, err = NormalizeRelativePath(rel)
			if err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("%w: unsupported vault.open kind %q", ErrInvalidPath, kind)
	}

	heading := strings.TrimSpace(args.Heading)
	if err := validateHeading(heading); err != nil {
		return nil, err
	}

	ack, err := h.service.PresentTarget(ctx, scope.SessionID, call.RunID, kind, normRel, heading)
	if err != nil {
		return nil, err
	}
	return ack, nil
}

func isRejectedTrigger(triggeredBy string) bool {
	switch strings.ToLower(strings.TrimSpace(triggeredBy)) {
	case "automation", "delegation":
		return true
	default:
		return false
	}
}

func validateHeading(heading string) error {
	if heading == "" {
		return nil
	}
	for _, r := range heading {
		if r == 0 || r < 0x20 {
			return fmt.Errorf("%w: heading contains control character", ErrInvalidPath)
		}
	}
	if strings.HasPrefix(heading, "^") {
		return fmt.Errorf("%w: block references are not supported in heading", ErrInvalidPath)
	}
	return nil
}

func decodeOpenArgs(raw any) (OpenArgs, error) {
	if raw == nil {
		return OpenArgs{}, fmt.Errorf("%w: missing vault.open arguments", ErrInvalidPath)
	}
	switch v := raw.(type) {
	case OpenArgs:
		return v, nil
	case *OpenArgs:
		if v == nil {
			return OpenArgs{}, fmt.Errorf("%w: missing vault.open arguments", ErrInvalidPath)
		}
		return *v, nil
	case json.RawMessage:
		var out OpenArgs
		if err := json.Unmarshal(v, &out); err != nil {
			return OpenArgs{}, fmt.Errorf("%w: invalid vault.open arguments: %v", ErrInvalidPath, err)
		}
		return out, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return OpenArgs{}, fmt.Errorf("%w: invalid vault.open arguments: %v", ErrInvalidPath, err)
		}
		var out OpenArgs
		if err := json.Unmarshal(b, &out); err != nil {
			return OpenArgs{}, fmt.Errorf("%w: invalid vault.open arguments: %v", ErrInvalidPath, err)
		}
		return out, nil
	}
}
