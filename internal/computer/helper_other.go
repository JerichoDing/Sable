//go:build !windows

package computer

// RunNativeHelper is a no-op except for the bounded Windows capture worker.
func RunNativeHelper() (bool, int) { return false, 0 }
