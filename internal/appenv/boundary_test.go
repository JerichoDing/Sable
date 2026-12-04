package appenv_test

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"

	"sable/internal/testutil"
)

// Child processes may receive SABLE_ENV. The host interprets it only in appenv.
func TestAppEnvOwnsHostEnvironmentSelection(t *testing.T) {
	testutil.WalkGoFiles(t, "..", false, 0, func(path string, files *token.FileSet, file *ast.File) {
		if filepath.Clean(filepath.Dir(path)) == filepath.Join("..", "appenv") {
			return
		}
		pkg := testutil.ImportedName(file, "os")
		if pkg == "" {
			return
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			switch testutil.PackageMember(call.Fun, pkg) {
			case "Getenv", "LookupEnv":
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if key, _ := strconv.Unquote(lit.Value); key == "SABLE_ENV" {
						t.Errorf("%s: read the host environment through appenv.Current()", files.Position(call.Pos()))
					}
				}
			}
			return true
		})
	})
}
