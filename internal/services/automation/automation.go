// Package automation 是定时任务（R-M3.3，对齐 Pilot 的 automation 模式）：
// interval / daily / once 三种调度 + prompt 下发到新 Agent 会话。
// 存储 ~/.mygo-pilot/mygopilot/automations.json；调度器在 App 内跑一个
// 分钟级 tick 的 goroutine。
package automation

import (
	"encoding/json"
	"fmt"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/settings"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Schedule 是调度类型。
type Schedule string

const (
	// Interval 按固定间隔（Minutes 分钟）循环。
	Interval Schedule = "interval"
	// Daily 每天固定时刻（At "HH:MM"）。
	Daily Schedule = "daily"
	// Once 一次性（At 时刻后触发一次即停用）。
	Once Schedule = "once"
	// Weekly 每周固定日（DayOfWeek 0=周日…6=周六）的 At 时刻（PP-05）。
	Weekly Schedule = "weekly"
	// Monthly 每月固定日（DayOfMonth 1–31；短月钳制到当月最后一天；PP-05）。
	Monthly Schedule = "monthly"
)

// Task 是一个自动化任务。
type Task struct {
	MissedSince         int64                     `json:"missedSince,omitempty"`
	TimeZone            string                    `json:"timeZone,omitempty"`
	LastSessionConfig   string                    `json:"lastSessionConfig,omitempty"`
	Model               string                    `json:"model,omitempty"`
	SourceSessionID     string                    `json:"sourceSessionId,omitempty"`
	SessionMode         string                    `json:"sessionMode,omitempty"` // empty/new preserves legacy behavior
	LastSessionID       string                    `json:"lastSessionId,omitempty"`
	Grant               *protocol.AutomationGrant `json:"grant,omitempty"`
	ConsecutiveFailures int                       `json:"consecutiveFailures,omitempty"`
	NeedsAttention      bool                      `json:"needsAttention,omitempty"`
	ID                  string                    `json:"id"`
	Name                string                    `json:"name"`
	Prompt              string                    `json:"prompt"`                // 下发给新会话的任务文本
	ProjectRoot         string                    `json:"projectRoot,omitempty"` // 跨工作区执行；空=当前工作区
	Sched               Schedule                  `json:"sched"`
	Minutes             int                       `json:"minutes,omitempty"` // Interval 分钟数
	At                  string                    `json:"at,omitempty"`      // Daily/Weekly/Monthly 的 "HH:MM"；Once 的 RFC3339
	Enabled             bool                      `json:"enabled"`
	// --- PP-05 扩展（全部 omitempty，旧文件语义等价全周/全天/不限次）---
	// DayOfWeek 是 Weekly 的星期（0=周日…6=周六；与 Go time.Weekday 对齐：周日=0）。
	DayOfWeek int `json:"dayOfWeek,omitempty"`
	// DayOfMonth 是 Monthly 的日期（1–31；短月钳制到当月最后一天）。
	DayOfMonth int `json:"dayOfMonth,omitempty"`
	// ActiveStart/ActiveEnd 是 interval 的每日活跃窗口（"HH:MM"；
	// End < Start 视为跨午夜）。空 = 全天。
	ActiveStart string `json:"activeStart,omitempty"`
	ActiveEnd   string `json:"activeEnd,omitempty"`
	// Weekdays 是 interval 的周内运行日（0=周日…6；空=每天）。
	Weekdays []int `json:"weekdays,omitempty"`
	// MaxRuns 是最大运行次数（含手动运行；0=不限）。达到后停用。
	MaxRuns int `json:"maxRuns,omitempty"`
	// RunCount 是已运行次数（maxRuns 判定用）。
	RunCount int `json:"runCount,omitempty"`
	// 运行状态（调度器写）。
	LastRun time.Time `json:"lastRun,omitempty"`
	NextDue time.Time `json:"nextDue,omitempty"`
	LastErr string    `json:"lastErr,omitempty"`
	RunOnce bool      `json:"runOnce,omitempty"` // Once 已触发标记（持久化）
}

// Runner 是任务触发的执行面（Chat 侧注入：新建会话并发 prompt）。
type Runner func(task Task) error

// Store 是任务存取（automations.json）。
type Store struct {
	path  string
	mu    sync.Mutex
	tasks map[string]*Task
}

// Default 打开默认存储。
func Default() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Store{
		path:  filepath.Join(settings.AppConfigDir(home), "automations.json"),
		tasks: map[string]*Task{},
	}, nil
}

// Path 返回存储文件路径（History 目录推导用）。
func (s *Store) Path() string { return s.path }

