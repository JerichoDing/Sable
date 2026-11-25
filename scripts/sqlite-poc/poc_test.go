package sqlitepoc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// Tests only disposable databases. This module is a decision spike, not the
// application store; it cannot migrate or open the user's real application data.
func newStore(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	db, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	if table != "messages" && table != "outbox" {
		t.Fatal("invalid test table")
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWALAndForeignKeys(t *testing.T) {
	db, _ := newStore(t)
	var mode string
	var foreignKeys int
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || foreignKeys != 1 {
		t.Fatalf("mode=%q foreignKeys=%d", mode, foreignKeys)
	}
	if _, err := db.Exec("INSERT INTO outbox(message_id, recipient) VALUES ('missing', 'writer')"); err == nil {
		t.Fatal("orphan delivery accepted")
	}
}

func TestMessageAndOutboxAtomicRollback(t *testing.T) {
	db, _ := newStore(t)
	sentinel := errors.New("simulated crash boundary before outbox")
	err := enqueue(context.Background(), db, "m1", "request1", "writer", func() error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Fatalf("error=%v", err)
	}
	if count(t, db, "messages") != 0 || count(t, db, "outbox") != 0 {
		t.Fatal("partial transaction survived")
	}
}

func TestIdempotentRequestAndRecipient(t *testing.T) {
	db, _ := newStore(t)
	for i := 0; i < 3; i++ {
		if err := enqueue(context.Background(), db, "m1", "request1", "writer", nil); err != nil {
			t.Fatal(err)
		}
	}
	// Same client request with a newly generated message ID still maps to the
	// existing message. No orphan or duplicate message is allowed.
	if err := enqueue(context.Background(), db, "m2", "request1", "writer", nil); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "messages") != 1 || count(t, db, "outbox") != 1 {
		t.Fatal("duplicate request was not deduplicated")
	}
}

func TestReopenPreservesCommittedQueue(t *testing.T) {
	db, path := newStore(t)
	if err := enqueue(context.Background(), db, "m1", "request1", "coder", nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if count(t, reopened, "messages") != 1 || count(t, reopened, "outbox") != 1 {
		t.Fatal("committed queue lost on reopen")
	}
}

func TestConcurrentProducersSingleWriter(t *testing.T) {
	db, _ := newStore(t)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- enqueue(context.Background(), db, fmt.Sprintf("m%d", i), fmt.Sprintf("r%d", i), "writer", nil)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count(t, db, "messages") != n || count(t, db, "outbox") != n {
		t.Fatal("lost concurrent enqueue")
	}
}
