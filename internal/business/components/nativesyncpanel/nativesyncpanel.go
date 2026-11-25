// Package nativesyncpanel implements the Beautiful UI macOS EventKit Native Sync
// panel: authorization state & privacy settings launch, Managed Sync Profile
// controls, External Native Connections list, and inline conflict resolution.
package nativesyncpanel

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// AuthStatus describes macOS EventKit authorization state.
type AuthStatus string

const (
	AuthNotDetermined AuthStatus = "not_determined"
	AuthAuthorized    AuthStatus = "authorized"
	AuthDenied        AuthStatus = "denied"
	AuthUnsupported   AuthStatus = "unsupported"
)

// ConnectionItem describes one external Apple Calendar / Reminders connection.
type ConnectionItem struct {
	ID         string
	Name       string
	Kind       string // "calendar" | "reminders"
	Enabled    bool
	LastSynced string
}

// ConflictItem represents a bidirectional sync conflict awaiting resolution.
type ConflictItem struct {
	ID            string
	Title         string
	LocalSummary  string
	RemoteSummary string
}

// Model holds pure display data for nativesyncpanel.
type Model struct {
	Key                  string
	CalendarAuth         AuthStatus
	RemindersAuth        AuthStatus
	ManagedSyncEnabled   bool
	ManagedProfileName   string
	Connections          []ConnectionItem
	Conflicts            []ConflictItem
	Syncing              bool
	LastSyncError        string
	Disabled             bool
}

// Props binds callbacks for EventKit authorization, sync, and conflict resolution.
type Props struct {
	Model              Model
	Sound              *components.AudioService
	OnRequestAuth      func(kind string)
	OnOpenPrivacy      func()
	OnToggleManaged    func(enabled bool)
	OnToggleConnection func(id string, enabled bool)
	OnSyncNow          func()
	OnResolveConflict  func(conflictID, choice string) // "local" | "remote"
}

