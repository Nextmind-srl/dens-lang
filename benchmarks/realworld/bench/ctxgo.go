//go:build ignore

// ctxgo: prints the transitive closure of top-level Go declarations referenced from one function
// (same rule as `dens context`: the function plus every type/func/var it reaches in the same package).
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
)

func main() {
	dir, root := os.Args[1], os.Args[2]
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, nil, parser.ParseComments)
	if err != nil {
		panic(err)
	}
	decls := map[string]ast.Node{}
	src := map[string][]byte{}
	for _, p := range pkgs {
		for fn, f := range p.Files {
			b, _ := os.ReadFile(fn)
			src[fn] = b
			for _, d := range f.Decls {
				switch x := d.(type) {
				case *ast.FuncDecl:
					if x.Recv == nil {
						decls[x.Name.Name] = x
					} else {
						decls[x.Name.Name] = x // methods by name
					}
				case *ast.GenDecl:
					for _, s := range x.Specs {
						switch y := s.(type) {
						case *ast.TypeSpec:
							decls[y.Name.Name] = x
						case *ast.ValueSpec:
							for _, nm := range y.Names {
								decls[nm.Name] = x
							}
						}
					}
				}
			}
		}
	}
	seen := map[ast.Node]bool{}
	var order []ast.Node
	var visit func(name string)
	visit = func(name string) {
		d, ok := decls[name]
		if !ok || seen[d] {
			return
		}
		seen[d] = true
		order = append(order, d)
		ast.Inspect(d, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name != name {
				visit(id.Name)
			}
			return true
		})
	}
	visit(root)
	sort.Slice(order, func(i, j int) bool { return order[i].Pos() < order[j].Pos() })
	for _, d := range order {
		p0, p1 := fset.Position(d.Pos()), fset.Position(d.End())
		fmt.Printf("%s\n\n", src[p0.Filename][p0.Offset:p1.Offset])
	}
}
