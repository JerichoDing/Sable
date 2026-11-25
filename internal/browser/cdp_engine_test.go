package browser

import (
	"context"
	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/workspace"
)

// New is the legacy CDP test harness. The application must use NewWithFactory
// with a NativeEngine: there is deliberately no native-to-Chrome fallback.
func New(headless bool, workbench *workspace.Workbench) *Service {
	return NewWithFactory(func(ctx context.Context) (Engine, error) {
		b, err := cdp.LaunchContext(ctx, headless)
		if err != nil {
			return nil, err
		}
		return cdpEngine{b}, nil
	}, workbench)
}

type cdpEngine struct{ *cdp.Browser }

func (b cdpEngine) NewTabContext(ctx context.Context) (Tab, error) {
	return b.Browser.NewTabContext(ctx)
}
func (b cdpEngine) Tabs() []Tab {
	out := []Tab{}
	for _, t := range b.Browser.Tabs() {
		out = append(out, t)
	}
	return out
}
