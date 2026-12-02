package planning

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	store *Store
	bus   *EventBus
	now   func() time.Time
}

func NewService(store *Store) *Service {
	return &Service{
		store: store,
		bus:   NewEventBus(),
		now:   time.Now,
	}
}

func (s *Service) Store() *Store     { return s.store }
func (s *Service) Events() *EventBus { return s.bus }
func (s *Service) Now() time.Time    { return s.now() }
func (s *Service) NowMS() int64      { return s.now().UnixMilli() }
func (s *Service) SetClock(f func() time.Time) {
	if f != nil {
		s.now = f
	}
}

func (s *Service) emitChanged(entity, action, id, title string) {
	s.bus.Emit(Event{
		Kind:        EventPlanningChanged,
		Entity:      entity,
		Action:      action,
		ID:          id,
		Title:       title,
		TimestampMS: s.NowMS(),
	})
}

func (s *Service) emitAgentOp(sessionID, entity, action, id, title string) {
	s.bus.Emit(Event{
		Kind:        EventAgentOperation,
		Entity:      entity,
		Action:      action,
		ID:          id,
		Title:       title,
		SessionID:   sessionID,
		TimestampMS: s.NowMS(),
	})
}

func nextMonotonic(nowMS, existing int64) int64 {
	if nowMS <= existing {
		return existing + 1
	}
	return nowMS
}

// ---------------------------------------------------------------------------
// Todos
// ---------------------------------------------------------------------------

const todoStateSQL = "CASE WHEN t.status = 'open' AND EXISTS (SELECT 1 FROM todo_starts ts WHERE ts.todo_id=t.id) THEN 'in_progress' ELSE t.status END"

func (s *Service) ListTodos(ctx context.Context, filter TodoFilter) ([]Todo, error) {
	var where []string
	var args []any

	status := strings.TrimSpace(filter.Status)
	if status == "" && !filter.IncludeCompleted {
		where = append(where, "t.status = 'open'")
	} else if status != "" && status != "all" {
		where = append(where, todoStateSQL+" = ?")
		args = append(args, status)
	}
	if p := strings.TrimSpace(filter.Priority); p != "" {
		where = append(where, "t.priority = ?")
		args = append(args, p)
	}
	if g := strings.TrimSpace(filter.GroupID); g != "" {
		where = append(where, "t.group_id = ?")
		args = append(args, g)
	}
	if w := strings.TrimSpace(filter.WorkspaceID); w != "" {
		where = append(where, "t.workspace_id = ?")
		args = append(args, w)
	}
	if filter.DueBefore != nil {
		where = append(where, "t.due_at IS NOT NULL AND t.due_at <= ?")
		args = append(args, *filter.DueBefore)
	}
	if filter.DueAfter != nil {
		where = append(where, "t.due_at IS NOT NULL AND t.due_at >= ?")
		args = append(args, *filter.DueAfter)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, "(LOWER(t.title) LIKE ? OR LOWER(t.notes) LIKE ?)")
		args = append(args, like, like)
	}
	if tid := strings.TrimSpace(filter.TagID); tid != "" {
		where = append(where, "EXISTS (SELECT 1 FROM todo_tags tt WHERE tt.todo_id = t.id AND tt.tag_id = ?)")
		args = append(args, tid)
	}

	query := `SELECT t.id, t.title, t.notes, ` + todoStateSQL + `, t.priority, t.due_at, t.group_id,
		t.workspace_id, t.native_connection_id, t.created_at, t.updated_at, t.completed_at
		FROM todos t`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += ` ORDER BY
		CASE WHEN t.status = 'open' THEN 0 ELSE 1 END,
		CASE WHEN t.due_at IS NULL THEN 1 ELSE 0 END,
		t.due_at ASC,
		CASE t.priority WHEN 'high' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END,
		t.updated_at DESC`
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}

	rows, err := s.store.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Todo
	for rows.Next() {
		td, err := scanTodo(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, td)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.hydrateTodos(ctx, s.store.reader, list)
}

func (s *Service) GetTodo(ctx context.Context, id string) (Todo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Todo{}, fmt.Errorf("%w: todo id is required", ErrInvalid)
	}
	row := s.store.reader.QueryRowContext(ctx, `SELECT id, title, notes, `+todoStateSQL+`, priority, due_at, group_id,
		workspace_id, native_connection_id, created_at, updated_at, completed_at
		FROM todos t WHERE id = ?`, id)
	td, err := scanTodoRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Todo{}, ErrNotFound
	}
	if err != nil {
		return Todo{}, err
	}
	hydrated, err := s.hydrateTodos(ctx, s.store.reader, []Todo{td})
	if err != nil {
		return Todo{}, err
	}
	return hydrated[0], nil
}

func (s *Service) CreateTodo(ctx context.Context, in CreateTodoInput) (Todo, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Todo{}, fmt.Errorf("%w: todo title is required", ErrInvalid)
	}
	priority := normalizePriority(in.Priority)
	now := s.NowMS()
	id := newID("todo")

	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Todo{}, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `INSERT INTO todos
		(id, title, notes, status, priority, due_at, group_id, workspace_id, native_connection_id, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, 'open', ?, ?, ?, ?, ?, ?, ?, NULL)`,
		id, title, in.Notes, priority, in.DueAt, in.GroupID, strings.TrimSpace(in.WorkspaceID), in.NativeConnectionID, now, now)
	if err != nil {
		return Todo{}, err
	}
	if len(in.TagIDs) > 0 {
		if err := setTodoTagsTx(ctx, tx, id, in.TagIDs); err != nil {
			return Todo{}, err
		}
	}
	if in.DueAt != nil {
		if err := syncTodoDueReminderTx(ctx, tx, id, TodoStatusOpen, in.DueAt, now); err != nil {
			return Todo{}, err
		}
	}
	if err := enqueueTodoSyncTx(ctx, tx, id, in.NativeConnectionID, "upsert", now); err != nil {
		return Todo{}, err
	}
	if err := tx.Commit(); err != nil {
		return Todo{}, err
	}
	td, err := s.GetTodo(ctx, id)
	if err != nil {
		return Todo{}, err
	}
	s.emitChanged("todo", "created", td.ID, td.Title)
	return td, nil
}