// Load 读全部任务（无文件为空）。
func (s *Store) Load() ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() ([]Task, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.tasks = map[string]*Task{}
			return nil, nil
		}
		return nil, err
	}
	var list []Task
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	s.tasks = map[string]*Task{}
	for i := range list {
		s.tasks[list[i].ID] = &list[i]
	}
	return list, nil
}

// save 持久化（调用方持锁）。
func (s *Store) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	list := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		list = append(list, *t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".automations-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

// Upsert 新增或更新任务（新任务计算 NextDue）。
func (s *Store) Upsert(t Task) error {
	if err := Validate(t); err != nil {
		return err
	}
	if t.ID == "" {
		t.ID = fmt.Sprintf("auto-%d", time.Now().UnixNano())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	if old := s.tasks[t.ID]; old != nil {
		t.MissedSince = old.MissedSince
		if t.TimeZone == "" {
			t.TimeZone = old.TimeZone
		}
		t.LastRun, t.LastSessionID, t.LastSessionConfig = old.LastRun, old.LastSessionID, old.LastSessionConfig
		t.RunCount, t.RunOnce, t.ConsecutiveFailures = old.RunCount, old.RunOnce, old.ConsecutiveFailures
	}
	if t.TimeZone == "" {
		t.TimeZone = DefaultTimeZone(time.Now())
	}
	if t.NextDue.IsZero() {
		t.NextDue = nextDue(t, time.Now())
	}
	return s.saveTaskLocked(t)
}

// saveTaskLocked publishes state only when persistence succeeds. Caller holds mu.
func (s *Store) saveTaskLocked(t Task) error {
	previous, existed := s.tasks[t.ID]
	s.tasks[t.ID] = &t
	if err := s.save(); err != nil {
		if existed {
			s.tasks[t.ID] = previous
		} else {
			delete(s.tasks, t.ID)
		}
		return err
	}
	return nil
}

// Delete 删除任务。
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	previous, existed := s.tasks[id]
	delete(s.tasks, id)
	if err := s.save(); err != nil {
		if existed {
			s.tasks[id] = previous
		}
		return err
	}
	return nil
}

// Pause 暂停任务（Enabled=false；NextDue 不动——恢复后续算）。
func (s *Store) Pause(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	previous, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("unknown task: %s", id)
	}
	t := *previous
	t.Enabled = false
	return s.saveTaskLocked(t)
}

// Resume 恢复任务：NextDue 已过期则从现在按原周期续算。
func (s *Store) Resume(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	previous, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("unknown task: %s", id)
	}
	t := *previous
	if t.RunOnce || (t.MaxRuns > 0 && t.RunCount >= t.MaxRuns) {
		return fmt.Errorf("已结束的任务不能恢复，请新建任务")
	}
	t.Enabled = true
	t.NeedsAttention = false
	t.ConsecutiveFailures = 0
	if t.NextDue.Before(time.Now()) {
		t.NextDue = nextTrigger(t, time.Now())
	}
	return s.saveTaskLocked(t)
}

// UpdateRun 记录一次运行结果并推进 NextDue（maxRuns 含手动运行）。
func (s *Store) UpdateRun(id string, ran time.Time, runErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	previous, ok := s.tasks[id]
	if !ok {
		return nil
	}
	t := *previous
	t.LastRun = ran
	t.RunCount++
	if runErr != nil {
		t.LastErr = runErr.Error()
	} else {
		t.LastErr = ""
	}
	if t.Sched == Once {
		t.RunOnce = true
		t.Enabled = false
		t.NextDue = time.Time{}
	} else {
		next := nextTrigger(t, ran)
		t.NextDue = next
		// maxRuns 达到：停用（nextTrigger 已返回零值）。
		if t.MaxRuns > 0 && t.RunCount >= t.MaxRuns {
			t.Enabled = false
		}
	}
	return s.saveTaskLocked(t)
}

// parseHM 解析 "HH:MM"（非法返回 ok=false）。
func parseHM(s string) (int, int, bool) {
	parsed, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, 0, false
	}
	return parsed.Hour(), parsed.Minute(), true
}

