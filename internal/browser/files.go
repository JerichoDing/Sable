package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mygo-pilot/internal/pi"
)

func openAllowed(scope pi.NativeScope, raw string) (*os.File, error) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return nil, fmt.Errorf("file path required")
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(scope.ProjectRoot, path)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	for _, base := range append([]string{scope.ProjectRoot}, scope.AttachedDirs...) {
		real, err := filepath.EvalSymlinks(base)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(real, canonical)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		root, err := os.OpenRoot(real)
		if err != nil {
			return nil, err
		}
		f, err := root.Open(rel)
		root.Close()
		return f, err
	}
	return nil, fmt.Errorf("file is outside the session's authorized directories")
}
func prepareUpload(ctx context.Context, scope pi.NativeScope, paths []string) ([]string, func(), error) {
	if len(paths) == 0 || len(paths) > 20 {
		return nil, nil, fmt.Errorf("upload requires 1–20 files")
	}
	dir, err := os.MkdirTemp("", "pilot-browser-upload-")
	if err != nil {
		return nil, nil, err
	}
	clean := func() { _ = os.RemoveAll(dir) }
	var out []string
	for i, path := range paths {
		if err = ctx.Err(); err != nil {
			clean()
			return nil, nil, err
		}
		f, e := openAllowed(scope, path)
		if e != nil {
			clean()
			return nil, nil, e
		}
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 64*1024*1024 {
			f.Close()
			clean()
			return nil, nil, fmt.Errorf("upload requires regular files of at most 64 MiB")
		}
		sub := filepath.Join(dir, fmt.Sprint(i))
		e = os.Mkdir(sub, 0700)
		if e != nil {
			f.Close()
			clean()
			return nil, nil, e
		}
		name := filepath.Join(sub, filepath.Base(path))
		copy, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			f.Close()
			clean()
			return nil, nil, e
		}
		n, e := io.Copy(copy, io.LimitReader(f, 64*1024*1024+1))
		f.Close()
		closeErr := copy.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil || n > 64*1024*1024 {
			clean()
			return nil, nil, fmt.Errorf("cannot stage upload within size limit")
		}
		out = append(out, name)
	}
	return out, clean, nil
}

type preview struct {
	url      string
	server   *http.Server
	listener net.Listener
}

func (p *preview) close() { _ = p.server.Close(); _ = p.listener.Close() }

func newPreview(scope pi.NativeScope, path, html string) (*preview, error) {
	if (path == "") == (html == "") {
		return nil, fmt.Errorf("preview requires exactly one of path or html")
	}
	if len(html) > 2*1024*1024 {
		return nil, fmt.Errorf("preview HTML exceeds 2 MiB")
	}
	var base, entry string
	if path != "" {
		f, err := openAllowed(scope, path)
		if err != nil {
			return nil, err
		}
		info, err := f.Stat()
		f.Close()
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("preview requires a regular HTML file")
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(scope.ProjectRoot, path)
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		if ext := strings.ToLower(filepath.Ext(path)); ext != ".html" && ext != ".htm" {
			return nil, fmt.Errorf("preview requires an HTML file")
		}
		base, entry = filepath.Dir(path), filepath.Base(path)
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
	p := &preview{listener: listener, url: "http://" + host + prefix + url.PathEscape(entry)}
	p.server = &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) || (r.Method != "GET" && r.Method != "HEAD") {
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
			if r.Method != "HEAD" {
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
		f, err := openAllowed(scope, candidate)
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
	})}
	go func() { _ = p.server.Serve(listener) }()
	return p, nil
}
