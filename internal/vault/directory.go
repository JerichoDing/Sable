package vault

import (
	"container/list"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDirectoryPageLimit = 256
	MaxDirectoryPageLimit     = 1024
	DefaultDirectoryCacheCap  = 64
	DefaultDirectoryCacheTTL  = 30 * time.Second
)

// DirectoryEntry represents a single visible folder or Markdown note in a vault
// directory listing.
type DirectoryEntry struct {
	Name         string `json:"name"`
	RelativePath string `json:"relativePath"`
	Kind         string `json:"kind"` // "folder" | "file"
	Size         int64  `json:"size,omitempty"`
	ModTimeUnix  int64  `json:"modTimeUnix,omitempty"`
}

// DirectoryPage is a single paginated slice of a vault directory snapshot.
type DirectoryPage struct {
	RelativePath   string           `json:"relativePath"`
	Entries        []DirectoryEntry `json:"entries"`
	NextCursor     string           `json:"nextCursor,omitempty"`
	Total          int              `json:"total"`
	HasMore        bool             `json:"hasMore"`
	EntrySignature string           `json:"entrySignature"`
}

type dirSnapshot struct {
	id             string
	canonicalRoot  string
	normRel        string
	entries        []DirectoryEntry
	entrySignature string
	expiresAt      time.Time
}

// DirectoryLister provides cursor-paginated directory listing backed by a
// bounded LRU snapshot cache with TTL expiration.
type DirectoryLister struct {
	cap int
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	lruList *list.List // front = most recently used; values are *dirSnapshot
	byID    map[string]*list.Element
}

// NewDirectoryLister constructs a DirectoryLister with LRU capacity (default 64)
// and snapshot TTL (default 30s).
func NewDirectoryLister(capacity int, ttl time.Duration) *DirectoryLister {
	if capacity <= 0 {
		capacity = DefaultDirectoryCacheCap
	}
	if ttl <= 0 {
		ttl = DefaultDirectoryCacheTTL
	}
	return &DirectoryLister{
		cap:     capacity,
		ttl:     ttl,
		now:     time.Now,
		lruList: list.New(),
		byID:    make(map[string]*list.Element, capacity),
	}
}

var defaultDirectoryLister = NewDirectoryLister(DefaultDirectoryCacheCap, DefaultDirectoryCacheTTL)

// ListDirectory lists a directory inside root using the default LRU snapshot
// lister. Pass rel == "" for the vault root and cursor == "" for the first page.
func ListDirectory(root, rel, cursor string, limit int) (DirectoryPage, error) {
	return defaultDirectoryLister.ListDirectory(root, rel, cursor, limit)
}

// ListDirectory lists visible subdirectories and .md files in root/rel with
// folders-first natural numeric sorting and cursor pagination.
func (l *DirectoryLister) ListDirectory(root, rel, cursor string, limit int) (DirectoryPage, error) {
	if limit <= 0 {
		limit = DefaultDirectoryPageLimit
	}
	if limit > MaxDirectoryPageLimit {
		limit = MaxDirectoryPageLimit
	}

	absDir, normRel, canonicalRoot, err := SafeResolveDir(root, rel)
	if err != nil {
		return DirectoryPage{}, err
	}
	info, err := os.Lstat(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DirectoryPage{}, fmt.Errorf("%w: %s", ErrNotFound, normRel)
		}
		if errors.Is(err, os.ErrPermission) {
			return DirectoryPage{}, fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return DirectoryPage{}, err
	}
	if isSymlinkMode(info.Mode()) {
		return DirectoryPage{}, fmt.Errorf("%w: %s", ErrSymlinkRejected, normRel)
	}
	if !info.IsDir() {
		return DirectoryPage{}, fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, normRel)
	}

	var snap *dirSnapshot
	offset := 0

	if cursor != "" {
		snapID, parsedOffset, err := parseDirectoryCursor(cursor)
		if err != nil {
			return DirectoryPage{}, err
		}
		snap, err = l.getSnapshot(snapID, canonicalRoot, normRel)
		if err != nil {
			return DirectoryPage{}, err
		}
		offset = parsedOffset
	} else {
		entries, sig, err := scanVaultDirectory(absDir, normRel)
		if err != nil {
			return DirectoryPage{}, err
		}
		snap = l.putSnapshot(canonicalRoot, normRel, entries, sig)
	}

	total := len(snap.entries)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	pageEntries := make([]DirectoryEntry, end-offset)
	copy(pageEntries, snap.entries[offset:end])

	page := DirectoryPage{
		RelativePath:   normRel,
		Entries:        pageEntries,
		Total:          total,
		HasMore:        end < total,
		EntrySignature: snap.entrySignature,
	}
	if page.HasMore {
		page.NextCursor = formatDirectoryCursor(snap.id, end)
	}
	return page, nil
}

// Invalidate evicts all cached snapshots for canonicalRoot (or all snapshots
// if canonicalRoot is empty).
func (l *DirectoryLister) Invalidate(canonicalRoot string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if canonicalRoot == "" {
		l.lruList.Init()
		clear(l.byID)
		return
	}
	clean := filepath.Clean(canonicalRoot)
	for el := l.lruList.Front(); el != nil; {
		next := el.Next()
		snap := el.Value.(*dirSnapshot)
		if snap.canonicalRoot == clean {
			l.lruList.Remove(el)
			delete(l.byID, snap.id)
		}
		el = next
	}
}

