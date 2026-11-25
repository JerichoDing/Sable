// Package collab implements Go's authoritative Collaboration Coordinator,
// SQLite persistence, zero-polling Notifier, fair-waterline result budgeting,
// and NativeBridge host for child Agent delegations.
package collab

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
	collabSchemaVersion = 1
	collabApplicationID = 0x5342434C // "SBCL" (Sable Collaboration)
)

var (
	ErrVersion             = errors.New("unsupported collaboration database schema version")
	ErrNotFound            = errors.New("delegation not found")
	ErrInvalid             = errors.New("invalid collaboration request")
	ErrForbidden           = errors.New("collaboration action forbidden")
	ErrTeamBotForbidden    = errors.New("team bot sessions cannot spawn delegations; use team collaboration tools")
	ErrRecursiveDelegation = errors.New("delegation child sessions cannot spawn nested delegations")
	ErrScopeBudgetExceeded = errors.New("collaboration scope budget exceeded")
	ErrNotBlocked          = errors.New("delegation is not waiting on a question")
	ErrNotSettled          = errors.New("collaboration children have not settled")
)

// Status represents a delegation lifecycle state.
type Status string

const (
	StatusPending     Status = "pending"
	StatusRunning     Status = "running"
	StatusBlocked     Status = "blocked"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusStopped     Status = "stopped"
	StatusInterrupted Status = "interrupted"
)

// IsTerminal reports whether s is a finished delegation state.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusStopped, StatusInterrupted:
		return true
	default:
		return false
	}
}

// IsActive reports whether s currently consumes an active child session/slot.
func (s Status) IsActive() bool {
	return s == StatusRunning || s == StatusBlocked
}

// DelegationGrant defines child session permissions inherited from the parent.
type DelegationGrant struct {
	ReadOnly     bool `json:"readOnly"`
	AllowAskUser bool `json:"allowAskUser"`
}

// Blocker captures a pending ask_user question from a child session.
type Blocker struct {
	QuestionID string              `json:"questionId"`
	Questions  []protocol.Question `json:"questions"`
	CreatedAt  int64               `json:"createdAt"`
}

