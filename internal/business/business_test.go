package business_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sable/internal/business"
	"sable/internal/testutil"
)

// Check transitive dependencies too: importing a UI-backed avatar or theme
// in a domain projector would silently reintroduce the renderer via a leaf.
func TestBusinessFacadeIsHeadless(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".", "./state", "./domain/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range strings.Fields(string(out)) {
		if p == "github.com/egoist/mygo/ui" || strings.HasPrefix(p, "github.com/egoist/mygo/ui/") || p == "sable/internal/chat" || p == "sable/internal/app" || strings.HasPrefix(p, "sable/internal/components") || strings.HasPrefix(p, "sable/internal/business/components") {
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
		testutil.CheckImports(t, filepath.Join("..", layer), false, func(pkg string) bool {
			return pkg == "sable/internal/uimotion" || strings.HasPrefix(pkg, "sable/internal/components/") ||
				strings.HasPrefix(pkg, "sable/internal/business/components/") ||
				testutil.InPackages(pkg, "sable/internal/business/domain", "sable/internal/business/state")
		})
	}
}
