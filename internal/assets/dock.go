package assets

import "sync"

var dockBaseOnce sync.Once
var dockBasePNG []byte

// DockIcon returns the resting Apple-HIG-proportioned (824/1024 squircle grid) PNG icon for macOS Dock.
func DockIcon() []byte {
	dockBaseOnce.Do(func() {
		data, err := files.ReadFile("brand/vortex_dock.png")
		if err != nil {
			panic(err)
		}
		dockBasePNG = data
	})
	return dockBasePNG
}
