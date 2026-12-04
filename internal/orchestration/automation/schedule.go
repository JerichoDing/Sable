// Package automation implements Sable's unified SQLite Automation engine for
// both workspace tasks (owner_kind='workspace') and team bot tasks (owner_kind='bot'),
// preserving midnight-crossing windows, IANA timezone + DST handling, AutomationGrant,
// and MissedSince detection while adding daily 70% context rollover, quota resets,
// sourceSessionId avoidance, managed notes.md memory, attention modes, and the 7-tool
// NativeBridge host.
package automation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sable/internal/appenv"
	"sable/internal/protocol"
)

// OwnerKind distinguishes single-workspace automations from team bot automations.
type OwnerKind string

const (
	OwnerWorkspace OwnerKind = "workspace"
	OwnerBot       OwnerKind = "bot"
)

// Schedule defines the five supported automation schedules.
type Schedule string

const (
	Interval Schedule = "interval"
	Daily    Schedule = "daily"
	Weekly   Schedule = "weekly"
	Monthly  Schedule = "monthly"
	Once     Schedule = "once"
)

// SessionMode controls whether an automation creates a fresh session, rolls daily,
// or reuses a single persistent session.
type SessionMode string

const (
	SessionModeNew   SessionMode = "new"
	SessionModeDaily SessionMode = "daily"
	SessionModeReuse SessionMode = "reuse"
)

// AttentionMode controls result notification verbosity.
type AttentionMode string

const (
	AttentionInbox      AttentionMode = "inbox"
	AttentionErrorsOnly AttentionMode = "errorsOnly"
	AttentionQuiet      AttentionMode = "quiet"
)

// GrantStatus indicates whether the task's capability grant is approved or
// awaiting explicit user confirmation due to privilege escalation.
type GrantStatus string

const (
	GrantApproved GrantStatus = "approved"
	GrantPending  GrantStatus = "pending_grant"
)

const (
	// DailyRolloverContextThreshold triggers automatic new-session rollover in
	// daily session mode once context usage reaches 70%.
	DailyRolloverContextThreshold = 0.7
	// MaxConsecutiveFailures auto-disables a task after 5 consecutive errors.
	MaxConsecutiveFailures = 5
)

// Task is a unified workspace or bot automation definition + durable runtime state.
type Task struct {
	ID                    string                    `json:"id"`
	OwnerKind             OwnerKind                 `json:"ownerKind"`
	OwnerID               string                    `json:"ownerId,omitempty"`
	TeamID                string                    `json:"teamId,omitempty"`
	Actor                 string                    `json:"actor,omitempty"`
	Name                  string                    `json:"name"`
	Prompt                string                    `json:"prompt"`
	ProjectRoot           string                    `json:"projectRoot,omitempty"`
	Model                 string                    `json:"model,omitempty"`
	Sched                 Schedule                  `json:"sched"`
	Minutes               int                       `json:"minutes,omitempty"`
	At                    string                    `json:"at,omitempty"`
	DayOfWeek             int                       `json:"dayOfWeek,omitempty"`
	DayOfMonth            int                       `json:"dayOfMonth,omitempty"`
	ActiveStart           string                    `json:"activeStart,omitempty"`
	ActiveEnd             string                    `json:"activeEnd,omitempty"`
	Weekdays              []int                     `json:"weekdays,omitempty"`
	TimeZone              string                    `json:"timeZone,omitempty"`
	SessionMode           SessionMode               `json:"sessionMode,omitempty"`
	SourceSessionID       string                    `json:"sourceSessionId,omitempty"`
	LastSessionID         string                    `json:"lastSessionId,omitempty"`
	LastSessionConfig     string                    `json:"lastSessionConfig,omitempty"`
	LastContextUsageRatio float64                   `json:"lastContextUsageRatio,omitempty"`
	Grant                 *protocol.AutomationGrant `json:"grant,omitempty"`
	GrantStatus           GrantStatus               `json:"grantStatus,omitempty"`
	PendingGrant          *protocol.AutomationGrant `json:"pendingGrant,omitempty"`
	ResultAttentionMode   AttentionMode             `json:"resultAttentionMode,omitempty"`
	MaxRuns               int                       `json:"maxRuns,omitempty"`
	RunCount              int                       `json:"runCount,omitempty"`
	RunOnce               bool                      `json:"runOnce,omitempty"`
	Enabled               bool                      `json:"enabled"`
	Archived              bool                      `json:"archived,omitempty"`
	ConsecutiveFailures   int                       `json:"consecutiveFailures,omitempty"`
	NeedsAttention        bool                      `json:"needsAttention,omitempty"`
	AttentionReason       string                    `json:"attentionReason,omitempty"`
	MissedSince           int64                     `json:"missedSince,omitempty"`
	LastRun               time.Time                 `json:"lastRun,omitempty"`
	NextDue               time.Time                 `json:"nextDue,omitempty"`
	LastErr               string                    `json:"lastErr,omitempty"`
	Revision              int64                     `json:"revision,omitempty"`
	ConfigRevision        int64                     `json:"configRevision,omitempty"`
	BotRevision           int64                     `json:"botRevision,omitempty"`
	CreatedAt             int64                     `json:"createdAt,omitempty"`
	UpdatedAt             int64                     `json:"updatedAt,omitempty"`
}

