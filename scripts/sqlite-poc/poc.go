// Package sqlitepoc is an isolated storage decision spike for DS-Bot alignment.
// It is intentionally a separate module: no new database dependency enters the
// application until the TeamService schema and migration policy are implemented.
package sqlitepoc

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

func openStore(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// One connection makes this spike's writer ownership and connection-local
	// pragmas explicit. Production pooling needs its own initialization policy.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	const schema = `
PRAGMA journal_mode=WAL;
PRAGMA synchronous=FULL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS messages (
  id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS outbox (
  message_id TEXT NOT NULL REFERENCES messages(id),
  recipient TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'queued',
  PRIMARY KEY(message_id, recipient)
);`
	if _, err = db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize spike database: %w", err)
	}
	return db, nil
}

// enqueue demonstrates one atomic message+outbox write. fault is a test-only
// transaction-boundary hook; no external operation runs inside this transaction.
func enqueue(ctx context.Context, db *sql.DB, messageID, requestID, recipient string, fault func() error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx,
		"INSERT INTO messages(id, request_id) VALUES (?, ?) ON CONFLICT(request_id) DO NOTHING",
		messageID, requestID); err != nil {
		return err
	}
	// Reuse the original ID after a client retries with a freshly generated ID.
	if err = tx.QueryRowContext(ctx, "SELECT id FROM messages WHERE request_id = ?", requestID).Scan(&messageID); err != nil {
		return err
	}
	if fault != nil {
		if err = fault(); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx,
		"INSERT INTO outbox(message_id, recipient) VALUES (?, ?) ON CONFLICT(message_id, recipient) DO NOTHING",
		messageID, recipient); err != nil {
		return err
	}
	return tx.Commit()
}
