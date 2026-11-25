package chat

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// mediaImages limits Markdown image loading to one session workbench media
// directory. Remote URLs, data URLs, absolute paths and symlink escapes are
// rejected before FileImages reads bytes.
func mediaImages(root string) func(string) (ui.ImageSource, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return func(string) (ui.ImageSource, error) { return nil, err }
	}
	loader := markdown.FileImages(root)
	return func(ref string) (ui.ImageSource, error) {
		if ref == "" || strings.Contains(ref, "://") || strings.HasPrefix(ref, "data:") {
			return nil, errors.New("remote media is not allowed")
		}
		if filepath.IsAbs(ref) {
			return nil, errors.New("absolute media path is not allowed")
		}
		candidate := filepath.Join(root, filepath.FromSlash(ref))
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, errors.New("media path escapes workbench")
		}
		return loader(ref)
	}
}

func (ch *Chat) configureMediaLoader() {
	if ch.workbenchDir == "" {
		ch.md.LoadImage = nil
		return
	}
	ch.md.LoadImage = mediaImages(filepath.Join(ch.workbenchDir, "generated", "media"))
}

func ensureMediaDir(path string) error {
	return os.MkdirAll(filepath.Join(path, "generated", "media"), 0o755)
}
