ALTER TABLE bot_automations ADD COLUMN missed_since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE secret_metadata ADD COLUMN credential_id TEXT NOT NULL DEFAULT '';
ALTER TABLE groups ADD COLUMN delivery_revision INTEGER NOT NULL DEFAULT 1;
UPDATE groups SET delivery_revision=revision;
ALTER TABLE group_posts ADD COLUMN author_name TEXT NOT NULL DEFAULT '';
UPDATE group_posts AS p SET author_name = (
    SELECT coalesce(b.name, a.actor) FROM audit AS a
    LEFT JOIN bots AS b ON b.team_id=a.team_id AND b.id=a.actor
    WHERE a.team_id=p.team_id AND a.action='post_group_bot' AND a.request_id=p.id AND a.subject=p.group_id
    LIMIT 1
) WHERE EXISTS (
    SELECT 1 FROM audit WHERE team_id=p.team_id AND action='post_group_bot' AND request_id=p.id AND subject=p.group_id
);
CREATE TABLE wake_alerts (team_id TEXT NOT NULL REFERENCES teams(id), root_id TEXT NOT NULL, depth INTEGER NOT NULL,total INTEGER NOT NULL,seen INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(team_id,root_id));
CREATE TABLE bot_wakes (
    team_id TEXT NOT NULL REFERENCES teams(id),
    run_id TEXT NOT NULL,
    root_id TEXT NOT NULL,
    parent_id TEXT NOT NULL,
    depth INTEGER NOT NULL CHECK(depth BETWEEN 0 AND 4),
    PRIMARY KEY(team_id,run_id)
);
CREATE INDEX bot_wake_root ON bot_wakes(team_id,root_id,depth);
CREATE TABLE tool_create_receipts (
    team_id TEXT NOT NULL REFERENCES teams(id),
    entity_id TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    PRIMARY KEY(team_id, entity_id)
);
PRAGMA user_version=13;
