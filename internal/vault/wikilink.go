package vault

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultWikiLinkIndexTTL is the lifetime of the background vault-wide stem index.
const DefaultWikiLinkIndexTTL = 5 * time.Minute

// WikiLinkScheme is the custom URI scheme emitted by PreprocessWikiLinks.
const WikiLinkScheme = "sable-vault"

// WikiLinkStatus reports the resolution outcome for a WikiLink.
type WikiLinkStatus string

const (
	WikiLinkFound     WikiLinkStatus = "found"
	WikiLinkAmbiguous WikiLinkStatus = "ambiguous"
	WikiLinkMissing   WikiLinkStatus = "missing"
	WikiLinkIndexing  WikiLinkStatus = "indexing"
)

// ParsedWikiLink holds the components of a raw `target#heading|alias` string.
type ParsedWikiLink struct {
	Raw     string
	Target  string
	Heading string
	Alias   string
}

// WikiLinkResolution is returned by ResolveWikiLink.
type WikiLinkResolution struct {
	Status       WikiLinkStatus `json:"status"`
	RelativePath string         `json:"relativePath,omitempty"`
	Heading      string         `json:"heading,omitempty"`
	Alias        string         `json:"alias,omitempty"`
	Candidates   []string       `json:"candidates,omitempty"`
}

// ParseWikiLink parses `target#heading|alias` and rejects block references
// (`^block`), colons, NUL/control chars, and leading slashes.
func ParseWikiLink(raw string) (ParsedWikiLink, error) {
	if raw == "" {
		return ParsedWikiLink{}, fmt.Errorf("%w: empty wikilink", ErrInvalidPath)
	}
	for _, r := range raw {
		if r == 0 || r < 0x20 {
			return ParsedWikiLink{}, fmt.Errorf("%w: control character in wikilink", ErrInvalidPath)
		}
	}
	targetPart := raw
	alias := ""
	if idx := strings.IndexByte(raw, '|'); idx >= 0 {
		targetPart = raw[:idx]
		alias = strings.TrimSpace(raw[idx+1:])
	}

	noteTarget := targetPart
	heading := ""
	if idx := strings.IndexByte(targetPart, '#'); idx >= 0 {
		noteTarget = targetPart[:idx]
		heading = strings.TrimSpace(targetPart[idx+1:])
	}
	noteTarget = strings.TrimSpace(noteTarget)

	if strings.ContainsRune(noteTarget, ':') || strings.ContainsRune(noteTarget, '^') {
		return ParsedWikiLink{}, fmt.Errorf("%w: unsupported wikilink syntax %q", ErrInvalidPath, raw)
	}
	if strings.HasPrefix(heading, "^") || strings.ContainsRune(heading, '^') {
		return ParsedWikiLink{}, fmt.Errorf("%w: block references are not supported in %q", ErrInvalidPath, raw)
	}
	if strings.HasPrefix(noteTarget, "/") || strings.HasPrefix(noteTarget, "\\") {
		return ParsedWikiLink{}, fmt.Errorf("%w: leading slash is not allowed in wikilink %q", ErrInvalidPath, raw)
	}
	if noteTarget == "" && heading == "" {
		return ParsedWikiLink{}, fmt.Errorf("%w: empty wikilink target", ErrInvalidPath)
	}
	return ParsedWikiLink{
		Raw:     raw,
		Target:  strings.ReplaceAll(noteTarget, "\\", "/"),
		Heading: heading,
		Alias:   alias,
	}, nil
}

// WikiLinkIndex maintains a background vault-wide stem -> relativePath index
// with TTL expiration and generation-safe invalidation.
type WikiLinkIndex struct {
	ttl time.Duration
	now func() time.Time

	mu         sync.Mutex
	root       string
	byStem     map[string][]string
	builtAt    time.Time
	ready      bool
	building   bool
	generation uint64
	doneCh     chan struct{}
	cancel     context.CancelFunc

	// testHookBeforeCommit is an optional hook used in tests to pause background
	// indexing deterministically.
	testHookBeforeCommit func()
}

// NewWikiLinkIndex creates a WikiLinkIndex with the given TTL (defaults to 5m).
func NewWikiLinkIndex(ttl time.Duration) *WikiLinkIndex {
	if ttl <= 0 {
		ttl = DefaultWikiLinkIndexTTL
	}
	return &WikiLinkIndex{
		ttl: ttl,
		now: time.Now,
	}
}

