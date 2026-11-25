//go:build !darwin && !linux

package computer

import (
	"fmt"
	"os"
)

func fileFingerprint(info os.FileInfo) string {
	if info == nil {
		return ""
	}
	mtime := info.ModTime().UnixNano()
	return fmt.Sprintf("%d:%d:%d", mtime, mtime, info.Size())
}
