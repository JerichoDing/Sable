package team

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

var (
	ErrBotConfig            = errors.New("invalid Bot configuration")
	ErrBotName              = errors.New("a Bot with this name already exists")
	ErrBotBusy              = errors.New("Bot has an unresolved run; reconcile or stop it before editing")
	ErrBotHistory           = errors.New("Bot has conversation bindings; its identity and workspace must be retained")
	ErrLastMain             = errors.New("the last Main cannot be removed or demoted")
	ErrBotAutomationHistory = errors.New("Bot has automation identities or grants that must be retained")
	ErrPrivateBot           = errors.New("private Bot requires a non-Main, non-group member with an isolated directory")
)

type Team struct{ ID, Name string }

const BotNameMaxRunes = 40

// Bot is a repository projection. Runtime state is derived from durable Runs,
// not from whether a chat happens to be visible.
type Bot struct {
	Team, ID, Name, Role, Instructions, Model, ProjectRoot string
	RoleTitle, AvatarShape, AvatarColor, SectionID         string
	Private, Pinned, Hidden                                bool
	Revision                                               int64
	Contexts                                               int
	RunState, RunContext                                   string
}

func (b Bot) validate() error {
	if !scopeID.MatchString(b.Team) || !scopeID.MatchString(b.ID) ||
		(b.Role != "main" && b.Role != "member") || strings.TrimSpace(b.Name) == "" ||
		utf8.RuneCountInString(b.Name) > BotNameMaxRunes || utf8.RuneCountInString(b.RoleTitle) > 40 || len(b.Instructions) > 32768 ||
		len(b.Model) > 512 || len(b.AvatarShape) > 64 || len(b.AvatarColor) > 64 || len(b.SectionID) > 128 || !filepath.IsAbs(b.ProjectRoot) || strings.ContainsRune(b.ProjectRoot, 0) {
		return ErrBotConfig
	}
	if b.Private && b.Role == "main" {
		return ErrPrivateBot
	}
	return nil
}

const botColumns = `b.team_id,b.id,b.name,b.role,b.role_title,b.instructions,b.model,w.root,b.revision,b.avatar_shape,b.avatar_color,b.is_private,b.pinned,b.hidden,b.section_id,
 (SELECT count(*) FROM contexts c WHERE c.team_id=b.team_id AND c.bot_id=b.id),
 coalesce((SELECT r.state FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
 WHERE c.team_id=b.team_id AND c.bot_id=b.id
 ORDER BY CASE WHEN r.state IN ('interrupted','needs_attention') THEN 2 WHEN r.state IN ('accepted','running','cancelling') THEN 1 ELSE 0 END DESC,r.rowid DESC LIMIT 1),''),
 coalesce((SELECT r.context_id FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
 WHERE c.team_id=b.team_id AND c.bot_id=b.id
 ORDER BY CASE WHEN r.state IN ('interrupted','needs_attention') THEN 2 WHEN r.state IN ('accepted','running','cancelling') THEN 1 ELSE 0 END DESC,r.rowid DESC LIMIT 1),'')`
const botFrom = ` FROM bots b JOIN workspaces w ON w.team_id=b.team_id AND w.id=b.workspace_id`

type rowScanner interface{ Scan(...any) error }

func scanBot(row rowScanner) (b Bot, err error) {
	var isPriv, pinned, hidden int
	err = row.Scan(&b.Team, &b.ID, &b.Name, &b.Role, &b.RoleTitle, &b.Instructions, &b.Model, &b.ProjectRoot, &b.Revision, &b.AvatarShape, &b.AvatarColor, &isPriv, &pinned, &hidden, &b.SectionID, &b.Contexts, &b.RunState, &b.RunContext)
	b.Private, b.Pinned, b.Hidden = isPriv == 1, pinned == 1, hidden == 1
	return
}

func (s *Store) Teams(ctx context.Context) ([]Team, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM teams ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Team
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.ID, &t.Name); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (s *Store) Bots(ctx context.Context, team string) ([]Bot, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+botColumns+botFrom+" WHERE b.team_id=? ORDER BY b.role='main' DESC,b.name,b.id", team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Bot
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, b)
	}
	return result, rows.Err()
}

