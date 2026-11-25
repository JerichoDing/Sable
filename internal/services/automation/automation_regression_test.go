package automation

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestInvalidSchedulesAreNotPersisted(t *testing.T) {
	for _, task := range []Task{
		{Sched: Interval, Minutes: 5, ActiveStart: "09:00"},
		{Sched: Interval, Minutes: 5, ActiveStart: "09:00", ActiveEnd: "09:00"},
		{Sched: Interval, Minutes: 5, ActiveStart: "09:00", ActiveEnd: "17:00junk"},
		{Sched: Interval, Minutes: 0},
		{Sched: Daily, At: "25:10"},
		{Sched: Weekly, At: "09:00", DayOfWeek: 7},
		{Sched: Monthly, At: "09:00", DayOfMonth: 0},
		{Sched: Once, At: "2026-02-30 09:00"},
	} {
		s := testStore(t)
		if err := s.Upsert(task); err == nil {
			t.Fatalf("invalid schedule accepted: %+v", task)
		}
		if len(s.tasks) != 0 {
			t.Fatal("failed task entered memory")
		}
		if _, err := os.Stat(s.path); !os.IsNotExist(err) {
			t.Fatal("invalid schedule wrote file")
		}
	}
}

func TestAutomationSaveFailuresRollBack(t *testing.T) {
	for _, operation := range []string{"create", "update", "delete", "pause", "resume", "record"} {
		t.Run(operation, func(t *testing.T) {
			s := testStore(t)
			initial := Task{ID: "existing", Name: "original", Sched: Interval, Minutes: 10, Enabled: operation != "resume"}
			if err := s.Upsert(initial); err != nil {
				t.Fatal(err)
			}
			before := *s.tasks[initial.ID]
			s.path = filepath.Join(t.TempDir(), "directory")
			if err := os.Mkdir(s.path, 0700); err != nil {
				t.Fatal(err)
			}
			var err error
			switch operation {
			case "create":
				err = s.Upsert(Task{ID: "new", Sched: Daily, At: "09:00"})
			case "update":
				initial.Name = "changed"
				err = s.Upsert(initial)
			case "delete":
				err = s.Delete(initial.ID)
			case "pause":
				err = s.Pause(initial.ID)
			case "resume":
				err = s.Resume(initial.ID)
			case "record":
				err = s.UpdateRun(initial.ID, time.Now(), nil)
			}
			if err == nil {
				t.Fatal("expected persistence error")
			}
			if len(s.tasks) != 1 || !reflect.DeepEqual(*s.tasks[initial.ID], before) {
				t.Fatalf("failed save changed memory: %+v", s.tasks)
			}
		})
	}
}

func TestCombinedScheduleRestrictions(t *testing.T) {
	now := time.Date(2026, 11, 13, 16, 50, 0, 0, time.UTC) // Friday.
	task := Task{Sched: Interval, Minutes: 30, ActiveStart: "09:00", ActiveEnd: "17:00", Weekdays: []int{1, 2, 3, 4, 5}}
	want := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	if got := nextTrigger(task, now); !got.Equal(want) {
		t.Fatalf("weekday advance escaped active window: %v", got)
	}
	now = time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	task = Task{Sched: Monthly, At: "09:00", DayOfMonth: 31}
	want = time.Date(2027, 2, 28, 9, 0, 0, 0, time.UTC)
	if got := nextTrigger(task, now); !got.Equal(want) {
		t.Fatalf("month-end skipped February: %v", got)
	}
}

func TestAutomationDoesNotOverwriteUnreadableStore(t *testing.T) {
	s := testStore(t)
	if err := os.WriteFile(s.path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert(Task{Sched: Interval, Minutes: 5}); err == nil {
		t.Fatal("unreadable file accepted for write")
	}
	data, _ := os.ReadFile(s.path)
	if string(data) != "{broken" {
		t.Fatal("corrupt store overwritten")
	}
}

func TestAutomationFailedCommitRestoresPreviousTask(t *testing.T) {
	s := testStore(t)
	original := Task{ID: "existing", Sched: Interval, Minutes: 15, Name: "original"}
	s.tasks[original.ID] = &original
	s.path = t.TempDir() // Rename of a temporary file over a directory must fail.
	changed := original
	changed.Name = "changed"
	if err := s.saveTaskLocked(changed); err == nil {
		t.Fatal("expected commit failure")
	}
	if got := *s.tasks[original.ID]; !reflect.DeepEqual(got, original) {
		t.Fatalf("failed commit changed task: %+v", got)
	}
	if err := s.saveTaskLocked(Task{ID: "new", Sched: Interval, Minutes: 5}); err == nil {
		t.Fatal("expected create commit failure")
	}
	if len(s.tasks) != 1 {
		t.Fatal("failed commit left ghost task")
	}
}
