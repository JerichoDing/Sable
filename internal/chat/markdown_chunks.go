package chat

import (
	"slices"
	"strings"
)

const (
	// markdownChunkThreshold keeps short and medium messages as a single
	// undivided markdown view (preserving exact single-block selection and layout).
	markdownChunkThreshold = 6 * 1024
	// markdownChunkTarget sizes each immutable prefix chunk so ui.List only
	// builds and lays out the visible ~8-12KB window even for 100KB+ replies.
	markdownChunkTarget = 4 * 1024
)

// markdownChunkCache incrementally splits long streaming Markdown replies at
// safe top-level blank-line boundaries outside fenced code blocks, indented
// blocks, and reference/footnote documents. Settled prefix chunks remain
// immutable while bytes stream into the tail, turning 100KB+ streaming from
// O(N) per frame into O(viewport).
type markdownChunkCache struct {
	lastText   string
	scanPos    int
	lastCut    int
	pendingCut int
	cuts       []int
	chunks     []string
	inFence    bool
	fenceChar  byte
	fenceLen   int
	hasRefDefs bool
}

// Chunks returns the ordered Markdown chunks for text, reusing cached prefix
// boundaries whenever text is unchanged or monotonically appended.
func (c *markdownChunkCache) Chunks(text string) []string {
	if len(text) < markdownChunkThreshold {
		if len(c.chunks) == 1 && c.chunks[0] == text {
			return c.chunks
		}
		c.reset()
		c.lastText = text
		c.chunks = append(c.chunks[:0], text)
		return c.chunks
	}

	if c.lastText == text && len(c.chunks) > 0 {
		return c.chunks
	}

	if c.lastText == "" || len(text) < len(c.lastText) || !strings.HasPrefix(text, c.lastText) {
		c.reset()
	}

	if !c.hasRefDefs {
		c.scanLines(text)
	}

	c.chunks = c.chunks[:0]
	if c.hasRefDefs || len(c.cuts) == 0 {
		c.chunks = append(c.chunks, text)
	} else {
		prev := 0
		for _, cut := range c.cuts {
			c.chunks = append(c.chunks, strings.TrimRight(text[prev:cut], "\r\n"))
			prev = cut
		}
		c.chunks = append(c.chunks, text[prev:])
	}
	c.lastText = text
	return c.chunks
}

func (c *markdownChunkCache) reset() {
	c.lastText = ""
	c.scanPos = 0
	c.lastCut = 0
	c.pendingCut = 0
	c.cuts = c.cuts[:0]
	c.chunks = c.chunks[:0]
	c.inFence = false
	c.fenceChar = 0
	c.fenceLen = 0
	c.hasRefDefs = false
}

func (c *markdownChunkCache) scanLines(text string) {
	pos := c.scanPos
	for pos < len(text) {
		rel := strings.IndexByte(text[pos:], '\n')
		if rel < 0 {
			// Leave the incomplete trailing line for the next append.
			break
		}
		lineEnd := pos + rel
		nextPos := lineEnd + 1
		line := text[pos:lineEnd]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}

		if isBlankLine(line) {
			if !c.inFence && nextPos-c.lastCut >= markdownChunkTarget {
				c.pendingCut = nextPos
			}
			pos = nextPos
			continue
		}

		// Commit a pending blank-line boundary once the next non-blank line
		// confirms we are not continuing an indented code block or nested item.
		if c.pendingCut > 0 && !c.inFence {
			if !isIndentedContinuation(line) {
				c.cuts = append(c.cuts, pos)
				c.lastCut = pos
			}
			c.pendingCut = 0
		}

		c.updateBlockState(line)
		if c.hasRefDefs {
			c.cuts = c.cuts[:0]
			c.pendingCut = 0
			pos = nextPos
			break
		}
		pos = nextPos
	}
	c.scanPos = pos
}

func (c *markdownChunkCache) updateBlockState(line string) {
	spaces, rest := trimUpToThreeSpaces(line)
	if spaces >= 4 {
		return
	}
	if !c.inFence {
		if ch, n, ok := parseFenceOpen(rest); ok {
			c.inFence = true
			c.fenceChar = ch
			c.fenceLen = n
			return
		}
		if isReferenceOrFootnoteDef(rest) {
			c.hasRefDefs = true
			return
		}
		return
	}
	if isFenceClose(rest, c.fenceChar, c.fenceLen) {
		c.inFence = false
		c.fenceChar = 0
		c.fenceLen = 0
	}
}

