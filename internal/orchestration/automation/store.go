package automation

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"sable/internal/appenv"
	"sable/internal/protocol"
)

//go:embed schema.sql
var schemaSQL string

const (
	automationSchemaVersion = 1
	automationApplicationID = 0x53424155 // "SBAU" (Sable Automation)
	maxRunsHistoryKeep      = 200
)

var (
	ErrVersion             = errors.New("unsupported automation database schema version")
	ErrNotFound            = errors.New("automation not found")
	ErrInvalid             = errors.New("invalid automation configuration")
	ErrForbidden           = errors.New("automation operation forbidden")
	ErrRecursiveAutomation = errors.New("automation runs cannot create new automations")
	ErrPendingGrant        = errors.New("automation has unapproved pending grant")
	ErrConflict            = errors.New("automation revision conflict")
)

// RunRecord is one persisted row in automation_runs.
type RunRecord struct {
	ID                string    `json:"id"`
	TaskID            string    `json:"taskId"`
	OwnerKind         OwnerKind `json:"ownerKind"`
	SessionID         string    `json:"sessionId,omitempty"`
	RunID             string    `json:"runId,omitempty"`
	ProjectRoot       string    `json:"projectRoot,omitempty"`
	Manual            bool      `json:"manual,omitempty"`
	SessionConfig     string    `json:"sessionConfig,omitempty"`
	Status            string    `json:"status"` // running | done | error | cancelled | interrupted | needs_attention | skipped
	Error             string    `json:"error,omitempty"`
	Summary           string    `json:"summary,omitempty"`
	ContextUsageRatio float64   `json:"contextUsageRatio,omitempty"`
	AttentionNotified bool      `json:"attentionNotified,omitempty"`
	StartAt           int64     `json:"startAt"`
	EndAt             int64     `json:"endAt,omitempty"`
}

