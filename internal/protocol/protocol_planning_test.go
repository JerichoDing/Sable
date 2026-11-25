package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// 规划组类型（PP-03 Task 1）：字段名/omitempty 在此固定；TS 侧逐字段一致。
func TestPlanningTypesRoundtrip(t *testing.T) {
	t.Run("todo", func(t *testing.T) {
		td := Todo{
			ID: "t1", Title: "检查构建", Status: "open", Priority: "high",
			GroupID: "g1", TagIDs: []string{"tag1"}, DueAt: 1794300000000,
		}
		b, _ := json.Marshal(td)
		got := string(b)
		for _, w := range []string{`"id":"t1"`, `"title":"检查构建"`, `"status":"open"`, `"priority":"high"`, `"groupId":"g1"`, `"dueAt":1794300000000`} {
			if !strings.Contains(got, w) {
				t.Fatalf("missing %s in %s", w, got)
			}
		}
		var back Todo
		if err := json.Unmarshal(b, &back); err != nil || back.GroupID != "g1" || len(back.TagIDs) != 1 {
			t.Fatalf("roundtrip: %+v %v", back, err)
		}
		// notes omitempty。
		c, _ := json.Marshal(Todo{ID: "t2", Title: "x", Status: "open"})
		if strings.Contains(string(c), "notes") || strings.Contains(string(c), "priority") {
			t.Fatalf("omitempty broken: %s", c)
		}
	})

	t.Run("event + reminder", func(t *testing.T) {
		ev := CalendarEvent{ID: "e1", Title: "评审", StartAt: 1794300000000, EndAt: 1794303600000}
		b, _ := json.Marshal(ev)
		if !strings.Contains(string(b), `"startAt":1794300000000`) {
			t.Fatalf("event: %s", b)
		}
		var back CalendarEvent
		if err := json.Unmarshal(b, &back); err != nil || !back.AllDay && back.ID != "e1" {
			// allDay omitempty 默认 false。
			t.Fatalf("roundtrip: %+v %v", back, err)
		}
		rm := PlanningReminder{ID: "r1", TargetType: "todo", TargetID: "t1", TriggerAt: 1794300000000}
		b, _ = json.Marshal(rm)
		if !strings.Contains(string(b), `"targetType":"todo"`) || !strings.Contains(string(b), `"acked":false`) {
			t.Fatalf("reminder: %s", b)
		}
	})

	t.Run("group + tag + 信封", func(t *testing.T) {
		g := PlanningGroup{ID: "g1", Name: "工作", Scope: "todo"}
		b, _ := json.Marshal(g)
		if !strings.Contains(string(b), `"scope":"todo"`) {
			t.Fatalf("group: %s", b)
		}
		lr := ListTodosResponse{Todos: []Todo{{ID: "t1", Title: "x", Status: "open"}}}
		b, _ = json.Marshal(lr)
		if !strings.Contains(string(b), `"todos":[`) {
			t.Fatalf("list envelope: %s", b)
		}
		cr := CreateTodoRequest{Title: "新清单", Priority: "low", DueAt: 123}
		b, _ = json.Marshal(cr)
		var back CreateTodoRequest
		if err := json.Unmarshal(b, &back); err != nil || back.Title != "新清单" || back.DueAt != 123 {
			t.Fatalf("create req: %+v %v", back, err)
		}
	})
}
