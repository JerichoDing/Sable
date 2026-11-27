package settings

import (
	"os"
	"path/filepath"
	"testing"

	"sable/internal/appenv"
)

func TestDataRootIsolatedPerEnvironment(t *testing.T) {
	home := t.TempDir()
	for env, want := range map[appenv.Env]string{
		appenv.Production: ".sable",
		appenv.Dev:        ".sable-dev",
		appenv.Test:       ".sable-test",
	} {
		t.Run(string(env), func(t *testing.T) {
			t.Cleanup(appenv.SetForTesting(env))
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			wantCfg := filepath.Join(home, want, "sable")
			EnsureDataRoot(home)
			if info, err := os.Stat(wantCfg); err != nil || !info.IsDir() {
				t.Fatalf("expected config dir %q, err=%v", wantCfg, err)
			}
			store, err := Default()
			if err != nil {
				t.Fatal(err)
			}
			if got := store.path; got != filepath.Join(wantCfg, "settings.json") {
				t.Fatalf("default settings path = %q", got)
			}
		})
	}
}
