-- Group configuration belongs to the product, not Pi transcripts. Exactly one
-- Admin must reference a current member at every transaction boundary.
CREATE TABLE groups (
  team_id TEXT NOT NULL,
  id TEXT NOT NULL,
  name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 80),
  admin_id TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
  PRIMARY KEY(team_id,id),
  FOREIGN KEY(team_id,id) REFERENCES conversations(team_id,id),
  FOREIGN KEY(team_id,id,admin_id) REFERENCES group_members(team_id,group_id,bot_id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE group_members (
  team_id TEXT NOT NULL,
  group_id TEXT NOT NULL,
  bot_id TEXT NOT NULL,
  PRIMARY KEY(team_id,group_id,bot_id),
  FOREIGN KEY(team_id,group_id) REFERENCES groups(team_id,id),
  FOREIGN KEY(team_id,bot_id) REFERENCES bots(team_id,id)
) STRICT;
CREATE TRIGGER group_conversation_kind BEFORE INSERT ON groups
WHEN NOT EXISTS (SELECT 1 FROM conversations WHERE team_id=NEW.team_id AND id=NEW.id AND kind='group')
BEGIN SELECT RAISE(ABORT,'group requires group conversation'); END;
CREATE TRIGGER immutable_group_identity BEFORE UPDATE OF team_id,id ON groups
BEGIN SELECT RAISE(ABORT,'group identity is immutable'); END;
