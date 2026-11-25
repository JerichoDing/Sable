package app

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
)

func (a *App) listRowsSkeleton(c *ui.Context, count int) {
	components.ListRowsSkeleton(c, "rows-skeleton", count)
}
