// Package vault implements the local Obsidian Vault domain layer:
// configuration, auto-discovery, strict path security, paginated directory
// listing, optimistic-locked document CRUD, WikiLink resolution, media
// handling, file watching, and Agent-to-UI presentation coordination.
package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Structured sentinel errors for vault operations.
var (
	ErrVaultNotConfigured = errors.New("vault not configured")
	ErrVaultUnavailable   = errors.New("vault unavailable")
	ErrPermissionDenied   = errors.New("permission denied")
	ErrSymlinkRejected    = errors.New("symlink or junction rejected")
	ErrReadOnly           = errors.New("vault is read-only")
	ErrConflict           = errors.New("document conflict")
	ErrTooLarge           = errors.New("file exceeds size limit")
	ErrInvalidPath        = errors.New("invalid vault path")
	ErrNotFound           = errors.New("not found")
	ErrAlreadyExists      = errors.New("already exists")
	ErrStaleIdentity      = errors.New("stale or mismatched vault identity")
	ErrCursorExpired      = errors.New("directory cursor expired or invalid")
	ErrInvalidMedia       = errors.New("unsupported or invalid media")
)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// NormalizeRelativePath validates and normalizes a non-empty vault-relative
// path to forward-slash form. It rejects NUL/control characters, absolute
// paths, drive letters, UNC paths, empty segments, "." and "..", colons
// (NTFS ADS / drive specifiers), trailing spaces or dots, and Windows
// reserved device names (with or without extensions).
func NormalizeRelativePath(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("%w: path is empty", ErrInvalidPath)
	}
	for _, r := range rel {
		if r == 0 || r < 0x20 {
			return "", fmt.Errorf("%w: path contains control character", ErrInvalidPath)
		}
	}
	if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("%w: absolute or UNC path is not allowed", ErrInvalidPath)
	}
	if len(rel) >= 2 && isASCIIAlpha(rel[0]) && rel[1] == ':' {
		return "", fmt.Errorf("%w: drive-qualified path is not allowed", ErrInvalidPath)
	}
	if strings.ContainsRune(rel, ':') {
		return "", fmt.Errorf("%w: colon is not allowed in path", ErrInvalidPath)
	}

	normalized := strings.ReplaceAll(rel, "\\", "/")
	segments := strings.Split(normalized, "/")
	for _, seg := range segments {
		if seg == "" {
			return "", fmt.Errorf("%w: empty path segment", ErrInvalidPath)
		}
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: relative traversal segment %q is not allowed", ErrInvalidPath, seg)
		}
		if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
			return "", fmt.Errorf("%w: trailing space or dot in segment %q", ErrInvalidPath, seg)
		}
		if isWindowsReservedName(seg) {
			return "", fmt.Errorf("%w: reserved device name %q", ErrInvalidPath, seg)
		}
	}
	return strings.Join(segments, "/"), nil
}

// NormalizeDirPath normalizes a vault-relative directory path, allowing ""
// to represent the vault root.
func NormalizeDirPath(rel string) (string, error) {
	if rel == "" {
		return "", nil
	}
	return NormalizeRelativePath(rel)
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWindowsReservedName(seg string) bool {
	base := seg
	if idx := strings.IndexByte(seg, '.'); idx >= 0 {
		base = seg[:idx]
	}
	base = strings.TrimRight(base, " ")
	_, reserved := windowsReservedNames[strings.ToUpper(base)]
	return reserved
}

// CanonicalRoot validates that root exists, is a real directory (not a symlink
// at its leaf), and returns its symlink-resolved canonical path.
func CanonicalRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: root path is empty", ErrVaultNotConfigured)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVaultUnavailable, err)
	}
	clean := filepath.Clean(abs)
	info, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", ErrVaultUnavailable, clean)
		}
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return "", fmt.Errorf("%w: %v", ErrVaultUnavailable, err)
	}
	if isSymlinkMode(info.Mode()) {
		return "", fmt.Errorf("%w: vault root cannot be a symlink", ErrSymlinkRejected)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: vault root is not a directory", ErrVaultUnavailable)
	}
	canonical, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVaultUnavailable, err)
	}
	cInfo, err := os.Stat(canonical)
	if err != nil || !cInfo.IsDir() {
		return "", fmt.Errorf("%w: canonical vault root is not a directory", ErrVaultUnavailable)
	}
	return filepath.Clean(canonical), nil
}

// SafeResolve resolves rel inside root using strict path normalization and
// segment-by-segment os.Lstat plus filepath.EvalSymlinks verification so no
// symlink or junction can escape the vault boundary. The target itself may
// not exist yet (e.g. for create/write), but every existing prefix segment
// must be a real directory with no symlinks.
func SafeResolve(root, rel string) (absPath string, normRel string, canonicalRoot string, err error) {
	normRel, err = NormalizeRelativePath(rel)
	if err != nil {
		return "", "", "", err
	}
	canonicalRoot, err = CanonicalRoot(root)
	if err != nil {
		return "", "", "", err
	}
	absPath, err = resolveSegments(canonicalRoot, normRel)
	if err != nil {
		return "", "", "", err
	}
	return absPath, normRel, canonicalRoot, nil
}

// SafeResolveDir is like SafeResolve but allows rel == "" to resolve to the
// canonical vault root directory.
func SafeResolveDir(root, rel string) (absPath string, normRel string, canonicalRoot string, err error) {
	canonicalRoot, err = CanonicalRoot(root)
	if err != nil {
		return "", "", "", err
	}
	if rel == "" {
		return canonicalRoot, "", canonicalRoot, nil
	}
	normRel, err = NormalizeRelativePath(rel)
	if err != nil {
		return "", "", "", err
	}
	absPath, err = resolveSegments(canonicalRoot, normRel)
	if err != nil {
		return "", "", "", err
	}
	return absPath, normRel, canonicalRoot, nil
}

