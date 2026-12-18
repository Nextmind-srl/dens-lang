package parser2

import (
	"fmt"
	"strconv"
	"strings"
)

type Parser struct {
	file  string
	lines []string
	toks  []Token
	pos   int
	diags []Diagnostic
}

// ParseFile lexes and parses a single .dens file, appending declarations into mod.
func ParseFile(file, src string, mod *Module) []Diagnostic {
	toks, lines := Lex(file, src)
	if mod.Sources == nil {
		mod.Sources = map[string][]string{}
	}
	mod.Sources[file] = lines
	p := &Parser{file: file, lines: lines, toks: toks}
	p.parseTopLevel(mod)
	return p.diags
}

func (p *Parser) peek(off int) Token {
	idx := p.pos + off
	if idx < 0 {
		idx = 0
	}
	if idx >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[idx]
}

func (p *Parser) cur() Token { return p.peek(0) }

func (p *Parser) next() Token {
	t := p.cur()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *Parser) skipNewlines() {
	for p.cur().Kind == TokNewline || p.cur().Kind == TokSemi {
		p.next()
	}
}

func (p *Parser) skipToEOL() {
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		p.next()
	}
}

func (p *Parser) skipBalanced(openK, closeK TokKind) {
	if p.cur().Kind != openK {
		return
	}
	depth := 0
	for p.cur().Kind != TokEOF {
		if p.cur().Kind == openK {
			depth++
		} else if p.cur().Kind == closeK {
			depth--
			p.next()
			if depth == 0 {
				return
			}
			continue
		}
		p.next()
	}
}

func (p *Parser) err(code string, sp Span, msg, hint string) {
	srcLine := ""
	if sp.Line >= 1 && sp.Line <= len(p.lines) {
		srcLine = p.lines[sp.Line-1]
	}
	p.diags = append(p.diags, Diagnostic{
		Code:    code,
		Level:   "error",
		Span:    sp,
		Message: msg,
		Hint:    hint,
		SrcLine: srcLine,
	})
}

func (p *Parser) parseTopLevel(mod *Module) {
	for {
		p.skipNewlines()
		t := p.cur()
		if t.Kind == TokEOF {
			return
		}
		if t.Kind != TokIdent {
			p.skipToEOL()
			continue
		}
		switch t.Lit {
		case "M":
			p.next()
			if p.cur().Kind == TokIdent {
				mod.Name = p.next().Lit
			}
			p.skipToEOL()
		case "I", "USE", "QUERY":
			// Skip single-line or braced multi-line decls in prototype
			p.next()
			for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
				if p.cur().Kind == TokLBrace {
					p.skipBalanced(TokLBrace, TokRBrace)
					break
				}
				p.next()
			}
		case "T":
			if td := p.parseTypeDecl(); td != nil {
				mod.Types = append(mod.Types, td)
			}
		case "FSM":
			if fd := p.parseFSMDecl(); fd != nil {
				mod.FSMs = append(mod.FSMs, fd)
			}
		case "STORE":
			if sd := p.parseStoreDecl(); sd != nil {
				mod.Stores = append(mod.Stores, sd)
			}
		case "HTTP":
			if rt := p.parseHTTPRoute(mod); rt != nil {
				mod.Routes = append(mod.Routes, rt)
			}
		case "VAR":
			if vd := p.parseVarDecl(); vd != nil {
				mod.Vars = append(mod.Vars, vd)
			}
		case "const":
			p.parseConstDecl(mod)
		case "F":
			if fn := p.parseFuncDecl(); fn != nil {
				mod.Funcs = append(mod.Funcs, fn)
			}
		case "type":
			// Register top-level raw Go `type Name ...` declarations so E017 recognizes them as valid types
			start := p.next() // type
			if p.cur().Kind == TokIdent {
				mod.Types = append(mod.Types, &TypeDecl{Name: p.next().Lit, Span: start.Span})
			}
			for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
				if p.cur().Kind == TokLBrace {
					p.skipBalanced(TokLBrace, TokRBrace)
					break
				}
				p.next()
			}
		case "TEST":
			if td := p.parseTestDecl(); td != nil {
				mod.Tests = append(mod.Tests, td)
			}
		default:
			p.skipToEOL()
		}
	}
}

func (p *Parser) parseTypeDecl() *TypeDecl {
	start := p.next() // T
	if p.cur().Kind != TokIdent {
		p.err("E010", p.cur().Span, "expected type name after T", "example: T Todo(id:i, title:s)")
		p.skipToEOL()
		return nil
	}
	name := p.next().Lit
	td := &TypeDecl{Name: name, Span: start.Span}
	if p.cur().Kind != TokLParen {
		p.skipToEOL()
		return td
	}
	p.next() // (
	for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
		p.skipNewlines()
		if p.cur().Kind == TokRParen {
			break
		}
		if p.cur().Kind != TokIdent {
			p.next()
			continue
		}
		fTok := p.next()
		fType := ""
		if p.cur().Kind == TokColon {
			p.next()
			fType = p.readTypeExpr()
		}
		// Optional validation brackets [...]
		if p.cur().Kind == TokLBrack {
			p.skipBalanced(TokLBrack, TokRBrack)
		}
		td.Fields = append(td.Fields, FieldDecl{Name: fTok.Lit, Type: fType, Span: fTok.Span})
		if p.cur().Kind == TokComma {
			p.next()
		}
	}
	if p.cur().Kind == TokRParen {
		p.next()
	}
	return td
}

func (p *Parser) parseFSMDecl() *FSMDecl {
	start := p.next() // FSM
	if p.cur().Kind != TokIdent {
		p.skipToEOL()
		return nil
	}
	fd := &FSMDecl{Name: p.next().Lit, Span: start.Span}
	if p.cur().Kind == TokLParen {
		p.next()
		for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
			if p.cur().Kind == TokIdent {
				fd.States = append(fd.States, p.next().Lit)
			} else {
				p.next()
			}
		}
		if p.cur().Kind == TokRParen {
			p.next()
		}
	}
	for p.cur().Kind != TokLBrace && p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		p.next()
	}
	if p.cur().Kind == TokLBrace {
		p.skipBalanced(TokLBrace, TokRBrace)
	}
	return fd
}

