package team

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	ErrGroupConfig = errors.New("group requires a name, one member Admin and 2–64 unique team members")
	ErrGroupBusy   = errors.New("group has unresolved runs")
	ErrGroupMember = errors.New("Bot still belongs to a group")
)

type Group struct {
	Team, ID, Name, Admin string
	Mode, Notice, WorkDir string
	SectionID             string
	Pinned, Hidden        bool
	Revision              int64
	deliveryRevision      int64
	Members               []string
}

func (g *Group) normalizeMode() {
	if g.Mode == "" {
		g.Mode = "admin"
	}
}

func (g Group) validate() error {
	mode := g.Mode
	if mode == "" {
		mode = "admin"
	}
	if !scopeID.MatchString(g.Team) || !scopeID.MatchString(g.ID) || strings.TrimSpace(g.Name) == "" || utf8.RuneCountInString(g.Name) > 80 || (mode != "admin" && mode != "everyone") || len(g.Notice) > 8000 || len(g.WorkDir) > 1024 || len(g.SectionID) > 128 || len(g.Members) < 2 || len(g.Members) > 64 || !slices.Contains(g.Members, g.Admin) {
		return ErrGroupConfig
	}
	seen := map[string]bool{}
	for _, id := range g.Members {
		if !scopeID.MatchString(id) || seen[id] {
			return ErrGroupConfig
		}
		seen[id] = true
	}
	return nil
}

func isMain(ctx context.Context, tx *sql.Tx, team, actor string) (bool, error) {
	var count int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots WHERE team_id=? AND id=? AND role='main'", team, actor).Scan(&count)
	return count == 1, err
}

func groupAuthority(ctx context.Context, tx *sql.Tx, team, actor, id string, manage bool) error {
	main, err := isMain(ctx, tx, team, actor)
	if err != nil {
		return err
	}
	var admin string
	if err := tx.QueryRowContext(ctx, "SELECT admin_id FROM groups WHERE team_id=? AND id=?", team, id).Scan(&admin); err != nil {
		return err
	}
	if main {
		return nil
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_members WHERE team_id=? AND group_id=? AND bot_id=?", team, id, actor).Scan(&count); err != nil {
		return err
	}
	if count != 1 || manage && actor != admin {
		return ErrForbidden
	}
	return nil
}

func groupMembers(ctx context.Context, tx *sql.Tx, team, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT bot_id FROM group_members WHERE team_id=? AND group_id=? ORDER BY rowid", team, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		members = append(members, id)
	}
	return members, rows.Err()
}

func loadGroup(ctx context.Context, tx *sql.Tx, team, id string) (Group, error) {
	g := Group{Team: team, ID: id}
	var pinned, hidden int
	err := tx.QueryRowContext(ctx, "SELECT name,admin_id,mode,notice,work_dir,pinned,hidden,section_id,revision,delivery_revision FROM groups WHERE team_id=? AND id=?", team, id).Scan(&g.Name, &g.Admin, &g.Mode, &g.Notice, &g.WorkDir, &pinned, &hidden, &g.SectionID, &g.Revision, &g.deliveryRevision)
	g.Pinned, g.Hidden = pinned == 1, hidden == 1
	g.normalizeMode()
	if err == nil {
		g.Members, err = groupMembers(ctx, tx, team, id)
	}
	return g, err
}

func (s *Store) Group(ctx context.Context, team, actor, id string) (Group, error) {
	var g Group
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, id, false); err != nil {
			return err
		}
		var err error
		g, err = loadGroup(ctx, tx, team, id)
		return err
	})
	return g, err
}

