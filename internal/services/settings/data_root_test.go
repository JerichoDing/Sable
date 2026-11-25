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
		restore := appenv.SetForTesting(env)
		wantRoot := filepath.Join(home, want)
		wantCfg := filepath.Join(wantRoot, "sable")
		if got := EnsureDataRoot(home); got != wantRoot {
			t.Fatalf("%s: EnsureDataRoot = %q, want %q", env, got, wantRoot)
		}
		if got := DataRoot(home); got != wantRoot {
			t.Fatalf("%s: DataRoot = %q, want %q", env, got, wantRoot)
		}
		if got := AppConfigDir(home); got != wantCfg {
			t.Fatalf("%s: AppConfigDir = %q, want %q", env, got, wantCfg)
		}
		if info, err := os.Stat(wantCfg); err != nil || !info.IsDir() {
			t.Fatalf("%s: expected config dir %q, err=%v", env, wantCfg, err)
		}
		restore()
	}
}
