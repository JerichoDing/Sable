package protocol

import (
	"encoding/json"
	"testing"
)

func TestSessionRequestVaultRootRoundTrip(t *testing.T) {
	data, err := json.Marshal(SessionRequest{ProjectRoot: "/tmp/project", VaultRoot: "/Users/me/Notes"})
	if err != nil {
		t.Fatal(err)
	}
	var got SessionRequest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.VaultRoot != "/Users/me/Notes" {
		t.Fatalf("vaultRoot = %q", got.VaultRoot)
	}
}
