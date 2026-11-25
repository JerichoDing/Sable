package app

import (
	"runtime"
	"sync"
	"time"

	"mygo-pilot/internal/assets"
	"mygo-pilot/internal/business"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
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
	mu                  sync.Mutex
	sink                traySink
	dock                dockSink
	offAppear           func()
	attachment          uint64
	stopRotation        chan struct{}
	stopDockPulse       chan struct{}
	working             bool
	pulseStepsRemaining int
	badge               assets.TrayBadge
	tooltip             string
	step                int
	dark                bool
	darkKnown           bool
	initialized         bool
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

// triggerTrayClickPulse plays a snappy 120° rotation pulse on the top-right
// macOS status bar (menu bar tray) icon when clicked.
func (a *App) triggerTrayClickPulse() {
	a.trayStatus.triggerTrayPulse()
}

// triggerDockClickPulse plays the tactile press + 120° vortex spin + inner ripple
// + sheen sweep animation on the macOS Dock icon AND pulses in-app Vortex icons.
func (a *App) triggerDockClickPulse() {
	a.brandPulseEpoch++
	a.trayStatus.triggerDockPulse()
	a.invalidate()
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
	c.sink, c.dock = sink, dock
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
	if c.stopDockPulse != nil {
		close(c.stopDockPulse)
		c.stopDockPulse = nil
	}
	c.sink = nil
	c.dock = nil
	c.working = false
	c.pulseStepsRemaining = 0
	c.mu.Unlock()
	if off != nil {
		off()
	}
}

func (c *trayStatusController) triggerTrayPulse() {
	c.mu.Lock()
	if c.sink == nil {
		c.mu.Unlock()
		return
	}
	c.pulseStepsRemaining += theme.TrayRotationSteps
	if c.pulseStepsRemaining > theme.TrayRotationSteps*3 {
		c.pulseStepsRemaining = theme.TrayRotationSteps * 3
	}
	if c.stopRotation == nil {
		stop := make(chan struct{})
		c.stopRotation = stop
		go c.spinLoop(stop)
	}
	c.mu.Unlock()
}

func (c *trayStatusController) triggerDockPulse() {
	c.mu.Lock()
	dock := c.dock
	if dock == nil {
		c.mu.Unlock()
		return
	}
	if c.stopDockPulse != nil {
		close(c.stopDockPulse)
	}
	stop := make(chan struct{})
	c.stopDockPulse = stop
	c.mu.Unlock()

	go func() {
		frames := assets.DockPulseFrames()
		ticker := time.NewTicker(theme.DockPulseInterval)
		defer ticker.Stop()
		for _, frame := range frames {
			select {
			case <-stop:
				return
			case <-ticker.C:
				c.mu.Lock()
				d := c.dock
				c.mu.Unlock()
				if d == nil {
					return
				}
				_ = d.SetIcon(frame)
			}
		}
	}()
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
	if !working && c.pulseStepsRemaining == 0 {
		c.step = 0
	}
	stateChanged := !c.initialized || c.working != working || c.badge != badge || needDark
	tipChanged := !c.initialized || c.tooltip != tooltip
	c.working = working
	c.badge = badge
	c.tooltip = tooltip
	c.initialized = true
	step := c.step

	active := working || c.pulseStepsRemaining > 0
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
	timer := time.NewTimer(c.nextSpinInterval())
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
			keepGoing, nextWait := c.stepFrame(stop)
			if !keepGoing {
				return
			}
			timer.Reset(nextWait)
		}
	}
}

func (c *trayStatusController) nextSpinInterval() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pulseStepsRemaining > 0 {
		return theme.TrayPulseInterval
	}
	return theme.TrayRotateInterval
}

func (c *trayStatusController) stepFrame(stop chan struct{}) (bool, time.Duration) {
	c.mu.Lock()
	if c.sink == nil || (!c.working && c.pulseStepsRemaining <= 0) {
		if c.stopRotation == stop {
			c.stopRotation = nil
		}
		c.mu.Unlock()
		return false, 0
	}
	stepDelta := 1
	nextWait := theme.TrayRotateInterval
	if c.pulseStepsRemaining > 0 {
		// Smooth ease-out burst rotation on menu bar click.
		if c.pulseStepsRemaining > 12 {
			stepDelta = 2
		}
		if stepDelta > c.pulseStepsRemaining {
			stepDelta = c.pulseStepsRemaining
		}
		c.pulseStepsRemaining -= stepDelta
		nextWait = theme.TrayPulseInterval
	}
	c.step = (c.step + stepDelta) % theme.TrayRotationSteps
	if !c.working && c.pulseStepsRemaining == 0 {
		c.step = 0
		if c.stopRotation == stop {
			c.stopRotation = nil
		}
	}
	step := c.step
	keepGoing := c.working || c.pulseStepsRemaining > 0
	sink := c.sink
	dark := c.dark // 不在 goroutine 中调用 sink.Dark()（见类型注释）
	badge := c.badge
	c.mu.Unlock()

	frame, isTemplate := assets.TrayFrame(step, dark, badge)
	_ = sink.SetIcon(frame, isTemplate)
	return keepGoing, nextWait
}
