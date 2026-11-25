package browser

import (
	"context"
	"mygo-pilot/internal/cdp"
)

// Engine owns pages in one browser container. Production uses NativeEngine;
// the CDP adapter is retained solely for the existing transport integration tests.
type Engine interface {
	NewTabContext(context.Context) (Tab, error)
	Tabs() []Tab
	Closed() bool
	Close()
	SetOnChanged(func())
}
type Tab interface {
	ID() string
	Done() <-chan struct{}
	CachedMetadata() cdp.Metadata
	Execute(context.Context, string, cdp.Operation) (cdp.Result, error)
	Download(context.Context, cdp.Operation) (cdp.Download, error)
	Close() error
	Navigate(string) error
	Title() (string, error)
	URL() (string, error)
	ExtractText() (string, error)
	Screenshot(string) error
	Activate() error
}
type Factory func(context.Context) (Engine, error)
