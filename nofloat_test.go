package xerlint_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoFloatArithmeticInModule enforces zero float32/float64 arithmetic across all non-test Go files.
func TestNoFloatArithmeticInModule(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("ParseFile(%s): %v", path, parseErr)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == "float32" || id.Name == "float64") {
				pos := fset.Position(id.Pos())
				t.Errorf("prohibited %s identifier at %s:%d:%d", id.Name, path, pos.Line, pos.Column)
			}
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok {
					switch pkg.Name + "." + sel.Sel.Name {
					case "strconv.ParseFloat", "strconv.FormatFloat", "strconv.AppendFloat",
						"math.Float32bits", "math.Float64bits", "math.Float32frombits", "math.Float64frombits",
						"big.Float", "big.NewFloat", "big.ParseFloat":
						pos := fset.Position(sel.Pos())
						t.Errorf("prohibited float API %s.%s at %s:%d:%d", pkg.Name, sel.Sel.Name, path, pos.Line, pos.Column)
					}
				}
			}
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.FLOAT {
				pos := fset.Position(lit.Pos())
				t.Errorf("prohibited float literal %s at %s:%d:%d", lit.Value, path, pos.Line, pos.Column)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
}
