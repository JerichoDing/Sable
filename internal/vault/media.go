package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MaxMediaBytes caps local vault image reads and pasted image writes at 10 MiB.
const MaxMediaBytes = 10 * 1024 * 1024

// MediaAsset holds a validated image resolved inside a vault.
type MediaAsset struct {
	RelativePath string `json:"relativePath"`
	AbsPath      string `json:"absPath"`
	MIMEType     string `json:"mimeType"`
	Data         []byte `json:"-"`
	Size         int64  `json:"size"`
}

// SavedMedia reports the stored path of a pasted image.
type SavedMedia struct {
	// RelativePath is the path relative to the vault root (forward slashes).
	RelativePath string `json:"relativePath"`
	// LinkPath is the path relative to the note's directory, ready for Markdown insertion.
	LinkPath string `json:"linkPath"`
	MIMEType string `json:"mimeType"`
	Size     int64  `json:"size"`
}

type obsidianAppConfig struct {
	AttachmentFolderPath string `json:"attachmentFolderPath"`
}

type detectedImage struct {
	mime string
	ext  string
}

var (
	svgDangerousTagRe  = regexp.MustCompile(`(?i)<\s*(script|foreignobject|iframe|object|embed)\b`)
	svgEventHandlerRe  = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)
	svgJavascriptURIRe = regexp.MustCompile(`(?i)(href|xlink:href|src)\s*=\s*["']?\s*(javascript|vbscript|data:text/html)`)
)

// ResolveMedia safely resolves an image referenced from notePath within root,
// enforcing image extension allowlisting, 10 MiB max size, symlink rejection,
// and magic-byte validation (PNG, JPEG, GIF, WebP, safe SVG).
func ResolveMedia(root, notePath, src string) (MediaAsset, error) {
	canonicalRoot, err := CanonicalRoot(root)
	if err != nil {
		return MediaAsset{}, err
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return MediaAsset{}, fmt.Errorf("%w: empty media source", ErrInvalidPath)
	}
	if strings.ContainsRune(src, 0) || strings.ContainsRune(src, ':') {
		return MediaAsset{}, fmt.Errorf("%w: external or invalid media source %q", ErrInvalidPath, src)
	}
	// Strip query/fragment if present (e.g. img.png#center).
	if idx := strings.IndexAny(src, "?#"); idx >= 0 {
		src = src[:idx]
	}
	if decoded, err := url.PathUnescape(src); err == nil {
		src = decoded
	}
	src = strings.ReplaceAll(src, "\\", "/")
	if strings.HasPrefix(src, "/") {
		return MediaAsset{}, fmt.Errorf("%w: absolute media source is not allowed", ErrInvalidPath)
	}

	noteDir := ""
	if notePath != "" {
		normNote, err := NormalizeRelativePath(notePath)
		if err != nil {
			return MediaAsset{}, err
		}
		if d := path.Dir(normNote); d != "." {
			noteDir = d
		}
	}

	candidates, err := buildMediaCandidates(canonicalRoot, noteDir, src)
	if err != nil {
		return MediaAsset{}, err
	}

	var lastErr error
	for _, cand := range candidates {
		absPath, normRel, _, info, resErr := SafeResolveExisting(canonicalRoot, cand)
		if resErr != nil {
			if errors.Is(resErr, ErrSymlinkRejected) {
				return MediaAsset{}, resErr
			}
			lastErr = resErr
			continue
		}
		if !info.Mode().IsRegular() {
			return MediaAsset{}, fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, normRel)
		}
		if !isAllowedMediaExt(normRel) {
			return MediaAsset{}, fmt.Errorf("%w: disallowed media extension %q", ErrInvalidMedia, path.Ext(normRel))
		}
		if info.Size() > MaxMediaBytes {
			return MediaAsset{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrTooLarge, normRel, MaxMediaBytes)
		}
		data, readErr := readBoundedFile(absPath, MaxMediaBytes)
		if readErr != nil {
			return MediaAsset{}, readErr
		}
		detected, ok := detectMediaBytes(data, true)
		if !ok {
			return MediaAsset{}, fmt.Errorf("%w: unrecognized or unsafe image content in %s", ErrInvalidMedia, normRel)
		}
		if !extMatchesMIME(normRel, detected.mime) {
			return MediaAsset{}, fmt.Errorf("%w: extension %q does not match detected type %s", ErrInvalidMedia, path.Ext(normRel), detected.mime)
		}
		return MediaAsset{
			RelativePath: normRel,
			AbsPath:      absPath,
			MIMEType:     detected.mime,
			Data:         data,
			Size:         int64(len(data)),
		}, nil
	}
	if lastErr != nil {
		return MediaAsset{}, lastErr
	}
	return MediaAsset{}, fmt.Errorf("%w: %s", ErrNotFound, src)
}

