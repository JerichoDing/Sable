// Package components is the page-facing foundation of Sable’s native design system.
// The individual component packages own rendering; these typed adapters share their options, methods and behavior.
package components

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components/audio"
	"sable/internal/components/button"
	"sable/internal/components/code"
	"sable/internal/components/feedback"
	"sable/internal/components/form"
	"sable/internal/components/input"
	"sable/internal/components/list"
	"sable/internal/components/motion"
	"sable/internal/components/overlay"
	"sable/internal/components/selection"
	"sable/internal/components/surface"
	"sable/internal/components/typography"
	"sable/internal/theme"
)

// Audio
type (
	AudioEvent   = audio.Event
	AudioPlayer  = audio.Player
	AudioOptions = audio.Options
	AudioService = audio.Service
	NativePlayer = audio.NativePlayer
)

const (
	EventPress   = audio.EventPress
	EventTick    = audio.EventTick
	EventRelease = audio.EventRelease
	EventPage    = audio.EventPage
	EventPulse   = audio.EventPulse
)

func NewAudio(player AudioPlayer, opts AudioOptions) *AudioService { return audio.New(player, opts) }

func BindAudio(s *AudioService) { audio.Bind(s) }

func EmitAudio(explicit *AudioService, event AudioEvent) { audio.Emit(explicit, event) }

func NewNativePlayer() *NativePlayer { return audio.NewNativePlayer() }

// Button
type (
	ButtonVariant     = button.Variant
	ButtonSize        = button.Size
	ButtonOptions     = button.Options
	IconButtonOptions = button.IconButtonOptions
)

const (
	VariantNeutral   = button.VariantNeutral
	VariantPrimary   = button.VariantPrimary
	VariantSecondary = button.VariantSecondary
	VariantSoft      = button.VariantSoft
	VariantGhost     = button.VariantGhost
	VariantDanger    = button.VariantDanger
	SizeDefault      = button.SizeDefault
	SizeCompact      = button.SizeCompact
	SizePill         = button.SizePill
)

func Button(c *ui.Context, opts ButtonOptions) ui.Element { return button.Button(c, opts) }

func IconButton(c *ui.Context, opts IconButtonOptions) ui.Element { return button.IconButton(c, opts) }

// Code
type (
	CodeOptions = code.CodeOptions
	DiffKind    = code.DiffKind
	DiffLine    = code.DiffLine
	DiffOptions = code.DiffOptions
)

const (
	DefaultCodeMaxLines = code.DefaultMaxLines
	DiffContext         = code.DiffContext
	DiffAdd             = code.DiffAdd
	DiffDel             = code.DiffDel
	DiffHunk            = code.DiffHunk
)

func CodeView(c *ui.Context, opts CodeOptions) ui.Element { return code.CodeView(c, opts) }

func ParseUnifiedDiff(raw string) (lines []DiffLine, additions int, deletions int) {
	return code.ParseUnifiedDiff(raw)
}

func DiffView(c *ui.Context, opts DiffOptions) ui.Element { return code.DiffView(c, opts) }

// Feedback
type (
	PixelVariant       = feedback.PixelVariant
	PixelLoaderOptions = feedback.PixelLoaderOptions
	ProgressOptions    = feedback.ProgressOptions
	StatusPulseOptions = feedback.StatusPulseOptions
	SignalMeterOptions = feedback.SignalMeterOptions
)

const (
	PixelDrive = feedback.PixelDrive
	PixelDots  = feedback.PixelDots
	PixelOrbit = feedback.PixelOrbit
)

func PixelLoader(c *ui.Context, opts PixelLoaderOptions) ui.Element {
	return feedback.PixelLoader(c, opts)
}

func Spinner(c *ui.Context, size float32, active bool, color ui.Color) ui.Element {
	return feedback.Spinner(c, size, active, color)
}

func Progress(c *ui.Context, opts ProgressOptions) ui.Element { return feedback.Progress(c, opts) }

func Skeleton(c *ui.Context, width, height, radius float32) ui.Element {
	return feedback.Skeleton(c, width, height, radius)
}

func ListRowsSkeleton(c *ui.Context, key string, count int) ui.Element {
	return feedback.ListRowsSkeleton(c, key, count)
}

func StatusPulseDot(c *ui.Context, opts StatusPulseOptions) ui.Element {
	return feedback.StatusPulseDot(c, opts)
}

func EqualizerBars(c *ui.Context, active bool, color ui.Color) ui.Element {
	return feedback.EqualizerBars(c, active, color)
}