func (p *Parser) parseStoreDecl() *StoreDecl {
	start := p.next() // STORE
	if p.cur().Kind != TokIdent {
		p.err("E011", p.cur().Span, "expected type name after STORE", "example: STORE Todo in db as \"todos\"")
		p.skipToEOL()
		return nil
	}
	tTok := p.next()
	sd := &StoreDecl{TypeName: tTok.Lit, Span: tTok.Span}
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		if p.cur().Kind == TokIdent && p.cur().Lit == "in" {
			p.next()
			if p.cur().Kind == TokIdent {
				sd.DBVar = p.next().Lit
			}
			continue
		}
		if p.cur().Kind == TokIdent && p.cur().Lit == "as" {
			p.next()
			if p.cur().Kind == TokString {
				sd.TableName = strings.Trim(p.next().Lit, "\"")
			}
			continue
		}
		if p.cur().Kind == TokIdent && p.cur().Lit == "dialect" && p.peek(1).Kind == TokEq {
			p.next()
			p.next()
			if p.cur().Kind == TokIdent {
				sd.Dialect = p.next().Lit
			}
			continue
		}
		p.next()
	}
	_ = start
	return sd
}

var validHTTPMethods = map[string]bool{
	"G": true, "P": true, "U": true, "D": true, "H": true, "O": true,
	"GET": true, "POST": true, "PUT": true, "DELETE": true, "PATCH": true, "HEAD": true, "OPTIONS": true,
}

func (p *Parser) parseHTTPRoute(mod *Module) *HTTPRoute {
	p.next() // HTTP
	// Module-wide HTTP defaults: `HTTP * [lock]`
	if p.cur().Kind == TokStar {
		p.next()
		for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
			if p.cur().Kind == TokIdent && p.cur().Lit == "lock" {
				mod.DefaultHTTPLock = true
			}
			p.next()
		}
		return nil
	}
	mTok := p.cur()
	if mTok.Kind != TokIdent || !validHTTPMethods[mTok.Lit] {
		p.err("E006", mTok.Span,
			fmt.Sprintf("invalid HTTP method %q", mTok.Lit),
			"use GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS (or shorthand G/P/U/D)")
		p.skipToEOL()
		return nil
	}
	p.next()
	// Path: collect tokens until whitespace-separated handler ident (starts with /)
	var pathBuf strings.Builder
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		// Stop before handler identifier: path tokens are /, :, ident, -, ., ...
		if p.cur().Kind == TokIdent && pathBuf.Len() > 0 && p.peek(-1).Span.Line == p.cur().Span.Line {
			prev := p.peek(-1)
			if p.cur().Span.Col > prev.Span.Col+prev.Span.Length {
				break
			}
		}
		pathBuf.WriteString(p.next().Lit)
	}
	if p.cur().Kind != TokIdent {
		p.err("E006", p.cur().Span, "expected handler function name after HTTP path", "example: HTTP POST /todos addTodo [status=201]")
		p.skipToEOL()
		return nil
	}
	hTok := p.next()
	locked := false
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		if p.cur().Kind == TokIdent && p.cur().Lit == "lock" {
			locked = true
		}
		p.next()
	}
	return &HTTPRoute{Method: mTok.Lit, Path: pathBuf.String(), Handler: hTok.Lit, Locked: locked, Span: hTok.Span}
}

func (p *Parser) parseVarDecl() *VarDecl {
	p.next() // VAR
	if p.cur().Kind != TokIdent {
		p.skipToEOL()
		return nil
	}
	nTok := p.next()
	vd := &VarDecl{Name: nTok.Lit, Span: nTok.Span}
	if p.cur().Kind == TokColon {
		p.next()
		vd.Type = p.readTypeExpr()
	}
	if p.cur().Kind == TokEq {
		p.next()
		vd.Init = p.parseExpr(0)
	}
	p.skipToEOL()
	return vd
}

func (p *Parser) parseConstDecl(mod *Module) {
	p.next() // const
	if p.cur().Kind == TokLParen {
		p.next() // (
		lastType := ""
		for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
			p.skipNewlines()
			if p.cur().Kind == TokRParen || p.cur().Kind == TokEOF {
				break
			}
			if p.cur().Kind == TokIdent {
				nTok := p.next()
				typ := ""
				if p.cur().Kind != TokEq && p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
					typ = p.readTypeExpr()
					if typ != "" {
						lastType = typ
					}
				} else if lastType != "" && p.cur().Kind == TokNewline {
					typ = lastType
				}
				if typ != "" {
					mod.Consts = append(mod.Consts, &VarDecl{Name: nTok.Lit, Type: typ, Span: nTok.Span})
				}
			}
			p.skipToEOL()
		}
		if p.cur().Kind == TokRParen {
			p.next()
		}
		return
	}
	if p.cur().Kind == TokIdent {
		nTok := p.next()
		if p.cur().Kind != TokEq && p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
			typ := p.readTypeExpr()
			if typ != "" {
				mod.Consts = append(mod.Consts, &VarDecl{Name: nTok.Lit, Type: typ, Span: nTok.Span})
			}
		}
	}
	p.skipToEOL()
}

