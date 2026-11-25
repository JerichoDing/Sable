package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"
)

type SideChat struct {
	Team, ID, Context, Title string
	Closed                   bool
	CreatedAt, UpdatedAt     int64
}
type SideQuestion struct {
	Sequence                                  int64
	Team, ID, Chat, Context, Actor, SessionID string
	Generation, BotRevision                   int64
	Question, State, Error                    string
	HistoryIDs                                []string
	HistoryTruncated                          bool
	Result                                    *protocol.SideQuestionResponse
	CreatedAt, FinishedAt                     int64
}

const sideQuestionColumns = `sequence,team_id,id,chat_id,context_id,actor,session_id,generation,bot_revision,question,history_ids,history_truncated,state,error,result,created_at,finished_at`

func scanSideQuestion(row rowScanner) (q SideQuestion, err error) {
	var history, result string
	err = row.Scan(&q.Sequence, &q.Team, &q.ID, &q.Chat, &q.Context, &q.Actor, &q.SessionID, &q.Generation, &q.BotRevision, &q.Question, &history, &q.HistoryTruncated, &q.State, &q.Error, &result, &q.CreatedAt, &q.FinishedAt)
	if err != nil {
		return
	}
	if err = json.Unmarshal([]byte(history), &q.HistoryIDs); err != nil {
		return
	}
	if result != "" {
		err = json.Unmarshal([]byte(result), &q.Result)
	}
	return
}

func sideContext(ctx context.Context, tx *sql.Tx, team, actor, id string) error {
	if err := authorizeContext(ctx, tx, team, actor, id, false); err != nil {
		return err
	}
	var kind string
	var automation int
	if err := tx.QueryRowContext(ctx, `SELECT v.kind,(SELECT count(*) FROM automation_deliveries d WHERE d.team_id=c.team_id AND d.context_id=c.id) FROM contexts c JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id WHERE c.team_id=? AND c.id=?`, team, id).Scan(&kind, &automation); err != nil {
		return err
	}
	if kind != "direct" || automation != 0 {
		return errors.New("侧边问答仅支持 Bot 主聊天")
	}
	return nil
}
func loadSideChat(ctx context.Context, tx *sql.Tx, team, actor, contextID, id string) (c SideChat, err error) {
	if err = sideContext(ctx, tx, team, actor, contextID); err != nil {
		return
	}
	err = tx.QueryRowContext(ctx, "SELECT team_id,id,context_id,title,closed,created_at,updated_at FROM side_chats WHERE team_id=? AND id=? AND context_id=?", team, id, contextID).Scan(&c.Team, &c.ID, &c.Context, &c.Title, &c.Closed, &c.CreatedAt, &c.UpdatedAt)
	return
}

func (s *Store) CreateSideChat(ctx context.Context, team, actor, contextID, id string) (out SideChat, err error) {
	if !scopeID.MatchString(id) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := sideContext(ctx, tx, team, actor, contextID); err != nil {
			return err
		}
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT context_id FROM side_chats WHERE team_id=? AND id=?", team, id).Scan(&existing)
		if err == nil {
			if existing != contextID {
				return ErrConflict
			}
			out, err = loadSideChat(ctx, tx, team, actor, contextID, id)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().UnixMilli()
		out = SideChat{Team: team, ID: id, Context: contextID, Title: "侧边问答", CreatedAt: now, UpdatedAt: now}
		if _, err := tx.ExecContext(ctx, "INSERT INTO side_chats(team_id,id,context_id,title,created_at,updated_at) VALUES(?,?,?,?,?,?)", team, id, contextID, out.Title, now, now); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "side_chat_create", id, id)
	})
	return
}

func (s *Store) SideChats(ctx context.Context, team, actor, contextID string) (out []SideChat, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := sideContext(ctx, tx, team, actor, contextID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT team_id,id,context_id,title,closed,created_at,updated_at FROM side_chats WHERE team_id=? AND context_id=? ORDER BY updated_at DESC,id", team, contextID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c SideChat
			if err := rows.Scan(&c.Team, &c.ID, &c.Context, &c.Title, &c.Closed, &c.CreatedAt, &c.UpdatedAt); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return
}

func (s *Store) SideQuestions(ctx context.Context, team, actor, contextID, chat string) (out []SideQuestion, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := loadSideChat(ctx, tx, team, actor, contextID, chat); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND chat_id=? ORDER BY sequence", team, chat)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			q, err := scanSideQuestion(rows)
			if err != nil {
				return err
			}
			out = append(out, q)
		}
		return rows.Err()
	})
	return
}

