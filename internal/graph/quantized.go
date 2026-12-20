package graph

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/Nextmind-srl/dens-lang/internal/parser2"
)

// CountTokensConservative returns a conservative BPE-aligned token estimate
// for Dens/Go code so --budget acts as a dependable upper bound instead of
// undercounting punctuation-dense syntax (unlike naive char/4).
func CountTokensConservative(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	runes := []rune(text)
	n := len(runes)
	tokens := 0
	i := 0
	for i < n {
		r := runes[i]
		if r == ' ' || r == '\t' || r == '\r' {
			i++
			continue
		}
		if r == '\n' {
			tokens++
			i++
			continue
		}
		if unicode.IsLetter(r) || r == '_' {
			start := i
			i++
			for i < n && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
			}
			l := i - start
			tokens += (l + 3) / 4
			continue
		}
		if unicode.IsDigit(r) {
			start := i
			i++
			for i < n && (unicode.IsDigit(runes[i]) || runes[i] == '.' || runes[i] == '_') {
				i++
			}
			l := i - start
			tokens += (l + 2) / 3
			continue
		}
		if i+1 < n {
			two := string(runes[i : i+2])
			switch two {
			case ":=", "->", "=>", "??", "!!", "==", "!=", "<=", ">=", "&&", "||", "+=", "-=", "<-", "..":
				tokens++
				i += 2
				continue
			}
		}
		tokens++
		i++
	}
	// +10% safety headroom so BPE cl100k_base practically never exceeds estimate
	est := int(math.Ceil(float64(tokens) * 1.10))
	if est < 1 {
		return 1
	}
	return est
}

// ContractCard summarizes a Dens function's static contract at Level-of-Detail 1.
type ContractCard struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Signature string   `json:"signature"`
	Fails     []string `json:"fails,omitempty"`
	Stores    []string `json:"stores,omitempty"`
	UsesTX    bool     `json:"uses_tx,omitempty"`
	Partial   bool     `json:"partial,omitempty"` // true if unanalyzed raw Go or external Go calls are present
	Formatted string   `json:"formatted"`
}

// QuantizedOpts configures surgical LOD extraction with a strict token budget.
type QuantizedOpts struct {
	Budget  int
	EditSig bool
}

// QuantizedItem is one node included in a quantized context slice.
type QuantizedItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	End    int    `json:"end_line"`
	Hop    int    `json:"hop"`
	LOD    int    `json:"lod"`  // 0 = full source, 1 = contract card / signature
	Role   string `json:"role"` // target | type | caller | callee
	Body   string `json:"body"`
	Tokens int    `json:"tokens"`
}

// QuantizedResult captures the budgeted Hop-0/Hop-1 context and omitted manifest.
type QuantizedResult struct {
	Symbol           string          `json:"symbol"`
	Budget           int             `json:"budget"`
	EditSig          bool            `json:"edit_sig"`
	UsedTokens       int             `json:"used_tokens"`
	FullRepoTokens   int             `json:"full_repo_tokens"`
	TargetOverBudget bool            `json:"target_over_budget,omitempty"`
	Items            []QuantizedItem `json:"items"`
	Omitted          []string        `json:"omitted,omitempty"`
}

var analyzedStdlibPkgs = map[string]bool{
	"J": true, "SH": true, "NET": true, "LOG": true, "AUTH": true,
	"fmt": true, "strings": true, "strconv": true, "math": true, "sort": true,
	"time": true, "errors": true, "bytes": true, "filepath": true, "path": true,
	"os": true, "io": true, "sync": true, "atomic": true, "http": true,
	"json": true, "regexp": true, "crypto": true, "sha256": true, "hmac": true,
	"hex": true, "base64": true, "url": true, "slices": true, "maps": true, "log": true,
}

func collectDensFiles(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{target}, nil
	}
	var files []string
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
	sort.Strings(files)
	return files, nil
}

// BuildContractCards parses target using parser2 and builds honest LOD-1 cards
// for all declared functions.
func BuildContractCards(target string) (map[string]*ContractCard, error) {
	files, err := collectDensFiles(target)
	if err != nil {
		return nil, err
	}
	mod := &parser2.Module{}
	for _, fp := range files {
		raw, err := os.ReadFile(fp)
		if err != nil {
			return nil, err
		}
		parser2.ParseFile(fp, string(raw), mod)
	}
	// Run Check so inference metadata stays consistent with parser2.
	_ = parser2.Check(mod)

	storePrefixes := map[string]bool{}
	for _, st := range mod.Stores {
		for _, op := range []string{"Save", "Get", "List", "Delete", "Count"} {
			storePrefixes[op+st.TypeName] = true
			storePrefixes[op+st.TypeName+"Tx"] = true
		}
	}
	knownLocalsBase := map[string]bool{}
	for _, vd := range mod.Vars {
		knownLocalsBase[vd.Name] = true
	}
	for _, cd := range mod.Consts {
		knownLocalsBase[cd.Name] = true
	}

	cards := make(map[string]*ContractCard, len(mod.Funcs))
	for _, fn := range mod.Funcs {
		cc := buildFuncCard(fn, storePrefixes, knownLocalsBase)
		cards[fn.Name] = cc
	}
	return cards, nil
}