func (s *Store) Groups(ctx context.Context, team, actor string) ([]Group, error) {
	var result []Group
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		main, err := isMain(ctx, tx, team, actor)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT g.id FROM groups g WHERE g.team_id=? AND (? OR EXISTS
 (SELECT 1 FROM group_members m WHERE m.team_id=g.team_id AND m.group_id=g.id AND m.bot_id=?)) ORDER BY g.name,g.id`, team, main, actor)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, id := range ids {
			g, err := loadGroup(ctx, tx, team, id)
			if err != nil {
				return err
			}
			result = append(result, g)
		}
		return nil
	})
	return result, err
}

func validateGroupBots(ctx context.Context, tx *sql.Tx, g Group) error {
	for _, id := range g.Members {
		var count, isPriv int
		if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(max(is_private),0) FROM bots WHERE team_id=? AND id=?", g.Team, id).Scan(&count, &isPriv); err != nil {
			return err
		}
		if count != 1 {
			return ErrGroupConfig
		}
		if isPriv == 1 {
			return ErrPrivateBot
		}
	}
	return nil
}

// Agent workspaces must not grant access to the application data or the team database.
func (s *Store) safeTeamDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrGroupConfig
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() || root == filepath.Dir(root) {
		return "", ErrGroupConfig
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	// 所有环境的数据根（开发/测试/生产）与旧版目录都不能被群聊工作目录覆盖。
	for _, protected := range []string{filepath.Join(home, ".sable"), filepath.Join(home, ".sable-dev"), filepath.Join(home, ".sable-test"), filepath.Join(home, ".mygo-pilot"), s.path} {
		if pathsOverlap(root, protected) {
			return "", ErrForbidden
		}
	}
	return root, nil
}

func (s *Store) groupDirectory(ctx context.Context, tx *sql.Tx, team, path string) (string, error) {
	if path == "" {
		return "", nil
	}
	root, err := s.safeTeamDirectory(path)
	if err != nil {
		return "", err
	}
	protected, err := protectedPathsTx(ctx, tx, team, "")
	if err != nil {
		return "", err
	}
	for _, p := range protected {
		if pathsOverlap(root, p) {
			return "", ErrPrivateBot
		}
	}
	return root, nil
}

func (s *Store) CreateGroup(ctx context.Context, actor string, g Group) error {
	return s.createGroup(ctx, actor, g, "")
}

func (s *Store) createGroup(ctx context.Context, actor string, g Group, receipt string) error {
	g.normalizeMode()
	if err := g.validate(); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, g.Team, actor); err != nil {
			return err
		}
		if seen, err := reserveCreate(ctx, tx, g.Team, g.ID, receipt); err != nil || seen {
			return err
		}
		root, err := s.groupDirectory(ctx, tx, g.Team, g.WorkDir)
		if err != nil {
			return err
		}
		g.WorkDir = root
		if err := validateGroupBots(ctx, tx, g); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO conversations VALUES (?,?,'group')", g.Team, g.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO groups(team_id,id,name,admin_id,mode,notice,work_dir,pinned,hidden,section_id) VALUES (?,?,?,?,?,?,?,?,?,?)",
			g.Team, g.ID, strings.TrimSpace(g.Name), g.Admin, g.Mode, g.Notice, strings.TrimSpace(g.WorkDir), boolInt(g.Pinned), boolInt(g.Hidden), strings.TrimSpace(g.SectionID)); err != nil {
			return err
		}
		for _, id := range g.Members {
			if _, err := tx.ExecContext(ctx, "INSERT INTO group_members VALUES (?,?,?)", g.Team, g.ID, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, g.Team, actor, "create_group", g.ID, "")
	})
}

func (s *Store) UpdateGroup(ctx context.Context, actor string, g Group) error {
	g.normalizeMode()
	if err := g.validate(); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, g.Team, actor, g.ID, true); err != nil {
			return err
		}
		old, err := loadGroup(ctx, tx, g.Team, g.ID)
		if err != nil {
			return err
		}
		if g.Revision != old.Revision {
			return ErrConflict
		}
		if g.WorkDir != old.WorkDir {
			var history bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM contexts WHERE team_id=? AND conversation_id=?) OR EXISTS(SELECT 1 FROM group_posts WHERE team_id=? AND group_id=?)`, g.Team, g.ID, g.Team, g.ID).Scan(&history); err != nil {
				return err
			}
			if history {
				return ErrConflict
			}
			g.WorkDir, err = s.groupDirectory(ctx, tx, g.Team, g.WorkDir)
			if err != nil {
				return err
			}
		}
		if err := validateGroupBots(ctx, tx, g); err != nil {
			return err
		}
		var busy int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
 WHERE c.team_id=? AND c.conversation_id=? AND r.state IN ('accepted','running','cancelling','interrupted','needs_attention')`, g.Team, g.ID).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrGroupBusy
		}
		for _, id := range g.Members {
			if _, err := tx.ExecContext(ctx, "INSERT INTO group_members VALUES (?,?,?) ON CONFLICT DO NOTHING", g.Team, g.ID, id); err != nil {
				return err
			}
		}
		routingChanged := g.Admin != old.Admin || g.Mode != old.Mode || g.WorkDir != old.WorkDir || !slices.Equal(g.Members, old.Members)
		if _, err := tx.ExecContext(ctx, "UPDATE groups SET name=?,admin_id=?,mode=?,notice=?,work_dir=?,pinned=?,hidden=?,section_id=?,revision=revision+1,delivery_revision=delivery_revision+? WHERE team_id=? AND id=?",
			strings.TrimSpace(g.Name), g.Admin, g.Mode, g.Notice, strings.TrimSpace(g.WorkDir), boolInt(g.Pinned), boolInt(g.Hidden), strings.TrimSpace(g.SectionID), boolInt(routingChanged), g.Team, g.ID); err != nil {
			return err
		}
		for _, id := range old.Members {
			if !slices.Contains(g.Members, id) {
				if _, err := tx.ExecContext(ctx, "DELETE FROM group_members WHERE team_id=? AND group_id=? AND bot_id=?", g.Team, g.ID, id); err != nil {
					return err
				}
			}
		}
		return audit(ctx, tx, g.Team, actor, "update_group", g.ID, "")
	})
}

// GroupDisposal is what the Store actually did with a group. Callers report
// it verbatim: a group that keeps history is archived, never "deleted".
type GroupDisposal string

const (
	GroupArchived GroupDisposal = "archived"
	GroupDeleted  GroupDisposal = "deleted"
)

// DeleteGroup removes an empty group. A group with posts or member contexts
// is archived instead (hidden, restorable, history intact) and the result
// says so. Unresolved runs or queued deliveries block both and leave the
// group untouched.
func (s *Store) DeleteGroup(ctx context.Context, team, actor, id string) (GroupDisposal, error) {
	return s.disposeGroup(ctx, team, actor, id, false)
}

// ArchiveGroup hides a group while keeping its posts and contexts; the
// archived list restores it. Unresolved work blocks archiving.
func (s *Store) ArchiveGroup(ctx context.Context, team, actor, id string) error {
	_, err := s.disposeGroup(ctx, team, actor, id, true)
	return err
}

func (s *Store) disposeGroup(ctx context.Context, team, actor, id string, archive bool) (GroupDisposal, error) {
	var out GroupDisposal
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM groups WHERE team_id=? AND id=?", team, id).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return sql.ErrNoRows
		}
		var busy int
		if err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
   WHERE c.team_id=? AND c.conversation_id=? AND r.state IN ('accepted','running','cancelling','interrupted','needs_attention'))
 + (SELECT count(*) FROM group_deliveries d JOIN group_posts p ON p.team_id=d.team_id AND p.id=d.post_id
   WHERE d.team_id=? AND p.group_id=? AND d.state='pending')`, team, id, team, id).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrGroupBusy
		}
		var history, ctxCount int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_posts WHERE team_id=? AND group_id=?", team, id).Scan(&history); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM contexts WHERE team_id=? AND conversation_id=?", team, id).Scan(&ctxCount); err != nil {
			return err
		}
		if archive || history > 0 || ctxCount > 0 {
			// Preserve immutable group post/ledger history by hiding the group cleanly.
			if _, err := tx.ExecContext(ctx, "UPDATE groups SET hidden=1,pinned=0,revision=revision+1,delivery_revision=delivery_revision+1 WHERE team_id=? AND id=?", team, id); err != nil {
				return err
			}
			out = GroupArchived
			return audit(ctx, tx, team, actor, "archive_group", id, "")
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM group_members WHERE team_id=? AND group_id=?", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM groups WHERE team_id=? AND id=?", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM conversations WHERE team_id=? AND id=? AND kind='group'", team, id); err != nil {
			return err
		}
		out = GroupDeleted
		return audit(ctx, tx, team, actor, "delete_group", id, "")
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// authorizeContext is also called inside AcceptRun's transaction. Group Admin
// may direct that group's members, never another group or a direct session.
// Removed members lose access; Main can still inspect retained historical data.
func authorizeContext(ctx context.Context, tx *sql.Tx, team, actor, id string, execute bool) error {
	var bot, conversation, kind string
	if err := tx.QueryRowContext(ctx, `SELECT c.bot_id,c.conversation_id,v.kind FROM contexts c JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id WHERE c.team_id=? AND c.id=?`, team, id).Scan(&bot, &conversation, &kind); err != nil {
		return err
	}
	if kind == "direct" {
		if actor == bot {
			return nil
		}
		return mainActor(ctx, tx, team, actor)
	}
	main, err := isMain(ctx, tx, team, actor)
	if err != nil {
		return err
	}
	if main && !execute {
		return nil
	}
	var admin string
	if err := tx.QueryRowContext(ctx, "SELECT admin_id FROM groups WHERE team_id=? AND id=?", team, conversation).Scan(&admin); err != nil {
		return err
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_members WHERE team_id=? AND group_id=? AND bot_id=?", team, conversation, bot).Scan(&active); err != nil {
		return err
	}
	if active != 1 {
		return ErrForbidden
	}
	if main || actor == bot || actor == admin {
		return nil
	}
	return ErrForbidden
}