// View renders the Beautiful UI Native Sync Panel.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "nativesync"
	}

	root := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space3).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		// Header + Sync Now button.
		ui.Row(c.Key(key+"-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Column(c.Key(key+"-title")).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, "Apple 日历与提醒事项双向同步").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(p.Text)
				ui.Text(c, "通过 macOS EventKit 保持本地规划与系统日历同步").FontSize(theme.FontCaption).TextColor(p.Muted)
			})
			components.Button(c, components.ButtonOptions{
				Key:       key + "-sync-now",
				Label:     "立即同步",
				AriaLabel: "立即执行 EventKit 同步",
				Variant:   components.VariantPrimary,
				Size:      components.SizeCompact,
				Busy:      m.Syncing,
				Disabled:  m.Disabled || m.Syncing,
				Sound:     props.Sound,
				OnClick: func() {
					if props.OnSyncNow != nil {
						props.OnSyncNow()
					}
				},
			})
		})

		if m.LastSyncError != "" {
			ui.Row(c.Key(key+"-err")).FillWidth().Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).
				Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).Children(func() {
				ui.Text(c, m.LastSyncError).FontSize(theme.FontCaption).TextColor(p.Danger)
			})
		}

		// Permissions status row.
		ui.Row(c.Key(key+"-auth")).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			renderAuthChip(c, key+"-cal", "日历权限", m.CalendarAuth, m.Disabled, props.Sound, func() {
				if props.OnRequestAuth != nil {
					props.OnRequestAuth("calendar")
				}
			})
			renderAuthChip(c, key+"-rem", "提醒事项权限", m.RemindersAuth, m.Disabled, props.Sound, func() {
				if props.OnRequestAuth != nil {
					props.OnRequestAuth("reminders")
				}
			})
			if props.OnOpenPrivacy != nil && (m.CalendarAuth == AuthDenied || m.RemindersAuth == AuthDenied) {
				components.Button(c, components.ButtonOptions{
					Key:      key + "-privacy",
					Label:    "打开系统隐私设置",
					Variant:  components.VariantSoft,
					Size:     components.SizeCompact,
					Disabled: m.Disabled,
					Sound:    props.Sound,
					OnClick:  props.OnOpenPrivacy,
				})
			}
		})

		// Managed Sync Profile toggle.
		ui.Row(c.Key(key+"-managed")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).
			Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).Background(p.Inset).Children(func() {
			ui.Column(c.Key(key+"-m-info")).Gap(theme.SpaceHalf).Children(func() {
				profileName := m.ManagedProfileName
				if profileName == "" {
					profileName = "Sable 托管日历"
				}
				ui.Text(c, profileName).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				ui.Text(c, "将 Sable 任务与日程双向同步到专用系统列表").FontSize(theme.FontCaption).TextColor(p.Muted)
			})
			enabled := m.ManagedSyncEnabled
			components.Switch(c, &enabled, components.SwitchOptions{
				Key:       key + "-managed-sw",
				Label: "开启托管双向同步",
				Disabled:  m.Disabled,
				Sound:     props.Sound,
				OnChange: func(next bool) {
					if props.OnToggleManaged != nil {
						props.OnToggleManaged(next)
					}
				},
			})
		})

		// External Native Connections.
		if len(m.Connections) > 0 {
			ui.Text(c, "外部系统日历与列表").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
			ui.Column(c.Key(key+"-conns")).FillWidth().Gap(theme.Space1).Children(func() {
				for _, conn := range m.Connections {
					conn := conn
					ck := key + "-conn-" + conn.ID
					ui.Row(c.Key(ck)).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).
						Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Radius(theme.RadiusControl).Background(p.Inset).Children(func() {
						ui.Column(c.Key(ck+"-meta")).Gap(theme.SpaceHalf).Children(func() {
							ui.Text(c, conn.Name).FontSize(theme.FontSecondary).TextColor(p.Text)
							if conn.LastSynced != "" {
								ui.Text(c, "上次同步："+conn.LastSynced).FontSize(theme.FontCaption).TextColor(p.Muted)
							}
						})
						en := conn.Enabled
						components.Switch(c, &en, components.SwitchOptions{
							Key:       ck + "-sw",
							Label: "同步 " + conn.Name,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnChange: func(next bool) {
								if props.OnToggleConnection != nil {
									props.OnToggleConnection(conn.ID, next)
								}
							},
						})
					})
				}
			})
		}

		// Inline Conflict Resolution cards.
		if len(m.Conflicts) > 0 {
			ui.Text(c, "待解决同步冲突").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Warning)
			ui.Column(c.Key(key+"-conflicts")).FillWidth().Gap(theme.Space2).Children(func() {
				for _, cf := range m.Conflicts {
					cf := cf
					fk := key + "-cf-" + cf.ID
					ui.Column(c.Key(fk)).FillWidth().Gap(theme.Space1).
						Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).
						Background(p.WarningTint).Border(theme.BorderHairline, p.WarningBorder).Children(func() {
						ui.Text(c, cf.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(p.Text)
						if cf.LocalSummary != "" {
							ui.Text(c, "本地："+cf.LocalSummary).FontSize(theme.FontCaption).TextColor(p.Muted)
						}
						if cf.RemoteSummary != "" {
							ui.Text(c, "Apple："+cf.RemoteSummary).FontSize(theme.FontCaption).TextColor(p.Muted)
						}
						ui.Row(c.Key(fk+"-acts")).Gap(theme.Space1).Children(func() {
							components.Button(c, components.ButtonOptions{
								Key:       fk + "-local",
								Label:     "保留本地",
								AriaLabel: "保留本地版本 " + cf.Title,
								Variant:   components.VariantPrimary,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick: func() {
									if props.OnResolveConflict != nil {
										props.OnResolveConflict(cf.ID, "local")
									}
								},
							})
							components.Button(c, components.ButtonOptions{
								Key:       fk + "-remote",
								Label:     "采用 Apple 版本",
								AriaLabel: "采用远端版本 " + cf.Title,
								Variant:   components.VariantNeutral,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick: func() {
									if props.OnResolveConflict != nil {
										props.OnResolveConflict(cf.ID, "remote")
									}
								},
							})
						})
					})
				}
			})
		}
	})
	return root
}

func renderAuthChip(c *ui.Context, key, label string, status AuthStatus, disabled bool, sound *components.AudioService, onRequest func()) {
	variant := components.BadgeNeutral
	text := label + "：未授权"
	switch status {
	case AuthAuthorized:
		variant = components.BadgeSuccess
		text = label + "：已授权"
	case AuthDenied:
		variant = components.BadgeDanger
		text = label + "：已拒绝"
	case AuthUnsupported:
		text = label + "：不可用"
	}
	ui.Row(c.Key(key)).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
		components.Badge(c, components.BadgeOptions{Text: text, Variant: variant, Pill: true})
		if status == AuthNotDetermined {
			components.Button(c, components.ButtonOptions{
				Key:       key + "-req",
				Label:     "授权",
				AriaLabel: "请求" + label,
				Variant:   components.VariantSoft,
				Size:      components.SizeCompact,
				Disabled:  disabled,
				Sound:     sound,
				OnClick:   onRequest,
			})
		}
	})
}
