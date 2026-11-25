package chat

import (
	"strings"
	"testing"
)

func TestMarkdownChunkCachePreservesFencesAndReferenceDocs(t *testing.T) {
	t.Run("short message stays undivided", func(t *testing.T) {
		var c markdownChunkCache
		src := "# Short\n\nParagraph text."
		chunks := c.Chunks(src)
		if len(chunks) != 1 || chunks[0] != src {
			t.Fatalf("unexpected chunks for short doc: %d", len(chunks))
		}
	})

	t.Run("streaming 100KB splits only outside code fences", func(t *testing.T) {
		var c markdownChunkCache
		var chunks []string
		for n := 256; n <= len(stressDoc100K); n += 256 {
			chunks = c.Chunks(stressDoc100K[:n])
		}
		chunks = c.Chunks(stressDoc100K)
		if len(chunks) < 15 {
			t.Fatalf("expected 100KB doc to split into >=15 virtualized chunks, got %d", len(chunks))
		}
		for i, part := range chunks {
			if strings.Count(part, "```")%2 != 0 {
				t.Fatalf("chunk %d split inside a fenced code block:\n%s", i, part)
			}
		}
		// Cache hit must return identical slices with zero changes.
		again := c.Chunks(stressDoc100K)
		if len(again) != len(chunks) {
			t.Fatalf("cache hit chunk count mismatch: %d vs %d", len(again), len(chunks))
		}
	})

	t.Run("large single fenced code block never splits inside fence", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("```go\n")
		for i := 0; i < 400; i++ {
			b.WriteString("func line() { /* blank lines inside code fence must never split */ }\n\n")
		}
		b.WriteString("```\n")
		var c markdownChunkCache
		chunks := c.Chunks(b.String())
		if len(chunks) != 1 {
			t.Fatalf("expected single fenced code block to stay undivided, got %d chunks", len(chunks))
		}
	})

	t.Run("reference link definitions fall back to undivided doc", func(t *testing.T) {
		src := stressDoc + "\n\nSee [spec][ref-1].\n\n[ref-1]: https://example.com/spec\n"
		var c markdownChunkCache
		chunks := c.Chunks(src)
		if len(chunks) != 1 {
			t.Fatalf("expected document with reference link definitions to stay undivided, got %d chunks", len(chunks))
		}
	})
}

func BenchmarkMarkdownChunkCacheIncremental100K(b *testing.B) {
	var c markdownChunkCache
	base := 96 * 1024
	if base >= len(stressDoc100K)-2048 {
		base = len(stressDoc100K) - 4096
	}
	c.Chunks(stressDoc100K[:base])
	n := base
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		n += 64
		if n > len(stressDoc100K) {
			n = base + 64
			c.reset()
			c.Chunks(stressDoc100K[:base])
		}
		_ = c.Chunks(stressDoc100K[:n])
	}
}
