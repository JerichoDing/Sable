package theme_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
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
		files := token.NewFileSet()
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				pkg, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if pkg != "github.com/egoist/mygo/ui" {
					continue
				}
				name := "ui"
				if spec.Name != nil {
					name = spec.Name.Name
				}
				checkColors(t, files, file, name)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func checkColors(t *testing.T, files *token.FileSet, file *ast.File, pkg string) {
	t.Helper()
	uiName := func(expr ast.Expr) string {
		switch e := expr.(type) {
		case *ast.SelectorExpr:
			if id, ok := e.X.(*ast.Ident); ok && id.Name == pkg && id.Obj == nil {
				return e.Sel.Name
			}
		case *ast.Ident:
			if pkg == "." && e.Obj == nil {
				return e.Name
			}
		}
		return ""
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch e := node.(type) {
		case *ast.CallExpr:
			switch uiName(e.Fun) {
			case "Hex", "RGB", "RGBA":
				t.Errorf("%s: define colors in internal/theme", files.Position(e.Pos()))
			}
		case *ast.CompositeLit:
			if len(e.Elts) > 0 && uiName(e.Type) == "Color" {
				t.Errorf("%s: define colors in internal/theme", files.Position(e.Pos()))
			}
		}
		return true
	})
}
