package appenv

import "testing"

func TestEnvSelectsIsolatedDataDir(t *testing.T) {
	if Current() != Test {
		t.Fatalf("go test must run in the test environment, got %q", Current())
	}
	for in, want := range map[string]Env{"dev": Dev, "Development": Dev, "test": Test, "staging": Test, "prod": Production, " production ": Production, "bogus": ""} {
		if got := Parse(in); got != want {
			t.Fatalf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
	for e, want := range map[Env]string{Dev: ".sable-dev", Test: ".sable-test", Production: ".sable"} {
		if got := DataDirNameFor(e); got != want || !IsDataDirName(got) {
			t.Fatalf("DataDirNameFor(%q) = %q, want %q", e, got, want)
		}
	}
	t.Setenv("SABLE_ENV", "production")
	if Current() != Production {
		t.Fatal("SABLE_ENV must override the test default")
	}
}
