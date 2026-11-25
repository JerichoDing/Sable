package uimotion

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/motion"
)

// CopyFeedback retains the original context-based Active method. The embedded
// component owns the deadline; Mark, Trigger and ActiveIn are promoted unchanged.
type CopyFeedback struct{ motion.CopyFeedback }

func (f *CopyFeedback) Active(c *ui.Context) bool { return f.ActiveIn(c) }