func StreamCaret(c *ui.Context, active bool, color ui.Color) ui.Element {
	return feedback.StreamCaret(c, active, color)
}

func SignalMeter(c *ui.Context, opts SignalMeterOptions) ui.Element {
	return feedback.SignalMeter(c, opts)
}

// Form
type (
	FormCardOptions    = form.CardOptions
	FormFieldOptions   = form.FieldOptions
	FormRowOptions     = form.RowOptions
	InputActionOptions = form.InputActionOptions
)

func FormCard(c *ui.Context, opts FormCardOptions, body func()) ui.Element {
	return form.Card(c, opts, body)
}

func FormField(c *ui.Context, opts FormFieldOptions, control func()) ui.Element {
	return form.Field(c, opts, control)
}

func FormRow(c *ui.Context, opts FormRowOptions, control func()) ui.Element {
	return form.Row(c, opts, control)
}

func FormGrid2(c *ui.Context, key string, cells ...func()) ui.Element {
	return form.Grid2(c, key, cells...)
}

func InputWithAction(c *ui.Context, value *string, opts InputActionOptions) ui.Element {
	return form.InputWithAction(c, value, opts)
}

// Input
type (
	TextFieldOptions = input.FieldOptions
	SliderOptions    = input.SliderOptions
	NumericOptions   = input.NumericOptions
	SelectOption     = input.SelectOption
	SelectOptions    = input.SelectOptions
)

func AutoFocusOnce(el ui.Element) ui.Element { return input.AutoFocusOnce(el) }

func ProtectIMEEscape(el ui.Element) { input.ProtectIMEEscape(el) }

func StyleInputSurface(c *ui.Context, el ui.Element, disabled bool) {
	input.StyleInputSurface(c, el, disabled)
}

func TextInput(c *ui.Context, value *string, opts TextFieldOptions) ui.Element {
	return input.TextInput(c, value, opts)
}

func TextField(c *ui.Context, value *string, opts TextFieldOptions) ui.Element {
	return input.TextField(c, value, opts)
}

func TextArea(c *ui.Context, value *string, opts TextFieldOptions) ui.Element {
	return input.TextArea(c, value, opts)
}

func Slider(c *ui.Context, value *float64, opts SliderOptions) ui.Element {
	return input.Slider(c, value, opts)
}

func NumericInput(c *ui.Context, value *float64, opts NumericOptions) ui.Element {
	return input.NumericInput(c, value, opts)
}

func Select(c *ui.Context, value *string, opts SelectOptions) ui.Element {
	return input.Select(c, value, opts)
}

// List
type (
	ListRowOptions    = list.RowOptions
	DisclosureOptions = list.DisclosureOptions
	ScrollOptions     = list.ScrollOptions
)

func ListRow(c *ui.Context, opts ListRowOptions) ui.Element { return list.ListRow(c, opts) }

func Disclosure(c *ui.Context, expanded *bool, opts DisclosureOptions, body func()) ui.Element {
	return list.Disclosure(c, expanded, opts, body)
}

func ScrollArea(c *ui.Context, state *ui.ScrollState, opts ScrollOptions, content func()) ui.Element {
	return list.ScrollArea(c, state, opts, content)
}

// Motion
type (
	CopyFeedback = motion.CopyFeedback
	GlideTrack   = motion.GlideTrack
)

func ColorFade(c *ui.Context, el ui.Element, key string, target ui.Color) ui.Color {
	return motion.ColorFade(c, el, key, target)
}

func Rotation(c *ui.Context, el ui.Element, key string, target float32) float32 {
	return motion.Rotation(c, el, key, target)
}

func EdgeShown(c *ui.Context, el ui.Element, shown bool) float32 {
	return motion.EdgeShown(c, el, shown)
}

func PopupEntrance(c *ui.Context, panel ui.Element, offsetY float32) {
	motion.PopupEntrance(c, panel, offsetY)
}

func DialogEntrance(c *ui.Context, panel ui.Element, offsetY float32) {
	motion.DialogEntrance(c, panel, offsetY)
}

func IconEntrance(c *ui.Context, icon ui.Element) { motion.IconEntrance(c, icon) }

// Overlay
type (
	PopoverOptions        = overlay.PopoverOptions
	DropdownButtonOptions = overlay.DropdownButtonOptions
	MenuItemOptions       = overlay.MenuItemOptions
	DialogOptions         = overlay.DialogOptions
	ModalOptions          = overlay.ModalOptions
	ConfirmDialogOptions  = overlay.ConfirmDialogOptions
)

