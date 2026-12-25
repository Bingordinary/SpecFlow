// Package codeanchor resolves Go `path#symbol` code-basis anchors to their
// declaration regions and the transitive set of same-package declarations the
// anchored code references (called functions, methods, types, vars, consts).
// It is deliberately conservative: unresolvable anchors, non-Go files, or
// parse failures return an error so callers fall back to the whole declared
// code surface instead of recording an incomplete dependency.
package codeanchor

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

type symbol struct {
	file      string
	pkg       string
	canonical string
	aliases   []string
	region    string
	refs      []string
	recvType  string // bare receiver type name for methods
	isMethod  bool
}

// Resolve returns, for each code file touched by the anchors' transitive
// dependency closure, the region dependencies to pin. Every anchor must name
// a Go top-level declaration in the given code surface; any failure returns an
// error for whole-surface fallback.
func Resolve(root string, codeSurface []string, anchors []string) (map[string][]string, error) {
	if len(anchors) == 0 {
		return nil, fmt.Errorf("no code anchors")
	}
	surface := map[string]bool{}
	for _, p := range codeSurface {
		surface[filepath.ToSlash(filepath.Clean(p))] = true
	}
	type parsedFile struct {
		path string
		text string
		file *ast.File
		fset *token.FileSet
	}
	parsed := map[string]*parsedFile{}
	byPkg := map[string][]*symbol{}
	byFile := map[string]map[string][]*symbol{} // file -> exact alias -> defs
	byPkgName := map[string]map[string][]*symbol{}
	for _, raw := range codeSurface {
		p := filepath.ToSlash(filepath.Clean(raw))
		if !strings.HasSuffix(p, ".go") {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(p))
		rawBytes, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		text := specpaths.NormalizeText(string(rawBytes))
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, text, 0)
		if err != nil {
			continue
		}
		pf := &parsedFile{path: p, text: text, file: file, fset: fset}
		parsed[p] = pf
		pkg := filepath.Dir(p) + "|" + file.Name.Name
		lines := strings.Split(text, "\n")
		region := func(node ast.Node) string {
			start := fset.Position(node.Pos()).Line
			end := fset.Position(node.End()).Line
			if start < 1 || end < start || end > len(lines) {
				return ""
			}
			return strings.Join(lines[start-1:end], "\n")
		}
		refsOf := func(nodes ...ast.Node) []string {
			set := map[string]bool{}
			for _, node := range nodes {
				if node == nil {
					continue
				}
				ast.Inspect(node, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && id.Name != "_" {
						set[id.Name] = true
					}
					return true
				})
			}
			out := make([]string, 0, len(set))
			for name := range set {
				out = append(out, name)
			}
			sort.Strings(out)
			return out
		}
		add := func(s *symbol) {
			byPkg[pkg] = append(byPkg[pkg], s)
			if byFile[p] == nil {
				byFile[p] = map[string][]*symbol{}
			}
			if byPkgName[pkg] == nil {
				byPkgName[pkg] = map[string][]*symbol{}
			}
			for _, alias := range s.aliases {
				byFile[p][alias] = append(byFile[p][alias], s)
				byPkgName[pkg][alias] = append(byPkgName[pkg][alias], s)
			}
			if s.isMethod {
				// Selector calls use the bare method name; resolve them
				// conservatively to every method of that name in the package.
				bare := s.canonical
				if i := strings.LastIndex(bare, "."); i >= 0 {
					bare = bare[i+1:]
				}
				byPkgName[pkg][bare] = append(byPkgName[pkg][bare], s)
			}
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				aliases := []string{}
				canonical := d.Name.Name
				recvType := ""
				isMethod := false
				if d.Recv != nil && len(d.Recv.List) > 0 {
					isMethod = true
					if recv := receiverType(d.Recv.List[0].Type); recv != "" {
						recvType = strings.TrimPrefix(recv, "*")
						canonical = recv + "." + d.Name.Name
						aliases = append(aliases, canonical)
						if strings.HasPrefix(recv, "*") {
							aliases = append(aliases, recvType+"."+d.Name.Name)
						}
					}
				}
				if len(aliases) == 0 {
					aliases = []string{d.Name.Name}
				}
				body := region(d)
				if body != "" {
					add(&symbol{file: p, pkg: pkg, canonical: canonical, aliases: aliases,
						region: body, refs: refsOf(d), recvType: recvType, isMethod: isMethod})
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						body := region(s)
						if body != "" {
							add(&symbol{file: p, pkg: pkg, canonical: s.Name.Name, aliases: []string{s.Name.Name},
								region: body, refs: refsOf(s)})
						}
					case *ast.ValueSpec:
						body := region(s)
						if body == "" {
							continue
						}
						for _, name := range s.Names {
							add(&symbol{file: p, pkg: pkg, canonical: name.Name, aliases: []string{name.Name},
								region: body, refs: refsOf(s)})
						}
					}
				}
			}
		}
	}
	// Anchor resolution: each anchor path must be in the declared surface,
	// parse as Go, and name a unique declaration in that file.
	var queue []*symbol
	queued := map[*symbol]bool{}
	for _, raw := range anchors {
		raw = strings.TrimSpace(raw)
		pathPart, symbolName, cut := strings.Cut(raw, "#")
		pathPart = filepath.ToSlash(filepath.Clean(pathPart))
		if !cut || symbolName == "" || !surface[pathPart] {
			return nil, fmt.Errorf("code anchor %q is not a path#symbol inside the declared surface", raw)
		}
		pf, ok := parsed[pathPart]
		if !ok {
			return nil, fmt.Errorf("code anchor %s#%s does not resolve to a parseable Go file", pathPart, symbolName)
		}
		if _, ok := contenthash.CodeSymbolDep(pf.text, symbolName); !ok {
			return nil, fmt.Errorf("code anchor %s#%s does not resolve to a unique Go declaration", pathPart, symbolName)
		}
		defs := byFile[pathPart][symbolName]
		if len(defs) != 1 {
			return nil, fmt.Errorf("code anchor %s#%s is ambiguous", pathPart, symbolName)
		}
		if !queued[defs[0]] {
			queued[defs[0]] = true
			queue = append(queue, defs[0])
		}
	}
	// Transitive closure over same-package declarations referenced by each
	// symbol. Type anchors also pull the methods declared on that type, whose
	// bodies are part of the type's behavior.
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		enqueue := func(s *symbol) {
			if s != nil && !queued[s] {
				queued[s] = true
				queue = append(queue, s)
			}
		}
		// A type declaration's methods live beside the type declaration;
		// discover them by receiver type in the same package. The same lookup
		// is harmless for non-type symbols because receiver types are bare
		// type names distinct from function/method canonical names.
		for _, candidate := range byPkg[cur.pkg] {
			if candidate.isMethod && candidate.recvType == cur.canonical {
				enqueue(candidate)
			}
		}
		for _, ref := range cur.refs {
			for _, def := range byPkgName[cur.pkg][ref] {
				enqueue(def)
			}
		}
	}
	out := map[string][]string{}
	seenDep := map[string]bool{}
	for _, s := range queue {
		dep := "region:code_symbol:" + s.canonical + ":" + contenthash.RegionCID(s.region)
		if seenDep[s.file+"\x00"+dep] {
			continue
		}
		seenDep[s.file+"\x00"+dep] = true
		out[s.file] = append(out[s.file], dep)
	}
	for p := range out {
		sort.Strings(out[p])
	}
	return out, nil
}

func receiverType(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		if inner := receiverType(t.X); inner != "" {
			return "*" + inner
		}
	case *ast.IndexExpr:
		return receiverType(t.X)
	case *ast.IndexListExpr:
		return receiverType(t.X)
	}
	return ""
}
