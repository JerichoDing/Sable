-- Keep v1 schema.sql immutable. Product-only abandoned means that a person
-- closed an uncertain run; it never claims that its external effects stopped.
CREATE TABLE runs_v2 (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  context_id TEXT NOT NULL,
  request_id TEXT NOT NULL CHECK(length(request_id) > 0),
  payload_hash TEXT NOT NULL CHECK(length(payload_hash) > 0),
  request_payload TEXT NOT NULL,
  generation INTEGER NOT NULL CHECK(generation > 0),
  state TEXT NOT NULL CHECK(state IN ('accepted','running','cancelling','interrupted','needs_attention','succeeded','failed','cancelled','abandoned')),
  resume_of TEXT,
  PRIMARY KEY(team_id, id),
  UNIQUE(team_id, request_id),
  UNIQUE(team_id, context_id, id),
  UNIQUE(team_id, id, generation),
  FOREIGN KEY(team_id, context_id) REFERENCES contexts(team_id, id),
  FOREIGN KEY(team_id, context_id, resume_of) REFERENCES runs(team_id, context_id, id)
) STRICT;
INSERT INTO runs_v2 SELECT * FROM runs;
DROP TABLE runs;
ALTER TABLE runs_v2 RENAME TO runs;
CREATE UNIQUE INDEX one_consumer_per_context ON runs(team_id, context_id)
 WHERE state IN ('accepted','running','cancelling','interrupted','needs_attention');
CREATE TRIGGER immutable_run_identity BEFORE UPDATE OF team_id,id,context_id,request_id,payload_hash,request_payload,generation,resume_of ON runs
BEGIN SELECT RAISE(ABORT, 'run identity is immutable'); END;
CREATE TRIGGER valid_run_transition BEFORE UPDATE OF state ON runs
WHEN NEW.state<>OLD.state AND NOT (
 (OLD.state='accepted' AND NEW.state IN ('running','cancelling','interrupted','failed','cancelled')) OR
 (OLD.state='running' AND NEW.state IN ('cancelling','interrupted','needs_attention','succeeded','failed','cancelled')) OR
 (OLD.state='cancelling' AND NEW.state IN ('interrupted','needs_attention','succeeded','failed','cancelled')) OR
 (OLD.state IN ('interrupted','needs_attention') AND NEW.state IN ('needs_attention','succeeded','failed','cancelled','abandoned'))
) BEGIN SELECT RAISE(ABORT, 'invalid run transition'); END;
CREATE TABLE run_resolutions (
  team_id TEXT NOT NULL,
  run_id TEXT NOT NULL,
  actor TEXT NOT NULL,
  request_id TEXT NOT NULL CHECK(length(request_id)>0),
  reason TEXT NOT NULL CHECK(length(trim(reason)) BETWEEN 1 AND 2048),
  PRIMARY KEY(team_id,run_id),
  UNIQUE(team_id,request_id),
  FOREIGN KEY(team_id,run_id) REFERENCES runs(team_id,id)
) STRICT;
