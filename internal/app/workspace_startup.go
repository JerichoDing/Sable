package app

import (
	"os"
	"path/filepath"
)

// LaunchServices starts app bundles at the filesystem root. That incidental
// working directory must not become an Agent workspace. A concrete terminal
// working directory still takes precedence over the saved desktop selection.
func startupWorkspace(cwd, home, last string, roots []string) string {
	valid := func(path string) bool {
		if !filepath.IsAbs(path) {
			return false
		}
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	}
	isRoot := func(path string) bool { return filepath.Dir(filepath.Clean(path)) == filepath.Clean(path) }
	if !isRoot(cwd) && valid(cwd) {
		return filepath.Clean(cwd)
	}
	// An explicit saved selection is authoritative, including an intentionally
	// selected filesystem root. Legacy project lists contain no such intent.
	if valid(last) {
		return filepath.Clean(last)
	}
	for _, path := range roots {
		if !isRoot(path) && valid(path) {
			return filepath.Clean(path)
		}
	}
	return home
}
