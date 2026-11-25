package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"sable/internal/protocol"
)

var (
	ErrCapabilityConfig        = errors.New("invalid capability definition")
	ErrUnsupportedMCPTransport = fmt.Errorf("%w: 不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）", ErrCapabilityConfig)
	ErrCapabilityApproval      = errors.New("MCP capability requires Main approval")
	ErrCapabilityInUse      = errors.New("capability is assigned or referenced by a pack")
	ErrBotCapabilityHistory = errors.New("Bot has capability definitions or assignment history that must be retained")
	capabilityName          = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	capabilityEnvKey        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	capabilityHeader        = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
)

// CapabilitySummary deliberately excludes executable content and credentials.
// Use this projection for library lists and assignment controls.
type CapabilitySummary struct {
	Team        string `json:"team"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	CreatedBy   string `json:"createdBy"`
	Revision    int64  `json:"revision"`
	Description string `json:"description"`
	Approved    bool   `json:"approved"`
	Archived    bool   `json:"archived"`
}

type CapabilitySpec struct {
	MCP   *protocol.McpServerConfig `json:"mcp,omitempty"`
	Skill string                    `json:"skill,omitempty"`
	Items []string                  `json:"items,omitempty"`
}

type Capability struct {
	CapabilitySummary
	Spec CapabilitySpec `json:"spec"`
}

// Revision zero creates a new identity; a positive revision is an optimistic
// edit. Approval, creator, archive state and kind changes cannot be supplied.
type CapabilityInput struct {
	Team, Name, Kind, Description string
	Revision                      int64
	Spec                          CapabilitySpec
}

type CapabilityRef struct {
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}

type CapabilitySnapshot struct {
	BotRevision int64           `json:"botRevision"`
	Selected    []CapabilityRef `json:"selected"`
	Expanded    []CapabilityRef `json:"expanded"`
}

func validCapabilityName(name string) bool {
	return len(name) <= 32 && capabilityName.MatchString(name)
}

func capabilityEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Fragment == "" && !strings.ContainsAny(raw, "\r\n\x00")
}

func normalizeCapability(in CapabilityInput) (Capability, error) {
	if !scopeID.MatchString(in.Team) || !validCapabilityName(in.Name) || in.Revision < 0 ||
		!utf8.ValidString(in.Description) || utf8.RuneCountInString(in.Description) > 2000 || strings.ContainsRune(in.Description, 0) ||
		!utf8.ValidString(in.Spec.Skill) || strings.ContainsRune(in.Spec.Skill, 0) {
		return Capability{}, ErrCapabilityConfig
	}
	// Detach caller-owned maps/slices before sorting or persisting them.
	raw, err := json.Marshal(in.Spec)
	if err != nil || len(raw) > 512*1024 {
		return Capability{}, ErrCapabilityConfig
	}
	var spec CapabilitySpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return Capability{}, ErrCapabilityConfig
	}
	switch in.Kind {
	case "skill":
		if spec.MCP != nil || len(spec.Items) != 0 || strings.TrimSpace(spec.Skill) == "" || len(spec.Skill) > 256*1024 {
			return Capability{}, ErrCapabilityConfig
		}
	case "pack":
		if spec.MCP != nil || spec.Skill != "" || len(spec.Items) == 0 || len(spec.Items) > 64 {
			return Capability{}, ErrCapabilityConfig
		}
		slices.Sort(spec.Items)
		for i, name := range spec.Items {
			if !validCapabilityName(name) || name == in.Name || (i > 0 && spec.Items[i-1] == name) {
				return Capability{}, ErrCapabilityConfig
			}
		}
	case "mcp":
		if spec.MCP == nil || spec.Skill != "" || len(spec.Items) != 0 {
			return Capability{}, ErrCapabilityConfig
		}
		m := spec.MCP
		if m.Name != "" && m.Name != in.Name {
			return Capability{}, ErrCapabilityConfig
		}
		m.Name = in.Name
		if m.Disabled {
			return Capability{}, ErrCapabilityConfig
		} // unassign/archive instead of ambiguous hidden activation
		if m.Type == "" {
			m.Type = "stdio"
		}
		switch m.Type {
		case "stdio":
			m.Command = strings.TrimSpace(m.Command)
			if m.Command == "" || strings.ContainsAny(m.Command, "\r\n\x00") || m.URL != "" || len(m.Headers) != 0 || m.OAuth != nil ||
				(m.Cwd != "" && (!filepath.IsAbs(m.Cwd) || strings.ContainsRune(m.Cwd, 0))) {
				return Capability{}, ErrCapabilityConfig
			}
		case "sse":
			return Capability{}, ErrUnsupportedMCPTransport
		case "http":
			if !capabilityEndpoint(m.URL) || m.Command != "" || len(m.Args) != 0 || m.Cwd != "" || len(m.Env) != 0 {
				return Capability{}, ErrCapabilityConfig
			}
		default:
			return Capability{}, ErrCapabilityConfig
		}
		for _, arg := range m.Args {
			if strings.ContainsRune(arg, 0) {
				return Capability{}, ErrCapabilityConfig
			}
		}
		for key, value := range m.Env {
			if !capabilityEnvKey.MatchString(key) || strings.ContainsRune(value, 0) {
				return Capability{}, ErrCapabilityConfig
			}
		}
		for key, value := range m.Headers {
			if !capabilityHeader.MatchString(key) || strings.ContainsAny(value, "\r\n\x00") {
				return Capability{}, ErrCapabilityConfig
			}
		}
		if o := m.OAuth; o != nil {
			if (o.AuthorizeURL == "") != (o.TokenURL == "") {
				return Capability{}, ErrCapabilityConfig
			}
			for _, u := range []string{o.AuthorizeURL, o.TokenURL, o.RegisterURL} {
				if u != "" && !capabilityEndpoint(u) {
					return Capability{}, ErrCapabilityConfig
				}
			}
		}
	default:
		return Capability{}, ErrCapabilityConfig
	}
	return Capability{CapabilitySummary: CapabilitySummary{Team: in.Team, Name: in.Name, Kind: in.Kind, Revision: in.Revision, Description: in.Description}, Spec: spec}, nil
}

const capabilityColumns = `team_id,name,kind,created_by,revision,description,approved,archived,spec`

func scanCapability(row rowScanner) (c Capability, err error) {
	var spec string
	err = row.Scan(&c.Team, &c.Name, &c.Kind, &c.CreatedBy, &c.Revision, &c.Description, &c.Approved, &c.Archived, &spec)
	if err == nil {
		err = json.Unmarshal([]byte(spec), &c.Spec)
	}
	return
}

func capabilityActor(ctx context.Context, tx *sql.Tx, team, actor string) (bool, error) {
	var role string
	if err := tx.QueryRowContext(ctx, "SELECT role FROM bots WHERE team_id=? AND id=?", team, actor).Scan(&role); err != nil {
		return false, ErrForbidden
	}
	return role == "main", nil
}

func capabilityByName(ctx context.Context, tx *sql.Tx, team, name string) (Capability, error) {
	return scanCapability(tx.QueryRowContext(ctx, "SELECT "+capabilityColumns+" FROM capabilities WHERE team_id=? AND name=?", team, name))
}

func (s *Store) Capabilities(ctx context.Context, team, actor string) (result []CapabilitySummary, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := capabilityActor(ctx, tx, team, actor); err != nil {
			return err
		}
		// Do not select spec: listing must not accidentally expose secrets in a later
		// serialization or an error/report assembled from this projection.
		rows, err := tx.QueryContext(ctx, "SELECT team_id,name,kind,created_by,revision,description,approved,archived FROM capabilities WHERE team_id=? ORDER BY name", team)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c CapabilitySummary
			if err := rows.Scan(&c.Team, &c.Name, &c.Kind, &c.CreatedBy, &c.Revision, &c.Description, &c.Approved, &c.Archived); err != nil {
				return err
			}
			result = append(result, c)
		}
		return rows.Err()
	})
	return
}

// CapabilityDefinition is an editor-only read, not a member/tool catalog API.
// Revision zero reads current; historical executable definitions are retained.
func (s *Store) CapabilityDefinition(ctx context.Context, team, actor, name string, revision int64) (result Capability, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		main, err := capabilityActor(ctx, tx, team, actor)
		if err != nil {
			return err
		}
		c, err := capabilityByName(ctx, tx, team, name)
		if err != nil {
			return err
		}
		if !main && c.CreatedBy != actor {
			return ErrForbidden
		}
		if revision == 0 {
			result = c
			return nil
		}
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT definition FROM capability_revisions WHERE team_id=? AND name=? AND revision=?", team, name, revision).Scan(&raw); err != nil {
			return err
		}
		return json.Unmarshal([]byte(raw), &result)
	})
	return
}

func capabilityUsers(ctx context.Context, tx *sql.Tx, team, name string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT a.bot_id FROM bot_capabilities a WHERE a.team_id=? AND
 (a.name=? OR EXISTS (SELECT 1 FROM capability_pack_items p WHERE p.team_id=a.team_id AND p.pack=a.name AND p.item=?)) ORDER BY a.bot_id`, team, name, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func capabilityBotsIdle(ctx context.Context, tx *sql.Tx, team string, ids []string) error {
	for _, id := range ids {
		var busy bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
  WHERE c.team_id=? AND c.bot_id=? AND r.state IN ('accepted','running','cancelling','interrupted','needs_attention'))
  OR EXISTS(SELECT 1 FROM side_questions q JOIN contexts c ON c.team_id=q.team_id AND c.id=q.context_id
  WHERE c.team_id=? AND c.bot_id=? AND q.state='answering')`, team, id, team, id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return ErrBotBusy
		}
	}
	return nil
}

func editableCapability(ctx context.Context, tx *sql.Tx, team, actor, name string, revision int64) (Capability, []string, error) {
	main, err := capabilityActor(ctx, tx, team, actor)
	if err != nil {
		return Capability{}, nil, err
	}
	c, err := capabilityByName(ctx, tx, team, name)
	if err != nil {
		return c, nil, err
	}
	if !main && c.CreatedBy != actor {
		return c, nil, ErrForbidden
	}
	ids, err := capabilityUsers(ctx, tx, team, name)
	if err != nil {
		return c, nil, err
	}
	if !main {
		for _, id := range ids {
			if id != actor {
				return c, nil, ErrForbidden
			}
		}
	}
	if c.Revision != revision || c.Archived {
		return c, nil, ErrConflict
	}
	if err := capabilityBotsIdle(ctx, tx, team, ids); err != nil {
		return c, nil, err
	}
	return c, ids, nil
}

func validateCapabilityPack(ctx context.Context, tx *sql.Tx, c Capability) error {
	for _, name := range c.Spec.Items {
		child, err := capabilityByName(ctx, tx, c.Team, name)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrCapabilityConfig
			}
			return err
		}
		if child.Archived || child.Kind == "pack" {
			return ErrCapabilityConfig
		}
	}
	return nil
}

func persistCapability(ctx context.Context, tx *sql.Tx, actor string, c Capability, create bool) error {
	spec, err := json.Marshal(c.Spec)
	if err != nil {
		return err
	}
	if create {
		_, err = tx.ExecContext(ctx, `INSERT INTO capabilities(team_id,name,kind,created_by,revision,description,spec,approved,archived) VALUES (?,?,?,?,?,?,?,?,?)`, c.Team, c.Name, c.Kind, c.CreatedBy, c.Revision, c.Description, string(spec), c.Approved, c.Archived)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE capabilities SET revision=?,description=?,spec=?,approved=?,archived=? WHERE team_id=? AND name=?`, c.Revision, c.Description, string(spec), c.Approved, c.Archived, c.Team, c.Name)
	}
	if err != nil {
		return err
	}
	definition, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO capability_revisions VALUES (?,?,?,?,?)", c.Team, c.Name, c.Revision, actor, string(definition)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM capability_pack_items WHERE team_id=? AND pack=?", c.Team, c.Name); err != nil {
		return err
	}
	if !c.Archived {
		for _, item := range c.Spec.Items {
			if _, err := tx.ExecContext(ctx, "INSERT INTO capability_pack_items VALUES (?,?,?)", c.Team, c.Name, item); err != nil {
				return err
			}
		}
	}
	return nil
}

