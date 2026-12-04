package appenv

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestEnvSelectsIsolatedDataDir(t *testing.T) {
	if Current() != Test {
		t.Fatalf("go test must run in the test environment, got %q", Current())
	}
	for in, want := range map[string]Env{"dev": Dev, "Development": Dev, "test": Test, "staging": Test, "prod": Production, " production ": Production, "bogus": ""} {
		if got := Parse(in); got != want {
			t.Fatalf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
	t.Setenv("SABLE_ENV", "production")
	if Current() != Test || filepath.Base(DataRoot(t.TempDir())) != ".sable-test" {
		t.Fatal("go test must stay isolated even when the shell selects production")
	}
}

func TestDataRootUsesExplicitOrSystemHome(t *testing.T) {
	systemHome, explicitHome := t.TempDir(), t.TempDir()
	t.Setenv("HOME", systemHome)
	t.Setenv("USERPROFILE", systemHome)
	names := DataDirNames()
	for env, name := range map[Env]string{Dev: ".sable-dev", Test: ".sable-test", Production: ".sable"} {
		t.Run(string(env), func(t *testing.T) {
			t.Cleanup(SetForTesting(env))
			if got := DataRoot(explicitHome); got != filepath.Join(explicitHome, name) {
				t.Fatalf("explicit home resolved to %q", got)
			}
			if got := DataRoot(""); got != filepath.Join(systemHome, name) {
				t.Fatalf("system home resolved to %q", got)
			}
			if !slices.Contains(names[:], name) {
				t.Fatalf("%q missing from data directory names %q", name, names)
			}
		})
	}
}
