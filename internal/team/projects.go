package team

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// These feature-owned tables do not alter Pi transcripts or existing team
// identities. Both relationship changes and context creation use team.db's
// transaction and authorization boundary.
func initProjectBindings(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS project_bot_links (
		team_id TEXT NOT NULL, project_root TEXT NOT NULL, bot_id TEXT NOT NULL,
		PRIMARY KEY(team_id, project_root, bot_id),
		FOREIGN KEY(team_id,bot_id) REFERENCES bots(team_id,id) ON DELETE CASCADE
	) STRICT;
	CREATE TABLE IF NOT EXISTS project_contexts (
		team_id TEXT NOT NULL, context_id TEXT NOT NULL, project_root TEXT NOT NULL,
		PRIMARY KEY(team_id, context_id),
		FOREIGN KEY(team_id,context_id) REFERENCES contexts(team_id,id)
	) STRICT;
	CREATE TRIGGER IF NOT EXISTS immutable_project_context BEFORE UPDATE OF team_id,context_id,project_root ON project_contexts
	BEGIN SELECT RAISE(ABORT, 'project context identity is immutable'); END;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SetProjectBots replaces only future eligibility; existing context bindings
// remain immutable and readable after the relationship is removed.
func (s *Store) SetProjectBots(ctx context.Context, teamID, actor, root string, expected, bots []string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, teamID, actor); err != nil {
			return err
		}
		project, err := s.groupDirectory(ctx, tx, teamID, root)
		if err != nil || project == "" {
			if err != nil {
				return err
			}
			return ErrGroupConfig
		}
		seen := make(map[string]bool, len(bots))
		for _, bot := range bots {
			if seen[bot] || !scopeID.MatchString(bot) {
				return ErrConflict
			}
			seen[bot] = true
		}
		rows, err := tx.QueryContext(ctx, "SELECT bot_id FROM project_bot_links WHERE team_id=? AND project_root=? ORDER BY bot_id", teamID, project)
		if err != nil {
			return err
		}
		var current []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			current = append(current, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		prior, desired := slices.Clone(expected), slices.Clone(bots)
		slices.Sort(prior)
		slices.Sort(desired)
		if slices.Equal(current, desired) {
			return nil
		}
		if !slices.Equal(current, prior) {
			return ErrConflict
		}
		for _, bot := range bots {
			var private int
			if err := tx.QueryRowContext(ctx, "SELECT is_private FROM bots WHERE team_id=? AND id=?", teamID, bot).Scan(&private); err != nil {
				return err
			}
			if private != 0 {
				return ErrPrivateBot
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM project_bot_links WHERE team_id=? AND project_root=?", teamID, project); err != nil {
			return err
		}
		for _, bot := range bots {
			if _, err := tx.ExecContext(ctx, "INSERT INTO project_bot_links VALUES (?,?,?)", teamID, project, bot); err != nil {
				return err
			}
		}
		return audit(ctx, tx, teamID, actor, "set_project_bots", project, "")
	})
}

func (s *Store) ProjectBots(ctx context.Context, teamID, actor, root string) ([]Bot, error) {
	var out []Bot
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, teamID, actor); err != nil {
			return err
		}
		project, err := s.groupDirectory(ctx, tx, teamID, root)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+botColumns+botFrom+" JOIN project_bot_links p ON p.team_id=b.team_id AND p.bot_id=b.id WHERE p.team_id=? AND p.project_root=? ORDER BY b.name,b.id", teamID, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			b, err := scanBot(rows)
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// Each new project conversation gets a separate context and SDK scope; it is
// never the stable direct Bot context or another project's conversation.
func (s *Store) CreateProjectContext(ctx context.Context, teamID, actor, root, bot string) (Context, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Context{}, err
	}
	id := "project-" + hex.EncodeToString(random[:])
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, teamID, actor); err != nil {
			return err
		}
		project, err := s.groupDirectory(ctx, tx, teamID, root)
		if err != nil {
			return err
		}
		var eligible int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM project_bot_links p JOIN bots b ON b.team_id=p.team_id AND b.id=p.bot_id WHERE p.team_id=? AND p.project_root=? AND p.bot_id=? AND b.is_private=0`, teamID, project, bot).Scan(&eligible); err != nil {
			return err
		}
		if eligible != 1 {
			return ErrForbidden
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO conversations VALUES (?,?,'direct')", teamID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?,?,?,?)", teamID, id, id, bot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO project_contexts VALUES (?,?,?)", teamID, id, project); err != nil {
			return err
		}
		return audit(ctx, tx, teamID, actor, "create_project_context", id, "")
	})
	if err != nil {
		return Context{}, err
	}
	return s.ContextBinding(ctx, teamID, actor, id)
}

func (s *Store) ProjectContexts(ctx context.Context, teamID, actor, root string) ([]Context, error) {
	type row struct{ id, payload string }
	var entries []row
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, teamID, actor); err != nil {
			return err
		}
		project, err := s.groupDirectory(ctx, tx, teamID, root)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.context_id,coalesce((SELECT r.request_payload FROM runs r WHERE r.team_id=p.team_id AND r.context_id=p.context_id ORDER BY r.rowid LIMIT 1),'') FROM project_contexts p WHERE p.team_id=? AND p.project_root=? ORDER BY p.rowid DESC`, teamID, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry row
			if err := rows.Scan(&entry.id, &entry.payload); err != nil {
				return err
			}
			entries = append(entries, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	redact, err := s.historyRedactor(teamID)
	if err != nil {
		return nil, err
	}
	out := make([]Context, 0, len(entries))
	for _, entry := range entries {
		binding, err := s.ContextBinding(ctx, teamID, actor, entry.id)
		if err != nil {
			return nil, fmt.Errorf("project context %s: %w", entry.id, err)
		}
		var prompt Prompt
		if entry.payload != "" && json.Unmarshal([]byte(entry.payload), &prompt) == nil {
			title := []rune(strings.Join(strings.Fields(redact(prompt.Text)), " "))
			if len(title) > 100 {
				title = append(title[:100], '…')
			}
			binding.ProjectTitle = string(title)
		}
		out = append(out, binding)
	}
	return out, nil
}
