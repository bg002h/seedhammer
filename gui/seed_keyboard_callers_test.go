package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// The seed keyboard is always revealed. Any new use needs a display review.
func TestSeedKeyboardCallers(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, name := range paths {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || id.Name != "NewSeedKeyboard" {
				return true
			}
			if id.Obj != nil {
				if d, ok := id.Obj.Decl.(*ast.FuncDecl); ok && d.Name == id {
					return true
				}
			}
			if name != "composer_hashlock.go" {
				t.Errorf("review unmasked seed keyboard in %s", name)
			} else {
				found = true
			}
			return true
		})
	}
	if !found {
		t.Fatal("missing known seed keyboard use")
	}
}