func (s *Store) setSideChatClosed(ctx context.Context, team, actor, contextID, id string, closed bool) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		c, err := loadSideChat(ctx, tx, team, actor, contextID, id)
		if err != nil {
			return err
		}
		if c.Closed == closed {
			return nil
		}
		now := time.Now().UnixMilli()
		if _, err := tx.ExecContext(ctx, "UPDATE side_chats SET closed=?,updated_at=? WHERE team_id=? AND id=?", closed, now, team, id); err != nil {
			return err
		}
		if closed {
			if _, err := tx.ExecContext(ctx, "UPDATE side_questions SET state='cancelled',error='问答页已归档',finished_at=? WHERE team_id=? AND chat_id=? AND state='answering'", now, team, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, actor, "side_chat_archive", id, "")
	})
}

func (s *Store) acceptSideQuestion(ctx context.Context, b Context, actor, chat, id, text string) (out SideQuestion, history []protocol.SideQuestionPair, created bool, err error) {
	if !scopeID.MatchString(id) || strings.TrimSpace(text) == "" || len(text) > 16000 {
		return out, nil, false, errors.New("请输入不超过 16000 字节的问题")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		c, err := loadSideChat(ctx, tx, b.Team, actor, b.ID, chat)
		if err != nil {
			return err
		}
		old, err := scanSideQuestion(tx.QueryRowContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND id=?", b.Team, id))
		if err == nil {
			if old.Chat != chat || old.Context != b.ID || old.Question != text || old.Actor != actor {
				return ErrConflict
			}
			out = old
			return nil // An existing accepted question is never sent again.
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if c.Closed {
			return errors.New("请先重新打开已归档的问答页")
		}
		var sid string
		var generation, revision int64
		if err := tx.QueryRowContext(ctx, "SELECT c.pi_session_id,c.generation,b.revision FROM contexts c JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id WHERE c.team_id=? AND c.id=?", b.Team, b.ID).Scan(&sid, &generation, &revision); err != nil {
			return err
		}
		if sid != b.SessionID || generation != b.Generation || revision != b.BotRevision {
			return ErrConflict
		}
		var running int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM side_questions WHERE team_id=? AND chat_id=? AND state='answering'", b.Team, chat).Scan(&running); err != nil {
			return err
		}
		if running != 0 {
			return errors.New("此问答页正在回答，请先等待或停止")
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND chat_id=? AND state='done' ORDER BY sequence DESC LIMIT 21", b.Team, chat)
		if err != nil {
			return err
		}
		ids := []string{}
		size := 0
		truncated := false
		for rows.Next() {
			q, err := scanSideQuestion(rows)
			if err != nil {
				rows.Close()
				return err
			}
			if q.Result == nil {
				rows.Close()
				return errors.New("已完成问答缺少结果")
			}
			pair := protocol.SideQuestionPair{Question: q.Question, Answer: q.Result.Answer}
			raw, _ := json.Marshal(pair)
			if len(ids) >= 20 || size+len(raw)+2 > 64*1024 {
				truncated = true
				break
			}
			size += len(raw) + 1
			ids = append(ids, q.ID)
			history = append(history, pair)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		slices.Reverse(ids)
		slices.Reverse(history)
		raw, _ := json.Marshal(ids)
		now := time.Now().UnixMilli()
		out = SideQuestion{Team: b.Team, ID: id, Chat: chat, Context: b.ID, Actor: actor, SessionID: b.SessionID, Generation: b.Generation, BotRevision: b.BotRevision, Question: text, State: "answering", HistoryIDs: ids, HistoryTruncated: truncated, CreatedAt: now}
		result, err := tx.ExecContext(ctx, `INSERT INTO side_questions(team_id,id,chat_id,context_id,actor,session_id,generation,bot_revision,question,history_ids,history_truncated,state,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,'answering',?)`, b.Team, id, chat, b.ID, actor, b.SessionID, b.Generation, b.BotRevision, text, string(raw), truncated, now)
		if err != nil {
			return err
		}
		out.Sequence, err = result.LastInsertId()
		if err != nil {
			return err
		}
		title := c.Title
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM side_questions WHERE team_id=? AND chat_id=?", b.Team, chat).Scan(&count); err != nil {
			return err
		}
		if count == 1 {
			title = string([]rune(strings.TrimSpace(text))[:min(40, len([]rune(strings.TrimSpace(text))))])
		}
		if _, err := tx.ExecContext(ctx, "UPDATE side_chats SET title=?,updated_at=? WHERE team_id=? AND id=?", title, now, b.Team, chat); err != nil {
			return err
		}
		created = true
		return audit(ctx, tx, b.Team, actor, "side_question_accept", id, id)
	})
	return
}

func (s *Store) cancelSideQuestion(ctx context.Context, team, actor, contextID, id string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := sideContext(ctx, tx, team, actor, contextID); err != nil {
			return err
		}
		q, err := scanSideQuestion(tx.QueryRowContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND id=? AND context_id=?", team, id, contextID))
		if err != nil {
			return err
		}
		if q.State != "answering" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE side_questions SET state='cancelled',error='用户停止了侧边问答',finished_at=? WHERE team_id=? AND id=?", time.Now().UnixMilli(), team, id); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "side_question_cancel", id, id)
	})
}

