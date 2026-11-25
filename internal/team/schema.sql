-- Production team store v1. Pi transcripts remain owned by the sidecar.
-- Apply with user_version in the same transaction; never execute on SDK JSONL.
CREATE TABLE teams (
  id TEXT PRIMARY KEY NOT NULL,
  name TEXT NOT NULL CHECK(length(trim(name)) > 0)
) STRICT;
CREATE TABLE workspaces (
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  root TEXT NOT NULL CHECK(length(root) > 0),
  PRIMARY KEY(team_id, id)
) STRICT;
CREATE TABLE bots (
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('main', 'member')),
  name TEXT NOT NULL CHECK(length(trim(name)) > 0),
  instructions TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
  PRIMARY KEY(team_id, id),
  FOREIGN KEY(team_id, workspace_id) REFERENCES workspaces(team_id, id)
) STRICT;
-- Authorization still belongs in repository commands; these constraints only
-- protect the last Main after bootstrap, including direct SQL mutations.
CREATE TRIGGER keep_last_main_delete BEFORE DELETE ON bots
WHEN OLD.role = 'main' AND NOT EXISTS (
  SELECT 1 FROM bots WHERE team_id=OLD.team_id AND role='main' AND id<>OLD.id
) BEGIN SELECT RAISE(ABORT, 'last Main cannot be removed'); END;
CREATE TRIGGER keep_last_main_update BEFORE UPDATE OF role, team_id ON bots
WHEN OLD.role='main' AND (NEW.role<>'main' OR NEW.team_id<>OLD.team_id)
 AND NOT EXISTS (SELECT 1 FROM bots WHERE team_id=OLD.team_id AND role='main' AND id<>OLD.id)
BEGIN SELECT RAISE(ABORT, 'last Main cannot be demoted'); END;
CREATE TABLE conversations (
  team_id TEXT NOT NULL REFERENCES teams(id),
  id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('direct', 'group')),
  PRIMARY KEY(team_id, id)
) STRICT;
CREATE TABLE contexts (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  conversation_id TEXT NOT NULL,
  bot_id TEXT NOT NULL,
  -- Pi owns the transcript. Host reserves this binding before sidecar creation.
  pi_session_id TEXT UNIQUE,
  generation INTEGER NOT NULL DEFAULT 1 CHECK(generation > 0),
  PRIMARY KEY(team_id, id),
  UNIQUE(team_id, conversation_id, bot_id),
  FOREIGN KEY(team_id, bot_id) REFERENCES bots(team_id, id),
  FOREIGN KEY(team_id, conversation_id) REFERENCES conversations(team_id, id)
) STRICT;
CREATE TABLE runs (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  context_id TEXT NOT NULL,
  request_id TEXT NOT NULL CHECK(length(request_id) > 0),
  payload_hash TEXT NOT NULL CHECK(length(payload_hash) > 0),
  request_payload TEXT NOT NULL,
  generation INTEGER NOT NULL CHECK(generation > 0),
  state TEXT NOT NULL CHECK(state IN ('accepted','running','cancelling','interrupted','needs_attention','succeeded','failed','cancelled')),
  resume_of TEXT,
  PRIMARY KEY(team_id, id),
  UNIQUE(team_id, request_id),
  UNIQUE(team_id, context_id, id),
  UNIQUE(team_id, id, generation),
  FOREIGN KEY(team_id, context_id) REFERENCES contexts(team_id, id),
  FOREIGN KEY(team_id, context_id, resume_of) REFERENCES runs(team_id, context_id, id)
) STRICT;
CREATE UNIQUE INDEX one_consumer_per_context ON runs(team_id, context_id)
 WHERE state IN ('accepted','running','cancelling','interrupted','needs_attention');
CREATE TRIGGER immutable_run_identity BEFORE UPDATE OF team_id,id,context_id,request_id,payload_hash,request_payload,generation,resume_of ON runs
BEGIN SELECT RAISE(ABORT, 'run identity is immutable'); END;
CREATE TRIGGER valid_run_transition BEFORE UPDATE OF state ON runs
WHEN NEW.state<>OLD.state AND NOT (
 (OLD.state='accepted' AND NEW.state IN ('running','cancelling','interrupted','failed','cancelled')) OR
 (OLD.state='running' AND NEW.state IN ('cancelling','interrupted','needs_attention','succeeded','failed','cancelled')) OR
 (OLD.state='cancelling' AND NEW.state IN ('interrupted','needs_attention','succeeded','failed','cancelled')) OR
 (OLD.state IN ('interrupted','needs_attention') AND NEW.state IN ('needs_attention','succeeded','failed','cancelled'))
) BEGIN SELECT RAISE(ABORT, 'invalid run transition'); END;
CREATE TABLE run_events (
  team_id TEXT NOT NULL,
  run_id TEXT NOT NULL,
  sequence INTEGER NOT NULL CHECK(sequence > 0),
  generation INTEGER NOT NULL CHECK(generation > 0),
  kind TEXT NOT NULL,
  payload TEXT NOT NULL,
  PRIMARY KEY(team_id, run_id, sequence),
  FOREIGN KEY(team_id, run_id, generation) REFERENCES runs(team_id, id, generation)
) STRICT;
CREATE TABLE message_ledger (
  team_id TEXT NOT NULL,
  context_id TEXT NOT NULL,
  run_id TEXT NOT NULL,
  message_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('user','assistant','tool')),
  -- Reference SDK entries; avoid a second authority for mutable transcripts.
  sdk_entry_id TEXT NOT NULL,
  PRIMARY KEY(team_id, context_id, message_id),
  FOREIGN KEY(team_id, context_id, run_id) REFERENCES runs(team_id, context_id, id)
) STRICT;
CREATE TABLE audit (
  sequence INTEGER PRIMARY KEY,
  team_id TEXT NOT NULL REFERENCES teams(id),
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  subject TEXT NOT NULL,
  request_id TEXT NOT NULL,
  detail TEXT NOT NULL
) STRICT;