// Each member gets a stable, independent SDK context in the group. A removal
// retains history; adding the same identity again reuses its original context.
func (s *Store) GroupContext(ctx context.Context, team, actor, group, bot string) (Context, error) {
	id := groupContextID(team, group, bot)
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		return ensureGroupContext(ctx, tx, team, actor, group, bot)
	})
	if err != nil {
		return Context{}, err
	}
	return s.ContextBinding(ctx, team, actor, id)
}

func groupContextID(team, group, bot string) string {
	return fmt.Sprintf("group-%x", sha256.Sum256([]byte(team+"\x00"+group+"\x00"+bot)))
}

func ensureGroupContext(ctx context.Context, tx *sql.Tx, team, actor, group, bot string) error {
	if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
		return err
	}
	g, err := loadGroup(ctx, tx, team, group)
	if err != nil {
		return err
	}
	if !slices.Contains(g.Members, bot) {
		return ErrForbidden
	}
	if actor != bot {
		if err := groupAuthority(ctx, tx, team, actor, group, true); err != nil {
			return err
		}
	}
	return ensureGroupContextIdentity(ctx, tx, team, actor, group, bot)
}

// Callers establish either management authority or a typed handoff capability.
// This helper only installs the same immutable per-member identity.
func ensureGroupContextIdentity(ctx context.Context, tx *sql.Tx, team, actor, group, bot string) error {
	id := groupContextID(team, group, bot)
	var member int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_members WHERE team_id=? AND group_id=? AND bot_id=?", team, group, bot).Scan(&member); err != nil {
		return err
	}
	if member != 1 {
		return ErrForbidden
	}
	inserted, err := tx.ExecContext(ctx, "INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?,?,?,?) ON CONFLICT(team_id,id) DO NOTHING", team, id, group, bot)
	if err != nil {
		return err
	}
	var owner, conversation string
	if err := tx.QueryRowContext(ctx, "SELECT bot_id,conversation_id FROM contexts WHERE team_id=? AND id=?", team, id).Scan(&owner, &conversation); err != nil {
		return err
	}
	if owner != bot || conversation != group {
		return ErrConflict
	}
	count, err := inserted.RowsAffected()
	if err != nil {
		return err
	}
	if count == 1 {
		return audit(ctx, tx, team, actor, "create_group_context", id, "")
	}
	return nil
}
