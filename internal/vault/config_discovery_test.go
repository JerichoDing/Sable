package vault

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConfigStore_PersistenceIdentityAndNavigation(t *testing.T) {
	dataDir := t.TempDir()
	vaultA := t.TempDir()
	vaultB := t.TempDir()

	store, err := NewConfigStore(dataDir)
	if err != nil {
		t.Fatalf("NewConfigStore: %v", err)
	}

	// Initially unconfigured.
	cfg, err := store.LoadConfig()
	if err != nil || cfg != nil {
		t.Fatalf("LoadConfig initially = (%+v, %v), want (nil, nil)", cfg, err)
	}
	if _, err := store.Identity(); !errors.Is(err, ErrVaultNotConfigured) {
		t.Fatalf("Identity initially = %v, want ErrVaultNotConfigured", err)
	}

	// Save Vault A (default AllowAgentWrites must be false).
	savedA, idA, err := store.SaveConfig(VaultConfig{
		RootPath:    vaultA,
		DisplayName: "Personal",
		InboxPath:   "Inbox",
	})
	if err != nil {
		t.Fatalf("SaveConfig A: %v", err)
	}
	if savedA.AllowAgentWrites {
		t.Fatalf("AllowAgentWrites defaulted to true, want false")
	}
	if savedA.ConfiguredAt <= 0 || idA.ConfiguredAt != savedA.ConfiguredAt {
		t.Fatalf("unexpected ConfiguredAt: cfg=%d id=%d", savedA.ConfiguredAt, idA.ConfiguredAt)
	}

	// Verify 0600 permissions on vault.json (Unix).
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dataDir, "vault.json"))
		if err != nil {
			t.Fatalf("stat vault.json: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("vault.json perm = %o, want 600", perm)
		}
	}

	// AssertIdentity succeeds for current generation.
	if err := store.AssertIdentity(idA); err != nil {
		t.Fatalf("AssertIdentity(idA): %v", err)
	}

	// Re-saving same vault bumps ConfiguredAt monotonically; old idA must now be rejected.
	savedA2, idA2, err := store.SaveConfig(VaultConfig{
		RootPath:         vaultA,
		DisplayName:      "Personal",
		AllowAgentWrites: true,
	})
	if err != nil {
		t.Fatalf("SaveConfig A2: %v", err)
	}
	if savedA2.ConfiguredAt <= savedA.ConfiguredAt {
		t.Fatalf("ConfiguredAt not monotonic: %d <= %d", savedA2.ConfiguredAt, savedA.ConfiguredAt)
	}
	if err := store.AssertIdentity(idA); !errors.Is(err, ErrStaleIdentity) {
		t.Fatalf("AssertIdentity(stale idA) = %v, want ErrStaleIdentity", err)
	}
	if err := store.AssertIdentity(idA2); err != nil {
		t.Fatalf("AssertIdentity(idA2): %v", err)
	}

	// Switch to Vault B; idA2 must now fail AssertIdentity.
	_, idB, err := store.SaveConfig(VaultConfig{
		RootPath:    vaultB,
		DisplayName: "Work",
	})
	if err != nil {
		t.Fatalf("SaveConfig B: %v", err)
	}
	if idB.VaultID == idA2.VaultID {
		t.Fatalf("expected distinct VaultIDs for distinct directories")
	}
	if err := store.AssertIdentity(idA2); !errors.Is(err, ErrStaleIdentity) {
		t.Fatalf("AssertIdentity(idA2 after switch) = %v, want ErrStaleIdentity", err)
	}

	// Navigation state is bucketed per vaultId.
	if err := store.SaveNavigation(idA.VaultID, NavigationState{
		ExpandedDirs:   []string{"Projects", "Daily"},
		ActiveNotePath: "Daily/2026-11-25.md",
		ActiveKind:     "file",
		ScrollOffset:   128.5,
	}); err != nil {
		t.Fatalf("SaveNavigation A: %v", err)
	}
	if err := store.SaveNavigation(idB.VaultID, NavigationState{
		ExpandedDirs:   []string{"Specs"},
		ActiveNotePath: "Specs/overview.md",
	}); err != nil {
		t.Fatalf("SaveNavigation B: %v", err)
	}

	navA, err := store.LoadNavigation(idA.VaultID)
	if err != nil {
		t.Fatalf("LoadNavigation A: %v", err)
	}
	if navA.ActiveNotePath != "Daily/2026-11-25.md" || len(navA.ExpandedDirs) != 2 {
		t.Fatalf("unexpected navA: %+v", navA)
	}
	navB, err := store.LoadNavigation(idB.VaultID)
	if err != nil {
		t.Fatalf("LoadNavigation B: %v", err)
	}
	if navB.ActiveNotePath != "Specs/overview.md" {
		t.Fatalf("unexpected navB: %+v", navB)
	}

	// ClearConfig resets active config.
	if err := store.ClearConfig(); err != nil {
		t.Fatalf("ClearConfig: %v", err)
	}
	if err := store.AssertIdentity(idB); !errors.Is(err, ErrVaultNotConfigured) {
		t.Fatalf("AssertIdentity after ClearConfig = %v, want ErrVaultNotConfigured", err)
	}
}

