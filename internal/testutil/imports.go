package testutil

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// WalkGoFiles visits parsed source, including files for other platforms.
func WalkGoFiles(t *testing.T, root string, includeTests bool, mode parser.Mode, visit func(string, *token.FileSet, *ast.File)) {
	t.Helper()
	files := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || (!includeTests && strings.HasSuffix(path, "_test.go")) {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, mode)
		if err != nil {
			return err
		}
		visit(path, files, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// CheckImports checks every Go source file under root, including platform-specific files.
func CheckImports(t *testing.T, root string, includeTests bool, forbidden func(string) bool) {
	t.Helper()
	WalkGoFiles(t, root, includeTests, parser.ImportsOnly, func(path string, _ *token.FileSet, file *ast.File) {
		for _, spec := range file.Imports {
			pkg, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if forbidden(pkg) {
				t.Errorf("%s imports forbidden package %s", path, pkg)
			}
		}
	})
}

// ImportedName resolves the source qualifier, including renamed and dot imports.
func ImportedName(file *ast.File, path string) string {
	for _, spec := range file.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err == nil && value == path {
			if spec.Name != nil {
				return spec.Name.Name
			}
			return filepath.Base(path)
		}
	}
	return ""
}

// PackageMember identifies a direct qualifier or an unshadowed dot import.
func PackageMember(expr ast.Expr, qualifier string) string {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && id.Name == qualifier && id.Obj == nil {
			return e.Sel.Name
		}
	case *ast.Ident:
		if qualifier == "." && e.Obj == nil {
			return e.Name
		}
	}
	return ""
}

// InPackages matches each named package and its subpackages.
func InPackages(pkg string, roots ...string) bool {
	for _, root := range roots {
		if pkg == root || strings.HasPrefix(pkg, root+"/") {
			return true
		}
	}
	return false
}