func isBlankLine(line string) bool {
	for i := 0; i < len(line); i++ {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
	}
	return true
}

func isIndentedContinuation(line string) bool {
	if len(line) == 0 {
		return false
	}
	if line[0] == '\t' {
		return true
	}
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
		if spaces >= 4 {
			return true
		}
	}
	return false
}

func trimUpToThreeSpaces(line string) (int, string) {
	n := 0
	for n < len(line) && n < 4 && line[n] == ' ' {
		n++
	}
	if n < len(line) && line[n] == '\t' {
		return 4, ""
	}
	return n, line[n:]
}

func parseFenceOpen(rest string) (byte, int, bool) {
	if len(rest) < 3 {
		return 0, 0, false
	}
	ch := rest[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(rest) && rest[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.IndexByte(rest[n:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceClose(rest string, ch byte, minLen int) bool {
	if len(rest) < minLen || rest[0] != ch {
		return false
	}
	n := 0
	for n < len(rest) && rest[n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	for i := n; i < len(rest); i++ {
		if rest[i] != ' ' && rest[i] != '\t' {
			return false
		}
	}
	return true
}

func isReferenceOrFootnoteDef(rest string) bool {
	if len(rest) < 4 || rest[0] != '[' {
		return false
	}
	idx := strings.Index(rest, "]:")
	return idx > 1
}

type transcriptChunkKey struct {
	msgID int
	chunk int
}

type transcriptRow struct {
	trace     []*message // Only the first row of an assistant turn carries its execution history.
	msgIdx    int
	msg       *message
	chunkIdx  int
	chunkCnt  int
	chunkText string
}

func (ch *Chat) buildTranscriptRows(msgs []*message) ([]transcriptRow, []int) {
	ch.transcriptRows = ch.transcriptRows[:0]
	if cap(ch.msgFirstRow) < len(msgs) {
		ch.msgFirstRow = make([]int, len(msgs))
	} else {
		ch.msgFirstRow = ch.msgFirstRow[:len(msgs)]
	}
	for start := 0; start < len(msgs); {
		end := start + 1
		var trace []*message
		if !msgs[start].mine {
			for end < len(msgs) && !msgs[end].mine {
				end++
			}
			if slices.ContainsFunc(msgs[start:end], ch.hasVisibleTrace) {
				trace = msgs[start:end]
			}
		}
		anchor := len(ch.transcriptRows)
		for i := start; i < end; i++ {
			m := msgs[i]
			var header []*message
			if i == start {
				header = trace
			}
			// A bodyless step only needs a row if it hosts the disclosure,
			// a recovery action or the current first-token waiting indicator.
			waiting := i == end-1 && !m.done && !ch.hasVisibleTrace(m)
			if !m.mine && m.text == "" && m.failure == nil && header == nil && !waiting {
				ch.msgFirstRow[i] = anchor
				continue
			}
			ch.msgFirstRow[i] = len(ch.transcriptRows)
			ch.appendMessageRows(i, m, header)
		}
		if len(ch.transcriptRows) == anchor {
			// With both detail preferences off a bodyless turn has no visible
			// response. Its links can still lead back to the originating prompt.
			for i := start; i < end; i++ {
				ch.msgFirstRow[i] = anchor - 1
			}
		}
		start = end
	}
	return ch.transcriptRows, ch.msgFirstRow
}

func (ch *Chat) appendMessageRows(i int, m *message, trace []*message) {
	row := transcriptRow{msgIdx: i, msg: m, chunkCnt: 1, chunkText: m.text, trace: trace}
	if m.mine || m.text == "" {
		ch.transcriptRows = append(ch.transcriptRows, row)
		return
	}
	chunks := m.mdChunks.Chunks(m.text)
	row.chunkCnt = len(chunks)
	for k, part := range chunks {
		row.chunkIdx, row.chunkText = k, part
		ch.transcriptRows = append(ch.transcriptRows, row)
		row.trace = nil
	}
}
