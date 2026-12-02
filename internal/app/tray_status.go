package app

import (
	"runtime"
	"sync"
	"time"

	"sable/internal/assets"
	"sable/internal/business"
	"sable/internal/theme"
	"sable/internal/whale"
)

type traySink interface {
	Dark() bool
	SetIcon(png []byte, template bool) error
	SetToolTip(tip string)
	OnAppearanceChange(fn func()) (off func())
}

type dockSink interface {
	SetIcon(png []byte) error
}

// tooltipOnlyTraySink 丢弃图标更新，仅转发提示文字与外观回调：旋转/徽标帧是 macOS
// 模板图（黑色+透明），在 Windows/Linux 深色任务栏上不可见，非 macOS 保留启动彩色图标。
type tooltipOnlyTraySink struct{ traySink }

func (tooltipOnlyTraySink) SetIcon([]byte, bool) error { return nil }

// 并发约定：c.mu 只保护字段读写，持锁期间绝不调用 sink/dock 方法——mygo 的 Tray.Dark、
// SetIcon 等在非主线程会同步投递到主循环并等待，而主线程每帧都会进入 update 取锁，
// 持锁调用会形成「旋转 goroutine 等主线程 ↔ 主线程等锁」的死锁。
type trayStatusController struct {
	mu           sync.Mutex
	sink         traySink
	offAppear    func()
	attachment   uint64
	stopRotation chan struct{}
	working      bool
	badge        assets.TrayBadge
	tooltip      string
	step         int
	dark         bool
	darkKnown    bool
	initialized  bool
}

// trayState 是一帧内聚合出的托盘状态；view() 开头计算一次，供 vortex 与托盘共用。
type trayState struct {
	working bool
	badge   assets.TrayBadge
	tooltip string
}

func (a *App) initTrayStatus(sink traySink, dock ...dockSink) {
	var d dockSink
	if len(dock) > 0 {
		d = dock[0]
	}
	if runtime.GOOS != "darwin" && sink != nil {
		sink = tooltipOnlyTraySink{sink}
	}
	a.trayStatus.attach(sink, d, func() {
		a.syncTrayStatus()
	})
	a.syncTrayStatus()
}

func (a *App) closeTrayStatus() {
	a.trayStatus.close()
}

// clearTrayUnread dismisses transient completed/failed menu bar dots once the
// user focuses the app via the tray, switches sessions, or starts a new interaction.
func (a *App) clearTrayUnread() {
	if a.trayCompletedUnread || a.trayFailedUnread {
		a.trayCompletedUnread = false
		a.trayFailedUnread = false
		a.syncTrayStatus()
	}
}

// vortexState returns the desktop Vortex icon state (Idle vs Working).
func (a *App) vortexState() assets.VortexState {
	if a.currentTrayState().working {
		return assets.VortexWorking
	}
	return assets.VortexIdle
}

// computeTrayState aggregates live activity across all open sessions, team runs,
// secret prompts, and the sidecar connection into (working, badge, tooltip).
func (a *App) computeTrayState() (working bool, badge assets.TrayBadge, tooltip string) {
	a.muStatus.RLock()
	conn := a.sidecarState
	a.muStatus.RUnlock()

	in := business.TrayAggregateInput{
		SecretRequests: a.teamUI.secretRequests,
		Connection:     conn, HasSessionSource: a.sessionManager != nil || a.chat != nil,
		CompletedUnread: a.trayCompletedUnread, FailedUnread: a.trayFailedUnread,
	}
	for ch := range a.rangeOpenChats {
		if ch == nil {
			continue
		}
		_, active := ch.LiveAvatarActivity()
		if !active {
			// A persisted running team context can still be active without a live stream.
			switch ch.AvatarState() {
			case whale.Thinking, whale.Searching, whale.Working, whale.Sending:
				active = true
			}
		}
		in.Activity = in.Activity.WithSession(business.TraySession{
			Active: active, AwaitingUser: ch.AwaitingUser(), AwaitingReconciliation: ch.AwaitingRunReconciliation(),
			Unread: ch.Unread(), LastOutcome: ch.LastOutcome(),
		})
	}
	out := business.AggregateTrayStatus(in)
	if out.ClearCompletedUnread {
		a.trayCompletedUnread = false
	}
	return out.Working, trayBadgeFor(out.BadgeKind), out.Tooltip
}

// The renderer's badge enum is not the domain enum (nor tied to its ordering).
func trayBadgeFor(kind business.TrayBadgeKind) assets.TrayBadge {
	switch kind {
	case business.TrayBadgeAction:
		return assets.TrayBadgeAction
	case business.TrayBadgeError:
		return assets.TrayBadgeError
	case business.TrayBadgeCompleted:
		return assets.TrayBadgeCompleted
	case business.TrayBadgeOffline:
		return assets.TrayBadgeOffline
	default:
		return assets.TrayBadgeNone
	}
}

