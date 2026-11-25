CREATE UNIQUE INDEX handoff_context_binding ON contexts(team_id,id,conversation_id,bot_id);
CREATE TABLE handoff_batches (
 team_id TEXT NOT NULL,
 source_run TEXT NOT NULL,
 group_id TEXT NOT NULL,
 source_context TEXT NOT NULL,
 source_bot TEXT NOT NULL,
 root_run TEXT NOT NULL,
 parent_work TEXT,
 state TEXT NOT NULL DEFAULT 'waiting' CHECK(state IN ('waiting','queued','cancelled')),
 return_delivery TEXT,
 PRIMARY KEY(team_id,source_run),
 UNIQUE(team_id,source_run,group_id,source_bot),
 FOREIGN KEY(team_id,source_context,source_run) REFERENCES runs(team_id,context_id,id),
 FOREIGN KEY(team_id,source_context,group_id,source_bot) REFERENCES contexts(team_id,id,conversation_id,bot_id),
 FOREIGN KEY(team_id,root_run) REFERENCES runs(team_id,id),
 FOREIGN KEY(team_id,group_id) REFERENCES groups(team_id,id),
 FOREIGN KEY(team_id,parent_work,group_id) REFERENCES handoffs(team_id,id,group_id),
 FOREIGN KEY(team_id,return_delivery) REFERENCES group_deliveries(team_id,id),
 CHECK((state='queued' AND return_delivery IS NOT NULL) OR (state<>'queued' AND return_delivery IS NULL))
) STRICT;
CREATE TABLE handoffs (
 team_id TEXT NOT NULL,
 id TEXT NOT NULL,
 source_run TEXT NOT NULL,
 group_id TEXT NOT NULL,
 from_bot TEXT NOT NULL,
 target_bot TEXT NOT NULL,
 target_context TEXT NOT NULL,
 parent_id TEXT,
 request_key TEXT NOT NULL,
 payload_hash TEXT NOT NULL,
 message TEXT NOT NULL,
 request_delivery TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'open' CHECK(state IN ('open','settled','cancelled')),
 result_run TEXT,
 reason TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(team_id,id),
 UNIQUE(team_id,id,group_id),
 UNIQUE(team_id,group_id,from_bot,request_key),
 CHECK(from_bot<>target_bot),
 CHECK((state='settled' AND result_run IS NOT NULL) OR (state<>'settled' AND result_run IS NULL)),
 FOREIGN KEY(team_id,source_run,group_id,from_bot) REFERENCES handoff_batches(team_id,source_run,group_id,source_bot),
 FOREIGN KEY(team_id,group_id) REFERENCES groups(team_id,id),
 FOREIGN KEY(team_id,target_context,group_id,target_bot) REFERENCES contexts(team_id,id,conversation_id,bot_id),
 FOREIGN KEY(team_id,parent_id,group_id) REFERENCES handoffs(team_id,id,group_id),
 FOREIGN KEY(team_id,request_delivery) REFERENCES group_deliveries(team_id,id),
 FOREIGN KEY(team_id,target_context,result_run) REFERENCES runs(team_id,context_id,id)
) STRICT;
CREATE TABLE handoff_turns (
 sequence INTEGER PRIMARY KEY,
 team_id TEXT NOT NULL,
 run_id TEXT NOT NULL,
 work_id TEXT,
 root_run TEXT NOT NULL,
 UNIQUE(team_id,run_id),
 FOREIGN KEY(team_id,run_id) REFERENCES runs(team_id,id),
 FOREIGN KEY(team_id,work_id) REFERENCES handoffs(team_id,id),
 FOREIGN KEY(team_id,root_run) REFERENCES runs(team_id,id)
) STRICT;
CREATE INDEX handoff_children ON handoffs(team_id,source_run);
CREATE INDEX handoff_work_turns ON handoff_turns(team_id,work_id,sequence);
CREATE TRIGGER immutable_handoff_identity BEFORE UPDATE ON handoffs
WHEN OLD.state<>'open' OR NEW.team_id<>OLD.team_id OR NEW.id<>OLD.id OR NEW.source_run<>OLD.source_run
 OR NEW.group_id<>OLD.group_id OR NEW.from_bot<>OLD.from_bot OR NEW.target_bot<>OLD.target_bot
 OR NEW.target_context<>OLD.target_context OR NEW.parent_id IS NOT OLD.parent_id
 OR NEW.request_key<>OLD.request_key OR NEW.payload_hash<>OLD.payload_hash OR NEW.message<>OLD.message
 OR NEW.request_delivery<>OLD.request_delivery
BEGIN SELECT RAISE(ABORT,'handoff identity and settlement are immutable'); END;
CREATE TRIGGER immutable_handoff_batch BEFORE UPDATE ON handoff_batches
WHEN OLD.state<>'waiting' OR NEW.team_id<>OLD.team_id OR NEW.source_run<>OLD.source_run
 OR NEW.group_id<>OLD.group_id OR NEW.source_context<>OLD.source_context OR NEW.source_bot<>OLD.source_bot
 OR NEW.root_run<>OLD.root_run OR NEW.parent_work IS NOT OLD.parent_work
BEGIN SELECT RAISE(ABORT,'handoff batch is immutable after queueing'); END;
CREATE TRIGGER immutable_handoff_turn BEFORE UPDATE ON handoff_turns
BEGIN SELECT RAISE(ABORT,'handoff turn is immutable'); END;
