package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	syncDebounceInterval = 800 * time.Millisecond
	syncPeriodicInterval = 30 * time.Second
	syncBaseBackoff      = 5 * time.Second
	syncMaxBackoff       = time.Hour
)

// SyncCoordinator runs single-flight 5-stage EventKit reconciliation for both
// Managed Sync Profiles and External Native Connections.
type SyncCoordinator struct {
	svc    *Service
	client EventKitClient

	ctx        context.Context
	cancel     context.CancelFunc
	triggerCh  chan struct{}
	runMu      sync.Mutex
	mu         sync.Mutex
	stopped    bool
	once       sync.Once
	unsubBus   func()
	unsubEK    func()
	debounceMu sync.Mutex
	debounceT  *time.Timer
}

func NewSyncCoordinator(svc *Service, client EventKitClient) *SyncCoordinator {
	if client == nil {
		client = NewSystemEventKitClient()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &SyncCoordinator{
		svc:       svc,
		client:    client,
		ctx:       ctx,
		cancel:    cancel,
		triggerCh: make(chan struct{}, 1),
	}
}

func (c *SyncCoordinator) Client() EventKitClient { return c.client }

func (c *SyncCoordinator) Start() {
	c.once.Do(func() {
		if c.svc != nil {
			c.unsubBus = c.svc.Events().Subscribe(func(ev Event) {
				if ev.Kind == EventPlanningChanged && (ev.Entity == "todo" || ev.Entity == "calendar_event") {
					c.TriggerSoon()
				}
			})
		}
		if c.client != nil && c.client.Supported() {
			c.unsubEK = c.client.SubscribeChanges(func() {
				c.triggerDebounced()
			})
		}
		go c.loop()
		c.TriggerSoon()
	})
}

func (c *SyncCoordinator) Stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	c.cancel()
	unsubBus := c.unsubBus
	unsubEK := c.unsubEK
	c.mu.Unlock()

	c.debounceMu.Lock()
	if c.debounceT != nil {
		c.debounceT.Stop()
		c.debounceT = nil
	}
	c.debounceMu.Unlock()

	if unsubBus != nil {
		unsubBus()
	}
	if unsubEK != nil {
		unsubEK()
	}
}

func (c *SyncCoordinator) TriggerSoon() {
	select {
	case c.triggerCh <- struct{}{}:
	default:
	}
}

func (c *SyncCoordinator) triggerDebounced() {
	c.debounceMu.Lock()
	defer c.debounceMu.Unlock()
	if c.debounceT != nil {
		c.debounceT.Reset(syncDebounceInterval)
		return
	}
	c.debounceT = time.AfterFunc(syncDebounceInterval, func() {
		c.TriggerSoon()
	})
}

func (c *SyncCoordinator) loop() {
	t := time.NewTicker(syncPeriodicInterval)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			_ = c.SyncNow(c.ctx)
		case <-c.triggerCh:
			_ = c.SyncNow(c.ctx)
		}
	}
}

// ---------------------------------------------------------------------------
// Managed Sync Profiles & External Native Connections CRUD
// ---------------------------------------------------------------------------

