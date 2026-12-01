package team

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"sable/internal/protocol"
)

// DirectContext provisions one stable primary conversation per Bot. Reopening
// it is idempotent and never copies another Bot's transcript or memory.
func (s *Store) DirectContext(ctx context.Context, team, actor, bot string) (Context, error) {
	id := fmt.Sprintf("direct-%x", sha256.Sum256([]byte(team+"\x00"+bot)))
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if actor != bot {
			if err := mainActor(ctx, tx, team, actor); err != nil {
				return err
			}
		}
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots WHERE team_id=? AND id=?", team, bot).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return ErrForbidden
		}
		var owner, kind string
		err := tx.QueryRowContext(ctx, "SELECT c.bot_id,v.kind FROM contexts c JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id WHERE c.team_id=? AND c.id=?", team, id).Scan(&owner, &kind)
		if err == nil {
			if owner != bot || kind != "direct" {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO conversations VALUES (?,?,'direct')", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?,?,?,?)", team, id, id, bot); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "create_direct_context", id, "")
	})
	if err != nil {
		return Context{}, err
	}
	return s.ContextBinding(ctx, team, actor, id)
}

func (s *Store) LatestContextRun(ctx context.Context, team, actor, id string) (Run, error) {
	if _, err := s.ContextBinding(ctx, team, actor, id); err != nil {
		return Run{}, err
	}
	var runID string
	err := s.db.QueryRowContext(ctx, "SELECT id FROM runs WHERE team_id=? AND context_id=? ORDER BY rowid DESC LIMIT 1", team, id).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, nil
	}
	if err != nil {
		return Run{}, err
	}
	return s.Run(ctx, team, runID)
}

type Context struct {
	ProjectConversation                          bool
	ProjectTitle                                 string
	AutomationTask                               string
	GroupName, GroupNotice                       string
	Conversation, Kind                           string
	Role                                         string
	Team, ID, Bot, ProjectRoot, Model, SessionID string
	Name, RoleTitle, Instructions                string
	AvatarShape, AvatarColor                     string
	Private                                      bool
	ProtectedPaths                               []string
	BotSecrets                                   []protocol.BotSecretEnv
	BotRevision                                  int64
	Generation                                   int64
}

// ContextBinding resolves product ownership and persists a stable SDK session
// ID before any RPC, so an acknowledgement lost in transit cannot fork history.
func (s *Store) ContextBinding(ctx context.Context, team, actor, id string) (Context, error) {
	return s.contextBinding(ctx, team, actor, id, "")
}

func (s *Store) contextBinding(ctx context.Context, team, actor, id, delivery string) (Context, error) {
	out, _, err := s.bindContext(ctx, team, actor, id, delivery, false)
	return out, err
}

// Full capability definitions are resolved only for Host session creation, in
// the same transaction as authorization and Bot configuration. Public Context
// projections remain stable values and never carry executable definitions.
func (s *Store) bindContext(ctx context.Context, team, actor, id, delivery string, withCapabilities bool) (Context, *protocol.BotCapabilityManifest, error) {
	out := Context{Team: team, ID: id}
	var capabilities *protocol.BotCapabilityManifest
	// Every operation needing both resources takes the vault lock first.
	if withCapabilities {
		s.vaultMu.Lock()
		defer s.vaultMu.Unlock()
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var isPriv int
		if err := tx.QueryRowContext(ctx, `SELECT c.bot_id,w.root,b.model,coalesce(c.pi_session_id,''),c.generation,b.name,b.role_title,b.instructions,b.revision,b.role,b.avatar_shape,b.avatar_color,b.is_private,c.conversation_id,v.kind
   FROM contexts c JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id
   JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id
   JOIN workspaces w ON w.team_id=b.team_id AND w.id=b.workspace_id WHERE c.team_id=? AND c.id=?`, team, id).
			Scan(&out.Bot, &out.ProjectRoot, &out.Model, &out.SessionID, &out.Generation, &out.Name, &out.RoleTitle, &out.Instructions, &out.BotRevision, &out.Role, &out.AvatarShape, &out.AvatarColor, &isPriv, &out.Conversation, &out.Kind); err != nil {
			return err
		}
		out.Private = isPriv == 1
		if delivery == "" {
			if err := authorizeContext(ctx, tx, team, actor, id, false); err != nil {
				return err
			}
		} else if err := authorizeDeliveryContext(ctx, tx, team, actor, id, delivery, false); err != nil {
			return err
		}
		var projectRoot string
		if err := tx.QueryRowContext(ctx, "SELECT project_root FROM project_contexts WHERE team_id=? AND context_id=?", team, id).Scan(&projectRoot); err == nil {
			root, err := s.groupDirectory(ctx, tx, team, projectRoot)
			if err != nil {
				return err
			}
			out.ProjectRoot, out.ProjectConversation = root, true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if out.Kind == "group" {
			var workDir string
			if err := tx.QueryRowContext(ctx, "SELECT name,notice,work_dir FROM groups WHERE team_id=? AND id=?", team, out.Conversation).Scan(&out.GroupName, &out.GroupNotice, &workDir); err != nil {
				return err
			}
			if workDir != "" {
				root, err := s.groupDirectory(ctx, tx, team, workDir)
				if err != nil {
					return err
				}
				out.ProjectRoot = root
			}
		}
		if err := tx.QueryRowContext(ctx, "SELECT task_id FROM automation_deliveries WHERE team_id=? AND context_id=? LIMIT 1", team, id).Scan(&out.AutomationTask); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if out.SessionID == "" {
			out.SessionID = fmt.Sprintf("team-%x", sha256.Sum256([]byte(team+"\x00"+id)))
			if _, err := tx.ExecContext(ctx, "UPDATE contexts SET pi_session_id=? WHERE team_id=? AND id=?", out.SessionID, team, id); err != nil {
				return err
			}
		}
		if withCapabilities {
			var err error
			capabilities, err = resolveBotCapabilities(ctx, tx, team, out.Bot, out.BotRevision)
			if err != nil {
				return err
			}
			out.ProtectedPaths, err = protectedPathsTx(ctx, tx, team, out.Bot)
			if err != nil {
				return err
			}
			out.BotSecrets, err = s.authorizedSecretsTx(ctx, tx, team, out.Bot)
			return err
		}
		return nil
	})
	return out, capabilities, err
}