// Delivery is one persisted row in automation_deliveries (used for durable bot/workspace dispatch outbox).
type Delivery struct {
	Sequence        int64     `json:"sequence"`
	ID              string    `json:"id"`
	TaskID          string    `json:"taskId"`
	OwnerKind       OwnerKind `json:"ownerKind"`
	TeamID          string    `json:"teamId,omitempty"`
	BotID           string    `json:"botId,omitempty"`
	ContextID       string    `json:"contextId,omitempty"`
	TaskRevision    int64     `json:"taskRevision"`
	BotRevision     int64     `json:"botRevision,omitempty"`
	Manual          bool      `json:"manual,omitempty"`
	State           string    `json:"state"` // pending | accepted | completed | failed | cancelled
	RunID           string    `json:"runId,omitempty"`
	Payload         string    `json:"payload,omitempty"`
	CancelRequested bool      `json:"cancelRequested,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	CreatedAt       int64     `json:"createdAt"`
	AcceptedAt      int64     `json:"acceptedAt,omitempty"`
	UpdatedAt       int64     `json:"updatedAt"`
}

// ListFilter filters automation queries.
type ListFilter struct {
	OwnerKind       OwnerKind `json:"ownerKind,omitempty"`
	OwnerID         string    `json:"ownerId,omitempty"`
	TeamID          string    `json:"teamId,omitempty"`
	ProjectRoot     string    `json:"projectRoot,omitempty"`
	Enabled         *bool     `json:"enabled,omitempty"`
	IncludeArchived bool      `json:"includeArchived,omitempty"`
}

// DefaultDBPath returns ~/.sable(-dev|-test)/automation.db.
func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, appenv.DataDirName(), "automation.db"), nil
}

// Store persists unified automations, runs, and deliveries in SQLite.
type Store struct {
	db     *sql.DB
	reader *sql.DB
	path   string
}

// Open opens or initializes the unified automation SQLite database at path.
func Open(ctx context.Context, path string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("automation database path must be absolute")
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err == nil {
		_ = f.Close()
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}

	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	q := u.Query()
	q.Set("_txlock", "immediate")
	q.Add("_pragma", "foreign_keys=ON")
	q.Add("_pragma", "busy_timeout=5000")
	q.Add("_pragma", "synchronous=FULL")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*Store, error) { _ = db.Close(); return nil, err }

	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version < 0 || version > automationSchemaVersion {
		return fail(ErrVersion)
	}
	var appID int
	if err = db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return fail(err)
	}
	if (version != 0 && appID != automationApplicationID) || (version == 0 && appID != 0) {
		return fail(errors.New("database is not a Sable automation store"))
	}
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return fail(err)
	}
	if integrity != "ok" {
		return fail(fmt.Errorf("automation database integrity: %s", integrity))
	}
	if err = os.Chmod(path, 0o600); err != nil {
		return fail(err)
	}
	if version == 0 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", automationApplicationID)); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", automationSchemaVersion)); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if err := tx.Commit(); err != nil {
			return fail(err)
		}
	}
	var journal string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journal); err != nil {
		return fail(err)
	}
	if journal != "wal" {
		return fail(errors.New("automation database did not enter WAL mode"))
	}

	q.Set("mode", "ro")
	q.Del("_txlock")
	u.RawQuery = q.Encode()
	reader, err := sql.Open("sqlite", u.String())
	if err != nil {
		return fail(err)
	}
	return &Store{db: db, reader: reader, path: path}, nil
}

// Close closes both SQLite connections.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var first error
	if s.reader != nil {
		if err := s.reader.Close(); err != nil && first == nil {
			first = err
		}
	}
	if s.db != nil {
		if err := s.db.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Path returns the SQLite database file path.
func (s *Store) Path() string { return s.path }

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func timeToMS(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func msToTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

type rowScanner interface {
	Scan(dest ...any) error
}

const taskColumns = `id,owner_kind,owner_id,team_id,actor,name,prompt,project_root,model,sched,minutes,at_spec,day_of_week,day_of_month,active_start,active_end,weekdays_json,time_zone,session_mode,source_session_id,last_session_id,last_session_config,last_context_usage_ratio,grant_json,grant_status,pending_grant_json,result_attention_mode,max_runs,run_count,run_once,enabled,archived,consecutive_failures,needs_attention,attention_reason,missed_since,last_run_at,next_due_at,last_err,revision,config_revision,bot_revision,created_at,updated_at`

func scanTask(row rowScanner) (Task, error) {
	var (
		t                Task
		ownerKind        string
		sched            string
		weekdaysJSON     string
		sessionMode      string
		grantJSON        string
		grantStatus      string
		pendingGrantJSON string
		attentionMode    string
		runOnce          int
		enabled          int
		archived         int
		needsAttention   int
		lastRunMS        int64
		nextDueMS        int64
	)
	err := row.Scan(
		&t.ID, &ownerKind, &t.OwnerID, &t.TeamID, &t.Actor,
		&t.Name, &t.Prompt, &t.ProjectRoot, &t.Model, &sched,
		&t.Minutes, &t.At, &t.DayOfWeek, &t.DayOfMonth,
		&t.ActiveStart, &t.ActiveEnd, &weekdaysJSON, &t.TimeZone,
		&sessionMode, &t.SourceSessionID, &t.LastSessionID, &t.LastSessionConfig,
		&t.LastContextUsageRatio, &grantJSON, &grantStatus, &pendingGrantJSON,
		&attentionMode, &t.MaxRuns, &t.RunCount, &runOnce, &enabled, &archived,
		&t.ConsecutiveFailures, &needsAttention, &t.AttentionReason,
		&t.MissedSince, &lastRunMS, &nextDueMS, &t.LastErr,
		&t.Revision, &t.ConfigRevision, &t.BotRevision, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return Task{}, err
	}
	t.OwnerKind = OwnerKind(ownerKind)
	t.Sched = Schedule(sched)
	t.SessionMode = SessionMode(sessionMode)
	t.GrantStatus = GrantStatus(grantStatus)
	t.ResultAttentionMode = AttentionMode(attentionMode)
	t.RunOnce = runOnce == 1
	t.Enabled = enabled == 1
	t.Archived = archived == 1
	t.NeedsAttention = needsAttention == 1
	t.LastRun = msToTime(lastRunMS)
	t.NextDue = msToTime(nextDueMS)
	if weekdaysJSON != "" && weekdaysJSON != "[]" {
		_ = json.Unmarshal([]byte(weekdaysJSON), &t.Weekdays)
	}
	if grantJSON != "" {
		var g protocol.AutomationGrant
		if err := json.Unmarshal([]byte(grantJSON), &g); err == nil {
			t.Grant = &g
		}
	}
	if pendingGrantJSON != "" {
		var pg protocol.AutomationGrant
		if err := json.Unmarshal([]byte(pendingGrantJSON), &pg); err == nil {
			t.PendingGrant = &pg
		}
	}
	return t, nil
}

func saveTaskTx(ctx context.Context, tx *sql.Tx, t Task) error {
	t.NormalizeDefaults()
	weekdaysBytes := []byte("[]")
	if len(t.Weekdays) > 0 {
		var err error
		weekdaysBytes, err = json.Marshal(t.Weekdays)
		if err != nil {
			return err
		}
	}
	grantJSON := ""
	if t.Grant != nil {
		b, err := json.Marshal(t.Grant)
		if err != nil {
			return err
		}
		grantJSON = string(b)
	}
	pendingGrantJSON := ""
	if t.PendingGrant != nil {
		b, err := json.Marshal(t.PendingGrant)
		if err != nil {
			return err
		}
		pendingGrantJSON = string(b)
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO automations(
  id,owner_kind,owner_id,team_id,actor,name,prompt,project_root,model,sched,
  minutes,at_spec,day_of_week,day_of_month,active_start,active_end,weekdays_json,time_zone,
  session_mode,source_session_id,last_session_id,last_session_config,last_context_usage_ratio,
  grant_json,grant_status,pending_grant_json,result_attention_mode,
  max_runs,run_count,run_once,enabled,archived,consecutive_failures,needs_attention,attention_reason,
  missed_since,last_run_at,next_due_at,last_err,revision,config_revision,bot_revision,created_at,updated_at
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  owner_kind=excluded.owner_kind,
  owner_id=excluded.owner_id,
  team_id=excluded.team_id,
  actor=excluded.actor,
  name=excluded.name,
  prompt=excluded.prompt,
  project_root=excluded.project_root,
  model=excluded.model,
  sched=excluded.sched,
  minutes=excluded.minutes,
  at_spec=excluded.at_spec,
  day_of_week=excluded.day_of_week,
  day_of_month=excluded.day_of_month,
  active_start=excluded.active_start,
  active_end=excluded.active_end,
  weekdays_json=excluded.weekdays_json,
  time_zone=excluded.time_zone,
  session_mode=excluded.session_mode,
  source_session_id=excluded.source_session_id,
  last_session_id=excluded.last_session_id,
  last_session_config=excluded.last_session_config,
  last_context_usage_ratio=excluded.last_context_usage_ratio,
  grant_json=excluded.grant_json,
  grant_status=excluded.grant_status,
  pending_grant_json=excluded.pending_grant_json,
  result_attention_mode=excluded.result_attention_mode,
  max_runs=excluded.max_runs,
  run_count=excluded.run_count,
  run_once=excluded.run_once,
  enabled=excluded.enabled,
  archived=excluded.archived,
  consecutive_failures=excluded.consecutive_failures,
  needs_attention=excluded.needs_attention,
  attention_reason=excluded.attention_reason,
  missed_since=excluded.missed_since,
  last_run_at=excluded.last_run_at,
  next_due_at=excluded.next_due_at,
  last_err=excluded.last_err,
  revision=excluded.revision,
  config_revision=excluded.config_revision,
  bot_revision=excluded.bot_revision,
  updated_at=excluded.updated_at`,
		t.ID, string(t.OwnerKind), t.OwnerID, t.TeamID, t.Actor,
		t.Name, t.Prompt, t.ProjectRoot, t.Model, string(t.Sched),
		t.Minutes, t.At, t.DayOfWeek, t.DayOfMonth,
		t.ActiveStart, t.ActiveEnd, string(weekdaysBytes), t.TimeZone,
		string(t.SessionMode), t.SourceSessionID, t.LastSessionID, t.LastSessionConfig,
		t.LastContextUsageRatio, grantJSON, string(t.GrantStatus), pendingGrantJSON,
		string(t.ResultAttentionMode), t.MaxRuns, t.RunCount, boolToInt(t.RunOnce),
		boolToInt(t.Enabled), boolToInt(t.Archived), t.ConsecutiveFailures,
		boolToInt(t.NeedsAttention), t.AttentionReason, t.MissedSince,
		timeToMS(t.LastRun), timeToMS(t.NextDue), t.LastErr,
		t.Revision, t.ConfigRevision, t.BotRevision, t.CreatedAt, t.UpdatedAt,
	)
	return err
}

