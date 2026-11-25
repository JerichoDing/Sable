-- Sable Unified Automation SQLite store v1.
-- Unifies workspace automations and team bot automations via owner_kind ('workspace' | 'bot').

CREATE TABLE automations (
  id TEXT PRIMARY KEY NOT NULL,
  owner_kind TEXT NOT NULL CHECK(owner_kind IN ('workspace', 'bot')),
  owner_id TEXT NOT NULL DEFAULT '',
  team_id TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL CHECK(length(trim(name)) > 0),
  prompt TEXT NOT NULL CHECK(length(trim(prompt)) > 0),
  project_root TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  sched TEXT NOT NULL CHECK(sched IN ('interval','daily','weekly','monthly','once')),
  minutes INTEGER NOT NULL DEFAULT 0 CHECK(minutes >= 0),
  at_spec TEXT NOT NULL DEFAULT '',
  day_of_week INTEGER NOT NULL DEFAULT 0 CHECK(day_of_week BETWEEN 0 AND 6),
  day_of_month INTEGER NOT NULL DEFAULT 0 CHECK(day_of_month BETWEEN 0 AND 31),
  active_start TEXT NOT NULL DEFAULT '',
  active_end TEXT NOT NULL DEFAULT '',
  weekdays_json TEXT NOT NULL DEFAULT '[]',
  time_zone TEXT NOT NULL DEFAULT '',
  session_mode TEXT NOT NULL DEFAULT 'daily' CHECK(session_mode IN ('new','daily','reuse')),
  source_session_id TEXT NOT NULL DEFAULT '',
  last_session_id TEXT NOT NULL DEFAULT '',
  last_session_config TEXT NOT NULL DEFAULT '',
  last_context_usage_ratio REAL NOT NULL DEFAULT 0,
  grant_json TEXT NOT NULL DEFAULT '',
  grant_status TEXT NOT NULL DEFAULT 'approved' CHECK(grant_status IN ('approved','pending_grant')),
  pending_grant_json TEXT NOT NULL DEFAULT '',
  result_attention_mode TEXT NOT NULL DEFAULT 'inbox' CHECK(result_attention_mode IN ('inbox','errorsOnly','quiet')),
  max_runs INTEGER NOT NULL DEFAULT 0 CHECK(max_runs >= 0),
  run_count INTEGER NOT NULL DEFAULT 0 CHECK(run_count >= 0),
  run_once INTEGER NOT NULL DEFAULT 0 CHECK(run_once IN (0, 1)),
  enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0, 1)),
  archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0, 1)),
  consecutive_failures INTEGER NOT NULL DEFAULT 0 CHECK(consecutive_failures >= 0),
  needs_attention INTEGER NOT NULL DEFAULT 0 CHECK(needs_attention IN (0, 1)),
  attention_reason TEXT NOT NULL DEFAULT '',
  missed_since INTEGER NOT NULL DEFAULT 0,
  last_run_at INTEGER NOT NULL DEFAULT 0,
  next_due_at INTEGER NOT NULL DEFAULT 0,
  last_err TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
  config_revision INTEGER NOT NULL DEFAULT 1 CHECK(config_revision > 0),
  bot_revision INTEGER NOT NULL DEFAULT 0 CHECK(bot_revision >= 0),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_automations_owner ON automations(owner_kind, owner_id, archived, id);
CREATE INDEX idx_automations_due ON automations(enabled, archived, next_due_at);

CREATE TABLE automation_runs (
  id TEXT PRIMARY KEY NOT NULL,
  task_id TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
  owner_kind TEXT NOT NULL CHECK(owner_kind IN ('workspace', 'bot')),
  session_id TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  project_root TEXT NOT NULL DEFAULT '',
  manual INTEGER NOT NULL DEFAULT 0 CHECK(manual IN (0, 1)),
  session_config TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK(status IN ('running','done','error','cancelled','interrupted','needs_attention','skipped')),
  error TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  context_usage_ratio REAL NOT NULL DEFAULT 0,
  attention_notified INTEGER NOT NULL DEFAULT 0 CHECK(attention_notified IN (0, 1)),
  start_at INTEGER NOT NULL,
  end_at INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX idx_automation_runs_task_start ON automation_runs(task_id, start_at DESC, id);
CREATE INDEX idx_automation_runs_session ON automation_runs(session_id) WHERE session_id <> '';
CREATE INDEX idx_automation_runs_run_id ON automation_runs(run_id) WHERE run_id <> '';

CREATE TABLE automation_deliveries (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  task_id TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
  owner_kind TEXT NOT NULL CHECK(owner_kind IN ('workspace', 'bot')),
  team_id TEXT NOT NULL DEFAULT '',
  bot_id TEXT NOT NULL DEFAULT '',
  context_id TEXT NOT NULL DEFAULT '',
  task_revision INTEGER NOT NULL DEFAULT 1,
  bot_revision INTEGER NOT NULL DEFAULT 0,
  manual INTEGER NOT NULL DEFAULT 0 CHECK(manual IN (0, 1)),
  state TEXT NOT NULL CHECK(state IN ('pending','accepted','completed','failed','cancelled')),
  run_id TEXT NOT NULL DEFAULT '',
  payload TEXT NOT NULL DEFAULT '',
  cancel_requested INTEGER NOT NULL DEFAULT 0 CHECK(cancel_requested IN (0, 1)),
  reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  accepted_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_automation_deliveries_state ON automation_deliveries(state, sequence);
CREATE INDEX idx_automation_deliveries_task ON automation_deliveries(task_id, sequence DESC);