func (s *Store) Bot(ctx context.Context, team, id string) (Bot, error) {
	return scanBot(s.db.QueryRowContext(ctx, "SELECT "+botColumns+botFrom+" WHERE b.team_id=? AND b.id=?", team, id))
}

func uniqueBotName(ctx context.Context, tx *sql.Tx, b Bot) error {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM bots WHERE team_id=? AND id<>?", b.Team, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(b.Name)) {
			return ErrBotName
		}
	}
	return rows.Err()
}

// Resolve existing ancestors as well as aliases of directories that have not
// been provisioned yet. Case-fold conservatively on common insensitive volumes.
func comparableRoot(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if parent := filepath.Dir(path); parent != path {
		path = filepath.Join(comparableRoot(parent), filepath.Base(path))
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func pathsOverlap(a, b string) bool {
	a, b = comparableRoot(a), comparableRoot(b)
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return true
		}
	}
	return false
}

func validatePrivateIsolation(ctx context.Context, tx *sql.Tx, b Bot) error {
	var groupCount int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_members WHERE team_id=? AND bot_id=?", b.Team, b.ID).Scan(&groupCount); err != nil {
		return err
	}
	if b.Private && groupCount > 0 {
		return ErrPrivateBot
	}
	if b.Private {
		var projectCount int
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM project_bot_links WHERE team_id=? AND bot_id=?) +
			(SELECT count(*) FROM project_contexts p JOIN contexts c ON c.team_id=p.team_id AND c.id=p.context_id WHERE c.team_id=? AND c.bot_id=?)`, b.Team, b.ID, b.Team, b.ID).Scan(&projectCount); err != nil {
			return err
		}
		if projectCount > 0 {
			return ErrPrivateBot
		}
	}
	// A private Bot's folder must not overlap any other Bot's folder, and no non-private
	// Bot may move into a private Bot's or retained private archive's folder.
	rows, err := tx.QueryContext(ctx, `SELECT b.id,b.is_private,w.root FROM bots b JOIN workspaces w ON w.team_id=b.team_id AND w.id=b.workspace_id WHERE b.team_id=? AND b.id<>?`, b.Team, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var otherID, otherRoot string
		var otherPriv int
		if err := rows.Scan(&otherID, &otherPriv, &otherRoot); err != nil {
			return err
		}
		if (b.Private || otherPriv == 1) && pathsOverlap(b.ProjectRoot, otherRoot) {
			return ErrPrivateBot
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	archRows, err := tx.QueryContext(ctx, "SELECT root FROM private_archives WHERE team_id=? AND bot_id<>?", b.Team, b.ID)
	if err != nil {
		return err
	}
	defer archRows.Close()
	for archRows.Next() {
		var root string
		if err := archRows.Scan(&root); err != nil {
			return err
		}
		if pathsOverlap(b.ProjectRoot, root) {
			return ErrPrivateBot
		}
	}
	return archRows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func insertBot(ctx context.Context, tx *sql.Tx, b Bot) error {
	if err := uniqueBotName(ctx, tx, b); err != nil {
		return err
	}
	if err := validatePrivateIsolation(ctx, tx, b); err != nil {
		return err
	}
	// Every newly managed Bot owns its workspace row; editing one cannot silently
	// move a different Bot that originally shared the bootstrap default workspace.
	workspace := "bot-" + b.ID
	if _, err := tx.ExecContext(ctx, "INSERT INTO workspaces(team_id,id,root) VALUES (?,?,?)", b.Team, workspace, filepath.Clean(b.ProjectRoot)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO bots(team_id,id,workspace_id,role,role_title,name,instructions,model,avatar_shape,avatar_color,is_private,pinned,hidden,section_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		b.Team, b.ID, workspace, b.Role, strings.TrimSpace(b.RoleTitle), strings.TrimSpace(b.Name), b.Instructions, strings.TrimSpace(b.Model), b.AvatarShape, b.AvatarColor, boolInt(b.Private), boolInt(b.Pinned), boolInt(b.Hidden), strings.TrimSpace(b.SectionID))
	return err
}

// Provision is an explicit desktop-owner operation, never a model tool. No
// team, Main, conversation, SDK history or memory exists before this transaction.
func (s *Store) Provision(ctx context.Context, name string, main Bot) error {
	main.Role = "main"
	if err := main.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 80 {
		return errors.New("team name must contain 1–80 characters")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO teams VALUES (?,?)", main.Team, strings.TrimSpace(name)); err != nil {
			return err
		}
		if err := insertBot(ctx, tx, main); err != nil {
			return err
		}
		return audit(ctx, tx, main.Team, "host", "bootstrap", main.ID, "")
	})
}

func (s *Store) CreateBot(ctx context.Context, actor string, b Bot) error {
	return s.createBot(ctx, actor, b, "")
}

func (s *Store) createBot(ctx context.Context, actor string, b Bot, receipt string) error {
	if err := b.validate(); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, b.Team, actor); err != nil {
			return err
		}
		if seen, err := reserveCreate(ctx, tx, b.Team, b.ID, receipt); err != nil || seen {
			return err
		}
		if err := insertBot(ctx, tx, b); err != nil {
			return err
		}
		return audit(ctx, tx, b.Team, actor, "create_bot", b.ID, "")
	})
}

// CopyBot copies configuration only. The new identity starts as a member even
// when copying Main; promotion is a separate authorized edit. No contexts,
// credentials, SDK transcripts, memory, run receipts or ledgers are copied.
// Capability assignments copy references to the same library definitions; no
// server configuration or credential is duplicated into the new Bot.
func (s *Store) CopyBot(ctx context.Context, team, actor, source string, revision int64, id, name string) error {
	return s.copyBot(ctx, team, actor, source, revision, id, name, "")
}

// CopyBotToDirectory starts an independent Bot workspace without changing the
// source's historical context. Configuration and capability references copy
// in one transaction; memory, sessions and credentials retain their owners.
func (s *Store) CopyBotToDirectory(ctx context.Context, team, actor, source string, revision int64, id, name, root string) error {
	if !filepath.IsAbs(root) {
		return ErrBotConfig
	}
	return s.copyBot(ctx, team, actor, source, revision, id, name, root)
}

func (s *Store) copyBot(ctx context.Context, team, actor, source string, revision int64, id, name, root string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		b, err := scanBot(tx.QueryRowContext(ctx, "SELECT "+botColumns+botFrom+" WHERE b.team_id=? AND b.id=?", team, source))
		if err != nil {
			return err
		}
		if b.Revision != revision {
			return ErrConflict
		}
		b.ID, b.Name, b.Role = id, name, "member"
		if root != "" {
			b.ProjectRoot = root
		}
		if err := b.validate(); err != nil {
			return err
		}
		if err := insertBot(ctx, tx, b); err != nil {
			return err
		}
		selected, err := capabilitySelection(ctx, tx, team, source)
		if err != nil {
			return err
		}
		if len(selected) > 0 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO bot_capabilities SELECT team_id,?,name FROM bot_capabilities WHERE team_id=? AND bot_id=?", id, team, source); err != nil {
				return err
			}
			if err := recordCapabilitySnapshot(ctx, tx, team, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, actor, "copy_bot", id, source)
	})
}

func mutableBot(ctx context.Context, tx *sql.Tx, team, actor, id string, revision int64) (Bot, error) {
	if err := mainActor(ctx, tx, team, actor); err != nil {
		return Bot{}, err
	}
	b, err := scanBot(tx.QueryRowContext(ctx, "SELECT "+botColumns+botFrom+" WHERE b.team_id=? AND b.id=?", team, id))
	if err != nil {
		return b, err
	}
	if b.Revision != revision {
		return b, ErrConflict
	}
	if b.RunState != "" && !terminal(b.RunState) {
		return b, ErrBotBusy
	}
	return b, nil
}

func keepMain(ctx context.Context, tx *sql.Tx, old Bot, role string) error {
	if old.Role != "main" || role == "main" {
		return nil
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots WHERE team_id=? AND role='main' AND id<>?", old.Team, old.ID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return ErrLastMain
	}
	return nil
}

func (s *Store) UpdateBot(ctx context.Context, actor string, b Bot) error {
	if err := b.validate(); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		old, err := mutableBot(ctx, tx, b.Team, actor, b.ID, b.Revision)
		if err != nil {
			return err
		}
		if err := keepMain(ctx, tx, old, b.Role); err != nil {
			return err
		}
		if old.Contexts > 0 && filepath.Clean(old.ProjectRoot) != filepath.Clean(b.ProjectRoot) {
			return ErrBotHistory
		}
		if err := uniqueBotName(ctx, tx, b); err != nil {
			return err
		}
		if err := validatePrivateIsolation(ctx, tx, b); err != nil {
			return err
		}
		workspace := "bot-" + b.ID
		if _, err := tx.ExecContext(ctx, "INSERT INTO workspaces(team_id,id,root) VALUES (?,?,?) ON CONFLICT(team_id,id) DO UPDATE SET root=excluded.root", b.Team, workspace, filepath.Clean(b.ProjectRoot)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE bots SET name=?,role=?,role_title=?,instructions=?,model=?,workspace_id=?,avatar_shape=?,avatar_color=?,is_private=?,pinned=?,hidden=?,section_id=?,revision=revision+1 WHERE team_id=? AND id=?",
			strings.TrimSpace(b.Name), b.Role, strings.TrimSpace(b.RoleTitle), b.Instructions, strings.TrimSpace(b.Model), workspace, b.AvatarShape, b.AvatarColor, boolInt(b.Private), boolInt(b.Pinned), boolInt(b.Hidden), strings.TrimSpace(b.SectionID), b.Team, b.ID); err != nil {
			return err
		}
		return audit(ctx, tx, b.Team, actor, "update_bot", b.ID, "")
	})
}

// DeleteBot only removes unused identities. Once a context exists, retain its
// owner and ledger; this API never erases SDK files or bypasses history FKs.
func (s *Store) DeleteBot(ctx context.Context, team, actor, id string, revision int64) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		old, err := mutableBot(ctx, tx, team, actor, id, revision)
		if err != nil {
			return err
		}
		if err := keepMain(ctx, tx, old, ""); err != nil {
			return err
		}
		var memberships int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM group_members WHERE team_id=? AND bot_id=?", team, id).Scan(&memberships); err != nil {
			return err
		}
		if memberships > 0 {
			return ErrGroupMember
		}
		if old.Contexts > 0 {
			return ErrBotHistory
		}
		var tasks int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bot_automations WHERE team_id=? AND (bot_id=? OR actor=?)", team, id, id).Scan(&tasks); err != nil {
			return err
		}
		if tasks > 0 {
			return ErrBotAutomationHistory
		}
		var capabilityHistory bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM capability_revisions WHERE team_id=? AND actor=?)
 OR EXISTS(SELECT 1 FROM capabilities WHERE team_id=? AND created_by=?)
 OR EXISTS(SELECT 1 FROM bot_capability_revisions WHERE team_id=? AND bot_id=?)`, team, id, team, id, team, id).Scan(&capabilityHistory); err != nil {
			return err
		}
		if capabilityHistory {
			return ErrBotCapabilityHistory
		}
		var botMessages int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bot_messages WHERE team_id=? AND (from_bot=? OR to_bot=?)", team, id, id).Scan(&botMessages); err != nil {
			return err
		}
		if botMessages > 0 {
			return ErrBotHistory
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM secret_requests WHERE team_id=? AND bot_id=?", team, id); err != nil {
			return err
		}
		if err := pruneBotFromSecretScopesTx(ctx, tx, team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM bots WHERE team_id=? AND id=?", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM workspaces WHERE team_id=? AND id=? AND NOT EXISTS (SELECT 1 FROM bots WHERE team_id=? AND workspace_id=?)", team, "bot-"+id, team, "bot-"+id); err != nil {
			return err
		}
		if old.Private {
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO private_archives(team_id,bot_id,name,root,created_at) VALUES (?,?,?,?,CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER))", team, id, old.Name, filepath.Clean(old.ProjectRoot)); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, actor, "delete_bot", id, "")
	})
}
