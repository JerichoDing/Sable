package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/business"
	"sable/internal/orchestration/queue"
	"sable/internal/team"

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

func TestComposerRequiresTextWithAttachment(t *testing.T) {
	ch := New("")
	f := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 1)}
	ch.client, ch.sessionID = f, "s"
	file, err := imageAttachment("photo.png", composerPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	ch.acceptAttachments([]attachment{file}, nil)
	tt := ui.NewTester(ch.ViewCompact, 360, 580)
	tt.Frame()
	if info, ok := tt.Access("发送"); !ok || !info.Disabled {
		t.Fatal("an attachment without text must not enable sending")
	}
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("  ")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(ch.pending) != 1 || len(f.requests) != 0 {
		t.Fatal("empty Enter sent or discarded the attachment")
	}
	tt.Type("看看")
	tt.Key(0, ui.KeyEnter)
	select {
	case req := <-f.requests:
		if len(req.Images) != 1 || strings.TrimSpace(req.Text) != "看看" {
			t.Fatalf("send lost text or image: %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("text and attachment were not sent")
	}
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
	ch.onMessageEnd(protocol.Event{Role: "user", Text: req.Text})
	if len(ch.messages) != 2 || len(ch.lastUser().files) != 2 {
		t.Fatal("text-file echo duplicated the user row or lost its attachments")
	}
	tt := ui.NewTester(ch.ViewCompact, 360, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("预览附件 note.txt"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制附件全文"); err != nil || tt.Clipboard() != "你好" {
		t.Fatal("could not copy sent file", err)
	}
	tt.Key(0, ui.KeyEscape)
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
	fakeImage := filepath.Join(dir, "renamed.png")
	if err := os.WriteFile(fakeImage, []byte("ordinary text"), 0600); err != nil {
		t.Fatal(err)
	}
	picker := New("")
	picker.attachPaths([]string{fakeImage}, true)
	if len(picker.pending) != 0 || picker.composer.notice == "" {
		t.Fatal("image picker accepted plain text disguised as a PNG")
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
		if plus.Y < editor.Y+editor.H || plus.X != editor.X {
			t.Fatal("add action is not below the writing area at its leading edge")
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
	ch.completeTypedMention('@', ch.mentionOptions("bot")[0], 5)
	if ch.input != "请 @bot 看这个😀" {
		t.Fatalf("middle completion=%q", ch.input)
	}
	if _, _, source := ch.mentionQuery("a@bot", 5); source != nil {
		t.Fatal("email activated mention")
	}
}

func TestComposerSkillCompletionBesideAtomicBot(t *testing.T) {
	ch := New("")
	ch.input = "@bo /设  尾"
	ch.SkillMentionsFor = func(q string) []business.MentionOption {
		if q == "设" {
			return []business.MentionOption{{Label: "设计技能", Token: "设计"}}
		}
		return nil
	}
	ch.completeTypedMention('@', ch.mentionOptions("bot")[0], 3)
	doc := ch.draftDocument()
	doc.SetSelection(4, 4) // Bot reference, space, slash, query.
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if _, ok := tt.Find("设计技能"); !ok {
		t.Fatal("skill provider's candidate missing")
	}
	tt.Key(0, ui.KeyTab)
	if ch.input != "@bot /skill:设计  尾" || doc.Text().AttributesAt(0).Attachment == nil {
		t.Fatalf("skill completion changed the neighboring Bot or suffix: %q", ch.input)
	}
	if a, b := doc.Selection(); a != 12 || b != 12 {
		t.Fatalf("completed selection = (%d, %d)", a, b)
	}
	tt.Command("undo")
	if ch.input != "@bot /设  尾" || doc.Text().AttributesAt(0).Attachment == nil {
		t.Fatalf("undo lost the original draft: %q", ch.input)
	}
	ch.SkillMentionsFor = nil
	tt.Frame()
	if _, ok := tt.Find("引用候选"); !ok || !ch.composerKey(ui.KeyEnter, 0) || len(ch.messages) != 0 {
		t.Fatal("an unknown slash command was submitted")
	}
}

func TestComposerAtomicBotEdits(t *testing.T) {
	ch := New("")
	ch.input = "请 @bo 看这个😀"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	doc := ch.draftDocument()
	doc.SetSelection(5, 5)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	const completed = "请 @bot 看这个😀"
	if ch.input != completed || doc.Text().AttributesAt(2).Attachment == nil {
		t.Fatalf("Tab did not insert an inline Bot: %q", ch.input)
	}
	tt.Key(0, ui.KeyBackspace)
	if ch.input != "请 看这个😀" {
		t.Fatalf("backspace: %q", ch.input)
	}
	tt.Command("undo")
	if ch.input != completed || doc.Text().AttributesAt(2).Attachment == nil {
		t.Fatal("undo lost Bot identity")
	}
	doc.SetSelection(2, 3)
	tt.Frame()
	tt.Command("cut")
	if tt.Clipboard() != "@bot" || ch.input != "请  看这个😀" {
		t.Fatalf("cut: %q, clipboard %q", ch.input, tt.Clipboard())
	}
	tt.Command("undo")
	tt.Command("redo")
	if ch.input != "请  看这个😀" {
		t.Fatal("redo did not remove the whole Bot")
	}
	tt.Command("undo")
	doc.SetSelection(2, 2)
	tt.Frame()
	tt.Key(0, ui.KeyDelete)
	if ch.input != "请  看这个😀" {
		t.Fatalf("forward delete: %q", ch.input)
	}
	tt.Command("undo")
	tt.Command("selectAll")
	tt.Command("copy")
	if tt.Clipboard() != completed {
		t.Fatalf("copied %q", tt.Clipboard())
	}
	tt.Command("paste")
	if ch.input != completed || doc.Text().AttributesAt(2).Attachment == nil {
		t.Fatalf("pasted Bot lost its identity: %q", ch.input)
	}
	tt.Key(0, ui.KeyEnter)
	if len(ch.messages) != 2 || ch.messages[0].text != completed {
		t.Fatal("sent prompt lost inline reference")
	}
}

func TestModelChangeKeepsReferenceAndSelectionWithDraft(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	ch := h.manager.Open(t.TempDir(), "", nil)
	h.ready(t, ch)
	ch.input = "请 @bo 查一下"
	ch.completeTypedMention('@', ch.mentionOptions("bot")[0], 5)
	ch.pending = []attachment{{name: "note.txt"}}
	ch.switchModel("other")
	h.until(t, func() bool { return !ch.modelChanging })
	if ch.input != "请 @bot 查一下" || len(ch.pending) != 1 || ch.model != "other" {
		t.Fatal("model change lost draft")
	}
	doc := ch.draftDocument()
	if _, caret := doc.Selection(); caret != 4 || doc.Text().AttributesAt(2).Attachment == nil {
		t.Fatal("model change lost reference or caret")
	}
}

func TestComposerSameNamedFileBecomesContext(t *testing.T) {
	ch := New("")
	ch.projectRoot = t.TempDir()
	if err := os.WriteFile(filepath.Join(ch.projectRoot, "bot"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	ch.input = "@bo"
	options := (business.MentionEngine{Files: []string{"bot"}}).Options("bot")
	ch.completeTypedMention('@', options[len(options)-1], 3)
	if ch.input != "" || len(ch.pending) != 1 || ch.pending[0].content != "file" {
		t.Fatal("file became a Bot")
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
	tt.Key(ui.Cmd, ui.KeyEnter)
	if len(ch.messages) > 0 {
		t.Fatal("modified Enter submitted an incomplete composition")
	}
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

func TestAttachmentReadKeepsDraftInOriginatingChat(t *testing.T) {
	for _, picking := range []bool{true, false} {
		ch := New("original")
		ch.input, ch.composer.picking = "draft", picking
		if !picking {
			ch.composer.loading = 1
		}
		ch.switchModel("replacement")
		ch.togglePlan()
		if ch.model != "original" || ch.planMode || ch.input != "draft" {
			t.Fatal("attachment job lost its originating draft")
		}
	}
}

func TestAttachmentSelectionFinishesInOriginatingConversation(t *testing.T) {
	h := managerFixture(t)
	root := t.TempDir()
	path := filepath.Join(root, "context.txt")
	if err := os.WriteFile(path, []byte("选中的上下文"), 0600); err != nil {
		t.Fatal(err)
	}
	origin, other := h.manager.Open(root, "origin", nil), h.manager.Open(root, "other", nil)
	origin.input, other.input = "原草稿", "另一份草稿"
	h.manager.Show(origin)
	origin.composer.picking = true
	h.manager.Show(other)
	origin.finishAttachmentSelection([]string{path}, nil, false)
	h.until(t, func() bool { return origin.composer.loading == 0 })
	if origin.composer.picking || origin.composer.refocus || len(origin.pending) != 1 || origin.pending[0].content != "选中的上下文" {
		t.Fatal("late file selection lost the attachment or requested focus for a hidden conversation")
	}
	if len(other.pending) != 0 || other.input != "另一份草稿" || origin.input != "原草稿" {
		t.Fatal("late file selection changed another conversation's draft")
	}
	h.manager.Show(origin)
	origin.finishAttachmentSelection(nil, nil, false)
	if !origin.composer.refocus {
		t.Fatal("file selection in the visible conversation did not return focus to the composer")
	}
}

func TestAttachmentTrayPreservesCaretAndReleasesCapacity(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("甲乙")
	tt.Key(0, ui.KeyLeft)
	for i := 0; i < maxAttachments; i++ {
		ch.acceptAttachments([]attachment{{name: fmt.Sprintf("note-%d.txt", i), content: "x", size: 1}}, nil)
	}
	tt.Frame()
	tt.Type("中")
	if ch.input != "甲中乙" {
		t.Fatalf("adding the tray moved the caret: %q", ch.input)
	}
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加图片"); err != nil {
		t.Fatal(err)
	}
	if !ch.composer.plusOpen || ch.composer.picking {
		t.Fatal("reached limit but opened image picker")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.composer.plusOpen || !strings.Contains(ch.input, "@") {
		t.Fatal("keyboard reference action unavailable at full capacity")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("移除附件 note-0.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(ch.pending) != maxAttachments-1 || ch.pending[0].name != "note-1.txt" || ch.pendingAttachmentBytes() != maxAttachments-1 {
		t.Fatal("removal changed the wrong file or retained its quota")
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
			if err := tt.Click("移除附件 示例图片.png"); err != nil {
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

func TestAttachmentPreviewDraftKeyboardAndCopy(t *testing.T) {
	text := "交接记录\n" + strings.Repeat("请核对附件清单。\n", 640)
	file := attachment{name: "交接记录.txt", content: text, size: len(text)}
	ch := New("")
	ch.pending = []attachment{file}
	tt := ui.NewTester(ch.ViewCompact, 280, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetDark(true)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("甲乙")
	tt.Key(0, ui.KeyLeft)
	for range 2 {
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
	}
	label := "预览附件 " + file.name
	if !tt.Focused(label) {
		t.Fatal("keyboard did not reach draft preview")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	auditInside(t, tt, "关闭弹窗", 280, 580)
	if ch.attachmentPreview == nil || !strings.HasSuffix(ch.attachmentPreview.text, "…（截断）") {
		t.Fatal("missing bounded text preview")
	}
	if err := tt.Click("复制附件全文"); err != nil || tt.Clipboard() != text {
		t.Fatal("copy lost text beyond the preview", err)
	}
	saveChatMainPreview(t, tt, "draft-text-dark.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.attachmentPreview != nil || !tt.Focused(label) {
		t.Fatal("Escape did not return focus to draft attachment")
	}
	if err := tt.Click("移除附件 " + file.name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("中")
	if ch.input != "甲中乙" || len(ch.pending) != 0 || len(ch.messages) != 0 {
		t.Fatalf("preview changed draft or caret: %q", ch.input)
	}
}

func TestAttachmentPreviewSentAndReplayed(t *testing.T) {
	ch := New("")
	img, err := readAttachment("../../website/assets/icon-256.png")
	if err != nil {
		t.Fatal(err)
	}
	ch.onMessageEnd(protocol.Event{Role: "user", Images: []protocol.PromptImage{*img.image}})
	ch.history.only = true
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("预览附件 " + img.name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p := ch.attachmentPreview
	if p == nil || p.bitmap == nil {
		t.Fatal("missing replay image preview")
	}
	w, _ := p.bitmap.Size()
	thumb, _ := img.preview.Size()
	if w <= thumb {
		t.Fatalf("showing the %d pixel thumbnail instead of the original image", w)
	}
	saveChatMainPreview(t, tt, "sent-image-light.png")
	if err := tt.Click("关闭弹窗"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.attachmentPreview != nil || len(ch.messages) != 1 || len(ch.messages[0].files) != 1 {
		t.Fatal("dismissing preview changed read-only history")
	}
}

func TestComposerMentionFileAndDismiss(t *testing.T) {
	ch := New("")
	ch.projectRoot = t.TempDir()
	if err := os.WriteFile(filepath.Join(ch.projectRoot, "README.md"), []byte("reference"), 0600); err != nil {
		t.Fatal(err)
	}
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
	if ch.input != "" || len(ch.pending) != 1 || ch.pending[0].workspacePath != "README.md" || len(ch.messages) != 0 {
		t.Fatalf("file selection=%q", ch.input)
	}
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, found := tt.Find("引用候选"); found {
		t.Fatal("Escape did not dismiss mention candidates")
	}
	if ch.input != "@" {
		t.Fatal("Escape modified draft")
	}
}

// Direct Bot follow-ups go through Manager.DispatchQueued and the team Host.
// The UI exposes neither of the SDK-level promotion actions for this session.
type composerBotDispatcher struct {
	queue.Dispatcher
	manager *Manager
}

func (d composerBotDispatcher) Dispatch(ctx context.Context, sid string, item queue.QueuedMessage) (string, error) {
	return d.manager.DispatchQueued(ctx, sid, item)
}

func TestComposerBotQueueStopAndResume(t *testing.T) {
	h, _, store, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	ch.Queue = queue.NewCoordinator(queue.Options{Dispatcher: composerBotDispatcher{manager: h.manager}, SettleGrace: time.Millisecond})
	defer ch.Queue.Close()
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("消息输入")
	tt.Type("first")
	tt.Key(0, ui.KeyEnter)
	first := h.prompt(t)
	h.until(t, func() bool { return ch.team.run.State == "running" })
	tt.Frame()
	f, err := imageAttachment("queued.png", composerPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	f.workspacePath = f.name
	ch.acceptAttachments([]attachment{f}, nil)
	tt.Frame()
	if info, ok := tt.Access("加入队列"); !ok || !info.Disabled {
		t.Fatal("an image without text must not enable queueing")
	}
	click("消息输入")
	tt.Type("看图")
	click("加入队列")
	if len(ch.pending) != 0 {
		t.Fatal("queued image still in draft")
	}
	click("消息输入")
	tt.Type("@bo")
	tt.Key(0, ui.KeyTab)
	tt.Type("second follow-up")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	items := ch.Queue.Snapshot(ch.sessionID)
	if len(items) != 2 || len(items[0].Images) != 1 || items[0].Images[0] != *f.image || items[1].Text != "@bot second follow-up" || len(ch.messages) != 2 {
		t.Fatalf("unexpected queue or premature dispatch: %+v", items)
	}
	if _, found := tt.Find("引导插入 @bot second follow-up"); found {
		t.Fatal("Bot view exposed SDK promotion")
	}
	tt.Type("still editing")
	click("停止")
	select {
	case abort := <-client.aborts:
		if abort.SessionID != ch.sessionID || abort.RunID != first.RunID {
			t.Fatal(abort)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Bot Host did not receive abort")
	}
	client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: ch.sessionID, RunID: first.RunID, Outcome: "cancelled"}
	h.until(t, func() bool { return !ch.streaming() })
	if !ch.Queue.IsAutoPaused(ch.sessionID) || ch.input != "still editing" {
		t.Fatalf("stop lost queue or draft: %q", ch.input)
	}
	tt.Frame()
	click("加入队列")
	if ch.Queue.Len(ch.sessionID) != 3 || ch.input != "" {
		t.Fatal("draft bypassed paused queue")
	}
	click("恢复自动发送排队消息")
	h.until(t, func() bool { return ch.team.run.State == "running" && ch.runID != first.RunID })
	followUp := h.prompt(t)
	r, err := store.Run(context.Background(), binding.Team, followUp.RunID)
	if err != nil || r.Context != binding.ID || followUp.SessionID != ch.sessionID || len(followUp.Images) != 1 || followUp.Images[0] != *f.image || ch.Queue.Len(ch.sessionID) != 2 {
		t.Fatalf("resumed Bot run=%+v prompt=%+v err=%v", r, followUp, err)
	}
	if followUp.Presentation == nil || len(followUp.Presentation.ImageWorkspace) != 1 || !followUp.Presentation.ImageWorkspace[0] {
		t.Fatalf("queued workspace image metadata lost: %+v", followUp.Presentation)
	}
	if message := ch.lastUser(); message == nil || len(message.files) != 1 || message.files[0].workspacePath != f.name {
		t.Fatalf("queued message lost workspace selection: %+v", message)
	}
}

func TestComposerMultilineShortcutQueuesWithoutStopping(t *testing.T) {
	ch := New("")
	ch.sessionID = "busy"
	ch.Queue = queue.NewCoordinator(queue.Options{})
	defer ch.Queue.Close()
	ch.SetDisplayPreferences(DisplayPreferences{EnterInsertsNewline: true})
	ch.messages = []*message{{id: 1}}
	tt := ui.NewTester(ch.ViewCompact, 280, 420)
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("one")
	tt.Key(0, ui.KeyEnter)
	tt.Type("two")
	clickModel(t, tt, "加入队列")
	items := ch.Queue.Snapshot(ch.sessionID)
	if len(items) != 1 || items[0].Text != "one\ntwo" || ch.input != "" || !ch.streaming() {
		t.Fatalf("explicit submit: draft=%q items=%+v", ch.input, items)
	}
}

type heldComposerDispatch struct {
	queue.Dispatcher
	started, release chan struct{}
}

func (d heldComposerDispatch) Dispatch(context.Context, string, queue.QueuedMessage) (string, error) {
	close(d.started)
	<-d.release
	return "started", nil
}

func TestComposerDraftDoesNotOvertakeDispatchInFlight(t *testing.T) {
	d := heldComposerDispatch{started: make(chan struct{}), release: make(chan struct{})}
	ch := New("")
	ch.sessionID = "session"
	ch.Queue = queue.NewCoordinator(queue.Options{Dispatcher: d, SettleGrace: time.Millisecond})
	defer ch.Queue.Close()
	defer close(d.release)
	if _, _, err := ch.Queue.Enqueue(ch.sessionID, queue.QueuedMessage{Text: "first"}); err != nil {
		t.Fatal(err)
	}
	ch.Queue.Evaluate(ch.sessionID)
	select {
	case <-d.started:
	case <-time.After(time.Second):
		t.Fatal("first message not dispatched")
	}
	// The first item is no longer visible in Snapshot, and the main thread
	// hasn't created its optimistic reply. The new submission still belongs last.
	ch.input = "next"
	ch.send()
	items := ch.Queue.Snapshot(ch.sessionID)
	if len(items) != 1 || items[0].Text != "next" || len(ch.messages) != 0 {
		t.Fatalf("sent outside FIFO: %v", items)
	}
}

func TestComposerLongQueueLeavesDraftAndActionsReachable(t *testing.T) {
	ch := New("")
	ch.sessionID = "busy"
	ch.messages = []*message{{id: 1}}
	ch.Queue = queue.NewCoordinator(queue.Options{})
	defer ch.Queue.Close()
	for i := 0; i < 16; i++ {
		_, _, err := ch.Queue.Enqueue(ch.sessionID, queue.QueuedMessage{Text: fmt.Sprintf("item %02d", i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 420)
	tt.Frame()
	r := auditInside(t, tt, "排队列表", 420, 420)
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 10000)
	tt.Frame()
	if err := tt.Click("移除排队消息 item 15"); err != nil {
		t.Fatal(err)
	}
	if ch.Queue.Len(ch.sessionID) != 15 {
		t.Fatal("last queue entry unreachable")
	}
	for _, label := range []string{"消息输入", "停止", "加入队列"} {
		auditInside(t, tt, label, 420, 420)
	}
}

func TestComposerDisconnectedReadySessionKeepsDraft(t *testing.T) {
	h := managerFixture(t)
	ch := h.manager.Open(t.TempDir(), "session", nil)
	h.manager.UseClient(h.client)
	h.ready(t, ch)
	h.manager.disconnect(h.client)
	ch.input = "not delivered"
	ch.pending = []attachment{{name: "draft.txt", content: "keep"}}
	ch.send()
	if ch.input != "not delivered" || len(ch.pending) != 1 || len(ch.messages) != 0 || ch.runActive {
		t.Fatal("disconnect after successful replay consumed the draft")
	}
}

func TestComposerQueueKeepsIncompleteAndRejectedDraft(t *testing.T) {
	ch := New("")
	ch.sessionID = "session"
	ch.Queue = queue.NewCoordinator(queue.Options{})
	ch.messages = []*message{{id: 1}}
	tt := ui.NewTester(ch.ViewCompact, 280, 420)
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep this")
	ch.composer.loading = 1
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	for _, label := range []string{"加入队列", "停止", "消息输入"} {
		auditInside(t, tt, label, 280, 420)
	}
	if ch.input != "keep this" || ch.Queue.Len(ch.sessionID) != 0 {
		t.Fatal("Enter split a loading attachment from its draft")
	}
	ch.composer.loading = 0
	ch.acceptAttachments([]attachment{{name: "note.txt", content: "note"}}, nil)
	ch.Queue.Close()
	tt.Frame()
	if err := tt.Click("加入队列"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, visible := tt.Find("输入提示：" + ch.composer.notice); ch.input != "keep this" || len(ch.pending) != 1 || !visible || !strings.Contains(ch.composer.notice, "排队失败") {
		t.Fatalf("queue rejection lost draft or feedback: %q %q", ch.input, ch.composer.notice)
	}
}

func TestComposerQueueRefusesQueuedConversationAndSurfacesSteerError(t *testing.T) {
	ch := New("")
	ch.sessionID = "sess-group-1"
	ch.Queue = queue.NewCoordinator(queue.Options{SettleGrace: 2 * time.Second})
	defer ch.Queue.Close()
	ch.team = &teamConversation{binding: team.Context{Kind: "group", SessionID: "sess-group-1"}}
	ch.messages = append(ch.messages, &message{id: 1, done: false})
	ch.input = "group draft"
	ch.send()
	if ch.input != "group draft" {
		t.Fatal("group submission consumed the draft")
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
