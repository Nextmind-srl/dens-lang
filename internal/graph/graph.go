package graph

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/Nextmind-srl/dens-lang/internal/parser"
)

type Node struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"` // T | FSM | F | HTTP | CRUD | ROUTE | TEST | GO
	Module    string   `json:"module"`
	File      string   `json:"file"`
	StartLine int      `json:"start_line"`
	EndLine   int      `json:"end_line"`
	Signature string   `json:"signature,omitempty"`
	Effects   []string `json:"effects,omitempty"`
	Deps      []string `json:"deps,omitempty"`
	WritesFSM []string `json:"writes_fsm,omitempty"`
	Source    string   `json:"source"`
}

type Graph struct {
	Root  string           `json:"root"`
	Nodes map[string]*Node `json:"nodes"`
}

var (
	reIdent    = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\b`)
	reFieldSet = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_]*)\s*=[^=]`)
)

func sliceRawLines(lines []string, startLine, endLine int, fallback string) string {
	if startLine < 1 || endLine < startLine || startLine > len(lines) {
		return fallback
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	return strings.Join(lines[startLine-1:endLine], "\n")
}

func extractSignature(kind, src string) string {
	first := src
	if idx := strings.IndexByte(first, '\n'); idx >= 0 {
		first = first[:idx]
	}
	first = strings.TrimSpace(first)
	if kind == "F" || kind == "TEST" || kind == "ROUTE" {
		if b := strings.IndexByte(first, '{'); b >= 0 {
			first = strings.TrimSpace(first[:b])
		}
	}
	return first
}

// stripStringsAndComments removes string/rune literals and // line comments so
// dependency & FSM-write scanning never triggers false positives on literal text.
func stripStringsAndComments(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inQuote != 0 {
			if c == '\n' {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
			if inQuote == '`' {
				if c == '`' {
					inQuote = 0
				}
				continue
			}
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) && src[i] == '\n' {
				out.WriteByte('\n')
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			inQuote = c
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}

func pascalCase(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// Build scans a single .dens file or a directory of .dens files and constructs the dependency DAG.
func Build(target string) (*Graph, error) {
	g := &Graph{Root: target, Nodes: map[string]*Node{}}
	var files []string
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		files = []string{target}
	} else {
		err = filepath.Walk(target, func(p string, fi os.FileInfo, e error) error {
			if e != nil || fi.IsDir() {
				return nil
			}
			if strings.HasSuffix(strings.ToLower(p), ".dens") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)

	// Track FSM names and struct fields whose type is an FSM (both camelCase and PascalCase)
	fsmNames := map[string]bool{}
	fsmFields := map[string][]string{} // fieldName -> []fsmName

	// Pass 1: register all top-level symbols with exact indentation-preserving source
	for _, fp := range files {
		raw, err := os.ReadFile(fp)
		if err != nil {
			return nil, err
		}
		rawStr := strings.ReplaceAll(string(raw), "\r\n", "\n")
		rawLines := strings.Split(rawStr, "\n")
		ast, err := parser.Parse(rawStr, filepath.Base(fp))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fp, err)
		}
		for _, fsm := range ast.FSMs {
			fsmNames[fsm.Name] = true
			src := sliceRawLines(rawLines, fsm.Line, fsm.Line, fsm.RawLine)
			g.Nodes[fsm.Name] = &Node{
				ID: fsm.Name, Kind: "FSM", Module: ast.Module, File: fp,
				StartLine: fsm.Line, EndLine: fsm.Line,
				Signature: extractSignature("FSM", src), Source: src,
			}
		}
		for _, td := range ast.Types {
			src := sliceRawLines(rawLines, td.Line, td.Line, td.RawLine)
			g.Nodes[td.Name] = &Node{
				ID: td.Name, Kind: "T", Module: ast.Module, File: fp,
				StartLine: td.Line, EndLine: td.Line,
				Signature: extractSignature("T", src), Source: src,
			}
		}
		for _, fn := range ast.Funcs {
			src := sliceRawLines(rawLines, fn.StartLine, fn.EndLine, fn.RawBlock)
			g.Nodes[fn.Name] = &Node{
				ID: fn.Name, Kind: "F", Module: ast.Module, File: fp,
				StartLine: fn.StartLine, EndLine: fn.EndLine,
				Signature: extractSignature("F", src), Effects: fn.Effects, Source: src,
			}
		}
		for _, q := range ast.Queries {
			src := sliceRawLines(rawLines, q.Line, q.Line, q.RawLine)
			g.Nodes[q.Name] = &Node{
				ID: q.Name, Kind: "QUERY", Module: ast.Module, File: fp,
				StartLine: q.Line, EndLine: q.Line,
				Signature: extractSignature("QUERY", src), Effects: []string{"db"}, Source: src,
			}
		}
		httpDefID := ""
		if strings.TrimSpace(ast.HTTPDefaults) != "" {
			httpDefID = "HTTP_DEFAULTS_" + ast.Module
			defLine := 1
			for i, rl := range rawLines {
				if strings.HasPrefix(strings.TrimSpace(rl), "HTTP *") {
					defLine = i + 1
					break
				}
			}
			src := sliceRawLines(rawLines, defLine, defLine, "HTTP * "+ast.HTTPDefaults)
			g.Nodes[httpDefID] = &Node{
				ID: httpDefID, Kind: "HTTP_DEFAULTS", Module: ast.Module, File: fp,
				StartLine: defLine, EndLine: defLine,
				Signature: extractSignature("HTTP_DEFAULTS", src), Effects: []string{"net"}, Source: src,
			}
		}
		for _, hr := range ast.HTTPRtes {
			id := "HTTP_" + hr.Method + "_" + hr.Handler
			src := sliceRawLines(rawLines, hr.Line, hr.Line, hr.RawLine)
			var initDeps []string
			if httpDefID != "" {
				initDeps = []string{httpDefID}
			}
			g.Nodes[id] = &Node{
				ID: id, Kind: "HTTP", Module: ast.Module, File: fp,
				StartLine: hr.Line, EndLine: hr.Line,
				Signature: extractSignature("HTTP", src), Effects: []string{"net"}, Deps: initDeps, Source: src,
			}
		}
		for _, cr := range ast.CRUDs {
			id := "CRUD_" + cr.TypeName
			src := sliceRawLines(rawLines, cr.Line, cr.Line, cr.RawLine)
			g.Nodes[id] = &Node{
				ID: id, Kind: "CRUD", Module: ast.Module, File: fp,
				StartLine: cr.Line, EndLine: cr.Line,
				Signature: extractSignature("CRUD", src), Effects: []string{"db", "net"}, Source: src,
			}
		}
		for _, rt := range ast.Routes {
			id := "ROUTE_" + rt.Method + "_" + strings.Trim(strings.ReplaceAll(rt.Path, "/", "_"), "_")
			src := sliceRawLines(rawLines, rt.StartLine, rt.EndLine, rt.RawBlock)
			g.Nodes[id] = &Node{
				ID: id, Kind: "ROUTE", Module: ast.Module, File: fp,
				StartLine: rt.StartLine, EndLine: rt.EndLine,
				Signature: extractSignature("ROUTE", src), Effects: []string{"net"}, Source: src,
			}
		}
		for idxRg, rg := range ast.RawGo {
			id := fmt.Sprintf("GO_%s_%d", ast.Module, idxRg+1)
			src := sliceRawLines(rawLines, rg.StartLine, rg.EndLine, rg.RawBlock)
			g.Nodes[id] = &Node{
				ID: id, Kind: "GO", Module: ast.Module, File: fp,
				StartLine: rg.StartLine, EndLine: rg.EndLine,
				Signature: extractSignature("GO", src), Source: src,
			}
		}
		for _, ts := range ast.Tests {
			id := "TEST_" + ts.Name
			src := sliceRawLines(rawLines, ts.StartLine, ts.EndLine, ts.RawBlock)
			g.Nodes[id] = &Node{
				ID: id, Kind: "TEST", Module: ast.Module, File: fp,
				StartLine: ts.StartLine, EndLine: ts.EndLine,
				Signature: extractSignature("TEST", src), Source: src,
			}
		}
		// Collect FSM-typed struct fields after all FSMs in this file are registered
		for _, td := range ast.Types {
			for _, f := range td.Fields {
				ft := strings.TrimPrefix(strings.TrimSpace(f.Type), "*")
				if fsmNames[ft] {
					for _, fnName := range []string{f.Name, pascalCase(f.Name)} {
						fsmFields[fnName] = appendUnique(fsmFields[fnName], ft)
					}
				}
			}
		}
	}

	// Pass 2: resolve symbol dependencies and direct FSM field writes (ignoring strings/comments)
	for id, node := range g.Nodes {
		clean := stripStringsAndComments(node.Source)
		seen := map[string]bool{id: true}
		for _, d := range node.Deps {
			seen[d] = true
		}
		for _, tok := range reIdent.FindAllString(clean, -1) {
			if seen[tok] {
				continue
			}
			if _, exists := g.Nodes[tok]; exists {
				seen[tok] = true
				node.Deps = append(node.Deps, tok)
			}
		}
		sort.Strings(node.Deps)

		if node.Kind == "F" || node.Kind == "ROUTE" || node.Kind == "TEST" {
			seenW := map[string]bool{}
			for _, m := range reFieldSet.FindAllStringSubmatch(clean, -1) {
				fld := m[1]
				if fsms, ok := fsmFields[fld]; ok {
					for _, fsmName := range fsms {
						tag := fsmName + "." + fld
						if !seenW[tag] {
							seenW[tag] = true
							node.WritesFSM = append(node.WritesFSM, tag)
						}
					}
				}
			}
			sort.Strings(node.WritesFSM)
		}
	}
	return g, nil
}

func appendUnique(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

// Callers returns every node that references symbol in Deps or writes directly to an FSM field of symbol.
func (g *Graph) Callers(symbol string) ([]*Node, error) {
	if _, ok := g.Nodes[symbol]; !ok {
		return nil, fmt.Errorf("symbol %q not found in Dens graph", symbol)
	}
	prefix := symbol + "."
	var out []*Node
	for _, node := range g.Nodes {
		if node.ID == symbol {
			continue
		}
		matched := false
		for _, d := range node.Deps {
			if d == symbol {
				matched = true
				break
			}
		}
		if !matched {
			for _, w := range node.WritesFSM {
				if strings.HasPrefix(w, prefix) {
					matched = true
					break
				}
			}
		}
		if matched {
			out = append(out, node)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].StartLine < out[j].StartLine
	})
	return out, nil
}

// ExtractContext performs surgical BFS from symbol and returns only the exact subgraph nodes
// needed by an LLM to reason about or patch that symbol.
func (g *Graph) ExtractContext(symbol string) ([]*Node, error) {
	start, ok := g.Nodes[symbol]
	if !ok {
		return nil, fmt.Errorf("symbol %q not found in Dens graph", symbol)
	}
	visited := map[string]bool{}
	queue := []*Node{start}
	var result []*Node
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur.ID] {
			continue
		}
		visited[cur.ID] = true
		result = append(result, cur)
		for _, dep := range cur.Deps {
			if dn, exists := g.Nodes[dep]; exists && !visited[dep] {
				queue = append(queue, dn)
			}
		}
	}
	// Stable order: FSM -> T -> QUERY -> F -> HTTP_DEFAULTS -> HTTP -> others
	order := map[string]int{"FSM": 1, "T": 2, "QUERY": 3, "F": 4, "HTTP_DEFAULTS": 5, "HTTP": 6, "CRUD": 7, "ROUTE": 8, "TEST": 9}
	sort.Slice(result, func(i, j int) bool {
		if order[result[i].Kind] != order[result[j].Kind] {
			return order[result[i].Kind] < order[result[j].Kind]
		}
		return result[i].StartLine < result[j].StartLine
	})
	return result, nil
}