// Scope tracks the turn and wall-clock budget for a parent's collaboration scope.
type Scope struct {
	ScopeID         string `json:"scopeId"`
	ParentSessionID string `json:"parentSessionId"`
	TurnsUsed       int    `json:"turnsUsed"`
	Active          bool   `json:"active"`
	CreatedAt       int64  `json:"createdAt"`
	ExpiresAt       int64  `json:"expiresAt"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// Delegation is the durable Go record of a collaboration child session.
type Delegation struct {
	ID                  string          `json:"id"`
	ParentSessionID     string          `json:"parentSessionId"`
	ChildSessionID      string          `json:"childSessionId,omitempty"`
	ScopeID             string          `json:"scopeId"`
	Title               string          `json:"title,omitempty"`
	Role                string          `json:"role"`
	ModelID             string          `json:"modelId,omitempty"`
	ThinkingLevel       string          `json:"thinkingLevel,omitempty"`
	NextThinkingLevel   string          `json:"nextThinkingLevel,omitempty"`
	Status              Status          `json:"status"`
	Task                string          `json:"task"`
	ExpectedOutput      string          `json:"expectedOutput,omitempty"`
	ProjectRoot         string          `json:"projectRoot,omitempty"`
	AttachedDirs        []string        `json:"attachedDirs,omitempty"`
	ResultText          string          `json:"resultText,omitempty"`
	ResultPreview       string          `json:"resultPreview,omitempty"`
	Error               string          `json:"error,omitempty"`
	TurnCount           int             `json:"turnCount"`
	Drained             bool            `json:"drained"`
	ContinuationPending bool            `json:"continuationPending"`
	Grant               DelegationGrant `json:"grant"`
	Blocker             *Blocker        `json:"blocker,omitempty"`
	CreatedAt           int64           `json:"createdAt"`
	StartedAt           int64           `json:"startedAt,omitempty"`
	EndedAt             int64           `json:"endedAt,omitempty"`
	UpdatedAt           int64           `json:"updatedAt"`
}

// DefaultDBPath returns ~/.sable(-dev|-test)/collab.db.
func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, appenv.DataDirName(), "collab.db"), nil
}

// Store persists collaboration scopes, delegations, and idempotency cache in SQLite.
type Store struct {
	db     *sql.DB
	reader *sql.DB
	path   string
}

// Open opens or initializes the SQLite collaboration store at path (must be absolute).
func Open(ctx context.Context, path string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("collab database path must be absolute")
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
	if version < 0 || version > collabSchemaVersion {
		return fail(ErrVersion)
	}
	var appID int
	if err = db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return fail(err)
	}
	if (version != 0 && appID != collabApplicationID) || (version == 0 && appID != 0) {
		return fail(errors.New("database is not a Sable collaboration store"))
	}
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return fail(err)
	}
	if integrity != "ok" {
		return fail(fmt.Errorf("collab database integrity: %s", integrity))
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
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", collabApplicationID)); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", collabSchemaVersion)); err != nil {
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
		return fail(errors.New("collab database did not enter WAL mode"))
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

// Close closes both read and write SQLite handles.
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

// Path returns the database file path.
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

type rowScanner interface {
	Scan(dest ...any) error
}

const delegationColumns = `id,parent_session_id,child_session_id,scope_id,title,role,model_id,thinking_level,next_thinking_level,status,task,expected_output,project_root,attached_dirs_json,result_text,result_preview,error,turn_count,drained,continuation_pending,grant_read_only,grant_allow_ask_user,blocker_question_id,blocker_questions_json,blocker_created_at,created_at,started_at,ended_at,updated_at`

func scanDelegation(row rowScanner) (Delegation, error) {
	var (
		d                   Delegation
		status              string
		attachedJSON        string
		drained             int
		continuationPending int
		grantReadOnly       int
		grantAllowAskUser   int
		blockerQID          string
		blockerQJSON        string
		blockerCreatedAt    int64
	)
	err := row.Scan(
		&d.ID, &d.ParentSessionID, &d.ChildSessionID, &d.ScopeID,
		&d.Title, &d.Role, &d.ModelID, &d.ThinkingLevel, &d.NextThinkingLevel,
		&status, &d.Task, &d.ExpectedOutput, &d.ProjectRoot, &attachedJSON,
		&d.ResultText, &d.ResultPreview, &d.Error, &d.TurnCount,
		&drained, &continuationPending, &grantReadOnly, &grantAllowAskUser,
		&blockerQID, &blockerQJSON, &blockerCreatedAt,
		&d.CreatedAt, &d.StartedAt, &d.EndedAt, &d.UpdatedAt,
	)
	if err != nil {
		return Delegation{}, err
	}
	d.Status = Status(status)
	d.Drained = drained == 1
	d.ContinuationPending = continuationPending == 1
	d.Grant = DelegationGrant{
		ReadOnly:     grantReadOnly == 1,
		AllowAskUser: grantAllowAskUser == 1,
	}
	if attachedJSON != "" && attachedJSON != "[]" {
		_ = json.Unmarshal([]byte(attachedJSON), &d.AttachedDirs)
	}
	if blockerQID != "" {
		var qs []protocol.Question
		if blockerQJSON != "" {
			_ = json.Unmarshal([]byte(blockerQJSON), &qs)
		}
		d.Blocker = &Blocker{
			QuestionID: blockerQID,
			Questions:  qs,
			CreatedAt:  blockerCreatedAt,
		}
	}
	return d, nil
}

// EnsureActiveScope returns the parent's current active scope, creating one if
// none exists. Existing expired scopes are preserved for enforcement unless
// explicitly reset via ResetScope.
func (s *Store) EnsureActiveScope(ctx context.Context, parentSessionID string, now time.Time, ttl time.Duration) (Scope, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Scope{}, err
	}
	defer func() { _ = tx.Rollback() }()

	sc, err := getActiveScopeTx(ctx, tx, parentSessionID)
	if err == nil {
		return sc, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Scope{}, err
	}
	nowMS := now.UnixMilli()
	sc = Scope{
		ScopeID:         newID("scp"),
		ParentSessionID: parentSessionID,
		TurnsUsed:       0,
		Active:          true,
		CreatedAt:       nowMS,
		ExpiresAt:       now.Add(ttl).UnixMilli(),
		UpdatedAt:       nowMS,
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO delegation_scopes(scope_id,parent_session_id,turns_used,active,created_at,expires_at,updated_at) VALUES(?,?,0,1,?,?,?)`,
		sc.ScopeID, sc.ParentSessionID, sc.CreatedAt, sc.ExpiresAt, sc.UpdatedAt)
	if err != nil {
		return Scope{}, err
	}
	if err := tx.Commit(); err != nil {
		return Scope{}, err
	}
	return sc, nil
}