func formatFuncSignature(fn *parser2.FuncDecl) string {
	var params []string
	for _, p := range fn.Params {
		if p.Type != "" {
			params = append(params, p.Name+":"+p.Type)
		} else {
			params = append(params, p.Name)
		}
	}
	sig := fmt.Sprintf("F %s(%s)", fn.Name, strings.Join(params, ", "))
	if fn.Return != "" {
		sig += "->" + fn.Return
	}
	return sig
}

func buildFuncCard(fn *parser2.FuncDecl, storeFuncs, baseVars map[string]bool) *ContractCard {
	cc := &ContractCard{
		ID:        fn.Name,
		Kind:      "F",
		Signature: formatFuncSignature(fn),
	}
	locals := map[string]bool{}
	for k, v := range baseVars {
		locals[k] = v
	}
	for _, p := range fn.Params {
		locals[p.Name] = true
	}

	failSeen := map[string]bool{}
	storeSeen := map[string]bool{}
	addFail := func(code string) {
		if !failSeen[code] {
			failSeen[code] = true
			cc.Fails = append(cc.Fails, code)
		}
	}

	var walkExpr func(ex parser2.Expr)
	var walkStmts func(stmts []parser2.Stmt)

	walkExpr = func(ex parser2.Expr) {
		if ex == nil {
			return
		}
		switch e := ex.(type) {
		case *parser2.UnaryExpr:
			walkExpr(e.X)
		case *parser2.BinaryExpr:
			walkExpr(e.Left)
			walkExpr(e.Right)
		case *parser2.CoalesceExpr:
			walkExpr(e.Left)
			walkExpr(e.Right)
		case *parser2.BangExpr:
			addFail("err")
			walkExpr(e.X)
		case *parser2.FieldExpr:
			walkExpr(e.X)
		case *parser2.IndexExpr:
			walkExpr(e.X)
			walkExpr(e.Index)
			walkExpr(e.High)
		case *parser2.CompLitExpr:
			for _, el := range e.Elems {
				walkExpr(el.Val)
			}
		case *parser2.MatchExpr:
			for _, arm := range e.Arms {
				walkExpr(arm.Cond)
				walkExpr(arm.Val)
			}
		case *parser2.CatchExpr:
			walkExpr(e.X)
			walkExpr(e.Handler)
		case *parser2.LambdaExpr:
			walkExpr(e.Body)
		case *parser2.TypeAssertExpr:
			walkExpr(e.X)
		case *parser2.FuncLitExpr:
			walkStmts(e.Body)
		case *parser2.PipeExpr:
			walkExpr(e.Source)
			for _, st := range e.Stages {
				for _, a := range st.Args {
					walkExpr(a)
				}
			}
		case *parser2.CallExpr:
			if id, ok := e.Fun.(*parser2.IdentExpr); ok {
				if storeFuncs[id.Name] && !storeSeen[id.Name] {
					storeSeen[id.Name] = true
					cc.Stores = append(cc.Stores, id.Name)
				}
			} else if fe, ok := e.Fun.(*parser2.FieldExpr); ok && fe.X != nil {
				if pkg, ok := fe.X.(*parser2.IdentExpr); ok {
					full := pkg.Name + "." + fe.Field
					if full == "errors.New" || full == "fmt.Errorf" {
						addFail("err")
					} else if !locals[pkg.Name] && !analyzedStdlibPkgs[pkg.Name] {
						cc.Partial = true
					}
				}
				walkExpr(fe.X)
			} else {
				walkExpr(e.Fun)
			}
			for _, a := range e.Args {
				walkExpr(a)
			}
		}
	}

	walkStmts = func(stmts []parser2.Stmt) {
		for _, st := range stmts {
			switch s := st.(type) {
			case *parser2.FailStmt:
				if s.Status > 0 {
					addFail(fmt.Sprintf("%d", s.Status))
				} else {
					addFail("err")
				}
				walkExpr(s.Cond)
				walkExpr(s.Msg)
			case *parser2.ReturnStmt:
				walkExpr(s.Cond)
				walkExpr(s.Value)
				for _, extra := range s.Values {
					walkExpr(extra)
				}
				if s.IsDirectErrReturn {
					addFail("err")
				}
			case *parser2.AssignStmt:
				for _, r := range s.Right {
					walkExpr(r)
				}
				if s.Op == parser2.TokDefine {
					for _, l := range s.Left {
						if id, ok := l.(*parser2.IdentExpr); ok {
							locals[id.Name] = true
						}
					}
				}
				for _, l := range s.Left {
					walkExpr(l)
				}
			case *parser2.BlockStmt:
				if s.Kind == "tx" {
					cc.UsesTX = true
				}
				walkExpr(s.Arg)
				walkExpr(s.Cond)
				walkStmts(s.Stmts)
				walkStmts(s.ElseStmts)
			case *parser2.ExprStmt:
				walkExpr(s.Expr)
			case *parser2.RawStmt:
				cc.Partial = true
			case *parser2.CaseStmt:
				for _, ex := range s.Exprs {
					walkExpr(ex)
				}
			case *parser2.IncDecStmt:
				walkExpr(s.X)
			}
		}
	}

	walkStmts(fn.Body)
	sort.Strings(cc.Fails)
	sort.Strings(cc.Stores)

	parts := []string{"// CARD " + cc.Signature}
	parts = append(parts, "fails=["+strings.Join(cc.Fails, ",")+"]")
	if len(cc.Stores) > 0 {
		parts = append(parts, "store=["+strings.Join(cc.Stores, ",")+"]")
	}
	if cc.UsesTX {
		parts = append(parts, "tx=yes")
	}
	if cc.Partial {
		parts = append(parts, "partial (raw Go)")
	}
	cc.Formatted = strings.Join(parts, " | ")
	return cc
}

