-- Sable Planning SQLite Schema v1 (9 Core Tables + 9 EventKit Sync Tables)

CREATE TABLE IF NOT EXISTS planning_groups (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL COLLATE NOCASE UNIQUE,
    color       TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS calendar_groups (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL COLLATE NOCASE UNIQUE,
    color       TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS tags (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL COLLATE NOCASE UNIQUE,
    color       TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS todos (
    id                   TEXT PRIMARY KEY,
    title                TEXT NOT NULL,
    notes                TEXT NOT NULL DEFAULT '',
    status               TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open', 'completed')),
    priority             TEXT NOT NULL DEFAULT 'medium' CHECK(priority IN ('low', 'medium', 'high')),
    due_at               INTEGER,
    group_id             TEXT REFERENCES planning_groups(id) ON DELETE SET NULL,
    workspace_id         TEXT NOT NULL DEFAULT '',
    native_connection_id TEXT,
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL,
    completed_at         INTEGER
);

CREATE TABLE IF NOT EXISTS todo_tags (
    todo_id TEXT NOT NULL REFERENCES todos(id) ON DELETE CASCADE,
    tag_id  TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (todo_id, tag_id)
);

CREATE TABLE IF NOT EXISTS calendar_events (
    id                   TEXT PRIMARY KEY,
    title                TEXT NOT NULL,
    notes                TEXT NOT NULL DEFAULT '',
    start_at             INTEGER NOT NULL,
    end_at               INTEGER CHECK(end_at IS NULL OR end_at >= start_at),
    all_day              INTEGER NOT NULL DEFAULT 0,
    calendar_group_id    TEXT REFERENCES calendar_groups(id) ON DELETE SET NULL,
    workspace_id         TEXT NOT NULL DEFAULT '',
    todo_id              TEXT REFERENCES todos(id) ON DELETE SET NULL,
    native_connection_id TEXT,
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS calendar_event_tags (
    event_id TEXT NOT NULL REFERENCES calendar_events(id) ON DELETE CASCADE,
    tag_id   TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, tag_id)
);

CREATE TABLE IF NOT EXISTS planning_reminders (
    id               TEXT PRIMARY KEY,
    target_type      TEXT NOT NULL CHECK(target_type IN ('todo', 'calendar_event')),
    target_id        TEXT NOT NULL,
    trigger_at       INTEGER NOT NULL,
    snoozed_until    INTEGER,
    status           TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'delivered', 'acknowledged')),
    origin           TEXT NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual', 'todo_due_at')),
    acknowledged_at  INTEGER,
    last_notified_at INTEGER,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS todo_session_links (
    todo_id          TEXT NOT NULL REFERENCES todos(id) ON DELETE CASCADE,
    session_id       TEXT NOT NULL,
    first_touched_at INTEGER NOT NULL,
    last_touched_at  INTEGER NOT NULL,
    PRIMARY KEY (todo_id, session_id)
);

-- EventKit Managed Sync Profiles & External Native Connections (9 Tables)

CREATE TABLE IF NOT EXISTS planning_sync_profiles (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK(kind IN ('calendar', 'reminder')),
    enabled     INTEGER NOT NULL DEFAULT 1,
    target_id   TEXT NOT NULL,
    target_name TEXT NOT NULL DEFAULT '',
    direction   TEXT NOT NULL DEFAULT 'bidirectional' CHECK(direction IN ('bidirectional', 'push_only')),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS planning_sync_bindings (
    profile_id     TEXT NOT NULL REFERENCES planning_sync_profiles(id) ON DELETE CASCADE,
    local_type     TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id       TEXT NOT NULL,
    external_id    TEXT NOT NULL,
    external_etag  TEXT NOT NULL DEFAULT '',
    local_revision INTEGER NOT NULL DEFAULT 0,
    last_synced_at INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (profile_id, local_type, local_id)
);

CREATE TABLE IF NOT EXISTS planning_sync_outbox (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id    TEXT NOT NULL REFERENCES planning_sync_profiles(id) ON DELETE CASCADE,
    local_type    TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id      TEXT NOT NULL,
    op            TEXT NOT NULL CHECK(op IN ('upsert', 'delete')),
    revision      INTEGER NOT NULL DEFAULT 0,
    attempts      INTEGER NOT NULL DEFAULT 0,
    next_retry_at INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS planning_sync_cleanup (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id    TEXT NOT NULL REFERENCES planning_sync_profiles(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK(kind IN ('calendar', 'reminder')),
    external_id   TEXT NOT NULL,
    attempts      INTEGER NOT NULL DEFAULT 0,
    next_retry_at INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS planning_sync_profile_conflicts (
    id              TEXT PRIMARY KEY,
    profile_id      TEXT NOT NULL REFERENCES planning_sync_profiles(id) ON DELETE CASCADE,
    local_type      TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id        TEXT NOT NULL,
    external_id     TEXT NOT NULL,
    local_snapshot  TEXT NOT NULL,
    remote_snapshot TEXT NOT NULL,
    detected_at     INTEGER NOT NULL,
    resolved_at     INTEGER,
    resolution      TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS planning_native_connections (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL CHECK(kind IN ('calendar', 'reminder')),
    target_id      TEXT NOT NULL UNIQUE,
    target_name    TEXT NOT NULL DEFAULT '',
    color          TEXT NOT NULL DEFAULT '',
    writable       INTEGER NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 1,
    last_synced_at INTEGER NOT NULL DEFAULT 0,
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS planning_native_bindings (
    connection_id  TEXT NOT NULL REFERENCES planning_native_connections(id) ON DELETE CASCADE,
    local_type     TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id       TEXT NOT NULL,
    external_id    TEXT NOT NULL,
    external_etag  TEXT NOT NULL DEFAULT '',
    local_revision INTEGER NOT NULL DEFAULT 0,
    last_synced_at INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (connection_id, local_type, local_id)
);

CREATE TABLE IF NOT EXISTS planning_native_outbox (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    connection_id TEXT NOT NULL REFERENCES planning_native_connections(id) ON DELETE CASCADE,
    local_type    TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id      TEXT NOT NULL,
    op            TEXT NOT NULL CHECK(op IN ('upsert', 'delete')),
    revision      INTEGER NOT NULL DEFAULT 0,
    attempts      INTEGER NOT NULL DEFAULT 0,
    next_retry_at INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS planning_native_sync_conflicts (
    id              TEXT PRIMARY KEY,
    connection_id   TEXT NOT NULL REFERENCES planning_native_connections(id) ON DELETE CASCADE,
    local_type      TEXT NOT NULL CHECK(local_type IN ('todo', 'calendar_event')),
    local_id        TEXT NOT NULL,
    external_id     TEXT NOT NULL,
    local_snapshot  TEXT NOT NULL,
    remote_snapshot TEXT NOT NULL,
    detected_at     INTEGER NOT NULL,
    resolved_at     INTEGER,
    resolution      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_todos_status_due ON todos(status, due_at);
CREATE INDEX IF NOT EXISTS idx_todos_group ON todos(group_id);
CREATE INDEX IF NOT EXISTS idx_todos_native_conn ON todos(native_connection_id);
CREATE INDEX IF NOT EXISTS idx_events_range ON calendar_events(start_at, end_at);
CREATE INDEX IF NOT EXISTS idx_events_group ON calendar_events(calendar_group_id);
CREATE INDEX IF NOT EXISTS idx_events_native_conn ON calendar_events(native_connection_id);
CREATE INDEX IF NOT EXISTS idx_reminders_due ON planning_reminders(status, trigger_at);
CREATE INDEX IF NOT EXISTS idx_reminders_target ON planning_reminders(target_type, target_id);
CREATE INDEX IF NOT EXISTS idx_sync_outbox_retry ON planning_sync_outbox(next_retry_at);
CREATE INDEX IF NOT EXISTS idx_native_outbox_retry ON planning_native_outbox(next_retry_at);
