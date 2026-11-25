// Package testutil supplies isolated fixtures shared by the Go integration tests.
package testutil

import (
	"bytes"
	"sync"

	"github.com/egoist/mygo"
)

// Credentials never contacts the user's system credential store.
type Credentials struct{ values sync.Map }

func (c *Credentials) Get(id string) ([]byte, error) {
	v, ok := c.values.Load(id)
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return bytes.Clone(v.([]byte)), nil
}
func (c *Credentials) Set(id string, value []byte) error {
	c.values.Store(id, bytes.Clone(value))
	return nil
}
func (c *Credentials) Delete(id string) error { c.values.Delete(id); return nil }
