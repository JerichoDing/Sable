package team

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
)

var ErrRestorePending = errors.New("team restore is incomplete; resume the prepared restore before opening")

type RestoreResult struct{ PreviousDirectory string }
type restoreManifest struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

func acquireStoreLock(path string) (*os.File, string, error) {
	if !filepath.IsAbs(path) {
		return nil, "", errors.New("team database path must be absolute")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, "", err
	}
	path = filepath.Join(dir, filepath.Base(path))
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, "", err
	}
	if err := lockFile(lock); err != nil {
		lock.Close()
		return nil, "", fmt.Errorf("%w: %v", ErrInUse, err)
	}
	return lock, path, nil
}

func inspectBackup(ctx context.Context, path string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("backup path must be absolute")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	path = resolved
	// Backup input is a standalone snapshot, not a live database plus WAL.
	// immutable prevents even SQLite's read-only WAL reader from changing SHM.
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return nil, errors.New("restore requires a standalone snapshot; source has a nonempty WAL")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	q := u.Query()
	q.Set("mode", "ro")
	q.Set("immutable", "1")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*Store, error) { db.Close(); return nil, err }
	var version, app int
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return fail(err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if app != 1297699924 || version < 1 || version > schemaVersion {
		return fail(ErrVersion)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err != nil {
		return fail(err)
	}
	if check != "ok" {
		return fail(errors.New("backup integrity check failed"))
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fail(err)
	}
	bad := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fail(err)
	}
	if bad {
		return fail(errors.New("backup contains foreign key violations"))
	}
	if err := checkSchema(ctx, db, version); err != nil {
		return fail(err)
	}
	return &Store{db: db}, nil
}

// RestoreBackup installs a validated copy only while no application owns the
// target. Its former database/WAL/SHM bytes are retained together. A durable
// marker prevents Open from reading a mixed old/new state after interruption.
// This is an explicit maintenance command; it is never invoked at startup.
func RestoreBackup(ctx context.Context, source, destination string) (RestoreResult, error) {
	return restoreBackup(ctx, source, destination, nil)
}

func restoreBackup(ctx context.Context, source, destination string, hook func(string) error) (RestoreResult, error) {
	lock, path, err := acquireStoreLock(destination)
	if err != nil {
		return RestoreResult{}, err
	}
	defer lock.Close()
	defer unlockFile(lock)
	if _, err := os.Lstat(path + ".restore.json"); err == nil {
		return RestoreResult{}, ErrRestorePending
	} else if !errors.Is(err, os.ErrNotExist) {
		return RestoreResult{}, err
	}
	if a, err := os.Stat(source); err == nil {
		if b, err := os.Stat(path); err == nil && os.SameFile(a, b) {
			return RestoreResult{}, errors.New("restore source is the target")
		}
	}
	backup, err := inspectBackup(ctx, source)
	if err != nil {
		return RestoreResult{}, err
	}
	defer backup.Close()
	// A DB-only snapshot carries historical grants but no corresponding values.
	// Never combine those grants with the destination's current credentials.
	if _, err := os.Lstat(path + ".secrets.json"); err == nil {
		return RestoreResult{}, errors.New("database-only restore requires a destination without an existing secrets vault")
	} else if !errors.Is(err, os.ErrNotExist) {
		return RestoreResult{}, err
	}
	m := restoreManifest{ID: rand.Text()}
	dir := filepath.Join(path+".recovery", m.ID)
	previous := filepath.Join(dir, "previous")
	if err := os.MkdirAll(previous, 0700); err != nil {
		return RestoreResult{}, err
	}
	result := RestoreResult{PreviousDirectory: previous}
	stage := filepath.Join(dir, "replacement.db")
	working := filepath.Join(dir, "upgrade.db")
	if err := backup.Backup(ctx, working); err != nil {
		return result, fmt.Errorf("stage backup: %w", err)
	}
	// Upgrade the staged copy, never the supplied source backup.
	prepared, err := Open(ctx, working)
	if err != nil {
		return result, fmt.Errorf("open staged backup: %w", err)
	}
	// Materialize a second standalone snapshot after upgrade. The installation
	// never depends on checkpointing, copying or moving a live WAL database.
	err = prepared.Backup(ctx, stage)
	err = errors.Join(err, prepared.Close())
	if err != nil {
		return result, fmt.Errorf("materialize upgraded backup: %w", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return result, err
		}
		if err := copyDurable(path+suffix, filepath.Join(previous, "database.db"+suffix)); err != nil {
			return result, err
		}
	}
	if err := syncDirectory(previous); err != nil {
		return result, err
	}
	if err := syncDirectory(dir); err != nil {
		return result, err
	}
	if err := syncDirectory(path + ".recovery"); err != nil {
		return result, err
	}
	m.SHA256, err = fileDigest(stage)
	if err != nil {
		return result, err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return result, err
	}
	markerTemp := filepath.Join(dir, "manifest.tmp")
	if err := writeDurable(markerTemp, data); err != nil {
		return result, err
	}
	if err := os.Rename(markerTemp, path+".restore.json"); err != nil {
		return result, err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return result, err
	}
	if hook != nil {
		if err := hook("prepared"); err != nil {
			return result, err
		}
	}
	return result, installPrepared(ctx, path, m, hook)
}

// ResumeRestore completes a previously prepared installation. It never chooses
// a different snapshot and preserves the original recovery directory.
func ResumeRestore(ctx context.Context, destination string) (RestoreResult, error) {
	lock, path, err := acquireStoreLock(destination)
	if err != nil {
		return RestoreResult{}, err
	}
	defer lock.Close()
	defer unlockFile(lock)
	data, err := os.ReadFile(path + ".restore.json")
	if err != nil {
		return RestoreResult{}, err
	}
	var m restoreManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return RestoreResult{}, err
	}
	if !scopeID.MatchString(m.ID) || len(m.SHA256) != 64 {
		return RestoreResult{}, errors.New("invalid recovery manifest")
	}
	result := RestoreResult{PreviousDirectory: filepath.Join(path+".recovery", m.ID, "previous")}
	return result, installPrepared(ctx, path, m, nil)
}

func installPrepared(ctx context.Context, path string, m restoreManifest, hook func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Join(path+".recovery", m.ID)
	stage := filepath.Join(dir, "replacement.db")
	hash, err := fileDigest(stage)
	if err != nil {
		return err
	}
	if hash != m.SHA256 {
		return errors.New("prepared restore was modified")
	}
	copyPath := filepath.Join(dir, "install-"+rand.Text()+".db")
	if err := copyDurable(stage, copyPath); err != nil {
		return err
	}
	defer os.Remove(copyPath)
	if hash, err := fileDigest(copyPath); err != nil || hash != m.SHA256 {
		return errors.New("restore copy verification failed")
	}
	// The marker is durable and Open refuses the target from this point. If
	// interrupted, replaying this installation uses the same retained snapshot.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if hook != nil {
		if err := hook("wal-removed"); err != nil {
			return err
		}
	}
	if err := os.Rename(copyPath, path); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if hook != nil {
		if err := hook("installed"); err != nil {
			return err
		}
	}
	if err := os.Remove(path + ".restore.json"); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func copyDurable(source, destination string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
func writeDurable(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}
func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
