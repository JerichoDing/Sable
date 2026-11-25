package team

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"mygo-pilot/internal/protocol"
)

// CredentialStore addresses individual values by a random, immutable account ID.
// Only the local live database associates those IDs with team grants.
type CredentialStore interface {
	Set(string, []byte) error
	Get(string) ([]byte, error)
	Delete(string) error
}

func systemCredentials() CredentialStore { return mygo.Secrets }
func (s *Store) removeCredential(id string) error {
	if id == "" {
		return nil
	}
	err := s.credentials.Delete(id)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

type credentialReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *Store) credentialValues(ctx context.Context, q credentialReader, teamID, botID string) ([]protocol.BotSecretEnv, error) {
	rows, err := q.QueryContext(ctx, "SELECT name,scope,credential_id FROM secret_metadata WHERE team_id=? AND credential_id<>'' ORDER BY name", teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []protocol.BotSecretEnv
	for rows.Next() {
		var name, scope, id string
		if err := rows.Scan(&name, &scope, &id); err != nil {
			return nil, err
		}
		all, bots := decodeSecretScope(scope)
		if botID != "" && !all && !slices.Contains(bots, botID) {
			continue
		}
		value, err := s.credentials.Get(id)
		if errors.Is(err, mygo.ErrSecretNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("系统凭据库读取失败: %w", err)
		}
		if botID == "" || len([]rune(string(value))) >= 4 {
			values = append(values, protocol.BotSecretEnv{Name: name, Value: string(value)})
		}
	}
	return values, rows.Err()
}

// On interruption the plaintext remains available until the entire manifest is
// committed. A retry verifies previously migrated values before unlinking it.
func (s *Store) migrateLegacySecrets(ctx context.Context) error {
	path := s.secretsFilePath()
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("旧凭据文件不是普通文件")
	}
	values, err := s.readSecretVaultLocked()
	if err != nil {
		return err
	}
	var added []string
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		for teamID, team := range values {
			for name, value := range team {
				var id string
				if err := tx.QueryRowContext(ctx, "SELECT credential_id FROM secret_metadata WHERE team_id=? AND name=?", teamID, name).Scan(&id); err != nil {
					return fmt.Errorf("旧凭据的授权元数据缺失，原文件已保留: %w", err)
				}
				if id == "" {
					id = "team-" + rand.Text()
					if err := s.credentials.Set(id, []byte(value)); err != nil {
						return err
					}
					added = append(added, id)
					if _, err := tx.ExecContext(ctx, "UPDATE secret_metadata SET credential_id=? WHERE team_id=? AND name=?", id, teamID, name); err != nil {
						return err
					}
				}
				saved, err := s.credentials.Get(id)
				if err != nil {
					return err
				}
				if !bytes.Equal(saved, []byte(value)) {
					return errors.New("无法验证凭据迁移，旧文件已保留")
				}
			}
		}
		return nil
	})
	if err != nil {
		for _, id := range added {
			err = errors.Join(err, s.removeCredential(id))
		}
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

// Backups carry grants and display metadata. Restoring always requires the
// owner to re-enter values, including when restoring to the original computer.
func clearBackupCredentials(ctx context.Context, path string) error {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=rw"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 13 {
		return nil
	}
	_, err = db.ExecContext(ctx, "PRAGMA secure_delete=ON; UPDATE secret_metadata SET credential_id='', last_used_at=0 WHERE credential_id<>''")
	return err
}
