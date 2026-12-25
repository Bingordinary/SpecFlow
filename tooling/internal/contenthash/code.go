package contenthash

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"sort"
	"strings"
)

// codeSymbolRegions maps one Go file's top-level named declarations to their
// normalized source text. A symbol is a function name, a method as
// "Receiver.Method" (or "(*Receiver).Method"), a type name, or a package-level
// var/const name. Duplicate bare names are omitted rather than guessed.
func codeSymbolRegions(text string) map[string]string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", text, 0)
	if err != nil {
		return nil
	}
	lines := strings.Split(text, "\n")
	region := func(node ast.Node) string {
		start := fset.Position(node.Pos()).Line
		end := fset.Position(node.End()).Line
		if start < 1 || end < start || end > len(lines) {
			return ""
		}
		return strings.Join(lines[start-1:end], "\n")
	}
	out := map[string]string{}
	add := func(name, body string) {
		if name == "" || body == "" {
			return
		}
		if _, exists := out[name]; exists {
			out[name] = "" // ambiguous bare name: never resolve it
			return
		}
		out[name] = body
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) > 0 {
				if recv := receiverName(d.Recv.List[0].Type); recv != "" {
					add(recv+"."+d.Name.Name, region(d))
					if strings.HasPrefix(recv, "*") {
						add(strings.TrimPrefix(recv, "*")+"."+d.Name.Name, region(d))
					}
				}
			} else {
				add(d.Name.Name, region(d))
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					add(s.Name.Name, region(s))
				case *ast.ValueSpec:
					for _, name := range s.Names {
						add(name.Name, region(s))
					}
				}
			}
		}
	}
	for name, body := range out {
		if body == "" {
			delete(out, name)
		}
	}
	return out
}

func receiverName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		if inner := receiverName(t.X); inner != "" {
			return "*" + inner
		}
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	}
	return ""
}

// CodeSymbolDep resolves one code anchor `symbol` in a Go file to a region
// dependency string. It returns false for non-Go, unparseable, missing, or
// ambiguous symbols so callers fall back to the whole-file pin.
func CodeSymbolDep(text, symbol string) (string, bool) {
	regions := codeSymbolRegions(text)
	body, ok := regions[symbol]
	if !ok || body == "" {
		return "", false
	}
	return "region:code_symbol:" + symbol + ":" + RegionCID(body), true
}

// CodeStructureDep fingerprints one Go file's structural surface — package,
// imports, and top-level declarations (kind, signatures, type shapes, and
// constant/variable values) without function bodies or statement details. An
// edit inside a function body leaves it unchanged; a new declaration, import,
// type shape, or changed declaration value changes it. It returns false for
// non-Go or unparseable input.
func CodeStructureDep(text string) (string, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", text, 0)
	if err != nil {
		return "", false
	}
	var b strings.Builder
	b.WriteString("package " + file.Name.Name + "\n")
	var imports []string
	for _, imp := range file.Imports {
		imports = append(imports, strings.Trim(imp.Path.Value, `"`))
	}
	sort.Strings(imports)
	for _, path := range imports {
		b.WriteString("import " + path + "\n")
	}
	printNode := func(node any) {
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, node); err == nil {
			b.WriteString(buf.String())
			b.WriteByte('\n')
		}
	}
	printSpecDecl := func(tok token.Token, spec ast.Spec) {
		printNode(&ast.GenDecl{Tok: tok, Specs: []ast.Spec{spec}})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			copyDecl := *d
			copyDecl.Body = nil
			copyDecl.Doc = nil
			printNode(&copyDecl)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					copySpec := *s
					copySpec.Doc = nil
					copySpec.Comment = nil
					printSpecDecl(d.Tok, &copySpec)
				case *ast.ValueSpec:
					copySpec := *s
					copySpec.Doc = nil
					copySpec.Comment = nil
					printSpecDecl(d.Tok, &copySpec)
				}
			}
		}
	}
	return "region:code_structure:" + RegionCID(b.String()), true
}
