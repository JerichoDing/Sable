// Package finetune implements the Beautiful UI Fine-tune Card business
// component: compact property inspector with layout mode switcher, numeric
// stepping fields, opacity slider, optional type selector, validation, and
// explicit Cancel/Apply actions.
//
// In production this component must only be mounted when real editable
// properties exist; otherwise it ships as a documented, tested component and
// fixture contract.
package finetune

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/theme"
)

// LayoutMode selects the element arrangement option.
type LayoutMode int

const (
	LayoutRow LayoutMode = iota
	LayoutColumn
	LayoutGrid
)

// Values holds the caller-owned editable property values.
type Values struct {
	Layout  LayoutMode
	Width   float64
	Height  float64
	Radius  float64
	Opacity float64 // 0..100
	Kind    string
}

// Model holds metadata and bounds for Fine-tune Card.
type Model struct {
	Key         string
	Title       string
	KindOptions []components.SelectOption
	MinSize     float64
	MaxSize     float64
	MaxRadius   float64
	Disabled    bool
	Busy        bool
	ErrorText   string
	Dirty       bool
}

// Props binds controlled Values and Cancel/Apply callbacks.
type Props struct {
	Model    Model
	Values   *Values
	Sound    *components.AudioService
	OnChange func(v Values)
	OnCancel func()
	OnApply  func(v Values)
}

// View renders the Beautiful UI Fine-tune Card assembled from form.Card,
// form.Field, form.Grid2, selection.Segmented, input.NumericInput, input.Slider
// and input.Select.
func View(c *ui.Context, props Props) ui.Element {
	m := props.Model
	if props.Values == nil {
		return ui.Box(c)
	}
	title := m.Title
	if title == "" {
		title = "精细参数调节"
	}
	minSz := m.MinSize
	if minSz <= 0 {
		minSz = 16
	}
	maxSz := m.MaxSize
	if maxSz <= minSz {
		maxSz = 1200
	}
	maxRad := m.MaxRadius
	if maxRad <= 0 {
		maxRad = 64
	}
	v := props.Values
	notify := func() {
		if props.OnChange != nil {
			props.OnChange(*v)
		}
	}

	statusLbl := "参数微调"
	if m.Dirty {
		statusLbl = "已修改"
	}

	var submitFn func()
	if props.OnApply != nil {
		submitFn = func() { props.OnApply(*v) }
	}

	return components.FormCard(c, components.FormCardOptions{
		Key:          m.Key,
		Title:        title,
		StatusLabel:  statusLbl,
		StatusEdited: m.Dirty,
		Dirty:        m.Dirty,
		Busy:         m.Busy,
		Disabled:     m.Disabled,
		ErrorText:    m.ErrorText,
		SubmitLabel:  "应用更改",
		CancelLabel:  "取消",
		Sound:        props.Sound,
		OnCancel:     props.OnCancel,
		OnSubmit:     submitFn,
		FooterLeft: func() {
			if len(m.KindOptions) > 0 {
				components.Select(c, &v.Kind, components.SelectOptions{
					Key:       "ft-kind-sel",
					Label:     "组件类型",
					MenuWidth: 150,
					Options:   m.KindOptions,
					Disabled:  m.Disabled || m.Busy,
					Sound:     props.Sound,
					OnChange:  func(string) { notify() },
				})
			}
		},
	}, func() {
		// Layout mode segmented control.
		components.FormField(c, components.FormFieldOptions{
			Key:   "ft-layout",
			Label: "布局方式",
		}, func() {
			idx := int(v.Layout)
			if components.Segmented(c, &idx, components.SegmentedOptions{
				Key:      "ft-seg",
				Labels:   []string{"横向", "纵向", "网格"},
				Disabled: m.Disabled || m.Busy,
				Sound:    props.Sound,
			}) {
				v.Layout = LayoutMode(idx)
				notify()
			}
		})

		// 2-column compact numeric property grid (W / H / R / Opacity).
		components.FormGrid2(c, "ft-dims",
			func() {
				components.NumericInput(c, &v.Width, components.NumericOptions{
					Key: "ft-w", Label: "W", Aria: "宽度", Unit: "px",
					Min: minSz, Max: maxSz, Step: 4, Disabled: m.Disabled || m.Busy,
					Sound: props.Sound, OnChange: func(float64) { notify() },
				})
			},
			func() {
				components.NumericInput(c, &v.Height, components.NumericOptions{
					Key: "ft-h", Label: "H", Aria: "高度", Unit: "px",
					Min: minSz, Max: maxSz, Step: 4, Disabled: m.Disabled || m.Busy,
					Sound: props.Sound, OnChange: func(float64) { notify() },
				})
			},
			func() {
				components.NumericInput(c, &v.Radius, components.NumericOptions{
					Key: "ft-r", Label: "R", Aria: "圆角", Unit: "px",
					Min: 0, Max: maxRad, Step: 2, Disabled: m.Disabled || m.Busy,
					Sound: props.Sound, OnChange: func(float64) { notify() },
				})
			},
			func() {
				components.FormField(c, components.FormFieldOptions{
					Key:   "ft-opacity",
					Label: "不透明度",
					Hint:  fmt.Sprintf("%d%%", int(v.Opacity)),
				}, func() {
					components.Slider(c, &v.Opacity, components.SliderOptions{
						Key: "ft-op-sld", Label: "不透明度", Min: 0, Max: 100, Step: 5,
						Width: theme.SettingsSliderWidth, Disabled: m.Disabled || m.Busy,
						OnChange: func(float64) { notify() },
					})
				})
			},
		)
	})
}
