//go:build darwin

package computer

import (
	"fmt"
	"os"
	"syscall"
)

func fileFingerprint(info os.FileInfo) string {
	if info == nil {
		return ""
	}
	mtime := info.ModTime().UnixNano()
	ctime := mtime
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		ctime = st.Ctimespec.Nano()
	}
	return fmt.Sprintf("%d:%d:%d", mtime, ctime, info.Size())
}
