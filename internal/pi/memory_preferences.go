package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
)

func (c *client) GetMemoryPreferences(ctx context.Context) (protocol.MemoryPreferences, error) {
	var out protocol.MemoryPreferences
	err := c.transport.call(ctx, "getMemoryPreferences", struct{}{}, &out)
	return out, err
}

func (c *client) SetMemoryPreferences(ctx context.Context, prefs protocol.MemoryPreferences) (protocol.MemoryPreferences, error) {
	var out protocol.MemoryPreferences
	err := c.transport.call(ctx, "setMemoryPreferences", prefs, &out)
	return out, err
}
