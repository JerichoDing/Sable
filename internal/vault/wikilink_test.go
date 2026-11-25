package vault

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseWikiLink(t *testing.T) {
	p, err := ParseWikiLink("Projects/Plan#Architecture|Arch Plan")
	if err != nil {
		t.Fatalf("ParseWikiLink valid: %v", err)
	}
	if p.Target != "Projects/Plan" || p.Heading != "Architecture" || p.Alias != "Arch Plan" {
		t.Fatalf("unexpected parsed link: %+v", p)
	}

	// Same-file heading link is supported.
	sameFile, err := ParseWikiLink("#Section One|Sec 1")
	if err != nil {
		t.Fatalf("ParseWikiLink same-file heading: %v", err)
	}
	if sameFile.Target != "" || sameFile.Heading != "Section One" || sameFile.Alias != "Sec 1" {
		t.Fatalf("unexpected same-file parsed link: %+v", sameFile)
	}

	rejected := []string{
		"",
		"   ",
		"Note#^block-id",
		"Note^block",
		"/absolute/Note",
		"C:Note",
		"Note:stream",
		"Note\x00Bad",
		"#",
	}
	for _, raw := range rejected {
		if got, err := ParseWikiLink(raw); err == nil {
			t.Errorf("ParseWikiLink(%q) = %+v, want error", raw, got)
		} else if !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ParseWikiLink(%q) err = %v, want ErrInvalidPath", raw, err)
		}
	}
}

