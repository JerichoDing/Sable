package team

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const schemaVersion = 13

//go:embed migration_v2.sql
var migrationV2 string

//go:embed migration_v3.sql
var migrationV3 string

//go:embed migration_v4.sql
var migrationV4 string

//go:embed migration_v5.sql
var migrationV5 string

//go:embed migration_v6.sql
var migrationV6 string

//go:embed migration_v7.sql
var migrationV7 string

//go:embed migration_v8.sql
var migrationV8 string

//go:embed migration_v9.sql
var migrationV9 string

//go:embed migration_v10.sql
var migrationV10 string

//go:embed migration_v11.sql
var migrationV11 string

//go:embed migration_v12.sql
var migrationV12 string

//go:embed migration_v13.sql
var migrationV13 string

type schemaQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func checkSchema(ctx context.Context, q schemaQuerier, version int) error {
	queries := []string{
		"SELECT id,name FROM teams LIMIT 0",
		"SELECT team_id,id,root FROM workspaces LIMIT 0",
		"SELECT team_id,id,workspace_id,role,name,instructions,model,revision FROM bots LIMIT 0",
		"SELECT team_id,id,kind FROM conversations LIMIT 0",
		"SELECT team_id,id,conversation_id,bot_id,pi_session_id,generation FROM contexts LIMIT 0",
		"SELECT team_id,id,context_id,request_id,payload_hash,request_payload,generation,state,resume_of FROM runs LIMIT 0",
		"SELECT team_id,run_id,sequence,generation,kind,payload FROM run_events LIMIT 0",
		"SELECT team_id,context_id,run_id,message_id,role,sdk_entry_id FROM message_ledger LIMIT 0",
		"SELECT sequence,team_id,actor,action,subject,request_id,detail FROM audit LIMIT 0",
	}
	if version >= 13 {
		queries = append(queries, "SELECT credential_id FROM secret_metadata LIMIT 0",
			"SELECT missed_since FROM bot_automations LIMIT 0",
			"SELECT team_id,run_id,root_id,parent_id,depth FROM bot_wakes LIMIT 0",
			"SELECT team_id,root_id,depth,total,seen FROM wake_alerts LIMIT 0",
			"SELECT delivery_revision FROM groups LIMIT 0", "SELECT author_name FROM group_posts LIMIT 0")
	}
	if version >= 2 {
		queries = append(queries, "SELECT team_id,run_id,actor,request_id,reason FROM run_resolutions LIMIT 0")
	}
	if version >= 3 {
		queries = append(queries, "SELECT avatar_shape,avatar_color FROM bots LIMIT 0")
	}
	if version >= 4 {
		queries = append(queries, "SELECT team_id,id,name,admin_id,revision FROM groups LIMIT 0", "SELECT team_id,group_id,bot_id FROM group_members LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('group_conversation_kind','immutable_group_identity')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("group schema trigger check failed")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 2 {
			return errors.New("group schema is missing identity guards")
		}
	}
	if version >= 5 {
		queries = append(queries, "SELECT sequence,team_id,id,group_id,actor,body,group_revision FROM group_posts LIMIT 0", "SELECT team_id,id,post_id,context_id,bot_name,state,run_id,reason FROM group_deliveries LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('immutable_group_post','immutable_group_delivery')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("group outbox guard check failed")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 2 {
			return errors.New("group outbox is missing identity guards")
		}
	}
	if version >= 6 {
		queries = append(queries, "SELECT kind FROM group_posts LIMIT 0", "SELECT team_id,id,group_id,state,revision,plan FROM goals LIMIT 0", "SELECT team_id,goal_id,group_id,post_id,stage_id,attempt,kind FROM goal_posts LIMIT 0", "SELECT team_id,request_id,actor,goal_id,payload_hash,result FROM goal_commands LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('immutable_goal_identity','valid_goal_transition','immutable_goal_post','immutable_goal_command')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("goal guards missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 4 {
			return errors.New("goal guards missing")
		}
	}
	if version >= 7 {
		queries = append(queries, "SELECT team_id,id,source_run,group_id,from_bot,target_bot,target_context,parent_id,request_key,payload_hash,message,request_delivery,state,result_run,reason FROM handoffs LIMIT 0", "SELECT team_id,source_run,group_id,source_context,source_bot,root_run,parent_work,state,return_delivery FROM handoff_batches LIMIT 0", "SELECT sequence,team_id,run_id,work_id,root_run FROM handoff_turns LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('immutable_handoff_identity','immutable_handoff_batch','immutable_handoff_turn')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("handoff guards missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 3 {
			return errors.New("handoff guards missing")
		}
	}
	if version >= 8 {
		queries = append(queries, "SELECT team_id,id,bot_id,actor,revision,config_revision,bot_revision,config,enabled,paused,archived,next_due,admitted_count,attention,failure_reset_after FROM bot_automations LIMIT 0", "SELECT sequence,team_id,id,task_id,task_revision,bot_revision,actor,context_id,request_key,payload,due_at,created_at,manual,state,run_id,cancel_requested,reason,accepted_at FROM automation_deliveries LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('immutable_bot_automation','immutable_automation_delivery')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("automation guards missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 2 {
			return errors.New("automation guards missing")
		}
	}
	if version >= 9 {
		queries = append(queries, "SELECT team_id,id,context_id,title,closed,created_at,updated_at FROM side_chats LIMIT 0", "SELECT sequence,team_id,id,chat_id,context_id,actor,session_id,generation,bot_revision,question,history_ids,history_truncated,state,error,result,created_at,finished_at FROM side_questions LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE (type='trigger' AND name IN ('immutable_side_chat','immutable_side_question')) OR (type='index' AND name='one_answering_side_question')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("side question guards missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 3 {
			return errors.New("side question guards missing")
		}
	}
	if version >= 10 {
		queries = append(queries, "SELECT team_id,run_id,evidence FROM run_execution LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name='immutable_run_execution'")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("missing execution guard")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("missing execution guard")
		}
	}
	if version >= 11 {
		queries = append(queries,
			"SELECT team_id,name,kind,created_by,revision,description,spec,approved,archived FROM capabilities LIMIT 0",
			"SELECT team_id,name,revision,actor,definition FROM capability_revisions LIMIT 0",
			"SELECT team_id,pack,item FROM capability_pack_items LIMIT 0",
			"SELECT team_id,bot_id,name FROM bot_capabilities LIMIT 0",
			"SELECT team_id,bot_id,bot_revision,snapshot FROM bot_capability_revisions LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('immutable_capability_identity','immutable_capability_revision','retain_capability_revision','immutable_bot_capability_revision','retain_bot_capability_revision','valid_capability_pack_item')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("capability guards missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 6 {
			return errors.New("capability guards missing")
		}
	}
	if version >= 13 {
		queries = append(queries,
			"SELECT credential_id FROM secret_metadata LIMIT 0",
			"SELECT missed_since FROM bot_automations LIMIT 0",
			"SELECT team_id,run_id,root_id,parent_id,depth FROM bot_wakes LIMIT 0",
			"SELECT team_id,root_id,depth,total,seen FROM wake_alerts LIMIT 0",
			"SELECT delivery_revision FROM groups LIMIT 0",
			"SELECT author_name FROM group_posts LIMIT 0",
			"SELECT team_id,entity_id,payload_hash FROM tool_create_receipts LIMIT 0")
	}
	if version >= 12 {
		queries = append(queries,
			"SELECT role_title,is_private,pinned,hidden,section_id FROM bots LIMIT 0",
			"SELECT mode,notice,work_dir,pinned,hidden,section_id FROM groups LIMIT 0",
			"SELECT team_id,id,name,collapsed,sort_order FROM sections LIMIT 0",
			"SELECT team_id,bot_id,name,root,created_at FROM private_archives LIMIT 0",
			"SELECT sequence,team_id,id,request_key,from_bot,to_bot,reply_to,body,state,run_id,reply_run_id,reason,created_at FROM bot_messages LIMIT 0",
			"SELECT team_id,name,purpose,scope,created_at,updated_at,last_used_at FROM secret_metadata LIMIT 0",
			"SELECT team_id,id,bot_id,context_id,name,purpose,state,created_at FROM secret_requests LIMIT 0",
			"SELECT team_id,run_id,created_at,finished_at FROM run_timestamps LIMIT 0")
		rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('track_run_created','track_run_finished')")
		if err != nil {
			return err
		}
		var count int
		if !rows.Next() {
			rows.Close()
			return errors.New("run timestamp triggers missing")
		}
		err = rows.Scan(&count)
		rows.Close()
		if err != nil {
			return err
		}
		if count != 2 {
			return errors.New("run timestamp triggers missing")
		}
	}
	for _, query := range queries {
		rows, err := q.QueryContext(ctx, query)
		if err != nil {
			return fmt.Errorf("invalid team schema: %w", err)
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name IN ('keep_last_main_delete','keep_last_main_update','immutable_run_identity','valid_run_transition')")
	if err != nil {
		return err
	}
	defer rows.Close()
	var count int
	if !rows.Next() {
		return errors.New("team schema trigger check failed")
	}
	if err := rows.Scan(&count); err != nil {
		return err
	}
	if count != 4 {
		return errors.New("team schema is missing identity/state guards")
	}
	return nil
}

func migrate(ctx context.Context, db *sql.DB, path string, version int, upgrade string) error {
	if version > 0 && version < schemaVersion {
		dir := path + ".backups"
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		backup := filepath.Join(dir, fmt.Sprintf("v%d-%s.db", version, rand.Text()))
		if err := (&Store{db: db}).Backup(ctx, backup); err != nil {
			return fmt.Errorf("pre-migration backup: %w", err)
		}
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// The connection is private during Open. SQLite table rebuilds require FK
	// enforcement disabled outside the transaction; check every FK before commit
	// and restore enforcement on this same connection before exposing the Store.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > schemaVersion {
		return ErrVersion
	}
	if version == 0 {
		var tables int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'").Scan(&tables); err != nil {
			return err
		}
		if tables != 0 {
			return errors.New("unrecognized existing database; migration refused")
		}
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA application_id=1297699924; PRAGMA user_version=1"); err != nil {
			return err
		}
		version = 1
	}
	if version == 1 {
		if _, err := tx.ExecContext(ctx, upgrade); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=2"); err != nil {
			return err
		}
		version = 2
	}
	if version == 2 {
		if _, err := tx.ExecContext(ctx, migrationV3); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=3"); err != nil {
			return err
		}
		version = 3
	}
	if version == 3 {
		if _, err := tx.ExecContext(ctx, migrationV4); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=4"); err != nil {
			return err
		}
		version = 4
	}
	if version == 4 {
		if _, err := tx.ExecContext(ctx, migrationV5); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=5"); err != nil {
			return err
		}
		version = 5
	}
	if version == 5 {
		if _, err := tx.ExecContext(ctx, migrationV6); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=6"); err != nil {
			return err
		}
		version = 6
	}
	if version == 6 {
		if _, err := tx.ExecContext(ctx, migrationV7); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=7"); err != nil {
			return err
		}
		version = 7
	}
	if version == 7 {
		if _, err := tx.ExecContext(ctx, migrationV8); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=8"); err != nil {
			return err
		}
		version = 8
	}
	if version == 8 {
		if _, err := tx.ExecContext(ctx, migrationV9); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=9"); err != nil {
			return err
		}
		version = 9
	}
	if version == 9 {
		if _, err := tx.ExecContext(ctx, migrationV10); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=10"); err != nil {
			return err
		}
		version = 10
	}
	if version == 10 {
		if _, err := tx.ExecContext(ctx, migrationV11); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=11"); err != nil {
			return err
		}
		version = 11
	}
	if version == 11 {
		if _, err := tx.ExecContext(ctx, migrationV12); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version=12"); err != nil {
			return err
		}
	}
	if version <= 12 {
		if _, err := tx.ExecContext(ctx, migrationV13); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	bad := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if bad {
		return errors.New("team migration contains foreign key violations")
	}
	if err := checkSchema(ctx, tx, schemaVersion); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	var enabled int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 1 {
		return errors.New("foreign key enforcement did not resume")
	}
	return nil
}
