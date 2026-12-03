package browser

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultSearchFallbackTimeout = 3 * time.Second

	DefaultObserveMaxElements = 240
	MinObserveMaxElements     = 20
	MaxObserveMaxElements     = 400

	DefaultFindMaxResults = 20
	MinFindMaxResults     = 1
	MaxFindMaxResults     = 50

	DefaultWaitTimeoutMS = 10_000
	MinWaitTimeoutMS     = 100
	MaxWaitTimeoutMS     = 30_000

	DefaultExtractMaxChars = 20_000
	MaxExtractMaxChars     = 100_000

	MaxScriptLength     = 20_000
	MaxScriptResultJSON = 64_000
	MaxPressTextLength  = 10_000

	MaxUploadFileBytes = 32 * 1024 * 1024
	MaxUploadFiles     = 20
)

// NormalizedTarget describes a resolved navigation target.
// When IsSearchQuery is true, PrimaryURL is Google and FallbackURL is Bing
// with a 3-second fallback timeout.
type NormalizedTarget struct {
	PrimaryURL      string
	FallbackURL     string
	IsSearchQuery   bool
	FallbackTimeout time.Duration
}

// NormalizeAction maps supported action aliases to canonical action names.
func NormalizeAction(action string) string {
	switch strings.TrimSpace(action) {
	case "tabs", "list_tabs":
		return "list_tabs"
	case "new", "new_tab":
		return "new_tab"
	case "select_tab", "switch_tab":
		return "select_tab"
	case "close", "close_tab":
		return "close_tab"
	case "close_session":
		return "close_session"
	case "open", "navigate":
		return "navigate"
	case "back":
		return "back"
	case "forward":
		return "forward"
	case "reload":
		return "reload"
	case "stop":
		return "stop"
	case "present":
		return "present"
	case "preview", "preview_open":
		return "preview_open"
	case "observe":
		return "observe"
	case "find":
		return "find"
	case "wait", "wait_for":
		return "wait_for"
	case "click":
		return "click"
	case "act":
		return "act"
	case "fill":
		return "fill"
	case "type":
		return "type"
	case "press":
		return "press"
	case "hover":
		return "hover"
	case "drag":
		return "drag"
	case "scroll":
		return "scroll"
	case "extract":
		return "extract"
	case "select", "select_option":
		return "select_option"
	case "upload":
		return "upload"
	case "dom_action":
		return "dom_action"
	case "screenshot":
		return "screenshot"
	case "script":
		return "script"
	default:
		return strings.TrimSpace(action)
	}
}

// ValidateNavigationURL verifies a concrete URL allowed inside the managed WebView.
// Only about:blank and http(s) URLs without embedded credentials are permitted.
func ValidateNavigationURL(raw string) error {
	if raw == "about:blank" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("只支持 HTTP(S) 网址和 about:blank；本地文件请使用预览")
	}
	return nil
}

// nativeURL is an internal alias kept for concise checks and unit tests.
func nativeURL(raw string) error {
	return ValidateNavigationURL(raw)
}

// NormalizeNavigationTarget turns user/agent input into a safe URL:
//   - "about:blank" -> "about:blank"
//   - explicit "http://..." / "https://..." -> validated directly
//   - explicit disallowed scheme ("file:", "javascript:", "mailto:", "ftp:", etc.) -> error
//   - bare localhost / IPv4 / IPv6 / RFC1918 private addresses / .local -> "http://..."
//   - bare domain (e.g. "example.com/docs") -> "https://..."
//   - natural language / search query -> Google primary + Bing 3s fallback
func NormalizeNavigationTarget(raw string) (NormalizedTarget, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return NormalizedTarget{}, fmt.Errorf("navigation target required")
	}
	if strings.EqualFold(trimmed, "about:blank") {
		return NormalizedTarget{PrimaryURL: "about:blank"}, nil
	}

	// Explicit scheme check (reject dangerous schemes like file:, javascript:, data:, mailto:, ftp:, chrome:, about:config).
	if hasExplicitScheme(trimmed) {
		if err := ValidateNavigationURL(trimmed); err != nil {
			return NormalizedTarget{}, err
		}
		return NormalizedTarget{PrimaryURL: trimmed}, nil
	}

	// A pasted local path may contain spaces. Never submit it to a search provider.
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../") || strings.HasPrefix(trimmed, `\\`) ||
		(len(trimmed) >= 3 && trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/')) {
		return NormalizedTarget{}, fmt.Errorf("本地文件请使用文件预览")
	}
	// If there is no whitespace, check if it looks like a host/IP/domain/localhost.
	if !strings.ContainsAny(trimmed, " \t\r\n") {
		candidate, err := url.Parse("http://" + trimmed)
		if err == nil && candidate.User != nil {
			return NormalizedTarget{}, fmt.Errorf("请移除网址中的登录信息")
		}
		if err == nil && candidate.Host != "" {
			if target, ok := tryNormalizeBareHost(trimmed, candidate); ok {
				if err := ValidateNavigationURL(target); err != nil {
					return NormalizedTarget{}, err
				}
				return NormalizedTarget{PrimaryURL: target}, nil
			}
		}
	}

	// Plain text query -> Google primary with 3-second Bing fallback.
	escaped := url.QueryEscape(trimmed)
	return NormalizedTarget{
		PrimaryURL:      "https://www.google.com/search?q=" + escaped,
		FallbackURL:     "https://www.bing.com/search?q=" + escaped,
		IsSearchQuery:   true,
		FallbackTimeout: DefaultSearchFallbackTimeout,
	}, nil
}

