package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// MaxDocumentBytes caps Markdown document reads and writes at 2 MiB.
const MaxDocumentBytes = 2 * 1024 * 1024

// Document represents a loaded Markdown note from a vault.
type Document struct {
	RelativePath string `json:"relativePath"`
	Content      string `json:"content"`
	SHA256       string `json:"sha256"`
	Size         int64  `json:"size"`
	ModTimeUnix  int64  `json:"modTimeUnix"`
}

// WriteDocumentRequest specifies a document save with optional SHA-256
// optimistic concurrency control.
type WriteDocumentRequest struct {
	RelativePath    string `json:"relativePath"`
	Content         string `json:"content"`
	ExpectedSHA256  string `json:"expectedSha256,omitempty"`
	CreateIfMissing bool   `json:"createIfMissing,omitempty"`
}

// WriteDocumentResult reports the outcome of WriteDocument. When an optimistic
// lock conflict occurs, Conflict is true, CurrentSHA256 holds the current on-disk
// digest, and ErrConflict is returned.
type WriteDocumentResult struct {
	RelativePath  string `json:"relativePath"`
	SHA256        string `json:"sha256,omitempty"`
	Size          int64  `json:"size,omitempty"`
	ModTimeUnix   int64  `json:"modTimeUnix,omitempty"`
	Conflict      bool   `json:"conflict,omitempty"`
	CurrentSHA256 string `json:"currentSha256,omitempty"`
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ReadDocument reads a Markdown note within root, enforcing path security,
// symlink rejection, and the 2 MiB size ceiling.
func ReadDocument(root, rel string) (Document, error) {
	absPath, normRel, _, info, err := SafeResolveExisting(root, rel)
	if err != nil {
		return Document{}, err
	}
	if !hasMarkdownExt(normRel) {
		return Document{}, fmt.Errorf("%w: only .md documents are supported", ErrInvalidPath)
	}
	if !info.Mode().IsRegular() {
		return Document{}, fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, normRel)
	}
	if info.Size() > MaxDocumentBytes {
		return Document{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrTooLarge, normRel, MaxDocumentBytes)
	}

	data, err := readBoundedFile(absPath, MaxDocumentBytes)
	if err != nil {
		return Document{}, err
	}
	return Document{
		RelativePath: normRel,
		Content:      string(data),
		SHA256:       sha256Hex(data),
		Size:         int64(len(data)),
		ModTimeUnix:  info.ModTime().Unix(),
	}, nil
}

