// Command specdrift reports where the API specs under docs/api/specs/ no
// longer match the code of a Go echo service.
//
// Run it from the service repo's root:
//
//	go run <skill-dir>/scripts/specdrift.go [-root .] [-specs docs/api/specs]
//
// It exits 0 when specs and code agree, 1 when it finds drift, and 2 when it
// cannot run. Under go run, both failures exit 1 and go prints the real
// status. It uses only the standard library, so it needs no module.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// route is one endpoint registered in code.
type route struct {
	method, path, name, pos string
}

// specEndpoint is one endpoint heading in a spec file.
type specEndpoint struct {
	method, path, pos string
}

// layerRef is one pkg.Type.Method named in a spec's Layer tree.
type layerRef struct {
	pkg, symbol, pos string
}

// spec is one parsed spec file.
type spec struct {
	file      string
	planned   bool
	endpoints []specEndpoint
	layer     []layerRef
}

type finding struct {
	kind, pos, msg string
}

var httpMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "HEAD": true, "OPTIONS": true,
}

func main() {
	root := flag.String("root", ".", "service repo root")
	specsDir := flag.String("specs", "docs/api/specs", "spec directory, relative to -root")
	flag.Parse()

	dir := filepath.Join(*root, *specsDir)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		fail("no spec directory at %s", dir)
	}

	routes, symbols, pkgs, warnings, err := scanCode(*root)
	if err != nil {
		fail("%v", err)
	}
	specs, err := readSpecs(dir)
	if err != nil {
		fail("%v", err)
	}

	findings, unchecked := compare(routes, symbols, pkgs, specs)
	findings = append(findings, checkIndex(dir, specs)...)

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].kind != findings[j].kind {
			return findings[i].kind < findings[j].kind
		}
		return findings[i].pos < findings[j].pos
	})
	for _, f := range findings {
		fmt.Printf("%s: %s: %s\n", f.kind, f.pos, f.msg)
	}
	for _, w := range warnings {
		fmt.Printf("warning: %s\n", w)
	}
	if len(unchecked) > 0 {
		fmt.Printf("unchecked (package outside this repo): %s\n", strings.Join(unchecked, ", "))
	}
	planned := 0
	for _, s := range specs {
		if s.planned {
			planned++
		}
	}
	fmt.Printf("%d routes, %d spec files (%d planned), %d findings\n",
		len(routes), len(specs), planned, len(findings))
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "specdrift: "+format+"\n", args...)
	os.Exit(2)
}

// scanCode parses every Go file under root. Routes come from non-test files.
// Symbols (pkg.Type.Method) and package names come from all files, so a fake
// declared in a _test.go file resolves.
func scanCode(root string) ([]route, map[string]bool, map[string]bool, []string, error) {
	var routes []route
	var warnings []string
	symbols := map[string]bool{}
	pkgs := map[string]bool{}
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", p, err))
			return nil
		}
		pkg := file.Name.Name
		pkgs[pkg] = true
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				if typ := recvTypeName(fn.Recv.List[0].Type); typ != "" {
					symbols[pkg+"."+typ+"."+fn.Name.Name] = true
				}
			}
			if !strings.HasSuffix(p, "_test.go") && fn.Body != nil {
				r, w := routesIn(fset, fn)
				routes = append(routes, r...)
				warnings = append(warnings, w...)
			}
		}
		return nil
	})
	return routes, symbols, pkgs, warnings, err
}

func recvTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return recvTypeName(t.X)
	case *ast.IndexListExpr:
		return recvTypeName(t.X)
	}
	return ""
}

