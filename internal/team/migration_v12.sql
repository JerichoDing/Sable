-- Migration v12: DS-Bot parity fields (private bots, pinned/hidden/sections,
-- group reply modes & notices, bot-to-bot messages, team secret metadata &
-- requests, and automatic Run millisecond timestamps).

ALTER TABLE bots ADD COLUMN role_title TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN is_private INTEGER NOT NULL DEFAULT 0 CHECK(is_private IN (0,1));
ALTER TABLE bots ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1));
ALTER TABLE bots ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0 CHECK(hidden IN (0,1));
ALTER TABLE bots ADD COLUMN section_id TEXT NOT NULL DEFAULT '';

ALTER TABLE groups ADD COLUMN mode TEXT NOT NULL DEFAULT 'admin' CHECK(mode IN ('admin','everyone'));
ALTER TABLE groups ADD COLUMN notice TEXT NOT NULL DEFAULT '';
ALTER TABLE groups ADD COLUMN work_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE groups ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1));
ALTER TABLE groups ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0 CHECK(hidden IN (0,1));
ALTER TABLE groups ADD COLUMN section_id TEXT NOT NULL DEFAULT '';

CREATE TABLE sections (
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 60),
  collapsed INTEGER NOT NULL DEFAULT 0 CHECK(collapsed IN (0,1)),
  sort_order INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(team_id, id)
) STRICT;

CREATE TABLE private_archives (
  team_id TEXT NOT NULL REFERENCES teams(id),
  bot_id TEXT NOT NULL,
  name TEXT NOT NULL,
  root TEXT NOT NULL CHECK(length(root) > 0),
  created_at INTEGER NOT NULL,
  PRIMARY KEY(team_id, bot_id)
) STRICT;

CREATE TABLE bot_messages (
  sequence INTEGER PRIMARY KEY,
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  request_key TEXT NOT NULL,
  from_bot TEXT NOT NULL,
  to_bot TEXT NOT NULL,
  reply_to TEXT NOT NULL CHECK(reply_to IN ('me','user')),
  body TEXT NOT NULL CHECK(length(trim(body)) > 0),
  state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','accepted','replied','cancelled')),
  run_id TEXT,
  reply_run_id TEXT,
  reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE(team_id, id),
  UNIQUE(team_id, from_bot, request_key),
  FOREIGN KEY(team_id, from_bot) REFERENCES bots(team_id, id),
  FOREIGN KEY(team_id, to_bot) REFERENCES bots(team_id, id)
) STRICT;

CREATE TABLE secret_metadata (
  team_id TEXT NOT NULL REFERENCES teams(id),
  name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 64),
  purpose TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT 'all',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(team_id, name)
) STRICT;

CREATE TABLE secret_requests (
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  bot_id TEXT NOT NULL,
  context_id TEXT NOT NULL,
  name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 64),
  purpose TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','resolved','cancelled')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY(team_id, id),
  FOREIGN KEY(team_id, bot_id) REFERENCES bots(team_id, id),
  FOREIGN KEY(team_id, context_id) REFERENCES contexts(team_id, id)
) STRICT;

CREATE TABLE run_timestamps (
  team_id TEXT NOT NULL,
  run_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(team_id, run_id),
  FOREIGN KEY(team_id, run_id) REFERENCES runs(team_id, id)
) STRICT;

CREATE TRIGGER track_run_created AFTER INSERT ON runs
BEGIN
  INSERT INTO run_timestamps(team_id, run_id, created_at, finished_at)
  VALUES (NEW.team_id, NEW.id, CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), 0);
END;

CREATE TRIGGER track_run_finished AFTER UPDATE OF state ON runs
WHEN NEW.state IN ('succeeded','failed','cancelled','abandoned')
BEGIN
  UPDATE run_timestamps
  SET finished_at = CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
  WHERE team_id = NEW.team_id AND run_id = NEW.id;
END;
