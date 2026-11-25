package pi

import (
	"errors"
	"mygo-pilot/internal/protocol"
	"slices"
)

func (c *client) scopedMemory(scope *protocol.MemoryContext) error {
	if scope != nil && !slices.Contains(c.hello.Capabilities, "scoped-memory") {
		return errors.New("pi: sidecar does not support scoped memory")
	}
	return nil
}
