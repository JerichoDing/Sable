package browser

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sable/internal/pi"
)

func openAllowed(scope pi.NativeScope, raw string) (*os.File, string, error) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return nil, "", fmt.Errorf("file path required")
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(scope.ProjectRoot, path)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, "", err
	}
	for _, base := range append([]string{scope.ProjectRoot}, scope.AttachedDirs...) {
		if base == "" {
			continue
		}
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(realBase, canonical)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		root, err := os.OpenRoot(realBase)
		if err != nil {
			return nil, "", err
		}
		f, err := root.Open(rel)
		root.Close()
		if err != nil {
			return nil, "", err
		}
		return f, canonical, nil
	}
	return nil, "", fmt.Errorf("file is outside the session's authorized directories")
}

// ReadAuthorizedUploadFiles validates each path against the session's authorized
// ProjectRoot and AttachedDirs via realpath + os.OpenRoot, enforces regular files
// within maxBytes (default 32 MiB), and returns base64 payloads for WKWebView
// DataTransfer + File injection.
func ReadAuthorizedUploadFiles(ctx context.Context, scope pi.NativeScope, filePaths []string, maxBytes int64) ([]UploadFilePayload, error) {
	if len(filePaths) == 0 || len(filePaths) > MaxUploadFiles {
		return nil, fmt.Errorf("upload requires 1–%d files", MaxUploadFiles)
	}
	if maxBytes <= 0 {
		maxBytes = MaxUploadFileBytes
	}
	out := make([]UploadFilePayload, 0, len(filePaths))
	for _, rawPath := range filePaths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, canonical, err := openAllowed(scope, rawPath)
		if err != nil {
			return nil, err
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
			f.Close()
			return nil, fmt.Errorf("upload requires regular files of at most %d MiB", maxBytes/(1024*1024))
		}
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("upload file exceeds size limit")
		}
		name := filepath.Base(canonical)
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if mimeType == "" {
			if len(data) > 0 {
				mimeType = http.DetectContentType(data)
			} else {
				mimeType = "application/octet-stream"
			}
		}
		out = append(out, UploadFilePayload{
			Name:     name,
			MimeType: mimeType,
			Base64:   base64.StdEncoding.EncodeToString(data),
			Size:     int64(len(data)),
		})
	}
	return out, nil
}

// preview serves local HTML files/directories or inline HTML over an ephemeral
// 127.0.0.1:0 HTTP server gated by a 24-byte random nonce path prefix.
// SECURITY: Never replace this with a custom mygo.Protocol scheme, because MyGo
// treats custom protocol schemes as app-trusted origins with Go binding access.
type preview struct {
	url           string
	canonicalPath string
	server        *http.Server
	listener      net.Listener
}

func (p *preview) close() {
	if p == nil {
		return
	}
	_ = p.server.Close()
	_ = p.listener.Close()
}

// resolvePreviewTarget authorizes rawPath and resolves either an HTML file
// (.html/.htm) or a directory containing index.html/index.htm.
func resolvePreviewTarget(scope pi.NativeScope, rawPath string) (base, entry, canonicalPath string, err error) {
	f, canonical, err := openAllowed(scope, rawPath)
	if err != nil {
		return "", "", "", err
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return "", "", "", err
	}
	if info.IsDir() {
		for _, candidate := range []string{"index.html", "index.htm"} {
			indexPath := filepath.Join(canonical, candidate)
			indexFile, indexCanonical, openErr := openAllowed(scope, indexPath)
			if openErr != nil {
				continue
			}
			indexInfo, statErr := indexFile.Stat()
			indexFile.Close()
			if statErr == nil && indexInfo.Mode().IsRegular() {
				return canonical, candidate, indexCanonical, nil
			}
		}
		return "", "", "", fmt.Errorf("preview directory must contain index.html or index.htm")
	}
	if !info.Mode().IsRegular() {
		return "", "", "", fmt.Errorf("preview requires a regular HTML file or directory")
	}
	if ext := strings.ToLower(filepath.Ext(canonical)); ext != ".html" && ext != ".htm" {
		return "", "", "", fmt.Errorf("preview requires an HTML file")
	}
	return filepath.Dir(canonical), filepath.Base(canonical), canonical, nil
}

func newPreview(scope pi.NativeScope, path, html string) (*preview, error) {
	if (path == "") == (html == "") {
		return nil, fmt.Errorf("preview requires exactly one of path or html")
	}
	if len(html) > 2*1024*1024 {
		return nil, fmt.Errorf("preview HTML exceeds 2 MiB")
	}
	var base, entry, canonicalPath string
	if path != "" {
		var err error
		base, entry, canonicalPath, err = resolvePreviewTarget(scope, path)
		if err != nil {
			return nil, err
		}
	} else {
		entry = "index.html"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var nonce [24]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		listener.Close()
		return nil, err
	}
	prefix := "/" + hex.EncodeToString(nonce[:]) + "/"
	host := listener.Addr().String()
	p := &preview{
		listener:      listener,
		canonicalPath: canonicalPath,
		url:           "http://" + host + prefix + url.PathEscape(entry),
	}
	p.server = &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			name := strings.TrimPrefix(r.URL.Path, prefix)
			if html != "" {
				if name != entry {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				if r.Method != http.MethodHead {
					_, _ = io.WriteString(w, html)
				}
				return
			}
			if !filepath.IsLocal(name) {
				http.NotFound(w, r)
				return
			}
			for _, part := range strings.Split(filepath.ToSlash(name), "/") {
				if strings.HasPrefix(part, ".") {
					http.NotFound(w, r)
					return
				}
			}
			// Revalidate every resource request; no directory listing or file://.
			candidate := filepath.Join(base, name)
			f, _, err := openAllowed(scope, candidate)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil || !info.Mode().IsRegular() || info.Size() > 64*1024*1024 {
				http.NotFound(w, r)
				return
			}
			http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		}),
	}
	go func() { _ = p.server.Serve(listener) }()
	return p, nil
}
