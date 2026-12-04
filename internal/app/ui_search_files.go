package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/icons"
)

type searchFile struct{ root, relative string }
type fileSearchState struct {
	query, scope               string
	generation, openGeneration uint64
	cancel                     context.CancelFunc
	loading                    bool
	sidebarFocused             bool
	matches                    []searchFile
	err                        string
}

func (a *App) resetFileSearch() {
	s := &a.fileSearch
	if s.query == "" && !s.loading {
		return
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.generation++
	s.query, s.scope, s.err, s.matches, s.loading = "", "", "", nil, false
}

func (a *App) fileSearchRoots() []string {
	var roots []string
	add := func(root string) {
		if root == "" || !filepath.IsAbs(root) {
			return
		}
		root = filepath.Clean(root)
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	add(a.projectRoot)
	for _, root := range a.projectRoots {
		add(root)
	}
	return roots
}

// Search each known project off the UI thread. The same directory exclusions
// as the file tree apply; WalkDir does not traverse symbolic links.
func findProjectFiles(ctx context.Context, roots []string, query string) ([]searchFile, error) {
	return findProjectFileMatches(ctx, roots, query, 8)
}
func findProjectFileMatches(ctx context.Context, roots []string, query string, limit int) ([]searchFile, error) {
	var result []searchFile
	var firstErr error
	needle := strings.ToLower(query)
	for _, root := range roots {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var paths []string
		err = filepath.WalkDir(canonical, func(path string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if firstErr == nil {
					firstErr = walkErr
				}
				return nil
			}
			if path == canonical {
				return nil
			}
			name := entry.Name()
			if entry.IsDir() {
				if hiddenDirs[name] || (name == "dist" && filepath.Base(filepath.Dir(path)) == "sidecar") {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() || strings.HasPrefix(name, ".DS_Store") {
				return nil
			}
			rel, err := filepath.Rel(canonical, path)
			if err == nil && strings.Contains(strings.ToLower(rel), needle) {
				paths = append(paths, rel)
			}
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if firstErr == nil {
				firstErr = err
			}
		}
		sort.Strings(paths)
		var exact, other []string
		for _, p := range paths {
			if strings.EqualFold(filepath.Base(p), query) {
				exact = append(exact, p)
			} else {
				other = append(other, p)
			}
		}
		ranked := exact[:min(len(exact), limit)]
		ranked = append(ranked, business.FilterMentionFiles(other, query, limit-len(ranked))...)
		for _, rel := range ranked {
			result = append(result, searchFile{root: root, relative: rel})
		}
	}
	return result, firstErr
}

func (a *App) searchFileItems(query string) []chat.NavigationSearchItem {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	roots := a.fileSearchRoots()
	if len(roots) == 0 {
		return nil
	}
	scope := strings.Join(roots, "\x00")
	s := &a.fileSearch
	if s.query != query || s.scope != scope {
		a.startFileSearch(roots, query, scope, false)
	}
	var items []chat.NavigationSearchItem
	if s.loading {
		items = append(items, chat.NavigationSearchItem{ID: "file:loading", Section: "文件", Title: "正在搜索文件…", Disabled: true, Run: func() {}})
	}
	if s.err != "" {
		items = append(items,
			chat.NavigationSearchItem{ID: "file:error", Section: "文件", Title: "部分文件无法读取", Subtitle: s.err, Disabled: true, Run: func() {}},
			chat.NavigationSearchItem{ID: "file:retry", Section: "文件", Title: "重试搜索文件", Icon: icons.Search, KeepOpen: true, Run: func() {
				if s.query != query || s.scope != scope {
					return
				}
				a.startFileSearch(roots, query, scope, true)
				a.invalidate()
			}},
		)
	}
	counts := map[string]int{}
	for _, file := range s.matches {
		counts[file.root]++
		if counts[file.root] > 8 {
			root := file.root
			items = append(items, chat.NavigationSearchItem{ID: "more-files:" + root, Section: "文件", Title: "在该项目中查看全部", Subtitle: root, Icon: icons.Search, Run: func() {
				if root != a.projectRoot {
					if err := a.switchWorkspace(root); err != nil {
						a.showActionError(err)
						return
					}
				}
				a.navigate("files")
				a.preview = nil
				a.previewPath = ""
				a.filesQuery = query
			}})
			continue
		}
		f := file
		id := base64.RawURLEncoding.EncodeToString([]byte(f.root + "\x00" + f.relative))
		subtitle := filepath.Base(f.root)
		if dir := filepath.Dir(f.relative); dir != "." {
			subtitle = dir + " · " + subtitle
		}
		items = append(items, chat.NavigationSearchItem{ID: "file:" + id, Section: "文件", Title: filepath.Base(f.relative), Subtitle: subtitle, Icon: icons.File,
			Run: func() { a.openSearchFile(f) }})
	}
	return items
}

func (a *App) startFileSearch(roots []string, query, scope string, keepMatches bool) {
	a.loadFileSearch(&a.fileSearch, roots, query, scope, keepMatches, 9)
}
func (a *App) loadFileSearch(s *fileSearchState, roots []string, query, scope string, keepMatches bool, limit int) {
	// A new search supersedes a still-pending open from an earlier result.
	s.openGeneration++
	if s.cancel != nil {
		s.cancel()
	}
	s.generation++
	generation := s.generation
	if !keepMatches {
		s.matches = nil
	}
	s.query, s.scope, s.err, s.loading = query, scope, "", true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	a.launchWorkspaceIO(func() func() {
		matches, err := findProjectFileMatches(ctx, roots, query, limit)
		return func() {
			cancelled := ctx.Err() != nil
			cancel()
			if s.generation != generation || s.scope != scope || cancelled {
				return
			}
			s.loading, s.cancel, s.matches = false, nil, matches
			if err != nil {
				s.err = err.Error()
			}
			a.invalidate()
		}
	})
}

func (a *App) openSearchFile(file searchFile) {
	s := &a.fileSearch
	s.openGeneration++
	generation := s.openGeneration
	origin, route, epoch, source := a.projectRoot, a.currentRoute(), a.navigation.Epoch(), a.chat
	settingsOpen := a.settingsOpen
	a.launchWorkspaceIO(func() func() {
		root, err := filepath.EvalSymlinks(file.root)
		path := filepath.Join(file.root, file.relative)
		if err == nil {
			var real string
			real, err = filepath.EvalSymlinks(path)
			if err == nil {
				rel, relErr := filepath.Rel(root, real)
				if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					err = fmt.Errorf("文件不在项目内")
				}
			}
			if err == nil {
				var info os.FileInfo
				info, err = os.Lstat(path)
				if err == nil && !info.Mode().IsRegular() {
					err = fmt.Errorf("文件不可用")
				}
			}
		}
		return func() {
			if s.openGeneration != generation || a.projectRoot != origin || a.currentRoute() != route || a.navigation.Epoch() != epoch || a.chat != source || a.settingsOpen != settingsOpen {
				return
			}
			showError := func(err error) {
				a.navigate("files")
				a.previewPath, a.preview = path, &previewData{path: path, loadErr: err.Error()}
				a.invalidate()
			}
			if err != nil {
				showError(err)
				return
			}
			if !slices.Contains(a.fileSearchRoots(), file.root) {
				return
			}
			if file.root != a.projectRoot {
				if err := a.switchWorkspace(file.root); err != nil {
					showError(err)
					return
				}
			}
			a.navigate("files")
			a.openPreview(path)
		}
	})
}