func isTypeLikeKind(kind string) bool {
	return kind == "T" || kind == "FSM" || kind == "CRUD" || kind == "QUERY" || kind == "HTTP_DEFAULTS"
}

// ExtractQuantized computes a budget-bounded Hop-0 / Hop-1 LOD slice around symbol.
func (g *Graph) ExtractQuantized(symbol string, opts QuantizedOpts) (*QuantizedResult, error) {
	target, ok := g.Nodes[symbol]
	if !ok {
		return nil, fmt.Errorf("symbol %q not found in Dens graph", symbol)
	}
	if opts.Budget <= 0 {
		opts.Budget = 1500
	}

	cards, _ := BuildContractCards(g.Root)

	fullRepoTokens := 0
	for _, n := range g.Nodes {
		fullRepoTokens += CountTokensConservative(n.Source)
	}

	res := &QuantizedResult{
		Symbol:         symbol,
		Budget:         opts.Budget,
		EditSig:        opts.EditSig,
		FullRepoTokens: fullRepoTokens,
	}

	included := map[string]bool{symbol: true}
	targetTokens := CountTokensConservative(target.Source)
	res.Items = append(res.Items, QuantizedItem{
		ID:     target.ID,
		Kind:   target.Kind,
		File:   target.File,
		Line:   target.StartLine,
		End:    target.EndLine,
		Hop:    0,
		LOD:    0,
		Role:   "target",
		Body:   target.Source,
		Tokens: targetTokens,
	})
	res.UsedTokens += targetTokens
	if targetTokens > opts.Budget {
		res.TargetOverBudget = true
	}

	// Partition Hop-1 neighbors
	var typeNodes, calleeNodes, callerNodes []*Node
	for _, depID := range target.Deps {
		if dn, exists := g.Nodes[depID]; exists && !included[depID] {
			if isTypeLikeKind(dn.Kind) {
				typeNodes = append(typeNodes, dn)
			} else {
				calleeNodes = append(calleeNodes, dn)
			}
		}
	}
	if callers, err := g.Callers(symbol); err == nil {
		for _, cn := range callers {
			if !included[cn.ID] {
				callerNodes = append(callerNodes, cn)
			}
		}
	}

	sortNodesStable(typeNodes)
	sortNodesStable(calleeNodes)
	sortNodesStable(callerNodes)

	type candidate struct {
		node *Node
		lod  int
		role string
	}
	var ordered []candidate
	if opts.EditSig {
		for _, n := range callerNodes {
			ordered = append(ordered, candidate{node: n, lod: 0, role: "caller"})
		}
		for _, n := range typeNodes {
			ordered = append(ordered, candidate{node: n, lod: 0, role: "type"})
		}
		for _, n := range calleeNodes {
			ordered = append(ordered, candidate{node: n, lod: 1, role: "callee"})
		}
	} else {
		for _, n := range typeNodes {
			ordered = append(ordered, candidate{node: n, lod: 0, role: "type"})
		}
		for _, n := range calleeNodes {
			ordered = append(ordered, candidate{node: n, lod: 1, role: "callee"})
		}
		for _, n := range callerNodes {
			ordered = append(ordered, candidate{node: n, lod: 1, role: "caller"})
		}
	}

	omittedSet := map[string]bool{}
	var omitted []string
	addOmitted := func(id string) {
		if !included[id] && !omittedSet[id] {
			omittedSet[id] = true
			omitted = append(omitted, id)
		}
	}

	for _, c := range ordered {
		if included[c.node.ID] {
			continue
		}
		lod := c.lod
		body := nodeBodyAtLOD(c.node, lod, cards)
		tok := CountTokensConservative(body)
		// Under --edit-sig, if a caller's full body exceeds remaining budget, fall back to its LOD-1 card.
		if lod == 0 && res.UsedTokens+tok > opts.Budget && c.role == "caller" {
			cardBody := nodeBodyAtLOD(c.node, 1, cards)
			cardTok := CountTokensConservative(cardBody)
			if res.UsedTokens+cardTok <= opts.Budget {
				lod = 1
				body = cardBody
				tok = cardTok
			}
		}
		if res.TargetOverBudget || res.UsedTokens+tok > opts.Budget {
			addOmitted(c.node.ID)
			continue
		}
		included[c.node.ID] = true
		res.UsedTokens += tok
		res.Items = append(res.Items, QuantizedItem{
			ID:     c.node.ID,
			Kind:   c.node.Kind,
			File:   c.node.File,
			Line:   c.node.StartLine,
			End:    c.node.EndLine,
			Hop:    1,
			LOD:    lod,
			Role:   c.role,
			Body:   body,
			Tokens: tok,
		})
	}

	// Collect reachable Hop-2+ symbols not already included so the LLM knows what was omitted.
	if reach, err := g.ExtractContext(symbol); err == nil {
		for _, rn := range reach {
			addOmitted(rn.ID)
		}
	}
	res.Omitted = omitted
	return res, nil
}