// currentTrayState 返回本帧缓存的托盘状态（view 内）或即时计算（view 外）。
func (a *App) currentTrayState() trayState {
	if a.frameTray != nil {
		return *a.frameTray
	}
	working, badge, tooltip := a.computeTrayState()
	return trayState{working: working, badge: badge, tooltip: tooltip}
}

// syncTrayStatus 只能在主线程调用（读取各会话主线程状态），总是重新聚合。
func (a *App) syncTrayStatus() {
	a.frameTray = nil
	st := a.currentTrayState()
	a.trayStatus.update(st.working, st.badge, st.tooltip)
}

// syncTrayStatusEndOfFrame 在 view() 末尾复用本帧开头聚合的状态并清除帧缓存。
func (a *App) syncTrayStatusEndOfFrame() {
	st := a.currentTrayState()
	a.frameTray = nil
	a.trayStatus.update(st.working, st.badge, st.tooltip)
}

func (c *trayStatusController) attach(sink traySink, dock dockSink, onAppear func()) {
	c.mu.Lock()
	off := c.offAppear
	c.offAppear = nil
	c.attachment++
	generation := c.attachment
	c.sink = sink
	c.initialized, c.darkKnown = false, false
	c.mu.Unlock()
	if off != nil {
		off() // native unsubscription can synchronously enter the UI loop
	}
	if dock != nil {
		_ = dock.SetIcon(assets.DockIcon())
	}
	if sink == nil {
		return
	}
	off = sink.OnAppearanceChange(func() {
		c.mu.Lock()
		current := generation == c.attachment
		if current {
			c.darkKnown = false
		}
		c.mu.Unlock()
		if current && onAppear != nil {
			onAppear()
		}
	})
	c.mu.Lock()
	if generation == c.attachment {
		c.offAppear, off = off, nil
	}
	c.mu.Unlock()
	if off != nil {
		off() // replaced or closed while the native callback was being registered
	}
}

func (c *trayStatusController) close() {
	c.mu.Lock()
	off := c.offAppear
	c.offAppear = nil
	c.attachment++
	if c.stopRotation != nil {
		close(c.stopRotation)
		c.stopRotation = nil
	}
	c.sink = nil
	c.working = false
	c.mu.Unlock()
	if off != nil {
		off()
	}
}

func (c *trayStatusController) update(working bool, badge assets.TrayBadge, tooltip string) {
	c.mu.Lock()
	sink, generation := c.sink, c.attachment
	needDark := !c.darkKnown
	if sink == nil {
		c.working, c.badge, c.tooltip = working, badge, tooltip
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	// 外观只在 attach / OnAppearanceChange 之后重新查询一次，并且在锁外查询。
	var fresh bool
	if needDark {
		fresh = sink.Dark()
	}
	c.mu.Lock()
	if generation != c.attachment {
		c.mu.Unlock()
		return
	}
	if needDark {
		c.dark, c.darkKnown = fresh, true
	}
	dark := c.dark
	if !working {
		c.step = 0
	}
	stateChanged := !c.initialized || c.working != working || c.badge != badge || needDark
	tipChanged := !c.initialized || c.tooltip != tooltip
	c.working = working
	c.badge = badge
	c.tooltip = tooltip
	c.initialized = true
	step := c.step

	active := working
	if active && c.stopRotation == nil {
		stop := make(chan struct{})
		c.stopRotation = stop
		go c.spinLoop(stop)
	} else if !active && c.stopRotation != nil {
		close(c.stopRotation)
		c.stopRotation = nil
	}
	c.mu.Unlock()

	if stateChanged {
		frame, isTemplate := assets.TrayFrame(step, dark, badge)
		_ = sink.SetIcon(frame, isTemplate)
	}
	if tipChanged {
		sink.SetToolTip(tooltip)
	}
}

func (c *trayStatusController) spinLoop(stop chan struct{}) {
	ticker := time.NewTicker(theme.TrayRotateInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			c.mu.Lock()
			if !c.working || c.sink == nil || c.stopRotation != stop {
				c.mu.Unlock()
				return
			}
			c.step = (c.step + 1) % theme.TrayRotationSteps
			step, dark, badge, sink := c.step, c.dark, c.badge, c.sink
			c.mu.Unlock()
			frame, template := assets.TrayFrame(step, dark, badge)
			_ = sink.SetIcon(frame, template)
		}
	}
}
