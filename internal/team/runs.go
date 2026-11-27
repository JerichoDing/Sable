package team

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"sable/internal/protocol"
)

type Run struct {
	Team, ID, Context, Request, State, Payload string
	ResumeOf                                   string
	Generation                                 int64
}
type RunRequest struct {
	// A Host binding must still match at acceptance; edits cannot race between
	// resolving configuration and committing an executing Run.
	ExpectedBotRevision               int64
	Team, Actor, ID, Context, Request string
	ResumeOf                          string
	Payload                           json.RawMessage
	delivery                          string
	automationDelivery                string
}

func canonicalPayload(raw json.RawMessage) (string, string, error) {
	// Preserve number precision and sort nested object keys as well.
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil || value == nil || !json.Valid(raw) {
		return "", "", errors.New("run payload must be a JSON object")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return string(data), hex.EncodeToString(sum[:]), nil
}

// AcceptRun commits intent before dispatch. Repeating a request returns its
// original run; reusing that key with a different context/payload is an error.
func (s *Store) AcceptRun(ctx context.Context, req RunRequest) (Run, bool, error) {
	var result Run
	reused := false
	if !scopeID.MatchString(req.ID) || req.Request == "" {
		return result, false, errors.New("invalid run/request ID")
	}
	payload, hash, err := canonicalPayload(req.Payload)
	if err != nil {
		return result, false, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var bot string
		var generation int64
		if err := tx.QueryRowContext(ctx, "SELECT bot_id,generation FROM contexts WHERE team_id=? AND id=?", req.Team, req.Context).Scan(&bot, &generation); err != nil {
			return err
		}
		if err := authorizeDeliveryContext(ctx, tx, req.Team, req.Actor, req.Context, req.delivery, false); err != nil {
			return err
		}
		var oldHash string
		err := tx.QueryRowContext(ctx, "SELECT id,context_id,state,generation,request_payload,payload_hash,coalesce(resume_of,'') FROM runs WHERE team_id=? AND request_id=?", req.Team, req.Request).Scan(&result.ID, &result.Context, &result.State, &result.Generation, &result.Payload, &oldHash, &result.ResumeOf)
		if err == nil {
			if oldHash != hash || result.Context != req.Context || result.ResumeOf != req.ResumeOf {
				return ErrConflict
			}
			result.Team, result.Request = req.Team, req.Request
			reused = true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if req.ExpectedBotRevision != 0 {
			var revision int64
			if err := tx.QueryRowContext(ctx, "SELECT revision FROM bots WHERE team_id=? AND id=?", req.Team, bot).Scan(&revision); err != nil {
				return err
			}
			if revision != req.ExpectedBotRevision {
				return ErrConflict
			}
		}
		if req.ResumeOf != "" {
			var sourceContext, sourceState string
			if err := tx.QueryRowContext(ctx, "SELECT context_id,state FROM runs WHERE team_id=? AND id=?", req.Team, req.ResumeOf).Scan(&sourceContext, &sourceState); err != nil {
				return err
			}
			if sourceContext != req.Context || (sourceState != "abandoned" && sourceState != "failed" && sourceState != "cancelled") {
				return ErrConflict
			}
		}
		var busy int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE team_id=? AND context_id=? AND state IN ('accepted','running','cancelling','interrupted','needs_attention')", req.Team, req.Context).Scan(&busy); err != nil {
			return err
		}
		if busy != 0 {
			return ErrContextBusy
		}
		result = Run{Team: req.Team, ID: req.ID, Context: req.Context, Request: req.Request, State: "accepted", Generation: generation, Payload: payload, ResumeOf: req.ResumeOf}
		if _, err = tx.ExecContext(ctx, "INSERT INTO runs(team_id,id,context_id,request_id,payload_hash,request_payload,generation,state,resume_of) VALUES (?,?,?,?,?,?,?,'accepted',NULLIF(?,''))", req.Team, req.ID, req.Context, req.Request, hash, payload, generation, req.ResumeOf); err != nil {
			return err
		}
		if req.delivery != "" {
			if err := acceptGroupDelivery(ctx, tx, req, payload); err != nil {
				return err
			}
		}
		if req.automationDelivery != "" {
			if err := acceptAutomationDelivery(ctx, tx, req, payload); err != nil {
				return err
			}
		}
		return audit(ctx, tx, req.Team, req.Actor, "accept_run", req.ID, req.Request)
	})
	if err != nil {
		return Run{}, false, err
	}
	return result, reused, nil
}

