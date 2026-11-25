package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPlanningAndVaultSessionRoundtrip 验证 SessionRequest/PromptRequest 中的
// PlanningEnabled/CalendarEnabled/PlanningContext 与 VaultAccess/VaultUserContext 字段。
func TestPlanningAndVaultSessionRoundtrip(t *testing.T) {
	enabled := true
	disabled := false
	req := SessionRequest{
		ProjectRoot:     "/tmp/project",
		PlanningEnabled: &enabled,
		CalendarEnabled: &disabled,
		Vault: &VaultAccess{
			Enabled:      true,
			ActiveRoot:   "/tmp/vault",
			DisplayName:  "Notes",
			AllowedRoots: []string{"/tmp/vault"},
			AllowWrites:  false,
			InboxPath:    "Inbox",
		},
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"planningEnabled":true`, `"calendarEnabled":false`, `"activeRoot":"/tmp/vault"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
	var back SessionRequest
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.PlanningEnabled == nil || !*back.PlanningEnabled {
		t.Fatalf("planningEnabled mismatch: %+v", back.PlanningEnabled)
	}
	if back.CalendarEnabled == nil || *back.CalendarEnabled {
		t.Fatalf("calendarEnabled mismatch: %+v", back.CalendarEnabled)
	}
	if back.Vault == nil || back.Vault.ActiveRoot != "/tmp/vault" || back.Vault.AllowWrites {
		t.Fatalf("vault mismatch: %+v", back.Vault)
	}

	pr := PromptRequest{
		SessionID:       "s1",
		Text:            "hello",
		PlanningContext: "<planning_context>task 1</planning_context>",
		VaultContext: &VaultUserContext{
			VaultName:    "Notes",
			RootPath:     "/tmp/vault",
			Kind:         "file",
			RelativePath: "Notes/Today.md",
			Source:       "user",
			Quote:        "quote",
		},
		SkillMentions: []string{"sable-coach"},
	}
	praw, err := json.Marshal(pr)
	if err != nil {
		t.Fatal(err)
	}
	var pback PromptRequest
	if err := json.Unmarshal(praw, &pback); err != nil {
		t.Fatal(err)
	}
	if pback.PlanningContext != pr.PlanningContext || pback.VaultContext == nil || pback.VaultContext.RelativePath != "Notes/Today.md" || len(pback.SkillMentions) != 1 {
		t.Fatalf("PromptRequest roundtrip failed: %+v", pback)
	}
}
