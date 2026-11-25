//go:build !darwin || !cgo

package planning

import (
	"context"
	"errors"
)

var errEventKitUnsupported = errors.New("EventKit is only supported on macOS with CGo")

type stubEventKitClient struct{}

func NewSystemEventKitClient() EventKitClient { return &stubEventKitClient{} }

func (*stubEventKitClient) Supported() bool                                       { return false }
func (*stubEventKitClient) AuthorizationStatus(string) EventKitAuthStatus         { return EventKitAuthUnsupported }
func (*stubEventKitClient) RequestAccess(context.Context, string) (EventKitAuthStatus, error) {
	return EventKitAuthUnsupported, errEventKitUnsupported
}
func (*stubEventKitClient) ListTargets(context.Context, string, bool) ([]EventKitTarget, error) {
	return nil, errEventKitUnsupported
}
func (*stubEventKitClient) ListItems(context.Context, string, string, int64, int64) ([]EventKitItem, error) {
	return nil, errEventKitUnsupported
}
func (*stubEventKitClient) UpsertItem(context.Context, EventKitItem) (EventKitItem, error) {
	return EventKitItem{}, errEventKitUnsupported
}
func (*stubEventKitClient) RemoveItem(context.Context, string, string, string) error {
	return errEventKitUnsupported
}
func (*stubEventKitClient) SubscribeChanges(func()) func() { return func() {} }