// SafeResolveExisting resolves rel inside root and verifies the target exists
// without traversing any symlinks.
func SafeResolveExisting(root, rel string) (absPath string, normRel string, canonicalRoot string, info os.FileInfo, err error) {
	absPath, normRel, canonicalRoot, err = SafeResolve(root, rel)
	if err != nil {
		return "", "", "", nil, err
	}
	info, err = os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", "", nil, fmt.Errorf("%w: %s", ErrNotFound, normRel)
		}
		if errors.Is(err, os.ErrPermission) {
			return "", "", "", nil, fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return "", "", "", nil, err
	}
	if isSymlinkMode(info.Mode()) {
		return "", "", "", nil, fmt.Errorf("%w: %s", ErrSymlinkRejected, normRel)
	}
	evalPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("%w: %v", ErrSymlinkRejected, err)
	}
	evalPath = filepath.Clean(evalPath)
	if evalPath != absPath || !isWithinRoot(canonicalRoot, evalPath) {
		return "", "", "", nil, fmt.Errorf("%w: resolved path escapes vault", ErrSymlinkRejected)
	}
	return absPath, normRel, canonicalRoot, info, nil
}

// VerifyNoSymlinkEscape re-verifies that absPath is inside canonicalRoot and
// that no segment between canonicalRoot and absPath is a symlink or junction.
// Call this before and after writes to mitigate TOCTOU races.
func VerifyNoSymlinkEscape(canonicalRoot, absPath string) error {
	cleanRoot := filepath.Clean(canonicalRoot)
	cleanAbs := filepath.Clean(absPath)
	if cleanAbs == cleanRoot {
		evalRoot, err := filepath.EvalSymlinks(cleanRoot)
		if err != nil || filepath.Clean(evalRoot) != cleanRoot {
			return fmt.Errorf("%w: vault root changed", ErrSymlinkRejected)
		}
		return nil
	}
	if !isWithinRoot(cleanRoot, cleanAbs) {
		return fmt.Errorf("%w: path outside vault root", ErrInvalidPath)
	}
	rel, err := filepath.Rel(cleanRoot, cleanAbs)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	normRel, err := NormalizeRelativePath(filepath.ToSlash(rel))
	if err != nil {
		return err
	}
	resolved, err := resolveSegments(cleanRoot, normRel)
	if err != nil {
		return err
	}
	if resolved != cleanAbs {
		return fmt.Errorf("%w: path mismatch after verification", ErrSymlinkRejected)
	}
	return nil
}

func resolveSegments(canonicalRoot, normRel string) (string, error) {
	segments := strings.Split(normRel, "/")
	cur := canonicalRoot
	existingPrefix := canonicalRoot
	prefixEnded := false

	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		if prefixEnded {
			continue
		}
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				prefixEnded = true
				continue
			}
			if errors.Is(err, os.ErrPermission) {
				return "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
			}
			return "", fmt.Errorf("%w: %v", ErrInvalidPath, err)
		}
		if isSymlinkMode(info.Mode()) {
			return "", fmt.Errorf("%w: %s", ErrSymlinkRejected, strings.Join(segments[:i+1], "/"))
		}
		if i < len(segments)-1 && !info.IsDir() {
			return "", fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, strings.Join(segments[:i+1], "/"))
		}
		existingPrefix = cur
	}

	evalPrefix, err := filepath.EvalSymlinks(existingPrefix)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrSymlinkRejected, err)
	}
	evalPrefix = filepath.Clean(evalPrefix)
	if evalPrefix != existingPrefix || !isWithinRoot(canonicalRoot, evalPrefix) {
		return "", fmt.Errorf("%w: symlink escape detected", ErrSymlinkRejected)
	}
	if !isWithinRoot(canonicalRoot, cur) {
		return "", fmt.Errorf("%w: path escapes vault root", ErrInvalidPath)
	}
	return cur, nil
}

// ensureDirSafe creates missing directories along normDirRel inside canonicalRoot
// segment-by-segment, checking each segment with Lstat to prevent symlink traversal.
func ensureDirSafe(canonicalRoot, normDirRel string) (string, error) {
	if normDirRel == "" {
		if err := VerifyNoSymlinkEscape(canonicalRoot, canonicalRoot); err != nil {
			return "", err
		}
		return canonicalRoot, nil
	}
	segments := strings.Split(normDirRel, "/")
	cur := canonicalRoot
	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if mkErr := os.Mkdir(cur, 0o755); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
					return "", mkErr
				}
				info, err = os.Lstat(cur)
				if err != nil {
					return "", err
				}
			} else if errors.Is(err, os.ErrPermission) {
				return "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
			} else {
				return "", err
			}
		}
		if isSymlinkMode(info.Mode()) {
			return "", fmt.Errorf("%w: %s", ErrSymlinkRejected, strings.Join(segments[:i+1], "/"))
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, strings.Join(segments[:i+1], "/"))
		}
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, cur); err != nil {
		return "", err
	}
	return cur, nil
}

func isSymlinkMode(m os.FileMode) bool {
	return m&os.ModeSymlink != 0
}

func isWithinRoot(canonicalRoot, target string) bool {
	if target == canonicalRoot {
		return true
	}
	prefix := canonicalRoot
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix += string(os.PathSeparator)
	}
	return strings.HasPrefix(target, prefix)
}

func hasMarkdownExt(p string) bool {
	return strings.EqualFold(filepath.Ext(p), ".md")
}
