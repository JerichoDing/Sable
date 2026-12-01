// Package icons is the shared monochrome UI glyph library. Geometry uses the
// mygo-music 24-unit grid with 1.75-point rounded strokes and filled action
// glyphs; rendered sizes and colors belong to theme and callers.
package icons

import "github.com/egoist/mygo/ui"

func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

var (
	Sun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2.5M12 19.5V22M2 12h2.5M19.5 12H22M4.93 4.93l1.77 1.77M17.3 17.3l1.77 1.77M4.93 19.07l1.77-1.77M17.3 6.7l1.77-1.77"/>`)
	Moon    = strokeIcon(`<path d="M20.5 14.2A8.5 8.5 0 0 1 9.8 3.5a8.5 8.5 0 1 0 10.7 10.7z"/>`)
	Monitor = strokeIcon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M2 20h20M9 4v1.5a1.5 1.5 0 0 0 1.5 1.5h3A1.5 1.5 0 0 0 15 5.5V4"/>`)

	Dots         = fillIcon(`<circle cx="5" cy="12" r="1.9"/><circle cx="12" cy="12" r="1.9"/><circle cx="19" cy="12" r="1.9"/>`)
	Copy         = strokeIcon(`<rect x="9" y="9" width="12" height="12" rx="2.5"/><path d="M15 9V6.5A2.5 2.5 0 0 0 12.5 4h-6A2.5 2.5 0 0 0 4 6.5v6A2.5 2.5 0 0 0 6.5 15H9"/>`)
	Download     = strokeIcon(`<path d="M12 3v12m-4.5-4.5L12 15l4.5-4.5M4 17v3.5h16V17"/>`)
	Share        = strokeIcon(`<path d="M12 15V3m-4 4 4-4 4 4M7 10H5v10h14V10h-2"/>`)
	Check        = strokeIcon(`<path d="m5 12 4 4L19 6"/>`)
	Globe        = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3c2.5 2.6 3.6 5.6 3.6 9s-1.1 6.4-3.6 9c-2.5-2.6-3.6-5.6-3.6-9s1.1-6.4 3.6-9z"/>`)
	Plug         = strokeIcon(`<path d="M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z"/>`)
	Calendar     = strokeIcon(`<rect x="3" y="4.5" width="18" height="16.5" rx="2.5"/><path d="M8 2.5v4"/><path d="M16 2.5v4"/><path d="M3 10h18"/>`)
	Paperclip    = strokeIcon(`<path d="m18.5 11.5-6.8 6.8a4 4 0 0 1-5.7-5.7l7.3-7.3a2.7 2.7 0 0 1 3.8 3.8l-7.2 7.2a1.3 1.3 0 0 1-1.9-1.9l6.5-6.5"/>`)
	Clock        = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.2 2"/>`)
	Gear         = strokeIcon(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`)
	Info         = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 7.8h.01"/>`)
	Users        = strokeIcon(`<circle cx="9" cy="8" r="3.2"/><path d="M3 20a6 6 0 0 1 12 0"/><path d="M16 5.5a3 3 0 0 1 0 5.5"/><path d="M18 14.5a5 5 0 0 1 3 5.5"/>`)
	Key          = strokeIcon(`<circle cx="7.5" cy="16.5" r="3.5"/><path d="m10 14 8.5-8.5 2.5 2.5-2 2 1.5 1.5-2 2-1.5-1.5-4.5 4.5"/>`)
	Gauge        = strokeIcon(`<path d="M4 20V10"/><path d="M10 20V4"/><path d="M16 20v-7"/><path d="M22 20H2"/>`)
	Trash        = strokeIcon(`<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`)
	Sliders      = strokeIcon(`<path d="M4 8h7M15 8h5M4 16h5M13 16h7"/><path d="M13 5.5v5M11 13.5v5"/>`)
	Grid         = strokeIcon(`<rect x="4" y="4" width="6" height="6" rx="1"/><rect x="14" y="4" width="6" height="6" rx="1"/><rect x="4" y="14" width="6" height="6" rx="1"/><rect x="14" y="14" width="6" height="6" rx="1"/>`)
	List         = strokeIcon(`<path d="M9 6h11M9 12h11M9 18h11"/><path d="M4 6h.01M4 12h.01M4 18h.01"/>`)
	Memory       = strokeIcon(`<path d="M6 4h10.5A2 2 0 0 1 18.5 6v12a2 2 0 0 1-2 2H6z"/><path d="M6 4v16"/><path d="M10 9h5M10 13h3.5"/><path d="M14.5 4v4.5l1.2-1 1.3 1V4"/>`)
	Terminal     = strokeIcon(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="m7.5 9.5 3 3-3 3"/><path d="M12.5 15.5H17"/>`)
	TaskList     = strokeIcon(`<path d="M16 5H3"/><path d="M11 12H3"/><path d="M11 19H3"/><path d="M21 16V5"/><circle cx="18" cy="16" r="3"/>`)
	Archive      = strokeIcon(`<rect x="3" y="4" width="18" height="5" rx="1.5"/><path d="M5 9v9a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9M9.5 13h5"/>`)
	Folder       = strokeIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	Side         = strokeIcon(`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M8 9h8"/><path d="M8 13h5"/>`)
	Plus         = strokeIcon(`<path d="M12 5v14"/><path d="M5 12h14"/>`)
	Search       = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	Sidebar      = strokeIcon(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M9 4.5v15"/>`)
	Close        = strokeIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	ChevronLeft  = strokeIcon(`<path d="m15 18-6-6 6-6"/>`)
	ChevronRight = strokeIcon(`<path d="m9 18 6-6-6-6"/>`)
	ChevronDown  = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	ArrowUp      = strokeIcon(`<path d="M12 19V5M6 11l6-6 6 6"/>`)
)