func TestWikiLinkIndex_ResolutionPrioritiesAndDisambiguation(t *testing.T) {
	vaultDir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(vaultDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("RootNote.MD", "# Root")
	mustWrite("docs/guide.md", "# Guide")
	mustWrite("docs/sibling.md", "# Sibling")
	mustWrite("docs/nested/deep.md", "# Deep")
	mustWrite("areas/unique.md", "# Unique")
	mustWrite("a/dup.md", "# Dup A")
	mustWrite("b/dup.md", "# Dup B")
	mustWrite("team/sub/report.md", "# Team Report")
	mustWrite("archive/2025/team/sub/report.md", "# Old Team Report")

	idx := NewWikiLinkIndex(5 * time.Minute)
	defer idx.Close()

	// Priority 1: explicit ./ and ../ relative to sourcePath's directory (exact probe only).
	res, err := idx.ResolveWikiLink(vaultDir, "docs/guide.md", "./sibling#Intro|Sib")
	if err != nil {
		t.Fatalf("relative ./ resolve: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "docs/sibling.md" || res.Heading != "Intro" || res.Alias != "Sib" {
		t.Fatalf("unexpected relative ./ result: %+v", res)
	}

	res, err = idx.ResolveWikiLink(vaultDir, "docs/nested/deep.md", "../sibling")
	if err != nil {
		t.Fatalf("relative ../ resolve: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "docs/sibling.md" {
		t.Fatalf("unexpected relative ../ result: %+v", res)
	}

	// Relative ./ probe does NOT fall back to vault-wide index if absent in source dir.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "./unique")
	if err != nil {
		t.Fatalf("relative missing resolve: %v", err)
	}
	if res.Status != WikiLinkMissing {
		t.Fatalf("expected missing for ./unique, got %+v", res)
	}

	// Priority 2: exact vault root probe with case-insensitive .MD extension.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "RootNote#Top")
	if err != nil {
		t.Fatalf("root probe: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "RootNote.MD" || res.Heading != "Top" {
		t.Fatalf("unexpected root probe result: %+v", res)
	}

	// Priority 2: exact source dir probe.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "sibling")
	if err != nil {
		t.Fatalf("source dir probe: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "docs/sibling.md" {
		t.Fatalf("unexpected source dir probe result: %+v", res)
	}

	// Priority 3: vault-wide index (may return indexing before async build finishes, then found).
	firstRes, err := idx.ResolveWikiLink(vaultDir, "docs/guide.md", "unique#Details")
	if err != nil {
		t.Fatalf("initial index probe: %v", err)
	}
	if firstRes.Status != WikiLinkIndexing && firstRes.Status != WikiLinkFound {
		t.Fatalf("expected indexing or found, got %+v", firstRes)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := idx.WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	// Exact stem match via index.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "unique#Details")
	if err != nil {
		t.Fatalf("indexed unique resolve: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "areas/unique.md" || res.Heading != "Details" {
		t.Fatalf("unexpected indexed unique result: %+v", res)
	}

	// Ambiguous stem match returns candidates.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "dup")
	if err != nil {
		t.Fatalf("ambiguous resolve: %v", err)
	}
	if res.Status != WikiLinkAmbiguous || len(res.Candidates) != 2 {
		t.Fatalf("expected ambiguous with 2 candidates, got %+v", res)
	}

	// Shortest-path suffix disambiguation picks team/sub/report.md over archive/2025/team/sub/report.md.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "sub/report#Summary")
	if err != nil {
		t.Fatalf("suffix disambiguation: %v", err)
	}
	if res.Status != WikiLinkFound || res.RelativePath != "team/sub/report.md" || res.Heading != "Summary" {
		t.Fatalf("expected shortest suffix match team/sub/report.md, got %+v", res)
	}

	// Missing target returns missing after index is built.
	res, err = idx.ResolveWikiLink(vaultDir, "docs/guide.md", "nonexistent-note")
	if err != nil {
		t.Fatalf("missing resolve: %v", err)
	}
	if res.Status != WikiLinkMissing {
		t.Fatalf("expected missing, got %+v", res)
	}
}

func TestPreprocessWikiLinks_SkipsFrontmatterAndCode(t *testing.T) {
	input := strings.Join([]string{
		"---",
		"title: \"[[FrontmatterLink]]\"",
		"cover: \"![[frontmatter.png]]\"",
		"---",
		"",
		"See [[Design Doc#API|API Spec]] and [[Simple]] plus ![[assets/diagram.png|Arch Diagram]].",
		"Inline `[[InlineCode]]` and ``![[inline.png]]`` stay untouched.",
		"",
		"```markdown",
		"[[FencedCode]]",
		"![[fenced.png]]",
		"```",
		"",
		"~~~",
		"[[TildeFenced]]",
		"~~~",
		"",
		"After fence: [[Final Note#End]].",
	}, "\n")

	out := PreprocessWikiLinks(input)

	// Frontmatter untouched.
	if !strings.Contains(out, `title: "[[FrontmatterLink]]"`) || !strings.Contains(out, `cover: "![[frontmatter.png]]"`) {
		t.Fatalf("frontmatter was modified:\n%s", out)
	}
	// Inline code untouched.
	if !strings.Contains(out, "`[[InlineCode]]`") || !strings.Contains(out, "``![[inline.png]]``") {
		t.Fatalf("inline code was modified:\n%s", out)
	}
	// Fenced code blocks untouched.
	if !strings.Contains(out, "[[FencedCode]]") || !strings.Contains(out, "![[fenced.png]]") || !strings.Contains(out, "[[TildeFenced]]") {
		t.Fatalf("fenced code was modified:\n%s", out)
	}

	// Prose WikiLinks transformed with round-trippable URLs.
	wantAPIURL := BuildWikiLinkURL("Design Doc", "API")
	if !strings.Contains(out, "[API Spec]("+wantAPIURL+")") {
		t.Fatalf("expected transformed API Spec link %q in:\n%s", wantAPIURL, out)
	}
	target, heading, ok := ParseWikiLinkURL(wantAPIURL)
	if !ok || target != "Design Doc" || heading != "API" {
		t.Fatalf("ParseWikiLinkURL(%q) = (%q, %q, %v)", wantAPIURL, target, heading, ok)
	}

	wantSimpleURL := BuildWikiLinkURL("Simple", "")
	if !strings.Contains(out, "[Simple]("+wantSimpleURL+")") {
		t.Fatalf("expected transformed Simple link in:\n%s", out)
	}

	wantFinalURL := BuildWikiLinkURL("Final Note", "End")
	if !strings.Contains(out, "[Final Note#End]("+wantFinalURL+")") && !strings.Contains(out, "[Final Note]("+wantFinalURL+")") {
		t.Fatalf("expected transformed Final Note link in:\n%s", out)
	}

	// Image embed transformed to standard Markdown image syntax.
	if !strings.Contains(out, "![Arch Diagram](assets/diagram.png)") {
		t.Fatalf("expected transformed image embed in:\n%s", out)
	}
}
