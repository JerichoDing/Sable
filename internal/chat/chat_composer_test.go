package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sable/internal/orchestration/queue"
	"sable/internal/team"
	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
)

func composerPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{30, 120, 210, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type imagePromptClient struct {
	*fakeClient
	requests chan protocol.PromptRequest
}

func (f *imagePromptClient) Prompt(_ context.Context, req protocol.PromptRequest) error {
	f.requests <- req
	return nil
}

func TestComposerAttachmentSendResendAndReplay(t *testing.T) {
	ch := New("")
	f := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 2)}
	ch.client = f
	ch.sessionID = "s"
	dir := t.TempDir()
	data := composerPNG(t)
	for name, b := range map[string][]byte{"photo.png": data, "note.txt": []byte("你好"), "bad.bin": {0, 1, 2}} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ch.attachFiles([]string{filepath.Join(dir, "photo.png"), filepath.Join(dir, "note.txt"), filepath.Join(dir, "bad.bin")})
	if len(ch.pending) != 2 || ch.pending[0].preview == nil || !strings.Contains(ch.composer.notice, "bad.bin") {
		t.Fatalf("attachments=%+v notice=%s", ch.pending, ch.composer.notice)
	}
	ch.input = "看看"
	ch.send()
	var req protocol.PromptRequest
	select {
	case req = <-f.requests:
	case <-time.After(time.Second):
		t.Fatal("no prompt")
	}
	if len(req.Images) != 1 || req.Images[0].MimeType != "image/png" || req.Images[0].Data != base64.StdEncoding.EncodeToString(data) || !strings.Contains(req.Text, "你好") || strings.Contains(req.Text, req.Images[0].Data) {
		t.Fatalf("image/text split failed: %+v", req)
	}
	ch.applyEnd("s", "")
	ch.resend()
	select {
	case again := <-f.requests:
		if len(again.Images) != 1 || again.Images[0] != req.Images[0] {
			t.Fatal("resend lost image")
		}
	case <-time.After(time.Second):
		t.Fatal("no resend")
	}
	recovered := New("")
	recovered.onMessageEnd(protocol.Event{Role: "user", Text: "看看", Images: req.Images})
	if len(recovered.messages) != 1 || len(recovered.messages[0].files) != 1 || recovered.messages[0].files[0].preview == nil {
		t.Fatal("replay lost image")
	}
}

