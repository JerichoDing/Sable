package sessions

import (
	"os"
	"testing"
)

// TestPilotCompat 用真实旧格式的最小样本验证读兼容（格式字段来自
// ~/.mygo-pilot/agent-sessions 实机样本；解析行为会坏，值得测）。
func TestPilotCompat(t *testing.T) {
	dir := t.TempDir()
	store := &Store{
		sessionsDir: dir,
		indexPath:   dir + "/agent-sessions.json",
	}

	// 索引缺失：空列表，不算错（未用过 Pilot 的机器）。
	got, err := store.List()
	if err != nil || len(got) != 0 {
		t.Fatalf("empty store: %v %v", got, err)
	}

	// 造一个索引 + 会话文件（样本结构与实机一致）。
	writeFile(t, store.indexPath, `{"version":1,"sessions":[
		{"id":"a1","title":"旧会话一","modelId":"deepseek/v4","createdAt":1,"updatedAt":200},
		{"id":"missing","title":"文件已删","createdAt":1,"updatedAt":300}
	]}`)
	writeFile(t, store.file("a1"), `{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"读取飞书任务"}]},"_createdAt":1}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"先列任务"},{"type":"text","text":"共 3 项"}]},"_createdAt":2}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"lark","input":{"cmd":"tasks"}}]},"_createdAt":3}
{"type":"toolResult","message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]},"_createdAt":4}
`)

	list, err := store.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List: %v %v", list, err)
	}
	if list[0].ID != "a1" || list[0].Title != "旧会话一" {
		t.Fatalf("summary: %+v", list[0])
	}

	msgs, err := store.Read("a1")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("want 3 messages (toolResult ignored), got %d", len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].Text != "读取飞书任务" {
		t.Fatalf("user msg: %+v", msgs[0])
	}
	if msgs[1].Thinking != "先列任务" || msgs[1].Text != "共 3 项" {
		t.Fatalf("assistant msg: %+v", msgs[1])
	}
	if len(msgs[2].Tools) != 1 || msgs[2].Tools[0].Name != "lark" || msgs[2].Tools[0].Input != `{"cmd":"tasks"}` {
		t.Fatalf("tool_use: %+v", msgs[2].Tools)
	}

	// 不存在的会话。
	if _, err := store.Read("nope"); !os.IsNotExist(err) {
		t.Fatalf("missing session: %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStoreRejectsEscapingSessions(t *testing.T) {
	parent := t.TempDir()
	dir := parent + "/sessions"
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, parent+"/secret.jsonl", `{"type":"user","message":{"content":[{"type":"text","text":"private"}]}}`)
	if err := os.Symlink("../secret.jsonl", dir+"/linked.jsonl"); err != nil {
		t.Fatal(err)
	}
	store := New(dir, parent+"/index.json")
	writeFile(t, store.indexPath, `{"sessions":[{"id":"../secret"},{"id":"linked"}]}`)
	for _, id := range []string{"../secret", "linked"} {
		if msgs, err := store.Read(id); err == nil {
			t.Errorf("Read(%q) escaped: %+v", id, msgs)
		}
	}
	if entries, err := store.List(); err != nil || len(entries) != 0 {
		t.Fatalf("List exposed escaping entries: %+v, %v", entries, err)
	}
}