// Invalidate clears the cached index and cancels any in-flight build so stale
// results are never committed.
func (idx *WikiLinkIndex) Invalidate() {
	idx.mu.Lock()
	idx.generation++
	idx.byStem = nil
	idx.ready = false
	idx.builtAt = time.Time{}
	cancel := idx.cancel
	idx.cancel = nil
	idx.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close cancels any running background index build and waits for it to exit.
func (idx *WikiLinkIndex) Close() {
	idx.mu.Lock()
	idx.generation++
	cancel := idx.cancel
	idx.cancel = nil
	ch := idx.doneCh
	idx.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if ch != nil {
		<-ch
	}
}

// Build synchronously builds the stem index for root.
func (idx *WikiLinkIndex) Build(ctx context.Context, root string) error {
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return err
	}
	idx.mu.Lock()
	gen := idx.generation
	idx.root = canonical
	idx.mu.Unlock()

	byStem, err := scanMarkdownIndex(ctx, canonical)
	if err != nil {
		return err
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.generation != gen || idx.root != canonical {
		return nil
	}
	idx.byStem = byStem
	idx.builtAt = idx.now()
	idx.ready = true
	return nil
}

// EnsureAsync starts a background index build if the index is missing, stale,
// or targets a different root. Returns true if a valid index is already ready.
func (idx *WikiLinkIndex) EnsureAsync(root string) bool {
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return false
	}

	idx.mu.Lock()
	if idx.root == canonical && idx.ready && idx.now().Sub(idx.builtAt) < idx.ttl {
		idx.mu.Unlock()
		return true
	}
	if idx.root != canonical {
		idx.generation++
		idx.root = canonical
		idx.byStem = nil
		idx.ready = false
		if idx.cancel != nil {
			idx.cancel()
			idx.cancel = nil
		}
		idx.building = false
	}
	if idx.building {
		idx.mu.Unlock()
		return false
	}
	gen := idx.generation
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	idx.building = true
	idx.cancel = cancel
	idx.doneCh = done
	hook := idx.testHookBeforeCommit
	idx.mu.Unlock()

	go func() {
		defer close(done)
		byStem, scanErr := scanMarkdownIndex(ctx, canonical)
		if hook != nil {
			hook()
		}
		idx.mu.Lock()
		defer idx.mu.Unlock()
		if idx.generation == gen && idx.root == canonical {
			idx.building = false
			idx.cancel = nil
			if scanErr == nil && ctx.Err() == nil {
				idx.byStem = byStem
				idx.builtAt = idx.now()
				idx.ready = true
			}
		} else {
			// A newer invalidation/root replaced this generation.
			if idx.doneCh == done {
				idx.building = false
			}
		}
	}()
	return false
}