// Upsert inserts a new task or updates an existing task while enforcing Plan 05
// invariants:
//   - Changing MaxRuns automatically resets RunCount to 0.
//   - Re-enabling a completed task (RunOnce or RunCount>=MaxRuns) automatically
//     resets quota (RunCount=0, RunOnce=false) and ConsecutiveFailures=0.
//   - A task with GrantStatus==GrantPending cannot be enabled until approved.
func (s *Store) Upsert(ctx context.Context, t Task, now time.Time) (Task, error) {
	t.NormalizeDefaults()
	if err := Validate(t); err != nil {
		return Task{}, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	if strings.TrimSpace(t.ID) == "" {
		t.ID = newID("auto")
	}
	nowMS := now.UnixMilli()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()

	old, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", t.ID))
	existed := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Task{}, err
	}

	if existed {
		t.CreatedAt = old.CreatedAt
		t.Revision = old.Revision + 1
		t.ConfigRevision = old.ConfigRevision + 1
		t.MissedSince = old.MissedSince
		if t.TimeZone == "" {
			t.TimeZone = old.TimeZone
		}
		if t.SourceSessionID == "" {
			t.SourceSessionID = old.SourceSessionID
		}
		t.LastRun = old.LastRun
		t.LastSessionID = old.LastSessionID
		t.LastSessionConfig = old.LastSessionConfig
		t.LastContextUsageRatio = old.LastContextUsageRatio
		t.RunCount = old.RunCount
		t.RunOnce = old.RunOnce
		t.ConsecutiveFailures = old.ConsecutiveFailures

		// Plan 05: changing maxRuns resets runCount automatically.
		if t.MaxRuns != old.MaxRuns {
			t.RunCount = 0
		}
		// Plan 05: re-enabling a completed task resets quota & consecutive failures.
		if t.Enabled && !old.Enabled && old.IsCompleted() {
			t.RunCount = 0
			t.RunOnce = false
			t.ConsecutiveFailures = 0
			t.NeedsAttention = false
			t.AttentionReason = ""
		}
		// Recompute NextDue when schedule changed or NextDue is zero/in-past on enable.
		schedChanged := t.Sched != old.Sched || t.Minutes != old.Minutes || t.At != old.At ||
			t.DayOfWeek != old.DayOfWeek || t.DayOfMonth != old.DayOfMonth ||
			t.ActiveStart != old.ActiveStart || t.ActiveEnd != old.ActiveEnd ||
			t.TimeZone != old.TimeZone || !intSlicesEqual(t.Weekdays, old.Weekdays)
		if schedChanged || t.NextDue.IsZero() || (t.Enabled && !old.Enabled && t.NextDue.Before(now)) {
			t.NextDue = NextTrigger(t, now)
		}
	} else {
		t.CreatedAt = nowMS
		t.Revision = 1
		t.ConfigRevision = 1
		if t.TimeZone == "" {
			t.TimeZone = DefaultTimeZone(now)
		}
		if t.NextDue.IsZero() {
			t.NextDue = NextTrigger(t, now)
		}
	}

	if t.GrantStatus == GrantPending {
		t.Enabled = false
	}
	t.UpdatedAt = nowMS

	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return t, nil
}

func intSlicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Get loads a single automation task by ID.
func (s *Store) Get(ctx context.Context, id string) (Task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	return t, err
}

// List returns automations matching filter ordered by owner_kind, created_at DESC, id.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Task, error) {
	var conds []string
	var args []any
	if !f.IncludeArchived {
		conds = append(conds, "archived=0")
	}
	if f.OwnerKind != "" {
		conds = append(conds, "owner_kind=?")
		args = append(args, string(f.OwnerKind))
	}
	if f.OwnerID != "" {
		conds = append(conds, "owner_id=?")
		args = append(args, f.OwnerID)
	}
	if f.TeamID != "" {
		conds = append(conds, "team_id=?")
		args = append(args, f.TeamID)
	}
	if f.ProjectRoot != "" {
		conds = append(conds, "project_root=?")
		args = append(args, f.ProjectRoot)
	}
	if f.Enabled != nil {
		conds = append(conds, "enabled=?")
		args = append(args, boolToInt(*f.Enabled))
	}
	query := "SELECT " + taskColumns + " FROM automations"
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY archived ASC, created_at DESC, id ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Delete removes an automation task (and cascaded runs/deliveries).
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM automations WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Pause disables a task without modifying its NextDue.
func (s *Store) Pause(ctx context.Context, id string, now time.Time) (Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	t.Enabled = false
	t.Revision++
	t.UpdatedAt = now.UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	return t, tx.Commit()
}