func (p *Parser) readTypeExpr() string {
	var b strings.Builder
	for {
		t := p.cur()
		switch t.Kind {
		case TokQMark, TokStar, TokDot, TokEllipsis, TokLArrow:
			b.WriteString(t.Lit)
			p.next()
		case TokIdent:
			if t.Lit == "chan" {
				b.WriteString("chan")
				p.next()
				if p.cur().Kind == TokLArrow {
					b.WriteString("<-")
					p.next()
				}
				b.WriteByte(' ')
				b.WriteString(p.readTypeExpr())
				return b.String()
			}
			// Handle Go function type `func(int64) bool` or `func(*Article) bool`
			if t.Lit == "func" && p.peek(1).Kind == TokLParen {
				b.WriteString("func")
				p.next()
				b.WriteString(p.readBalancedRaw(TokLParen, TokRParen))
				// Optional return type of func type
				if p.cur().Kind == TokIdent || p.cur().Kind == TokStar || p.cur().Kind == TokLBrack || p.cur().Kind == TokLParen {
					b.WriteByte(' ')
					if p.cur().Kind == TokLParen {
						b.WriteString(p.readBalancedRaw(TokLParen, TokRParen))
					} else {
						b.WriteString(p.readTypeExpr())
					}
				}
				return b.String()
			}
			b.WriteString(t.Lit)
			p.next()
		case TokLBrack:
			// []T or [N]T
			b.WriteString("[")
			p.next()
			for p.cur().Kind != TokRBrack && p.cur().Kind != TokEOF && p.cur().Kind != TokNewline {
				b.WriteString(p.next().Lit)
			}
			if p.cur().Kind == TokRBrack {
				b.WriteString("]")
				p.next()
			}
		case TokLBrace:
			// Dens map shorthand `{s:any}` or `?{s:any}` — ONLY if inside type (not function body `{`)
			if (b.Len() == 0 || b.String() == "?") && p.peek(1).Kind == TokIdent && p.peek(2).Kind == TokColon {
				b.WriteString("{")
				p.next()
				for p.cur().Kind != TokRBrace && p.cur().Kind != TokEOF {
					b.WriteString(p.next().Lit)
				}
				if p.cur().Kind == TokRBrace {
					b.WriteString("}")
					p.next()
				}
			} else {
				return b.String()
			}
		default:
			return b.String()
		}
		// Stop if next token is not part of a compound type
		nxt := p.cur()
		if nxt.Kind == TokComma || nxt.Kind == TokRParen || nxt.Kind == TokEq || nxt.Kind == TokNewline || nxt.Kind == TokEOF {
			return b.String()
		}
		if nxt.Kind == TokLBrace && !(b.String() == "?" && p.peek(1).Kind == TokIdent && p.peek(2).Kind == TokColon) {
			return b.String()
		}
		// Stop before validation `[...]` on a field decl (when type already has an ident, not `?`, `*`, `...`, `map`, `]`)
		cur := b.String()
		if nxt.Kind == TokLBrack && len(cur) > 0 &&
			!strings.HasSuffix(cur, "?") &&
			!strings.HasSuffix(cur, "*") &&
			!strings.HasSuffix(cur, "...") &&
			!strings.HasSuffix(cur, "map") &&
			!strings.HasSuffix(cur, "]") {
			return cur
		}
	}
}

func (p *Parser) parseFuncDecl() *FuncDecl {
	p.next() // F
	if p.cur().Kind != TokIdent {
		p.err("E012", p.cur().Span, "expected function name after F", "example: F addTodo(ctx:ReqCtx)->?any{ ... }")
		p.skipToEOL()
		return nil
	}
	nTok := p.next()
	fn := &FuncDecl{Name: nTok.Lit, Span: nTok.Span}
	if p.cur().Kind == TokLParen {
		p.next()
		for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
			p.skipNewlines()
			if p.cur().Kind == TokRParen {
				break
			}
			if p.cur().Kind == TokIdent {
				pTok := p.next()
				pType := ""
				if p.cur().Kind == TokColon {
					p.next()
					pType = p.readTypeExpr()
				}
				fn.Params = append(fn.Params, ParamDecl{Name: pTok.Lit, Type: pType, Span: pTok.Span})
			} else {
				p.next()
			}
			if p.cur().Kind == TokComma {
				p.next()
			}
		}
		if p.cur().Kind == TokRParen {
			p.next()
		}
	}
	if p.cur().Kind == TokArrow {
		p.next()
		// Handle tuple return `(T, U)` or single return `?T`
		if p.cur().Kind == TokLParen {
			var tb strings.Builder
			tb.WriteString("(")
			p.next()
			for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
				tb.WriteString(p.next().Lit)
			}
			if p.cur().Kind == TokRParen {
				tb.WriteString(")")
				p.next()
			}
			fn.Return = tb.String()
		} else {
			fn.Return = p.readTypeExpr()
		}
	}
	// Skip optional effects/memo tags until `{`
	for p.cur().Kind != TokLBrace && p.cur().Kind != TokEOF {
		p.next()
	}
	if p.cur().Kind == TokLBrace {
		fn.Body = p.parseBlockStmts()
	}
	return fn
}

func (p *Parser) parseBlockStmts() []Stmt {
	if p.cur().Kind != TokLBrace {
		return nil
	}
	p.next() // {
	var stmts []Stmt
	for {
		p.skipNewlines()
		if p.cur().Kind == TokRBrace || p.cur().Kind == TokEOF {
			break
		}
		st := p.parseStmt()
		if st != nil {
			stmts = append(stmts, st)
		}
	}
	if p.cur().Kind == TokRBrace {
		p.next()
	}
	return stmts
}

