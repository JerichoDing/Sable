package browser

import "context"

// Engine owns pages in one managed browser container.
// Production uses NativeEngine backed by MyGo's native WKWebView container.
type Engine interface {
	NewTabContext(context.Context) (Tab, error)
	Tabs() []Tab
	Closed() bool
	Close()
	SetOnChanged(func())
}

// Tab represents one managed browser page.
type Tab interface {
	ID() string
	Done() <-chan struct{}
	CachedMetadata() TabMetadata
	Execute(context.Context, string, Operation) (Result, error)
	Close() error
	Navigate(string) error
	Title() (string, error)
	URL() (string, error)
	ExtractText() (string, error)
	Screenshot(string) error
	Activate() error
}

// CaptureTab is an optional interface implemented by native tabs that support
// on-demand viewport PNG capture for Quiet Mode floating preview thumbnails.
type CaptureTab interface {
	CapturePage() ([]byte, error)
}

// StoppableTab is an optional interface implemented by tabs that can interrupt
// an in-progress network load immediately (used by CancelSession).
type StoppableTab interface {
	StopLoading()
}

// Factory creates the managed browser container on demand.
type Factory func(context.Context) (Engine, error)
