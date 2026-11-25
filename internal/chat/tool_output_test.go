package chat

import "testing"

func TestShellToolOutputExtractsTextBlocksAndTruncation(t *testing.T) {
	got := shellToolOutput(`{"content":[{"type":"text","text":"out\n"},{"type":"text","text":"err"}],"details":{"truncation":{"truncated":true}}}`)
	if got.Text != "out\nerr" || !got.Truncated {
		t.Fatalf("shellToolOutput = %+v", got)
	}
}

func TestShellToolOutputFallsBackForNonStandardResults(t *testing.T) {
	for _, raw := range []string{`{"output":"plain"}`, `{"content":[{"type":"image"}]}`, `not-json`} {
		if got := shellToolOutput(raw); got.Text != raw {
			t.Fatalf("shellToolOutput(%q) = %+v, want raw fallback", raw, got)
		}
	}
}

func TestShellCommandReadsPiInput(t *testing.T) {
	if got := shellCommand(`{"command":"printf hi"}`); got != "printf hi" {
		t.Fatalf("shellCommand = %q", got)
	}
	if got := shellCommand(`bad input`); got != `bad input` {
		t.Fatalf("shellCommand fallback = %q", got)
	}
}