func StylePopoverPanel(c *ui.Context, panel ui.Element, offsetY float32) ui.Element {
	return overlay.StylePopoverPanel(c, panel, offsetY)
}

func Popover(c *ui.Context, anchor ui.Element, open *bool, opts PopoverOptions, body func(panel ui.Element)) {
	overlay.Popover(c, anchor, open, opts, body)
}

func DropdownButton(c *ui.Context, open *bool, opts DropdownButtonOptions, menuBody func(panel ui.Element)) ui.Element {
	return overlay.DropdownButton(c, open, opts, menuBody)
}

func MenuSection(c *ui.Context, title string) ui.Element { return overlay.MenuSection(c, title) }

func MenuDivider(c *ui.Context) ui.Element { return overlay.MenuDivider(c) }

func MenuItem(c *ui.Context, opts MenuItemOptions) ui.Element { return overlay.MenuItem(c, opts) }

func MenuChoiceItem(c *ui.Context, key, label string, selected, multi bool, dotColor ui.Color, sound *AudioService, onClick func()) ui.Element {
	return overlay.MenuChoiceItem(c, key, label, selected, multi, dotColor, sound, onClick)
}

func Dialog(c *ui.Context, open *bool, opts DialogOptions, body func()) {
	overlay.Dialog(c, open, opts, body)
}

func Modal(c *ui.Context, open *bool, opts ModalOptions, body func()) {
	overlay.Modal(c, open, opts, body)
}

func ConfirmDialog(c *ui.Context, open *bool, opts ConfirmDialogOptions) {
	overlay.ConfirmDialog(c, open, opts)
}

func TooltipBox(c *ui.Context, title, detail string) ui.Element {
	return overlay.TooltipBox(c, title, detail)
}

// Selection
type (
	TabItem           = selection.TabItem
	TabsOptions       = selection.TabsOptions
	SegmentMotion     = selection.SegmentMotion
	SegmentedOptions  = selection.SegmentedOptions
	SwitchOptions     = selection.SwitchOptions
	CheckboxOptions   = selection.CheckboxOptions
	RadioStyle        = selection.RadioStyle
	RadioOption       = selection.RadioOption
	RadioGroupOptions = selection.RadioGroupOptions
	RadioTilesOptions = selection.RadioTilesOptions
)

const (
	RadioStyleCard = selection.RadioStyleCard
	RadioStyleRow  = selection.RadioStyleRow
)

func Tabs(c *ui.Context, opts TabsOptions) ui.Element { return selection.Tabs(c, opts) }

func Segmented(c *ui.Context, selected *int, opts SegmentedOptions) bool {
	return selection.Segmented(c, selected, opts)
}

func Switch(c *ui.Context, checked *bool, opts SwitchOptions) ui.Element {
	return selection.Switch(c, checked, opts)
}

func Checkbox(c *ui.Context, checked *bool, opts CheckboxOptions) ui.Element {
	return selection.Checkbox(c, checked, opts)
}

func RadioGroup(c *ui.Context, value *string, opts RadioGroupOptions) ui.Element {
	return selection.RadioGroup(c, value, opts)
}

func RadioTiles(c *ui.Context, value *string, opts RadioTilesOptions) ui.Element {
	return selection.RadioTiles(c, value, opts)
}

// Surface
type (
	SurfaceTone       = surface.Tone
	Elevation         = surface.Elevation
	SurfaceOptions    = surface.Options
	CardHeaderOptions = surface.CardHeaderOptions
)

const (
	SurfaceToneCard          = surface.ToneCard
	SurfaceTonePage          = surface.TonePage
	SurfaceToneCanvas        = surface.ToneCanvas
	SurfaceToneInset         = surface.ToneInset
	SurfaceToneField         = surface.ToneField
	SurfaceTonePopover       = surface.TonePopover
	SurfaceToneAccentTint    = surface.ToneAccentTint
	SurfaceToneSecondaryTint = surface.ToneSecondaryTint
	ElevationFlat            = surface.ElevationFlat
	ElevationHairline        = surface.ElevationHairline
	ElevationButton          = surface.ElevationButton
	ElevationCard            = surface.ElevationCard
	ElevationRaised          = surface.ElevationRaised
	ElevationOverlay         = surface.ElevationOverlay
)

