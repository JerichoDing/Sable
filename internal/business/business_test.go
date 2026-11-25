package business_test

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mygo-pilot/internal/business"
)

// Check transitive dependencies too: importing a UI-backed avatar or theme
// in a domain projector would silently reintroduce the renderer via a leaf.
func TestBusinessFacadeIsHeadless(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".", "./state", "./domain/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range strings.Fields(string(out)) {
		if p == "github.com/egoist/mygo/ui" || strings.HasPrefix(p, "github.com/egoist/mygo/ui/") || p == "mygo-pilot/internal/chat" || p == "mygo-pilot/internal/app" || strings.HasPrefix(p, "mygo-pilot/internal/components") || strings.HasPrefix(p, "mygo-pilot/internal/business/components") {
			t.Errorf("core business depends on presentation: %s", p)
		}
	}
	var resource business.AsyncResource[int]
	loading, ok := resource.StartLoad("session")
	resource.Invalidate()
	if !ok || resource.FinishSuccess(loading, 1) {
		t.Fatal("facade accepted obsolete completion")
	}
}

func TestPagesUseFacades(t *testing.T) {
	for _, layer := range []string{"app", "chat"} {
		items, err := os.ReadDir(filepath.Join("..", layer))
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.IsDir() || !strings.HasSuffix(item.Name(), ".go") || strings.HasSuffix(item.Name(), "_test.go") {
				continue
			}
			f := filepath.Join("..", layer, item.Name())
			parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range parsed.Imports {
				p := strings.Trim(s.Path.Value, `"`)
				if p == "mygo-pilot/internal/uimotion" {
					t.Errorf("%s uses the legacy motion adapter instead of the components facade", f)
				}
				for _, prefix := range []string{"mygo-pilot/internal/components/", "mygo-pilot/internal/business/components/", "mygo-pilot/internal/business/domain/", "mygo-pilot/internal/business/state"} {
					if strings.HasPrefix(p, prefix) {
						t.Errorf("%s bypasses facade: %s", f, p)
					}
				}
			}
		}
	}
}