// Validate rejects schedules that previously fell back to an unintended time.
// Older files remain readable; validation applies when saving configuration.
func Validate(t Task) error {
	if t.TimeZone != "" {
		if _, err := time.LoadLocation(t.TimeZone); err != nil {
			return fmt.Errorf("无效任务时区 %q", t.TimeZone)
		}
	}
	if t.SessionMode != "" && t.SessionMode != "new" && t.SessionMode != "daily" && t.SessionMode != "reuse" {
		return fmt.Errorf("无效会话模式")
	}
	if t.ID != "" && (filepath.Base(t.ID) != t.ID || strings.ContainsAny(t.ID, "/\\") || t.ID == "." || t.ID == "..") {
		return fmt.Errorf("无效任务 ID")
	}
	if t.MaxRuns < 0 {
		return fmt.Errorf("运行次数不能小于 0")
	}
	switch t.Sched {
	case Interval:
		if t.Minutes < 1 {
			return fmt.Errorf("运行间隔至少为 1 分钟")
		}
		if (t.ActiveStart == "") != (t.ActiveEnd == "") {
			return fmt.Errorf("请同时填写每日窗口的开始和结束时间")
		}
		if t.ActiveStart != "" {
			_, _, startOK := parseHM(t.ActiveStart)
			_, _, endOK := parseHM(t.ActiveEnd)
			if !startOK || !endOK {
				return fmt.Errorf("每日窗口请使用 HH:MM 格式，例如 09:00")
			}
			if t.ActiveStart == t.ActiveEnd {
				return fmt.Errorf("每日窗口的开始和结束时间不能相同；全天运行请留空")
			}
		}
		for _, day := range t.Weekdays {
			if day < 0 || day > 6 {
				return fmt.Errorf("运行日必须在周日至周六之间")
			}
		}
	case Daily, Weekly, Monthly:
		if _, _, ok := parseHM(t.At); !ok {
			return fmt.Errorf("执行时间请使用 HH:MM 格式，例如 09:00")
		}
		if t.Sched == Weekly && (t.DayOfWeek < 0 || t.DayOfWeek > 6) {
			return fmt.Errorf("请选择有效的星期")
		}
		if t.Sched == Monthly && (t.DayOfMonth < 1 || t.DayOfMonth > 31) {
			return fmt.Errorf("每月执行日期须为 1–31 日")
		}
	case Once:
		_, err := time.Parse(time.RFC3339, t.At)
		if err != nil {
			_, err = time.ParseInLocation("2006-01-02 15:04", t.At, time.Local)
		}
		if err != nil {
			return fmt.Errorf("请填写有效日期和时间，例如 2026-11-20 09:00")
		}
	default:
		return fmt.Errorf("请选择有效的执行周期")
	}
	return nil
}

// inActiveWindow 判定 now 是否在每日活跃窗口（空=全天；End<Start 跨午夜）。
func inActiveWindow(t Task, now time.Time) bool {
	if t.ActiveStart == "" || t.ActiveEnd == "" {
		return true
	}
	hs, ms, ok1 := parseHM(t.ActiveStart)
	he, me, ok2 := parseHM(t.ActiveEnd)
	if !ok1 || !ok2 {
		return true // 配置非法：退化为全天（不阻塞任务）
	}
	cur := now.Hour()*60 + now.Minute()
	start, end := hs*60+ms, he*60+me
	if start <= end {
		return cur >= start && cur < end
	}
	// 跨午夜：22:00–02:00 = [22:00,24:00) ∪ [00:00,02:00)。
	return cur >= start || cur < end
}

// windowStart 计算下一个窗口起点（now 之后；跨午夜窗口的两段都考虑）。
func windowStart(t Task, now time.Time) time.Time {
	hs, ms, _ := parseHM(t.ActiveStart)
	today := time.Date(now.Year(), now.Month(), now.Day(), hs, ms, 0, 0, now.Location())
	if today.After(now) {
		return today
	}
	return today.AddDate(0, 0, 1)
}

// weekdayAllowed 判定周内运行日（空=每天）。
func weekdayAllowed(t Task, at time.Time) bool {
	if len(t.Weekdays) == 0 {
		return true
	}
	for _, w := range t.Weekdays {
		if int(at.Weekday()) == w {
			return true
		}
	}
	return false
}

// nextAllowedWeekday 从 from 起找首个允许日的 00:00。
func nextAllowedWeekday(t Task, from time.Time) time.Time {
	for i := 0; i <= 7; i++ {
		day := from.AddDate(0, 0, i)
		at := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
		if weekdayAllowed(t, at) {
			return at
		}
	}
	return from // 不会到达（全 false 配置退化为每天）
}

// clampDay 钳到当月最后一天（短月）。
func clampDay(year int, month time.Month, day int, loc *time.Location) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

// nextTrigger 是 nextDue 的纯函数形态（PP-05）：所有调度形态统一
// 入口；maxRuns 已达返回零值（调用方停用）。
// DefaultTimeZone records an IANA name when the host exposes one. Local is
// retained for platforms whose system zone cannot be mapped to an IANA name.
func DefaultTimeZone(now time.Time) string {
	if name := now.Location().String(); name != "" && name != "Local" {
		if _, err := time.LoadLocation(name); err == nil {
			return name
		}
	}
	candidates := []string{strings.TrimPrefix(os.Getenv("TZ"), ":")}
	if path, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, zone, ok := strings.Cut(path, "/zoneinfo/"); ok {
			candidates = append(candidates, zone)
		}
	}
	for _, name := range candidates {
		if name != "" {
			if _, err := time.LoadLocation(name); err == nil {
				return name
			}
		}
	}
	return "Local"
}

