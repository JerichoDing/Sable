package settings

import (
	"os"
	"path/filepath"
	"testing"

	"mygo-pilot/internal/appenv"
)

func TestEnsureDataRootMigratesLegacyToSable(t *testing.T) {
	t.Cleanup(appenv.SetForTesting(appenv.Production))
	home := t.TempDir()
	legacyDir := filepath.Join(home, ".mygo-pilot", "mygopilot")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacySettings := []byte(`{"defaultModel":"anthropic/claude-sonnet-4","appearance":"dark"}`)
	if err := os.WriteFile(filepath.Join(legacyDir, "settings.json"), legacySettings, 0o600); err != nil {
		t.Fatal(err)
	}
	legacyAgentDir := filepath.Join(home, ".mygo-pilot", "agent")
	if err := os.MkdirAll(legacyAgentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyAgentDir, "mcp.json"), []byte(`{"servers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	root := EnsureDataRoot(home)
	wantRoot := filepath.Join(home, ".sable")
	if root != wantRoot {
		t.Fatalf("EnsureDataRoot = %q, want %q", root, wantRoot)
	}
	if got := DataRoot(home); got != wantRoot {
		t.Fatalf("DataRoot after migration = %q, want %q", got, wantRoot)
	}
	if gotCfg := AppConfigDir(home); gotCfg != filepath.Join(wantRoot, "sable") {
		t.Fatalf("AppConfigDir after migration = %q, want %q", gotCfg, filepath.Join(wantRoot, "sable"))
	}

	// Verify migrated settings.json and agent/mcp.json exist under ~/.sable.
	migratedSettings, err := os.ReadFile(filepath.Join(wantRoot, "sable", "settings.json"))
	if err != nil {
		t.Fatalf("read migrated settings.json: %v", err)
	}
	if string(migratedSettings) != string(legacySettings) {
		t.Fatalf("migrated settings = %s, want %s", migratedSettings, legacySettings)
	}
	if _, err := os.Stat(filepath.Join(wantRoot, "agent", "mcp.json")); err != nil {
		t.Fatalf("expected migrated agent/mcp.json: %v", err)
	}
}

func TestDataRootIsolatedPerEnvironment(t *testing.T) {
	home := t.TempDir()
	// A legacy directory must never leak into dev/test data roots.
	if err := os.MkdirAll(filepath.Join(home, ".mygo-pilot", "mygopilot"), 0o700); err != nil {
		t.Fatal(err)
	}
	for env, want := range map[appenv.Env]string{
		appenv.Dev:  ".sable-dev",
		appenv.Test: ".sable-test",
	} {
		restore := appenv.SetForTesting(env)
		if got := EnsureDataRoot(home); got != filepath.Join(home, want) {
			t.Fatalf("%s: EnsureDataRoot = %q, want %q", env, got, filepath.Join(home, want))
		}
		if got := DataRoot(home); got != filepath.Join(home, want) {
			t.Fatalf("%s: DataRoot = %q", env, got)
		}
		if got := AppConfigDir(home); got != filepath.Join(home, want, "sable") {
			t.Fatalf("%s: AppConfigDir = %q", env, got)
		}
		restore()
	}
	if _, err := os.Stat(filepath.Join(home, ".sable")); !os.IsNotExist(err) {
		t.Fatalf("dev/test must not create or migrate the production root, stat err=%v", err)
	}
}

func TestFailedMigrationKeepsLegacyRootAndRetries(t *testing.T) {
	t.Cleanup(appenv.SetForTesting(appenv.Production))
	home := t.TempDir()
	legacy := filepath.Join(home, ".mygo-pilot")
	if err := os.MkdirAll(filepath.Join(legacy, "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	unreadable := filepath.Join(legacy, "agent", "models.json")
	if err := os.WriteFile(unreadable, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(unreadable); err == nil {
		f.Close()
		t.Skip("running with privileges that bypass file permissions")
	}
	if got := EnsureDataRoot(home); got != legacy {
		t.Fatalf("failed migration should keep legacy root, got %q", got)
	}
	if _, err := os.Lstat(filepath.Join(home, ".sable")); !os.IsNotExist(err) {
		t.Fatalf("partial copy must not leave ~/.sable behind, err=%v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".sable.migrating-*"))
	if len(matches) != 0 {
		t.Fatalf("temp migration dir not cleaned: %v", matches)
	}
	// Once the source becomes readable, the next launch completes the migration.
	if err := os.Chmod(unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := EnsureDataRoot(home); got != filepath.Join(home, ".sable") {
		t.Fatalf("retry should migrate, got %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".sable", "agent", "models.json")); err != nil {
		t.Fatalf("retried migration missing file: %v", err)
	}
}