// WriteDocument atomically writes a Markdown note within root, verifying
// ExpectedSHA256 when provided and checking for symlink escapes before and
// after the rename.
func WriteDocument(root string, req WriteDocumentRequest) (WriteDocumentResult, error) {
	if len(req.Content) > MaxDocumentBytes {
		return WriteDocumentResult{}, fmt.Errorf("%w: content exceeds %d bytes", ErrTooLarge, MaxDocumentBytes)
	}
	absPath, normRel, canonicalRoot, err := SafeResolve(root, req.RelativePath)
	if err != nil {
		return WriteDocumentResult{}, err
	}
	if !hasMarkdownExt(normRel) {
		return WriteDocumentResult{}, fmt.Errorf("%w: only .md documents are supported", ErrInvalidPath)
	}

	var existingMode os.FileMode = 0o644
	info, statErr := os.Lstat(absPath)
	if statErr == nil {
		if isSymlinkMode(info.Mode()) {
			return WriteDocumentResult{}, fmt.Errorf("%w: %s", ErrSymlinkRejected, normRel)
		}
		if !info.Mode().IsRegular() {
			return WriteDocumentResult{}, fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, normRel)
		}
		existingMode = info.Mode().Perm()
		if req.ExpectedSHA256 != "" {
			curBytes, readErr := readBoundedFile(absPath, MaxDocumentBytes)
			if readErr != nil {
				return WriteDocumentResult{}, readErr
			}
			curSHA := sha256Hex(curBytes)
			if curSHA != req.ExpectedSHA256 {
				return WriteDocumentResult{
					RelativePath:  normRel,
					Conflict:      true,
					CurrentSHA256: curSHA,
				}, fmt.Errorf("%w: expected %s, got %s", ErrConflict, req.ExpectedSHA256, curSHA)
			}
		}
	} else if errors.Is(statErr, os.ErrNotExist) {
		if req.ExpectedSHA256 != "" {
			return WriteDocumentResult{
				RelativePath:  normRel,
				Conflict:      true,
				CurrentSHA256: "",
			}, fmt.Errorf("%w: document was removed externally", ErrConflict)
		}
		// Ensure parent directory exists safely without symlinks.
		parentRel := path.Dir(normRel)
		if parentRel == "." {
			parentRel = ""
		}
		if _, err := ensureDirSafe(canonicalRoot, parentRel); err != nil {
			return WriteDocumentResult{}, err
		}
	} else if errors.Is(statErr, os.ErrPermission) {
		return WriteDocumentResult{}, fmt.Errorf("%w: %v", ErrPermissionDenied, statErr)
	} else {
		return WriteDocumentResult{}, statErr
	}

	parentDir := filepath.Dir(absPath)
	if err := VerifyNoSymlinkEscape(canonicalRoot, parentDir); err != nil {
		return WriteDocumentResult{}, err
	}

	contentBytes := []byte(req.Content)
	f, err := os.CreateTemp(parentDir, ".sable-vault-*.tmp")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return WriteDocumentResult{}, fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return WriteDocumentResult{}, err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := f.Chmod(existingMode); err != nil {
		_ = f.Close()
		return WriteDocumentResult{}, err
	}
	if _, err := f.Write(contentBytes); err != nil {
		_ = f.Close()
		return WriteDocumentResult{}, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return WriteDocumentResult{}, err
	}
	if err := f.Close(); err != nil {
		return WriteDocumentResult{}, err
	}

	// Pre-rename TOCTOU check: make sure target did not turn into a symlink.
	if preInfo, preErr := os.Lstat(absPath); preErr == nil && isSymlinkMode(preInfo.Mode()) {
		return WriteDocumentResult{}, fmt.Errorf("%w: %s", ErrSymlinkRejected, normRel)
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, parentDir); err != nil {
		return WriteDocumentResult{}, err
	}

	if err := os.Rename(tmpPath, absPath); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return WriteDocumentResult{}, fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return WriteDocumentResult{}, err
	}
	cleanup = false

	// Post-write TOCTOU verification.
	if err := VerifyNoSymlinkEscape(canonicalRoot, absPath); err != nil {
		return WriteDocumentResult{}, err
	}

	finalInfo, err := os.Lstat(absPath)
	if err != nil {
		return WriteDocumentResult{}, err
	}
	return WriteDocumentResult{
		RelativePath: normRel,
		SHA256:       sha256Hex(contentBytes),
		Size:         int64(len(contentBytes)),
		ModTimeUnix:  finalInfo.ModTime().Unix(),
	}, nil
}

// CreateUntitled creates a new uniquely named note ("Untitled YYYY-MM-DD.md",
// "Untitled YYYY-MM-DD 2.md", ...) in folderRel ("" = vault root) using
// os.O_CREATE|os.O_EXCL for concurrency safety.
func CreateUntitled(root, folderRel string, now time.Time) (Document, error) {
	if now.IsZero() {
		now = time.Now()
	}
	absDir, normDir, canonicalRoot, err := SafeResolveDir(root, folderRel)
	if err != nil {
		return Document{}, err
	}
	dirInfo, err := os.Lstat(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Document{}, fmt.Errorf("%w: %s", ErrNotFound, normDir)
		}
		return Document{}, err
	}
	if isSymlinkMode(dirInfo.Mode()) {
		return Document{}, fmt.Errorf("%w: %s", ErrSymlinkRejected, normDir)
	}
	if !dirInfo.IsDir() {
		return Document{}, fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, normDir)
	}

	dateStr := now.Format("2006-01-02")
	const maxAttempts = 1000
	for n := 1; n <= maxAttempts; n++ {
		var name string
		if n == 1 {
			name = fmt.Sprintf("Untitled %s.md", dateStr)
		} else {
			name = fmt.Sprintf("Untitled %s %d.md", dateStr, n)
		}
		rel := name
		if normDir != "" {
			rel = path.Join(normDir, name)
		}
		absPath := filepath.Join(absDir, name)
		if err := VerifyNoSymlinkEscape(canonicalRoot, absDir); err != nil {
			return Document{}, err
		}
		f, openErr := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if openErr != nil {
			if errors.Is(openErr, os.ErrExist) {
				continue
			}
			if errors.Is(openErr, os.ErrPermission) {
				return Document{}, fmt.Errorf("%w: %v", ErrPermissionDenied, openErr)
			}
			return Document{}, openErr
		}
		closeErr := f.Close()
		if closeErr != nil {
			return Document{}, closeErr
		}
		if err := VerifyNoSymlinkEscape(canonicalRoot, absPath); err != nil {
			return Document{}, err
		}
		info, statErr := os.Lstat(absPath)
		if statErr != nil {
			return Document{}, statErr
		}
		return Document{
			RelativePath: rel,
			Content:      "",
			SHA256:       sha256Hex(nil),
			Size:         0,
			ModTimeUnix:  info.ModTime().Unix(),
		}, nil
	}
	return Document{}, fmt.Errorf("%w: exhausted untitled note names for %s", ErrAlreadyExists, dateStr)
}

