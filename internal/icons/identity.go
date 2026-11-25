package icons

import "github.com/egoist/mygo/ui"

// Original role/status silhouettes retain their established 24-unit artwork.
// They are intentionally distinct in monochrome; badges are not team data.
const (
	BotFacePaths     = `<path d="M12 3v3M10 3h4M3 11v5M21 11v5"/><rect x="5" y="6" width="14" height="14" rx="4"/><path d="M8 11h2M14 11h2M9 16h6"/>`
	BotMainPaths     = `<path d="M12 3l4 4-4 4-4-4zM12 11v4M5 15h14M5 15v5M12 15v5M19 15v5"/>`
	BotAdminPaths    = `<path d="M12 3l8 3v6c0 5-8 9-8 9s-8-4-8-9V6zM8 12l3 3 5-6"/>`
	BotRunningPaths  = `<circle cx="12" cy="12" r="9"/><path d="M10 7l7 5-7 5z"/>`
	BotWaitingPaths  = `<path d="M6 3h12M6 21h12M7 3v4l10 10v4M17 3v4L7 17v4"/>`
	BotFailedPaths   = `<path d="M12 2l10 10-10 10L2 12zM12 7v6M12 17v.2"/>`
	BotOfflinePaths  = `<path d="M8 4a9 9 0 0 1 12 12M16 20A9 9 0 0 1 4 8M3 3l18 18M12 3v5"/>`
	BotSelectedPaths = `<path d="M5 12l4 4L19 6"/>`
)

func identity(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	BotFace     = identity(BotFacePaths)
	BotMain     = identity(BotMainPaths)
	BotAdmin    = identity(BotAdminPaths)
	BotRunning  = identity(BotRunningPaths)
	BotWaiting  = identity(BotWaitingPaths)
	BotFailed   = identity(BotFailedPaths)
	BotOffline  = identity(BotOfflinePaths)
	BotSelected = identity(BotSelectedPaths)
)