func TestObsidianConfigPath_CrossPlatform(t *testing.T) {
	darwinPath, err := ObsidianConfigPath(DiscoveryOptions{
		GOOS:    "darwin",
		HomeDir: "/Users/alice",
	})
	if err != nil {
		t.Fatalf("darwin ObsidianConfigPath: %v", err)
	}
	if darwinPath != filepath.Join("/Users/alice", "Library", "Application Support", "obsidian", "obsidian.json") {
		t.Fatalf("unexpected darwin path: %q", darwinPath)
	}

	winPath, err := ObsidianConfigPath(DiscoveryOptions{
		GOOS: "windows",
		EnvLookup: func(k string) string {
			if k == "APPDATA" {
				return `C:\Users\alice\AppData\Roaming`
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("windows ObsidianConfigPath: %v", err)
	}
	if filepath.Base(winPath) != "obsidian.json" {
		t.Fatalf("unexpected windows path: %q", winPath)
	}

	linuxPath, err := ObsidianConfigPath(DiscoveryOptions{
		GOOS:    "linux",
		HomeDir: "/home/alice",
		EnvLookup: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return "/home/alice/.xdg"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("linux ObsidianConfigPath: %v", err)
	}
	if linuxPath != filepath.Join("/home/alice/.xdg", "obsidian", "obsidian.json") {
		t.Fatalf("unexpected linux path: %q", linuxPath)
	}
}

func TestDiscoverAndAuthorizeCandidates(t *testing.T) {
	dataDir := t.TempDir()
	obsidianRoot1 := t.TempDir()
	obsidianRoot2 := t.TempDir()
	unauthorizedDir := t.TempDir()

	// Add .obsidian marker to root1 only.
	if err := os.MkdirAll(filepath.Join(obsidianRoot1, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink directory should be ignored by discovery.
	var symlinkPath string
	if runtime.GOOS != "windows" {
		symlinkPath = filepath.Join(t.TempDir(), "sym-vault")
		if err := os.Symlink(obsidianRoot1, symlinkPath); err != nil {
			t.Fatal(err)
		}
	}

	reg := map[string]any{
		"vaults": map[string]any{
			"v1": map[string]any{"path": obsidianRoot1, "ts": 2000, "open": true},
			"v2": map[string]any{"path": obsidianRoot2, "ts": 1000, "open": false},
			// Duplicate entry for obsidianRoot1 should be deduplicated.
			"v1-dup": map[string]any{"path": obsidianRoot1, "ts": 1500, "open": false},
			// Missing directory should be skipped.
			"v-missing": map[string]any{"path": filepath.Join(t.TempDir(), "does-not-exist"), "ts": 3000},
		},
	}
	if symlinkPath != "" {
		reg["vaults"].(map[string]any)["v-sym"] = map[string]any{"path": symlinkPath, "ts": 4000}
	}

	obsidianJSON := filepath.Join(t.TempDir(), "obsidian.json")
	raw, _ := json.Marshal(reg)
	if err := os.WriteFile(obsidianJSON, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	opts := DiscoveryOptions{
		DataDir:          dataDir,
		ObsidianJSONPath: obsidianJSON,
	}

	candidates, err := DiscoverCandidates(opts)
	if err != nil {
		t.Fatalf("DiscoverCandidates: %v", err)
	}
	// Expect 3 candidates: obsidianRoot1, obsidianRoot2, and managed <dataDir>/vault.
	if len(candidates) != 3 {
		t.Fatalf("got %d candidates (%+v), want 3", len(candidates), candidates)
	}

	canon1, _ := CanonicalRoot(obsidianRoot1)
	if candidates[0].RootPath != canon1 || !candidates[0].HasObsidian || !candidates[0].IsOpen {
		t.Fatalf("expected open Obsidian vault first, got %+v", candidates[0])
	}

	var foundManaged bool
	for _, c := range candidates {
		if c.Source == CandidateSourceManaged {
			foundManaged = true
		}
	}
	if !foundManaged {
		t.Fatalf("managed default vault missing from candidates: %+v", candidates)
	}

	// AuthorizeCandidate accepts discovered Obsidian vault and managed vault.
	auth1, err := AuthorizeCandidate(obsidianRoot1, opts)
	if err != nil || auth1 == nil {
		t.Fatalf("AuthorizeCandidate(obsidianRoot1) = (%+v, %v), want ok", auth1, err)
	}
	authManaged, err := AuthorizeCandidate(ManagedVaultPath(dataDir), opts)
	if err != nil || authManaged == nil || authManaged.Source != CandidateSourceManaged {
		t.Fatalf("AuthorizeCandidate(managed) = (%+v, %v), want managed", authManaged, err)
	}

	// AuthorizeCandidate rejects arbitrary directory not in discovery.
	if _, err := AuthorizeCandidate(unauthorizedDir, opts); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AuthorizeCandidate(unauthorized) = %v, want ErrPermissionDenied", err)
	}
}