// GetActiveScope fetches the active scope for parentSessionID, if any.
func (s *Store) GetActiveScope(ctx context.Context, parentSessionID string) (Scope, bool, error) {
	var sc Scope
	var active int
	err := s.db.QueryRowContext(ctx,
		`SELECT scope_id,parent_session_id,turns_used,active,created_at,expires_at,updated_at FROM delegation_scopes WHERE parent_session_id=? AND active=1 ORDER BY updated_at DESC LIMIT 1`,
		parentSessionID,
	).Scan(&sc.ScopeID, &sc.ParentSessionID, &sc.TurnsUsed, &active, &sc.CreatedAt, &sc.ExpiresAt, &sc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Scope{}, false, nil
	}
	if err != nil {
		return Scope{}, false, err
	}
	sc.Active = active == 1
	return sc, true, nil
}

// ResetScope archives the current active scope and starts a fresh scope for parentSessionID.
func (s *Store) ResetScope(ctx context.Context, parentSessionID string, now time.Time, ttl time.Duration) (Scope, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Scope{}, err
	}
	defer func() { _ = tx.Rollback() }()
	nowMS := now.UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE delegation_scopes SET active=0, updated_at=? WHERE parent_session_id=? AND active=1`, nowMS, parentSessionID); err != nil {
		return Scope{}, err
	}
	sc := Scope{
		ScopeID:         newID("scp"),
		ParentSessionID: parentSessionID,
		TurnsUsed:       0,
		Active:          true,
		CreatedAt:       nowMS,
		ExpiresAt:       now.Add(ttl).UnixMilli(),
		UpdatedAt:       nowMS,
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO delegation_scopes(scope_id,parent_session_id,turns_used,active,created_at,expires_at,updated_at) VALUES(?,?,0,1,?,?,?)`,
		sc.ScopeID, sc.ParentSessionID, sc.CreatedAt, sc.ExpiresAt, sc.UpdatedAt); err != nil {
		return Scope{}, err
	}
	if err := tx.Commit(); err != nil {
		return Scope{}, err
	}
	return sc, nil
}

func getActiveScopeTx(ctx context.Context, tx *sql.Tx, parentSessionID string) (Scope, error) {
	var sc Scope
	var active int
	err := tx.QueryRowContext(ctx,
		`SELECT scope_id,parent_session_id,turns_used,active,created_at,expires_at,updated_at FROM delegation_scopes WHERE parent_session_id=? AND active=1 ORDER BY updated_at DESC LIMIT 1`,
		parentSessionID,
	).Scan(&sc.ScopeID, &sc.ParentSessionID, &sc.TurnsUsed, &active, &sc.CreatedAt, &sc.ExpiresAt, &sc.UpdatedAt)
	if err != nil {
		return Scope{}, err
	}
	sc.Active = active == 1
	return sc, nil
}

