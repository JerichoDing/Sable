//go:build !windows && (!darwin || !cgo)

package computer

import (
	"context"
	"fmt"
)

type unavailableBackend struct{}

func NewNative() Backend { return unavailableBackend{} }
func (unavailableBackend) Permissions(context.Context) (Permissions, error) {
	return Permissions{Reason: "Computer Use requires macOS with native capture support or Windows"}, nil
}
func (unavailableBackend) RequestPermission(context.Context, string) error {
	return fmt.Errorf("desktop control is unavailable on this build")
}
func (unavailableBackend) Targets(context.Context) ([]Target, error) {
	return nil, fmt.Errorf("desktop control is unavailable on this build")
}
func (unavailableBackend) Capture(context.Context, string) (Capture, error) {
	return Capture{}, fmt.Errorf("desktop control is unavailable on this build")
}
func (unavailableBackend) Input(context.Context, Capture, Input) error {
	return fmt.Errorf("desktop control is unavailable on this build")
}
func (unavailableBackend) ReleaseAll() error { return nil }
func (unavailableBackend) Close() error      { return nil }

// NativeSupported advertises only implemented platform builds.
const NativeSupported = false