// SavePastedImage validates image magic bytes and size (<= 10 MiB), resolves
// the destination directory from <vault>/.obsidian/app.json's
// attachmentFolderPath (falling back to <noteDir>/assets/), and writes a unique
// file via os.O_CREATE|os.O_EXCL.
func SavePastedImage(root, notePath string, data []byte, declaredMIME string) (SavedMedia, error) {
	if len(data) == 0 {
		return SavedMedia{}, fmt.Errorf("%w: empty image data", ErrInvalidMedia)
	}
	if len(data) > MaxMediaBytes {
		return SavedMedia{}, fmt.Errorf("%w: image exceeds %d bytes", ErrTooLarge, MaxMediaBytes)
	}
	// Pasted clipboard images must satisfy binary raster magic bytes (PNG/JPEG/GIF/WebP).
	detected, ok := detectMediaBytes(data, false)
	if !ok {
		return SavedMedia{}, fmt.Errorf("%w: unsupported or spoofed image bytes", ErrInvalidMedia)
	}
	if normMIME := normalizeMIME(declaredMIME); normMIME != "" && normMIME != detected.mime {
		return SavedMedia{}, fmt.Errorf("%w: declared MIME %q conflicts with detected %s", ErrInvalidMedia, declaredMIME, detected.mime)
	}

	canonicalRoot, err := CanonicalRoot(root)
	if err != nil {
		return SavedMedia{}, err
	}
	noteDir := ""
	if notePath != "" {
		normNote, err := NormalizeRelativePath(notePath)
		if err != nil {
			return SavedMedia{}, err
		}
		if d := path.Dir(normNote); d != "." {
			noteDir = d
		}
	}

	attachDirRel, err := resolveAttachmentDirRel(canonicalRoot, noteDir)
	if err != nil {
		return SavedMedia{}, err
	}
	attachDirAbs, err := ensureDirSafe(canonicalRoot, attachDirRel)
	if err != nil {
		return SavedMedia{}, err
	}

	ts := time.Now().UnixMilli()
	const maxAttempts = 16
	for range maxAttempts {
		fileName := fmt.Sprintf("pasted-image-%d-%s%s", ts, newShortID()[:8], detected.ext)
		relPath := fileName
		if attachDirRel != "" {
			relPath = path.Join(attachDirRel, fileName)
		}
		absPath := filepath.Join(attachDirAbs, fileName)

		if err := VerifyNoSymlinkEscape(canonicalRoot, attachDirAbs); err != nil {
			return SavedMedia{}, err
		}
		f, openErr := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if openErr != nil {
			if errors.Is(openErr, os.ErrExist) {
				continue
			}
			if errors.Is(openErr, os.ErrPermission) {
				return SavedMedia{}, fmt.Errorf("%w: %v", ErrPermissionDenied, openErr)
			}
			return SavedMedia{}, openErr
		}
		_, writeErr := f.Write(data)
		syncErr := f.Sync()
		closeErr := f.Close()
		if writeErr != nil {
			_ = os.Remove(absPath)
			return SavedMedia{}, writeErr
		}
		if syncErr != nil {
			_ = os.Remove(absPath)
			return SavedMedia{}, syncErr
		}
		if closeErr != nil {
			_ = os.Remove(absPath)
			return SavedMedia{}, closeErr
		}
		if err := VerifyNoSymlinkEscape(canonicalRoot, absPath); err != nil {
			_ = os.Remove(absPath)
			return SavedMedia{}, err
		}

		linkPath := relativeLinkPath(noteDir, relPath)
		return SavedMedia{
			RelativePath: relPath,
			LinkPath:     linkPath,
			MIMEType:     detected.mime,
			Size:         int64(len(data)),
		}, nil
	}
	return SavedMedia{}, fmt.Errorf("%w: unable to allocate unique filename", ErrAlreadyExists)
}

func buildMediaCandidates(canonicalRoot, noteDir, src string) ([]string, error) {
	// Explicit ./ or ../ resolves strictly relative to noteDir.
	if strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../") {
		joined := path.Clean(path.Join(noteDir, src))
		if joined == "." || joined == ".." || strings.HasPrefix(joined, "../") {
			return nil, fmt.Errorf("%w: media path escapes vault", ErrInvalidPath)
		}
		norm, err := NormalizeRelativePath(joined)
		if err != nil {
			return nil, err
		}
		return []string{norm}, nil
	}

	var out []string
	seen := map[string]struct{}{}
	add := func(raw string) {
		norm, err := NormalizeRelativePath(raw)
		if err != nil {
			return
		}
		if _, dup := seen[norm]; dup {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}

	// 1. Relative to note directory (if note is in a subfolder).
	if noteDir != "" {
		add(path.Join(noteDir, src))
	}
	// 2. Relative to vault root.
	add(src)
	// 3. Relative to Obsidian's attachment folder (for bare ![[img.png]] embeds).
	if !strings.ContainsRune(src, '/') {
		if attachDir, err := resolveAttachmentDirRel(canonicalRoot, noteDir); err == nil && attachDir != "" {
			add(path.Join(attachDir, src))
		}
	}
	if len(out) == 0 {
		// Re-run NormalizeRelativePath to return the exact validation error.
		if _, err := NormalizeRelativePath(src); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %s", ErrInvalidPath, src)
	}
	return out, nil
}

