package planning

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"sable/internal/appenv"
)

//go:embed schema.sql
var schemaSQL string

const (
	planningSchemaVersion = 1
	planningApplicationID = 0x5342504C // "SBPL" (Sable Planning)
)

// DefaultDBPath returns ~/.sable(-dev|-test)/planning.db.
func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appenv.DataRoot(home), "planning.db"), nil
}

type Store struct {
	db     *sql.DB
	reader *sql.DB
	path   string
}

func Open(ctx context.Context, path string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("planning database path must be absolute")
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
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
	fail := func(err error) (*Store, error) { _ = db.Close(); return nil, err }

	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version < 0 || version > planningSchemaVersion {
		return fail(ErrVersion)
	}
	var appID int
	if err = db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return fail(err)
	}
	if (version != 0 && appID != planningApplicationID) || (version == 0 && appID != 0) {
		return fail(errors.New("database is not a Sable planning store"))
	}
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return fail(err)
	}
	if integrity != "ok" {
		return fail(fmt.Errorf("planning database integrity: %s", integrity))
	}
	if err = os.Chmod(path, 0600); err != nil {
		return fail(err)
	}
	if version == 0 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", planningApplicationID)); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", planningSchemaVersion)); err != nil {
			_ = tx.Rollback()
			return fail(err)
		}
		if err := tx.Commit(); err != nil {
			return fail(err)
		}
	}
	// EventKit stores only completion. Keep the local start instant independently
	// so an incomplete reminder can be either pending or already in progress.
	if _, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS todo_starts (
		todo_id TEXT PRIMARY KEY REFERENCES todos(id) ON DELETE CASCADE, started_at INTEGER NOT NULL);
		CREATE TRIGGER IF NOT EXISTS clear_completed_start AFTER UPDATE OF status ON todos
		WHEN NEW.status = 'completed' BEGIN DELETE FROM todo_starts WHERE todo_id = NEW.id; END;`); err != nil {
		return fail(err)
	}
	var journal string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journal); err != nil {
		return fail(err)
	}
	if journal != "wal" {
		return fail(errors.New("planning database did not enter WAL mode"))
	}

	q.Set("mode", "ro")
	q.Del("_txlock")
	u.RawQuery = q.Encode()
	reader, err := sql.Open("sqlite", u.String())
	if err != nil {
		return fail(err)
	}
	return &Store{db: db, reader: reader, path: path}, nil
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var first error
	if s.reader != nil {
		if err := s.reader.Close(); err != nil && first == nil {
			first = err
		}
	}
	if s.db != nil {
		if err := s.db.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *Store) Path() string { return s.path }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Reader() *sql.DB { return s.reader }

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
