package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
)

var ErrAutomation = errors.New("invalid Bot automation")
var ErrAutomationPaused = errors.New("Bot automation is paused")

// BotAutomation owns configuration and schedule intent. Actual execution state
// remains in runs; neither an outbox receipt nor an Abort is a successful run.
type BotAutomation struct {
	Team, ID, Bot, Actor                  string
	Revision, ConfigRevision, BotRevision int64
	Spec                                  automation.Task
	Enabled, Paused, Archived             bool
	NextDue                               time.Time
	Admitted                              int
	Attention                             string
	LastState                             string
	FailureReset                          int64
	MissedSince                           int64
}

const automationColumns = `team_id,id,bot_id,actor,revision,config_revision,bot_revision,config,enabled,paused,archived,next_due,admitted_count,attention,failure_reset_after,missed_since`

func scanAutomation(row rowScanner) (a BotAutomation, err error) {
	var config string
	var due int64
	err = row.Scan(&a.Team, &a.ID, &a.Bot, &a.Actor, &a.Revision, &a.ConfigRevision, &a.BotRevision, &config, &a.Enabled, &a.Paused, &a.Archived, &due, &a.Admitted, &a.Attention, &a.FailureReset, &a.MissedSince)
	if err != nil {
		return
	}
	err = json.Unmarshal([]byte(config), &a.Spec)
	if due != 0 {
		a.NextDue = time.UnixMilli(due)
	}
	return
}

func loadAutomation(ctx context.Context, tx *sql.Tx, team, id string) (BotAutomation, error) {
	return scanAutomation(tx.QueryRowContext(ctx, "SELECT "+automationColumns+" FROM bot_automations WHERE team_id=? AND id=?", team, id))
}

func automationReader(ctx context.Context, tx *sql.Tx, team, actor, bot string) error {
	if actor == bot {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots WHERE team_id=? AND id=?", team, actor).Scan(&exists); err != nil {
			return err
		}
		if exists == 1 {
			return nil
		}
		return ErrForbidden
	}
	return mainActor(ctx, tx, team, actor)
}

