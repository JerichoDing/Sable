package connectors

import (
	"os"
	"path/filepath"
	"reflect"
	"sable/internal/protocol"
	"strings"
	"testing"
)

func TestImportParsesClientFormatsWithoutExecuting(t *testing.T) {
	root := t.TempDir()
	claude := []byte(`{"mcpServers":{"files":{"command":"node","args":["a path.js",""],"env":{"FIXTURE_TOKEN":"local-secret"},"cwd":"tools"}}}`)
	items, err := Parse(Source{ID: "claude", Name: "Claude Desktop", Root: root}, claude)
	if err != nil || len(items) != 1 || items[0].Problem != "" {
		t.Fatalf("parse: %v %+v", err, items)
	}
	cfg := items[0].Config
	if cfg.Cwd != filepath.Join(root, "tools") || !reflect.DeepEqual(cfg.Args, []string{"a path.js", ""}) || cfg.Env["FIXTURE_TOKEN"] != "local-secret" {
		t.Fatal("import lost command configuration")
	}
	if strings.Contains(items[0].Summary, "secret") {
		t.Fatal("summary exposed env")
	}
	vscode := []byte(`{
 // User configuration
 "mcp":{"servers":{"remote":{"type":"http","url":"https://example.test/mcp?token=hidden","headers":{"Authorization":"Bearer fixture"},},},},
 }`)
	items, err = Parse(Source{ID: "vscode", Name: "VS Code", Root: root}, vscode)
	if err != nil || len(items) != 1 || items[0].Problem != "" {
		t.Fatalf("JSONC parse: %v %+v", err, items)
	}
	if items[0].Summary != "https://example.test" || items[0].Config.Headers["Authorization"] != "Bearer fixture" {
		t.Fatal("remote header lost or URL secret exposed")
	}
	if items[0].Config.OAuth != nil {
		t.Fatal("header-auth service unexpectedly changed to OAuth")
	}
	items, err = Parse(Source{ID: "cursor", Root: root}, []byte(`{"mcpServers":{"public":{"url":"https://example.test/mcp"}}}`))
	if err != nil || items[0].Config.Type != "http" || items[0].Config.OAuth == nil {
		t.Fatal("remote autodetection missing")
	}
}

func TestImportRejectsLossyDefinitionsAndMalformedJSONC(t *testing.T) {
	for _, data := range []string{
		`{"servers":{"one":{"command":"node","env":{"KEY":"${input:secret}"}}}}`,
		`{"servers":{"one":{"command":"node","envFile":"secrets.env"}}}`,
		`{"servers":{"one":{"url":"https://example.test","headers":{"X-Test":"bad\r\nvalue"}}}}`,
		`{"servers":{"one":{"url":"file:///tmp/test"}}}`,
		`{"servers":{"one":{"command":"node","args":[3]}}}`,
		`{"servers":{"one":{"command":"node","url":"https://example.test"}}}`,
		`{"servers":{"one":{"type":"sse","url":"https://example.test/sse"}}}`,
	} {
		items, err := Parse(Source{ID: "fixture"}, []byte(data))
		if err != nil || len(items) != 1 || items[0].Problem == "" {
			t.Fatalf("lossy definition accepted: %s", data)
		}
	}
	sseItems, err := Parse(Source{ID: "fixture"}, []byte(`{"servers":{"legacy":{"type":"sse","url":"https://example.test/sse"}}}`))
	if err != nil || len(sseItems) != 1 || !strings.Contains(sseItems[0].Problem, "不再支持") || !strings.Contains(sseItems[0].Problem, "SSE") {
		t.Fatalf("legacy SSE import should report unsupported notice: %+v %v", sseItems, err)
	}
	for _, data := range []string{`{/* unfinished`, `{"servers":null}`, `{"servers":{"x":`, `[]`, `{"servers":{"one":{},"one":{}}}`, `{"servers":{}} {}`} {
		if _, err := Parse(Source{}, []byte(data)); err == nil {
			t.Fatalf("accepted corrupt JSONC: %s", data)
		}
	}
	items, err := Parse(Source{ID: "fixture"}, []byte(`{"servers":{"quoted":{"command":"node","args":["https://example.test/a/*b*/","escaped\"quote",],},},}`))
	if err != nil || items[0].Config.Args[0] != "https://example.test/a/*b*/" || items[0].Config.Args[1] != `escaped"quote` {
		t.Fatal("comment processing corrupted a string")
	}
}

func TestImportScanPreservesFilesAndMergeDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "mcp.json")
	original := []byte(`{"mcpServers":{"same":{"command":"node","args":["fixture"]}}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root, "broken.json")
	os.WriteFile(bad, []byte("{broken"), 0600)
	result := Scan([]Source{{ID: "a", Name: "App A", Path: path, Root: root}, {ID: "missing", Path: filepath.Join(root, "missing")}, {ID: "bad", Name: "App B", Path: bad}})
	if len(result.Items) != 1 || len(result.Warnings) != 1 {
		t.Fatalf("scan did not separate missing and corrupt: %+v", result)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(original) {
		t.Fatal("scan modified source")
	}
	existing := []protocol.McpServerConfig{{Name: "same", Command: "keep"}, {Name: "same-2", Command: "also-keep"}}
	next, err := Merge(existing, result.Items, map[string]bool{"a:same": true})
	if err != nil || len(next) != 3 || next[2].Name != "same-3" || next[0].Command != "keep" {
		t.Fatalf("collision overwrote saved entry: %+v %v", next, err)
	}
	again, err := Merge(next, result.Items, map[string]bool{"a:same": true})
	if err != nil || len(again) != 3 {
		t.Fatal("same import duplicated configuration")
	}
	none, err := Merge(existing, result.Items, nil)
	if err != nil || len(none) != 2 {
		t.Fatal("unselected import mutated config")
	}
	if len(existing) != 2 || existing[0].Name != "same" {
		t.Fatal("merge mutated input")
	}
}

func TestImportEmptyVSCodeFileIsNotReportedAsCorrupt(t *testing.T) {
	for _, data := range []string{"", " \n\t", "// no servers configured\n", "\xef\xbb\xbf{}"} {
		items, err := Parse(Source{ID: "vscode"}, []byte(data))
		if err != nil || len(items) != 0 {
			t.Fatalf("empty config reported as corrupt: %v", err)
		}
	}
}