// IsCompleted reports whether the task has exhausted its one-shot or maxRuns quota.
func (t Task) IsCompleted() bool {
	return t.RunOnce || (t.MaxRuns > 0 && t.RunCount >= t.MaxRuns)
}

// NormalizeDefaults fills default enum values without mutating schedule semantics.
func (t *Task) NormalizeDefaults() {
	if t.OwnerKind == "" {
		t.OwnerKind = OwnerWorkspace
	}
	if t.SessionMode == "" {
		t.SessionMode = SessionModeDaily
	}
	if t.ResultAttentionMode == "" {
		t.ResultAttentionMode = AttentionInbox
	}
	if t.GrantStatus == "" {
		t.GrantStatus = GrantApproved
	}
}

// Validate checks task configuration invariants.
func Validate(t Task) error {
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("%w: 任务名称不能为空", ErrInvalid)
	}
	if strings.TrimSpace(t.Prompt) == "" {
		return fmt.Errorf("%w: 任务提示词不能为空", ErrInvalid)
	}
	if t.OwnerKind != "" && t.OwnerKind != OwnerWorkspace && t.OwnerKind != OwnerBot {
		return fmt.Errorf("%w: 无效的任务归属类型 %q", ErrInvalid, t.OwnerKind)
	}
	if t.OwnerKind == OwnerBot && (strings.TrimSpace(t.TeamID) == "" || strings.TrimSpace(t.OwnerID) == "") {
		return fmt.Errorf("%w: Bot 任务必须指定 teamId 与 ownerId", ErrInvalid)
	}
	if t.SessionMode != "" && t.SessionMode != SessionModeNew && t.SessionMode != SessionModeDaily && t.SessionMode != SessionModeReuse {
		return fmt.Errorf("%w: 无效的会话模式 %q", ErrInvalid, t.SessionMode)
	}
	if t.ResultAttentionMode != "" && t.ResultAttentionMode != AttentionInbox && t.ResultAttentionMode != AttentionErrorsOnly && t.ResultAttentionMode != AttentionQuiet {
		return fmt.Errorf("%w: 无效的关注度模式 %q", ErrInvalid, t.ResultAttentionMode)
	}
	if t.TimeZone != "" {
		if _, err := time.LoadLocation(t.TimeZone); err != nil {
			return fmt.Errorf("%w: 时区无效：%s", ErrInvalid, t.TimeZone)
		}
	}
	if t.MaxRuns < 0 {
		return fmt.Errorf("%w: 运行次数不能小于 0", ErrInvalid)
	}
	switch t.Sched {
	case Interval:
		if t.Minutes < 1 {
			return fmt.Errorf("%w: 运行间隔至少为 1 分钟", ErrInvalid)
		}
		if (t.ActiveStart == "") != (t.ActiveEnd == "") {
			return fmt.Errorf("%w: 请同时填写每日窗口的开始和结束时间", ErrInvalid)
		}
		if t.ActiveStart != "" {
			_, _, startOK := parseHM(t.ActiveStart)
			_, _, endOK := parseHM(t.ActiveEnd)
			if !startOK || !endOK {
				return fmt.Errorf("%w: 每日窗口请使用 HH:MM 格式，例如 09:00", ErrInvalid)
			}
			if t.ActiveStart == t.ActiveEnd {
				return fmt.Errorf("%w: 每日窗口的开始和结束时间不能相同；全天运行请留空", ErrInvalid)
			}
		}
		for _, day := range t.Weekdays {
			if day < 0 || day > 6 {
				return fmt.Errorf("%w: 运行日必须在周日至周六之间", ErrInvalid)
			}
		}
	case Daily, Weekly, Monthly:
		if _, _, ok := parseHM(t.At); !ok {
			return fmt.Errorf("%w: 执行时间请使用 HH:MM 格式，例如 09:00", ErrInvalid)
		}
		if t.Sched == Weekly && (t.DayOfWeek < 0 || t.DayOfWeek > 6) {
			return fmt.Errorf("%w: 请选择有效的星期", ErrInvalid)
		}
		if t.Sched == Monthly && (t.DayOfMonth < 1 || t.DayOfMonth > 31) {
			return fmt.Errorf("%w: 每月执行日期须为 1–31 日", ErrInvalid)
		}
	case Once:
		_, err := time.Parse(time.RFC3339, t.At)
		if err != nil {
			_, err = time.ParseInLocation("2006-01-02 15:04", t.At, time.Local)
		}
		if err != nil {
			return fmt.Errorf("%w: 请填写有效日期和时间，例如 2026-11-20 09:00", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: 请选择有效的执行周期", ErrInvalid)
	}
	return nil
}

func parseHM(s string) (h, m int, ok bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, false
	}
	n, err := fmt.Sscanf(s, "%02d:%02d", &h, &m)
	if err != nil || n != 2 || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// inActiveWindow reports whether now falls inside [ActiveStart, ActiveEnd).
// When ActiveEnd < ActiveStart, the window crosses midnight: [start, 24:00) U [00:00, end).
func inActiveWindow(t Task, now time.Time) bool {
	if t.ActiveStart == "" || t.ActiveEnd == "" {
		return true
	}
	hs, ms, ok1 := parseHM(t.ActiveStart)
	he, me, ok2 := parseHM(t.ActiveEnd)
	if !ok1 || !ok2 {
		return true
	}
	cur := now.Hour()*60 + now.Minute()
	start, end := hs*60+ms, he*60+me
	if start <= end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end
}

func windowStart(t Task, now time.Time) time.Time {
	hs, ms, _ := parseHM(t.ActiveStart)
	today := time.Date(now.Year(), now.Month(), now.Day(), hs, ms, 0, 0, now.Location())
	if today.After(now) {
		return today
	}
	return today.AddDate(0, 0, 1)
}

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

func nextAllowedWeekday(t Task, from time.Time) time.Time {
	for i := 0; i <= 7; i++ {
		day := from.AddDate(0, 0, i)
		at := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
		if weekdayAllowed(t, at) {
			return at
		}
	}
	return from
}

func clampDay(year int, month time.Month, day int, loc *time.Location) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

// DefaultTimeZone records an IANA timezone name when exposed by the host.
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

// civilOccurrence resolves h:m on day in day.Location().
// A DST spring-forward gap returns ok=false; a DST fall-back fold picks the earliest occurrence.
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

// NextTrigger calculates the next due trigger timestamp after now across all 5
// schedules, honoring IANA timezones, DST gaps/folds, weekdays, and midnight-crossing windows.
func NextTrigger(t Task, now time.Time) time.Time {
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
		_, _ = fmt.Sscanf(t.At, "%d:%d", &h, &m)
		day := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
		for i := 0; i < 70; i++ {
			matches := t.Sched == Daily ||
				(t.Sched == Weekly && int(day.Weekday()) == t.DayOfWeek) ||
				(t.Sched == Monthly && day.Day() == clampDay(day.Year(), day.Month(), max(1, t.DayOfMonth), day.Location()).Day())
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

// SessionConfig hashes session-defining config (root, model, grant) so edits
// invalidate reuse of stale sessions.
func SessionConfig(t Task) string {
	data, _ := json.Marshal(struct {
		Root, Model string
		Grant       any
	}{t.ProjectRoot, t.Model, t.Grant})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// ReusableSession returns the session ID that can be reused for the next run,
// or "" if a fresh session must be created.
// In daily mode, context usage >= 0.7 triggers automatic session rollover!
func ReusableSession(t Task, now time.Time) string {
	if t.LastSessionID == "" || t.LastSessionConfig != SessionConfig(t) {
		return ""
	}
	mode := t.SessionMode
	if mode == "" {
		mode = SessionModeDaily
	}
	switch mode {
	case SessionModeReuse:
		return t.LastSessionID
	case SessionModeDaily:
		if t.LastContextUsageRatio >= DailyRolloverContextThreshold {
			return ""
		}
		if t.LastRun.IsZero() {
			return ""
		}
		loc := now.Location()
		if t.TimeZone != "" {
			if l, err := time.LoadLocation(t.TimeZone); err == nil {
				loc = l
			}
		}
		y, m, d := t.LastRun.In(loc).Date()
		ny, nm, nd := now.In(loc).Date()
		if y == ny && m == nm && d == nd {
			return t.LastSessionID
		}
		return ""
	default:
		return ""
	}
}

// ShouldNotifyAttention determines whether a completed run should surface an
// attention notification under mode.
func ShouldNotifyAttention(mode AttentionMode, status string) bool {
	if mode == "" {
		mode = AttentionInbox
	}
	switch mode {
	case AttentionQuiet:
		return false
	case AttentionErrorsOnly:
		return status == "error" || status == "needs_attention" || status == "interrupted"
	default: // AttentionInbox
		return status == "done" || status == "error" || status == "needs_attention" || status == "interrupted"
	}
}

// DefaultManagedBaseDir returns ~/.sable(-dev|-test)/automation.
func DefaultManagedBaseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appenv.DataRoot(home), "automation"), nil
}

func slugify(s string, fallback string, maxLen int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlphaNum {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= maxLen {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	return out
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}

// ManagedTaskDir returns the deterministic managed directory and notes.md path:
// <baseDir>/<owner>/<task-slug>/notes.md.
func ManagedTaskDir(baseDir string, t Task) (dirPath, notesPath string) {
	ownerSeg := "workspace"
	if t.OwnerKind == OwnerBot {
		ownerSeg = "bot-" + slugify(t.OwnerID, "bot", 24)
	} else if t.OwnerID != "" {
		ownerSeg = "ws-" + slugify(filepath.Base(t.OwnerID), "default", 20) + "-" + shortHash(t.OwnerID)
	} else if t.ProjectRoot != "" {
		ownerSeg = "ws-" + slugify(filepath.Base(t.ProjectRoot), "default", 20) + "-" + shortHash(t.ProjectRoot)
	}
	taskSeg := slugify(t.Name, "task", 32) + "-" + shortHash(t.ID)
	dirPath = filepath.Join(baseDir, ownerSeg, taskSeg)
	notesPath = filepath.Join(dirPath, "notes.md")
	return dirPath, notesPath
}

// PrepareManagedNotes creates the managed task directory and initializes
// notes.md if it does not yet exist.
func PrepareManagedNotes(baseDir string, t Task) (dirPath, notesPath string, err error) {
	if baseDir == "" {
		baseDir, err = DefaultManagedBaseDir()
		if err != nil {
			return "", "", err
		}
	}
	dirPath, notesPath = ManagedTaskDir(baseDir, t)
	if err := os.MkdirAll(dirPath, 0o700); err != nil {
		return "", "", err
	}
	info, err := os.Lstat(notesPath)
	if os.IsNotExist(err) {
		if err := initializeManagedNotes(dirPath, notesPath, t); err != nil {
			return "", "", err
		}
		info, err = os.Lstat(notesPath)
	}
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("自动化笔记不是普通文件：%s", notesPath)
	}
	return dirPath, notesPath, nil
}

func initializeManagedNotes(dirPath, notesPath string, t Task) error {
	// Concurrent runs may start the same task. Publish a complete header
	// without ever truncating notes that another run has started using.
	f, err := os.CreateTemp(dirPath, ".notes-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := fmt.Fprintf(f, "# %s — Automation Notes\n\n- Task ID: `%s`\n- Owner: `%s`\n\n## Run Notes\n", t.Name, t.ID, t.OwnerKind)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err := os.Link(f.Name(), notesPath); !os.IsExist(err) {
		return err
	}
	return nil
}
