ALTER TABLE group_posts ADD COLUMN kind TEXT NOT NULL DEFAULT 'user' CHECK(kind IN ('user','goal','handoff','result'));
CREATE UNIQUE INDEX group_post_group_key ON group_posts(team_id,group_id,id);
CREATE TABLE goals (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  group_id TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('draft','active','paused','completed','cancelled')),
  revision INTEGER NOT NULL CHECK(revision>0),
  plan TEXT NOT NULL CHECK(json_valid(plan)),
  PRIMARY KEY(team_id,id),
  UNIQUE(team_id,group_id,id),
  FOREIGN KEY(team_id,group_id) REFERENCES groups(team_id,id)
) STRICT;
CREATE UNIQUE INDEX one_live_goal_per_group ON goals(team_id,group_id) WHERE state IN ('draft','active','paused');
CREATE TABLE goal_posts (
  team_id TEXT NOT NULL,
  goal_id TEXT NOT NULL,
  group_id TEXT NOT NULL,
  post_id TEXT NOT NULL,
  stage_id TEXT NOT NULL,
  attempt INTEGER NOT NULL CHECK(attempt>=0),
  kind TEXT NOT NULL CHECK(kind IN ('draft','task','review','final')),
  PRIMARY KEY(team_id,post_id),
  FOREIGN KEY(team_id,group_id,goal_id) REFERENCES goals(team_id,group_id,id),
  FOREIGN KEY(team_id,group_id,post_id) REFERENCES group_posts(team_id,group_id,id)
) STRICT;
CREATE TABLE goal_commands (
  team_id TEXT NOT NULL,
  request_id TEXT NOT NULL,
  actor TEXT NOT NULL,
  goal_id TEXT NOT NULL,
  payload_hash TEXT NOT NULL,
  result TEXT NOT NULL CHECK(json_valid(result)),
  PRIMARY KEY(team_id,request_id),
  FOREIGN KEY(team_id,goal_id) REFERENCES goals(team_id,id)
) STRICT;
CREATE TRIGGER immutable_goal_identity BEFORE UPDATE OF team_id,id,group_id ON goals
BEGIN SELECT RAISE(ABORT, 'goal identity is immutable'); END;
CREATE TRIGGER valid_goal_transition BEFORE UPDATE OF state ON goals
WHEN NEW.state<>OLD.state AND NOT (
 (OLD.state='draft' AND NEW.state IN ('active','cancelled')) OR
 (OLD.state='active' AND NEW.state IN ('paused','completed','cancelled')) OR
 (OLD.state='paused' AND NEW.state IN ('active','cancelled'))
) BEGIN SELECT RAISE(ABORT,'invalid goal transition'); END;
CREATE TRIGGER immutable_goal_post BEFORE UPDATE ON goal_posts
BEGIN SELECT RAISE(ABORT,'goal post binding is immutable'); END;
CREATE TRIGGER immutable_goal_command BEFORE UPDATE ON goal_commands
BEGIN SELECT RAISE(ABORT,'goal command receipt is immutable'); END;
