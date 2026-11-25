package app

import "sable/internal/icons"

// Local semantic names alias the shared glyphs used by chat and terminal.
var (
	iconMonitor     = icons.Monitor
	iconSidebar     = icons.Sidebar
	iconChat        = icons.Side
	iconChannels    = icons.Plug
	iconTaskList    = icons.TaskList
	iconArchive     = icons.Archive
	iconFiles       = icons.Folder
	iconAgent       = icons.Agent
	iconTerminal    = icons.Terminal
	iconPlan        = icons.Calendar
	iconVault       = icons.FileText
	iconGlobe       = icons.Globe
	iconMemory      = icons.Memory
	iconReview      = icons.Clock
	iconSettings    = icons.Gear
	iconBack        = icons.ArrowLeft
	iconForward     = icons.ArrowRight
	iconData        = icons.Database
	iconAdvanced    = icons.Sliders
	iconInfo        = icons.Info
	iconUsers       = icons.Users
	iconKey         = icons.Key
	iconGauge       = icons.Gauge
	iconCheck       = icons.Check
	iconClose       = icons.Close
	iconPlus        = icons.Plus
	iconSearch      = icons.Search
	iconUpDown      = icons.UpDown
	iconDown        = icons.ChevronDown
	iconLock        = icons.Lock
	iconPin         = icons.Pin
	iconHome        = icons.Home
	iconFlask       = icons.Flask
	iconRefresh     = icons.Refresh
	iconTrash       = icons.Trash
	iconBotFace     = icons.BotFace
	iconBotMain     = icons.BotMain
	iconBotAdmin    = icons.BotAdmin
	iconBotRunning  = icons.BotRunning
	iconBotWaiting  = icons.BotWaiting
	iconBotFailed   = icons.BotFailed
	iconBotOffline  = icons.BotOffline
	iconBotSelected = icons.BotSelected
)

// Keep the original identity geometry available to its security audit.
const (
	botFacePaths     = icons.BotFacePaths
	botMainPaths     = icons.BotMainPaths
	botAdminPaths    = icons.BotAdminPaths
	botRunningPaths  = icons.BotRunningPaths
	botWaitingPaths  = icons.BotWaitingPaths
	botFailedPaths   = icons.BotFailedPaths
	botOfflinePaths  = icons.BotOfflinePaths
	botSelectedPaths = icons.BotSelectedPaths
)