func nodeBodyAtLOD(n *Node, lod int, cards map[string]*ContractCard) string {
	if lod == 0 {
		return n.Source
	}
	if cards != nil {
		if cc, ok := cards[n.ID]; ok && cc.Formatted != "" {
			return cc.Formatted
		}
	}
	if n.Signature != "" {
		return "// CARD " + n.Signature
	}
	return n.Source
}

func sortNodesStable(nodes []*Node) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].File != nodes[j].File {
			return nodes[i].File < nodes[j].File
		}
		if nodes[i].StartLine != nodes[j].StartLine {
			return nodes[i].StartLine < nodes[j].StartLine
		}
		return nodes[i].ID < nodes[j].ID
	})
}

// FormatQuantized renders a deterministic, LLM-ready quantized context block.
func FormatQuantized(res *QuantizedResult) string {
	var sb strings.Builder
	mode := "HOP-1 LOD"
	if res.EditSig {
		mode = "EDIT-SIG (CALLERS-FIRST)"
	}
	fmt.Fprintf(&sb, "// === DENS QUANTIZED CONTEXT [%s]: %s (%d items, budget %d/%d tokens) ===\n",
		mode, res.Symbol, len(res.Items), res.UsedTokens, res.Budget)
	if res.TargetOverBudget {
		fmt.Fprintf(&sb, "// WARNING: target %s alone (%d tokens) exceeds budget (%d tokens); Hop-1 neighbors omitted.\n",
			res.Symbol, res.UsedTokens, res.Budget)
	}
	for _, it := range res.Items {
		fmt.Fprintf(&sb, "// [HOP-%d LOD-%d %s | %s] %s (%s:%d-%d) (~%d tok)\n%s\n",
			it.Hop, it.LOD, strings.ToUpper(it.Role), it.Kind, it.ID, filepath.Base(it.File), it.Line, it.End, it.Tokens, it.Body)
	}
	if len(res.Omitted) > 0 {
		fmt.Fprintf(&sb, "// OMITTED (%d reachable nodes outside budget): %s\n", len(res.Omitted), strings.Join(res.Omitted, ", "))
	}
	savedPct := 0.0
	if res.FullRepoTokens > 0 {
		savedPct = (1.0 - float64(res.UsedTokens)/float64(res.FullRepoTokens)) * 100.0
	}
	fmt.Fprintf(&sb, "// Context size: ~%d tokens vs ~%d full repo (%.1f%% context saved)\n",
		res.UsedTokens, res.FullRepoTokens, savedPct)
	return sb.String()
}
