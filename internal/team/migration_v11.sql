-- Capability definitions never imply permission to execute them. Runtime
-- loading must explicitly consume the Bot's resolved assignment snapshot.
CREATE TABLE capabilities (
 team_id TEXT NOT NULL,
 name TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('mcp','skill','pack')),
 created_by TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 description TEXT NOT NULL,
 spec TEXT NOT NULL,
 approved INTEGER NOT NULL CHECK(approved IN (0,1)),
 archived INTEGER NOT NULL CHECK(archived IN (0,1)),
 PRIMARY KEY(team_id,name),
 FOREIGN KEY(team_id,created_by) REFERENCES bots(team_id,id)
) STRICT;
CREATE TABLE capability_revisions (
 team_id TEXT NOT NULL,
 name TEXT NOT NULL,
 revision INTEGER NOT NULL,
 actor TEXT NOT NULL,
 definition TEXT NOT NULL,
 PRIMARY KEY(team_id,name,revision),
 FOREIGN KEY(team_id,name) REFERENCES capabilities(team_id,name),
 FOREIGN KEY(team_id,actor) REFERENCES bots(team_id,id)
) STRICT;
CREATE TABLE capability_pack_items (
 team_id TEXT NOT NULL,
 pack TEXT NOT NULL,
 item TEXT NOT NULL,
 PRIMARY KEY(team_id,pack,item),
 FOREIGN KEY(team_id,pack) REFERENCES capabilities(team_id,name),
 FOREIGN KEY(team_id,item) REFERENCES capabilities(team_id,name),
 CHECK(pack <> item)
) STRICT;
CREATE TABLE bot_capabilities (
 team_id TEXT NOT NULL,
 bot_id TEXT NOT NULL,
 name TEXT NOT NULL,
 PRIMARY KEY(team_id,bot_id,name),
 FOREIGN KEY(team_id,bot_id) REFERENCES bots(team_id,id),
 FOREIGN KEY(team_id,name) REFERENCES capabilities(team_id,name)
) STRICT;
-- References only: credentials and Skill bodies remain in definition history.
CREATE TABLE bot_capability_revisions (
 team_id TEXT NOT NULL,
 bot_id TEXT NOT NULL,
 bot_revision INTEGER NOT NULL,
 snapshot TEXT NOT NULL,
 PRIMARY KEY(team_id,bot_id,bot_revision),
 FOREIGN KEY(team_id,bot_id) REFERENCES bots(team_id,id)
) STRICT;
CREATE TRIGGER immutable_capability_identity BEFORE UPDATE ON capabilities
WHEN NEW.team_id IS NOT OLD.team_id OR NEW.name IS NOT OLD.name
 OR NEW.kind IS NOT OLD.kind OR NEW.created_by IS NOT OLD.created_by
 OR NEW.revision <> OLD.revision + 1 OR OLD.archived = 1
BEGIN SELECT RAISE(ABORT,'invalid capability revision'); END;
CREATE TRIGGER immutable_capability_revision BEFORE UPDATE ON capability_revisions
BEGIN SELECT RAISE(ABORT,'capability history is immutable'); END;
CREATE TRIGGER retain_capability_revision BEFORE DELETE ON capability_revisions
BEGIN SELECT RAISE(ABORT,'capability history must be retained'); END;
CREATE TRIGGER immutable_bot_capability_revision BEFORE UPDATE ON bot_capability_revisions
BEGIN SELECT RAISE(ABORT,'assignment history is immutable'); END;
CREATE TRIGGER retain_bot_capability_revision BEFORE DELETE ON bot_capability_revisions
BEGIN SELECT RAISE(ABORT,'assignment history must be retained'); END;
CREATE TRIGGER valid_capability_pack_item BEFORE INSERT ON capability_pack_items
WHEN NOT EXISTS (SELECT 1 FROM capabilities WHERE team_id=NEW.team_id AND name=NEW.pack AND kind='pack' AND archived=0)
 OR NOT EXISTS (SELECT 1 FROM capabilities WHERE team_id=NEW.team_id AND name=NEW.item AND kind IN ('mcp','skill') AND archived=0)
BEGIN SELECT RAISE(ABORT,'pack requires active leaf capabilities'); END;