// A gap has no matching civil time. During a fold, choose its first occurrence.
func civilOccurrence(day time.Time, h, m int) (time.Time, bool) {
	y, month, d := day.Date()
	loc := day.Location()
	noon := time.Date(y, month, d, 12, 0, 0, 0, loc)
	wall := time.Date(y, month, d, h, m, 0, 0, time.UTC)
	var earliest time.Time
	for _, sample := range []time.Time{noon.Add(-24 * time.Hour), noon, noon.Add(24 * time.Hour)} {
		_, offset := sample.Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		if candidate.Day() == d && candidate.Month() == month && candidate.Hour() == h && candidate.Minute() == m && (earliest.IsZero() || candidate.Before(earliest)) {
			earliest = candidate
		}
	}
	return earliest, !earliest.IsZero()
}

func nextTrigger(t Task, now time.Time) time.Time {
	if t.TimeZone != "" {
		loc, err := time.LoadLocation(t.TimeZone)
		if err != nil {
			return time.Time{}
		}
		now = now.In(loc)
	}
	if t.MaxRuns > 0 && t.RunCount >= t.MaxRuns {
		return time.Time{}
	}
	switch t.Sched {
	case Interval:
		m := t.Minutes
		if m < 1 {
			m = 1
		}
		next := now.Add(time.Duration(m) * time.Minute)
		// Recheck both restrictions after each advance: a weekday jump can
		// land before the window; a window jump can land on a disabled day.
		for i := 0; i < 15; i++ {
			if !weekdayAllowed(t, next) {
				next = nextAllowedWeekday(t, next)
				continue
			}
			if t.ActiveStart != "" && t.ActiveEnd != "" && !inActiveWindow(t, next) {
				next = windowStart(t, next)
				continue
			}
			break
		}
		return next
	case Daily, Weekly, Monthly:
		h, m := 9, 0
		fmt.Sscanf(t.At, "%d:%d", &h, &m)
		day := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
		for i := 0; i < 70; i++ {
			matches := t.Sched == Daily || t.Sched == Weekly && int(day.Weekday()) == t.DayOfWeek || t.Sched == Monthly && day.Day() == clampDay(day.Year(), day.Month(), max(1, t.DayOfMonth), day.Location()).Day()
			if matches {
				if candidate, ok := civilOccurrence(day, h, m); ok && candidate.After(now) {
					return candidate
				}
			}
			day = day.AddDate(0, 0, 1)
		}
		return time.Time{}
	case Once:
		var due time.Time
		if t.At != "" {
			due, _ = time.ParseInLocation(time.RFC3339, t.At, now.Location())
			if due.IsZero() {
				due, _ = time.ParseInLocation("2006-01-02 15:04", t.At, now.Location())
			}
		}
		if due.IsZero() {
			due = now
		}
		return due
	}
	return time.Time{}
}

// nextDue 计算下次触发时刻（旧入口，委托 nextTrigger；保留给既有
// 调用方与测试）。
func nextDue(t Task, now time.Time) time.Time {
	return nextTrigger(t, now)
}

// NextTrigger shares the five schedule calculations with the durable team
// outbox. It does not execute work or mutate either automation store.
func NextTrigger(t Task, now time.Time) time.Time { return nextTrigger(t, now) }

// ReleaseSession persists a user takeover so a restarted scheduler cannot reuse it.
func (s *Store) ReleaseSession(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	for _, old := range s.tasks {
		if old.LastSessionID == sessionID {
			t := *old
			t.LastSessionID = ""
			t.LastSessionConfig = ""
			if err := s.saveTaskLocked(t); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) DismissMissed(id string, since int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	old := s.tasks[id]
	if old == nil || old.MissedSince != since {
		return nil
	}
	next := *old
	next.MissedSince = 0
	return s.saveTaskLocked(next)
}

func (s *Store) recoverDue(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	old := s.tasks[id]
	if old == nil || !old.Enabled || old.NextDue.IsZero() || old.NextDue.After(now) {
		return nil
	}
	next := *old
	if next.Sched == Once {
		next.Enabled, next.NeedsAttention, next.LastErr = false, true, "一次性任务已过期，请手动运行"
	} else {
		if next.MissedSince == 0 {
			next.MissedSince = next.NextDue.UnixMilli()
		}
		next.NextDue = nextTrigger(next, now)
	}
	return s.saveTaskLocked(next)
}
