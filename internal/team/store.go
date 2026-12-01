// Package team owns product identity and durable run bookkeeping, never the Agent loop.
package team

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

var (
	ErrVersion   = errors.New("unsupported team database version")
	ErrConflict  = errors.New("request or state conflict")
	ErrForbidden = errors.New("team operation forbidden")
)

type Store struct {
	db          *sql.DB
	reader      *sql.DB
	path        string
	vaultMu     sync.Mutex
	credentials CredentialStore
}

// Keep product identifiers compatible with the sidecar's SessionScope contract.
var scopeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Open opens only the explicitly supplied product database. Callers choose when
// to provision it; existing SDK/session files are never imported implicitly.
func Open(ctx context.Context, path string) (*Store, error) {
	return openWithCredentials(ctx, path, migrationV2, systemCredentials())
}

func openWithMigration(ctx context.Context, path, upgrade string) (*Store, error) {
	return openWithCredentials(ctx, path, upgrade, systemCredentials())
}

func openWithCredentials(ctx context.Context, path, upgrade string, credentials CredentialStore) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("team database path must be absolute")
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err := os.Lstat(path + ".restore.json"); err == nil {
		return nil, ErrRestorePending
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err == nil {
		f.Close()
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	q := u.Query()
	q.Set("_txlock", "immediate")
	q.Add("_pragma", "foreign_keys=ON")
	q.Add("_pragma", "busy_timeout=5000")
	q.Add("_pragma", "synchronous=FULL")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*Store, error) { db.Close(); return nil, err }
	// Inspect without changing journal mode or migrating unknown/corrupt files.
	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version < 0 || version > schemaVersion {
		return fail(ErrVersion)
	}
	var application int
	if err = db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&application); err != nil {
		return fail(err)
	}
	if (version != 0 && application != 1297699924) || (version == 0 && application != 0) {
		return fail(errors.New("database is not a MyGo team store"))
	}
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return fail(err)
	}
	if integrity != "ok" {
		return fail(fmt.Errorf("team database integrity: %s", integrity))
	}
	if version > 0 {
		if err := checkSchema(ctx, db, version); err != nil {
			return fail(err)
		}
	}
	if err = os.Chmod(path, 0600); err != nil {
		return fail(err)
	}
	if err = migrate(ctx, db, path, version, upgrade); err != nil {
		return fail(err)
	}
	if err = initProjectBindings(ctx, db); err != nil {
		return fail(err)
	}
	var journal string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journal); err != nil {
		return fail(err)
	}
	if journal != "wal" {
		return fail(errors.New("team database did not enter WAL mode"))
	}
	// Read-only snapshots use deferred transactions on a separate WAL connection.
	q.Set("mode", "ro")
	q.Del("_txlock")
	u.RawQuery = q.Encode()
	reader, err := sql.Open("sqlite", u.String())
	if err != nil {
		return fail(err)
	}
	store := &Store{db: db, reader: reader, path: path, credentials: credentials}
	if err := store.migrateLegacySecrets(ctx); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	if s.reader != nil {
		return errors.Join(s.reader.Close(), s.db.Close())
	}
	return s.db.Close()
}

// Backup produces a consistent standalone snapshot including committed WAL
// content. SQLite refuses existing destinations; no file is overwritten.
func (s *Store) Backup(ctx context.Context, destination string) error {
	if !filepath.IsAbs(destination) {
		return errors.New("backup path must be absolute")
	}
	if _, err := os.Lstat(destination); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Publish only a completed, scrubbed backup. A hard link atomically
	// claims the requested destination without replacing an existing file.
	file, err := os.CreateTemp(filepath.Dir(destination), ".team-backup-*")
	if err != nil {
		return err
	}
	staged := file.Name()
	defer os.Remove(staged)
	if err := file.Close(); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", staged); err != nil {
		return err
	}
	if err := clearBackupCredentials(ctx, staged); err != nil {
		return err
	}
	file, err = os.OpenFile(staged, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Link(staged, destination); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(destination))
}

func (s *Store) readSnapshot(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func audit(ctx context.Context, tx *sql.Tx, team, actor, action, subject, request string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO audit(team_id,actor,action,subject,request_id,detail) VALUES (?,?,?,?,?,'{}')", team, actor, action, subject, request)
	return err
}

func mainActor(ctx context.Context, tx *sql.Tx, team, actor string) error {
	var role string
	if err := tx.QueryRowContext(ctx, "SELECT role FROM bots WHERE team_id=? AND id=?", team, actor).Scan(&role); err != nil || role != "main" {
		return ErrForbidden
	}
	return nil
}

// Bootstrap atomically creates the first workspace and Main. This is a host
// provisioning command, not a model-callable tool.
func (s *Store) Bootstrap(ctx context.Context, team, name, main, root string) error {
	if !scopeID.MatchString(team) || !scopeID.MatchString(main) || !filepath.IsAbs(root) {
		return errors.New("invalid team bootstrap")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		for _, stmt := range []struct {
			q    string
			args []any
		}{
			{"INSERT INTO teams VALUES (?,?)", []any{team, name}},
			{"INSERT INTO workspaces VALUES (?,'default',?)", []any{team, root}},
			{"INSERT INTO bots(team_id,id,workspace_id,role,name) VALUES (?,?,'default','main',?)", []any{team, main, name}},
		} {
			if _, err := tx.ExecContext(ctx, stmt.q, stmt.args...); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, "host", "bootstrap", main, "")
	})
}

func (s *Store) AddBot(ctx context.Context, team, actor, id, name string) error {
	// Compatibility helper shares the managed command's validation/ACL and also
	// works for teams provisioned without the historical default workspace row.
	owner, err := s.Bot(ctx, team, actor)
	if err != nil || owner.Role != "main" {
		return ErrForbidden
	}
	return s.CreateBot(ctx, actor, Bot{Team: team, ID: id, Name: name, Role: "member", ProjectRoot: owner.ProjectRoot})
}

func (s *Store) CreateContext(ctx context.Context, team, actor, bot, id string) error {
	if !scopeID.MatchString(id) {
		return errors.New("invalid context ID")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO conversations VALUES (?,?,'direct')", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?,?,?,?)", team, id, id, bot); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "create_context", id, "")
	})
}