// routesIn finds echo route registrations in one function. A parameter of
// type *echo.Echo is the root. x := y.Group("/p") makes x a group with y's
// prefix plus "/p". y.GET("/q", ...) registers a route under y's prefix, and
// y.GET(...).Name = "n" also records the route name.
func routesIn(fset *token.FileSet, fn *ast.FuncDecl) ([]route, []string) {
	var routes []route
	var warnings []string
	prefix := map[string]string{}
	for _, field := range fn.Type.Params.List {
		if isEchoType(field.Type, "Echo") {
			for _, n := range field.Names {
				prefix[n.Name] = ""
			}
		}
		if isEchoType(field.Type, "Group") {
			warnings = append(warnings, fmt.Sprintf("%s: %s takes an *echo.Group with an unknown prefix; its routes are not checked",
				fset.Position(fn.Pos()), fn.Name.Name))
		}
	}
	if len(prefix) == 0 {
		return nil, warnings
	}

	var resolve func(e ast.Expr) (string, bool)
	resolve = func(e ast.Expr) (string, bool) {
		switch x := e.(type) {
		case *ast.Ident:
			p, ok := prefix[x.Name]
			return p, ok
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Group" || len(x.Args) == 0 {
				return "", false
			}
			base, ok := resolve(sel.X)
			if !ok {
				return "", false
			}
			lit, ok := stringLit(x.Args[0])
			if !ok {
				warnings = append(warnings, fmt.Sprintf("%s: group prefix is not a string literal", fset.Position(x.Pos())))
				return "", false
			}
			return base + lit, true
		}
		return "", false
	}
	register := func(call *ast.CallExpr, name string) {
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !httpMethods[sel.Sel.Name] || len(call.Args) == 0 {
			return
		}
		base, ok := resolve(sel.X)
		if !ok {
			return
		}
		pos := fset.Position(call.Pos()).String()
		lit, ok := stringLit(call.Args[0])
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s: route path is not a string literal", pos))
			return
		}
		routes = append(routes, route{method: sel.Sel.Name, path: base + lit, name: name, pos: pos})
	}

	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			// g := e.Group("/v1/x", ...)
			if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
				if id, ok := s.Lhs[0].(*ast.Ident); ok {
					if p, ok := resolve(s.Rhs[0]); ok {
						prefix[id.Name] = p
						return false
					}
				}
				// g.GET(...).Name = "find-x"
				if sel, ok := s.Lhs[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Name" {
					if call, ok := sel.X.(*ast.CallExpr); ok {
						name, _ := stringLit(s.Rhs[0])
						register(call, name)
						return false
					}
				}
			}
		case *ast.CallExpr:
			register(s, "")
		}
		return true
	})
	return routes, warnings
}

func isEchoType(e ast.Expr, name string) bool {
	star, ok := e.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "echo" && sel.Sel.Name == name
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

var (
	basePathRe = regexp.MustCompile("\\*\\*Base path\\*\\*:?\\s*`([^`]+)`")
	headingRe  = regexp.MustCompile("^###\\s+`?([A-Z]+)\\s+([^`\\s]+)")
	symbolRe   = regexp.MustCompile(`^([a-z_][A-Za-z0-9_]*)\.([A-Za-z_]\w*)\.([A-Za-z_]\w*)$`)
)

// readSpecs parses every spec file in dir except README.md and TEMPLATE.md.
func readSpecs(dir string) ([]spec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var specs []spec
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".md") || n == "README.md" || n == "TEMPLATE.md" {
			continue
		}
		s, err := parseSpec(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		specs = append(specs, s)
	}
	return specs, nil
}

func parseSpec(file string) (spec, error) {
	f, err := os.Open(file)
	if err != nil {
		return spec{}, err
	}
	defer f.Close()

	s := spec{file: file}
	var base, section string
	var inFence, inComment bool
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		trim := strings.TrimSpace(text)
		pos := fmt.Sprintf("%s:%d", file, line)

		if inComment {
			inComment = !strings.Contains(trim, "-->")
			continue
		}
		if strings.HasPrefix(trim, "<!--") {
			inComment = !strings.Contains(trim, "-->")
			continue
		}
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			if section == "Layer" {
				if ref, ok := parseLayerLine(trim); ok {
					ref.pos = pos
					s.layer = append(s.layer, ref)
				}
			}
			continue
		}
		switch {
		case strings.HasPrefix(trim, "## "):
			section = strings.TrimSpace(strings.TrimPrefix(trim, "## "))
		case section == "" && strings.HasPrefix(trim, ">") && strings.Contains(strings.ToLower(trim), "plan"):
			s.planned = true
		case base == "" && basePathRe.MatchString(trim):
			base = basePathRe.FindStringSubmatch(trim)[1]
		case section == "Endpoints":
			if m := headingRe.FindStringSubmatch(trim); m != nil && httpMethods[m[1]] {
				p := strings.TrimSuffix(m[2], ":")
				if base != "" && !strings.HasPrefix(p, base) {
					p = path.Join(base, p)
				}
				s.endpoints = append(s.endpoints, specEndpoint{method: m[1], path: p, pos: pos})
			}
		}
	}
	return s, sc.Err()
}

