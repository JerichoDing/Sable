-- User-authored group posts are product data; assistant text remains in Pi.
CREATE TABLE group_posts (
  sequence INTEGER PRIMARY KEY,
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  group_id TEXT NOT NULL,
  actor TEXT NOT NULL,
  body TEXT NOT NULL CHECK(length(trim(body)) > 0),
  group_revision INTEGER NOT NULL CHECK(group_revision > 0),
  UNIQUE(team_id,id),
  FOREIGN KEY(team_id,group_id) REFERENCES groups(team_id,id)
) STRICT;
CREATE TABLE group_deliveries (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  post_id TEXT NOT NULL,
  context_id TEXT NOT NULL,
  bot_name TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','accepted','cancelled')),
  run_id TEXT,
  reason TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(team_id,id),
  UNIQUE(team_id,post_id,context_id),
  CHECK((state='accepted' AND run_id IS NOT NULL AND run_id=id) OR (state IN ('pending','cancelled') AND run_id IS NULL)),
  FOREIGN KEY(team_id,post_id) REFERENCES group_posts(team_id,id),
  FOREIGN KEY(team_id,context_id) REFERENCES contexts(team_id,id),
  FOREIGN KEY(team_id,context_id,run_id) REFERENCES runs(team_id,context_id,id)
) STRICT;
CREATE INDEX pending_group_deliveries ON group_deliveries(team_id,post_id) WHERE state='pending';
CREATE TRIGGER immutable_group_post BEFORE UPDATE ON group_posts
BEGIN SELECT RAISE(ABORT, 'group post is immutable'); END;
CREATE TRIGGER immutable_group_delivery BEFORE UPDATE ON group_deliveries
WHEN OLD.state<>'pending' OR NEW.team_id<>OLD.team_id OR NEW.id<>OLD.id OR NEW.post_id<>OLD.post_id
 OR NEW.context_id<>OLD.context_id OR NEW.bot_name<>OLD.bot_name
BEGIN SELECT RAISE(ABORT, 'group delivery is immutable after consumption'); END;
