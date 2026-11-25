package pi

import (
	"context"
	"errors"
	"mygo-pilot/internal/protocol"
	"slices"
)

func (c *client) SetSessionArchived(ctx context.Context, req protocol.SetSessionArchivedRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "setSessionArchived", req, nil)
}

func (c *client) SearchSessions(ctx context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.SearchSessionsResponse{}, err
	}
	var res protocol.SearchSessionsResponse
	err := c.transport.call(ctx, "searchSessions", req, &res)
	return res, err
}
func (c *client) ReadSession(ctx context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.ReadSessionResponse{}, err
	}
	var res protocol.ReadSessionResponse
	err := c.transport.call(ctx, "readSession", req, &res)
	return res, err
}

func (c *client) requireScopedHistory(scope *protocol.SessionScope) error {
	if scope != nil && !slices.Contains(c.hello.Capabilities, "scoped-session-history") {
		return errors.New("sidecar requires an update: scoped session history is unavailable")
	}
	return nil
}
