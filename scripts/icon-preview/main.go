// Render the production icon catalog at native control sizes without a window.
// Usage: go run ./scripts/icon-preview /tmp/pilot-icons
package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

type entry struct {
	name  string
	glyph *ui.SVG
}

var catalog = []entry{
	{"设置", icons.Gear}, {"会话", icons.Side}, {"文件", icons.Folder}, {"助手", icons.Agent},
	{"记忆", icons.Memory}, {"回顾", icons.Clock}, {"规划", icons.Calendar}, {"渠道", icons.Plug},
	{"浏览器", icons.Globe}, {"终端", icons.Terminal}, {"搜索", icons.Search}, {"侧栏", icons.Sidebar},
	{"新建", icons.Plus}, {"更多", icons.Dots}, {"关闭", icons.Close}, {"选中", icons.Check},
	{"附件", icons.Paperclip}, {"图片", icons.Image}, {"引用", icons.Mention}, {"粘贴", icons.Paste},
	{"发送", icons.ArrowUp}, {"停止", icons.Stop}, {"重发", icons.Refresh}, {"改动", icons.Branch},
	{"删除", icons.Trash}, {"高级", icons.Sliders}, {"信息", icons.Info}, {"数据", icons.Database},
	{"返回", icons.ArrowLeft}, {"前进", icons.ArrowRight}, {"下拉", icons.ChevronDown}, {"提示", icons.Lightbulb},
}

func main() {
	if len(os.Args) != 2 {
		panic("usage: go run ./scripts/icon-preview OUTPUT_DIRECTORY")
	}
	if err := os.MkdirAll(os.Args[1], 0755); err != nil {
		panic(err)
	}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(func(c *ui.Context) {
			p := theme.PaletteFor(c.Theme())
			// Fixed gallery geometry is a presentation fixture, not production tokens.
			ui.Column(c).Fill().Padding(theme.Space6).Gap(theme.Space4).Background(p.Bg).Children(func() {
				ui.Text(c, "Sable · DS-Bot 图标对齐").FontSize(theme.FontSection).FontWeight(theme.WeightLabel).TextColor(p.Text)
				ui.Text(c, "共享 SVG · 20 格线稿 · 14 / 16 / 17 DIP 实际尺寸").FontSize(theme.FontSecondary).TextColor(p.Muted)
				for start := 0; start < len(catalog); start += 8 {
					ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
						for _, e := range catalog[start:min(start+8, len(catalog))] {
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Height(88).Radius(theme.RadiusCard).Background(p.Sidebar).Center().Gap(theme.Space3).Children(func() {
								ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
									for _, size := range []float32{theme.IconSmall, theme.IconBody, theme.IconNav} {
										ui.Icon(c, e.glyph).Size(size, size).TextColor(p.Text)
									}
								})
								ui.Text(c, e.name).FontSize(theme.FontSecondary).TextColor(p.Muted)
							})
						}
					})
				}
			})
		}, 880, 500)
		tt.SetDark(dark)
		tt.Frame()
		path := filepath.Join(os.Args[1], fmt.Sprintf("icons-%v.png", dark))
		f, err := os.Create(path)
		if err != nil {
			panic(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			panic(err)
		}
		if err = f.Close(); err != nil {
			panic(err)
		}
		fmt.Println(path)
	}
}
