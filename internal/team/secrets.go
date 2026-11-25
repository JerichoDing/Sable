package team

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"regexp"
	"slices"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"
)

var (
	ErrSecretConfig = errors.New("密钥名称须以大写字母开头，仅含大写字母、数字与下划线（最长 64 位），且值至少 4 个字符")
	secretNameRe    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

type SecretMeta struct {
	NeedsEntry bool     `json:"needsEntry,omitempty"`
	Team       string   `json:"team"`
	Name       string   `json:"name"`
	Purpose    string   `json:"purpose"`
	ScopeAll   bool     `json:"scopeAll"`
	BotIDs     []string `json:"botIds,omitempty"`
	CreatedAt  int64    `json:"createdAt"`
	UpdatedAt  int64    `json:"updatedAt"`
	LastUsedAt int64    `json:"lastUsedAt"`
}

type SecretRequest struct {
	Team      string `json:"team"`
	ID        string `json:"id"`
	BotID     string `json:"botId"`
	ContextID string `json:"contextId"`
	Name      string `json:"name"`
	Purpose   string `json:"purpose"`
	State     string `json:"state"`
	CreatedAt int64  `json:"createdAt"`
}

func NormalizeSecretName(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimLeft(s, "$")
	for strings.HasPrefix(s, "PILOT_SECRET_") || strings.HasPrefix(s, "DSH_SECRET_") {
		s = strings.TrimPrefix(s, "PILOT_SECRET_")
		s = strings.TrimPrefix(s, "DSH_SECRET_")
	}
	var b strings.Builder
	prevUnderscore := false
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if b.Len() > 0 && !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.Trim(b.String(), "_")
}

func encodeSecretScope(scopeAll bool, botIDs []string) string {
	if scopeAll {
		return "all"
	}
	clean := make([]string, 0, len(botIDs))
	for _, id := range botIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	data, _ := json.Marshal(clean)
	return string(data)
}

func decodeSecretScope(raw string) (bool, []string) {
	if raw == "" || raw == "all" {
		return true, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return false, nil
	}
	return false, ids
}

func (s *Store) secretsFilePath() string {
	if s.path == "" {
		return ""
	}
	return s.path + ".secrets.json"
}

func (s *Store) readSecretVaultLocked() (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	p := s.secretsFilePath()
	if p == "" {
		return out, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]map[string]string{}
	}
	return out, nil
}