func (s *Store) BotAutomations(ctx context.Context, team, actor, bot string, includeArchived ...bool) ([]BotAutomation, error) {
	out := []BotAutomation{}
	all := len(includeArchived) > 0 && includeArchived[0]
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := automationReader(ctx, tx, team, actor, bot); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+automationColumns+" FROM bot_automations WHERE team_id=? AND bot_id=? AND (archived=0 OR ?) ORDER BY archived,id", team, bot, all)
		if err != nil {
			return err
		}
		for rows.Next() {
			a, err := scanAutomation(rows)
			if err != nil {
				rows.Close()
				return err
			}
			out = append(out, a)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for i := range out {
			err = tx.QueryRowContext(ctx, `SELECT CASE WHEN d.state='accepted' THEN r.state ELSE d.state END FROM automation_deliveries d LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.task_id=? ORDER BY d.sequence DESC LIMIT 1`, team, out[i].ID).Scan(&out[i].LastState)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Normalize only editable fields. Runtime counters, sessions and due dates from
// a form or old JSON file cannot forge the durable execution history.
func automationConfig(input automation.Task, bot Bot, id string) (automation.Task, error) {
	t := automation.Task{ID: id, Name: strings.TrimSpace(input.Name), Prompt: strings.TrimSpace(input.Prompt),
		ProjectRoot: bot.ProjectRoot, Model: bot.Model, SessionMode: input.SessionMode,
		TimeZone: input.TimeZone, Sched: input.Sched, Minutes: input.Minutes, At: strings.TrimSpace(input.At), DayOfWeek: input.DayOfWeek, DayOfMonth: input.DayOfMonth,
		ActiveStart: input.ActiveStart, ActiveEnd: input.ActiveEnd, Weekdays: append([]int{}, input.Weekdays...), MaxRuns: input.MaxRuns}
	if t.SessionMode == "" {
		t.SessionMode = "daily"
	}
	if !validGoalText(t.Name, 80) || !validGoalText(t.Prompt, 16000) || t.Minutes > 525600 || t.MaxRuns > 1000000 {
		return t, ErrAutomation
	}
	if err := automation.Validate(t); err != nil {
		return t, err
	}
	g := protocol.AutomationGrant{TaskID: id, Roots: []string{bot.ProjectRoot}, Tools: []string{}, BrowserSites: []string{}, MCPTools: []string{}, CalendarTargets: []string{}}
	if input.Grant != nil {
		data, err := json.Marshal(input.Grant)
		if err != nil {
			return t, err
		}
		if err = json.Unmarshal(data, &g); err != nil {
			return t, err
		}
		g.TaskID = id
	}
	// A nil grant must never become an interactive prompt. Preserve explicit
	// empty lists, and validate paths before committing a user's grant snapshot.
	if g.Roots == nil {
		g.Roots = []string{}
	}
	if g.Tools == nil {
		g.Tools = []string{}
	}
	if g.BrowserSites == nil {
		g.BrowserSites = []string{}
	}
	if g.MCPTools == nil {
		g.MCPTools = []string{}
	}
	if g.CalendarTargets == nil {
		g.CalendarTargets = []string{}
	}
	for _, root := range g.Roots {
		if !filepath.IsAbs(root) || strings.ContainsRune(root, 0) {
			return t, ErrAutomation
		}
	}
	t.Grant = &g
	return t, nil
}

// SaveBotAutomation is a trusted user configuration operation, never an Agent
// tool. Updating requires the displayed revision and preserves old deliveries.
func (s *Store) SaveBotAutomation(ctx context.Context, actor string, a BotAutomation, now time.Time) (BotAutomation, error) {
	if !scopeID.MatchString(a.ID) || !scopeID.MatchString(a.Team) || !scopeID.MatchString(a.Bot) || now.IsZero() {
		return BotAutomation{}, ErrAutomation
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, a.Team, actor); err != nil {
			return err
		}
		b, err := scanBot(tx.QueryRowContext(ctx, "SELECT "+botColumns+botFrom+" WHERE b.team_id=? AND b.id=?", a.Team, a.Bot))
		if err != nil {
			return err
		}
		spec, err := automationConfig(a.Spec, b, a.ID)
		if err != nil {
			return err
		}
		old, err := loadAutomation(ctx, tx, a.Team, a.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		fresh := errors.Is(err, sql.ErrNoRows)
		if fresh && a.Revision != 0 || !fresh && (old.Archived || old.Revision != a.Revision || old.Bot != a.Bot) {
			return ErrConflict
		}
		if spec.TimeZone == "" {
			spec.TimeZone = old.Spec.TimeZone
		}
		if spec.TimeZone == "" {
			spec.TimeZone = automation.DefaultTimeZone(now)
		}
		a.Spec, a.Actor, a.BotRevision = spec, actor, b.Revision
		a.Revision++
		a.ConfigRevision = old.ConfigRevision + 1
		a.Paused = !a.Enabled
		a.Archived, a.Attention = false, ""
		a.Admitted = old.Admitted
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0) FROM automation_deliveries WHERE team_id=? AND task_id=? AND state='accepted'", a.Team, a.ID).Scan(&a.FailureReset); err != nil {
			return err
		}
		if spec.MaxRuns > 0 && a.Admitted >= spec.MaxRuns {
			a.Enabled = false
		}
		a.NextDue = automation.NextTrigger(spec, now)
		config, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if fresh {
			_, err = tx.ExecContext(ctx, `INSERT INTO bot_automations(team_id,id,bot_id,actor,revision,config_revision,bot_revision,config,enabled,paused,next_due) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, a.Team, a.ID, a.Bot, actor, a.Revision, a.ConfigRevision, b.Revision, string(config), a.Enabled, a.Paused, timeMillis(a.NextDue))
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE bot_automations SET actor=?,revision=?,config_revision=?,bot_revision=?,config=?,enabled=?,paused=?,next_due=?,failure_reset_after=?,attention='' WHERE team_id=? AND id=?`, actor, a.Revision, a.ConfigRevision, b.Revision, string(config), a.Enabled, a.Paused, timeMillis(a.NextDue), a.FailureReset, a.Team, a.ID)
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE automation_deliveries SET state='cancelled',cancel_requested=1,reason='任务配置已修改，请按新配置重新运行。' WHERE team_id=? AND task_id=? AND state='pending'`, a.Team, a.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a.Team, actor, "save_bot_automation", a.ID, "")
	})
	return a, err
}

func timeMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// Pause affects pending automatic deliveries, not an already accepted run.
// Archive retains history. Cancelling an actual run is a separate command.
func (s *Store) SetBotAutomationState(ctx context.Context, team, actor, id string, revision int64, action string, now time.Time) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		a, err := loadAutomation(ctx, tx, team, id)
		if err != nil {
			return err
		}
		if a.Revision != revision || a.Archived {
			return ErrConflict
		}
		switch action {
		case "pause":
			a.Enabled, a.Paused = false, true
		case "resume":
			if err := validateAutomationOwner(ctx, tx, a); err != nil {
				return err
			}
			var unknown int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM automation_deliveries d JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.task_id=? AND r.state IN ('interrupted','needs_attention')`, team, id).Scan(&unknown); err != nil {
				return err
			}
			if unknown > 0 {
				return ErrContextBusy
			}
			var pending int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM automation_deliveries WHERE team_id=? AND task_id=? AND state='pending'", team, id).Scan(&pending); err != nil {
				return err
			}
			exhausted := a.Spec.MaxRuns > 0 && a.Admitted >= a.Spec.MaxRuns || a.Spec.Sched == automation.Once && a.Admitted > 0
			if exhausted && pending == 0 {
				return ErrConflict
			}
			a.Enabled, a.Paused = !exhausted, false
			if a.Enabled && !a.NextDue.After(now) {
				a.NextDue = automation.NextTrigger(a.Spec, now)
			}
			a.Attention = ""
			if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0) FROM automation_deliveries WHERE team_id=? AND task_id=? AND state='accepted'", team, id).Scan(&a.FailureReset); err != nil {
				return err
			}
		case "archive":
			a.Enabled, a.Archived = false, true
		default:
			return ErrAutomation
		}
		_, err = tx.ExecContext(ctx, "UPDATE bot_automations SET revision=revision+1,enabled=?,paused=?,archived=?,next_due=?,attention=?,failure_reset_after=? WHERE team_id=? AND id=?", a.Enabled, a.Paused, a.Archived, timeMillis(a.NextDue), a.Attention, a.FailureReset, team, id)
		if err != nil {
			return err
		}
		if a.Archived {
			if _, err = tx.ExecContext(ctx, `UPDATE automation_deliveries SET state='cancelled',cancel_requested=1,reason='任务已归档。' WHERE team_id=? AND task_id=? AND state='pending'`, team, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, actor, "automation_"+action, id, "")
	})
}