func hasExplicitScheme(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return false
	}
	// Distinguish host:port (e.g. "localhost:3000", "127.0.0.1:8080/a", "[::1]:8080")
	// from scheme:rest (e.g. "https://...", "file:///...", "javascript:...").
	prefix := s[:colon]
	rest := s[colon+1:]
	if strings.HasPrefix(rest, "//") {
		return true
	}
	// Known non-slash schemes we must explicitly recognize and reject/validate.
	lower := strings.ToLower(prefix)
	switch lower {
	case "about", "javascript", "data", "mailto", "tel", "blob", "file", "chrome", "view-source", "ftp", "ws", "wss", "vbscript":
		return true
	}
	// If rest starts with a port number (digits followed by end or / or ? or #), it is host:port, not a scheme.
	if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
		return false
	}
	// If prefix starts with '[' it is an IPv6 literal like [::1]:8080.
	if strings.HasPrefix(prefix, "[") {
		return false
	}
	// If prefix contains a dot (e.g. "example.com:8080"), it's a host:port.
	if strings.ContainsRune(prefix, '.') {
		return false
	}
	return false
}

func tryNormalizeBareHost(raw string, u *url.URL) (string, bool) {
	host := u.Hostname()
	if host == "" {
		return "", false
	}

	// Localhost, .local, loopback, IPv4/IPv6, or RFC1918 private network -> default http://
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return "http://" + raw, true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return "http://" + raw, true
		}
		return "http://" + raw, true
	}

	// Bare domain: must contain at least one dot, valid labels, and an alphabetic TLD >= 2 chars.
	if strings.ContainsRune(host, '.') && isLikelyDomain(host) {
		// If explicit port 80 or non-443 numeric port on a bare domain? Keep https unless :80.
		if u.Port() == "80" {
			return "http://" + raw, true
		}
		return "https://" + raw, true
	}
	return "", false
}

func isLikelyDomain(host string) bool {
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	if len(tld) < 2 {
		return false
	}
	for _, r := range tld {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	return true
}

// ValidateDownloadURL checks that a native WebView download originates from a safe HTTP(S) URL.
func ValidateDownloadURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("download URL blocked: only HTTP(S) downloads without credentials are allowed")
	}
	return nil
}

// SanitizeDownloadFilename cleans a server- or page-suggested filename into a safe single path segment.
func SanitizeDownloadFilename(suggested string) string {
	name := strings.ReplaceAll(suggested, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"|?*/\`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "." || name == ".." {
		return "download.bin"
	}
	if len(name) > 180 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:180-len(ext)] + ext
	}
	return name
}

// UniqueDownloadPath returns a non-colliding file path inside dir for suggested filename.
func UniqueDownloadPath(dir, suggested string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("download directory unavailable")
	}
	cleanDir := filepath.Clean(dir)
	if err := os.MkdirAll(cleanDir, 0700); err != nil {
		return "", err
	}
	safe := SanitizeDownloadFilename(suggested)
	ext := filepath.Ext(safe)
	stem := strings.TrimSuffix(safe, ext)
	if stem == "" {
		stem = "download"
	}
	for i := 0; i < 10000; i++ {
		candidateName := safe
		if i > 0 {
			candidateName = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		candidate := filepath.Join(cleanDir, candidateName)
		if filepath.Dir(candidate) != cleanDir {
			return "", fmt.Errorf("invalid download path")
		}
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("too many colliding download filenames")
}

func clampObserveMaxElements(n int) int {
	if n <= 0 {
		return DefaultObserveMaxElements
	}
	if n < MinObserveMaxElements {
		return MinObserveMaxElements
	}
	if n > MaxObserveMaxElements {
		return MaxObserveMaxElements
	}
	return n
}

func clampFindMaxResults(n int) int {
	if n <= 0 {
		return DefaultFindMaxResults
	}
	if n < MinFindMaxResults {
		return MinFindMaxResults
	}
	if n > MaxFindMaxResults {
		return MaxFindMaxResults
	}
	return n
}

func clampWaitTimeout(ms int) time.Duration {
	if ms <= 0 {
		return time.Duration(DefaultWaitTimeoutMS) * time.Millisecond
	}
	if ms < MinWaitTimeoutMS {
		return time.Duration(MinWaitTimeoutMS) * time.Millisecond
	}
	if ms > MaxWaitTimeoutMS {
		return time.Duration(MaxWaitTimeoutMS) * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}

func clampExtractMaxChars(n int) int {
	if n <= 0 {
		return DefaultExtractMaxChars
	}
	if n > MaxExtractMaxChars {
		return MaxExtractMaxChars
	}
	return n
}
