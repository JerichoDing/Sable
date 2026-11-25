package teamcore

import (
	"errors"
	"testing"
)

func TestDelegationResultsRejectOtherOwnersAndRetriedTickets(t *testing.T) {
	var first, second DelegationResults
	one, ok := first.Start("same")
	if !ok {
		t.Fatal("failed to start first read")
	}
	two, ok := second.Start("same")
	if !ok || second.Finish(one, "other owner's text", nil) || !second.Current("same").Busy {
		t.Fatal("another owner changed this pending read")
	}
	if _, dup := second.Start("same"); dup {
		t.Fatal("duplicate read accepted")
	}
	if !second.Finish(two, "", errors.New("read failed")) || second.Current("same").Loaded {
		t.Fatal("failed read was cached as a success")
	}
	retry, ok := second.Start("same")
	if !ok || second.Current("same").Err != "" || second.Finish(two, "late", nil) {
		t.Fatal("late completion clobbered a retry")
	}
	if !second.Finish(retry, "", nil) || !second.Current("same").Loaded || second.Text("same") != "（无输出）" {
		t.Fatal("successful empty text is still loading")
	}
	if _, fetch := second.Start("same"); fetch {
		t.Fatal("reread successful empty output")
	}
}

func TestDelegationResultsExpandOneRowWithoutDiscardingOthers(t *testing.T) {
	var rows DelegationResults
	if !rows.Toggle("a") || !rows.IsExpanded("a") {
		t.Fatal("first row did not open")
	}
	one, _ := rows.Start("a")
	if !rows.Toggle("b") || rows.IsExpanded("a") {
		t.Fatal("both rows stayed expanded")
	}
	two, _ := rows.Start("b")
	if !rows.Finish(one, "a text", nil) || !rows.Current("b").Busy {
		t.Fatal("finishing the hidden row unlocked the visible row")
	}
	if !rows.Finish(two, "b text", nil) || rows.Toggle("b") || rows.IsExpanded("b") {
		t.Fatal("expanded row did not collapse")
	}
	if !rows.Toggle("a") || rows.Text("a") != "a text" {
		t.Fatal("reopening a row discarded its cached text")
	}
}
