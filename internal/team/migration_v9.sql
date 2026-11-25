CREATE TABLE side_chats (
 team_id TEXT NOT NULL,
 id TEXT NOT NULL,
 context_id TEXT NOT NULL,
 title TEXT NOT NULL,
 closed INTEGER NOT NULL DEFAULT 0 CHECK(closed IN (0,1)),
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(team_id,id),
 UNIQUE(team_id,id,context_id),
 FOREIGN KEY(team_id,context_id) REFERENCES contexts(team_id,id)
) STRICT;
CREATE TABLE side_questions (
 sequence INTEGER PRIMARY KEY,
 team_id TEXT NOT NULL,
 id TEXT NOT NULL,
 chat_id TEXT NOT NULL,
 context_id TEXT NOT NULL,
 actor TEXT NOT NULL,
 session_id TEXT NOT NULL,
 generation INTEGER NOT NULL,
 bot_revision INTEGER NOT NULL,
 question TEXT NOT NULL,
 history_ids TEXT NOT NULL,
 history_truncated INTEGER NOT NULL CHECK(history_truncated IN (0,1)),
 state TEXT NOT NULL CHECK(state IN ('answering','done','failed','cancelled','interrupted')),
 error TEXT NOT NULL DEFAULT '',
 result TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,
 finished_at INTEGER NOT NULL DEFAULT 0,
 UNIQUE(team_id,id),
 CHECK((state='answering' AND finished_at=0) OR (state<>'answering' AND finished_at>0)),
 FOREIGN KEY(team_id,chat_id,context_id) REFERENCES side_chats(team_id,id,context_id),
 FOREIGN KEY(team_id,actor) REFERENCES bots(team_id,id)
) STRICT;
CREATE UNIQUE INDEX one_answering_side_question ON side_questions(team_id,chat_id) WHERE state='answering';
CREATE TRIGGER immutable_side_chat BEFORE UPDATE ON side_chats
WHEN NEW.team_id<>OLD.team_id OR NEW.id<>OLD.id OR NEW.context_id<>OLD.context_id OR NEW.created_at<>OLD.created_at
BEGIN SELECT RAISE(ABORT,'side chat identity is immutable'); END;
CREATE TRIGGER immutable_side_question BEFORE UPDATE ON side_questions
WHEN NEW.sequence<>OLD.sequence OR NEW.team_id<>OLD.team_id OR NEW.id<>OLD.id OR NEW.chat_id<>OLD.chat_id
 OR NEW.context_id<>OLD.context_id OR NEW.actor<>OLD.actor OR NEW.session_id<>OLD.session_id
 OR NEW.generation<>OLD.generation OR NEW.bot_revision<>OLD.bot_revision OR NEW.question<>OLD.question
 OR NEW.history_ids<>OLD.history_ids OR NEW.history_truncated<>OLD.history_truncated OR NEW.created_at<>OLD.created_at
 OR (OLD.state<>'answering' AND (NEW.state<>OLD.state OR NEW.finished_at<>OLD.finished_at OR NEW.error<>OLD.error))
 OR (OLD.result<>'' AND NEW.result<>OLD.result)
BEGIN SELECT RAISE(ABORT,'side question identity and settlement are immutable'); END;
