CREATE TABLE bot_automations (
 team_id TEXT NOT NULL,
 id TEXT NOT NULL,
 bot_id TEXT NOT NULL,
 actor TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 config_revision INTEGER NOT NULL CHECK(config_revision>0),
 bot_revision INTEGER NOT NULL CHECK(bot_revision>0),
 config TEXT NOT NULL,
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 paused INTEGER NOT NULL DEFAULT 0 CHECK(paused IN (0,1)),
 archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
 next_due INTEGER NOT NULL,
 admitted_count INTEGER NOT NULL DEFAULT 0 CHECK(admitted_count>=0),
 failure_reset_after INTEGER NOT NULL DEFAULT 0 CHECK(failure_reset_after>=0),
 attention TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(team_id,id),
 FOREIGN KEY(team_id,bot_id) REFERENCES bots(team_id,id),
 FOREIGN KEY(team_id,actor) REFERENCES bots(team_id,id)
) STRICT;
CREATE TABLE automation_deliveries (
 sequence INTEGER PRIMARY KEY,
 team_id TEXT NOT NULL,
 id TEXT NOT NULL,
 task_id TEXT NOT NULL,
 task_revision INTEGER NOT NULL,
 bot_revision INTEGER NOT NULL,
 actor TEXT NOT NULL,
 context_id TEXT NOT NULL,
 request_key TEXT NOT NULL,
 payload TEXT NOT NULL,
 due_at INTEGER NOT NULL,
 created_at INTEGER NOT NULL,
 accepted_at INTEGER NOT NULL DEFAULT 0,
 manual INTEGER NOT NULL CHECK(manual IN (0,1)),
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','accepted','cancelled')),
 run_id TEXT,
 cancel_requested INTEGER NOT NULL DEFAULT 0 CHECK(cancel_requested IN (0,1)),
 reason TEXT NOT NULL DEFAULT '',
 UNIQUE(team_id,id),
 UNIQUE(team_id,task_id,request_key),
 CHECK((state='accepted' AND run_id IS NOT NULL AND accepted_at>0) OR (state<>'accepted' AND run_id IS NULL AND accepted_at=0)),
 FOREIGN KEY(team_id,task_id) REFERENCES bot_automations(team_id,id),
 FOREIGN KEY(team_id,context_id) REFERENCES contexts(team_id,id),
 FOREIGN KEY(team_id,context_id,run_id) REFERENCES runs(team_id,context_id,id)
) STRICT;
CREATE TRIGGER immutable_bot_automation BEFORE UPDATE ON bot_automations
WHEN OLD.team_id<>NEW.team_id OR OLD.id<>NEW.id OR OLD.bot_id<>NEW.bot_id
 OR OLD.archived=1 OR NEW.revision<OLD.revision OR NEW.config_revision<OLD.config_revision OR NEW.failure_reset_after<OLD.failure_reset_after
BEGIN SELECT RAISE(ABORT,'automation identity is immutable'); END;
CREATE TRIGGER immutable_automation_delivery BEFORE UPDATE ON automation_deliveries
WHEN NEW.sequence<>OLD.sequence OR NEW.team_id<>OLD.team_id OR NEW.id<>OLD.id
 OR NEW.task_id<>OLD.task_id OR NEW.task_revision<>OLD.task_revision OR NEW.bot_revision<>OLD.bot_revision
 OR NEW.actor<>OLD.actor OR NEW.context_id<>OLD.context_id OR NEW.request_key<>OLD.request_key
 OR NEW.payload<>OLD.payload OR NEW.due_at<>OLD.due_at OR NEW.created_at<>OLD.created_at OR NEW.manual<>OLD.manual
 OR (OLD.state<>'pending' AND (NEW.state<>OLD.state OR NEW.run_id IS NOT OLD.run_id OR NEW.accepted_at<>OLD.accepted_at))
 OR (OLD.cancel_requested=1 AND (NEW.cancel_requested<>1 OR NEW.reason<>OLD.reason))
BEGIN SELECT RAISE(ABORT,'automation delivery identity and acceptance are immutable'); END;
