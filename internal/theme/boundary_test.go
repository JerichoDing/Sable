package theme_test

import (
	"go/ast"
	"go/token"
	"testing"

	"sable/internal/testutil"
)

func TestThemeIsIndependentOfComponentsAndPages(t *testing.T) {
	testutil.CheckImports(t, ".", false, func(pkg string) bool {
		return testutil.InPackages(pkg, "sable/internal/components", "sable/internal/business", "sable/internal/app", "sable/internal/chat")
	})
}

// Inspect imports as well as selectors so an alias cannot hide a palette bypass.
// A zero ui.Color is a valid sentinel for an unset optional color.
func TestViewsUseThemeColors(t *testing.T) {
	for _, root := range []string{"../app", "../chat", "../components", "../business/components"} {
		testutil.WalkGoFiles(t, root, false, 0, func(_ string, files *token.FileSet, file *ast.File) {
			if name := testutil.ImportedName(file, "github.com/egoist/mygo/ui"); name != "" {
				checkColors(t, files, file, name)
			}
		})
	}
}

func checkColors(t *testing.T, files *token.FileSet, file *ast.File, pkg string) {
	t.Helper()
	ast.Inspect(file, func(node ast.Node) bool {
		switch e := node.(type) {
		case *ast.CallExpr:
			switch testutil.PackageMember(e.Fun, pkg) {
			case "Hex", "RGB", "RGBA":
				t.Errorf("%s: define colors in internal/theme", files.Position(e.Pos()))
			}
		case *ast.CompositeLit:
			if len(e.Elts) > 0 && testutil.PackageMember(e.Type, pkg) == "Color" {
				t.Errorf("%s: define colors in internal/theme", files.Position(e.Pos()))
			}
		}
		return true
	})
}