func (c *SyncCoordinator) ListSyncProfiles(ctx context.Context) ([]SyncProfile, error) {
	rows, err := c.svc.store.reader.QueryContext(ctx,
		`SELECT id, kind, enabled, target_id, target_name, direction, created_at, updated_at
		 FROM planning_sync_profiles ORDER BY kind ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SyncProfile
	for rows.Next() {
		var p SyncProfile
		var en int
		if err := rows.Scan(&p.ID, &p.Kind, &en, &p.TargetID, &p.TargetName, &p.Direction, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Enabled = en != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (c *SyncCoordinator) UpsertSyncProfile(ctx context.Context, p SyncProfile) (SyncProfile, error) {
	if p.Kind != SyncKindCalendar && p.Kind != SyncKindReminder {
		return SyncProfile{}, fmt.Errorf("%w: invalid sync profile kind %q", ErrInvalid, p.Kind)
	}
	if strings.TrimSpace(p.TargetID) == "" {
		return SyncProfile{}, fmt.Errorf("%w: targetId is required", ErrInvalid)
	}
	if p.Direction == "" {
		if p.Kind == SyncKindReminder {
			p.Direction = SyncDirectionPushOnly
		} else {
			p.Direction = SyncDirectionBidirectional
		}
	}
	now := c.svc.NowMS()
	if p.ID == "" {
		p.ID = newID("prof")
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	_, err := c.svc.store.db.ExecContext(ctx, `INSERT INTO planning_sync_profiles
		(id, kind, enabled, target_id, target_name, direction, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled=excluded.enabled, target_id=excluded.target_id,
			target_name=excluded.target_name, direction=excluded.direction, updated_at=excluded.updated_at`,
		p.ID, p.Kind, boolToInt(p.Enabled), p.TargetID, p.TargetName, p.Direction, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return SyncProfile{}, err
	}
	c.svc.Events().Emit(Event{Kind: EventSyncUpdated, Entity: "sync", Action: "profile_updated", ID: p.ID, TimestampMS: now})
	return p, nil
}

func (c *SyncCoordinator) DeleteSyncProfile(ctx context.Context, id string, cleanupRemote bool) error {
	tx, err := c.svc.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var kind string
	if err := tx.QueryRowContext(ctx, "SELECT kind FROM planning_sync_profiles WHERE id=?", id).Scan(&kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if cleanupRemote {
		now := c.svc.NowMS()
		rows, err := tx.QueryContext(ctx, "SELECT external_id FROM planning_sync_bindings WHERE profile_id=?", id)
		if err != nil {
			return err
		}
		var extIDs []string
		for rows.Next() {
			var eid string
			if err := rows.Scan(&eid); err != nil {
				rows.Close()
				return err
			}
			extIDs = append(extIDs, eid)
		}
		rows.Close()
		for _, eid := range extIDs {
			_, _ = tx.ExecContext(ctx, `INSERT INTO planning_sync_cleanup (profile_id, kind, external_id, attempts, next_retry_at, last_error, created_at)
				VALUES (?, ?, ?, 0, 0, '', ?)`, id, kind, eid, now)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE planning_sync_profiles SET enabled=0, updated_at=? WHERE id=?", now, id); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "DELETE FROM planning_sync_profiles WHERE id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *SyncCoordinator) ListNativeConnections(ctx context.Context) ([]NativeConnection, error) {
	rows, err := c.svc.store.reader.QueryContext(ctx,
		`SELECT id, kind, target_id, target_name, color, writable, enabled, last_synced_at, created_at, updated_at
		 FROM planning_native_connections ORDER BY kind ASC, target_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NativeConnection
	for rows.Next() {
		var conn NativeConnection
		var w, en int
		if err := rows.Scan(&conn.ID, &conn.Kind, &conn.TargetID, &conn.TargetName, &conn.Color, &w, &en, &conn.LastSyncedAt, &conn.CreatedAt, &conn.UpdatedAt); err != nil {
			return nil, err
		}
		conn.Writable = w != 0
		conn.Enabled = en != 0
		out = append(out, conn)
	}
	return out, rows.Err()
}

func (c *SyncCoordinator) UpsertNativeConnection(ctx context.Context, conn NativeConnection) (NativeConnection, error) {
	if conn.Kind != SyncKindCalendar && conn.Kind != SyncKindReminder {
		return NativeConnection{}, fmt.Errorf("%w: invalid connection kind %q", ErrInvalid, conn.Kind)
	}
	if strings.TrimSpace(conn.TargetID) == "" {
		return NativeConnection{}, fmt.Errorf("%w: targetId is required", ErrInvalid)
	}
	now := c.svc.NowMS()
	if conn.ID == "" {
		conn.ID = newID("nconn")
		conn.CreatedAt = now
	}
	conn.UpdatedAt = now
	_, err := c.svc.store.db.ExecContext(ctx, `INSERT INTO planning_native_connections
		(id, kind, target_id, target_name, color, writable, enabled, last_synced_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(target_id) DO UPDATE SET
			target_name=excluded.target_name, color=excluded.color,
			writable=excluded.writable, enabled=excluded.enabled, updated_at=excluded.updated_at`,
		conn.ID, conn.Kind, conn.TargetID, conn.TargetName, conn.Color, boolToInt(conn.Writable), boolToInt(conn.Enabled), conn.LastSyncedAt, conn.CreatedAt, conn.UpdatedAt)
	if err != nil {
		return NativeConnection{}, err
	}
	// Reload actual ID in case ON CONFLICT(target_id) updated an existing row
	_ = c.svc.store.reader.QueryRowContext(ctx, "SELECT id, created_at FROM planning_native_connections WHERE target_id=?", conn.TargetID).
		Scan(&conn.ID, &conn.CreatedAt)
	c.svc.Events().Emit(Event{Kind: EventSyncUpdated, Entity: "sync", Action: "connection_updated", ID: conn.ID, TimestampMS: now})
	return conn, nil
}

func (c *SyncCoordinator) ListConflicts(ctx context.Context) ([]SyncConflict, error) {
	var out []SyncConflict
	rows, err := c.svc.store.reader.QueryContext(ctx, `SELECT id, profile_id, local_type, local_id, external_id,
		local_snapshot, remote_snapshot, detected_at, resolved_at, resolution
		FROM planning_sync_profile_conflicts WHERE resolved_at IS NULL ORDER BY detected_at DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var cf SyncConflict
		var resAt sql.NullInt64
		cf.SourceKind = "profile"
		if err := rows.Scan(&cf.ID, &cf.SourceID, &cf.LocalType, &cf.LocalID, &cf.ExternalID, &cf.LocalSnapshot, &cf.RemoteSnapshot, &cf.DetectedAt, &resAt, &cf.Resolution); err != nil {
			rows.Close()
			return nil, err
		}
		if resAt.Valid {
			v := resAt.Int64
			cf.ResolvedAt = &v
		}
		out = append(out, cf)
	}
	rows.Close()

	rows2, err := c.svc.store.reader.QueryContext(ctx, `SELECT id, connection_id, local_type, local_id, external_id,
		local_snapshot, remote_snapshot, detected_at, resolved_at, resolution
		FROM planning_native_sync_conflicts WHERE resolved_at IS NULL ORDER BY detected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var cf SyncConflict
		var resAt sql.NullInt64
		cf.SourceKind = "connection"
		if err := rows2.Scan(&cf.ID, &cf.SourceID, &cf.LocalType, &cf.LocalID, &cf.ExternalID, &cf.LocalSnapshot, &cf.RemoteSnapshot, &cf.DetectedAt, &resAt, &cf.Resolution); err != nil {
			return nil, err
		}
		if resAt.Valid {
			v := resAt.Int64
			cf.ResolvedAt = &v
		}
		out = append(out, cf)
	}
	return out, rows2.Err()
}

// ResolveConflict resolves a conflict by choosing ConflictKeepSable or ConflictKeepSystem.
func (c *SyncCoordinator) ResolveConflict(ctx context.Context, sourceKind, conflictID, resolution string) error {
	if resolution != ConflictKeepSable && resolution != ConflictKeepSystem {
		return fmt.Errorf("%w: invalid resolution %q", ErrInvalid, resolution)
	}
	tbl := "planning_sync_profile_conflicts"
	srcCol := "profile_id"
	if sourceKind == "connection" {
		tbl = "planning_native_sync_conflicts"
		srcCol = "connection_id"
	}

	tx, err := c.svc.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var sourceID, localType, localID, externalID, remoteSnap string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		"SELECT %s, local_type, local_id, external_id, remote_snapshot FROM %s WHERE id=? AND resolved_at IS NULL",
		srcCol, tbl), conflictID).Scan(&sourceID, &localType, &localID, &externalID, &remoteSnap)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	now := c.svc.NowMS()
	if resolution == ConflictKeepSystem {
		var remote EventKitItem
		if err := json.Unmarshal([]byte(remoteSnap), &remote); err != nil {
			return err
		}
		if err := c.applyRemoteToLocalTx(ctx, tx, localType, localID, remote, now); err != nil {
			return err
		}
		bindTbl := "planning_sync_bindings"
		if sourceKind == "connection" {
			bindTbl = "planning_native_bindings"
		}
		_, _ = tx.ExecContext(ctx, fmt.Sprintf(
			"UPDATE %s SET external_etag=?, local_revision=?, last_synced_at=? WHERE %s=? AND local_type=? AND local_id=?",
			bindTbl, srcCol), remote.ETag, now, now, sourceID, localType, localID)
	} else {
		// keep_sable: enqueue an outbox upsert to overwrite EventKit with Sable's current state
		outboxTbl := "planning_sync_outbox"
		if sourceKind == "connection" {
			outboxTbl = "planning_native_outbox"
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s
			(%s, local_type, local_id, op, revision, attempts, next_retry_at, last_error, created_at, updated_at)
			VALUES (?, ?, ?, 'upsert', ?, 0, 0, '', ?, ?)`, outboxTbl, srcCol),
			sourceID, localType, localID, now, now, now)
		if err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		"UPDATE %s SET resolved_at=?, resolution=? WHERE id=?", tbl), now, resolution, conflictID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.svc.Events().Emit(Event{Kind: EventSyncUpdated, Entity: "sync", Action: "conflict_resolved", ID: conflictID, TimestampMS: now})
	return nil
}

// ---------------------------------------------------------------------------
// Single-Flight 5-Stage Reconciliation
// ---------------------------------------------------------------------------

// SyncNow executes the fixed 5-stage reconciliation order serialized via runMu:
//  1. reconcileExternalConnections
//  2. reconcileManagedCalendarProfiles
//  3. processCleanupQueue
//  4. processExternalOutbox
//  5. processManagedOutbox
func (c *SyncCoordinator) SyncNow(ctx context.Context) error {
	if c == nil || c.svc == nil || c.client == nil || !c.client.Supported() {
		return nil
	}
	c.runMu.Lock()
	defer c.runMu.Unlock()

	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	record(c.reconcileExternalConnections(ctx))
	record(c.reconcileManagedCalendarProfiles(ctx))
	record(c.processCleanupQueue(ctx))
	record(c.processExternalOutbox(ctx))
	record(c.processManagedOutbox(ctx))
	return firstErr
}

func (c *SyncCoordinator) reconcileExternalConnections(ctx context.Context) error {
	conns, err := c.ListNativeConnections(ctx)
	if err != nil {
		return err
	}
	now := c.svc.NowMS()
	fromMS := now - int64(30*24*time.Hour/time.Millisecond)
	toMS := now + int64(365*24*time.Hour/time.Millisecond)

	for _, conn := range conns {
		if !conn.Enabled {
			continue
		}
		items, err := c.client.ListItems(ctx, conn.Kind, conn.TargetID, fromMS, toMS)
		if err != nil {
			continue
		}
		localType := TargetCalendarEvent
		if conn.Kind == SyncKindReminder {
			localType = TargetTodo
		}
		for _, item := range items {
			if err := c.reconcileOneExternalItem(ctx, conn, localType, item, now); err != nil {
				return err
			}
		}
		_, _ = c.svc.store.db.ExecContext(ctx, "UPDATE planning_native_connections SET last_synced_at=? WHERE id=?", now, conn.ID)
	}
	return nil
}

func (c *SyncCoordinator) reconcileOneExternalItem(ctx context.Context, conn NativeConnection, localType string, item EventKitItem, now int64) error {
	tx, err := c.svc.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var localID, prevETag string
	var prevRev int64
	err = tx.QueryRowContext(ctx, `SELECT local_id, external_etag, local_revision
		FROM planning_native_bindings WHERE connection_id=? AND local_type=? AND external_id=?`,
		conn.ID, localType, item.ExternalID).Scan(&localID, &prevETag, &prevRev)

	if errors.Is(err, sql.ErrNoRows) {
		// New remote item -> materialize locally
		connID := conn.ID
		if localType == TargetTodo {
			localID = newID("todo")
			status := TodoStatusOpen
			var completedAt *int64
			if item.Completed {
				status = TodoStatusCompleted
				t := now
				completedAt = &t
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO todos
				(id, title, notes, status, priority, due_at, workspace_id, native_connection_id, created_at, updated_at, completed_at)
				VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
				localID, item.Title, item.Notes, status, normalizePriority(item.Priority), item.DueAt, connID, now, now, completedAt)
		} else {
			localID = newID("evt")
			_, err = tx.ExecContext(ctx, `INSERT INTO calendar_events
				(id, title, notes, start_at, end_at, all_day, workspace_id, native_connection_id, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?)`,
				localID, item.Title, item.Notes, item.StartAt, item.EndAt, boolToInt(item.AllDay), connID, now, now)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO planning_native_bindings
			(connection_id, local_type, local_id, external_id, external_etag, local_revision, last_synced_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			conn.ID, localType, localID, item.ExternalID, item.ETag, now, now); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if item.ETag == prevETag {
		return nil // remote unchanged
	}

	curLocalRev, localSnap, err := c.readLocalRevAndSnapshotTx(ctx, tx, localType, localID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if curLocalRev > prevRev && conn.Writable {
		// Both sides modified since last sync -> record conflict
		remoteSnap, _ := json.Marshal(item)
		_, err = tx.ExecContext(ctx, `INSERT INTO planning_native_sync_conflicts
			(id, connection_id, local_type, local_id, external_id, local_snapshot, remote_snapshot, detected_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("conf"), conn.ID, localType, localID, item.ExternalID, localSnap, string(remoteSnap), now)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	// Remote changed, local unchanged (or read-only connection) -> pull remote
	if err := c.applyRemoteToLocalTx(ctx, tx, localType, localID, item, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE planning_native_bindings
		SET external_etag=?, local_revision=?, last_synced_at=?
		WHERE connection_id=? AND local_type=? AND local_id=?`,
		item.ETag, now, now, conn.ID, localType, localID); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *SyncCoordinator) reconcileManagedCalendarProfiles(ctx context.Context) error {
	profiles, err := c.ListSyncProfiles(ctx)
	if err != nil {
		return err
	}
	now := c.svc.NowMS()
	fromMS := now - int64(30*24*time.Hour/time.Millisecond)
	toMS := now + int64(365*24*time.Hour/time.Millisecond)

	for _, p := range profiles {
		if !p.Enabled || p.Kind != SyncKindCalendar || p.Direction != SyncDirectionBidirectional {
			continue
		}
		items, err := c.client.ListItems(ctx, SyncKindCalendar, p.TargetID, fromMS, toMS)
		if err != nil {
			continue
		}
		for _, item := range items {
			tx, err := c.svc.store.db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			var localID, prevETag string
			var prevRev int64
			err = tx.QueryRowContext(ctx, `SELECT local_id, external_etag, local_revision
				FROM planning_sync_bindings WHERE profile_id=? AND local_type='calendar_event' AND external_id=?`,
				p.ID, item.ExternalID).Scan(&localID, &prevETag, &prevRev)
			if errors.Is(err, sql.ErrNoRows) {
				_ = tx.Rollback()
				continue
			}
			if err != nil {
				_ = tx.Rollback()
				return err
			}
			if item.ETag == prevETag {
				_ = tx.Rollback()
				continue
			}
			curRev, localSnap, err := c.readLocalRevAndSnapshotTx(ctx, tx, TargetCalendarEvent, localID)
			if err != nil {
				_ = tx.Rollback()
				continue
			}
			if curRev > prevRev {
				remoteSnap, _ := json.Marshal(item)
				_, err = tx.ExecContext(ctx, `INSERT INTO planning_sync_profile_conflicts
					(id, profile_id, local_type, local_id, external_id, local_snapshot, remote_snapshot, detected_at)
					VALUES (?, ?, 'calendar_event', ?, ?, ?, ?, ?)`,
					newID("conf"), p.ID, localID, item.ExternalID, localSnap, string(remoteSnap), now)
				if err != nil {
					_ = tx.Rollback()
					return err
				}
				if err := tx.Commit(); err != nil {
					return err
				}
				continue
			}
			if err := c.applyRemoteToLocalTx(ctx, tx, TargetCalendarEvent, localID, item, now); err != nil {
				_ = tx.Rollback()
				return err
			}
			_, _ = tx.ExecContext(ctx, `UPDATE planning_sync_bindings
				SET external_etag=?, local_revision=?, last_synced_at=?
				WHERE profile_id=? AND local_type='calendar_event' AND local_id=?`,
				item.ETag, now, now, p.ID, localID)
			if err := tx.Commit(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *SyncCoordinator) processCleanupQueue(ctx context.Context) error {
	now := c.svc.NowMS()
	rows, err := c.svc.store.reader.QueryContext(ctx,
		`SELECT id, profile_id, kind, external_id, attempts FROM planning_sync_cleanup WHERE next_retry_at <= ? ORDER BY id ASC`, now)
	if err != nil {
		return err
	}
	type item struct {
		id         int64
		profileID  string
		kind       string
		externalID string
		attempts   int
	}
	var batch []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.profileID, &it.kind, &it.externalID, &it.attempts); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, it)
	}
	rows.Close()

	for _, it := range batch {
		if err := c.client.RemoveItem(ctx, it.kind, "", it.externalID); err != nil {
			attempts := it.attempts + 1
			nextRetry := now + syncBackoffDuration(attempts).Milliseconds()
			_, _ = c.svc.store.db.ExecContext(ctx,
				"UPDATE planning_sync_cleanup SET attempts=?, next_retry_at=?, last_error=? WHERE id=?",
				attempts, nextRetry, err.Error(), it.id)
			continue
		}
		_, _ = c.svc.store.db.ExecContext(ctx, "DELETE FROM planning_sync_cleanup WHERE id=?", it.id)
	}
	return nil
}

func (c *SyncCoordinator) processExternalOutbox(ctx context.Context) error {
	return c.processOutboxTable(ctx, "connection")
}

func (c *SyncCoordinator) processManagedOutbox(ctx context.Context) error {
	return c.processOutboxTable(ctx, "profile")
}

func (c *SyncCoordinator) processOutboxTable(ctx context.Context, mode string) error {
	now := c.svc.NowMS()
	outboxTbl, bindTbl, srcTbl, srcCol := "planning_sync_outbox", "planning_sync_bindings", "planning_sync_profiles", "profile_id"
	if mode == "connection" {
		outboxTbl, bindTbl, srcTbl, srcCol = "planning_native_outbox", "planning_native_bindings", "planning_native_connections", "connection_id"
	}

	rows, err := c.svc.store.reader.QueryContext(ctx, fmt.Sprintf(
		`SELECT o.id, o.%s, o.local_type, o.local_id, o.op, o.revision, o.attempts, s.kind, s.target_id
		 FROM %s o JOIN %s s ON s.id = o.%s
		 WHERE s.enabled = 1 AND o.next_retry_at <= ?
		 ORDER BY o.id ASC`, srcCol, outboxTbl, srcTbl, srcCol), now)
	if err != nil {
		return err
	}
	type entry struct {
		id        int64
		sourceID  string
		localType string
		localID   string
		op        string
		revision  int64
		attempts  int
		kind      string
		targetID  string
	}
	var batch []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.id, &e.sourceID, &e.localType, &e.localID, &e.op, &e.revision, &e.attempts, &e.kind, &e.targetID); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, e)
	}
	rows.Close()

	for _, e := range batch {
		var externalID string
		_ = c.svc.store.reader.QueryRowContext(ctx, fmt.Sprintf(
			"SELECT external_id FROM %s WHERE %s=? AND local_type=? AND local_id=?", bindTbl, srcCol),
			e.sourceID, e.localType, e.localID).Scan(&externalID)

		var opErr error
		if e.op == "delete" {
			if externalID != "" {
				opErr = c.client.RemoveItem(ctx, e.kind, e.targetID, externalID)
			}
			if opErr == nil {
				_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf(
					"DELETE FROM %s WHERE %s=? AND local_type=? AND local_id=?", bindTbl, srcCol),
					e.sourceID, e.localType, e.localID)
				_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE id=?", outboxTbl), e.id)
			}
		} else {
			ekItem, curRev, buildErr := c.buildEventKitItem(ctx, e.localType, e.localID, e.kind, e.targetID, externalID)
			if errors.Is(buildErr, ErrNotFound) {
				_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE id=?", outboxTbl), e.id)
				continue
			}
			if buildErr != nil {
				opErr = buildErr
			} else {
				saved, err := c.client.UpsertItem(ctx, ekItem)
				if err != nil {
					opErr = err
				} else {
					// Revision CAS: delete outbox entry only if revision matches or update binding
					_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s
						(%s, local_type, local_id, external_id, external_etag, local_revision, last_synced_at)
						VALUES (?, ?, ?, ?, ?, ?, ?)
						ON CONFLICT(%s, local_type, local_id) DO UPDATE SET
							external_id=excluded.external_id, external_etag=excluded.external_etag,
							local_revision=excluded.local_revision, last_synced_at=excluded.last_synced_at`,
						bindTbl, srcCol, srcCol),
						e.sourceID, e.localType, e.localID, saved.ExternalID, saved.ETag, curRev, now)
					_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf(
						"DELETE FROM %s WHERE id=? AND revision=?", outboxTbl), e.id, e.revision)
				}
			}
		}

		if opErr != nil {
			attempts := e.attempts + 1
			nextRetry := now + syncBackoffDuration(attempts).Milliseconds()
			_, _ = c.svc.store.db.ExecContext(ctx, fmt.Sprintf(
				"UPDATE %s SET attempts=?, next_retry_at=?, last_error=?, updated_at=? WHERE id=?", outboxTbl),
				attempts, nextRetry, opErr.Error(), now, e.id)
		}
	}
	return nil
}

