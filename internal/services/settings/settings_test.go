package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	s := &Store{path: filepath.Join(t.TempDir(), "sub", "settings.json")}
	got, err := s.Load()
	if err != nil || got.DefaultModel != "" {
		t.Fatalf("empty load: %+v %v", got, err)
	}
	want := Settings{DefaultModel: "pilot-anthropic/glm-5.3", Appearance: "system"}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err = s.Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: %+v %v", got, err)
	}
}

// TestNormalizeAttachedDirs 附加目录规范化（PP-04）。
func TestNormalizeAttachedDirs(t *testing.T) {
	got, err := NormalizeAttachedDirs([]string{"/tmp/a", "/tmp/a", "/tmp/b", ""}, "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "/tmp/a" || got[1] != "/tmp/b" {
		t.Fatalf("dedup/order: %v", got)
	}
	got, err = NormalizeAttachedDirs([]string{"~/docs"}, "/home/u")
	if err != nil || got[0] != "/home/u/docs" {
		t.Fatalf("tilde expansion: %v %v", got, err)
	}
	if _, err := NormalizeAttachedDirs([]string{"relative/path"}, "/home/u"); err == nil {
		t.Fatal("relative path must error")
	}
}

func TestCorruptSettingsRecoverAndRepair(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := s.Save(Settings{DefaultModel: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(Settings{DefaultModel: "second"}); err != nil {
		t.Fatal(err)
	}
	damage := []byte("{damaged")
	if err := os.WriteFile(s.path, damage, 0600); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.LoadAtStartup()
	if err != nil || recovered.DefaultModel != "first" {
		t.Fatal(recovered, err)
	}
	if err := os.Remove(s.path + ".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path, damage, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadAtStartup(); err == nil {
		t.Fatal("missing backup silently ignored corruption")
	}
	if err := s.RepairCorrupt(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(s.path), "settings-corrupt-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil || string(b) != string(damage) {
		t.Fatal("lost original")
	}
	settings, err := s.Load()
	if err != nil || settings.DefaultModel != "" {
		t.Fatal(settings, err)
	}
}
