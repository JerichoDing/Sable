package chat

import (
	"testing"
	"time"
)

func TestUIWorkHeadlessAndManagedOwnership(t *testing.T) {
	ch := New("")
	completed := false
	ch.launchUIWork(func() { ch.onMain(func() { completed = true }) })
	if !completed {
		t.Fatal("standalone headless work escaped its caller")
	}

	callbacks := make(chan func(), 1)
	ch.manager = NewManager(nil, nil, func(fn func()) { callbacks <- fn })
	entered, release := make(chan struct{}), make(chan struct{})
	completed = false
	ch.launchUIWork(func() {
		close(entered)
		<-release
		ch.onMain(func() { completed = true })
	})
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("managed work did not launch")
	}
	close(release)
	select {
	case apply := <-callbacks:
		if completed {
			t.Fatal("worker mutated UI before dispatch")
		}
		apply()
		if !completed {
			t.Fatal("dispatcher did not apply result")
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not dispatch result")
	}
}