func (c *SyncCoordinator) buildEventKitItem(ctx context.Context, localType, localID, kind, targetID, externalID string) (EventKitItem, int64, error) {
	if localType == TargetTodo {
		td, err := c.svc.GetTodo(ctx, localID)
		if err != nil {
			return EventKitItem{}, 0, err
		}
		return EventKitItem{
			ExternalID:  externalID,
			TargetID:    targetID,
			Kind:        kind,
			Title:       td.Title,
			Notes:       td.Notes,
			DueAt:       td.DueAt,
			Completed:   td.Status == TodoStatusCompleted,
			Priority:    td.Priority,
			UpdatedAtMS: td.UpdatedAt,
		}, td.UpdatedAt, nil
	}
	ev, err := c.svc.GetCalendarEvent(ctx, localID)
	if err != nil {
		return EventKitItem{}, 0, err
	}
	return EventKitItem{
		ExternalID:  externalID,
		TargetID:    targetID,
		Kind:        kind,
		Title:       ev.Title,
		Notes:       ev.Notes,
		StartAt:     ev.StartAt,
		EndAt:       ev.EndAt,
		AllDay:      ev.AllDay,
		UpdatedAtMS: ev.UpdatedAt,
	}, ev.UpdatedAt, nil
}

func (c *SyncCoordinator) readLocalRevAndSnapshotTx(ctx context.Context, tx *sql.Tx, localType, localID string) (int64, string, error) {
	if localType == TargetTodo {
		td, err := scanTodoRow(tx.QueryRowContext(ctx, `SELECT id, title, notes, status, priority, due_at, group_id,
			workspace_id, native_connection_id, created_at, updated_at, completed_at FROM todos WHERE id=?`, localID))
		if err != nil {
			return 0, "", err
		}
		b, _ := json.Marshal(td)
		return td.UpdatedAt, string(b), nil
	}
	ev, err := scanEventRow(tx.QueryRowContext(ctx, `SELECT id, title, notes, start_at, end_at, all_day, calendar_group_id,
		workspace_id, todo_id, native_connection_id, created_at, updated_at FROM calendar_events WHERE id=?`, localID))
	if err != nil {
		return 0, "", err
	}
	b, _ := json.Marshal(ev)
	return ev.UpdatedAt, string(b), nil
}

