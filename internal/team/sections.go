package team

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Section struct {
	Team      string
	ID        string
	Name      string
	Collapsed bool
	SortOrder int
}

type PrivateArchive struct {
	Team      string
	BotID     string
	Name      string
	Root      string
	CreatedAt int64
}

func (s *Store) Sections(ctx context.Context, teamID string) ([]Section, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT team_id,id,name,collapsed,sort_order FROM sections WHERE team_id=? ORDER BY sort_order,name,id", teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Section
	for rows.Next() {
		var sec Section
		var collapsed int
		if err := rows.Scan(&sec.Team, &sec.ID, &sec.Name, &collapsed, &sec.SortOrder); err != nil {
			return nil, err
		}
		sec.Collapsed = collapsed == 1
		out = append(out, sec)
	}
	return out, rows.Err()
}

func (s *Store) SaveSection(ctx context.Context, sec Section) error {
	name := strings.TrimSpace(sec.Name)
	if !scopeID.MatchString(sec.Team) || !scopeID.MatchString(sec.ID) || name == "" || utf8.RuneCountInString(name) > 60 {
		return ErrBotConfig
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO sections(team_id,id,name,collapsed,sort_order) VALUES (?,?,?,?,?)
			ON CONFLICT(team_id,id) DO UPDATE SET name=excluded.name,collapsed=excluded.collapsed,sort_order=excluded.sort_order`,
			sec.Team, sec.ID, name, boolInt(sec.Collapsed), sec.SortOrder)
		return err
	})
}

func (s *Store) SetSectionCollapsed(ctx context.Context, teamID, id string, collapsed bool) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sections SET collapsed=? WHERE team_id=? AND id=?", boolInt(collapsed), teamID, id)
	return err
}

func (s *Store) DeleteSection(ctx context.Context, teamID, id string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE bots SET section_id='' WHERE team_id=? AND section_id=?", teamID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE groups SET section_id='' WHERE team_id=? AND section_id=?", teamID, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sections WHERE team_id=? AND id=?", teamID, id)
		return err
	})
}

func (s *Store) SetBotFlags(ctx context.Context, teamID, botID string, pinned, hidden bool, sectionID string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE bots SET pinned=?,hidden=?,section_id=? WHERE team_id=? AND id=?",
		boolInt(pinned), boolInt(hidden), strings.TrimSpace(sectionID), teamID, botID)
	return err
}

func (s *Store) SetGroupFlags(ctx context.Context, teamID, groupID string, pinned, hidden bool, sectionID string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE groups SET pinned=?,hidden=?,section_id=? WHERE team_id=? AND id=?",
		boolInt(pinned), boolInt(hidden), strings.TrimSpace(sectionID), teamID, groupID)
	return err
}

func (s *Store) PrivateArchives(ctx context.Context, teamID string) ([]PrivateArchive, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT team_id,bot_id,name,root,created_at FROM private_archives WHERE team_id=? ORDER BY created_at DESC,bot_id", teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PrivateArchive
	for rows.Next() {
		var a PrivateArchive
		if err := rows.Scan(&a.Team, &a.BotID, &a.Name, &a.Root, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ReleasePrivateArchive(ctx context.Context, teamID, botID string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM private_archives WHERE team_id=? AND bot_id=?", teamID, botID); err != nil {
			return err
		}
		return audit(ctx, tx, teamID, "host", "release_private_archive", botID, "")
	})
}

func protectedPathsTx(ctx context.Context, tx *sql.Tx, teamID, excludeBotID string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(root string) {
		root = filepath.Clean(strings.TrimSpace(root))
		if root != "" && !seen[root] {
			seen[root] = true
			out = append(out, root)
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT w.root FROM bots b JOIN workspaces w ON w.team_id=b.team_id AND w.id=b.workspace_id WHERE b.team_id=? AND b.is_private=1 AND b.id<>?`, teamID, excludeBotID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			rows.Close()
			return nil, err
		}
		add(r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	archRows, err := tx.QueryContext(ctx, "SELECT root FROM private_archives WHERE team_id=? AND bot_id<>?", teamID, excludeBotID)
	if err != nil {
		return nil, err
	}
	defer archRows.Close()
	for archRows.Next() {
		var r string
		if err := archRows.Scan(&r); err != nil {
			return nil, err
		}
		add(r)
	}
	return out, archRows.Err()
}
