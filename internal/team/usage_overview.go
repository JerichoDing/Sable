package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sort"

	"mygo-pilot/internal/protocol"
)

// UsageTotals counts evidence items, not invoices or inferred model calls.
// Unknown includes one marker for each record with no assistant/attempt evidence.
// Records is populated for sources and Bots; model groups count evidence only.
type UsageTotals struct {
	Records, Known, Unknown                      int64
	Tokens, Input, Output, CacheRead, CacheWrite int64
}
type UsageOverviewRow struct {
	ID, Name   string
	Main, Side UsageTotals
}
type UsageOverview struct {
	UndatedMain  int64
	Main, Side   UsageTotals
	Bots, Models []UsageOverviewRow
}

func addUsageNumber(dst *int64, n int64) error {
	if n < 0 || *dst > math.MaxInt64-n {
		return errors.New("用量计数超出可显示范围")
	}
	*dst += n
	return nil
}
func (t *UsageTotals) evidence(u *protocol.UsageEvidence) error {
	// A missing/invalid/zero total is not a free call. Do not invent a total by
	// adding provider counters whose cache semantics may differ.
	if u == nil || u.Status != "sdk" || u.TotalTokens <= 0 || validateUsage(u) != nil {
		t.Unknown++
		return nil
	}
	t.Known++
	for _, p := range []struct {
		dst *int64
		n   int64
	}{{&t.Tokens, u.TotalTokens}, {&t.Input, u.Input}, {&t.Output, u.Output}, {&t.CacheRead, u.CacheRead}, {&t.CacheWrite, u.CacheWrite}} {
		if err := addUsageNumber(p.dst, p.n); err != nil {
			return err
		}
	}
	return nil
}

// UsageOverview reads the entire team's persisted evidence in one transaction.
// Only Main may inspect across contexts. No SDK transcript scan, migration,
// timestamp approximation, price inference or pagination is involved.
func (s *Store) UsageOverview(ctx context.Context, teamID, actor string) (UsageOverview, error) {
	return s.UsageOverviewSince(ctx, teamID, actor, 0)
}

func (s *Store) UsageOverviewSince(ctx context.Context, teamID, actor string, sinceMS int64) (out UsageOverview, err error) {
	bots, models := map[string]*UsageOverviewRow{}, map[string]*UsageOverviewRow{}
	row := func(m map[string]*UsageOverviewRow, id, name string) *UsageOverviewRow {
		if m[id] == nil {
			m[id] = &UsageOverviewRow{ID: id, Name: name}
		}
		return m[id]
	}
	record := func(bot, name string, side bool, items []*protocol.UsageEvidence) error {
		b := row(bots, bot, name)
		total, bt := &out.Main, &b.Main
		if side {
			total, bt = &out.Side, &b.Side
		}
		total.Records++
		bt.Records++
		if len(items) == 0 {
			items = []*protocol.UsageEvidence{nil}
		}
		for _, u := range items {
			model := ""
			if u != nil {
				model = u.Model
			}
			m := row(models, model, model)
			mt := &m.Main
			if side {
				mt = &m.Side
			}
			for _, dst := range []*UsageTotals{total, bt, mt} {
				if e := dst.evidence(u); e != nil {
					return e
				}
			}
		}
		return nil
	}
	err = s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, teamID, actor); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT c.bot_id,b.name,coalesce(e.evidence,''),coalesce(rt.created_at,0)
  FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
  JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id
  LEFT JOIN run_execution e ON e.team_id=r.team_id AND e.run_id=r.id
  LEFT JOIN run_timestamps rt ON rt.team_id=r.team_id AND rt.run_id=r.id
  WHERE r.team_id=?`, teamID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bot, name, raw string
			var createdAt int64
			if err = rows.Scan(&bot, &name, &raw, &createdAt); err != nil {
				rows.Close()
				return err
			}
			if createdAt == 0 {
				out.UndatedMain++
			}
			if sinceMS > 0 && createdAt < sinceMS {
				continue
			}
			var items []*protocol.UsageEvidence
			if raw != "" {
				var e RunExecution
				if err = json.Unmarshal([]byte(raw), &e); err != nil {
					rows.Close()
					return err
				}
				for _, m := range e.Messages {
					if m.Role == "assistant" {
						items = append(items, m.Usage)
					}
				}
			}
			if err = record(bot, name, false, items); err != nil {
				rows.Close()
				return err
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `SELECT c.bot_id,b.name,q.result FROM side_questions q JOIN contexts c ON c.team_id=q.team_id AND c.id=q.context_id JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id WHERE q.team_id=? AND (?=0 OR q.created_at>=?)`, teamID, sinceMS, sinceMS)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var bot, name, raw string
			if err = rows.Scan(&bot, &name, &raw); err != nil {
				return err
			}
			var items []*protocol.UsageEvidence
			if raw != "" {
				var r protocol.SideQuestionResponse
				if err = json.Unmarshal([]byte(raw), &r); err != nil {
					return err
				}
				for i := range r.Attempts {
					items = append(items, &r.Attempts[i])
				}
			}
			if err = record(bot, name, true, items); err != nil {
				return err
			}
		}
		return rows.Err()
	})
	if err != nil {
		return UsageOverview{}, err
	}
	sorted := func(m map[string]*UsageOverviewRow) []UsageOverviewRow {
		result := make([]UsageOverviewRow, 0, len(m))
		for _, r := range m {
			result = append(result, *r)
		}
		// Compare sources separately to avoid overflowing a combined integer.
		sort.Slice(result, func(i, j int) bool {
			a, b := result[i], result[j]
			if a.Main.Tokens != b.Main.Tokens {
				return a.Main.Tokens > b.Main.Tokens
			}
			if a.Side.Tokens != b.Side.Tokens {
				return a.Side.Tokens > b.Side.Tokens
			}
			return a.ID < b.ID
		})
		return result
	}
	out.Bots, out.Models = sorted(bots), sorted(models)
	return
}