func (c *SyncCoordinator) applyRemoteToLocalTx(ctx context.Context, tx *sql.Tx, localType, localID string, remote EventKitItem, now int64) error {
	if localType == TargetTodo {
		status := TodoStatusOpen
		var completedAt *int64
		if remote.Completed {
			status = TodoStatusCompleted
			t := now
			completedAt = &t
		}
		_, err := tx.ExecContext(ctx, `UPDATE todos SET title=?, notes=?, status=?, priority=?, due_at=?, updated_at=?, completed_at=? WHERE id=?`,
			remote.Title, remote.Notes, status, normalizePriority(remote.Priority), remote.DueAt, now, completedAt, localID)
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE calendar_events SET title=?, notes=?, start_at=?, end_at=?, all_day=?, updated_at=? WHERE id=?`,
		remote.Title, remote.Notes, remote.StartAt, remote.EndAt, boolToInt(remote.AllDay), now, localID)
	return err
}

// syncBackoffDuration implements min(1h, 5s * 2^(attempts-1)).
func syncBackoffDuration(attempts int) time.Duration {
	if attempts <= 1 {
		return syncBaseBackoff
	}
	d := syncBaseBackoff
	for i := 1; i < attempts; i++ {
		d *= 2
		if d >= syncMaxBackoff {
			return syncMaxBackoff
		}
	}
	return d
}
