package chat

import (
	"context"
	"slices"
)

// These generated or dependency directories are excluded from both workspace
// context selection and typed file references.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "build": true, "dist": true,
	".mygo": true, "sidecar": true,
}

type fileIndex struct {
	paths []string
}

type mentionFileState struct {
	active, loading bool
	root, err       string
	generation      uint64
	cancel          context.CancelFunc
}

// Each opening gets a fresh, cancellable view of the real workspace. Do not
// offer paths from an earlier scan while the current one is still running.
func (ch *Chat) refreshMentionFiles() {
	s := &ch.composer.mentionFiles
	previousRoot := s.root
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.generation++
	generation, root := s.generation, ch.projectRoot
	s.root, s.err, s.loading = root, "", root != ""
	if root == "" {
		if previousRoot != "" {
			ch.files = nil
		}
		return
	}
	ch.files = nil
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	var extra []string
	if ch.ProjectDirectories != nil {
		extra = slices.Clone(ch.ProjectDirectories(root))
	}
	ch.launchUIWork(func() {
		paths, err := projectContextFiles(ctx, root, extra)
		ch.onMain(func() {
			if !s.active || s.generation != generation || s.root != ch.projectRoot {
				return
			}
			cancel()
			s.cancel, s.loading = nil, false
			if err != nil {
				s.err = err.Error()
			} else {
				ch.files = &fileIndex{paths: paths}
			}
			ch.invalidate()
		})
	})
}

func (ch *Chat) stopMentionFiles() {
	s := &ch.composer.mentionFiles
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.generation++
	s.active, s.loading, s.err = false, false, ""
	if s.root != "" {
		ch.files = nil
	}
	s.root = ""
}
