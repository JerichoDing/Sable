package pi

import (
	"context"
	"errors"
	"sable/internal/protocol"
	"slices"
)

func (c *client) SetSessionArchived(ctx context.Context, req protocol.SetSessionArchivedRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "setSessionArchived", req, nil)
}

func (c *client) GetSessionArchived(ctx context.Context, req protocol.GetSessionArchivedRequest) (protocol.GetSessionArchivedResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.GetSessionArchivedResponse{}, err
	}
	var res protocol.GetSessionArchivedResponse
	err := c.transport.call(ctx, "getSessionArchived", req, &res)
	return res, err
}

func (c *client) ListSessionTopics(ctx context.Context, req protocol.SessionTopicsRequest) (protocol.SessionTopicsResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.SessionTopicsResponse{}, err
	}
	var res protocol.SessionTopicsResponse
	err := c.transport.call(ctx, "listSessionTopics", req, &res)
	return res, err
}

func (c *client) CreateSessionTopic(ctx context.Context, req protocol.CreateSessionTopicRequest) (protocol.CreateSessionTopicResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.CreateSessionTopicResponse{}, err
	}
	var res protocol.CreateSessionTopicResponse
	err := c.transport.call(ctx, "createSessionTopic", req, &res)
	return res, err
}

func (c *client) DeleteSessionTopic(ctx context.Context, req protocol.DeleteSessionTopicRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "deleteSessionTopic", req, nil)
}

func (c *client) DeleteSessionMessage(ctx context.Context, req protocol.DeleteSessionMessageRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "deleteSessionMessage", req, nil)
}

func (c *client) EditSessionMessage(ctx context.Context, req protocol.EditSessionMessageRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "editSessionMessage", req, nil)
}

func (c *client) SetSessionPinned(ctx context.Context, req protocol.SetSessionPinnedRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "setSessionPinned", req, nil)
}

func (c *client) RenameSession(ctx context.Context, req protocol.RenameSessionRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	return c.transport.call(ctx, "renameSession", req, nil)
}

func (c *client) MoveSession(ctx context.Context, req protocol.MoveSessionRequest) error {
	return c.transport.call(ctx, "moveSession", req, nil)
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
