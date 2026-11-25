package protocol

import (
	"encoding/json"
	"testing"
)

func TestSessionRequestVaultAccessRoundTrip(t *testing.T) {
	data, err := json.Marshal(SessionRequest{
		ProjectRoot: "/tmp/project",
		Vault: &VaultAccess{
			Enabled:     true,
			ActiveRoot:  "/Users/me/Notes",
			DisplayName: "Notes",
			AllowWrites: false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got SessionRequest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Vault == nil || got.Vault.ActiveRoot != "/Users/me/Notes" || !got.Vault.Enabled || got.Vault.AllowWrites {
		t.Fatalf("vault = %+v", got.Vault)
	}
}