// SaveCapability only saves definitions. MCP edits reset approval when executable
// configuration changes. An in-use MCP must be unassigned before such an edit.
func (s *Store) SaveCapability(ctx context.Context, actor string, in CapabilityInput) (result CapabilitySummary, err error) {
	c, err := normalizeCapability(in)
	if err != nil {
		return result, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		main, err := capabilityActor(ctx, tx, c.Team, actor)
		if err != nil {
			return err
		}
		var ids []string
		if c.Revision == 0 {
			if _, err := capabilityByName(ctx, tx, c.Team, c.Name); err == nil {
				return ErrConflict
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			c.CreatedBy = actor
		} else {
			old, users, err := editableCapability(ctx, tx, c.Team, actor, c.Name, c.Revision)
			if err != nil {
				return err
			}
			if c.Kind != old.Kind {
				return ErrCapabilityConfig
			}
			ids = users
			c.CreatedBy, c.Approved = old.CreatedBy, old.Approved
			before, _ := json.Marshal(old.Spec)
			after, _ := json.Marshal(c.Spec)
			// A member editing its own assigned pack must not bypass Main-only
			// assignment by adding another (already approved) server to the pack.
			if !main && c.Kind == "pack" && len(ids) > 0 && string(before) != string(after) {
				return ErrForbidden
			}
			if c.Kind == "mcp" && string(before) != string(after) {
				if len(ids) != 0 {
					return ErrCapabilityInUse
				}
				c.Approved = false
			}
		}
		if err := validateCapabilityPack(ctx, tx, c); err != nil {
			return err
		}
		create := c.Revision == 0
		c.Revision++
		if err := persistCapability(ctx, tx, actor, c, create); err != nil {
			return err
		}
		if err := reviseCapabilityBots(ctx, tx, c.Team, ids); err != nil {
			return err
		}
		if err := audit(ctx, tx, c.Team, actor, "save_capability", c.Name, ""); err != nil {
			return err
		}
		result = c.CapabilitySummary
		return nil
	})
	return
}

