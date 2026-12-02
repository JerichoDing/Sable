package chat

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

func makeTestPNG(t *testing.T, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestGIF(t *testing.T) []byte {
	t.Helper()
	p := image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, p, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func saveTestPNG(t *testing.T, dir, name string, img *image.RGBA) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestComposerDirectImagePasteAndThreeItemMenu(t *testing.T) {
	origFiles := clipboardReadFiles
	origImage := clipboardReadImage
	origFormat := clipboardReadFormat
	t.Cleanup(func() {
		clipboardReadFiles = origFiles
		clipboardReadImage = origImage
		clipboardReadFormat = origFormat
	})

	var clipFiles []string
	var clipPNG []byte
	clipFormats := map[transfer.Format][]byte{}
	clipboardReadFiles = func() ([]string, error) { return clipFiles, nil }
	clipboardReadImage = func() []byte { return clipPNG }
	clipboardReadFormat = func(f transfer.Format) ([]byte, error) {
		if b, ok := clipFormats[f]; ok {
			return b, nil
		}
		return nil, transfer.ErrFormat
	}

	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "internal", "chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "internal", "chat", "chat_composer.go"), []byte("package chat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finderImgPath := filepath.Join(t.TempDir(), "finder-shot.png")
	if err := os.WriteFile(finderImgPath, makeTestPNG(t, color.RGBA{R: 50, G: 160, B: 240, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}

	ch := New("test/model")
	ch.projectRoot = ws
	ch.MentionMembers = func() []string { return []string{"Chief", "Reviewer"} }

	snapDir := os.Getenv("CHAT_REGRESSION_SNAPSHOT_DIR")
	tt := ui.NewTester(func(c *ui.Context) {
		ch.ViewInShell(c, false)
	}, 920, 620)
	tt.Frame()

	// 1. Open '+' menu: must show exact 3 items ("添加附件", "添加图片", "引用助手或文件") and NO "粘贴图片".
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()
	for _, visible := range []string{"添加附件", "添加图片", "引用助手或文件"} {
		if !tt.HasText(visible) {
			t.Fatalf("expected visible menu item %q in %v", visible, tt.Texts())
		}
	}
	if tt.HasText("粘贴图片") {
		t.Fatal("duplicate 粘贴图片 item must be removed from composer + menu")
	}
	saveTestPNG(t, snapDir, "composer-plus-menu-light.png", tt.Image())
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Paste screenshot/bitmap via ReadImage() even when NSPasteboard also provides filename text!
	clipPNG = makeTestPNG(t, color.RGBA{R: 230, G: 80, B: 90, A: 255})
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboard("Screenshot 2026-11-24.png")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(ch.pending) != 1 || ch.pending[0].image == nil || ch.pending[0].image.MimeType != "image/png" {
		t.Fatalf("expected 1 pasted PNG attachment, got %+v", ch.pending)
	}
	if ch.input != "" {
		t.Fatalf("filename text leaked into composer input on image paste: %q", ch.input)
	}

	// 3. Paste copied image file from Finder via ReadFiles() when clipboard text has bare filename.
	clipPNG = nil
	clipFiles = []string{finderImgPath}
	tt.SetClipboard("finder-shot.png")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(ch.pending) != 2 || ch.pending[1].name != "finder-shot.png" || ch.pending[1].image == nil {
		t.Fatalf("expected Finder copied image attachment, got %+v", ch.pending)
	}
	if ch.input != "" {
		t.Fatalf("Finder filename leaked into composer input: %q", ch.input)
	}

	// 4. Paste GIF/JPEG via ReadFormat AND test unfocused Cmd+V directly onto session attachments!
	clipFiles = nil
	clipFormats["image/gif"] = makeTestGIF(t)
	// Click chat welcome area so TextArea loses focus, then press Cmd+V directly on the session!
	tt.ClickAt(460, 180)
	tt.Frame()
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(ch.pending) != 3 || ch.pending[2].image == nil || ch.pending[2].image.MimeType != "image/gif" {
		t.Fatalf("expected unfocused Cmd+V to attach GIF onto session, got %+v", ch.pending)
	}

	// 5. Plain text paste still works normally when clipboard has no image/files!
	delete(clipFormats, "image/gif")
	clipFormats["image/jpeg"] = makeTestJPEG(t)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(ch.pending) != 4 || ch.pending[3].image.MimeType != "image/jpeg" {
		t.Fatalf("expected JPEG attachment, got %+v", ch.pending)
	}
	delete(clipFormats, "image/jpeg")
	tt.SetClipboard("请帮我分析这些截图")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if ch.input != "请帮我分析这些截图" {
		t.Fatalf("plain text paste failed: %q", ch.input)
	}
	saveTestPNG(t, snapDir, "composer-pasted-chips-light.png", tt.Image())

	// 6. Click "引用助手或文件" WHILE len(ch.pending) > 0: @ mention popover must stay open & complete nested file/assistant!
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("@bot / 引用文件"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()
	if _, ok := tt.Find("引用候选"); !ok {
		t.Fatalf("expected @ mention popover to open when attachments are present; input=%q", ch.input)
	}
	if !tt.HasText("@Chief · 团队成员") {
		t.Fatalf("expected assistant option @Chief in mention menu: %v", tt.Texts())
	}
	saveTestPNG(t, snapDir, "composer-mentions-and-attachments-light.png", tt.Image())

	// Type substring "composer" to match nested internal/chat/chat_composer.go!
	tt.Type("composer")
	tt.Frame()
	if !tt.HasText("文件 · internal/chat/chat_composer.go") {
		t.Fatalf("expected substring file match for 'composer', got %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.input != "请帮我分析这些截图 " || !slices.ContainsFunc(ch.pending, func(f attachment) bool { return f.workspacePath == "internal/chat/chat_composer.go" }) {
		t.Fatalf("expected completed file mention in input, got %q", ch.input)
	}
}

type blockingArchiveClient struct {
	*managerClient
	mu       sync.Mutex
	gate     chan struct{}
	sessions map[string][]protocol.SessionInfo
	archived map[string]bool
}

func (b *blockingArchiveClient) ListSessions(_ context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	if b.gate != nil {
		<-b.gate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []protocol.SessionInfo
	for _, s := range b.sessions[filepath.Clean(req.ProjectRoot)] {
		cp := s
		if arch, ok := b.archived[s.ID]; ok {
			cp.Archived = arch
		}
		if req.Archive == "all" || (req.Archive == "archived") == cp.Archived {
			out = append(out, cp)
		}
	}
	return protocol.ListSessionsResponse{Sessions: out}, nil
}

func (b *blockingArchiveClient) SetSessionArchived(_ context.Context, req protocol.SetSessionArchivedRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.archived == nil {
		b.archived = make(map[string]bool)
	}
	b.archived[req.SessionID] = req.Archived
	return nil
}

func (b *blockingArchiveClient) SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	return protocol.SearchSessionsResponse{}, nil
}

func (b *blockingArchiveClient) ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	return protocol.ReadSessionResponse{}, nil
}

func TestArchivedSessionsLoadingFromBotViewAndRestore(t *testing.T) {
	wsRoot := filepath.Clean(t.TempDir())
	botPrivateRoot := filepath.Clean(t.TempDir())
	gate := make(chan struct{})
	base := managerFixture(t)
	client := &blockingArchiveClient{
		managerClient: base.client,
		gate:          gate,
		sessions: map[string][]protocol.SessionInfo{
			wsRoot: {
				{ID: "arch-1", Name: "已归档架构评审", FirstMessage: "讨论架构边界", Cwd: wsRoot, ModifiedMS: time.Now().UnixMilli(), Archived: true},
			},
		},
		archived: map[string]bool{"arch-1": true},
	}

	queue := make(chan func(), 64)
	flush := func() {
		for {
			select {
			case fn := <-queue:
				fn()
			default:
				return
			}
		}
	}
	var m *Manager
	restoredTeamBot := false
	m = NewManager(nil, func() *Chat {
		ch := New("test/model")
		ch.WorkspaceRoot = func() string { return wsRoot }
		ch.ExtraArchivedItems = func() []ArchivedTeamItem {
			if restoredTeamBot {
				return nil
			}
			return []ArchivedTeamItem{{
				ID:       "bot-hidden-1",
				Title:    "隐藏的研究员 Bot",
				Subtitle: "Bot · 调研专员",
				Restore:  func() { restoredTeamBot = true },
			}}
		}
		return ch
	}, func(fn func()) { queue <- fn })
	m.ProjectRoots = func() []string { return []string{wsRoot} }

	var selected *Chat
	m.OnSelect = func(_, target *Chat) { selected = target }
	m.UseClient(client)

	// Open a Team Bot whose ProjectRoot is an isolated private directory (NOT wsRoot!).
	botChat, err := m.OpenTeam(team.Context{
		ID:          "ctx-bot-1",
		SessionID:   "bot-sess-1",
		Team:        "team-1",
		Kind:        "direct",
		Bot:         "bot-1",
		Name:        "Chief",
		ProjectRoot: botPrivateRoot,
	}, "bot-1", team.Run{})
	if err != nil {
		t.Fatal(err)
	}

	// Open Archived Sessions while initial ListSessions is still blocked in flight!
	botChat.OpenArchivedSessions()
	tt := ui.NewTester(func(c *ui.Context) {
		botChat.pal = theme.PaletteFor(c.Theme())
		botChat.ViewInShell(c, false)
		botChat.SidebarOverlays(c)
	}, 920, 620)
	tt.Frame()
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()

	// While loading and if no rows yet, verify modal top clearance >= ModalTopInset (52 DIP).
	closeBtn, ok := tt.Find("关闭弹窗")
	if !ok {
		t.Fatal("missing close button in archived-sessions dialog")
	}
	if closeBtn.Y < theme.ModalTopInset {
		t.Fatalf("archived-sessions dialog overlaps top window chrome: closeBtn=%+v", closeBtn)
	}
	if refresh, ok := tt.Find("刷新已归档对话"); !ok || (refresh.X < closeBtn.X+closeBtn.W && closeBtn.X < refresh.X+refresh.W && refresh.Y < closeBtn.Y+closeBtn.H && closeBtn.Y < refresh.Y+refresh.H) {
		t.Fatalf("archive refresh overlaps modal close: refresh=%+v close=%+v", refresh, closeBtn)
	}

	// Release sidecar ListSessions response and flush UI callbacks.
	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		flush()
		tt.Frame()
		if tt.HasText("已归档架构评审") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !tt.HasText("已归档架构评审") {
		t.Fatalf("workspace archived session failed to load when viewing Team Bot; texts=%v", tt.Texts())
	}
	if !tt.HasText("隐藏的研究员 Bot") {
		t.Fatalf("hidden Team Bot missing from archived dialog; texts=%v", tt.Texts())
	}

	saveTestPNG(t, os.Getenv("CHAT_REGRESSION_SNAPSHOT_DIR"), "archived-sessions-dialog-light.png", tt.Image())

	// Restore hidden Team Bot in 1 click.
	if err := tt.Click("恢复 隐藏的研究员 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !restoredTeamBot {
		t.Fatal("expected hidden Team Bot restore callback to fire")
	}

	// Restore archived ordinary session in 1 click.
	if err := tt.Click("恢复会话 已归档架构评审"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		flush()
		tt.Frame()
		if !tt.HasText("已归档架构评审") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if tt.HasText("已归档架构评审") {
		t.Fatalf("restored session should disappear from archived list; texts=%v", tt.Texts())
	}
	_ = selected
}
