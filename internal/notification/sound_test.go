package notification

import (
	"errors"
	"testing"
)

func TestCompletionPolicyAndPreview(t *testing.T) {
	var played []string
	s := New(func(kind string, volume float64) error {
		if volume < 0 || volume > 1 {
			t.Fatal("invalid gain")
		}
		played = append(played, kind)
		return nil
	})
	p := Defaults()
	for _, outcome := range []string{"succeeded", "failed", "cancelled", "interrupted", "", "retry"} {
		_ = s.Completed(outcome, p)
	}
	if len(played) != 2 || played[0] != "succeeded" || played[1] != "failed" {
		t.Fatalf("played=%v", played)
	}
	p.Success = false
	_ = s.Completed("succeeded", p)
	p.Failure = false
	_ = s.Completed("failed", p)
	p.Enabled = false
	_ = s.Completed("succeeded", p)
	if len(played) != 2 {
		t.Fatal("disabled reminder played")
	}
	_ = s.Preview("failed", p)
	if len(played) != 3 {
		t.Fatal("explicit audition should work when reminders disabled")
	}
	p = Defaults()
	p.Volume = 0
	_ = s.Completed("succeeded", p)
	if len(played) != 3 {
		t.Fatal("muted reminder played")
	}
}
func TestAudioFailureDoesNotPanicOrRetry(t *testing.T) {
	calls := 0
	s := New(func(string, float64) error { calls++; return errors.New("no device") })
	if err := s.Completed("failed", Defaults()); err == nil || calls != 1 {
		t.Fatal("device failure not isolated")
	}
}
