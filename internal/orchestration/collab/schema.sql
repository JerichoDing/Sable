-- Sable Collaboration Coordinator SQLite store v1.
-- Applied inside a single transaction with PRAGMA user_version = 1.

CREATE TABLE delegation_scopes (
  scope_id TEXT PRIMARY KEY NOT NULL,
  parent_session_id TEXT NOT NULL,
  turns_used INTEGER NOT NULL DEFAULT 0 CHECK(turns_used >= 0),
  active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0, 1)),
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_delegation_scopes_parent ON delegation_scopes(parent_session_id, active, updated_at DESC);

CREATE TABLE delegations (
  id TEXT PRIMARY KEY NOT NULL,
  parent_session_id TEXT NOT NULL,
  child_session_id TEXT NOT NULL DEFAULT '',
  scope_id TEXT NOT NULL REFERENCES delegation_scopes(scope_id) ON DELETE CASCADE,
  title TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT 'custom' CHECK(role IN ('explore','research','implement','review','custom')),
  model_id TEXT NOT NULL DEFAULT '',
  thinking_level TEXT NOT NULL DEFAULT '',
  next_thinking_level TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK(status IN ('pending','running','blocked','completed','failed','stopped','interrupted')),
  task TEXT NOT NULL,
  expected_output TEXT NOT NULL DEFAULT '',
  project_root TEXT NOT NULL DEFAULT '',
  attached_dirs_json TEXT NOT NULL DEFAULT '[]',
  result_text TEXT NOT NULL DEFAULT '',
  result_preview TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  turn_count INTEGER NOT NULL DEFAULT 0 CHECK(turn_count >= 0),
  drained INTEGER NOT NULL DEFAULT 0 CHECK(drained IN (0, 1)),
  continuation_pending INTEGER NOT NULL DEFAULT 0 CHECK(continuation_pending IN (0, 1)),
  grant_read_only INTEGER NOT NULL DEFAULT 0 CHECK(grant_read_only IN (0, 1)),
  grant_allow_ask_user INTEGER NOT NULL DEFAULT 1 CHECK(grant_allow_ask_user IN (0, 1)),
  blocker_question_id TEXT NOT NULL DEFAULT '',
  blocker_questions_json TEXT NOT NULL DEFAULT '',
  blocker_created_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  ended_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_delegations_parent_created ON delegations(parent_session_id, created_at DESC, id);
CREATE INDEX idx_delegations_parent_scope ON delegations(parent_session_id, scope_id, created_at ASC);
CREATE INDEX idx_delegations_child_session ON delegations(child_session_id) WHERE child_session_id <> '';

CREATE TABLE delegation_idempotency (
  parent_session_id TEXT NOT NULL,
  tool_call_id TEXT NOT NULL,
  action TEXT NOT NULL,
  response_json TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (parent_session_id, tool_call_id)
) STRICT;

CREATE INDEX idx_delegation_idempotency_parent_time ON delegation_idempotency(parent_session_id, created_at ASC);
