// Package assets owns Pilot's embedded brand artwork and native image views.
package assets

import (
	"embed"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed models bots brand tray
var files embed.FS

var bitmaps sync.Map

// bitmap decodes each immutable asset once, including when views share it.
func bitmap(path string) *ui.Bitmap {
	load, _ := bitmaps.LoadOrStore(path, sync.OnceValue(func() *ui.Bitmap {
		data, err := files.ReadFile(path)
		if err != nil {
			panic(fmt.Errorf("embedded Pilot asset %s: %w", path, err))
		}
		img, err := ui.DecodeBitmap(data)
		if err != nil {
			panic(fmt.Errorf("decode Pilot asset %s: %w", path, err))
		}
		return img
	}))
	return load.(func() *ui.Bitmap)()
}

// Images are decorative beside an existing accessible name. State matrix:
// default/light/dark = original artwork (never tinted); hover/press/focus/
// selected/disabled = owned by the parent control. Embedded files have no
// network/loading state; unknown identities use the bundled default artwork.
func view(c *ui.Context, path string, size float32) ui.Element {
	return ui.Image(c, bitmap(path)).Size(size, size).Fit(ui.Contain).Shrink(0)
}

func Brand(c *ui.Context, size float32) ui.Element {
	return Vortex(c, VortexOptions{Size: size})
}

func Model(c *ui.Context, id, provider string, size float32) ui.Element {
	return view(c, modelPath(id, provider, c.Theme().Dark), size)
}

func Provider(c *ui.Context, provider, baseURL string, size float32) ui.Element {
	return view(c, providerPath(provider, baseURL, c.Theme().Dark), size)
}

// Platform keeps the imported bot logos available to native integration views.
func Platform(c *ui.Context, platform string, size float32) ui.Element {
	path := "models/default.png"
	switch platform {
	case "feishu", "lark":
		path = "bots/feishu.png"
	case "wechat":
		path = "bots/wechat.png"
	case "dingding", "dingtalk":
		path = "bots/dingding.png"
	}
	return view(c, path, size)
}

// TrayIcon uses the original Retina template on macOS, and the colored mark
// on other platforms where a black template can disappear against a dark tray.
func TrayIcon(template bool) []byte {
	path := "models/pilot.png"
	if template {
		path = "tray/iconTemplate@2x.png"
	}
	data, err := files.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}