func (p *Parser) parseStmt() Stmt {
	t := p.cur()
	if t.Kind == TokIdent {
		switch t.Lit {
		case "FAIL":
			return p.parseFailStmt()
		case "R", "return":
			return p.parseReturnStmt()
		case "TX":
			return p.parseTXStmt()
		case "par", "spawn":
			if p.peek(1).Kind == TokLBrace {
				start := p.next()
				return &BlockStmt{Kind: start.Lit, Stmts: p.parseBlockStmts(), Span: start.Span}
			}
		case "retry", "timeout":
			if p.peek(1).Kind == TokLParen {
				save := p.pos
				start := p.next() // retry or timeout
				p.next()          // (
				arg := p.parseExpr(0)
				if p.cur().Kind == TokRParen {
					p.next()
					if p.cur().Kind == TokLBrace {
						return &BlockStmt{Kind: start.Lit, Arg: arg, Stmts: p.parseBlockStmts(), Span: start.Span}
					}
				}
				// Not a block macro (e.g. normal function call `retry(3)`) -> rewind
				p.pos = save
			}
		case "if", "for", "switch":
			return p.parseControlBlock(t.Lit)
		case "loop":
			if p.peek(1).Kind == TokLParen {
				return p.parseLoopStmt()
			}
		case "IF", "FOR", "SWITCH":
			lower := strings.ToLower(t.Lit)
			hint := fmt.Sprintf("use lowercase `%s`", lower)
			if t.Lit == "IF" {
				hint = "use lowercase `if` (or Dens one-line guards: `FAIL cond \"msg\"` / `R cond => val`)"
			}
			p.err("E020", t.Span,
				fmt.Sprintf("uppercase keyword %q is not valid Dens syntax", t.Lit),
				hint)
			return p.parseControlBlock(lower)
		case "case":
			return p.parseCaseStmt(false)
		case "default":
			return p.parseCaseStmt(true)
		case "type":
			return p.parseRawGoStmt()
		case "defer", "go":
			p.next()
			ex := p.parseExpr(0)
			p.skipToEOL()
			return &ExprStmt{Prefix: t.Lit, Expr: ex, Span: t.Span}
		case "var":
			return p.parseRawGoStmt()
		}
	}
	if t.Kind == TokLBrace {
		stmts := p.parseBlockStmts()
		return &BlockStmt{Stmts: stmts, Span: t.Span}
	}

	// Parse LHS expression list (handles `a, b := expr`, `x = expr`, `xs += v`, or plain expr stmt)
	first := p.parseExpr(0)
	if first == nil {
		p.next()
		return nil
	}
	lhs := []Expr{first}
	for p.cur().Kind == TokComma {
		p.next()
		if nx := p.parseExpr(0); nx != nil {
			lhs = append(lhs, nx)
		}
	}
	switch p.cur().Kind {
	case TokLArrow:
		opTok := p.next()
		rhs := p.parseExpr(0)
		return &AssignStmt{Op: TokLArrow, Left: lhs, Right: []Expr{rhs}, Span: opTok.Span}
	case TokDefine, TokEq, TokPlusEq, TokMinusEq:
		opTok := p.next()
		rhs := []Expr{p.parseExpr(0)}
		for p.cur().Kind == TokComma {
			p.next()
			rhs = append(rhs, p.parseExpr(0))
		}
		return &AssignStmt{Op: opTok.Kind, Left: lhs, Right: rhs, Span: opTok.Span}
	case TokPlusPlus, TokMinusMin:
		opTok := p.next()
		return &IncDecStmt{X: first, Op: opTok.Kind, Span: opTok.Span}
	}
	return &ExprStmt{Expr: first, Span: first.GetSpan()}
}

func (p *Parser) parseFailStmt() *FailStmt {
	start := p.next() // FAIL
	// Unconditional FAIL "msg" [422] or FAIL 422 ["=>"] "msg"
	if p.cur().Kind == TokString || p.cur().Kind == TokRawString {
		msg := p.parseExpr(0)
		fs := &FailStmt{Cond: &IdentExpr{Name: "true", Span: start.Span}, Msg: msg, Span: start.Span}
		if p.cur().Kind == TokInt {
			if code, err := strconv.Atoi(p.cur().Lit); err == nil {
				fs.Status = code
				if code < 400 || code > 599 {
					p.err("E006", p.cur().Span,
						fmt.Sprintf("HTTP FAIL status %d is outside 400..599", code),
						"use a 4xx or 5xx HTTP status code (e.g. 400, 404, 409, 422)")
				}
			}
			p.next()
		}
		return fs
	}
	if p.cur().Kind == TokInt && (p.peek(1).Kind == TokString || p.peek(1).Kind == TokRawString || p.peek(1).Kind == TokFatArrow) {
		fs := &FailStmt{Cond: &IdentExpr{Name: "true", Span: start.Span}, Span: start.Span}
		if code, err := strconv.Atoi(p.cur().Lit); err == nil {
			fs.Status = code
			if code < 400 || code > 599 {
				p.err("E006", p.cur().Span,
					fmt.Sprintf("HTTP FAIL status %d is outside 400..599", code),
					"use a 4xx or 5xx HTTP status code (e.g. 400, 404, 409, 422)")
			}
		}
		p.next()
		if p.cur().Kind == TokFatArrow {
			p.next()
		}
		fs.Msg = p.parseExpr(0)
		return fs
	}
	cond := p.parseExpr(0)
	fs := &FailStmt{Cond: cond, Span: start.Span}
	// Optional HTTP status code: FAIL cond 422 "msg" or FAIL cond 422 => expr
	if p.cur().Kind == TokInt {
		if code, err := strconv.Atoi(p.cur().Lit); err == nil {
			fs.Status = code
			if code < 400 || code > 599 {
				p.err("E006", p.cur().Span,
					fmt.Sprintf("HTTP FAIL status %d is outside 400..599", code),
					"use a 4xx or 5xx HTTP status code (e.g. 400, 404, 409, 422)")
			}
		}
		p.next()
	}
	if p.cur().Kind == TokFatArrow {
		p.next()
		fs.Msg = p.parseExpr(0)
	} else if p.cur().Kind == TokString || p.cur().Kind == TokRawString {
		fs.Msg = p.parseExpr(0)
	} else {
		p.err("E006", p.cur().Span,
			"expected error message string (or `=> expr`) in FAIL statement",
			"example: FAIL title == \"\" 422 \"title: can't be blank\"  or  FAIL err != nil 400 => err.Error()")
		p.skipToEOL()
	}
	return fs
}

func (p *Parser) parseReturnStmt() *ReturnStmt {
	start := p.next() // R
	if p.cur().Kind == TokNewline || p.cur().Kind == TokRBrace || p.cur().Kind == TokEOF {
		return &ReturnStmt{Span: start.Span}
	}
	first := p.parseExpr(0)
	if p.cur().Kind == TokFatArrow {
		p.next()
		if p.cur().Kind == TokNewline || p.cur().Kind == TokRBrace || p.cur().Kind == TokEOF {
			return &ReturnStmt{Cond: first, Span: start.Span}
		}
		val := p.parseExpr(0)
		var extras []Expr
		for p.cur().Kind == TokComma {
			p.next()
			if ex := p.parseExpr(0); ex != nil {
				extras = append(extras, ex)
			}
		}
		return &ReturnStmt{Cond: first, Value: val, Values: extras, Span: start.Span}
	}
	// Capture extra tuple return values if any (`R a, b`)
	var extras []Expr
	for p.cur().Kind == TokComma {
		p.next()
		if ex := p.parseExpr(0); ex != nil {
			extras = append(extras, ex)
		}
	}
	return &ReturnStmt{Value: first, Values: extras, Span: start.Span}
}

