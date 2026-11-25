package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
)

func (c *client) TransportPlugins(ctx context.Context, req protocol.TransportPluginsRequest) (protocol.TransportPluginsResponse, error) {
	var res protocol.TransportPluginsResponse
	err := c.transport.call(ctx, "transportPlugins", req, &res)
	return res, err
}