func validateAutomationOwner(ctx context.Context, tx *sql.Tx, a BotAutomation) error {
	if err := mainActor(ctx, tx, a.Team, a.Actor); err != nil {
		return err
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM bots WHERE team_id=? AND id=?", a.Team, a.Bot).Scan(&revision); err != nil {
		return err
	}
	if revision != a.BotRevision {
		return ErrDeliveryStale
	}
	return nil
}

type AutomationDelivery struct {
	Team, ID, Task, Actor, Context, Request, Payload, State, Run, Outcome, Reason string
	TaskRevision, BotRevision                                                     int64
	DueAt, CreatedAt, AcceptedAt                                                  time.Time
	Manual, CancelRequested                                                       bool
}

const automationDeliveryColumns = `d.team_id,d.id,d.task_id,d.actor,d.context_id,d.request_key,d.payload,d.state,coalesce(d.run_id,''),coalesce(r.state,''),d.reason,d.task_revision,d.bot_revision,d.due_at,d.created_at,d.manual,d.cancel_requested,d.accepted_at`
const automationDeliveryFrom = ` FROM automation_deliveries d LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id`

func scanAutomationDelivery(row rowScanner) (d AutomationDelivery, err error) {
	var due, created, accepted int64
	err = row.Scan(&d.Team, &d.ID, &d.Task, &d.Actor, &d.Context, &d.Request, &d.Payload, &d.State, &d.Run, &d.Outcome, &d.Reason, &d.TaskRevision, &d.BotRevision, &due, &created, &d.Manual, &d.CancelRequested, &accepted)
	d.DueAt, d.CreatedAt = time.UnixMilli(due), time.UnixMilli(created)
	if accepted > 0 {
		d.AcceptedAt = time.UnixMilli(accepted)
	}
	return
}

