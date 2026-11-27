//go:build ignore

// Invoked from the repository root by the sidecar protocol contract test.
package main

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type inventory struct {
	Fields  map[string]map[string]bool `json:"fields"` // JSON name -> omitempty
	Events  []string                   `json:"events"`
	Methods []string                   `json:"methods"`
}

func sources(dir string, fset *token.FileSet) []*ast.File {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		log.Fatal(err)
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			log.Fatal(err)
		}
		files = append(files, file)
	}
	return files
}

func jsonFields(s *types.Struct, fields map[string]bool) {
	for i := range s.NumFields() {
		field := s.Field(i)
		if !field.Exported() {
			continue
		}
		tag := reflect.StructTag(s.Tag(i)).Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if name == "" {
			if embedded, ok := field.Type().Underlying().(*types.Struct); field.Embedded() && ok {
				jsonFields(embedded, fields)
				continue
			}
			name = field.Name()
		}
		if _, duplicate := fields[name]; duplicate {
			log.Fatalf("ambiguous JSON field %s on %s", name, s)
		}
		fields[name] = strings.Contains(","+options+",", ",omitempty,")
	}
}

func main() {
	fset := token.NewFileSet()
	config := types.Config{Importer: importer.Default()}
	pkg, err := config.Check("sable/internal/protocol", fset, sources("internal/protocol", fset), nil)
	if err != nil {
		log.Fatal(err)
	}
	inv := inventory{Fields: make(map[string]map[string]bool)}
	for _, name := range pkg.Scope().Names() {
		switch obj := pkg.Scope().Lookup(name).(type) {
		case *types.TypeName:
			if s, ok := obj.Type().Underlying().(*types.Struct); ok && obj.Exported() && !obj.IsAlias() {
				fields := make(map[string]bool)
				jsonFields(s, fields)
				inv.Fields[name] = fields
			}
		case *types.Const:
			if strings.HasPrefix(name, "Event") && obj.Val().Kind() == constant.String {
				inv.Events = append(inv.Events, constant.StringVal(obj.Val()))
			}
		}
	}
	methods := make(map[string]bool)
	for _, file := range sources("internal/pi", fset) {
		for node := range ast.Preorder(file) {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				continue
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (fn.Sel.Name != "call" && fn.Sel.Name != "callAfterWrite") {
				continue
			}
			transport, ok := fn.X.(*ast.SelectorExpr)
			if !ok || transport.Sel.Name != "transport" {
				continue
			}
			method, ok := call.Args[1].(*ast.BasicLit)
			if !ok || method.Kind != token.STRING {
				log.Fatalf("expected a literal RPC method at %v", fset.Position(call.Pos()))
			}
			name, err := strconv.Unquote(method.Value)
			if err != nil {
				log.Fatal(err)
			}
			methods[name] = true
		}
	}
	for name := range methods {
		inv.Methods = append(inv.Methods, name)
	}
	sort.Strings(inv.Methods)
	sort.Strings(inv.Events)
	if err := json.NewEncoder(os.Stdout).Encode(inv); err != nil {
		log.Fatal(err)
	}
}
