package protocol

import (
	"encoding/json"
	"testing"
)

func TestSkillInstallProtocolRoundTrip(t *testing.T) {
	data, err := json.Marshal(InstallSkillRequest{ProjectRoot: "/tmp/project", Source: "https://example.test/SKILL.md", Scope: "project"})
	if err != nil {
		t.Fatal(err)
	}
	var got InstallSkillRequest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.ProjectRoot != "/tmp/project" || got.Source == "" || got.Scope != "project" {
		t.Fatalf("request = %+v", got)
	}

	var skill SkillInfo
	if err := json.Unmarshal([]byte(`{"id":"local-helper","name":"Local Helper","description":"x","source":"project","path":"/tmp/SKILL.md.disabled","enabled":false}`), &skill); err != nil {
		t.Fatal(err)
	}
	if skill.ID != "local-helper" || skill.Enabled || skill.Source != "project" {
		t.Fatalf("skill = %+v", skill)
	}
}
