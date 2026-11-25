package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sable/internal/protocol"
	"strings"
)

// RunExecution contains SDK references and numerical/tool metadata only. SDK
// transcripts remain the sole authority for message/tool bodies. Missing
// evidence (old receipt, crash, unreported usage) is never a zero-cost run.
type RunExecution struct {
	Capabilities *protocol.ExecutionCapabilities `json:"capabilities,omitempty"`
	Messages     []protocol.RunMessageRef        `json:"messages,omitempty"`
}
type RunUsage struct {
	Sequence   int64
	Run, State string
	Execution  *RunExecution
	Automation *protocol.AutomationGrant
}

func validateUsage(u *protocol.UsageEvidence) error {
	if u == nil {
		return nil
	}
	if len(u.Model) > 512 || len(u.ResponseModel) > 512 || len(u.StopReason) > 64 || (u.Status != "sdk" && u.Status != "unknown") {
		return ErrConflict
	}
	positive := false
	for _, n := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.TotalTokens} {
		if n < 0 || n > 9007199254740991 {
			return ErrConflict
		}
		positive = positive || n > 0
	}
	if u.Status == "sdk" && !positive {
		return ErrConflict
	}
	if u.SDKCostUSD != nil && (math.IsNaN(*u.SDKCostUSD) || math.IsInf(*u.SDKCostUSD, 0) || *u.SDKCostUSD < 0) {
		return ErrConflict
	}
	return nil
}
func isPascalCaseMcpTool(name string) bool {
	if len(name) == 0 || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		ch := name[i]
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

func saveRunExecution(ctx context.Context, tx *sql.Tx, team, run string, e *RunExecution) error {
	if e == nil {
		return nil
	}
	if c := e.Capabilities; c != nil {
		if c.BotRevision < 0 || c.BotRevision > 9007199254740991 || len(c.Assigned) > 128 || (len(c.Assigned) > 0 && c.BotRevision == 0) {
			return ErrConflict
		}
		assigned := map[string]bool{}
		assignedMCP := map[string]bool{}
		for _, ref := range c.Assigned {
			if !validCapabilityName(ref.Name) || assigned[ref.Name] || (ref.Kind != "skill" && ref.Kind != "mcp") || ref.Revision < 1 || ref.Revision > 9007199254740991 {
				return ErrConflict
			}
			assigned[ref.Name] = true
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM capability_revisions r JOIN capabilities c ON c.team_id=r.team_id AND c.name=r.name WHERE r.team_id=? AND r.name=? AND r.revision=? AND c.kind=? AND (c.kind<>'mcp' OR json_extract(r.definition,'$.approved')=1))`, team, ref.Name, ref.Revision, ref.Kind).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrConflict
			}
			if ref.Kind == "mcp" {
				assignedMCP[ref.Name] = true
			}
		}
		if len(c.AdvertisedTools) > 2048 || len(c.MCPToolServers) > 2048 {
			return ErrConflict
		}
		seen := map[string]bool{}
		for _, name := range c.AdvertisedTools {
			if name == "" || len(name) > 256 || seen[name] {
				return ErrConflict
			}
			seen[name] = true
			if c.BotRevision > 0 && strings.HasPrefix(name, "mcp_") {
				return ErrConflict
			}
		}
		for tool, server := range c.MCPToolServers {
			if !isPascalCaseMcpTool(tool) || !seen[tool] || server == "" || len(server) > 64 {
				return ErrConflict
			}
			if c.BotRevision > 0 && (c.ReadOnly || !assignedMCP[server]) {
				return ErrConflict
			}
		}
		if c.BotRevision > 0 {
			for _, name := range c.AdvertisedTools {
				if isPascalCaseMcpTool(name) {
					server, ok := c.MCPToolServers[name]
					if !ok || c.ReadOnly || !assignedMCP[server] {
						return ErrConflict
					}
				}
			}
		}
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM message_ledger WHERE team_id=? AND run_id=?", team, run).Scan(&count); err != nil {
		return err
	}
	if count != len(e.Messages) {
		return ErrConflict
	}
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM runs WHERE team_id=? AND id=?", team, run).Scan(&state); err != nil {
		return err
	}
	if state != "succeeded" && state != "failed" && state != "cancelled" && state != "interrupted" && state != "needs_attention" {
		return ErrConflict
	}
	seenEntries := map[string]bool{}
	for _, m := range e.Messages {
		if seenEntries[m.EntryID] {
			return ErrConflict
		}
		seenEntries[m.EntryID] = true
		var owner, role string
		if err := tx.QueryRowContext(ctx, "SELECT run_id,role FROM message_ledger WHERE team_id=? AND sdk_entry_id=? AND run_id=?", team, m.EntryID, run).Scan(&owner, &role); err != nil {
			return err
		}
		if role != m.Role || owner != run {
			return ErrConflict
		}
		if m.Usage != nil {
			if m.Role != "assistant" {
				return ErrConflict
			}
			if err := validateUsage(m.Usage); err != nil {
				return err
			}
		}
		if m.Tool != nil && (m.Role != "tool" || m.Tool.Name == "" || len(m.Tool.Name) > 256 || m.Tool.CallID == "" || len(m.Tool.CallID) > 512) {
			return ErrConflict
		}
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO run_execution(team_id,run_id,evidence) VALUES(?,?,?) ON CONFLICT(team_id,run_id) DO NOTHING", team, run, string(raw)); err != nil {
		return err
	}
	var stored string
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM run_execution WHERE team_id=? AND run_id=?", team, run).Scan(&stored); err != nil {
		return err
	}
	if stored != string(raw) {
		return ErrConflict
	}
	return nil
}

// RunUsagePage includes runs with no evidence. Its sequence cursor is scoped to
// the authorized Context, not a mutable timestamp. No grand total is advertised
// for this partial page or for unreported/legacy calls.
func (s *Store) RunUsagePage(ctx context.Context, team, actor, contextID string, before int64, limit int) (out []RunUsage, err error) {
	if before < 0 || limit < 1 || limit > 100 {
		return nil, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := authorizeContext(ctx, tx, team, actor, contextID, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT r.rowid,r.id,r.state,r.request_payload,coalesce(e.evidence,'') FROM runs r LEFT JOIN run_execution e ON e.team_id=r.team_id AND e.run_id=r.id WHERE r.team_id=? AND r.context_id=? AND (?=0 OR r.rowid<?) ORDER BY r.rowid DESC LIMIT ?`, team, contextID, before, before, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RunUsage
			var payload, raw string
			if err := rows.Scan(&r.Sequence, &r.Run, &r.State, &payload, &raw); err != nil {
				return err
			}
			if raw != "" {
				r.Execution = &RunExecution{}
				if err := json.Unmarshal([]byte(raw), r.Execution); err != nil {
					return err
				}
			}
			var prompt struct {
				Automation *protocol.AutomationGrant `json:"automation"`
			}
			if err := json.Unmarshal([]byte(payload), &prompt); err != nil {
				return errors.New("invalid stored run payload")
			}
			r.Automation = prompt.Automation
			out = append(out, r)
		}
		return rows.Err()
	})
	return
}

// SideUsagePage is independently paged; it includes interrupted requests with
// missing attempts, so an absent provider report cannot disappear from the UI.
func (s *Store) SideUsagePage(ctx context.Context, team, actor, contextID string, before int64, limit int) (out []SideQuestion, err error) {
	if before < 0 || limit < 1 || limit > 100 {
		return nil, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := authorizeContext(ctx, tx, team, actor, contextID, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND context_id=? AND (?=0 OR sequence<?) ORDER BY sequence DESC LIMIT ?", team, contextID, before, before, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			q, err := scanSideQuestion(rows)
			if err != nil {
				return err
			}
			out = append(out, q)
		}
		return rows.Err()
	})
	return
}