func TestComposerAttachmentLimits(t *testing.T) {
	ch := New("")
	for i := 0; i < maxAttachments+1; i++ {
		ch.acceptAttachments([]attachment{{name: "x", size: 1}}, nil)
	}
	if len(ch.pending) != maxAttachments || ch.composer.notice == "" {
		t.Fatal("count limit missing")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "large.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxTextAttachmentBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAttachment(path); err == nil {
		t.Fatal("oversize text accepted")
	}
	pdf := filepath.Join(dir, "binary.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\nnot plain text"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAttachment(pdf); err == nil {
		t.Fatal("PDF incorrectly inlined as text")
	}
	if _, err := readAttachment(dir); err == nil {
		t.Fatal("directory accepted")
	}
	ch.composer.loading = 1
	ch.input = "draft"
	ch.send()
	if ch.input != "draft" {
		t.Fatal("sending while load pending lost draft")
	}
}

func TestComposerPlusAndMentionKeyboard(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		tt := ui.NewTester(ch.ViewCompact, 420, 580)
		tt.SetDark(dark)
		tt.Frame()
		plus := auditInside(t, tt, "添加", 420, 580)
		editor := auditInside(t, tt, "消息输入", 420, 580)
		if plus.X >= editor.X {
			t.Fatal("plus is not left of editor")
		}
		if err := tt.Click("添加"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		menu := auditInside(t, tt, "添加菜单", 420, 580)
		if menu.Y+menu.H > plus.Y {
			t.Fatalf("add menu must open above plus: %+v %+v", menu, plus)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if ch.composer.plusOpen {
			t.Fatal("Escape did not close menu")
		}
		if err := tt.Click("添加"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("@bot / 引用文件"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if ch.input != "@" {
			t.Fatalf("mention trigger: %q", ch.input)
		}
		if _, ok := tt.Find("@bot · Sable（当前助手）"); !ok {
			t.Fatalf("no bot candidate: %v", tt.Texts())
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if ch.input != "@bot " || len(ch.messages) != 0 {
			t.Fatalf("selection sent or lost draft: %q messages=%d", ch.input, len(ch.messages))
		}
		tt.Type("你好")
		tt.Frame()
		if ch.input != "@bot 你好" {
			t.Fatalf("focus not restored: %q", ch.input)
		}
	}
}

func TestComposerMentionInMiddlePreservesSuffix(t *testing.T) {
	ch := New("")
	ch.input = "请 @bo 看这个😀"
	ch.completeMention("bot", 5)
	if ch.input != "请 @bot 看这个😀" {
		t.Fatalf("middle completion=%q", ch.input)
	}
	if _, _, ok := mentionRange("a@bot", 5); ok {
		t.Fatal("email activated mention")
	}
}

func TestComposerMentionDuringIME(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Compose("cheng", 5)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("引用候选"); !ok || ch.input != "@" || len(ch.messages) != 0 {
		t.Fatalf("IME Escape dismissed candidates or changed the draft: %q", ch.input)
	}
	tt.Compose("cheng", 5)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.input == "@bot " || len(ch.messages) != 0 {
		t.Fatalf("IME confirmation also accepted a mention or sent the draft: %q", ch.input)
	}
	// An ordinary Enter after composition must still send the committed text.
	tt.Compose("", 0)
	tt.Command("selectAll")
	tt.Type("已提交")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(ch.messages) != 2 || ch.messages[0].text != "已提交" || ch.input != "" {
		t.Fatalf("normal Enter after IME did not send the committed text: input=%q", ch.input)
	}
}

func TestComposerAttachmentLayout(t *testing.T) {
	for _, width := range []int{280, 420, 900} {
		for _, dark := range []bool{false, true} {
			ch := New("")
			f, err := imageAttachment("示例图片.png", composerPNG(t))
			if err != nil {
				t.Fatal(err)
			}
			ch.pending = []attachment{f}
			ch.input = "分析这张图片"
			tt := ui.NewTester(ch.ViewCompact, width, 580)
			tt.SetDark(dark)
			tt.Frame()
			input := auditInside(t, tt, "消息输入", float32(width), 580)
			plus := auditInside(t, tt, "添加", float32(width), 580)
			send := auditInside(t, tt, "发送", float32(width), 580)
			if plus.Y <= input.Y || send.Y != plus.Y {
				t.Fatalf("attachment layout input=%+v plus=%+v send=%+v", input, plus, send)
			}
			if err := tt.Click("移除附件"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ch.pending) != 0 || ch.input != "分析这张图片" {
				t.Fatal("removal damaged draft")
			}
			if dir := os.Getenv("COMPOSER_SNAPSHOT_DIR"); dir != "" && width == 420 {
				ch.pending = []attachment{f}
				tt.Frame()
				file, err := os.Create(filepath.Join(dir, map[bool]string{false: "composer-light.png", true: "composer-dark.png"}[dark]))
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(file, tt.Image()); err != nil {
					t.Fatal(err)
				}
				file.Close()
			}
		}
	}
}

func TestComposerMentionFileAndDismiss(t *testing.T) {
	ch := New("")
	ch.files = &fileIndex{paths: []string{"README.md"}}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if ch.input != "@README.md " || len(ch.messages) != 0 {
		t.Fatalf("file selection=%q", ch.input)
	}
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, found := tt.Find("引用候选"); found {
		t.Fatal("Escape did not dismiss mention candidates")
	}
	if ch.input != "@README.md @" {
		t.Fatal("Escape modified draft")
	}
}

func TestComposerQueueRefusesQueuedConversationAndSurfacesSteerError(t *testing.T) {
	ch := New("")
	ch.sessionID = "sess-group-1"
	ch.Queue = queue.NewCoordinator(queue.Options{SettleGrace: 2 * time.Second})
	defer ch.Queue.Close()
	ch.team = &teamConversation{binding: team.Context{Kind: "group", SessionID: "sess-group-1"}}
	ch.messages = append(ch.messages, &message{id: 1, done: false})
	if ch.enqueueDraft("should not queue in group view") {
		t.Fatal("enqueueDraft must reject queued group conversation")
	}
	if ch.Queue.Len("sess-group-1") != 0 {
		t.Fatalf("expected empty queue, got %d", ch.Queue.Len("sess-group-1"))
	}

	// Ordinary chat with queued item exposes steer button and surfaces errors.
	ch2 := New("")
	ch2.sessionID = "sess-ordinary-1"
	ch2.Queue = queue.NewCoordinator(queue.Options{SettleGrace: 2 * time.Second}) // nil Dispatcher -> PromoteNow returns error
	defer ch2.Queue.Close()
	if _, _, err := ch2.Queue.Enqueue("sess-ordinary-1", queue.QueuedMessage{ID: "q1", Text: "引导消息"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(ch2.ViewCompact, 520, 420)
	tt.Frame()
	if err := tt.Click("引导插入 引导消息"); err != nil {
		t.Fatalf("click steer promote failed: %v", err)
	}
	tt.Frame()
	if ch2.ConnErr() == "" {
		t.Fatal("expected PromoteSteer error to surface on chat status")
	}
}