// WaitReady blocks until any active background build completes or ctx expires.
func (idx *WikiLinkIndex) WaitReady(ctx context.Context) error {
	idx.mu.Lock()
	ch := idx.doneCh
	idx.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ResolveWikiLink resolves rawTarget from sourcePath within root according to
// priority:
//  1. Explicit "./" or "../" relative to sourcePath's directory (exact probe only).
//  2. Exact probe at <vaultRoot>/<note>.md and <sourceDir>/<note>.md (case-insensitive ext).
//  3. Background vault-wide stem -> relativePath index (exact stem, then shortest-path suffix).
func (idx *WikiLinkIndex) ResolveWikiLink(root, sourcePath, rawTarget string) (WikiLinkResolution, error) {
	parsed, err := ParseWikiLink(rawTarget)
	if err != nil {
		return WikiLinkResolution{}, err
	}
	canonicalRoot, err := CanonicalRoot(root)
	if err != nil {
		return WikiLinkResolution{}, err
	}

	normSource := ""
	sourceDir := ""
	if sourcePath != "" {
		ns, err := NormalizeRelativePath(sourcePath)
		if err != nil {
			return WikiLinkResolution{}, err
		}
		normSource = ns
		if d := path.Dir(ns); d != "." {
			sourceDir = d
		}
	}

	// Same-file heading link: [[#Section]]
	if parsed.Target == "" {
		if normSource == "" {
			return WikiLinkResolution{
				Status:  WikiLinkMissing,
				Heading: parsed.Heading,
				Alias:   parsed.Alias,
			}, nil
		}
		if _, _, _, _, err := SafeResolveExisting(canonicalRoot, normSource); err != nil {
			return WikiLinkResolution{
				Status:  WikiLinkMissing,
				Heading: parsed.Heading,
				Alias:   parsed.Alias,
			}, nil
		}
		return WikiLinkResolution{
			Status:       WikiLinkFound,
			RelativePath: normSource,
			Heading:      parsed.Heading,
			Alias:        parsed.Alias,
		}, nil
	}

	// Priority (1): explicit ./ or ../ relative to source directory ONLY.
	if strings.HasPrefix(parsed.Target, "./") || strings.HasPrefix(parsed.Target, "../") {
		joined := path.Clean(path.Join(sourceDir, parsed.Target))
		if joined == "." || joined == ".." || strings.HasPrefix(joined, "../") {
			return WikiLinkResolution{}, fmt.Errorf("%w: relative wikilink escapes vault", ErrInvalidPath)
		}
		if found, ok, probeErr := probeMarkdownExact(canonicalRoot, joined); probeErr != nil {
			return WikiLinkResolution{}, probeErr
		} else if ok {
			return WikiLinkResolution{
				Status:       WikiLinkFound,
				RelativePath: found,
				Heading:      parsed.Heading,
				Alias:        parsed.Alias,
			}, nil
		}
		return WikiLinkResolution{
			Status:  WikiLinkMissing,
			Heading: parsed.Heading,
			Alias:   parsed.Alias,
		}, nil
	}

	// Priority (2): exact probe at <vaultRoot>/<note>.md and <sourceDir>/<note>.md.
	if found, ok, probeErr := probeMarkdownExact(canonicalRoot, parsed.Target); probeErr != nil {
		return WikiLinkResolution{}, probeErr
	} else if ok {
		return WikiLinkResolution{
			Status:       WikiLinkFound,
			RelativePath: found,
			Heading:      parsed.Heading,
			Alias:        parsed.Alias,
		}, nil
	}
	if sourceDir != "" {
		relCandidate := path.Join(sourceDir, parsed.Target)
		if found, ok, probeErr := probeMarkdownExact(canonicalRoot, relCandidate); probeErr != nil {
			return WikiLinkResolution{}, probeErr
		} else if ok {
			return WikiLinkResolution{
				Status:       WikiLinkFound,
				RelativePath: found,
				Heading:      parsed.Heading,
				Alias:        parsed.Alias,
			}, nil
		}
	}

	// Priority (3): background vault-wide stem index.
	if !idx.EnsureAsync(canonicalRoot) {
		return WikiLinkResolution{
			Status:  WikiLinkIndexing,
			Heading: parsed.Heading,
			Alias:   parsed.Alias,
		}, nil
	}

	idx.mu.Lock()
	byStem := idx.byStem
	idx.mu.Unlock()

	targetNoExt := stripMarkdownExt(parsed.Target)
	stem := path.Base(targetNoExt)
	matches := byStem[strings.ToLower(stem)]
	if len(matches) == 0 {
		return WikiLinkResolution{
			Status:  WikiLinkMissing,
			Heading: parsed.Heading,
			Alias:   parsed.Alias,
		}, nil
	}

	// Case A: plain stem (no '/').
	if !strings.ContainsRune(targetNoExt, '/') {
		if len(matches) == 1 {
			return WikiLinkResolution{
				Status:       WikiLinkFound,
				RelativePath: matches[0],
				Heading:      parsed.Heading,
				Alias:        parsed.Alias,
			}, nil
		}
		// Prefer exact-case stem match if unique.
		var exactCase []string
		for _, m := range matches {
			if stripMarkdownExt(path.Base(m)) == stem {
				exactCase = append(exactCase, m)
			}
		}
		if len(exactCase) == 1 {
			return WikiLinkResolution{
				Status:       WikiLinkFound,
				RelativePath: exactCase[0],
				Heading:      parsed.Heading,
				Alias:        parsed.Alias,
			}, nil
		}
		cands := append([]string(nil), matches...)
		sortWikiCandidates(cands)
		return WikiLinkResolution{
			Status:     WikiLinkAmbiguous,
			Heading:    parsed.Heading,
			Alias:      parsed.Alias,
			Candidates: cands,
		}, nil
	}

	// Case B: partial path with '/' -> shortest-path suffix matching.
	targetLower := strings.ToLower(targetNoExt)
	var suffixMatches []string
	for _, m := range matches {
		mNoExtLower := strings.ToLower(stripMarkdownExt(m))
		if mNoExtLower == targetLower || strings.HasSuffix(mNoExtLower, "/"+targetLower) {
			suffixMatches = append(suffixMatches, m)
		}
	}
	if len(suffixMatches) == 0 {
		return WikiLinkResolution{
			Status:  WikiLinkMissing,
			Heading: parsed.Heading,
			Alias:   parsed.Alias,
		}, nil
	}
	if len(suffixMatches) == 1 {
		return WikiLinkResolution{
			Status:       WikiLinkFound,
			RelativePath: suffixMatches[0],
			Heading:      parsed.Heading,
			Alias:        parsed.Alias,
		}, nil
	}
	sortWikiCandidates(suffixMatches)
	// Shortest-path suffix match: if the top candidate has strictly fewer path
	// segments than the runner-up, select it; otherwise report ambiguity.
	if pathDepth(suffixMatches[0]) < pathDepth(suffixMatches[1]) {
		return WikiLinkResolution{
			Status:       WikiLinkFound,
			RelativePath: suffixMatches[0],
			Heading:      parsed.Heading,
			Alias:        parsed.Alias,
		}, nil
	}
	return WikiLinkResolution{
		Status:     WikiLinkAmbiguous,
		Heading:    parsed.Heading,
		Alias:      parsed.Alias,
		Candidates: suffixMatches,
	}, nil
}

// probeMarkdownExact probes canonicalRoot for rel (adding .md if missing) with
// case-insensitive extension matching, exact on-disk leaf casing, and strict
// symlink rejection.
func probeMarkdownExact(canonicalRoot, rel string) (string, bool, error) {
	norm, err := NormalizeRelativePath(rel)
	if err != nil {
		return "", false, err
	}
	hasExt := hasMarkdownExt(norm)
	wantStem := stripMarkdownExt(path.Base(norm))
	parentRel := path.Dir(norm)
	if parentRel == "." {
		parentRel = ""
	}

	directBase := path.Base(norm)
	if !hasExt {
		directBase += ".md"
	}

	parentAbs, _, _, err := SafeResolveDir(canonicalRoot, parentRel)
	if err != nil {
		if isSymlinkErr(err) {
			return "", false, err
		}
		return "", false, nil
	}
	entries, err := os.ReadDir(parentAbs)
	if err != nil {
		return "", false, nil
	}

	var exactName, foldedName string
	for _, de := range entries {
		name := de.Name()
		if isHiddenVaultEntry(name) {
			continue
		}
		if !hasMarkdownExt(name) {
			continue
		}
		if name == directBase {
			exactName = name
			break
		}
		if foldedName == "" && strings.EqualFold(stripMarkdownExt(name), wantStem) {
			foldedName = name
		}
	}

	chosen := exactName
	if chosen == "" {
		chosen = foldedName
	}
	if chosen == "" {
		return "", false, nil
	}
	candRel := chosen
	if parentRel != "" {
		candRel = path.Join(parentRel, chosen)
	}
	_, resolvedRel, _, info, resErr := SafeResolveExisting(canonicalRoot, candRel)
	if resErr != nil {
		if isSymlinkErr(resErr) {
			return "", false, resErr
		}
		return "", false, nil
	}
	if !info.Mode().IsRegular() {
		return "", false, nil
	}
	return resolvedRel, true, nil
}

func isSymlinkErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), ErrSymlinkRejected.Error())
}