// resolveAttachmentDirRel reads <vault>/.obsidian/app.json's attachmentFolderPath
// without following symlinks, falling back to <noteDir>/assets.
func resolveAttachmentDirRel(canonicalRoot, noteDir string) (string, error) {
	fallback := "assets"
	if noteDir != "" {
		fallback = path.Join(noteDir, "assets")
	}

	rawSetting, ok := readObsidianAttachmentFolder(canonicalRoot)
	if !ok {
		return fallback, nil
	}
	setting := strings.TrimSpace(strings.ReplaceAll(rawSetting, "\\", "/"))
	if setting == "" {
		return fallback, nil
	}
	if setting == "/" {
		return "", nil
	}
	if setting == "." || setting == "./" {
		return noteDir, nil
	}
	if strings.HasPrefix(setting, "./") {
		sub := strings.TrimPrefix(setting, "./")
		sub = strings.TrimSuffix(sub, "/")
		joined := sub
		if noteDir != "" {
			joined = path.Join(noteDir, sub)
		}
		norm, err := NormalizeDirPath(joined)
		if err != nil {
			return "", fmt.Errorf("invalid attachmentFolderPath %q: %w", rawSetting, err)
		}
		return norm, nil
	}
	// Vault-root relative folder (e.g. "attachments" or "assets/images").
	trimmed := strings.Trim(setting, "/")
	norm, err := NormalizeDirPath(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid attachmentFolderPath %q: %w", rawSetting, err)
	}
	return norm, nil
}

func readObsidianAttachmentFolder(canonicalRoot string) (string, bool) {
	obsDir := filepath.Join(canonicalRoot, ".obsidian")
	info, err := os.Lstat(obsDir)
	if err != nil || isSymlinkMode(info.Mode()) || !info.IsDir() {
		return "", false
	}
	appJSON := filepath.Join(obsDir, "app.json")
	fInfo, err := os.Lstat(appJSON)
	if err != nil || isSymlinkMode(fInfo.Mode()) || !fInfo.Mode().IsRegular() || fInfo.Size() > 1024*1024 {
		return "", false
	}
	raw, err := readBoundedFile(appJSON, 1024*1024)
	if err != nil {
		return "", false
	}
	var cfg obsidianAppConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", false
	}
	if strings.TrimSpace(cfg.AttachmentFolderPath) == "" {
		return "", false
	}
	return cfg.AttachmentFolderPath, true
}

func relativeLinkPath(noteDir, targetRel string) string {
	if noteDir == "" {
		return targetRel
	}
	rel, err := filepath.Rel(filepath.FromSlash(noteDir), filepath.FromSlash(targetRel))
	if err != nil {
		return targetRel
	}
	return filepath.ToSlash(rel)
}

func isAllowedMediaExt(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return true
	default:
		return false
	}
}

func extMatchesMIME(p, mime string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png":
		return mime == "image/png"
	case ".jpg", ".jpeg":
		return mime == "image/jpeg"
	case ".gif":
		return mime == "image/gif"
	case ".webp":
		return mime == "image/webp"
	case ".svg":
		return mime == "image/svg+xml"
	default:
		return false
	}
}

func normalizeMIME(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if idx := strings.IndexByte(m, ';'); idx >= 0 {
		m = strings.TrimSpace(m[:idx])
	}
	if m == "image/jpg" {
		return "image/jpeg"
	}
	return m
}

func detectMediaBytes(data []byte, allowSafeSVG bool) (detectedImage, bool) {
	// PNG: 89 50 4E 47 0D 0A 1A 0A
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return detectedImage{mime: "image/png", ext: ".png"}, true
	}
	// JPEG: FF D8 FF
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return detectedImage{mime: "image/jpeg", ext: ".jpg"}, true
	}
	// GIF: GIF87a or GIF89a
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return detectedImage{mime: "image/gif", ext: ".gif"}, true
	}
	// WebP: RIFF....WEBP
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return detectedImage{mime: "image/webp", ext: ".webp"}, true
	}
	if allowSafeSVG && isSafeSVG(data) {
		return detectedImage{mime: "image/svg+xml", ext: ".svg"}, true
	}
	return detectedImage{}, false
}

func isSafeSVG(data []byte) bool {
	if len(data) == 0 || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) // optional UTF-8 BOM
	trimmed = bytes.TrimSpace(trimmed)
	// Skip optional XML declaration or comments before <svg.
	s := string(trimmed)
	for {
		if strings.HasPrefix(s, "<?xml") {
			end := strings.Index(s, "?>")
			if end < 0 {
				return false
			}
			s = strings.TrimSpace(s[end+2:])
			continue
		}
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s, "-->")
			if end < 0 {
				return false
			}
			s = strings.TrimSpace(s[end+3:])
			continue
		}
		break
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "<svg") {
		return false
	}
	if !strings.Contains(lower, "</svg>") && !strings.HasSuffix(lower, "/>") {
		return false
	}
	if svgDangerousTagRe.MatchString(s) {
		return false
	}
	if svgEventHandlerRe.MatchString(s) {
		return false
	}
	if svgJavascriptURIRe.MatchString(s) {
		return false
	}
	return true
}