func (p *Parser) parseTestDecl() *TestDecl {
	start := p.next() // TEST
	name := ""
	if p.cur().Kind == TokString || p.cur().Kind == TokRawString {
		name = strings.Trim(p.next().Lit, `"`+"`")
	} else if p.cur().Kind == TokIdent {
		name = p.next().Lit
	}
	for p.cur().Kind != TokLBrace && p.cur().Kind != TokEOF {
		p.next()
	}
	var body []Stmt
	if p.cur().Kind == TokLBrace {
		body = p.parseBlockStmts()
	}
	return &TestDecl{Name: name, Body: body, Span: start.Span}
}

func (p *Parser) parseTXStmt() *BlockStmt {
	start := p.next() // TX
	bs := &BlockStmt{Kind: "tx", Span: start.Span}
	if p.cur().Kind == TokIdent && p.cur().Lit == "in" {
		p.next()
		if p.cur().Kind == TokIdent {
			bs.DBVar = p.next().Lit
		}
	}
	if p.cur().Kind == TokLBrace {
		bs.Stmts = p.parseBlockStmts()
	}
	return bs
}

func (p *Parser) parseCaseStmt(isDefault bool) *CaseStmt {
	start := p.next() // case or default
	cs := &CaseStmt{IsDefault: isDefault, Span: start.Span}
	if !isDefault {
		for p.cur().Kind != TokColon && p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
			if ex := p.parseExpr(0); ex != nil {
				cs.Exprs = append(cs.Exprs, ex)
			} else {
				p.next()
			}
			if p.cur().Kind == TokComma {
				p.next()
			}
		}
	}
	if p.cur().Kind == TokColon {
		p.next()
	}
	return cs
}

func (p *Parser) parseControlBlock(kind string) *BlockStmt {
	start := p.next()
	bs := &BlockStmt{Kind: kind, Span: start.Span}
	// Capture raw Go header tokens up to the block `{` (preserving composite literals and multi-line &&/|| conditions)
	var hdr []string
	for p.cur().Kind != TokEOF {
		if p.cur().Kind == TokNewline {
			if len(hdr) > 0 {
				last := hdr[len(hdr)-1]
				if last == "&&" || last == "||" || last == "," || last == "+" || last == "-" || last == "(" {
					p.next()
					continue
				}
			}
			break
		}
		if p.cur().Kind == TokLBrace {
			// Check if this `{` is a composite literal inside the header (followed by `}` and then another `{` on same/next line)
			if len(hdr) > 0 {
				prev := hdr[len(hdr)-1]
				isCompLit := (prev == "]" || (len(prev) > 0 && prev[0] >= 'A' && prev[0] <= 'Z') || prev == "string" || prev == "int" || prev == "byte" || prev == "any")
				if isCompLit && p.hasAnotherLBraceOnLine() {
					// Consume balanced `{ ... }` as part of header
					depth := 0
					for p.cur().Kind != TokEOF {
						if p.cur().Kind == TokLBrace {
							depth++
						} else if p.cur().Kind == TokRBrace {
							depth--
							hdr = append(hdr, p.next().Lit)
							if depth == 0 {
								break
							}
							continue
						}
						hdr = append(hdr, p.next().Lit)
					}
					continue
				}
			}
			break
		}
		hdr = append(hdr, p.next().Lit)
	}
	bs.HeaderRaw = strings.Join(hdr, " ")
	if p.cur().Kind == TokLBrace {
		bs.Stmts = p.parseBlockStmts()
	}
	// Handle `else { ... }` or `else if ...`
	if kind == "if" && p.cur().Kind == TokIdent && p.cur().Lit == "else" {
		p.next()
		if p.cur().Kind == TokIdent && p.cur().Lit == "if" {
			bs.ElseStmts = []Stmt{p.parseControlBlock("if")}
		} else if p.cur().Kind == TokLBrace {
			bs.ElseStmts = p.parseBlockStmts()
		}
	}
	return bs
}

func (p *Parser) hasAnotherLBraceOnLine() bool {
	depth := 0
	for off := 0; ; off++ {
		t := p.peek(off)
		if t.Kind == TokEOF {
			return false
		}
		if t.Kind == TokLBrace {
			if depth == 0 && off > 0 {
				return true
			}
			depth++
		} else if t.Kind == TokRBrace {
			depth--
			if depth == 0 {
				// Look right after matching `}` (skip newlines) for block `{`
				nxt := p.peek(off + 1)
				return nxt.Kind == TokLBrace
			}
		}
	}
}

// --- Pratt Expression Parser ---

const (
	precNone     = 0
	precCoalesce = 1 // ?? (right-associative)
	precPipe     = 2 // | stage
	precOr       = 3 // ||
	precAnd      = 4 // &&
	precCmp      = 5 // == != < <= > >=
	precAdd      = 6 // + -
	precMul      = 7 // * / %
	precUnary    = 8 // ! - * &
	precPostfix  = 9 // . () [] ! {}
)

func infixPrec(k TokKind) int {
	switch k {
	case TokCoalesce:
		return precCoalesce
	case TokPipe:
		return precPipe
	case TokOr:
		return precOr
	case TokAnd:
		return precAnd
	case TokEqEq, TokNotEq, TokLT, TokLE, TokGT, TokGE:
		return precCmp
	case TokPlus, TokMinus:
		return precAdd
	case TokStar, TokSlash, TokPercent, TokShl, TokShr:
		return precMul
	default:
		return precNone
	}
}