func (l *DirectoryLister) putSnapshot(canonicalRoot, normRel string, entries []DirectoryEntry, sig string) *dirSnapshot {
	snap := &dirSnapshot{
		id:             newShortID(),
		canonicalRoot:  canonicalRoot,
		normRel:        normRel,
		entries:        entries,
		entrySignature: sig,
		expiresAt:      l.now().Add(l.ttl),
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneExpiredLocked(l.now())
	el := l.lruList.PushFront(snap)
	l.byID[snap.id] = el
	for l.lruList.Len() > l.cap {
		back := l.lruList.Back()
		if back == nil {
			break
		}
		old := back.Value.(*dirSnapshot)
		l.lruList.Remove(back)
		delete(l.byID, old.id)
	}
	return snap
}

func (l *DirectoryLister) getSnapshot(id, canonicalRoot, normRel string) (*dirSnapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	el, ok := l.byID[id]
	if !ok {
		return nil, ErrCursorExpired
	}
	snap := el.Value.(*dirSnapshot)
	if now.After(snap.expiresAt) {
		l.lruList.Remove(el)
		delete(l.byID, id)
		return nil, ErrCursorExpired
	}
	if snap.canonicalRoot != canonicalRoot || snap.normRel != normRel {
		return nil, fmt.Errorf("%w: cursor does not match directory", ErrCursorExpired)
	}
	l.lruList.MoveToFront(el)
	return snap, nil
}

func (l *DirectoryLister) pruneExpiredLocked(now time.Time) {
	for el := l.lruList.Back(); el != nil; {
		prev := el.Prev()
		snap := el.Value.(*dirSnapshot)
		if now.After(snap.expiresAt) {
			l.lruList.Remove(el)
			delete(l.byID, snap.id)
		}
		el = prev
	}
}

func scanVaultDirectory(absDir, normRel string) ([]DirectoryEntry, string, error) {
	dirEntries, err := os.ReadDir(absDir)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return nil, "", err
	}

	entries := make([]DirectoryEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if isHiddenVaultEntry(name) {
			continue
		}
		// Never follow or expose symlinks.
		if isSymlinkMode(de.Type()) {
			continue
		}
		// Validate name against path security rules so unopenable names are never shown.
		childRel := name
		if normRel != "" {
			childRel = path.Join(normRel, name)
		}
		if _, err := NormalizeRelativePath(childRel); err != nil {
			continue
		}

		// Lstat each entry to guarantee no symlinks and obtain size/mtime.
		linfo, err := os.Lstat(filepath.Join(absDir, name))
		if err != nil || isSymlinkMode(linfo.Mode()) {
			continue
		}

		if linfo.IsDir() {
			entries = append(entries, DirectoryEntry{
				Name:         name,
				RelativePath: childRel,
				Kind:         "folder",
				ModTimeUnix:  linfo.ModTime().Unix(),
			})
			continue
		}
		if !linfo.Mode().IsRegular() {
			continue
		}
		if !hasMarkdownExt(name) {
			continue
		}
		entries = append(entries, DirectoryEntry{
			Name:         name,
			RelativePath: childRel,
			Kind:         "file",
			Size:         linfo.Size(),
			ModTimeUnix:  linfo.ModTime().Unix(),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Kind != b.Kind {
			return a.Kind == "folder"
		}
		return compareNatural(a.Name, b.Name) < 0
	})

	h := sha256.New()
	for _, e := range entries {
		_, _ = fmt.Fprintf(h, "%s|%s|%d|%d\n", e.Kind, e.Name, e.Size, e.ModTimeUnix)
	}
	sig := hex.EncodeToString(h.Sum(nil))
	return entries, sig, nil
}

// isHiddenVaultEntry returns true for hidden dotfiles/dotdirs (including .git,
// .obsidian, .trash, .DS_Store) and temporary swap files.
func isHiddenVaultEntry(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	return false
}

func formatDirectoryCursor(snapID string, offset int) string {
	return snapID + ":" + strconv.Itoa(offset)
}

func parseDirectoryCursor(cursor string) (string, int, error) {
	parts := strings.Split(cursor, ":")
	if len(parts) != 2 || parts[0] == "" {
		return "", 0, fmt.Errorf("%w: malformed cursor", ErrCursorExpired)
	}
	offset, err := strconv.Atoi(parts[1])
	if err != nil || offset < 0 {
		return "", 0, fmt.Errorf("%w: invalid cursor offset", ErrCursorExpired)
	}
	return parts[0], offset, nil
}

func newShortID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

// compareNatural compares two strings using numeric natural ordering
// (case-insensitive primary order, exact-case tie-break for total determinism).
func compareNatural(a, b string) int {
	if cmp := compareNaturalFold(strings.ToLower(a), strings.ToLower(b)); cmp != 0 {
		return cmp
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func compareNaturalFold(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := isASCIIDigit(a[ia])
		db := isASCIIDigit(b[ib])
		if da && db {
			naStart := ia
			for ia < len(a) && isASCIIDigit(a[ia]) {
				ia++
			}
			nbStart := ib
			for ib < len(b) && isASCIIDigit(b[ib]) {
				ib++
			}
			sa := strings.TrimLeft(a[naStart:ia], "0")
			sb := strings.TrimLeft(b[nbStart:ib], "0")
			if len(sa) != len(sb) {
				if len(sa) < len(sb) {
					return -1
				}
				return 1
			}
			if sa != sb {
				if sa < sb {
					return -1
				}
				return 1
			}
			// Equal numeric value: shorter raw digit run comes first ("2" before "02").
			if (ia - naStart) != (ib - nbStart) {
				if (ia - naStart) < (ib - nbStart) {
					return -1
				}
				return 1
			}
			continue
		}
		if a[ia] != b[ib] {
			if a[ia] < b[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if ia < len(a) {
		return 1
	}
	if ib < len(b) {
		return -1
	}
	return 0
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