func (s *Store) Secrets(ctx context.Context, teamID string) ([]SecretMeta, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name,purpose,scope,created_at,updated_at,last_used_at,credential_id='' FROM secret_metadata WHERE team_id=? ORDER BY name", teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SecretMeta
	for rows.Next() {
		m := SecretMeta{Team: teamID}
		var scope string
		if err := rows.Scan(&m.Name, &m.Purpose, &scope, &m.CreatedAt, &m.UpdatedAt, &m.LastUsedAt, &m.NeedsEntry); err != nil {
			return nil, err
		}
		m.ScopeAll, m.BotIDs = decodeSecretScope(scope)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SaveSecret(ctx context.Context, teamID, rawName, value, purpose string, scopeAll bool, botIDs []string) error {
	name := NormalizeSecretName(rawName)
	if !scopeID.MatchString(teamID) || !secretNameRe.MatchString(name) || len([]rune(value)) < 4 || strings.TrimSpace(value) == "" || len(purpose) > 500 {
		return ErrSecretConfig
	}
	scope := encodeSecretScope(scopeAll, botIDs)
	now := time.Now().UnixMilli()

	s.vaultMu.Lock()
	defer s.vaultMu.Unlock()
	id := "team-" + rand.Text()
	if err := s.credentials.Set(id, []byte(value)); err != nil {
		return fmt.Errorf("系统凭据库保存失败: %w", err)
	}
	var previous string
	txErr := s.transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT credential_id FROM secret_metadata WHERE team_id=? AND name=?", teamID, name).Scan(&previous)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO secret_metadata(team_id,name,purpose,scope,created_at,updated_at,last_used_at,credential_id)
			VALUES(?,?,?,?,?,?,0,?) ON CONFLICT(team_id,name) DO UPDATE SET
			purpose=excluded.purpose,scope=excluded.scope,updated_at=excluded.updated_at,credential_id=excluded.credential_id`,
			teamID, name, strings.TrimSpace(purpose), scope, now, now, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE secret_requests SET state='resolved' WHERE team_id=? AND name=? AND state='pending'", teamID, name); err != nil {
			return err
		}
		return audit(ctx, tx, teamID, "host", "save_secret", name, "")
	})
	if txErr != nil {
		return errors.Join(txErr, s.removeCredential(id))
	}
	return s.removeCredential(previous)
}

func (s *Store) UpdateSecretMeta(ctx context.Context, teamID, rawName, purpose string, scopeAll bool, botIDs []string) error {
	name := NormalizeSecretName(rawName)
	if !scopeID.MatchString(teamID) || !secretNameRe.MatchString(name) || len(purpose) > 500 {
		return ErrSecretConfig
	}
	scope := encodeSecretScope(scopeAll, botIDs)
	now := time.Now().UnixMilli()
	return s.transaction(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE secret_metadata SET purpose=?,scope=?,updated_at=? WHERE team_id=? AND name=?",
			strings.TrimSpace(purpose), scope, now, teamID, name)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		return audit(ctx, tx, teamID, "host", "update_secret_meta", name, "")
	})
}

func (s *Store) DeleteSecret(ctx context.Context, teamID, rawName string) error {
	name := NormalizeSecretName(rawName)
	s.vaultMu.Lock()
	defer s.vaultMu.Unlock()
	var old string
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT credential_id FROM secret_metadata WHERE team_id=? AND name=?", teamID, name).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM secret_metadata WHERE team_id=? AND name=?", teamID, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE secret_requests SET state='cancelled' WHERE team_id=? AND name=? AND state='pending'", teamID, name); err != nil {
			return err
		}
		return audit(ctx, tx, teamID, "host", "delete_secret", name, "")
	}); err != nil {
		return err
	}
	return s.removeCredential(old)
}

func (s *Store) authorizedSecretsTx(ctx context.Context, tx *sql.Tx, teamID, botID string) ([]protocol.BotSecretEnv, error) {
	values, err := s.credentialValues(ctx, tx, teamID, botID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	for _, secret := range values {
		if _, err := tx.ExecContext(ctx, "UPDATE secret_metadata SET last_used_at=? WHERE team_id=? AND name=?", now, teamID, secret.Name); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (s *Store) CreateSecretRequest(ctx context.Context, teamID, botID, contextID, rawName, purpose string) (SecretRequest, error) {
	name := NormalizeSecretName(rawName)
	if !scopeID.MatchString(teamID) || !scopeID.MatchString(botID) || !scopeID.MatchString(contextID) || !secretNameRe.MatchString(name) || len(purpose) > 500 {
		return SecretRequest{}, ErrSecretConfig
	}
	req := SecretRequest{
		Team:      teamID,
		ID:        "secreq-" + rand.Text(),
		BotID:     botID,
		ContextID: contextID,
		Name:      name,
		Purpose:   strings.TrimSpace(purpose),
		State:     "pending",
		CreatedAt: time.Now().UnixMilli(),
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var existingID string
		err := tx.QueryRowContext(ctx, "SELECT id FROM secret_requests WHERE team_id=? AND context_id=? AND name=? AND state='pending' LIMIT 1",
			teamID, contextID, name).Scan(&existingID)
		if err == nil {
			req.ID = existingID
			_, err = tx.ExecContext(ctx, "UPDATE secret_requests SET purpose=? WHERE team_id=? AND id=?", req.Purpose, teamID, existingID)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO secret_requests(team_id,id,bot_id,context_id,name,purpose,state,created_at) VALUES (?,?,?,?,?,?,'pending',?)",
			req.Team, req.ID, req.BotID, req.ContextID, req.Name, req.Purpose, req.CreatedAt)
		return err
	})
	return req, err
}

func (s *Store) PendingSecretRequests(ctx context.Context, teamID, contextID string) ([]SecretRequest, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,bot_id,context_id,name,purpose,state,created_at FROM secret_requests WHERE team_id=? AND (?='' OR context_id=?) AND state='pending' ORDER BY created_at",
		teamID, contextID, contextID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SecretRequest
	for rows.Next() {
		r := SecretRequest{Team: teamID}
		if err := rows.Scan(&r.ID, &r.BotID, &r.ContextID, &r.Name, &r.Purpose, &r.State, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ResolveSecretRequest(ctx context.Context, teamID, reqID, value string, scopeAll bool) error {
	var r SecretRequest
	err := s.db.QueryRowContext(ctx, "SELECT bot_id,context_id,name,purpose FROM secret_requests WHERE team_id=? AND id=?", teamID, reqID).
		Scan(&r.BotID, &r.ContextID, &r.Name, &r.Purpose)
	if err != nil {
		return err
	}
	metaList, err := s.Secrets(ctx, teamID)
	if err != nil {
		return err
	}
	var existing *SecretMeta
	for i := range metaList {
		if metaList[i].Name == r.Name {
			existing = &metaList[i]
			break
		}
	}
	mergedScopeAll := scopeAll || (existing != nil && existing.ScopeAll)
	var botIDs []string
	if !mergedScopeAll {
		if existing != nil {
			botIDs = append(botIDs, existing.BotIDs...)
		}
		if !slices.Contains(botIDs, r.BotID) {
			botIDs = append(botIDs, r.BotID)
		}
	}
	purpose := r.Purpose
	if purpose == "" && existing != nil {
		purpose = existing.Purpose
	}
	if strings.TrimSpace(value) != "" {
		if err := s.SaveSecret(ctx, teamID, r.Name, value, purpose, mergedScopeAll, botIDs); err != nil {
			return err
		}
	} else {
		if existing == nil {
			return ErrSecretConfig
		}
		if err := s.UpdateSecretMeta(ctx, teamID, r.Name, purpose, mergedScopeAll, botIDs); err != nil {
			return err
		}
	}
	_, err = s.db.ExecContext(ctx, "UPDATE secret_requests SET state='resolved' WHERE team_id=? AND id=?", teamID, reqID)
	return err
}

func (s *Store) CancelSecretRequest(ctx context.Context, teamID, reqID string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE secret_requests SET state='cancelled' WHERE team_id=? AND id=?", teamID, reqID)
	return err
}

func pruneBotFromSecretScopesTx(ctx context.Context, tx *sql.Tx, teamID, botID string) error {
	rows, err := tx.QueryContext(ctx, "SELECT name,scope FROM secret_metadata WHERE team_id=?", teamID)
	if err != nil {
		return err
	}
	type update struct{ name, scope string }
	var updates []update
	for rows.Next() {
		var name, scope string
		if err := rows.Scan(&name, &scope); err != nil {
			rows.Close()
			return err
		}
		all, ids := decodeSecretScope(scope)
		if !all && slices.Contains(ids, botID) {
			filtered := slices.DeleteFunc(ids, func(x string) bool { return x == botID })
			updates = append(updates, update{name: name, scope: encodeSecretScope(false, filtered)})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, "UPDATE secret_metadata SET scope=? WHERE team_id=? AND name=?", u.scope, teamID, u.name); err != nil {
			return err
		}
	}
	return nil
}