func (s *Service) UpdateTodo(ctx context.Context, in UpdateTodoInput) (Todo, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Todo{}, fmt.Errorf("%w: todo id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Todo{}, err
	}
	defer tx.Rollback()

	cur, err := scanTodoRow(tx.QueryRowContext(ctx, `SELECT id, title, notes, status, priority, due_at, group_id,
		workspace_id, native_connection_id, created_at, updated_at, completed_at
		FROM todos WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Todo{}, ErrNotFound
	}
	if err != nil {
		return Todo{}, err
	}
	if in.ExpectedUpdatedAt != nil && cur.UpdatedAt != *in.ExpectedUpdatedAt {
		return Todo{}, ErrConflict
	}

	title := cur.Title
	if in.Title.Set {
		if in.Title.Value == nil || strings.TrimSpace(*in.Title.Value) == "" {
			return Todo{}, fmt.Errorf("%w: todo title cannot be empty", ErrInvalid)
		}
		title = strings.TrimSpace(*in.Title.Value)
	}
	notes := cur.Notes
	if in.Notes.Set {
		if in.Notes.Value == nil {
			notes = ""
		} else {
			notes = *in.Notes.Value
		}
	}
	status := cur.Status
	completedAt := cur.CompletedAt
	now := s.NowMS()
	if in.Status.Set && in.Status.Value != nil {
		st := strings.TrimSpace(*in.Status.Value)
		if st != TodoStatusOpen && st != TodoStatusInProgress && st != TodoStatusCompleted {
			return Todo{}, fmt.Errorf("%w: invalid todo status %q", ErrInvalid, st)
		}
		status = st
		if st == TodoStatusInProgress {
			status = TodoStatusOpen
			_, err = tx.ExecContext(ctx, "INSERT INTO todo_starts(todo_id,started_at) VALUES(?,?) ON CONFLICT(todo_id) DO NOTHING", id, now)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM todo_starts WHERE todo_id=?", id)
		}
		if err != nil {
			return Todo{}, err
		}
		if status == TodoStatusCompleted && completedAt == nil {
			c := now
			completedAt = &c
		} else if status == TodoStatusOpen {
			completedAt = nil
		}
	}
	priority := cur.Priority
	if in.Priority.Set && in.Priority.Value != nil {
		priority = normalizePriority(*in.Priority.Value)
	}
	dueAt := cur.DueAt
	dueChanged := false
	if in.DueAt.Set {
		dueChanged = !int64PtrEqual(cur.DueAt, in.DueAt.Value)
		dueAt = in.DueAt.Value
	}
	groupID := cur.GroupID
	if in.GroupID.Set {
		if in.GroupID.Value == nil || strings.TrimSpace(*in.GroupID.Value) == "" {
			groupID = nil
		} else {
			v := strings.TrimSpace(*in.GroupID.Value)
			groupID = &v
		}
	}
	workspaceID := cur.WorkspaceID
	if in.WorkspaceID.Set {
		if in.WorkspaceID.Value == nil {
			workspaceID = ""
		} else {
			workspaceID = strings.TrimSpace(*in.WorkspaceID.Value)
		}
	}

	nextUpdated := nextMonotonic(now, cur.UpdatedAt)
	res, err := tx.ExecContext(ctx, `UPDATE todos
		SET title=?, notes=?, status=?, priority=?, due_at=?, group_id=?, workspace_id=?, updated_at=?, completed_at=?
		WHERE id=? AND updated_at=?`,
		title, notes, status, priority, dueAt, groupID, workspaceID, nextUpdated, completedAt, id, cur.UpdatedAt)
	if err != nil {
		return Todo{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Todo{}, ErrConflict
	}
	if in.TagIDs.Set {
		var tagIDs []string
		if in.TagIDs.Value != nil {
			tagIDs = *in.TagIDs.Value
		}
		if err := setTodoTagsTx(ctx, tx, id, tagIDs); err != nil {
			return Todo{}, err
		}
	}
	if dueChanged || status != cur.Status {
		if err := syncTodoDueReminderTx(ctx, tx, id, status, dueAt, now); err != nil {
			return Todo{}, err
		}
	}
	if err := enqueueTodoSyncTx(ctx, tx, id, cur.NativeConnectionID, "upsert", nextUpdated); err != nil {
		return Todo{}, err
	}
	if err := tx.Commit(); err != nil {
		return Todo{}, err
	}
	td, err := s.GetTodo(ctx, id)
	if err != nil {
		return Todo{}, err
	}
	action := "updated"
	if cur.Status != TodoStatusCompleted && td.Status == TodoStatusCompleted {
		action = "completed"
	}
	s.emitChanged("todo", action, td.ID, td.Title)
	return td, nil
}

func (s *Service) CompleteTodo(ctx context.Context, id string, completed bool, expectedUpdatedAt *int64) (Todo, error) {
	status := TodoStatusOpen
	if completed {
		status = TodoStatusCompleted
	}
	return s.UpdateTodo(ctx, UpdateTodoInput{
		ID:                id,
		ExpectedUpdatedAt: expectedUpdatedAt,
		Status:            PatchValue(status),
	})
}

func (s *Service) DeleteTodo(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: todo id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var title string
	var nativeConn sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT title, native_connection_id FROM todos WHERE id = ?", id).Scan(&title, &nativeConn)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	now := s.NowMS()
	var connPtr *string
	if nativeConn.Valid {
		v := nativeConn.String
		connPtr = &v
	}
	if err := enqueueTodoSyncTx(ctx, tx, id, connPtr, "delete", now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM planning_reminders WHERE target_type='todo' AND target_id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM todos WHERE id=?", id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.emitChanged("todo", "deleted", id, title)
	return nil
}

// ---------------------------------------------------------------------------
// Calendar Events
// ---------------------------------------------------------------------------

func (s *Service) ListCalendarEvents(ctx context.Context, filter CalendarEventFilter) ([]CalendarEvent, error) {
	var where []string
	var args []any

	if filter.From != nil {
		where = append(where, "COALESCE(e.end_at, e.start_at) >= ?")
		args = append(args, *filter.From)
	}
	if filter.To != nil {
		where = append(where, "e.start_at <= ?")
		args = append(args, *filter.To)
	}
	if g := strings.TrimSpace(filter.CalendarGroupID); g != "" {
		where = append(where, "e.calendar_group_id = ?")
		args = append(args, g)
	}
	if w := strings.TrimSpace(filter.WorkspaceID); w != "" {
		where = append(where, "e.workspace_id = ?")
		args = append(args, w)
	}
	if tid := strings.TrimSpace(filter.TodoID); tid != "" {
		where = append(where, "e.todo_id = ?")
		args = append(args, tid)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, "(LOWER(e.title) LIKE ? OR LOWER(e.notes) LIKE ?)")
		args = append(args, like, like)
	}
	if tagID := strings.TrimSpace(filter.TagID); tagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM calendar_event_tags et WHERE et.event_id = e.id AND et.tag_id = ?)")
		args = append(args, tagID)
	}

	query := `SELECT e.id, e.title, e.notes, e.start_at, e.end_at, e.all_day, e.calendar_group_id,
		e.workspace_id, e.todo_id, e.native_connection_id, e.created_at, e.updated_at
		FROM calendar_events e`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY e.start_at ASC, e.updated_at DESC"
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}

	rows, err := s.store.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []CalendarEvent
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.hydrateEvents(ctx, s.store.reader, list)
}

func (s *Service) GetCalendarEvent(ctx context.Context, id string) (CalendarEvent, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return CalendarEvent{}, fmt.Errorf("%w: event id is required", ErrInvalid)
	}
	row := s.store.reader.QueryRowContext(ctx, `SELECT id, title, notes, start_at, end_at, all_day, calendar_group_id,
		workspace_id, todo_id, native_connection_id, created_at, updated_at
		FROM calendar_events WHERE id = ?`, id)
	ev, err := scanEventRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarEvent{}, ErrNotFound
	}
	if err != nil {
		return CalendarEvent{}, err
	}
	hydrated, err := s.hydrateEvents(ctx, s.store.reader, []CalendarEvent{ev})
	if err != nil {
		return CalendarEvent{}, err
	}
	return hydrated[0], nil
}

func (s *Service) CreateCalendarEvent(ctx context.Context, in CreateCalendarEventInput) (CalendarEvent, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return CalendarEvent{}, fmt.Errorf("%w: calendar event title is required", ErrInvalid)
	}
	if in.EndAt != nil && *in.EndAt < in.StartAt {
		return CalendarEvent{}, fmt.Errorf("%w: endAt must be >= startAt", ErrInvalid)
	}
	now := s.NowMS()
	id := newID("evt")

	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return CalendarEvent{}, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `INSERT INTO calendar_events
		(id, title, notes, start_at, end_at, all_day, calendar_group_id, workspace_id, todo_id, native_connection_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, title, in.Notes, in.StartAt, in.EndAt, boolToInt(in.AllDay), in.CalendarGroupID, strings.TrimSpace(in.WorkspaceID), in.TodoID, in.NativeConnectionID, now, now)
	if err != nil {
		return CalendarEvent{}, err
	}
	if len(in.TagIDs) > 0 {
		if err := setEventTagsTx(ctx, tx, id, in.TagIDs); err != nil {
			return CalendarEvent{}, err
		}
	}
	if err := enqueueEventSyncTx(ctx, tx, id, in.NativeConnectionID, "upsert", now); err != nil {
		return CalendarEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return CalendarEvent{}, err
	}
	ev, err := s.GetCalendarEvent(ctx, id)
	if err != nil {
		return CalendarEvent{}, err
	}
	s.emitChanged("calendar_event", "created", ev.ID, ev.Title)
	return ev, nil
}

func (s *Service) UpdateCalendarEvent(ctx context.Context, in UpdateCalendarEventInput) (CalendarEvent, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return CalendarEvent{}, fmt.Errorf("%w: event id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return CalendarEvent{}, err
	}
	defer tx.Rollback()

	cur, err := scanEventRow(tx.QueryRowContext(ctx, `SELECT id, title, notes, start_at, end_at, all_day, calendar_group_id,
		workspace_id, todo_id, native_connection_id, created_at, updated_at
		FROM calendar_events WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarEvent{}, ErrNotFound
	}
	if err != nil {
		return CalendarEvent{}, err
	}
	if in.ExpectedUpdatedAt != nil && cur.UpdatedAt != *in.ExpectedUpdatedAt {
		return CalendarEvent{}, ErrConflict
	}

	title := cur.Title
	if in.Title.Set {
		if in.Title.Value == nil || strings.TrimSpace(*in.Title.Value) == "" {
			return CalendarEvent{}, fmt.Errorf("%w: event title cannot be empty", ErrInvalid)
		}
		title = strings.TrimSpace(*in.Title.Value)
	}
	notes := cur.Notes
	if in.Notes.Set {
		if in.Notes.Value == nil {
			notes = ""
		} else {
			notes = *in.Notes.Value
		}
	}
	startAt := cur.StartAt
	if in.StartAt.Set && in.StartAt.Value != nil {
		startAt = *in.StartAt.Value
	}
	endAt := cur.EndAt
	if in.EndAt.Set {
		endAt = in.EndAt.Value
	}
	if endAt != nil && *endAt < startAt {
		return CalendarEvent{}, fmt.Errorf("%w: endAt must be >= startAt", ErrInvalid)
	}
	allDay := cur.AllDay
	if in.AllDay.Set && in.AllDay.Value != nil {
		allDay = *in.AllDay.Value
	}
	groupID := cur.CalendarGroupID
	if in.CalendarGroupID.Set {
		if in.CalendarGroupID.Value == nil || strings.TrimSpace(*in.CalendarGroupID.Value) == "" {
			groupID = nil
		} else {
			v := strings.TrimSpace(*in.CalendarGroupID.Value)
			groupID = &v
		}
	}
	workspaceID := cur.WorkspaceID
	if in.WorkspaceID.Set {
		if in.WorkspaceID.Value == nil {
			workspaceID = ""
		} else {
			workspaceID = strings.TrimSpace(*in.WorkspaceID.Value)
		}
	}
	todoID := cur.TodoID
	if in.TodoID.Set {
		if in.TodoID.Value == nil || strings.TrimSpace(*in.TodoID.Value) == "" {
			todoID = nil
		} else {
			v := strings.TrimSpace(*in.TodoID.Value)
			todoID = &v
		}
	}

	now := s.NowMS()
	nextUpdated := nextMonotonic(now, cur.UpdatedAt)
	res, err := tx.ExecContext(ctx, `UPDATE calendar_events
		SET title=?, notes=?, start_at=?, end_at=?, all_day=?, calendar_group_id=?, workspace_id=?, todo_id=?, updated_at=?
		WHERE id=? AND updated_at=?`,
		title, notes, startAt, endAt, boolToInt(allDay), groupID, workspaceID, todoID, nextUpdated, id, cur.UpdatedAt)
	if err != nil {
		return CalendarEvent{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CalendarEvent{}, ErrConflict
	}
	if in.TagIDs.Set {
		var tagIDs []string
		if in.TagIDs.Value != nil {
			tagIDs = *in.TagIDs.Value
		}
		if err := setEventTagsTx(ctx, tx, id, tagIDs); err != nil {
			return CalendarEvent{}, err
		}
	}
	if err := enqueueEventSyncTx(ctx, tx, id, cur.NativeConnectionID, "upsert", nextUpdated); err != nil {
		return CalendarEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return CalendarEvent{}, err
	}
	ev, err := s.GetCalendarEvent(ctx, id)
	if err != nil {
		return CalendarEvent{}, err
	}
	s.emitChanged("calendar_event", "updated", ev.ID, ev.Title)
	return ev, nil
}

func (s *Service) DeleteCalendarEvent(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: event id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var title string
	var nativeConn sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT title, native_connection_id FROM calendar_events WHERE id=?", id).Scan(&title, &nativeConn)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	now := s.NowMS()
	var connPtr *string
	if nativeConn.Valid {
		v := nativeConn.String
		connPtr = &v
	}
	if err := enqueueEventSyncTx(ctx, tx, id, connPtr, "delete", now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM planning_reminders WHERE target_type='calendar_event' AND target_id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM calendar_events WHERE id=?", id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.emitChanged("calendar_event", "deleted", id, title)
	return nil
}

// ---------------------------------------------------------------------------
// Groups (planning_groups & calendar_groups)
// ---------------------------------------------------------------------------

func groupTable(kind string) (string, string, error) {
	switch strings.TrimSpace(kind) {
	case "", GroupKindPlanning:
		return "planning_groups", GroupKindPlanning, nil
	case GroupKindCalendar:
		return "calendar_groups", GroupKindCalendar, nil
	default:
		return "", "", fmt.Errorf("%w: unknown group kind %q", ErrInvalid, kind)
	}
}

func (s *Service) ListGroups(ctx context.Context, kind string) ([]Group, error) {
	tbl, k, err := groupTable(kind)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.reader.QueryContext(ctx,
		fmt.Sprintf("SELECT id, name, color, sort_order, created_at, updated_at FROM %s ORDER BY sort_order ASC, name ASC", tbl))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		g.Kind = k
		if err := rows.Scan(&g.ID, &g.Name, &g.Color, &g.SortOrder, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Service) CreateGroup(ctx context.Context, in CreateGroupInput) (Group, error) {
	tbl, k, err := groupTable(in.Kind)
	if err != nil {
		return Group{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Group{}, fmt.Errorf("%w: group name is required", ErrInvalid)
	}
	now := s.NowMS()
	id := newID("grp")
	_, err = s.store.db.ExecContext(ctx,
		fmt.Sprintf("INSERT INTO %s (id, name, color, sort_order, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)", tbl),
		id, name, strings.TrimSpace(in.Color), in.SortOrder, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Group{}, fmt.Errorf("%w: group name already exists", ErrConflict)
		}
		return Group{}, err
	}
	g := Group{ID: id, Kind: k, Name: name, Color: strings.TrimSpace(in.Color), SortOrder: in.SortOrder, CreatedAt: now, UpdatedAt: now}
	s.emitChanged("group", "created", g.ID, g.Name)
	return g, nil
}

func (s *Service) UpdateGroup(ctx context.Context, in UpdateGroupInput) (Group, error) {
	tbl, k, err := groupTable(in.Kind)
	if err != nil {
		return Group{}, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Group{}, fmt.Errorf("%w: group id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Group{}, err
	}
	defer tx.Rollback()

	var cur Group
	cur.Kind = k
	err = tx.QueryRowContext(ctx,
		fmt.Sprintf("SELECT id, name, color, sort_order, created_at, updated_at FROM %s WHERE id=?", tbl), id).
		Scan(&cur.ID, &cur.Name, &cur.Color, &cur.SortOrder, &cur.CreatedAt, &cur.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Group{}, ErrNotFound
	}
	if err != nil {
		return Group{}, err
	}
	if in.Name.Set {
		if in.Name.Value == nil || strings.TrimSpace(*in.Name.Value) == "" {
			return Group{}, fmt.Errorf("%w: group name cannot be empty", ErrInvalid)
		}
		cur.Name = strings.TrimSpace(*in.Name.Value)
	}
	if in.Color.Set {
		if in.Color.Value == nil {
			cur.Color = ""
		} else {
			cur.Color = strings.TrimSpace(*in.Color.Value)
		}
	}
	if in.SortOrder.Set && in.SortOrder.Value != nil {
		cur.SortOrder = *in.SortOrder.Value
	}
	cur.UpdatedAt = nextMonotonic(s.NowMS(), cur.UpdatedAt)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf("UPDATE %s SET name=?, color=?, sort_order=?, updated_at=? WHERE id=?", tbl),
		cur.Name, cur.Color, cur.SortOrder, cur.UpdatedAt, id); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Group{}, fmt.Errorf("%w: group name already exists", ErrConflict)
		}
		return Group{}, err
	}
	if err := tx.Commit(); err != nil {
		return Group{}, err
	}
	s.emitChanged("group", "updated", cur.ID, cur.Name)
	return cur, nil
}

func (s *Service) DeleteGroup(ctx context.Context, kind, id string) error {
	tbl, _, err := groupTable(kind)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: group id is required", ErrInvalid)
	}
	res, err := s.store.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE id=?", tbl), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.emitChanged("group", "deleted", id, "")
	return nil
}

// ---------------------------------------------------------------------------
// Tags
// ---------------------------------------------------------------------------

func (s *Service) ListTags(ctx context.Context) ([]Tag, error) {
	rows, err := s.store.reader.QueryContext(ctx,
		"SELECT id, name, color, created_at, updated_at FROM tags ORDER BY name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) CreateTag(ctx context.Context, in CreateTagInput) (Tag, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Tag{}, fmt.Errorf("%w: tag name is required", ErrInvalid)
	}
	now := s.NowMS()
	id := newID("tag")
	_, err := s.store.db.ExecContext(ctx,
		"INSERT INTO tags (id, name, color, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		id, name, strings.TrimSpace(in.Color), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Tag{}, fmt.Errorf("%w: tag name already exists", ErrConflict)
		}
		return Tag{}, err
	}
	t := Tag{ID: id, Name: name, Color: strings.TrimSpace(in.Color), CreatedAt: now, UpdatedAt: now}
	s.emitChanged("tag", "created", t.ID, t.Name)
	return t, nil
}

func (s *Service) UpdateTag(ctx context.Context, in UpdateTagInput) (Tag, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Tag{}, fmt.Errorf("%w: tag id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Tag{}, err
	}
	defer tx.Rollback()

	var cur Tag
	err = tx.QueryRowContext(ctx, "SELECT id, name, color, created_at, updated_at FROM tags WHERE id=?", id).
		Scan(&cur.ID, &cur.Name, &cur.Color, &cur.CreatedAt, &cur.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Tag{}, ErrNotFound
	}
	if err != nil {
		return Tag{}, err
	}
	if in.Name.Set {
		if in.Name.Value == nil || strings.TrimSpace(*in.Name.Value) == "" {
			return Tag{}, fmt.Errorf("%w: tag name cannot be empty", ErrInvalid)
		}
		cur.Name = strings.TrimSpace(*in.Name.Value)
	}
	if in.Color.Set {
		if in.Color.Value == nil {
			cur.Color = ""
		} else {
			cur.Color = strings.TrimSpace(*in.Color.Value)
		}
	}
	cur.UpdatedAt = nextMonotonic(s.NowMS(), cur.UpdatedAt)
	if _, err := tx.ExecContext(ctx, "UPDATE tags SET name=?, color=?, updated_at=? WHERE id=?",
		cur.Name, cur.Color, cur.UpdatedAt, id); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Tag{}, fmt.Errorf("%w: tag name already exists", ErrConflict)
		}
		return Tag{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tag{}, err
	}
	s.emitChanged("tag", "updated", cur.ID, cur.Name)
	return cur, nil
}

func (s *Service) DeleteTag(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: tag id is required", ErrInvalid)
	}
	res, err := s.store.db.ExecContext(ctx, "DELETE FROM tags WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.emitChanged("tag", "deleted", id, "")
	return nil
}

// ---------------------------------------------------------------------------
// Reminders
// ---------------------------------------------------------------------------

func (s *Service) ListActiveReminders(ctx context.Context) ([]Reminder, error) {
	rows, err := s.store.reader.QueryContext(ctx, `SELECT id, target_type, target_id, trigger_at, snoozed_until,
		status, origin, acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders
		WHERE status != 'acknowledged'
		ORDER BY COALESCE(snoozed_until, trigger_at) ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reminder
	for rows.Next() {
		r, err := scanReminder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) CreateReminder(ctx context.Context, in CreateReminderInput) (Reminder, error) {
	if in.TargetType != TargetTodo && in.TargetType != TargetCalendarEvent {
		return Reminder{}, fmt.Errorf("%w: invalid targetType %q", ErrInvalid, in.TargetType)
	}
	targetID := strings.TrimSpace(in.TargetID)
	if targetID == "" {
		return Reminder{}, fmt.Errorf("%w: targetId is required", ErrInvalid)
	}
	if in.TriggerAt <= 0 {
		return Reminder{}, fmt.Errorf("%w: triggerAt must be > 0", ErrInvalid)
	}
	origin := in.Origin
	if origin == "" {
		origin = ReminderOriginManual
	}
	if origin != ReminderOriginManual && origin != ReminderOriginTodoDueAt {
		return Reminder{}, fmt.Errorf("%w: invalid origin %q", ErrInvalid, origin)
	}

	// Ensure target exists
	var exists int
	if in.TargetType == TargetTodo {
		_ = s.store.reader.QueryRowContext(ctx, "SELECT 1 FROM todos WHERE id=?", targetID).Scan(&exists)
	} else {
		_ = s.store.reader.QueryRowContext(ctx, "SELECT 1 FROM calendar_events WHERE id=?", targetID).Scan(&exists)
	}
	if exists != 1 {
		return Reminder{}, ErrNotFound
	}

	now := s.NowMS()
	id := newID("rem")
	_, err := s.store.db.ExecContext(ctx, `INSERT INTO planning_reminders
		(id, target_type, target_id, trigger_at, snoozed_until, status, origin, acknowledged_at, last_notified_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, NULL, 'pending', ?, NULL, NULL, ?, ?)`,
		id, in.TargetType, targetID, in.TriggerAt, origin, now, now)
	if err != nil {
		return Reminder{}, err
	}
	r := Reminder{
		ID:         id,
		TargetType: in.TargetType,
		TargetID:   targetID,
		TriggerAt:  in.TriggerAt,
		Status:     ReminderStatusPending,
		Origin:     origin,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.emitChanged("reminder", "created", r.ID, "")
	return r, nil
}

func (s *Service) UpdateReminder(ctx context.Context, in UpdateReminderInput) (Reminder, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Reminder{}, fmt.Errorf("%w: reminder id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Reminder{}, err
	}
	defer tx.Rollback()

	cur, err := scanReminderRow(tx.QueryRowContext(ctx, `SELECT id, target_type, target_id, trigger_at, snoozed_until,
		status, origin, acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, ErrNotFound
	}
	if err != nil {
		return Reminder{}, err
	}
	if in.TriggerAt.Set && in.TriggerAt.Value != nil {
		if *in.TriggerAt.Value <= 0 {
			return Reminder{}, fmt.Errorf("%w: triggerAt must be > 0", ErrInvalid)
		}
		cur.TriggerAt = *in.TriggerAt.Value
		cur.SnoozedUntil = nil
		cur.Status = ReminderStatusPending
		cur.AcknowledgedAt = nil
		cur.LastNotifiedAt = nil
	}
	cur.UpdatedAt = nextMonotonic(s.NowMS(), cur.UpdatedAt)
	if _, err := tx.ExecContext(ctx, `UPDATE planning_reminders
		SET trigger_at=?, snoozed_until=?, status=?, acknowledged_at=?, last_notified_at=?, updated_at=?
		WHERE id=?`,
		cur.TriggerAt, cur.SnoozedUntil, cur.Status, cur.AcknowledgedAt, cur.LastNotifiedAt, cur.UpdatedAt, id); err != nil {
		return Reminder{}, err
	}
	if err := tx.Commit(); err != nil {
		return Reminder{}, err
	}
	s.emitChanged("reminder", "updated", cur.ID, "")
	return cur, nil
}

func (s *Service) AcknowledgeReminder(ctx context.Context, id string) (Reminder, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Reminder{}, fmt.Errorf("%w: reminder id is required", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Reminder{}, err
	}
	defer tx.Rollback()

	cur, err := scanReminderRow(tx.QueryRowContext(ctx, `SELECT id, target_type, target_id, trigger_at, snoozed_until,
		status, origin, acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, ErrNotFound
	}
	if err != nil {
		return Reminder{}, err
	}
	now := s.NowMS()
	cur.Status = ReminderStatusAcknowledged
	cur.AcknowledgedAt = &now
	cur.SnoozedUntil = nil
	cur.UpdatedAt = nextMonotonic(now, cur.UpdatedAt)
	if _, err := tx.ExecContext(ctx, `UPDATE planning_reminders
		SET status='acknowledged', acknowledged_at=?, snoozed_until=NULL, updated_at=? WHERE id=?`,
		now, cur.UpdatedAt, id); err != nil {
		return Reminder{}, err
	}
	if err := tx.Commit(); err != nil {
		return Reminder{}, err
	}
	s.emitChanged("reminder", "acknowledged", cur.ID, "")
	return cur, nil
}

func (s *Service) SnoozeReminder(ctx context.Context, id string, minutes int) (Reminder, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Reminder{}, fmt.Errorf("%w: reminder id is required", ErrInvalid)
	}
	if minutes <= 0 || minutes > 60*24*30 {
		return Reminder{}, fmt.Errorf("%w: snooze minutes must be between 1 and 43200", ErrInvalid)
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Reminder{}, err
	}
	defer tx.Rollback()

	cur, err := scanReminderRow(tx.QueryRowContext(ctx, `SELECT id, target_type, target_id, trigger_at, snoozed_until,
		status, origin, acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, ErrNotFound
	}
	if err != nil {
		return Reminder{}, err
	}
	now := s.NowMS()
	until := now + int64(minutes)*60_000
	cur.SnoozedUntil = &until
	cur.Status = ReminderStatusPending
	cur.AcknowledgedAt = nil
	cur.UpdatedAt = nextMonotonic(now, cur.UpdatedAt)
	if _, err := tx.ExecContext(ctx, `UPDATE planning_reminders
		SET snoozed_until=?, status='pending', acknowledged_at=NULL, updated_at=? WHERE id=?`,
		until, cur.UpdatedAt, id); err != nil {
		return Reminder{}, err
	}
	if err := tx.Commit(); err != nil {
		return Reminder{}, err
	}
	s.emitChanged("reminder", "snoozed", cur.ID, "")
	return cur, nil
}

func (s *Service) DeleteReminder(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: reminder id is required", ErrInvalid)
	}
	res, err := s.store.db.ExecContext(ctx, "DELETE FROM planning_reminders WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.emitChanged("reminder", "deleted", id, "")
	return nil
}

// DueReminder pairs a claimed reminder with resolved target display metadata.
type DueReminder struct {
	Reminder       Reminder
	TargetTitle    string
	TargetStartAt  int64
	SuppressNotify bool // true when bound to enabled Apple Reminders managed sync
}

// ClaimDueReminders atomically marks due pending reminders as delivered and returns them.
func (s *Service) ClaimDueReminders(ctx context.Context, nowMS int64) ([]DueReminder, error) {
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id, target_type, target_id, trigger_at, snoozed_until,
		status, origin, acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders
		WHERE status = 'pending' AND COALESCE(snoozed_until, trigger_at) <= ?
		ORDER BY COALESCE(snoozed_until, trigger_at) ASC`, nowMS)
	if err != nil {
		return nil, err
	}
	var pending []Reminder
	for rows.Next() {
		r, err := scanReminder(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		pending = append(pending, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, nil
	}

	var out []DueReminder
	for _, r := range pending {
		nextUpdated := nextMonotonic(nowMS, r.UpdatedAt)
		if _, err := tx.ExecContext(ctx, `UPDATE planning_reminders
			SET status='delivered', last_notified_at=?, updated_at=? WHERE id=?`,
			nowMS, nextUpdated, r.ID); err != nil {
			return nil, err
		}
		r.Status = ReminderStatusDelivered
		r.LastNotifiedAt = &nowMS
		r.UpdatedAt = nextUpdated

		due := DueReminder{Reminder: r}
		switch r.TargetType {
		case TargetTodo:
			var title string
			if err := tx.QueryRowContext(ctx, "SELECT title FROM todos WHERE id=?", r.TargetID).Scan(&title); err == nil {
				due.TargetTitle = title
			}
			if r.Origin == ReminderOriginTodoDueAt {
				var bound int
				_ = tx.QueryRowContext(ctx, `SELECT 1 FROM planning_sync_bindings b
					JOIN planning_sync_profiles p ON p.id = b.profile_id
					WHERE p.kind = 'reminder' AND p.enabled = 1
					  AND b.local_type = 'todo' AND b.local_id = ? LIMIT 1`, r.TargetID).Scan(&bound)
				if bound == 1 {
					due.SuppressNotify = true
				}
			}
		case TargetCalendarEvent:
			var title string
			var startAt int64
			if err := tx.QueryRowContext(ctx, "SELECT title, start_at FROM calendar_events WHERE id=?", r.TargetID).Scan(&title, &startAt); err == nil {
				due.TargetTitle = title
				due.TargetStartAt = startAt
			}
		}
		out = append(out, due)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Session Links (START_TODO_AGENT & Agent touch)
// ---------------------------------------------------------------------------

func (s *Service) TouchTodoSession(ctx context.Context, todoID, sessionID string) error {
	todoID = strings.TrimSpace(todoID)
	sessionID = strings.TrimSpace(sessionID)
	if todoID == "" || sessionID == "" {
		return nil
	}
	now := s.NowMS()
	_, err := s.store.db.ExecContext(ctx, `INSERT INTO todo_session_links (todo_id, session_id, first_touched_at, last_touched_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(todo_id, session_id) DO UPDATE SET last_touched_at = excluded.last_touched_at`,
		todoID, sessionID, now, now)
	return err
}

func (s *Service) ListTodoSessionLinks(ctx context.Context, todoID string) ([]SessionLink, error) {
	rows, err := s.store.reader.QueryContext(ctx,
		"SELECT todo_id, session_id, first_touched_at, last_touched_at FROM todo_session_links WHERE todo_id=? ORDER BY last_touched_at DESC",
		todoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionLink
	for rows.Next() {
		var l SessionLink
		if err := rows.Scan(&l.TodoID, &l.SessionID, &l.FirstTouchedAt, &l.LastTouchedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Hydration & internal helpers
// ---------------------------------------------------------------------------

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTodo(r rowScanner) (Todo, error) {
	var td Todo
	var dueAt, completedAt sql.NullInt64
	var groupID, nativeConn sql.NullString
	err := r.Scan(&td.ID, &td.Title, &td.Notes, &td.Status, &td.Priority, &dueAt, &groupID,
		&td.WorkspaceID, &nativeConn, &td.CreatedAt, &td.UpdatedAt, &completedAt)
	if err != nil {
		return Todo{}, err
	}
	if dueAt.Valid {
		v := dueAt.Int64
		td.DueAt = &v
	}
	if groupID.Valid {
		v := groupID.String
		td.GroupID = &v
	}
	if nativeConn.Valid {
		v := nativeConn.String
		td.NativeConnectionID = &v
	}
	if completedAt.Valid {
		v := completedAt.Int64
		td.CompletedAt = &v
	}
	return td, nil
}

func scanTodoRow(r *sql.Row) (Todo, error) { return scanTodo(r) }

func scanEvent(r rowScanner) (CalendarEvent, error) {
	var ev CalendarEvent
	var endAt sql.NullInt64
	var allDay int
	var groupID, todoID, nativeConn sql.NullString
	err := r.Scan(&ev.ID, &ev.Title, &ev.Notes, &ev.StartAt, &endAt, &allDay, &groupID,
		&ev.WorkspaceID, &todoID, &nativeConn, &ev.CreatedAt, &ev.UpdatedAt)
	if err != nil {
		return CalendarEvent{}, err
	}
	ev.AllDay = allDay != 0
	if endAt.Valid {
		v := endAt.Int64
		ev.EndAt = &v
	}
	if groupID.Valid {
		v := groupID.String
		ev.CalendarGroupID = &v
	}
	if todoID.Valid {
		v := todoID.String
		ev.TodoID = &v
	}
	if nativeConn.Valid {
		v := nativeConn.String
		ev.NativeConnectionID = &v
	}
	return ev, nil
}

func scanEventRow(r *sql.Row) (CalendarEvent, error) { return scanEvent(r) }

func scanReminder(r rowScanner) (Reminder, error) {
	var rem Reminder
	var snoozed, acked, lastNotified sql.NullInt64
	err := r.Scan(&rem.ID, &rem.TargetType, &rem.TargetID, &rem.TriggerAt, &snoozed,
		&rem.Status, &rem.Origin, &acked, &lastNotified, &rem.CreatedAt, &rem.UpdatedAt)
	if err != nil {
		return Reminder{}, err
	}
	if snoozed.Valid {
		v := snoozed.Int64
		rem.SnoozedUntil = &v
	}
	if acked.Valid {
		v := acked.Int64
		rem.AcknowledgedAt = &v
	}
	if lastNotified.Valid {
		v := lastNotified.Int64
		rem.LastNotifiedAt = &v
	}
	return rem, nil
}

func scanReminderRow(r *sql.Row) (Reminder, error) { return scanReminder(r) }

func (s *Service) hydrateTodos(ctx context.Context, db *sql.DB, todos []Todo) ([]Todo, error) {
	if len(todos) == 0 {
		return todos, nil
	}
	ids := make([]string, len(todos))
	connIDs := make([]string, 0)
	for i, td := range todos {
		ids[i] = td.ID
		if td.NativeConnectionID != nil && *td.NativeConnectionID != "" {
			connIDs = append(connIDs, *td.NativeConnectionID)
		}
	}

	tagsByTodo, err := fetchTagsForItems(ctx, db, "todo_tags", "todo_id", ids)
	if err != nil {
		return nil, err
	}
	remsByTodo, err := fetchRemindersForItems(ctx, db, TargetTodo, ids)
	if err != nil {
		return nil, err
	}
	linksByTodo, err := fetchSessionLinks(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	origins, err := fetchNativeOrigins(ctx, db, connIDs)
	if err != nil {
		return nil, err
	}

	for i := range todos {
		id := todos[i].ID
		todos[i].Tags = tagsByTodo[id]
		todos[i].Reminders = remsByTodo[id]
		todos[i].SessionLinks = linksByTodo[id]
		if todos[i].NativeConnectionID != nil {
			if orig, ok := origins[*todos[i].NativeConnectionID]; ok {
				o := orig
				todos[i].NativeOrigin = &o
			}
		}
	}
	return todos, nil
}

func (s *Service) hydrateEvents(ctx context.Context, db *sql.DB, events []CalendarEvent) ([]CalendarEvent, error) {
	if len(events) == 0 {
		return events, nil
	}
	ids := make([]string, len(events))
	connIDs := make([]string, 0)
	for i, ev := range events {
		ids[i] = ev.ID
		if ev.NativeConnectionID != nil && *ev.NativeConnectionID != "" {
			connIDs = append(connIDs, *ev.NativeConnectionID)
		}
	}
	tagsByEvent, err := fetchTagsForItems(ctx, db, "calendar_event_tags", "event_id", ids)
	if err != nil {
		return nil, err
	}
	remsByEvent, err := fetchRemindersForItems(ctx, db, TargetCalendarEvent, ids)
	if err != nil {
		return nil, err
	}
	origins, err := fetchNativeOrigins(ctx, db, connIDs)
	if err != nil {
		return nil, err
	}
	for i := range events {
		id := events[i].ID
		events[i].Tags = tagsByEvent[id]
		events[i].Reminders = remsByEvent[id]
		if events[i].NativeConnectionID != nil {
			if orig, ok := origins[*events[i].NativeConnectionID]; ok {
				o := orig
				events[i].NativeOrigin = &o
			}
		}
	}
	return events, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

func toAnySlice(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func fetchTagsForItems(ctx context.Context, db *sql.DB, joinTable, fkCol string, ids []string) (map[string][]Tag, error) {
	res := make(map[string][]Tag, len(ids))
	if len(ids) == 0 {
		return res, nil
	}
	q := fmt.Sprintf(`SELECT jt.%s, t.id, t.name, t.color, t.created_at, t.updated_at
		FROM %s jt JOIN tags t ON t.id = jt.tag_id
		WHERE jt.%s IN (%s) ORDER BY t.name ASC`, fkCol, joinTable, fkCol, placeholders(len(ids)))
	rows, err := db.QueryContext(ctx, q, toAnySlice(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner string
		var t Tag
		if err := rows.Scan(&owner, &t.ID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		res[owner] = append(res[owner], t)
	}
	return res, rows.Err()
}

func fetchRemindersForItems(ctx context.Context, db *sql.DB, targetType string, ids []string) (map[string][]Reminder, error) {
	res := make(map[string][]Reminder, len(ids))
	if len(ids) == 0 {
		return res, nil
	}
	args := append([]any{targetType}, toAnySlice(ids)...)
	q := fmt.Sprintf(`SELECT id, target_type, target_id, trigger_at, snoozed_until, status, origin,
		acknowledged_at, last_notified_at, created_at, updated_at
		FROM planning_reminders
		WHERE target_type = ? AND target_id IN (%s)
		ORDER BY COALESCE(snoozed_until, trigger_at) ASC`, placeholders(len(ids)))
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanReminder(rows)
		if err != nil {
			return nil, err
		}
		res[r.TargetID] = append(res[r.TargetID], r)
	}
	return res, rows.Err()
}

func fetchSessionLinks(ctx context.Context, db *sql.DB, ids []string) (map[string][]SessionLink, error) {
	res := make(map[string][]SessionLink, len(ids))
	if len(ids) == 0 {
		return res, nil
	}
	q := fmt.Sprintf(`SELECT todo_id, session_id, first_touched_at, last_touched_at
		FROM todo_session_links WHERE todo_id IN (%s) ORDER BY last_touched_at DESC`, placeholders(len(ids)))
	rows, err := db.QueryContext(ctx, q, toAnySlice(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l SessionLink
		if err := rows.Scan(&l.TodoID, &l.SessionID, &l.FirstTouchedAt, &l.LastTouchedAt); err != nil {
			return nil, err
		}
		res[l.TodoID] = append(res[l.TodoID], l)
	}
	return res, rows.Err()
}

func fetchNativeOrigins(ctx context.Context, db *sql.DB, connIDs []string) (map[string]NativeOrigin, error) {
	res := make(map[string]NativeOrigin, len(connIDs))
	if len(connIDs) == 0 {
		return res, nil
	}
	q := fmt.Sprintf(`SELECT id, kind, target_id, target_name, writable
		FROM planning_native_connections WHERE id IN (%s)`, placeholders(len(connIDs)))
	rows, err := db.QueryContext(ctx, q, toAnySlice(connIDs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o NativeOrigin
		var writable int
		if err := rows.Scan(&o.ConnectionID, &o.Kind, &o.TargetID, &o.TargetName, &writable); err != nil {
			return nil, err
		}
		o.Writable = writable != 0
		res[o.ConnectionID] = o
	}
	return res, rows.Err()
}

func setTodoTagsTx(ctx context.Context, tx *sql.Tx, todoID string, tagIDs []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM todo_tags WHERE todo_id=?", todoID); err != nil {
		return err
	}
	for _, tid := range tagIDs {
		tid = strings.TrimSpace(tid)
		if tid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO todo_tags (todo_id, tag_id) VALUES (?, ?)", todoID, tid); err != nil {
			return err
		}
	}
	return nil
}

func setEventTagsTx(ctx context.Context, tx *sql.Tx, eventID string, tagIDs []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM calendar_event_tags WHERE event_id=?", eventID); err != nil {
		return err
	}
	for _, tid := range tagIDs {
		tid = strings.TrimSpace(tid)
		if tid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO calendar_event_tags (event_id, tag_id) VALUES (?, ?)", eventID, tid); err != nil {
			return err
		}
	}
	return nil
}

// syncTodoDueReminderTx maintains the automatic todo_due_at reminder state machine.
func syncTodoDueReminderTx(ctx context.Context, tx *sql.Tx, todoID, status string, dueAt *int64, nowMS int64) error {
	if dueAt == nil {
		_, err := tx.ExecContext(ctx,
			"DELETE FROM planning_reminders WHERE target_type='todo' AND target_id=? AND origin='todo_due_at'", todoID)
		return err
	}
	if status == TodoStatusCompleted {
		_, err := tx.ExecContext(ctx, `UPDATE planning_reminders
			SET status='acknowledged', acknowledged_at=?, snoozed_until=NULL, updated_at=?
			WHERE target_type='todo' AND target_id=? AND origin='todo_due_at' AND status!='acknowledged'`,
			nowMS, nowMS, todoID)
		return err
	}
	var existingID string
	err := tx.QueryRowContext(ctx,
		"SELECT id FROM planning_reminders WHERE target_type='todo' AND target_id=? AND origin='todo_due_at' LIMIT 1",
		todoID).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO planning_reminders
			(id, target_type, target_id, trigger_at, snoozed_until, status, origin, acknowledged_at, last_notified_at, created_at, updated_at)
			VALUES (?, 'todo', ?, ?, NULL, 'pending', 'todo_due_at', NULL, NULL, ?, ?)`,
			newID("rem"), todoID, *dueAt, nowMS, nowMS)
		return err
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE planning_reminders
		SET trigger_at=?, snoozed_until=NULL, status='pending', acknowledged_at=NULL, last_notified_at=NULL, updated_at=?
		WHERE id=?`, *dueAt, nowMS, existingID)
	return err
}

func enqueueTodoSyncTx(ctx context.Context, tx *sql.Tx, todoID string, nativeConnID *string, op string, rev int64) error {
	if nativeConnID != nil && *nativeConnID != "" {
		var writable, enabled int
		if err := tx.QueryRowContext(ctx, "SELECT writable, enabled FROM planning_native_connections WHERE id=?", *nativeConnID).
			Scan(&writable, &enabled); err == nil && writable != 0 && enabled != 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO planning_native_outbox
				(connection_id, local_type, local_id, op, revision, attempts, next_retry_at, last_error, created_at, updated_at)
				VALUES (?, 'todo', ?, ?, ?, 0, 0, '', ?, ?)`,
				*nativeConnID, todoID, op, rev, rev, rev)
			return err
		}
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM planning_sync_profiles WHERE kind='reminder' AND enabled=1")
	if err != nil {
		return err
	}
	var profileIDs []string
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			rows.Close()
			return err
		}
		profileIDs = append(profileIDs, pid)
	}
	rows.Close()
	for _, pid := range profileIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO planning_sync_outbox
			(profile_id, local_type, local_id, op, revision, attempts, next_retry_at, last_error, created_at, updated_at)
			VALUES (?, 'todo', ?, ?, ?, 0, 0, '', ?, ?)`,
			pid, todoID, op, rev, rev, rev); err != nil {
			return err
		}
	}
	return nil
}

func enqueueEventSyncTx(ctx context.Context, tx *sql.Tx, eventID string, nativeConnID *string, op string, rev int64) error {
	if nativeConnID != nil && *nativeConnID != "" {
		var writable, enabled int
		if err := tx.QueryRowContext(ctx, "SELECT writable, enabled FROM planning_native_connections WHERE id=?", *nativeConnID).
			Scan(&writable, &enabled); err == nil && writable != 0 && enabled != 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO planning_native_outbox
				(connection_id, local_type, local_id, op, revision, attempts, next_retry_at, last_error, created_at, updated_at)
				VALUES (?, 'calendar_event', ?, ?, ?, 0, 0, '', ?, ?)`,
				*nativeConnID, eventID, op, rev, rev, rev)
			return err
		}
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM planning_sync_profiles WHERE kind='calendar' AND enabled=1")
	if err != nil {
		return err
	}
	var profileIDs []string
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			rows.Close()
			return err
		}
		profileIDs = append(profileIDs, pid)
	}
	rows.Close()
	for _, pid := range profileIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO planning_sync_outbox
			(profile_id, local_type, local_id, op, revision, attempts, next_retry_at, last_error, created_at, updated_at)
			VALUES (?, 'calendar_event', ?, ?, ?, 0, 0, '', ?, ?)`,
			pid, eventID, op, rev, rev, rev); err != nil {
			return err
		}
	}
	return nil
}

func normalizePriority(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case PriorityLow:
		return PriorityLow
	case PriorityHigh:
		return PriorityHigh
	default:
		return PriorityMedium
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
