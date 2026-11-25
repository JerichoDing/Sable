package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// AskUser question 信封（PP-02 Task 1）：question-request 事件与
// resolveQuestion RPC 的字段名/omitempty 在这里固定；TS 侧逐字段一致。
func TestQuestionTypesRoundtrip(t *testing.T) {
	t.Run("question-request 事件", func(t *testing.T) {
		e := Event{
			Type:       EventQuestionRequest,
			SessionID:  "s1",
			QuestionID: "q1",
			Questions: []Question{{
				Question:    "选哪个方案？",
				Header:      "方案",
				MultiSelect: true,
				Options: []QuestionOption{
					{Label: "A", Description: "快速"},
					{Label: "B"},
				},
			}},
		}
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		got := string(b)
		for _, want := range []string{`"type":"question-request"`, `"questionId":"q1"`, `"questions":[`, `"multiSelect":true`, `"label":"A"`, `"description":"快速"`} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %s in %s", want, got)
			}
		}
		// 往返。
		var back Event
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.Type != EventQuestionRequest || back.QuestionID != "q1" || len(back.Questions) != 1 {
			t.Fatalf("roundtrip mismatch: %+v", back)
		}
		q := back.Questions[0]
		if q.Options[1].Description != "" || len(q.Options) != 2 {
			t.Fatalf("options mismatch: %+v", q.Options)
		}
	})

	t.Run("resolveQuestion", func(t *testing.T) {
		req := ResolveQuestionRequest{
			SessionID:  "s1",
			QuestionID: "q1",
			Answers:    map[string]string{"选哪个方案？": "A"},
		}
		b, _ := json.Marshal(req)
		if !strings.Contains(string(b), `"answers":{"选哪个方案？":"A"}`) {
			t.Fatalf("answers field mismatch: %s", b)
		}
		var back ResolveQuestionRequest
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.Answers["选哪个方案？"] != "A" {
			t.Fatalf("roundtrip mismatch: %+v", back)
		}
	})

	t.Run("无 questions 的 Event 不携带该键", func(t *testing.T) {
		b, _ := json.Marshal(Event{Type: EventMessageStart, SessionID: "s"})
		if strings.Contains(string(b), "questions") || strings.Contains(string(b), "questionId") {
			t.Fatalf("question fields must be omitempty: %s", b)
		}
	})
}