// CreateFolder creates a new folder at rel inside root safely without following
// symlinks.
func CreateFolder(root, rel string) (string, error) {
	absPath, normRel, canonicalRoot, err := SafeResolve(root, rel)
	if err != nil {
		return "", err
	}
	if _, statErr := os.Lstat(absPath); statErr == nil {
		return "", fmt.Errorf("%w: %s", ErrAlreadyExists, normRel)
	}
	parentRel := path.Dir(normRel)
	if parentRel == "." {
		parentRel = ""
	}
	if _, err := ensureDirSafe(canonicalRoot, parentRel); err != nil {
		return "", err
	}
	if err := os.Mkdir(absPath, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%w: %s", ErrAlreadyExists, normRel)
		}
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return "", err
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, absPath); err != nil {
		return "", err
	}
	return normRel, nil
}

// Rename moves or renames a Markdown file or folder within root.
func Rename(root, oldRel, newRel string) (string, error) {
	oldAbs, oldNorm, canonicalRoot, oldInfo, err := SafeResolveExisting(root, oldRel)
	if err != nil {
		return "", err
	}
	newAbs, newNorm, _, err := SafeResolve(root, newRel)
	if err != nil {
		return "", err
	}
	if oldNorm == newNorm {
		return newNorm, nil
	}
	if !oldInfo.IsDir() {
		if !hasMarkdownExt(oldNorm) || !hasMarkdownExt(newNorm) {
			return "", fmt.Errorf("%w: document rename requires .md extension", ErrInvalidPath)
		}
	}

	// Prevent moving a folder into itself.
	if oldInfo.IsDir() && strings.HasPrefix(newNorm, oldNorm+"/") {
		return "", fmt.Errorf("%w: cannot move folder into itself", ErrInvalidPath)
	}

	// Allow case-only rename on case-insensitive filesystems (e.g., macOS APFS).
	caseOnly := strings.EqualFold(oldNorm, newNorm)
	if !caseOnly {
		if dstInfo, dstErr := os.Lstat(newAbs); dstErr == nil {
			if isSymlinkMode(dstInfo.Mode()) {
				return "", fmt.Errorf("%w: %s", ErrSymlinkRejected, newNorm)
			}
			return "", fmt.Errorf("%w: %s", ErrAlreadyExists, newNorm)
		}
	}

	dstParentRel := path.Dir(newNorm)
	if dstParentRel == "." {
		dstParentRel = ""
	}
	if _, err := ensureDirSafe(canonicalRoot, dstParentRel); err != nil {
		return "", err
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, filepath.Dir(newAbs)); err != nil {
		return "", err
	}

	if err := os.Rename(oldAbs, newAbs); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return "", err
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, newAbs); err != nil {
		return "", err
	}
	return newNorm, nil
}

// Delete removes a file or directory inside root. Refuses deleting the vault
// root itself and rejects symlinks.
func Delete(root, rel string) error {
	absPath, normRel, canonicalRoot, info, err := SafeResolveExisting(root, rel)
	if err != nil {
		return err
	}
	if absPath == canonicalRoot {
		return fmt.Errorf("%w: cannot delete vault root", ErrInvalidPath)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("%w: unsupported file type %s", ErrInvalidPath, normRel)
	}
	if info.IsDir() {
		if err := os.RemoveAll(absPath); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return fmt.Errorf("%w: %v", ErrPermissionDenied, err)
			}
			return err
		}
		return nil
	}
	if err := os.Remove(absPath); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return err
	}
	return nil
}

func readBoundedFile(absPath string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(absPath))
		}
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("%w: %v", ErrPermissionDenied, err)
		}
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: exceeds %d bytes", ErrTooLarge, maxBytes)
	}
	return data, nil
}