func (p *Parser) parseExpr(minPrec int) Expr {
	left := p.parsePrefix()
	if left == nil {
		return nil
	}
	for {
		// Postfix operators on same line (or chained `.` / `|` across lines)
		t := p.cur()
		switch t.Kind {
		case TokDot:
			p.next()
			if p.cur().Kind == TokIdent {
				fTok := p.next()
				left = &FieldExpr{X: left, Field: fTok.Lit, Span: fTok.Span}
				continue
			}
			// Type assertion `x.(Type)`
			if p.cur().Kind == TokLParen {
				sp := p.cur().Span
				tt := p.readBalancedRaw(TokLParen, TokRParen)
				left = &TypeAssertExpr{X: left, TypeText: tt, Span: sp}
				continue
			}
		case TokLParen:
			if t.Span.Line == p.peek(-1).Span.Line {
				left = p.parseCall(left)
				continue
			}
		case TokLBrack:
			if t.Span.Line == p.peek(-1).Span.Line {
				left = p.parseIndex(left)
				continue
			}
		case TokBangBang:
			// Inline catch: `expr !! e => handler` (supports statement handlers like `continue`, `return ...`, `{ ... }`)
			if t.Span.Line == p.peek(-1).Span.Line {
				opTok := p.next()
				errVar := "err"
				if p.cur().Kind == TokIdent {
					errVar = p.next().Lit
				}
				var handlerRaw string
				if p.cur().Kind == TokFatArrow {
					p.next()
					if p.cur().Kind == TokLBrace {
						raw := p.readBalancedRaw(TokLBrace, TokRBrace)
						if len(raw) >= 2 {
							raw = raw[1 : len(raw)-1]
						}
						handlerRaw = strings.TrimSpace(raw)
					} else {
						handlerRaw = p.readRawToEOL()
					}
				}
				left = &CatchExpr{X: left, ErrVar: errVar, HandlerRaw: handlerRaw, Span: opTok.Span}
				continue
			}
		case TokBang:
			// Error propagation `expr!` (only if immediately after expr on same line, not `!=`)
			if t.Span.Line == p.peek(-1).Span.Line {
				bTok := p.next()
				left = &BangExpr{X: left, Span: bTok.Span}
				continue
			}
		case TokLBrace:
			// Composite literal `Type{...}`, lowercase local struct `kv{...}`, or qualified `pkg.Type{...}`
			if id, ok := left.(*IdentExpr); ok && len(id.Name) > 0 && t.Span.Line == id.Span.Line {
				left = p.parseCompLit(id.Name, id.Span)
				continue
			}
			if fe, ok := left.(*FieldExpr); ok && fe.X != nil && len(fe.Field) > 0 && fe.Field[0] >= 'A' && fe.Field[0] <= 'Z' && t.Span.Line == fe.Span.Line {
				if pkg, ok := fe.X.(*IdentExpr); ok {
					left = p.parseCompLit(pkg.Name+"."+fe.Field, pkg.Span)
					continue
				}
			}
		}

		// Infix operators
		prec := infixPrec(t.Kind)
		if prec == precNone || prec < minPrec {
			break
		}
		if t.Kind == TokCoalesce {
			opTok := p.next()
			p.skipNewlines()
			// Right-associative: `a ?? b ?? c` parses as `a ?? (b ?? c)`
			right := p.parseExpr(prec)
			left = &CoalesceExpr{Left: left, Right: right, Span: opTok.Span}
			continue
		}
		if t.Kind == TokPipe {
			left = p.parsePipeline(left)
			continue
		}
		opTok := p.next()
		p.skipNewlines()
		right := p.parseExpr(prec + 1)
		left = &BinaryExpr{Op: opTok.Kind, Left: left, Right: right, Span: opTok.Span}
	}
	return left
}

func (p *Parser) parsePrefix() Expr {
	t := p.cur()
	switch t.Kind {
	case TokIdent:
		// Handle `map[K]V{...}` or `func(...) { ... }`
		if t.Lit == "map" && p.peek(1).Kind == TokLBrack {
			start := p.next()
			var mt strings.Builder
			mt.WriteString("map[")
			p.next() // [
			for p.cur().Kind != TokRBrack && p.cur().Kind != TokEOF && p.cur().Kind != TokNewline {
				mt.WriteString(p.next().Lit)
			}
			if p.cur().Kind == TokRBrack {
				mt.WriteString("]")
				p.next()
			}
			mt.WriteString(p.readTypeExpr())
			if p.cur().Kind == TokLBrace {
				return p.parseCompLit(mt.String(), start.Span)
			}
			return &IdentExpr{Name: mt.String(), Span: start.Span}
		}
		if t.Lit == "struct" && p.peek(1).Kind == TokLBrace {
			start := p.next()
			def := "struct" + p.readBalancedRaw(TokLBrace, TokRBrace)
			if p.cur().Kind == TokLBrace {
				return p.parseCompLit(def, start.Span)
			}
			return &IdentExpr{Name: def, Span: start.Span}
		}
		if t.Lit == "chan" {
			start := p.next()
			var ct strings.Builder
			ct.WriteString("chan")
			if p.cur().Kind == TokLArrow {
				ct.WriteString("<-")
				p.next()
			}
			ct.WriteByte(' ')
			ct.WriteString(p.readTypeExpr())
			return &IdentExpr{Name: ct.String(), Span: start.Span}
		}
		if t.Lit == "func" && p.peek(1).Kind == TokLParen {
			start := p.next()
			var fb strings.Builder
			fb.WriteString("func")
			fb.WriteString(p.readBalancedRaw(TokLParen, TokRParen))
			for p.cur().Kind != TokLBrace && p.cur().Kind != TokEOF && p.cur().Kind != TokNewline {
				fb.WriteByte(' ')
				fb.WriteString(p.next().Lit)
			}
			var body []Stmt
			if p.cur().Kind == TokLBrace {
				body = p.parseBlockStmts()
			}
			return &FuncLitExpr{Sig: fb.String(), Body: body, Span: start.Span}
		}
		p.next()
		return &IdentExpr{Name: t.Lit, Span: t.Span}
	case TokInt, TokFloat, TokString, TokRawString:
		p.next()
		return &LitExpr{Kind: t.Kind, Val: t.Lit, Span: t.Span}
	case TokDot:
		// Implicit pipeline item `.field`
		p.next()
		if p.cur().Kind == TokIdent {
			fTok := p.next()
			return &FieldExpr{X: nil, Field: fTok.Lit, Span: fTok.Span}
		}
		return &IdentExpr{Name: ".", Span: t.Span}
	case TokQMark:
		// Dens match/ternary expression: `? cond => a | cond2 => b | _ => c`
		start := p.next()
		me := &MatchExpr{Span: start.Span}
		for {
			arm := MatchArm{Span: p.cur().Span}
			if p.cur().Kind == TokIdent && p.cur().Lit == "_" {
				p.next()
			} else {
				arm.Cond = p.parseExpr(precOr)
			}
			if p.cur().Kind == TokFatArrow {
				p.next()
				arm.Val = p.parseExpr(precOr)
			}
			me.Arms = append(me.Arms, arm)
			if p.cur().Kind == TokPipe {
				p.next()
				continue
			}
			break
		}
		return me
	case TokBang, TokMinus, TokStar, TokAmp, TokEllipsis, TokLArrow:
		p.next()
		x := p.parseExpr(precUnary)
		return &UnaryExpr{Op: t.Kind, X: x, Span: t.Span}
	case TokLParen:
		// Check for lambda `(a, b) => expr` used in `fold(init, (acc, x) => ...)`
		if lam := p.tryParseLambda(); lam != nil {
			return lam
		}
		p.next()
		ex := p.parseExpr(0)
		if p.cur().Kind == TokRParen {
			p.next()
		} else {
			p.err("E007", t.Span, "unclosed `(` in expression", "add matching `)`")
		}
		return ex
	case TokLBrack:
		// Slice literal `[]T{...}`
		start := p.next()
		for p.cur().Kind != TokRBrack && p.cur().Kind != TokEOF && p.cur().Kind != TokNewline {
			p.next()
		}
		if p.cur().Kind == TokRBrack {
			p.next()
		}
		elemType := p.readTypeExpr()
		if p.cur().Kind == TokLBrace {
			return p.parseCompLit("[]"+elemType, start.Span)
		}
		return &IdentExpr{Name: "[]" + elemType, Span: start.Span}
	default:
		return nil
	}
}

