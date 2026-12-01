package chat

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type topicTestClient struct {
	*fakeClient
	topics []protocol.SessionTopic
	serial int
}

func (f *topicTestClient) ListSessionTopics(_ context.Context, _ protocol.SessionTopicsRequest) (protocol.SessionTopicsResponse, error) {
	return protocol.SessionTopicsResponse{Topics: append([]protocol.SessionTopic(nil), f.topics...)}, nil
}
func (f *topicTestClient) CreateSessionTopic(_ context.Context, req protocol.CreateSessionTopicRequest) (protocol.CreateSessionTopicResponse, error) {
	f.serial++
	topic := protocol.SessionTopic{ID: fmt.Sprint(f.serial), Name: req.Name, Text: req.Text}
	f.topics = append(f.topics, topic)
	return protocol.CreateSessionTopicResponse{Topic: topic}, nil
}
func (f *topicTestClient) DeleteSessionTopic(_ context.Context, req protocol.DeleteSessionTopicRequest) error {
	for i := range f.topics {
		if f.topics[i].ID == req.TopicID {
			f.topics = append(f.topics[:i], f.topics[i+1:]...)
			break
		}
	}
	return nil
}

func TestTopicMessageActionsAndDraft(t *testing.T) {
	for _, mine := range []bool{false, true} {
		t.Run(fmt.Sprint(mine), func(t *testing.T) {
			ch := New("")
			client := &topicTestClient{fakeClient: newFakeClient()}
			ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
			ch.messages = []*message{{id: 1, mine: mine, text: "原始消息内容", done: true}}
			ch.input = "未发送的草稿"
			tt := ui.NewTester(ch.ViewCompact, 700, 700)
			tt.Frame()
			if err := tt.Click("消息操作 1"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("创建话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(theme.ColorFade * 4)
			tt.Frame()
			if !tt.Focused("话题名称") {
				t.Fatal("topic input was not focused")
			}

			tt.Type("讨论主题")
			tt.Frame()
			if err := tt.Click("保存话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(client.topics) != 1 || client.topics[0].Text != "原始消息内容" {
				t.Fatalf("saved topic: %#v, state: %+v, menu: %+v", client.topics, ch.topicUI, ch.messageMenu)
			}
			if err := tt.Click("会话话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("打开话题 讨论主题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(theme.ColorFade * 4)
			tt.Frame()
			saveTestPNG(t, os.Getenv("SABLE_TOPIC_SNAPSHOT_DIR"), fmt.Sprintf("topic-%v.png", mine), tt.Image())
			if err := tt.Click("引用并继续"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if ch.composer.quote != "原始消息内容" || ch.input != "未发送的草稿" {
				t.Fatalf("quote=%q draft=%q", ch.composer.quote, ch.input)
			}
			if err := tt.Click("会话话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("打开话题 讨论主题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("删除话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("取消删除话题") {
				t.Fatal("confirmation did not focus cancel")
			}
			if len(client.topics) != 1 {
				t.Fatal("deleted without confirmation")
			}
			if err := tt.Click("取消删除话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("删除话题") || !ch.topicUI.open || len(client.topics) != 1 {
				t.Fatal("cancel did not return to the topic without deleting it")
			}
			if err := tt.Click("删除话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("确认删除话题"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(client.topics) != 0 || len(ch.messages) != 1 || ch.messages[0].text != "原始消息内容" {
				t.Fatal("topic deletion changed original message")
			}
		})
	}
}

func TestMessageSharePreviewAndTopicValidation(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient()}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	ch.messages = []*message{{id: 1, text: "可见消息", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("分享消息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("可见消息") || !tt.HasText("预览这条消息的分享样式。") {
		t.Fatal("share did not show selected message preview")
	}
	if err := tt.Click("完成分享预览"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("消息操作 1") {
		t.Fatal("share did not restore focus")
	}
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("创建话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("保存话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(client.topics) != 0 || ch.topicUI.err == "" {
		t.Fatal("empty topic was saved")
	}
}

func TestMessageShareCopiesSelectedTextAndReportsFailure(t *testing.T) {
	for _, width := range []int{280, 700} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			ch := New("")
			ch.client, ch.sessionID = &topicTestClient{fakeClient: newFakeClient()}, "session"
			ch.input = "保留草稿"
			ch.messages = []*message{{id: 1, text: "# 真实消息\n\n**原文**", done: true}}
			tt := ui.NewTester(ch.ViewCompact, width, 700)
			tt.Frame()
			for _, label := range []string{"消息操作 1", "分享消息"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			tt.FailClipboard(fmt.Errorf("clipboard unavailable"))
			if err := tt.Click("复制预览消息"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("复制失败，请重试。") || tt.Clipboard() != "" {
				t.Fatalf("failed copy status=%q pending=%v clipboard=%q", ch.topicUI.shareCopyStatus, ch.topicUI.shareCopyPending, tt.Clipboard())
			}
			tt.FailClipboard(nil)
			if err := tt.Click("复制预览消息"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("已复制消息") || tt.Clipboard() != ch.messages[0].text || ch.input != "保留草稿" {
				t.Fatal("copy did not preserve the original message and draft")
			}
		})
	}
}

func TestMessageShareEscapeReturnsToMessage(t *testing.T) {
	for _, width := range []int{420, 700} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			ch := New("")
			ch.client, ch.sessionID, ch.projectRoot = &topicTestClient{fakeClient: newFakeClient()}, "session", t.TempDir()
			ch.messages = []*message{{id: 1, text: "消息内容", done: true}}
			ch.input, ch.composer.quote = "保留草稿", "已有引用"
			tt := ui.NewTester(ch.ViewCompact, width, 700)
			tt.Frame()
			for _, label := range []string{"消息操作 1", "分享消息"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if ch.topicUI.share || !tt.Focused("消息操作 1") || ch.input != "保留草稿" || ch.composer.quote != "已有引用" {
				t.Fatal("Escape did not return to the message or preserve the draft")
			}
		})
	}
}

func TestMessageSharePreviewUsesCurrentProjectGroup(t *testing.T) {
	for _, group := range []string{"/tmp/目标项目", ""} {
		ch := New("")
		ch.client, ch.sessionID, ch.projectRoot = newFakeClient(), "session", "/tmp/原项目"
		ch.groupRoot = &group
		ch.messages = []*message{{id: 1, text: "消息内容", done: true}}
		tt := ui.NewTester(ch.ViewCompact, 700, 700)
		tt.Frame()
		if err := tt.Click("消息操作 1"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("分享消息"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		want := "独立对话"
		if group != "" {
			want = "目标项目"
		}
		if !tt.HasText(want) || tt.HasText("原项目") {
			t.Fatalf("share preview did not use current group %q", want)
		}
	}
}

func TestTopicNavigationInNarrowPane(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient(), topics: []protocol.SessionTopic{{ID: "one", Name: "话题", Text: "原文"}}}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	tt := ui.NewTester(ch.ViewCompact, 280, 580)
	tt.Frame()
	if _, ok := tt.Find("会话话题"); ok {
		t.Fatal("narrow header overflowed with a topic button")
	}
	if err := tt.Click("会话工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("打开会话话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("打开话题 话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("原文") {
		t.Fatal("narrow pane could not open topic")
	}
}

func TestTopicCreatePopoverCancelAndEscape(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient()}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	ch.messages = []*message{{id: 1, text: "原消息", done: true}}
	for _, escape := range []bool{false, true} {
		tt := ui.NewTester(ch.ViewCompact, 700, 700)
		tt.Frame()
		if err := tt.Click("消息操作 1"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("创建话题"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(theme.ColorFade * 4)
		tt.Frame()
		if !tt.Focused("话题名称") {
			t.Fatal("input was not focused")
		}
		tt.Type("未保存")
		if escape {
			tt.Key(0, ui.KeyEscape)
		} else if err := tt.Click("取消创建话题"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if ch.messageMenu.open || len(client.topics) != 0 || !tt.Focused("消息操作 1") {
			t.Fatal("cancel did not close, preserve data, and restore trigger focus")
		}
	}
}

func TestTopicDialogEscapeRestoresTrigger(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		t.Run(fmt.Sprint(narrow), func(t *testing.T) {
			ch := New("")
			ch.client, ch.sessionID, ch.projectRoot = &topicTestClient{fakeClient: newFakeClient()}, "session", t.TempDir()
			ch.input = "未发送草稿"
			width := 700
			if narrow {
				width = 420
			}
			tt := ui.NewTester(ch.ViewCompact, width, 700)
			tt.Frame()
			trigger := "会话话题"
			if narrow {
				trigger = "会话工具"
				if err := tt.Click(trigger); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("打开会话话题"); err != nil {
					t.Fatal(err)
				}
			} else if err := tt.Click(trigger); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if ch.topicUI.open || !tt.Focused(trigger) || ch.input != "未发送草稿" {
				t.Fatalf("Escape did not return to %s with the draft intact", trigger)
			}
		})
	}
}

func TestNarrowTopicReplyReturnsToDraft(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient(), topics: []protocol.SessionTopic{{ID: "one", Name: "讨论", Text: "原消息"}}}
	ch.client, ch.sessionID, ch.projectRoot, ch.input = client, "session", t.TempDir(), "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	for _, label := range []string{"会话工具", "打开会话话题", "打开话题 讨论", "引用并继续"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if ch.topicUI.open || ch.input != "保留草稿" || ch.composer.quote != "原消息" || !tt.Focused("消息输入") {
		t.Fatal("topic reply lost its quote, draft, or composer focus")
	}
}

func TestTopicDeleteConfirmationEscapeKeepsTopicOpen(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient(), topics: []protocol.SessionTopic{{ID: "one", Name: "讨论", Text: "原消息"}}}
	ch.client, ch.sessionID, ch.projectRoot, ch.input = client, "session", t.TempDir(), "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	for _, label := range []string{"会话话题", "打开话题 讨论", "删除话题"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !ch.topicUI.open || ch.topicUI.confirm || ch.topicUI.selected != "one" || !tt.Focused("删除话题") || len(client.topics) != 1 || ch.input != "保留草稿" {
		t.Fatal("Escape did not cancel only the confirmation and return to the topic")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.topicUI.open || !tt.Focused("会话话题") {
		t.Fatal("a second Escape did not close the topic dialog")
	}
}

type delayedTopicClient struct {
	*managerClient
	started, release chan struct{}
}

func (c *delayedTopicClient) ListSessionTopics(context.Context, protocol.SessionTopicsRequest) (protocol.SessionTopicsResponse, error) {
	return protocol.SessionTopicsResponse{}, nil
}
func (c *delayedTopicClient) CreateSessionTopic(_ context.Context, req protocol.CreateSessionTopicRequest) (protocol.CreateSessionTopicResponse, error) {
	close(c.started)
	<-c.release
	return protocol.CreateSessionTopicResponse{Topic: protocol.SessionTopic{ID: "one", Name: req.Name, Text: req.Text}}, nil
}
func (c *delayedTopicClient) DeleteSessionTopic(context.Context, protocol.DeleteSessionTopicRequest) error {
	return nil
}

func TestTopicSaveDoesNotStealNewMessageMenu(t *testing.T) {
	h := managerFixture(t)
	c := &delayedTopicClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
	h.manager.UseClient(c)
	ch := New("")
	ch.manager, ch.projectRoot, ch.sessionID = h.manager, t.TempDir(), "session"
	ch.topicUI = topicUIState{owner: ch.topicOwner(), create: true, name: "话题", text: "原文"}
	ch.messageMenu = messageMenuState{open: true, id: 1}
	ch.createTopic()
	<-c.started
	// User dismisses the form and opens a different message before I/O returns.
	ch.topicUI.create = false
	ch.messageMenu = messageMenuState{open: true, id: 2}
	close(c.release)
	h.until(t, func() bool { return !ch.topicUI.busy })
	if !ch.messageMenu.open || ch.messageMenu.id != 2 || ch.messageMenu.refocus {
		t.Fatal("late save stole the new menu or focus")
	}
}

func TestTopicSaveDoesNotRefocusHiddenConversation(t *testing.T) {
	h := managerFixture(t)
	c := &delayedTopicClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
	h.manager.UseClient(c)
	root := t.TempDir()
	ch := h.manager.Open(root, "session", nil)
	other := h.manager.Open(root, "other", nil)
	h.ready(t, ch)
	h.ready(t, other)
	h.manager.Show(ch)
	ch.topicUI = topicUIState{owner: ch.topicOwner(), create: true, name: "话题", text: "原文"}
	ch.messageMenu = messageMenuState{open: true, id: 1}
	ch.createTopic()
	<-c.started
	h.manager.Show(other)
	close(c.release)
	h.until(t, func() bool { return !ch.topicUI.busy })
	if ch.topicUI.create || ch.messageMenu.open || ch.messageMenu.refocus {
		t.Fatal("late topic save retained the form or requested focus in a hidden conversation")
	}
}
