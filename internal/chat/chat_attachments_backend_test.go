package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// An ancillary PNG chunk gives a real decodable image with an exact file size.
func exactSizePNG(t *testing.T, size int) []byte {
	t.Helper()
	data := composerPNG(t)
	chunk := make([]byte, size-len(data))
	binary.BigEndian.PutUint32(chunk, uint32(len(chunk)-12))
	copy(chunk[4:], "paDd")
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	out := make([]byte, 0, size)
	out = append(out, data[:len(data)-12]...)
	out = append(out, chunk...)
	return append(out, data[len(data)-12:]...)
}

func TestAttachmentBackendDraftAndReplayLimits(t *testing.T) {
	maxImage := exactSizePNG(t, maxAttachmentBytes)
	f, err := imageAttachment("exact.png", maxImage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = imageAttachment("large.png", append(maxImage, 0)); !errors.Is(err, errAttachmentSize) {
		t.Fatalf("over single limit: %v", err)
	}
	ch := New("")
	ch.acceptAttachments([]attachment{f}, nil)
	ch.attachFiles([]string{"must not open this path"})
	if ch.pendingAttachmentBytes() != maxAttachmentTotal || ch.composer.notice != errAttachmentTotal.Error() {
		t.Fatalf("remaining budget not enforced: %q", ch.composer.notice)
	}
	row, err := json.Marshal([]protocol.Event{{Role: "user", Type: "message-end", Text: strings.Repeat("a", (1<<20)-1024), Images: []protocol.PromptImage{*f.image}}})
	if err != nil || len(row) >= 4<<20 {
		t.Fatalf("max image does not fit history page: %d, %v", len(row), err)
	}

	// Live history may contain the wider sidecar maximum; a corrupt or
	// oversize block must not prevent later valid blocks from being shown.
	old := base64.StdEncoding.EncodeToString(exactSizePNG(t, maxReplayImageBytes))
	invalid := protocol.PromptImage{Data: old + "AAAA"}
	large := protocol.PromptImage{Name: "old.png", MimeType: "image/png", Data: old}
	small := *f.image
	files := replayImages([]protocol.PromptImage{invalid, {Data: "bad%"}, large, large, large, large, small})
	if len(files) != 4 {
		t.Fatalf("replayed %d, want four 5 MiB files", len(files))
	}
	for _, replayed := range files {
		if replayed.preview == nil || *replayed.image != large {
			t.Fatal("replay altered the original image or lost its preview")
		}
	}
}

func TestAttachmentBackendEscapedTextAndPartialBatch(t *testing.T) {
	ch := New("")
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// JSON control escapes grow 6x. The raw text count alone would allow all eight.
	text := append(bytes.Repeat([]byte{'x'}, 512), bytes.Repeat([]byte{1}, maxTextAttachmentBytes-512)...)
	large := write("note.png", text)
	small := write("short.txt", []byte("hello"))
	ch.attachFiles([]string{large, large, large, small})
	if len(ch.pending) != 3 || ch.pending[2].name != "short.txt" || ch.pendingAttachmentBytes() != 2*len(text)+5 || !strings.Contains(ch.composer.notice, errAttachmentWire.Error()) {
		t.Fatalf("wire limit or partial acceptance failed: %d files, %q", len(ch.pending), ch.composer.notice)
	}
	full, images := buildPromptPayload("", ch.pending)
	enc, err := json.Marshal(full)
	if err != nil || len(images) != 0 || (maxAttachmentWireBytes-remainingAttachmentBudget(ch.pending).wire) != len(enc)-2 {
		t.Fatalf("incorrect serialized text charge: %d bytes, %v", len(enc), err)
	}
	if _, err := readAttachment(write("large.png", append(text, 1))); !errors.Is(err, errTextSize) {
		t.Fatalf("disguised text used image limit: %v", err)
	}
}

func TestAttachmentBackendPreviewBudget(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 1000, 500))); err != nil {
		t.Fatal(err)
	}
	f, err := imageAttachment("preview.png", pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	w, h := f.preview.Size()
	if w != int(2*theme.ComposerThumbnailSize) || h != w/2 || f.image.Data != base64.StdEncoding.EncodeToString(pngData.Bytes()) {
		t.Fatalf("oversize/distorted preview or modified payload: %dx%d", w, h)
	}
	// Change just the IHDR (including its checksum), not the raster. DecodeConfig
	// succeeds, but dimensions must be rejected before asking the codec for pixels.
	data := pngData.Bytes()
	binary.BigEndian.PutUint32(data[16:20], 10000)
	binary.BigEndian.PutUint32(data[20:24], 10000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if _, err := imageAttachment("large.png", data); err == nil || !strings.Contains(err.Error(), "像素") {
		t.Fatalf("pixel guard: %v", err)
	}
}

func TestAttachmentBackendOverlappingIntake(t *testing.T) {
	ch := New("")
	callbacks := make(chan func(), 4)
	ch.manager = NewManager(nil, nil, func(fn func()) { callbacks <- fn })
	entered, release := make(chan struct{}), make(chan struct{})
	ch.loadAttachments(1, func(_ int, b attachmentBudget) (attachment, string, error) {
		close(entered)
		<-release
		return attachment{name: "first", size: 1}, "first", nil
	})
	<-entered
	ch.attachFiles([]string{"second"})
	if ch.composer.loading != 1 || !strings.Contains(ch.composer.notice, "读取中") {
		t.Fatal("overlapping intake started instead of reporting busy")
	}
	close(release)
	for ch.composer.loading != 0 {
		(<-callbacks)()
	}
	if len(ch.pending) != 1 || ch.pending[0].name != "first" || ch.composer.notice == "" {
		t.Fatal("overlapping intake changed the admitted batch or erased its rejection notice")
	}
}

func TestAttachmentBackendClipboardQuota(t *testing.T) {
	oldFiles, oldFormat, oldImage := clipboardReadFiles, clipboardReadFormat, clipboardReadImage
	t.Cleanup(func() { clipboardReadFiles, clipboardReadFormat, clipboardReadImage = oldFiles, oldFormat, oldImage })
	data := composerPNG(t)
	clipboardReadFiles = func() ([]string, error) { return nil, nil }
	clipboardReadFormat = func(transfer.Format) ([]byte, error) { return nil, transfer.ErrFormat }
	clipboardReadImage = func() []byte { return data }
	ch := New("")
	ch.pending = []attachment{{size: maxAttachmentTotal - len(data) + 1}}
	if !ch.pasteClipboardAttachment(false) || len(ch.pending) != 1 || ch.composer.notice != errAttachmentTotal.Error() {
		t.Fatal("over-budget paste was inserted or leaked text")
	}
	ch.pending[0].size--
	if !ch.pasteClipboardAttachment(false) || len(ch.pending) != 2 || ch.pendingAttachmentBytes() != maxAttachmentTotal || ch.composer.notice != "" {
		t.Fatal("image at exact remaining quota was rejected")
	}
	data = nil
	if ch.pasteClipboardAttachment(false) {
		t.Fatal("full attachment budget intercepted plain text")
	}
}
