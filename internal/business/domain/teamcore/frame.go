package teamcore

// FrameMetrics are supplied by the shell's theme. The solver deals only in DIPs.
type FrameMetrics struct {
	SidebarWidth, SidebarMinWidth, SidebarMaxWidth     float32
	SidebarRailWidth, SidebarResizeWidth, ChatMinWidth float32
	WorkspacePanelMinWidth, BorderHairline             float32
}

func (m FrameMetrics) SidebarPreference(preferred float32) float32 {
	if preferred <= 0 {
		return m.SidebarWidth
	}
	return min(m.SidebarMaxWidth, max(m.SidebarMinWidth, preferred))
}

// PanelRoom is the upper limit before applying the panel's own minimum.
func (m FrameMetrics) PanelRoom(width float32) float32 {
	return width - m.SidebarRailWidth - m.ChatMinWidth - m.BorderHairline
}

type FrameBudgetInput struct {
	Metrics                               FrameMetrics
	Width, PreferredSidebar, PanelWidth   float32
	Rail, SidebarPriority, WorkspacePanel bool
}

type FrameBudget struct {
	Sidebar, PanelWidth, PanelLimit, ContentWidth float32
	Rail, InlinePanel                             bool
}

func ResolveFrameBudget(cfg FrameBudgetInput) FrameBudget {
	m := cfg.Metrics
	room := m.PanelRoom(cfg.Width)
	panel := cfg.PanelWidth
	if cfg.WorkspacePanel {
		panel = max(m.WorkspacePanelMinWidth, min(panel, room))
	}
	side, grip := m.SidebarPreference(cfg.PreferredSidebar), m.SidebarResizeWidth
	budget := panel
	if cfg.SidebarPriority {
		budget = 0 // an explicitly expanded sidebar takes priority over an inline panel
	}
	rail := cfg.Rail || cfg.Width < side+grip+m.ChatMinWidth+budget
	if rail {
		side, grip = m.SidebarRailWidth, 0
	}
	content := cfg.Width - side - grip
	if cfg.SidebarPriority {
		// While honoring an explicit expansion, reserve its resize grip for the
		// inline test even when the narrow window still forces a rail.
		grip = m.SidebarResizeWidth
	}
	return FrameBudget{
		Sidebar: side, Rail: rail, InlinePanel: panel > 0 && cfg.Width >= side+grip+m.ChatMinWidth+panel,
		PanelWidth: panel, PanelLimit: max(m.WorkspacePanelMinWidth, room), ContentWidth: content,
	}
}