func scanMarkdownIndex(ctx context.Context, canonicalRoot string) (map[string][]string, error) {
	byStem := make(map[string][]string)
	err := filepath.WalkDir(canonicalRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			return nil
		}
		if p == canonicalRoot {
			return nil
		}
		name := d.Name()
		if isHiddenVaultEntry(name) || (d.IsDir() && name == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isSymlinkMode(d.Type()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !hasMarkdownExt(name) {
			return nil
		}
		linfo, err := os.Lstat(p)
		if err != nil || isSymlinkMode(linfo.Mode()) || !linfo.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(canonicalRoot, p)
		if err != nil {
			return nil
		}
		normRel, err := NormalizeRelativePath(filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		stemKey := strings.ToLower(stripMarkdownExt(name))
		byStem[stemKey] = append(byStem[stemKey], normRel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range byStem {
		sortWikiCandidates(byStem[k])
	}
	return byStem, nil
}

func stripMarkdownExt(p string) string {
	if hasMarkdownExt(p) {
		return p[:len(p)-3]
	}
	return p
}

func pathDepth(rel string) int {
	return strings.Count(rel, "/")
}

func sortWikiCandidates(cands []string) {
	sort.Slice(cands, func(i, j int) bool {
		di, dj := pathDepth(cands[i]), pathDepth(cands[j])
		if di != dj {
			return di < dj
		}
		if len(cands[i]) != len(cands[j]) {
			return len(cands[i]) < len(cands[j])
		}
		return compareNatural(cands[i], cands[j]) < 0
	})
}

// BuildWikiLinkURL constructs a `sable-vault://wikilink?...` URL for a parsed
// WikiLink target and optional heading.
func BuildWikiLinkURL(target, heading string) string {
	q := url.Values{}
	if target != "" {
		q.Set("target", target)
	}
	if heading != "" {
		q.Set("heading", heading)
	}
	return WikiLinkScheme + "://wikilink?" + q.Encode()
}

// ParseWikiLinkURL decodes a URL emitted by PreprocessWikiLinks.
func ParseWikiLinkURL(rawURL string) (target, heading string, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != WikiLinkScheme || u.Host != "wikilink" {
		return "", "", false
	}
	q := u.Query()
	target = q.Get("target")
	heading = q.Get("heading")
	if target == "" && heading == "" {
		return "", "", false
	}
	return target, heading, true
}

// PreprocessWikiLinks transforms Obsidian `[[target#heading|alias]]` links into
// `[label](sable-vault://wikilink?...)` and `![[img.png]]` embeds into standard
// Markdown image syntax while leaving YAML frontmatter, fenced code blocks, and
// inline code spans untouched.
func PreprocessWikiLinks(md string) string {
	if !strings.Contains(md, "[[") {
		return md
	}

	var out strings.Builder
	out.Grow(len(md) + 64)

	lines := splitLinesKeepEnding(md)
	i := 0

	// 1. Skip leading YAML frontmatter if present at byte 0.
	if len(lines) > 0 && isFrontmatterFence(lines[0]) {
		endIdx := -1
		for j := 1; j < len(lines); j++ {
			if isFrontmatterClose(lines[j]) {
				endIdx = j
				break
			}
		}
		if endIdx >= 0 {
			for k := 0; k <= endIdx; k++ {
				out.WriteString(lines[k])
			}
			i = endIdx + 1
		}
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0

	for ; i < len(lines); i++ {
		line := lines[i]
		if !inFence {
			if ch, n, ok := matchFenceOpen(line); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
				out.WriteString(line)
				continue
			}
			out.WriteString(preprocessLineWikiLinks(line))
		} else {
			out.WriteString(line)
			if matchFenceClose(line, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
		}
	}
	return out.String()
}

func splitLinesKeepEnding(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func trimLineEnding(line string) string {
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line
}

func isFrontmatterFence(line string) bool {
	return trimLineEnding(line) == "---"
}

func isFrontmatterClose(line string) bool {
	trimmed := trimLineEnding(line)
	return trimmed == "---" || trimmed == "..."
}

func matchFenceOpen(line string) (byte, int, bool) {
	s := trimLineEnding(line)
	spaces := 0
	for spaces < len(s) && spaces < 3 && s[spaces] == ' ' {
		spaces++
	}
	s = s[spaces:]
	if len(s) < 3 {
		return 0, 0, false
	}
	ch := s[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	// CommonMark: backtick info strings cannot contain backticks.
	if ch == '`' && strings.ContainsRune(s[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func matchFenceClose(line string, ch byte, minLen int) bool {
	s := trimLineEnding(line)
	spaces := 0
	for spaces < len(s) && spaces < 3 && s[spaces] == ' ' {
		spaces++
	}
	s = s[spaces:]
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(s[n:]) == ""
}

func preprocessLineWikiLinks(line string) string {
	if !strings.Contains(line, "[[") {
		return line
	}
	var b strings.Builder
	b.Grow(len(line) + 32)
	i := 0
	for i < len(line) {
		// Preserve inline code spans (`...`, ``...``, etc.).
		if line[i] == '`' {
			ticks := 0
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			delim := line[i : i+ticks]
			closeIdx := findMatchingBackticks(line, i+ticks, ticks)
			if closeIdx >= 0 {
				b.WriteString(line[i : closeIdx+ticks])
				i = closeIdx + ticks
				continue
			}
			b.WriteString(delim)
			i += ticks
			continue
		}

		// Preserve escaped \[[...]] or \![[...]].
		if line[i] == '\\' && i+1 < len(line) {
			if strings.HasPrefix(line[i+1:], "[[") || strings.HasPrefix(line[i+1:], "![[") {
				b.WriteByte(line[i])
				b.WriteByte(line[i+1])
				i += 2
				continue
			}
		}

		// Image/note embed: ![[...]]
		if strings.HasPrefix(line[i:], "![[") {
			closeIdx := strings.Index(line[i+3:], "]]")
			if closeIdx > 0 {
				inner := line[i+3 : i+3+closeIdx]
				if replacement, ok := renderEmbedWikiLink(inner); ok {
					b.WriteString(replacement)
					i = i + 3 + closeIdx + 2
					continue
				}
			}
		}

		// Standard WikiLink: [[...]]
		if strings.HasPrefix(line[i:], "[[") {
			closeIdx := strings.Index(line[i+2:], "]]")
			if closeIdx > 0 {
				inner := line[i+2 : i+2+closeIdx]
				if replacement, ok := renderWikiLink(inner); ok {
					b.WriteString(replacement)
					i = i + 2 + closeIdx + 2
					continue
				}
			}
		}

		b.WriteByte(line[i])
		i++
	}
	return b.String()
}

func findMatchingBackticks(s string, start, count int) int {
	for i := start; i < len(s); {
		if s[i] == '`' {
			n := 0
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if n == count {
				return i
			}
			i += n
			continue
		}
		i++
	}
	return -1
}

func renderWikiLink(inner string) (string, bool) {
	parsed, err := ParseWikiLink(inner)
	if err != nil {
		return "", false
	}
	label := parsed.Alias
	if label == "" {
		switch {
		case parsed.Target == "" && parsed.Heading != "":
			label = parsed.Heading
		case parsed.Heading != "":
			label = parsed.Target + "#" + parsed.Heading
		default:
			label = parsed.Target
		}
	}
	escapedLabel := escapeMarkdownLabel(label)
	linkURL := BuildWikiLinkURL(parsed.Target, parsed.Heading)
	return fmt.Sprintf("[%s](%s)", escapedLabel, linkURL), true
}

func renderEmbedWikiLink(inner string) (string, bool) {
	targetPart := inner
	alt := ""
	if idx := strings.IndexByte(inner, '|'); idx >= 0 {
		targetPart = inner[:idx]
		alt = strings.TrimSpace(inner[idx+1:])
	}
	target := strings.TrimSpace(targetPart)
	if target == "" || strings.ContainsRune(target, 0) {
		return "", false
	}
	if isEmbedImageExt(target) {
		if alt == "" {
			alt = path.Base(strings.ReplaceAll(target, "\\", "/"))
		}
		encoded := encodeMarkdownPath(strings.ReplaceAll(target, "\\", "/"))
		return fmt.Sprintf("![%s](%s)", escapeMarkdownLabel(alt), encoded), true
	}
	// Non-image embed (e.g. ![[other-note]]) degrades cleanly to a WikiLink.
	return renderWikiLink(inner)
}

func isEmbedImageExt(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif":
		return true
	default:
		return false
	}
}

func escapeMarkdownLabel(s string) string {
	s = strings.ReplaceAll(s, "[", "\\[")
	s = strings.ReplaceAll(s, "]", "\\]")
	return s
}

func encodeMarkdownPath(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}
