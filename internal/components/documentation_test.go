package components_test

import (
	"os"
	"path/filepath"
	"testing"
)

// Gallery is an executable showcase shared by the documented components.
func TestComponentPackagesHaveGuides(t *testing.T) {
	for _, layer := range []struct{ source, guides string }{
		{".", "../../docs/components/foundation"},
		{"../business/components", "../../docs/components/business"},
	} {
		packages, err := os.ReadDir(layer.source)
		if err != nil {
			t.Fatal(err)
		}
		for _, pkg := range packages {
			if !pkg.IsDir() || pkg.Name() == "gallery" {
				continue
			}
			sources, err := filepath.Glob(filepath.Join(layer.source, pkg.Name(), "*.go"))
			if err != nil {
				t.Fatal(err)
			}
			if len(sources) == 0 {
				continue
			}
			guide := filepath.Join(layer.guides, pkg.Name()+".md")
			if info, err := os.Stat(guide); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				t.Errorf("component %s needs a guide at %s", pkg.Name(), guide)
			}
		}
	}
}