func (s *Store) finishSideQuestion(ctx context.Context, accepted SideQuestion, result protocol.SideQuestionResponse, callErr error) (out SideQuestion, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		q, err := scanSideQuestion(tx.QueryRowContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND id=?", accepted.Team, accepted.ID))
		if err != nil {
			return err
		}
		if q.Result != nil {
			out = q
			return nil
		}
		// Authorization is checked again inside the result transaction; revoked
		// answers are discarded, not retained for an unauthorized caller to inspect.
		accessErr := sideContext(ctx, tx, q.Team, q.Actor, q.Context)
		var sid string
		var generation, revision int64
		if accessErr == nil {
			accessErr = tx.QueryRowContext(ctx, "SELECT c.pi_session_id,c.generation,b.revision FROM contexts c JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id WHERE c.team_id=? AND c.id=?", q.Team, q.Context).Scan(&sid, &generation, &revision)
			if accessErr == nil && (sid != q.SessionID || generation != q.Generation || revision != q.BotRevision) {
				accessErr = ErrConflict
			}
		}
		if accessErr != nil {
			callErr = accessErr
			result = protocol.SideQuestionResponse{}
		}
		state, message := result.State, result.Error
		if callErr != nil {
			state = "interrupted"
			message = callErr.Error()
		}
		if !slices.Contains([]string{"done", "failed", "cancelled", "interrupted"}, state) {
			state = "failed"
			message = "无效的侧边问答终态"
		}
		if q.State != "answering" {
			state, message = q.State, q.Error
			result.Answer = ""
		}
		if state != "done" && state != "failed" {
			result.Answer = ""
		}
		raw := ""
		if result.QuestionID != "" {
			data, err := json.Marshal(result)
			if err != nil {
				return err
			}
			raw = string(data)
		}
		finished := q.FinishedAt
		if finished == 0 {
			finished = time.Now().UnixMilli()
		}
		if _, err := tx.ExecContext(ctx, "UPDATE side_questions SET state=?,error=?,result=?,finished_at=? WHERE team_id=? AND id=?", state, message, raw, finished, q.Team, q.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE side_chats SET updated_at=? WHERE team_id=? AND id=?", finished, q.Team, q.Chat); err != nil {
			return err
		}
		if err := audit(ctx, tx, q.Team, "host", "side_question_finish", q.ID, q.ID); err != nil {
			return err
		}
		out, err = scanSideQuestion(tx.QueryRowContext(ctx, "SELECT "+sideQuestionColumns+" FROM side_questions WHERE team_id=? AND id=?", q.Team, q.ID))
		return err
	})
	return
}