func (s *Store) AutomationHistory(ctx context.Context, team, actor, task string) ([]AutomationDelivery, error) {
	out := []AutomationDelivery{}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		a, err := loadAutomation(ctx, tx, team, task)
		if err != nil {
			return err
		}
		if err = automationReader(ctx, tx, team, actor, a.Bot); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.task_id=? ORDER BY d.sequence DESC", team, task)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanAutomationDelivery(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// QueueBotAutomation uses a caller-persisted request key for a manual action.
// Retrying even after editing a task returns the original immutable occurrence.
func (s *Store) QueueBotAutomation(ctx context.Context, team, actor, task, key string, now time.Time) (AutomationDelivery, error) {
	var out AutomationDelivery
	if !scopeID.MatchString(key) || now.IsZero() {
		return out, ErrAutomation
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		a, err := loadAutomation(ctx, tx, team, task)
		if err != nil {
			return err
		}
		out, err = queueAutomation(ctx, tx, a, "manual-"+key, now, now, true)
		return err
	})
	return out, err
}

func queueAutomation(ctx context.Context, tx *sql.Tx, a BotAutomation, key string, due, now time.Time, manual bool) (AutomationDelivery, error) {
	old, err := scanAutomationDelivery(tx.QueryRowContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.task_id=? AND d.request_key=?", a.Team, a.ID, key))
	if err == nil {
		return old, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return old, err
	}
	if a.Archived || a.Spec.MaxRuns > 0 && a.Admitted >= a.Spec.MaxRuns || a.Spec.Sched == automation.Once && a.Admitted > 0 {
		return old, ErrConflict
	}
	if err = validateAutomationOwner(ctx, tx, a); err != nil {
		return old, err
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM automation_deliveries d LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.task_id=? AND (d.state='pending' OR d.state='accepted' AND r.state IN ('accepted','running','cancelling','interrupted','needs_attention'))`, a.Team, a.ID).Scan(&pending); err != nil {
		return old, err
	}
	if pending > 0 {
		return old, ErrContextBusy
	}
	id := goalKey("automation-delivery", a.Team, a.ID, key)
	conversationKey := a.ID
	switch a.Spec.SessionMode {
	case "daily":
		loc := time.Local
		if a.Spec.TimeZone != "" {
			var err error
			loc, err = time.LoadLocation(a.Spec.TimeZone)
			if err != nil {
				return old, err
			}
		}
		conversationKey += "-" + now.In(loc).Format("2006-01-02")
	case "new":
		conversationKey += "-" + id
	}
	contextID := goalKey("automation-context", a.Team, a.Bot, conversationKey)
	if _, err = tx.ExecContext(ctx, `INSERT INTO conversations(team_id,id,kind) VALUES(?,?,'direct') ON CONFLICT DO NOTHING`, a.Team, contextID); err != nil {
		return old, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, a.Team, contextID, contextID, a.Bot); err != nil {
		return old, err
	}
	var owner string
	if err = tx.QueryRowContext(ctx, "SELECT bot_id FROM contexts WHERE team_id=? AND id=?", a.Team, contextID).Scan(&owner); err != nil {
		return old, err
	}
	if owner != a.Bot {
		return old, ErrForbidden
	}
	data, err := json.Marshal(Prompt{Text: a.Spec.Prompt, Automation: a.Spec.Grant})
	if err != nil {
		return old, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO automation_deliveries(team_id,id,task_id,task_revision,bot_revision,actor,context_id,request_key,payload,due_at,created_at,manual) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, a.Team, id, a.ID, a.ConfigRevision, a.BotRevision, a.Actor, contextID, key, string(data), due.UnixMilli(), now.UnixMilli(), manual)
	if err != nil {
		return old, err
	}
	enabled := a.Enabled && a.Spec.Sched != automation.Once && (a.Spec.MaxRuns == 0 || a.Admitted+1 < a.Spec.MaxRuns)
	next := a.NextDue
	if !manual {
		next = automation.NextTrigger(a.Spec, now)
	}
	if a.Spec.Sched == automation.Once {
		next = time.Time{}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE bot_automations SET admitted_count=admitted_count+1,enabled=?,next_due=?,attention='' WHERE team_id=? AND id=?`, enabled, timeMillis(next), a.Team, a.ID); err != nil {
		return old, err
	}
	if err = audit(ctx, tx, a.Team, a.Actor, "queue_bot_automation", a.ID, id); err != nil {
		return old, err
	}
	return scanAutomationDelivery(tx.QueryRowContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.id=?", a.Team, id))
}

// QueueDueAutomations materializes at most one due occurrence per task. It is a
// producer only: acceptance and execution belong to Host.DrainDeliveries.
func (s *Store) QueueDueAutomations(ctx context.Context, now time.Time) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+automationColumns+" FROM bot_automations WHERE enabled=1 AND archived=0 AND next_due>0 AND next_due<=? ORDER BY next_due,id", now.UnixMilli())
		if err != nil {
			return err
		}
		var tasks []BotAutomation
		for rows.Next() {
			a, err := scanAutomation(rows)
			if err != nil {
				rows.Close()
				return err
			}
			tasks = append(tasks, a)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, a := range tasks {
			_, err := queueAutomation(ctx, tx, a, fmt.Sprintf("due-%d-%d", a.ConfigRevision, a.NextDue.UnixMilli()), a.NextDue, now, false)
			if errors.Is(err, ErrContextBusy) {
				continue
			}
			if errors.Is(err, ErrForbidden) || errors.Is(err, ErrDeliveryStale) || errors.Is(err, ErrConflict) {
				_, err = tx.ExecContext(ctx, "UPDATE bot_automations SET enabled=0,attention='任务权限、Bot 配置或运行限次已变化，请核对后保存。' WHERE team_id=? AND id=?", a.Team, a.ID)
			}
			if err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

func (s *Store) holdUnknownAutomations(ctx context.Context) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT team_id,id FROM bot_automations WHERE archived=0 AND (enabled=1 OR paused=0) AND EXISTS (SELECT 1 FROM automation_deliveries d JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=bot_automations.team_id AND d.task_id=bot_automations.id AND r.state IN ('interrupted','needs_attention'))`)
		if err != nil {
			return err
		}
		var keys [][2]string
		for rows.Next() {
			var key [2]string
			if err := rows.Scan(&key[0], &key[1]); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, key)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, key := range keys {
			if _, err = tx.ExecContext(ctx, `UPDATE bot_automations SET enabled=0,paused=1,revision=revision+1,attention='上次运行结果待确认，请先核对或人工处置，再明确启用任务。' WHERE team_id=? AND id=?`, key[0], key[1]); err != nil {
				return err
			}
			if err = audit(ctx, tx, key[0], "host", "hold_unknown_automation", key[1], ""); err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

func (s *Store) CancelAutomationDelivery(ctx context.Context, team, actor, id, reason string) error {
	if !validGoalText(reason, 2000) {
		return ErrAutomation
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		d, err := scanAutomationDelivery(tx.QueryRowContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.id=?", team, id))
		if err != nil {
			return err
		}
		if d.CancelRequested {
			if d.Reason != reason {
				return ErrConflict
			}
			return nil
		}
		if d.State == "cancelled" || terminal(d.Outcome) {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE automation_deliveries SET cancel_requested=1,reason=?,state=CASE WHEN state='pending' THEN 'cancelled' ELSE state END WHERE team_id=? AND id=?`, reason, team, id)
		if err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "cancel_bot_automation", id, "")
	})
}

func (s *Store) DecideMissedAutomation(ctx context.Context, team, actor, id string, since int64, run bool, now time.Time) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		task, err := loadAutomation(ctx, tx, team, id)
		if err != nil {
			return err
		}
		if task.MissedSince == 0 {
			return nil
		}
		if since != task.MissedSince || task.Archived {
			return ErrConflict
		}
		action := "dismiss_missed_automation"
		if run {
			if _, err := queueAutomation(ctx, tx, task, fmt.Sprintf("catchup-%d", since), now, now, true); err != nil {
				return err
			}
			action = "run_missed_automation"
		}
		if _, err := tx.ExecContext(ctx, "UPDATE bot_automations SET missed_since=0 WHERE team_id=? AND id=?", team, id); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, action, id, fmt.Sprint(since))
	})
}