func (p *Parser) parseLoopStmt() *BlockStmt {
	start := p.next() // loop
	rawParen := p.readBalancedRaw(TokLParen, TokRParen)
	inner := ""
	if len(rawParen) >= 2 {
		inner = strings.TrimSpace(rawParen[1 : len(rawParen)-1])
	}
	// Split at top-level comma into init, cond
	initPart, condPart := "", inner
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				initPart = strings.TrimSpace(inner[:i])
				condPart = strings.TrimSpace(inner[i+1:])
				i = len(inner)
			}
		}
	}
	if p.cur().Kind == TokArrow {
		p.next()
	}
	var postBuf strings.Builder
	for p.cur().Kind != TokLBrace && p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		postBuf.WriteString(p.next().Lit)
	}
	var stmts []Stmt
	if p.cur().Kind == TokLBrace {
		stmts = p.parseBlockStmts()
	}
	return &BlockStmt{
		Kind:      "for",
		HeaderRaw: fmt.Sprintf("%s; %s; %s", initPart, condPart, strings.TrimSpace(postBuf.String())),
		Stmts:     stmts,
		Span:      start.Span,
	}
}

func (p *Parser) readRawToEOL() string {
	var b strings.Builder
	braceDepth := 0
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		t := p.cur()
		if t.Kind == TokRBrace && braceDepth == 0 {
			break
		}
		if t.Kind == TokLBrace {
			braceDepth++
		} else if t.Kind == TokRBrace {
			braceDepth--
		}
		if b.Len() > 0 && t.Kind != TokComma && t.Kind != TokRParen && t.Kind != TokRBrack && t.Kind != TokDot && t.Kind != TokLParen && t.Kind != TokLBrack && t.Kind != TokColon && t.Kind != TokRBrace {
			last := b.String()[b.Len()-1]
			if last != '(' && last != '[' && last != '.' && last != ' ' && last != '*' && last != '!' && last != '&' && last != '{' {
				b.WriteByte(' ')
			}
		}
		b.WriteString(t.Lit)
		p.next()
	}
	return strings.TrimSpace(b.String())
}

func (p *Parser) readBalancedRaw(openK, closeK TokKind) string {
	if p.cur().Kind != openK {
		return ""
	}
	var b strings.Builder
	depth := 0
	prevLine := p.cur().Span.Line
	for p.cur().Kind != TokEOF {
		t := p.cur()
		if t.Kind == TokNewline {
			b.WriteByte('\n')
			p.next()
			continue
		}
		if t.Span.Line == prevLine && b.Len() > 0 && t.Kind != TokComma && t.Kind != TokRParen && t.Kind != TokRBrack && t.Kind != TokDot && t.Kind != TokLParen && t.Kind != TokLBrack {
			last := b.String()[b.Len()-1]
			if last != '(' && last != '[' && last != '.' && last != '\n' && last != ' ' && last != '*' && last != '!' && last != '&' {
				b.WriteByte(' ')
			}
		}
		if t.Kind == openK {
			depth++
		} else if t.Kind == closeK {
			depth--
			b.WriteString(t.Lit)
			p.next()
			if depth == 0 {
				return b.String()
			}
			prevLine = t.Span.Line
			continue
		}
		b.WriteString(t.Lit)
		prevLine = t.Span.Line
		p.next()
	}
	return b.String()
}

