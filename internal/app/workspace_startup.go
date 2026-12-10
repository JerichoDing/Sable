package app

import (
	"os"
	"path/filepath"
)

// Restore only a directory selected by the user. The process working directory
// and the list of known projects do not identify an active workspace.
func startupWorkspace(last string) string {
	if !filepath.IsAbs(last) {
		return ""
	}
	info, err := os.Stat(last)
	if err != nil || !info.IsDir() || protectedProjectDirectory(last) {
		return ""
	}
	return filepath.Clean(last)
}