// Resume re-enables a task. Plan 05: re-enabling a completed task automatically
// resets quota (RunCount=0, RunOnce=false) and ConsecutiveFailures=0.
// Refuses to enable a task whose GrantStatus is GrantPending.
func (s *Store) Resume(ctx context.Context, id string, now time.Time) (Task, error) {
	if now.IsZero() {
		now = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	if t.GrantStatus == GrantPending {
		return Task{}, ErrPendingGrant
	}
	if t.IsCompleted() {
		t.RunCount = 0
		t.RunOnce = false
	}
	t.Enabled = true
	t.NeedsAttention = false
	t.AttentionReason = ""
	t.ConsecutiveFailures = 0
	if t.NextDue.IsZero() || t.NextDue.Before(now) {
		t.NextDue = NextTrigger(t, now)
	}
	t.Revision++
	t.UpdatedAt = now.UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	return t, tx.Commit()
}

// ApprovePendingGrant promotes PendingGrant into active Grant after explicit user confirmation.
func (s *Store) ApprovePendingGrant(ctx context.Context, id string, enable bool, now time.Time) (Task, error) {
	if now.IsZero() {
		now = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	if t.PendingGrant != nil {
		g := *t.PendingGrant
		g.TaskID = t.ID
		t.Grant = &g
		t.PendingGrant = nil
	}
	t.GrantStatus = GrantApproved
	t.NeedsAttention = false
	t.AttentionReason = ""
	if enable {
		t.Enabled = true
		if t.NextDue.IsZero() || t.NextDue.Before(now) {
			t.NextDue = NextTrigger(t, now)
		}
	}
	t.Revision++
	t.ConfigRevision++
	t.UpdatedAt = now.UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	return t, tx.Commit()
}

// RejectPendingGrant discards PendingGrant and retains the existing safe baseline Grant.
func (s *Store) RejectPendingGrant(ctx context.Context, id string, now time.Time) (Task, error) {
	if now.IsZero() {
		now = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	t.PendingGrant = nil
	t.GrantStatus = GrantApproved
	t.NeedsAttention = false
	t.AttentionReason = ""
	t.Revision++
	t.UpdatedAt = now.UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	return t, tx.Commit()
}

// ReleaseSession clears LastSessionID on any task bound to sessionID (user takeover).
func (s *Store) ReleaseSession(ctx context.Context, sessionID string, now time.Time) error {
	if strings.TrimSpace(sessionID) == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE automations SET last_session_id='', last_session_config='', last_context_usage_ratio=0, updated_at=? WHERE last_session_id=?`,
		now.UnixMilli(), sessionID,
	)
	return err
}

// DismissMissed clears the sleep-miss indicator if it still matches since.
func (s *Store) DismissMissed(ctx context.Context, id string, since int64, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE automations SET missed_since=0, updated_at=? WHERE id=? AND missed_since=?`,
		now.UnixMilli(), id, since,
	)
	return err
}

// RecoverDue marks overdue schedules as missed (setting MissedSince) and advances
// NextDue without replaying a backlog. Expired one-shot tasks become disabled + needs_attention.
func (s *Store) RecoverDue(ctx context.Context, id string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !t.Enabled || t.NextDue.IsZero() || t.NextDue.After(now) {
		return nil
	}
	if t.Sched == Once {
		t.Enabled = false
		t.NeedsAttention = true
		t.AttentionReason = "一次性任务已过期，请手动运行"
		t.LastErr = t.AttentionReason
	} else {
		if t.MissedSince == 0 {
			t.MissedSince = t.NextDue.UnixMilli()
		}
		t.NextDue = NextTrigger(t, now)
	}
	t.UpdatedAt = now.UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Run history persistence ---

// InsertRun records a new automation run and prunes history beyond 200 per task.
func (s *Store) InsertRun(ctx context.Context, r RunRecord) error {
	if r.ID == "" {
		r.ID = newID("arun")
	}
	if r.OwnerKind == "" {
		r.OwnerKind = OwnerWorkspace
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `
INSERT INTO automation_runs(id,task_id,owner_kind,session_id,run_id,project_root,manual,session_config,status,error,summary,context_usage_ratio,attention_notified,start_at,end_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.TaskID, string(r.OwnerKind), r.SessionID, r.RunID, r.ProjectRoot,
		boolToInt(r.Manual), r.SessionConfig, r.Status, r.Error, r.Summary,
		r.ContextUsageRatio, boolToInt(r.AttentionNotified), r.StartAt, r.EndAt,
	)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
DELETE FROM automation_runs WHERE task_id=? AND id NOT IN (
  SELECT id FROM automation_runs WHERE task_id=? ORDER BY start_at DESC, id DESC LIMIT ?
)`, r.TaskID, r.TaskID, maxRunsHistoryKeep)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateRun updates an existing run record (binding session/run IDs or settling status).
func (s *Store) UpdateRun(ctx context.Context, r RunRecord) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE automation_runs
SET session_id=?, run_id=?, status=?, error=?, summary=?, context_usage_ratio=?, attention_notified=?, end_at=?
WHERE id=?`,
		r.SessionID, r.RunID, r.Status, r.Error, r.Summary, r.ContextUsageRatio, boolToInt(r.AttentionNotified), r.EndAt, r.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRuns lists run history for taskID ordered newest-first.
func (s *Store) ListRuns(ctx context.Context, taskID string, limit int) ([]RunRecord, error) {
	if limit <= 0 || limit > maxRunsHistoryKeep {
		limit = maxRunsHistoryKeep
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id,task_id,owner_kind,session_id,run_id,project_root,manual,session_config,status,error,summary,context_usage_ratio,attention_notified,start_at,end_at
FROM automation_runs WHERE task_id=? ORDER BY start_at DESC, id DESC LIMIT ?`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunRecord{}
	for rows.Next() {
		var r RunRecord
		var ownerKind string
		var manual, notified int
		if err := rows.Scan(
			&r.ID, &r.TaskID, &ownerKind, &r.SessionID, &r.RunID, &r.ProjectRoot,
			&manual, &r.SessionConfig, &r.Status, &r.Error, &r.Summary,
			&r.ContextUsageRatio, &notified, &r.StartAt, &r.EndAt,
		); err != nil {
			return nil, err
		}
		r.OwnerKind = OwnerKind(ownerKind)
		r.Manual = manual == 1
		r.AttentionNotified = notified == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkInterruptedRuns marks any runs still in 'running' status as 'interrupted' on startup.
func (s *Store) MarkInterruptedRuns(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE automation_runs
SET status='interrupted', error='应用退出或连接中断', end_at=?
WHERE status='running'`, now.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// FindTaskIDByRunOrSession resolves the automation task ID owning a live run or session.
func (s *Store) FindTaskIDByRunOrSession(ctx context.Context, runID, sessionID string) (string, error) {
	var taskID string
	if runID != "" {
		err := s.db.QueryRowContext(ctx, `SELECT task_id FROM automation_runs WHERE run_id=? ORDER BY start_at DESC LIMIT 1`, runID).Scan(&taskID)
		if err == nil {
			return taskID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if sessionID != "" {
		err := s.db.QueryRowContext(ctx, `SELECT task_id FROM automation_runs WHERE session_id=? ORDER BY start_at DESC LIMIT 1`, sessionID).Scan(&taskID)
		if err == nil {
			return taskID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	return "", ErrNotFound
}

// FinishRun atomically merges runtime outcomes into the latest task configuration.
// Manual runs preserve NextDue; UI edits during execution are never clobbered.
func (s *Store) FinishRun(ctx context.Context, taskID string, at time.Time, record RunRecord, manual bool) (Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()

	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM automations WHERE id=?", taskID))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, nil
	}
	if err != nil {
		return Task{}, err
	}

	t.LastErr = record.Error
	if record.Status == "done" || record.Status == "error" {
		t.LastRun = at
		t.RunCount++
		if record.Status == "error" {
			t.ConsecutiveFailures++
		} else {
			t.ConsecutiveFailures = 0
		}
	}
	if record.SessionID != "" {
		t.LastSessionID = record.SessionID
		t.LastSessionConfig = record.SessionConfig
		t.LastContextUsageRatio = record.ContextUsageRatio
	}
	if record.Status == "needs_attention" || record.Status == "interrupted" {
		t.NeedsAttention = true
		if record.Error != "" {
			t.AttentionReason = record.Error
		}
	} else if record.Status == "done" && t.GrantStatus != GrantPending {
		t.NeedsAttention = false
		t.AttentionReason = ""
	}
	if !manual && t.Sched != Once {
		t.NextDue = NextTrigger(t, at)
	}
	if t.Sched == Once && (record.Status == "done" || record.Status == "error") {
		t.RunOnce = true
		t.NextDue = time.Time{}
	}
	if t.NeedsAttention || t.RunOnce || t.ConsecutiveFailures >= MaxConsecutiveFailures || (t.MaxRuns > 0 && t.RunCount >= t.MaxRuns) {
		t.Enabled = false
	}
	t.UpdatedAt = time.Now().UnixMilli()
	if err := saveTaskTx(ctx, tx, t); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return t, nil
}

// --- Unified Deliveries Outbox (workspace & bot) ---

// EnqueueDelivery inserts a pending delivery into automation_deliveries.
func (s *Store) EnqueueDelivery(ctx context.Context, d Delivery, now time.Time) (Delivery, error) {
	if d.ID == "" {
		d.ID = newID("adel")
	}
	if d.OwnerKind == "" {
		d.OwnerKind = OwnerWorkspace
	}
	if d.State == "" {
		d.State = "pending"
	}
	nowMS := now.UnixMilli()
	d.CreatedAt = nowMS
	d.UpdatedAt = nowMS
	res, err := s.db.ExecContext(ctx, `
INSERT INTO automation_deliveries(id,task_id,owner_kind,team_id,bot_id,context_id,task_revision,bot_revision,manual,state,run_id,payload,cancel_requested,reason,created_at,accepted_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.TaskID, string(d.OwnerKind), d.TeamID, d.BotID, d.ContextID,
		d.TaskRevision, d.BotRevision, boolToInt(d.Manual), d.State, d.RunID,
		d.Payload, boolToInt(d.CancelRequested), d.Reason, d.CreatedAt, d.AcceptedAt, d.UpdatedAt,
	)
	if err != nil {
		return Delivery{}, err
	}
	seq, _ := res.LastInsertId()
	d.Sequence = seq
	return d, nil
}

// ListPendingDeliveries lists pending deliveries ordered by sequence ASC.
func (s *Store) ListPendingDeliveries(ctx context.Context, ownerKind OwnerKind) ([]Delivery, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if ownerKind != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT sequence,id,task_id,owner_kind,team_id,bot_id,context_id,task_revision,bot_revision,manual,state,run_id,payload,cancel_requested,reason,created_at,accepted_at,updated_at
FROM automation_deliveries WHERE state='pending' AND owner_kind=? ORDER BY sequence ASC`, string(ownerKind))
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT sequence,id,task_id,owner_kind,team_id,bot_id,context_id,task_revision,bot_revision,manual,state,run_id,payload,cancel_requested,reason,created_at,accepted_at,updated_at
FROM automation_deliveries WHERE state='pending' ORDER BY sequence ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var ok string
		var manual, cancelReq int
		if err := rows.Scan(
			&d.Sequence, &d.ID, &d.TaskID, &ok, &d.TeamID, &d.BotID, &d.ContextID,
			&d.TaskRevision, &d.BotRevision, &manual, &d.State, &d.RunID,
			&d.Payload, &cancelReq, &d.Reason, &d.CreatedAt, &d.AcceptedAt, &d.UpdatedAt,
		); err != nil {
			return nil, err
		}
		d.OwnerKind = OwnerKind(ok)
		d.Manual = manual == 1
		d.CancelRequested = cancelReq == 1
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateDeliveryState transitions a delivery row state.
func (s *Store) UpdateDeliveryState(ctx context.Context, id, state, runID, reason string, now time.Time) error {
	acceptedAt := int64(0)
	if state == "accepted" {
		acceptedAt = now.UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE automation_deliveries
SET state=?,
    run_id=CASE WHEN ?<>'' THEN ? ELSE run_id END,
    reason=CASE WHEN ?<>'' THEN ? ELSE reason END,
    accepted_at=CASE WHEN ?>0 THEN ? ELSE accepted_at END,
    updated_at=?
WHERE id=?`,
		state, runID, runID, reason, reason, acceptedAt, acceptedAt, now.UnixMilli(), id,
	)
	return err
}