func SurfaceFill(p theme.Palette, tone SurfaceTone) ui.Color { return surface.Fill(p, tone) }

func ApplyElevation(el ui.Element, p theme.Palette, elev Elevation) ui.Element {
	return surface.ApplyElevation(el, p, elev)
}

func Box(c *ui.Context, opts SurfaceOptions, children func()) ui.Element {
	return surface.Box(c, opts, children)
}

func Card(c *ui.Context, key string, children func()) ui.Element {
	return surface.Card(c, key, children)
}

func Stage(c *ui.Context, key string, children func()) ui.Element {
	return surface.Stage(c, key, children)
}

func Inset(c *ui.Context, key string, children func()) ui.Element {
	return surface.Inset(c, key, children)
}

func CardHeader(c *ui.Context, opts CardHeaderOptions) ui.Element { return surface.CardHeader(c, opts) }

func CardFooter(c *ui.Context, key string, children func()) ui.Element {
	return surface.CardFooter(c, key, children)
}

func Divider(c *ui.Context, vertical bool) ui.Element { return surface.Divider(c, vertical) }

func DashedDivider(c *ui.Context, vertical bool) ui.Element {
	return surface.DashedDivider(c, vertical)
}

func ScrollEdge(c *ui.Context, key string, height float32, shown bool) ui.Element {
	return surface.ScrollEdge(c, key, height, shown)
}

// Typography
type (
	TextRole           = typography.Role
	TextTone           = typography.Tone
	BadgeVariant       = typography.BadgeVariant
	BadgeOptions       = typography.BadgeOptions
	StatusTagOptions   = typography.StatusTagOptions
	AvatarItem         = typography.AvatarItem
	AvatarStackOptions = typography.AvatarStackOptions
	EntityChipOptions  = typography.EntityChipOptions
	ChipOptions        = typography.ChipOptions
)

const (
	RoleBody            = typography.RoleBody
	RoleSecondary       = typography.RoleSecondary
	RoleCaption         = typography.RoleCaption
	RoleTitle           = typography.RoleTitle
	RoleSection         = typography.RoleSection
	RoleDisplay         = typography.RoleDisplay
	RoleHeading         = typography.RoleHeading
	RoleMono            = typography.RoleMono
	TextToneDefault     = typography.ToneDefault
	TextToneMuted       = typography.ToneMuted
	TextToneAccent      = typography.ToneAccent
	TextToneSecondary   = typography.ToneSecondary
	TextToneSuccess     = typography.ToneSuccess
	TextToneWarning     = typography.ToneWarning
	TextToneDanger      = typography.ToneDanger
	TextToneOnAccent    = typography.ToneOnAccent
	TextToneOnSecondary = typography.ToneOnSecondary
	BadgeNeutral        = typography.BadgeNeutral
	BadgeAccent         = typography.BadgeAccent
	BadgeSecondary      = typography.BadgeSecondary
	BadgeSuccess        = typography.BadgeSuccess
	BadgeWarning        = typography.BadgeWarning
	BadgeDanger         = typography.BadgeDanger
)

func Ink(p theme.Palette, tone TextTone) ui.Color { return typography.Ink(p, tone) }

func Text(c *ui.Context, value string, role TextRole, tone TextTone) ui.Element {
	return typography.Text(c, value, role, tone)
}

func Icon(c *ui.Context, svg *ui.SVG, size float32, tone TextTone) ui.Element {
	return typography.Icon(c, svg, size, tone)
}

func Badge(c *ui.Context, opts BadgeOptions) ui.Element { return typography.Badge(c, opts) }

func StatusTag(c *ui.Context, opts StatusTagOptions) ui.Element { return typography.StatusTag(c, opts) }

func Kbd(c *ui.Context, keys ...string) ui.Element { return typography.Kbd(c, keys...) }

func AvatarStack(c *ui.Context, opts AvatarStackOptions) ui.Element {
	return typography.AvatarStack(c, opts)
}

func SectionHeader(c *ui.Context, index, title, subtitle string) ui.Element {
	return typography.SectionHeader(c, index, title, subtitle)
}

func EntityChip(c *ui.Context, opts EntityChipOptions) ui.Element {
	return typography.EntityChip(c, opts)
}

func ValuePill(c *ui.Context, text string, variant BadgeVariant) ui.Element {
	return typography.ValuePill(c, text, variant)
}

func Chip(c *ui.Context, opts ChipOptions) ui.Element { return typography.Chip(c, opts) }