func (s *Store) ApproveCapability(ctx context.Context, team, actor, name string, revision int64) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		c, ids, err := editableCapability(ctx, tx, team, actor, name, revision)
		if err != nil {
			return err
		}
		if c.Kind != "mcp" {
			return ErrCapabilityConfig
		}
		if c.Approved {
			return nil
		}
		c.Approved = true
		c.Revision++
		if err := persistCapability(ctx, tx, actor, c, false); err != nil {
			return err
		}
		if err := reviseCapabilityBots(ctx, tx, team, ids); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "approve_capability", name, "")
	})
}

func (s *Store) ArchiveCapability(ctx context.Context, team, actor, name string, revision int64) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		c, ids, err := editableCapability(ctx, tx, team, actor, name, revision)
		if err != nil {
			return err
		}
		var referenced bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM capability_pack_items WHERE team_id=? AND item=?)", team, name).Scan(&referenced); err != nil {
			return err
		}
		if len(ids) != 0 || referenced {
			return ErrCapabilityInUse
		}
		c.Archived = true
		c.Revision++
		if err := persistCapability(ctx, tx, actor, c, false); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "archive_capability", name, "")
	})
}

func capabilitySelection(ctx context.Context, tx *sql.Tx, team, bot string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM bot_capabilities WHERE team_id=? AND bot_id=? ORDER BY name", team, bot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func expandCapabilities(ctx context.Context, tx *sql.Tx, team string, revision int64, names []string) (CapabilitySnapshot, error) {
	snapshot := CapabilitySnapshot{BotRevision: revision, Selected: []CapabilityRef{}, Expanded: []CapabilityRef{}}
	expanded := map[string]CapabilityRef{}
	for _, name := range names {
		c, err := capabilityByName(ctx, tx, team, name)
		if err != nil {
			return snapshot, err
		}
		if c.Archived {
			return snapshot, ErrCapabilityConfig
		}
		snapshot.Selected = append(snapshot.Selected, CapabilityRef{name, c.Revision})
		leaves := []Capability{c}
		if c.Kind == "pack" {
			leaves = nil
			for _, item := range c.Spec.Items {
				leaf, err := capabilityByName(ctx, tx, team, item)
				if err != nil {
					return snapshot, err
				}
				if leaf.Archived || leaf.Kind == "pack" {
					return snapshot, ErrCapabilityConfig
				}
				leaves = append(leaves, leaf)
			}
		}
		for _, leaf := range leaves {
			if leaf.Kind == "mcp" && !leaf.Approved {
				return snapshot, ErrCapabilityApproval
			}
			expanded[leaf.Name] = CapabilityRef{leaf.Name, leaf.Revision}
		}
	}
	if len(expanded) > 128 {
		return snapshot, ErrCapabilityConfig
	}
	for _, ref := range expanded {
		snapshot.Expanded = append(snapshot.Expanded, ref)
	}
	slices.SortFunc(snapshot.Expanded, func(a, b CapabilityRef) int { return strings.Compare(a.Name, b.Name) })
	return snapshot, nil
}

