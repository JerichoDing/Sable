//go:build !darwin || !cgo

package computer

import (
	"context"
	"runtime"
)

// SCStreamSupported reports whether macOS ScreenCaptureKit streaming is compiled in.
const SCStreamSupported = false

func newNativeStreamStarter() StreamStarter {
	return nil
}

func probeSablePermissions(context.Context) SablePermissions {
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		return SablePermissions{
			Supported:       true,
			ScreenRecording: PermGranted,
		}
	}
	return SablePermissions{
		Supported:       false,
		ScreenRecording: PermUnknown,
		Reason:          "unsupported platform",
	}
}

// RequestSableScreenRecordingPermission is a no-op outside macOS.
func RequestSableScreenRecordingPermission(context.Context) error {
	return nil
}

func currentAppBundleInfo() (string, string) {
	return "", ""
}

func nativeWindowAlive(uint64) bool {
	return true
}