func (p *Parser) parseRawGoStmt() *RawStmt {
	start := p.cur()
	// Special-case `var name densType` so Dens shorthand types like `[]s`, `i`, `b` become valid Go
	if start.Lit == "var" && p.peek(1).Kind == TokIdent && p.peek(2).Kind != TokEq && p.peek(2).Kind != TokComma {
		p.next() // var
		name := p.next().Lit
		tExpr := p.readTypeExpr()
		rest := ""
		if p.cur().Kind == TokEq {
			var rb strings.Builder
			for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
				rb.WriteByte(' ')
				rb.WriteString(p.next().Lit)
			}
			rest = rb.String()
		}
		return &RawStmt{Code: fmt.Sprintf("var %s %s%s", name, goTypeName(tExpr), rest), Span: start.Span}
	}
	var b strings.Builder
	for p.cur().Kind != TokNewline && p.cur().Kind != TokEOF {
		if p.cur().Kind == TokLBrace {
			b.WriteByte(' ')
			b.WriteString(p.readBalancedRaw(TokLBrace, TokRBrace))
			break
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p.next().Lit)
	}
	return &RawStmt{Code: b.String(), Span: start.Span}
}

func (p *Parser) tryParseLambda() *LambdaExpr {
	save := p.pos
	start := p.next() // (
	var params []string
	for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
		if p.cur().Kind != TokIdent {
			p.pos = save
			return nil
		}
		params = append(params, p.next().Lit)
		if p.cur().Kind == TokComma {
			p.next()
		} else if p.cur().Kind != TokRParen {
			p.pos = save
			return nil
		}
	}
	if p.cur().Kind != TokRParen {
		p.pos = save
		return nil
	}
	p.next() // )
	if p.cur().Kind != TokFatArrow {
		p.pos = save
		return nil
	}
	p.next() // =>
	body := p.parseExpr(0)
	return &LambdaExpr{Params: params, Body: body, Span: start.Span}
}

func (p *Parser) parseCall(fn Expr) *CallExpr {
	open := p.next() // (
	ce := &CallExpr{Fun: fn, Span: open.Span}
	for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
		p.skipNewlines()
		if p.cur().Kind == TokRParen {
			break
		}
		arg := p.parseExpr(0)
		if arg != nil {
			if p.cur().Kind == TokEllipsis {
				ell := p.next()
				arg = &UnaryExpr{Op: TokEllipsis, X: arg, Span: ell.Span}
			}
			ce.Args = append(ce.Args, arg)
		} else {
			p.next()
		}
		if p.cur().Kind == TokComma {
			p.next()
		}
	}
	if p.cur().Kind == TokRParen {
		p.next()
	} else {
		p.err("E007", open.Span, "unclosed `(` in function call", "add matching `)`")
	}
	return ce
}

func (p *Parser) parseIndex(x Expr) *IndexExpr {
	open := p.next() // [
	ie := &IndexExpr{X: x, Span: open.Span}
	if p.cur().Kind != TokColon && p.cur().Kind != TokRBrack {
		ie.Index = p.parseExpr(0)
	}
	if p.cur().Kind == TokColon {
		ie.IsSlice = true
		p.next()
		if p.cur().Kind != TokRBrack && p.cur().Kind != TokColon {
			ie.High = p.parseExpr(0)
		}
	}
	for p.cur().Kind != TokRBrack && p.cur().Kind != TokEOF && p.cur().Kind != TokNewline {
		p.next()
	}
	if p.cur().Kind == TokRBrack {
		p.next()
	}
	return ie
}

func (p *Parser) parseCompLit(typeName string, sp Span) *CompLitExpr {
	p.next() // {
	cl := &CompLitExpr{TypeName: typeName, Span: sp}
	for p.cur().Kind != TokRBrace && p.cur().Kind != TokEOF {
		p.skipNewlines()
		if p.cur().Kind == TokRBrace {
			break
		}
		// Nested elided-type composite literal inside slice/map: `[]T{{Key: val}, {Key: val}}`
		if p.cur().Kind == TokLBrace {
			nested := p.parseCompLit("", p.cur().Span)
			cl.Elems = append(cl.Elems, CompLitElem{Val: nested})
			if p.cur().Kind == TokComma {
				p.next()
			}
			continue
		}
		ex := p.parseExpr(0)
		if p.cur().Kind == TokColon {
			p.next()
			var val Expr
			if p.cur().Kind == TokLBrace {
				val = p.parseCompLit("", p.cur().Span)
			} else {
				val = p.parseExpr(0)
			}
			if val != nil {
				cl.Elems = append(cl.Elems, CompLitElem{Key: ex, Val: val})
			}
		} else if ex != nil {
			cl.Elems = append(cl.Elems, CompLitElem{Val: ex})
		} else {
			p.next()
		}
		if p.cur().Kind == TokComma {
			p.next()
		}
	}
	if p.cur().Kind == TokRBrace {
		p.next()
	}
	return cl
}

func (p *Parser) parsePipeline(src Expr) *PipeExpr {
	pe := &PipeExpr{Source: src, Span: src.GetSpan()}
	for p.cur().Kind == TokPipe {
		pipeTok := p.next() // |
		st := PipeStage{Span: pipeTok.Span}
		switch p.cur().Kind {
		case TokQMark:
			st.Op = "?"
			st.Span = p.next().Span
		case TokAt:
			st.Op = "@"
			st.Span = p.next().Span
		case TokIdent:
			st.Op = p.cur().Lit
			st.Span = p.next().Span
		default:
			p.err("E008", p.cur().Span,
				fmt.Sprintf("unexpected token %q after pipeline `|`", p.cur().Lit),
				"valid pipeline stages: ?(pred), @(expr), fold(init, fn), first, sum, count, sort, rev")
			return pe
		}
		if p.cur().Kind == TokLParen {
			p.next()
			for p.cur().Kind != TokRParen && p.cur().Kind != TokEOF {
				if st.Op == "sort" && p.cur().Kind == TokIdent && (p.cur().Lit == "desc" || p.cur().Lit == "asc") {
					st.SortDesc = p.next().Lit == "desc"
				} else if arg := p.parseExpr(0); arg != nil {
					st.Args = append(st.Args, arg)
				} else {
					p.next()
				}
				if p.cur().Kind == TokComma {
					p.next()
				}
			}
			if p.cur().Kind == TokRParen {
				p.next()
			}
		}
		pe.Stages = append(pe.Stages, st)
	}
	return pe
}