func recordCapabilitySnapshot(ctx context.Context, tx *sql.Tx, team, bot string) error {
	var revision int64
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM bots WHERE team_id=? AND id=?", team, bot).Scan(&revision); err != nil {
		return err
	}
	// Reject an oversized combined manifest during the assignment transaction,
	// rather than saving a Bot that cannot later open its session.
	if _, err := resolveBotCapabilities(ctx, tx, team, bot, revision); err != nil {
		return err
	}
	names, err := capabilitySelection(ctx, tx, team, bot)
	if err != nil {
		return err
	}
	snapshot, err := expandCapabilities(ctx, tx, team, revision, names)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO bot_capability_revisions VALUES (?,?,?,?)", team, bot, revision, string(raw))
	return err
}

func reviseCapabilityBots(ctx context.Context, tx *sql.Tx, team string, ids []string) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE bots SET revision=revision+1 WHERE team_id=? AND id=?", team, id); err != nil {
			return err
		}
		if err := recordCapabilitySnapshot(ctx, tx, team, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AssignBotCapabilities(ctx context.Context, team, actor, bot string, revision int64, names []string) error {
	names = slices.Clone(names)
	slices.Sort(names)
	if len(names) > 64 {
		return ErrCapabilityConfig
	}
	for i, name := range names {
		if !validCapabilityName(name) || (i > 0 && names[i-1] == name) {
			return ErrCapabilityConfig
		}
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := mutableBot(ctx, tx, team, actor, bot, revision); err != nil {
			return err
		}
		if err := capabilityBotsIdle(ctx, tx, team, []string{bot}); err != nil {
			return err
		}
		if _, err := expandCapabilities(ctx, tx, team, revision, names); err != nil {
			return err
		}
		current, err := capabilitySelection(ctx, tx, team, bot)
		if err != nil {
			return err
		}
		if slices.Equal(current, names) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM bot_capabilities WHERE team_id=? AND bot_id=?", team, bot); err != nil {
			return err
		}
		for _, name := range names {
			if _, err := tx.ExecContext(ctx, "INSERT INTO bot_capabilities VALUES (?,?,?)", team, bot, name); err != nil {
				return err
			}
		}
		if err := reviseCapabilityBots(ctx, tx, team, []string{bot}); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "assign_capabilities", bot, "")
	})
}