type MessageRef struct{ ID, Role, SDKEntry string }
type RunEvent struct {
	Team, Run, State     string
	Generation, Sequence int64
	Messages             []MessageRef
	Execution            *RunExecution
}

// RecordEvent is a host-only API for validated sidecar/reconciliation results.
// A contiguous sequence, state and all SDK message references commit together.
func (s *Store) RecordEvent(ctx context.Context, e RunEvent) error {
	return s.recordEvent(ctx, e, "")
}

// Choose the sequence once. Retrying an append with the same sequence and
// payload lets recordEvent recognize a previously committed event.
func (s *Store) appendHostEvent(ctx context.Context, e RunEvent, actor string) error {
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0)+1 FROM run_events WHERE team_id=? AND run_id=?", e.Team, e.Run).Scan(&e.Sequence); err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		err := s.recordEvent(ctx, e, actor)
		var sqliteErr interface{ Code() int }
		if attempt >= 2 || !errors.As(err, &sqliteErr) {
			return err
		}
		switch sqliteErr.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
		default:
			return err
		}
	}
}

func (s *Store) recordEvent(ctx context.Context, e RunEvent, dispatchActor string) error {
	if e.Sequence <= 0 {
		return ErrConflict
	}
	payload, err := json.Marshal(e.Messages)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var contextID string
		var generation int64
		if err := tx.QueryRowContext(ctx, "SELECT context_id,generation FROM runs WHERE team_id=? AND id=?", e.Team, e.Run).Scan(&contextID, &generation); err != nil {
			return err
		}
		if generation != e.Generation {
			return ErrConflict
		}
		// The transition into execution is the dispatch authorization point. A
		// role change during asynchronous SDK creation cannot reuse stale ACLs.
		if dispatchActor != "" {
			if err := authorizeAutomationRun(ctx, tx, e.Team, dispatchActor, e.Run); err != nil {
				return err
			}
			var cancelled int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM group_deliveries d JOIN goal_posts p ON p.team_id=d.team_id AND p.post_id=d.post_id JOIN goals g ON g.team_id=p.team_id AND g.id=p.goal_id WHERE d.team_id=? AND d.run_id=? AND g.state IN ('cancelled','completed')`, e.Team, e.Run).Scan(&cancelled); err != nil {
				return err
			}
			if cancelled > 0 {
				return ErrForbidden
			}
			var delivery string
			if err := tx.QueryRowContext(ctx, "SELECT id FROM group_deliveries WHERE team_id=? AND run_id=?", e.Team, e.Run).Scan(&delivery); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := authorizeDeliveryContext(ctx, tx, e.Team, dispatchActor, contextID, delivery, true); err != nil {
				return err
			}
			var group string
			err := tx.QueryRowContext(ctx, `SELECT p.group_id FROM group_deliveries d JOIN group_posts p ON p.team_id=d.team_id AND p.id=d.post_id WHERE d.team_id=? AND d.run_id=?`, e.Team, e.Run).Scan(&group)
			if err == nil {
				handoff, authErr := authorizeHandoffDelivery(ctx, tx, e.Team, dispatchActor, contextID, delivery, true)
				if authErr != nil {
					return authErr
				}
				if !handoff {
					if err := groupAuthority(ctx, tx, e.Team, dispatchActor, group, true); err != nil {
						return err
					}
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		var state, priorPayload string
		err := tx.QueryRowContext(ctx, "SELECT kind,payload FROM run_events WHERE team_id=? AND run_id=? AND sequence=?", e.Team, e.Run, e.Sequence).Scan(&state, &priorPayload)
		if err == nil {
			if state == e.State && priorPayload == string(payload) {
				return saveRunExecution(ctx, tx, e.Team, e.Run, e.Execution)
			}
			return ErrConflict
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var currentState string
		if err := tx.QueryRowContext(ctx, "SELECT state FROM runs WHERE team_id=? AND id=?", e.Team, e.Run).Scan(&currentState); err != nil {
			return err
		}
		if terminal(currentState) {
			return ErrConflict
		}
		var sequence int64
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0) FROM run_events WHERE team_id=? AND run_id=?", e.Team, e.Run).Scan(&sequence); err != nil {
			return err
		}
		if e.Sequence != sequence+1 {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "UPDATE runs SET state=? WHERE team_id=? AND id=?", e.State, e.Team, e.Run); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO run_events VALUES (?,?,?,?,?,?)", e.Team, e.Run, e.Sequence, e.Generation, e.State, string(payload)); err != nil {
			return err
		}
		for _, m := range e.Messages {
			if m.ID == "" || m.SDKEntry == "" {
				return errors.New("empty message reference")
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO message_ledger VALUES (?,?,?,?,?,?) ON CONFLICT(team_id,context_id,message_id) DO NOTHING", e.Team, contextID, e.Run, m.ID, m.Role, m.SDKEntry); err != nil {
				return err
			}
			var owner, role, entry string
			if err := tx.QueryRowContext(ctx, "SELECT run_id,role,sdk_entry_id FROM message_ledger WHERE team_id=? AND context_id=? AND message_id=?", e.Team, contextID, m.ID).Scan(&owner, &role, &entry); err != nil {
				return err
			}
			if owner != e.Run || role != m.Role || entry != m.SDKEntry {
				return ErrConflict
			}
		}
		if err := saveRunExecution(ctx, tx, e.Team, e.Run, e.Execution); err != nil {
			return err
		}
		return audit(ctx, tx, e.Team, "host", "run_"+e.State, e.Run, "")
	})
}

func (s *Store) hasMessageRefs(ctx context.Context, r Run, refs []protocol.RunMessageRef) (bool, error) {
	for _, ref := range refs {
		var owner, role, entry string
		err := s.db.QueryRowContext(ctx, "SELECT run_id,role,sdk_entry_id FROM message_ledger WHERE team_id=? AND context_id=? AND message_id=?", r.Team, r.Context, ref.EntryID).Scan(&owner, &role, &entry)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if owner != r.ID || role != ref.Role || entry != ref.EntryID {
			return false, ErrConflict
		}
	}
	return true, nil
}

func (s *Store) Run(ctx context.Context, team, id string) (Run, error) {
	r := Run{Team: team, ID: id}
	err := s.db.QueryRowContext(ctx, "SELECT context_id,request_id,state,generation,request_payload,coalesce(resume_of,'') FROM runs WHERE team_id=? AND id=?", team, id).Scan(&r.Context, &r.Request, &r.State, &r.Generation, &r.Payload, &r.ResumeOf)
	return r, err
}

func finalRuntimeOutcome(state string) bool {
	return state == "succeeded" || state == "failed" || state == "cancelled"
}

func uncertainOutcome(state string) bool {
	return state == "interrupted" || state == "needs_attention"
}

func runtimeOutcome(state string) bool {
	return finalRuntimeOutcome(state) || uncertainOutcome(state)
}

func terminal(state string) bool {
	return finalRuntimeOutcome(state) || state == "abandoned"
}

// RecoverInterrupted is called by the exclusive AgentHost only after the old
// transport has been stopped. Opening a second Store does not cancel live work.
// Unknown results continue to occupy their context; never replay automatically.
func (s *Store) RecoverInterrupted(ctx context.Context, team string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE runs SET state='interrupted' WHERE team_id=? AND state IN ('accepted','running','cancelling')", team)
		if err != nil {
			return err
		}
		return audit(ctx, tx, team, "host", "recover_interrupted", team, "")
	})
}

func (s *Store) recoverAll(ctx context.Context) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE side_questions SET state='interrupted',error='应用已重启，未完成的侧边问答没有重发',finished_at=? WHERE state='answering'", time.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit(team_id,actor,action,subject,request_id,detail)
 SELECT team_id,'host','recover_interrupted',id,request_id,'{}' FROM runs WHERE state IN ('accepted','running','cancelling')`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE runs SET state='interrupted' WHERE state IN ('accepted','running','cancelling')")
		return err
	})
}
