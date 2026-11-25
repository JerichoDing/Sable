package pi

import (
	"context"
	"errors"
	"slices"
	"time"

	"mygo-pilot/internal/protocol"
)

func (c *client) SideQuestion(ctx context.Context, req protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
	if !slices.Contains(c.hello.Capabilities, "zero-tool-side-questions") || !slices.Contains(c.hello.Capabilities, "persisted-side-questions") {
		return protocol.SideQuestionResponse{}, errors.New("sidecar requires an update: zero-tool side questions unavailable")
	}
	var result protocol.SideQuestionResponse
	err := c.transport.call(ctx, "sideQuestion", req, &result)
	if ctx.Err() != nil {
		// Cancelling a JSON-RPC wait does not cancel remote work. An explicit
		// question tombstone also prevents a late RPC from starting afterwards.
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err = errors.Join(err, c.CancelSideQuestion(stop, protocol.CancelSideQuestionRequest{ProjectRoot: req.ProjectRoot, Scope: req.Scope, SessionID: req.SessionID, QuestionID: req.QuestionID}))
	}
	return result, err
}

func (c *client) AcknowledgeSideQuestion(ctx context.Context, req protocol.AcknowledgeSideQuestionRequest) error {
	if !slices.Contains(c.hello.Capabilities, "persisted-side-questions") {
		return errors.New("sidecar requires an update: side question acknowledgement unavailable")
	}
	return c.transport.call(ctx, "acknowledgeSideQuestion", req, nil)
}

func (c *client) CancelSideQuestion(ctx context.Context, req protocol.CancelSideQuestionRequest) error {
	if !slices.Contains(c.hello.Capabilities, "zero-tool-side-questions") {
		return errors.New("sidecar requires an update: zero-tool side questions unavailable")
	}
	return c.transport.call(ctx, "cancelSideQuestion", req, nil)
}
