package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeNavigationTarget(t *testing.T) {
	cases := []struct {
		in          string
		wantPrimary string
		wantSearch  bool
		wantErr     bool
	}{
		{"about:blank", "about:blank", false, false},
		{"https://example.com/docs?q=1", "https://example.com/docs?q=1", false, false},
		{"http://127.0.0.1:8080/app", "http://127.0.0.1:8080/app", false, false},
		{"example.com", "https://example.com", false, false},
		{"docs.sable.dev/guide", "https://docs.sable.dev/guide", false, false},
		{"localhost:3000", "http://localhost:3000", false, false},
		{"localhost:3000/dashboard", "http://localhost:3000/dashboard", false, false},
		{"127.0.0.1:9000", "http://127.0.0.1:9000", false, false},
		{"10.0.0.5:8080/api", "http://10.0.0.5:8080/api", false, false},
		{"172.16.1.2/status", "http://172.16.1.2/status", false, false},
		{"192.168.1.1", "http://192.168.1.1", false, false},
		{"printer.local/admin", "http://printer.local/admin", false, false},
		{"golang channels tutorial", "https://www.google.com/search?q=golang+channels+tutorial", true, false},
		{"weather", "https://www.google.com/search?q=weather", true, false},
		{"", "", false, true},
		{"file:///etc/passwd", "", false, true},
		{"javascript:alert(1)", "", false, true},
		{"mailto:user@example.com", "", false, true},
		{"ftp://example.com/file", "", false, true},
		{"chrome://settings", "", false, true},
		{"about:config", "", false, true},
		{"https://user:secret@example.com/", "", false, true},
		{"user:secret@example.com/private", "", false, true},
		{"/Users/test/Private Notes", "", false, true},
		{`C:\Private Documents\notes.txt`, "", false, true},
		{"example.com/team/@someone", "https://example.com/team/@someone", false, false},
	}

	for _, tc := range cases {
		got, err := NormalizeNavigationTarget(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeNavigationTarget(%q) succeeded (%+v), want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeNavigationTarget(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got.PrimaryURL != tc.wantPrimary || got.IsSearchQuery != tc.wantSearch {
			t.Errorf("NormalizeNavigationTarget(%q) = %+v, want PrimaryURL=%q IsSearchQuery=%v", tc.in, got, tc.wantPrimary, tc.wantSearch)
		}
		if tc.wantSearch {
			if !strings.HasPrefix(got.FallbackURL, "https://www.bing.com/search?q=") {
				t.Errorf("NormalizeNavigationTarget(%q) FallbackURL = %q, want Bing fallback", tc.in, got.FallbackURL)
			}
			if got.FallbackTimeout != DefaultSearchFallbackTimeout {
				t.Errorf("FallbackTimeout = %v, want %v", got.FallbackTimeout, DefaultSearchFallbackTimeout)
			}
		}
	}
}

func TestDownloadURLValidationAndFilenameSanitization(t *testing.T) {
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "data:text/plain,hi", "https://user:pass@example.com/a.zip", "about:blank", ""} {
		if ValidateDownloadURL(bad) == nil {
			t.Errorf("ValidateDownloadURL(%q) accepted unsafe URL", bad)
		}
	}
	for _, good := range []string{"https://example.com/report.pdf", "http://127.0.0.1:8080/data.csv"} {
		if err := ValidateDownloadURL(good); err != nil {
			t.Errorf("ValidateDownloadURL(%q) rejected safe URL: %v", good, err)
		}
	}

	if got := SanitizeDownloadFilename("../../etc/passwd"); got != "passwd" {
		t.Errorf("SanitizeDownloadFilename traversal = %q", got)
	}
	if got := SanitizeDownloadFilename(".env"); got != "env" {
		t.Errorf("SanitizeDownloadFilename dotfile = %q", got)
	}
	if got := SanitizeDownloadFilename("bad<name>:test?.pdf"); strings.ContainsAny(got, `<>:"|?*`) {
		t.Errorf("SanitizeDownloadFilename kept unsafe chars: %q", got)
	}
	if got := SanitizeDownloadFilename("..."); got != "download.bin" {
		t.Errorf("SanitizeDownloadFilename dots = %q", got)
	}

	dir := t.TempDir()
	p1, err := UniqueDownloadPath(dir, "report.pdf")
	if err != nil || filepath.Base(p1) != "report.pdf" {
		t.Fatalf("first path: %q %v", p1, err)
	}
	if err := os.WriteFile(p1, []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	p2, err := UniqueDownloadPath(dir, "report.pdf")
	if err != nil || filepath.Base(p2) != "report (1).pdf" {
		t.Fatalf("second path: %q %v", p2, err)
	}
	if err := os.WriteFile(p2, []byte("2"), 0600); err != nil {
		t.Fatal(err)
	}
	p3, err := UniqueDownloadPath(dir, "report.pdf")
	if err != nil || filepath.Base(p3) != "report (2).pdf" {
		t.Fatalf("third path: %q %v", p3, err)
	}
}
