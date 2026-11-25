// Package uimotion forwards the original UI motion API to components/motion.
package uimotion

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/motion"
)

func ColorFade(c *ui.Context, el ui.Element, key string, target ui.Color) ui.Color {
	return motion.ColorFade(c, el, key, target)
}

func Rotation(c *ui.Context, el ui.Element, key string, target float32) float32 {
	return motion.Rotation(c, el, key, target)
}

func DialogEntrance(c *ui.Context, panel ui.Element, offset float32) {
	motion.DialogEntrance(c, panel, offset)
}

func PopupEntrance(c *ui.Context, panel ui.Element, offset float32) {
	motion.PopupEntrance(c, panel, offset)
}

func IconEntrance(c *ui.Context, icon ui.Element) { motion.IconEntrance(c, icon) }