// parseLayerLine reads one line of a Layer tree such as
// "  → invoice.Service.Inquiry // cached" and returns the symbol.
func parseLayerLine(line string) (layerRef, bool) {
	if i := strings.Index(line, "//"); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "→"))
	m := symbolRe.FindStringSubmatch(line)
	if m == nil {
		return layerRef{}, false
	}
	return layerRef{pkg: m[1], symbol: line}, true
}

var paramRe = regexp.MustCompile(`:[^/]+|\{[^/}]+\}`)

// normPath makes /v1/x/:id, /v1/x/{invoiceId} and /v1/x/:id/ compare equal.
func normPath(p string) string {
	p = paramRe.ReplaceAllString(p, ":")
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

func compare(routes []route, symbols, pkgs map[string]bool, specs []spec) ([]finding, []string) {
	var findings []finding
	documented := map[string]bool{}
	for _, s := range specs {
		for _, e := range s.endpoints {
			documented[e.method+" "+normPath(e.path)] = true
		}
	}
	registered := map[string]bool{}
	for _, r := range routes {
		key := r.method + " " + normPath(r.path)
		registered[key] = true
		if !documented[key] {
			msg := r.method + " " + r.path + " has no spec block"
			if r.name != "" {
				msg += " (route name " + r.name + ")"
			}
			findings = append(findings, finding{"undocumented-route", r.pos, msg})
		}
	}

	uncheckedSet := map[string]bool{}
	for _, s := range specs {
		if s.planned {
			continue
		}
		for _, e := range s.endpoints {
			if !registered[e.method+" "+normPath(e.path)] {
				findings = append(findings, finding{"orphan-spec-block", e.pos,
					e.method + " " + e.path + " is documented but not registered in code"})
			}
		}
		for _, l := range s.layer {
			switch {
			case !pkgs[l.pkg]:
				uncheckedSet[l.symbol] = true
			case !symbols[l.symbol]:
				findings = append(findings, finding{"missing-layer-method", l.pos,
					l.symbol + " is not declared in this repo"})
			}
		}
	}
	var unchecked []string
	for u := range uncheckedSet {
		unchecked = append(unchecked, u)
	}
	sort.Strings(unchecked)
	return findings, unchecked
}

var mdFileRe = regexp.MustCompile(`[\w.-]+\.md`)

// checkIndex compares the README index table with the spec files on disk.
// It reads the first cell of each table row.
func checkIndex(dir string, specs []spec) []finding {
	readme := filepath.Join(dir, "README.md")
	data, err := os.ReadFile(readme)
	if err != nil {
		if len(specs) == 0 {
			return nil
		}
		return []finding{{"missing-readme", readme, "spec index README.md does not exist"}}
	}
	onDisk := map[string]bool{}
	for _, s := range specs {
		onDisk[filepath.Base(s.file)] = true
	}
	indexed := map[string]bool{}
	var findings []finding
	for i, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(trim, "|"), "|")
		name := mdFileRe.FindString(cells[0])
		if name == "" || name == "README.md" || name == "TEMPLATE.md" {
			continue
		}
		indexed[name] = true
		if !onDisk[name] {
			findings = append(findings, finding{"stale-readme-row", fmt.Sprintf("%s:%d", readme, i+1),
				name + " is indexed but does not exist"})
		}
	}
	for name := range onDisk {
		if !indexed[name] {
			findings = append(findings, finding{"missing-readme-row", readme, name + " has no row in the index"})
		}
	}
	return findings
}
