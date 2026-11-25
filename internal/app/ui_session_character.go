package app

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// Selection is explicit and independent of names, shape, color and transcript.
// States: default/hover/press/focus/selected use the native Select control;
// changes persist immediately and apply to the next submitted turn.
var rolePurposes = []struct{ id, label string }{
	{"", "通用"}, {"coding", "编程"}, {"research", "研究"}, {"writing", "写作"}, {"planning", "规划"},
}

func (a *App) rolePurposePicker(c *ui.Context, target *chat.Chat) {
	selected := "通用"
	labels := make([]string, len(rolePurposes))
	for i, p := range rolePurposes {
		labels[i] = p.label
		if target.RolePurpose() == p.id {
			selected = p.label
		}
	}
	ui.Column(c).FillWidth().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
		if !a.settingsGrouped {
			ui.Text(c, "角色用途").FontSize(theme.FontBody).TextColor(a.pal.Text)
		}
		if a.settingsSelect(c.Key("role-purpose"), "选择角色用途", &selected, labels, 0, theme.SettingsControlHeight, false) {
			for _, p := range rolePurposes {
				if p.label == selected {
					look := target.AvatarLook()
					if a.saveSessionCharacter(target, settings.SessionCharacter{Shape: look.Shape, Color: look.Color, Purpose: p.id}) {
						target.SetRolePurpose(p.id)
						a.invalidate()
					}
					break
				}
			}
		}
		ui.Text(c, "由你选择工作偏向，从下一条消息生效；通用不附加偏向。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
	})
}

func (a *App) sessionAvatarLook(root, id string) whale.Look {
	if choice, ok := a.sessionCharacters[filepath.Clean(root)][id]; ok {
		if look, valid := whale.NormalizeLook(whale.Look{Shape: choice.Shape, Color: choice.Color}); valid {
			return look
		}
	}
	look, _ := whale.NormalizeLook(a.avatarLook)
	return look
}

func (a *App) sessionPurpose(root, id string) string {
	purpose := a.sessionCharacters[filepath.Clean(root)][id].Purpose
	for _, p := range rolePurposes {
		if p.id == purpose {
			return purpose
		}
	}
	return ""
}

func (a *App) saveSessionCharacter(target *chat.Chat, choice settings.SessionCharacter) bool {
	root, id := filepath.Clean(target.ProjectRoot()), target.SessionID()
	// An unattached preview can be edited in memory. Production sessions already
	// have an ID before they are displayed, including read-only history views.
	if id == "" {
		a.appearanceError = ""
		return true
	}
	if !a.saveAppearance(func(s *settings.Settings) {
		if s.SessionCharacters == nil {
			s.SessionCharacters = make(map[string]map[string]settings.SessionCharacter)
		}
		if s.SessionCharacters[root] == nil {
			s.SessionCharacters[root] = make(map[string]settings.SessionCharacter)
		}
		s.SessionCharacters[root][id] = choice
	}) {
		return false
	}
	if a.sessionCharacters == nil {
		a.sessionCharacters = make(map[string]map[string]settings.SessionCharacter)
	}
	if a.sessionCharacters[root] == nil {
		a.sessionCharacters[root] = make(map[string]settings.SessionCharacter)
	}
	a.sessionCharacters[root][id] = choice
	return true
}