// BotCapabilitySnapshot is a credential-free configuration projection for
// assignment controls. Evidence of a particular Run's loaded policy comes from
// its execution receipt, not from the Bot's current selection.
func (s *Store) BotCapabilitySnapshot(ctx context.Context, team, actor, bot string, revision int64) (result CapabilitySnapshot, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		main, err := capabilityActor(ctx, tx, team, actor)
		if err != nil {
			return err
		}
		if !main && actor != bot {
			return ErrForbidden
		}
		var current int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM bots WHERE team_id=? AND id=?", team, bot).Scan(&current); err != nil {
			return err
		}
		if current != revision {
			return ErrConflict
		}
		names, err := capabilitySelection(ctx, tx, team, bot)
		if err != nil {
			return err
		}
		result, err = expandCapabilities(ctx, tx, team, revision, names)
		return err
	})
	return
}

// Authorized Host binding and assignment transactions use this resolver. Full
// definitions stay out of public Context projections and Run payloads.
func resolveBotCapabilities(ctx context.Context, tx *sql.Tx, team, bot string, revision int64) (*protocol.BotCapabilityManifest, error) {
	names, err := capabilitySelection(ctx, tx, team, bot)
	if err != nil {
		return nil, err
	}
	snapshot, err := expandCapabilities(ctx, tx, team, revision, names)
	if err != nil {
		return nil, err
	}
	manifest := &protocol.BotCapabilityManifest{BotRevision: revision, Items: []protocol.BotCapability{}}
	for _, ref := range snapshot.Expanded {
		c, err := capabilityByName(ctx, tx, team, ref.Name)
		if err != nil {
			return nil, err
		}
		manifest.Items = append(manifest.Items, protocol.BotCapability{Name: c.Name, Kind: c.Kind, Revision: c.Revision, Description: c.Description, MCP: c.Spec.MCP, Skill: c.Spec.Skill})
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if len(raw) > 1024*1024 {
		return nil, ErrCapabilityConfig
	}
	return manifest, nil
}