// ConsumeScopeTurns atomically checks the 128-turn / 2h budget and increments turns_used.
func (s *Store) ConsumeScopeTurns(ctx context.Context, parentSessionID string, delta int, maxTurns int, ttl time.Duration, now time.Time) (Scope, error) {
	if delta < 1 {
		return Scope{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Scope{}, err
	}
	defer func() { _ = tx.Rollback() }()

	nowMS := now.UnixMilli()
	sc, err := getActiveScopeTx(ctx, tx, parentSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		sc = Scope{
			ScopeID:         newID("scp"),
			ParentSessionID: parentSessionID,
			TurnsUsed:       0,
			Active:          true,
			CreatedAt:       nowMS,
			ExpiresAt:       now.Add(ttl).UnixMilli(),
			UpdatedAt:       nowMS,
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO delegation_scopes(scope_id,parent_session_id,turns_used,active,created_at,expires_at,updated_at) VALUES(?,?,0,1,?,?,?)`,
			sc.ScopeID, sc.ParentSessionID, sc.CreatedAt, sc.ExpiresAt, sc.UpdatedAt); err != nil {
			return Scope{}, err
		}
	} else if err != nil {
		return Scope{}, err
	}

	if nowMS >= sc.ExpiresAt {
		return Scope{}, fmt.Errorf("%w: collaboration scope exceeded 2h duration limit", ErrScopeBudgetExceeded)
	}
	if sc.TurnsUsed+delta > maxTurns {
		return Scope{}, fmt.Errorf("%w: collaboration scope turn limit reached (%d/%d)", ErrScopeBudgetExceeded, sc.TurnsUsed, maxTurns)
	}
	sc.TurnsUsed += delta
	sc.UpdatedAt = nowMS
	if _, err := tx.ExecContext(ctx, `UPDATE delegation_scopes SET turns_used=?, updated_at=? WHERE scope_id=?`, sc.TurnsUsed, sc.UpdatedAt, sc.ScopeID); err != nil {
		return Scope{}, err
	}
	if err := tx.Commit(); err != nil {
		return Scope{}, err
	}
	return sc, nil
}

// SaveDelegation inserts or updates a delegation record.
func (s *Store) SaveDelegation(ctx context.Context, d Delegation) error {
	attachedBytes, err := json.Marshal(d.AttachedDirs)
	if err != nil {
		return err
	}
	if len(d.AttachedDirs) == 0 {
		attachedBytes = []byte("[]")
	}
	var blockerQID, blockerQJSON string
	var blockerCreatedAt int64
	if d.Blocker != nil {
		blockerQID = d.Blocker.QuestionID
		blockerCreatedAt = d.Blocker.CreatedAt
		b, err := json.Marshal(d.Blocker.Questions)
		if err != nil {
			return err
		}
		blockerQJSON = string(b)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO delegations(
  id,parent_session_id,child_session_id,scope_id,title,role,model_id,thinking_level,next_thinking_level,
  status,task,expected_output,project_root,attached_dirs_json,result_text,result_preview,error,
  turn_count,drained,continuation_pending,grant_read_only,grant_allow_ask_user,
  blocker_question_id,blocker_questions_json,blocker_created_at,created_at,started_at,ended_at,updated_at
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  child_session_id=excluded.child_session_id,
  scope_id=excluded.scope_id,
  title=excluded.title,
  role=excluded.role,
  model_id=excluded.model_id,
  thinking_level=excluded.thinking_level,
  next_thinking_level=excluded.next_thinking_level,
  status=excluded.status,
  task=excluded.task,
  expected_output=excluded.expected_output,
  project_root=excluded.project_root,
  attached_dirs_json=excluded.attached_dirs_json,
  result_text=excluded.result_text,
  result_preview=excluded.result_preview,
  error=excluded.error,
  turn_count=excluded.turn_count,
  drained=excluded.drained,
  continuation_pending=excluded.continuation_pending,
  grant_read_only=excluded.grant_read_only,
  grant_allow_ask_user=excluded.grant_allow_ask_user,
  blocker_question_id=excluded.blocker_question_id,
  blocker_questions_json=excluded.blocker_questions_json,
  blocker_created_at=excluded.blocker_created_at,
  started_at=excluded.started_at,
  ended_at=excluded.ended_at,
  updated_at=excluded.updated_at`,
		d.ID, d.ParentSessionID, d.ChildSessionID, d.ScopeID,
		d.Title, d.Role, d.ModelID, d.ThinkingLevel, d.NextThinkingLevel,
		string(d.Status), d.Task, d.ExpectedOutput, d.ProjectRoot, string(attachedBytes),
		d.ResultText, d.ResultPreview, d.Error,
		d.TurnCount, boolToInt(d.Drained), boolToInt(d.ContinuationPending),
		boolToInt(d.Grant.ReadOnly), boolToInt(d.Grant.AllowAskUser),
		blockerQID, blockerQJSON, blockerCreatedAt,
		d.CreatedAt, d.StartedAt, d.EndedAt, d.UpdatedAt,
	)
	return err
}

// GetDelegation loads a delegation by ID.
func (s *Store) GetDelegation(ctx context.Context, id string) (Delegation, error) {
	d, err := scanDelegation(s.db.QueryRowContext(ctx, "SELECT "+delegationColumns+" FROM delegations WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Delegation{}, ErrNotFound
	}
	return d, err
}

// GetDelegationByChild loads a delegation by its child session ID.
func (s *Store) GetDelegationByChild(ctx context.Context, childSessionID string) (Delegation, error) {
	if strings.TrimSpace(childSessionID) == "" {
		return Delegation{}, ErrNotFound
	}
	d, err := scanDelegation(s.db.QueryRowContext(ctx, "SELECT "+delegationColumns+" FROM delegations WHERE child_session_id=? ORDER BY updated_at DESC LIMIT 1", childSessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return Delegation{}, ErrNotFound
	}
	return d, err
}

// ListByParent returns delegations for parentSessionID. If scopeID != "", results
// are filtered to that scope. Ordered newest-first (created_at DESC, id DESC).
func (s *Store) ListByParent(ctx context.Context, parentSessionID, scopeID string) ([]Delegation, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if scopeID != "" {
		rows, err = s.db.QueryContext(ctx, "SELECT "+delegationColumns+" FROM delegations WHERE parent_session_id=? AND scope_id=? ORDER BY created_at DESC, id DESC", parentSessionID, scopeID)
	} else {
		rows, err = s.db.QueryContext(ctx, "SELECT "+delegationColumns+" FROM delegations WHERE parent_session_id=? ORDER BY created_at DESC, id DESC", parentSessionID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delegation{}
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListPendingByParent returns queued pending delegations in FIFO order (created_at ASC, id ASC).
func (s *Store) ListPendingByParent(ctx context.Context, parentSessionID string) ([]Delegation, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+delegationColumns+" FROM delegations WHERE parent_session_id=? AND status='pending' ORDER BY created_at ASC, id ASC", parentSessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Delegation
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CountActiveByParent counts delegations in running or blocked states.
func (s *Store) CountActiveByParent(ctx context.Context, parentSessionID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM delegations WHERE parent_session_id=? AND status IN ('running','blocked')`, parentSessionID).Scan(&n)
	return n, err
}

// CountPendingOrActiveByParent counts pending, running, or blocked delegations.
func (s *Store) CountPendingOrActiveByParent(ctx context.Context, parentSessionID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM delegations WHERE parent_session_id=? AND status IN ('pending','running','blocked')`, parentSessionID).Scan(&n)
	return n, err
}

// MarkDrained marks the given delegation IDs as drained=1.
func (s *Store) MarkDrained(ctx context.Context, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	nowMS := now.UnixMilli()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE delegations SET drained=1, updated_at=? WHERE id=?`, nowMS, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EvictCompleted enforces the completed retention cap (default 200 per parent),
// evicting only oldest terminal rows where drained=1 AND continuation_pending=0.
func (s *Store) EvictCompleted(ctx context.Context, parentSessionID string, maxRetained int) (int, error) {
	if maxRetained <= 0 {
		return 0, nil
	}
	var totalTerminal int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM delegations WHERE parent_session_id=? AND status IN ('completed','failed','stopped','interrupted')`, parentSessionID).Scan(&totalTerminal); err != nil {
		return 0, err
	}
	excess := totalTerminal - maxRetained
	if excess <= 0 {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, `
DELETE FROM delegations WHERE id IN (
  SELECT id FROM delegations
  WHERE parent_session_id=?
    AND status IN ('completed','failed','stopped','interrupted')
    AND drained=1
    AND continuation_pending=0
  ORDER BY updated_at ASC, id ASC
  LIMIT ?
)`, parentSessionID, excess)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ReconcileInterrupted marks any non-terminal delegations persisted before a
// process restart as interrupted, preserving child_session_id for continue_delegation.
func (s *Store) ReconcileInterrupted(ctx context.Context, now time.Time) (int, error) {
	nowMS := now.UnixMilli()
	res, err := s.db.ExecContext(ctx, `
UPDATE delegations
SET status='interrupted',
    error='应用重启，子会话已中断，可用 continue_delegation 续跑',
    blocker_question_id='',
    blocker_questions_json='',
    blocker_created_at=0,
    ended_at=CASE WHEN ended_at=0 THEN ? ELSE ended_at END,
    updated_at=?
WHERE status IN ('pending','running','blocked')`, nowMS, nowMS)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// GetIdempotentResponse retrieves a cached toolCallId response for parentSessionID.
func (s *Store) GetIdempotentResponse(ctx context.Context, parentSessionID, toolCallID string) (string, bool, error) {
	if strings.TrimSpace(toolCallID) == "" {
		return "", false, nil
	}
	var raw string
	err := s.db.QueryRowContext(ctx,
		`SELECT response_json FROM delegation_idempotency WHERE parent_session_id=? AND tool_call_id=?`,
		parentSessionID, toolCallID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return raw, true, nil
}

// PutIdempotentResponse persists a toolCallId response and trims cache per parent to maxEntries (512).
func (s *Store) PutIdempotentResponse(ctx context.Context, parentSessionID, toolCallID, action, responseJSON string, now time.Time, maxEntries int) error {
	if strings.TrimSpace(toolCallID) == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO delegation_idempotency(parent_session_id,tool_call_id,action,response_json,created_at) VALUES(?,?,?,?,?)`,
		parentSessionID, toolCallID, action, responseJSON, now.UnixMilli(),
	)
	if err != nil {
		return err
	}
	if maxEntries > 0 {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM delegation_idempotency WHERE parent_session_id=?`, parentSessionID).Scan(&count); err != nil {
			return err
		}
		if excess := count - maxEntries; excess > 0 {
			if _, err := tx.ExecContext(ctx, `
DELETE FROM delegation_idempotency WHERE (parent_session_id, tool_call_id) IN (
  SELECT parent_session_id, tool_call_id FROM delegation_idempotency
  WHERE parent_session_id=?
  ORDER BY created_at ASC, tool_call_id ASC
  LIMIT ?
)`, parentSessionID, excess); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
