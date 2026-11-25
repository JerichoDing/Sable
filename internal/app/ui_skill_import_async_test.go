package app

import (
	"errors"
	"testing"
)

func TestSkillImportCompletionPreservesNavigatedDraft(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[failure], func(t *testing.T) {
			a := skillsTestApp(t)
			a.projectRoot = "/first"
			a.beginSkill("import")
			a.skillDraft.source, a.skillDraft.busy = "/fixture/original", true
			epoch, root := a.skillUI.epoch, a.projectRoot
			// Switching away and back is still a different form generation, even
			// though the project path once again matches the request's root.
			a.projectRoot = "/second"
			a.invalidateProjectSkills()
			a.projectRoot = root
			a.invalidateProjectSkills()
			draftError := a.skillUI.err
			var err error
			if failure {
				err = errors.New("old project's install failed")
			}
			a.finishSkillInstall(epoch, root, err)
			if a.skillDraft.busy {
				t.Fatal("late result failed to release operation busy state")
			}
			if a.skillDraft.source != "/fixture/original" || a.skillUI.mode != "import" || a.skillDraft.err != "" || a.skillUI.err != draftError {
				t.Fatal("late import result changed the navigated form or its draft")
			}
		})
	}
}

func TestSkillImportCompletionCurrentForm(t *testing.T) {
	a := skillsTestApp(t)
	a.beginSkill("import")
	a.skillDraft.source, a.skillDraft.busy = "/fixture/original", true
	epoch, root := a.skillUI.epoch, a.projectRoot
	a.finishSkillInstall(epoch, root, errors.New("install failed"))
	if a.skillDraft.busy || a.skillDraft.err != "install failed" || a.skillDraft.source != "/fixture/original" || a.skillUI.mode != "import" {
		t.Fatal("failure lost draft or retry state")
	}
	a.skillDraft.busy = true
	a.finishSkillInstall(epoch, root, nil)
	if a.skillDraft.busy || a.skillDraft.err != "" || a.skillDraft.source != "" || a.skillUI.mode != "" {
		t.Fatal("successful import left form busy or open")
	}
}

func TestSkillInstallDoesNotUnlockNewerWorkspaceSubmission(t *testing.T) {
	a, _ := capabilityWindow(t, "owner")
	jobs := queueCapabilityWork(a)
	root := a.projectRoot
	a.beginSkill("import")
	a.skillDraft.source = "old"
	a.installSkill()
	a.projectRoot = "/another"
	a.invalidateProjectCapabilities()
	a.projectRoot = root
	a.invalidateProjectCapabilities()
	a.installSkill()
	if len(*jobs) != 1 || a.skillDraft.source != "old" || a.skillDraft.err == "" {
		t.Fatal("returning to the same path silently reauthorized a stale form")
	}
	a.beginSkill("import")
	a.skillDraft.source = "new"
	a.installSkill()
	a.installSkill()
	if len(*jobs) != 2 {
		t.Fatal("new submission was blocked or submitted twice")
	}
	(*jobs)[0]()
	if !a.skillDraft.busy || a.skillDraft.source != "new" || a.skillDraft.err != "" || a.skillUI.mode != "import" {
		t.Fatal("late completion stole a newer submission's lock or draft")
	}
	(*jobs)[1]()
	if a.skillDraft.busy || a.skillUI.mode != "" {
		t.Fatal("current import did not settle")
	}
}
func TestSkillInstallKeepsNewTextInSameEditor(t *testing.T) {
	a, client := capabilityWindow(t, "owner")
	jobs := queueCapabilityWork(a)
	a.beginSkill("import")
	a.skillDraft.source = "original"
	a.installSkill()
	a.skillDraft.source = "next path"
	(*jobs)[0]()
	if a.skillDraft.busy || a.skillUI.mode != "import" || a.skillDraft.source != "next path" || len(client.installs) != 1 || client.installs[0].Source != "original" {
		t.Fatal("install acknowledged input that was never submitted")
	}
}
