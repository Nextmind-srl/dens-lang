package parser2

import (
	"fmt"
	"strings"
)

// Check runs Nim-style pre-transpilation static checks with local type inference on a parsed Module.
func Check(mod *Module) []Diagnostic {
	c := &checker{
		mod:       mod,
		types:     map[string]*TypeDecl{},
		fsms:      map[string]*FSMDecl{},
		fsmStates: map[string]string{},
		funcs:     map[string]*FuncDecl{},
		stores:    map[string]*StoreDecl{},
		vars:      map[string]string{},
	}
	for _, td := range mod.Types {
		c.types[td.Name] = td
	}
	for _, fd := range mod.FSMs {
		c.fsms[fd.Name] = fd
		for _, st := range fd.States {
			c.fsmStates[st] = fd.Name
		}
	}
	for _, fn := range mod.Funcs {
		c.funcs[fn.Name] = fn
	}
	for _, vd := range mod.Vars {
		c.vars[vd.Name] = normalizeType(vd.Type)
	}
	for _, cd := range mod.Consts {
		if cd.Type != "" {
			c.vars[cd.Name] = normalizeType(cd.Type)
		}
	}
	// Step 4: E017 validate T(...) field types against built-ins, declared T, and declared FSMs
	for _, td := range mod.Types {
		for _, f := range td.Fields {
			if f.Type != "" && !c.isValidFieldType(f.Type) {
				c.err("E017", f.Span,
					fmt.Sprintf("field %q on type %q references unknown type %q", f.Name, td.Name, f.Type),
					fmt.Sprintf("use a Dens built-in (s, i, i64, f, b, money, any, []T, {s:any}) or a declared T/FSM (%s)", c.typeAndFSMNames()))
			}
		}
	}
	for _, st := range mod.Stores {
		c.stores[st.TypeName] = st
		if _, ok := c.types[st.TypeName]; !ok {
			c.err("E004", st.Span,
				fmt.Sprintf("STORE references unknown type %q", st.TypeName),
				fmt.Sprintf("declare `T %s(...)` before STORE (declared types: %s)", st.TypeName, c.typeNames()))
		}
	}
	for _, rt := range mod.Routes {
		if _, ok := c.funcs[rt.Handler]; !ok {
			c.err("E005", rt.Span,
				fmt.Sprintf("HTTP %s %s references unknown handler %q", rt.Method, rt.Path, rt.Handler),
				fmt.Sprintf("define `F %s(ctx:ReqCtx)->?any{ ... }`", rt.Handler))
		}
	}
	for _, fn := range mod.Funcs {
		c.checkFunc(fn)
	}
	for _, td := range mod.Tests {
		env := map[string]string{}
		for k, v := range c.vars {
			env[k] = v
		}
		c.checkStmts(&FuncDecl{Name: "TEST " + td.Name, Return: "?any"}, td.Body, env, true)
	}
	c.checkHTTPDataRaces()
	return c.diags
}

type checker struct {
	mod       *Module
	types     map[string]*TypeDecl
	fsms      map[string]*FSMDecl
	fsmStates map[string]string
	funcs     map[string]*FuncDecl
	stores    map[string]*StoreDecl
	vars      map[string]string
	diags     []Diagnostic
}

var builtinFieldTypes = map[string]bool{
	"s": true, "i": true, "i64": true, "f": true, "b": true, "money": true, "any": true,
	"d": true, "ts": true, "dt": true, "uuid": true, "json": true,
	"string": true, "int": true, "int64": true, "int32": true, "uint": true, "uint64": true,
	"float64": true, "float32": true, "bool": true, "byte": true, "rune": true, "error": true,
	"ReqCtx": true, "SSE": true, "time.Time": true, "time.Duration": true,
}

func (c *checker) isValidFieldType(raw string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	for strings.HasPrefix(t, "[]") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "...") {
		t = strings.TrimPrefix(t, "[]")
		t = strings.TrimPrefix(t, "*")
		t = strings.TrimPrefix(t, "...")
	}
	if t == "" || strings.HasPrefix(t, "{") || strings.HasPrefix(t, "map[") || strings.HasPrefix(t, "func(") || strings.HasPrefix(t, "[") {
		return true
	}
	if strings.Contains(t, ".") {
		// Qualified Go type (e.g. sql.NullString, time.Time)
		return true
	}
	if builtinFieldTypes[t] {
		return true
	}
	if _, ok := c.types[t]; ok {
		return true
	}
	if _, ok := c.fsms[t]; ok {
		return true
	}
	return false
}

func (c *checker) typeAndFSMNames() string {
	var names []string
	for k := range c.types {
		names = append(names, k)
	}
	for k := range c.fsms {
		names = append(names, k)
	}
	if len(names) == 0 {
		return "none declared"
	}
	return strings.Join(names, ", ")
}

func (c *checker) warn(code string, sp Span, msg, hint string) {
	srcLine := ""
	if lines, ok := c.mod.Sources[sp.File]; ok && sp.Line >= 1 && sp.Line <= len(lines) {
		srcLine = lines[sp.Line-1]
	}
	c.diags = append(c.diags, Diagnostic{
		Code:    code,
		Level:   "warning",
		Span:    sp,
		Message: msg,
		Hint:    hint,
		SrcLine: srcLine,
	})
}

func (c *checker) raceDiag(sp Span, msg, hint string) {
	if c.mod.AllowRaces {
		c.warn("E016", sp, msg, hint)
	} else {
		c.err("E016", sp, msg, hint)
	}
}

// checkHTTPDataRaces emits E016 (compile error by default; warning with --allow-races) when an HTTP handler
// without [lock] (and without an explicit Lock() call) mutates a module-level VAR.
func (c *checker) checkHTTPDataRaces() {
	if c.mod.DefaultHTTPLock || len(c.vars) == 0 {
		return
	}
	checked := map[string]bool{}
	for _, rt := range c.mod.Routes {
		if rt.Locked || checked[rt.Handler] {
			continue
		}
		fn, ok := c.funcs[rt.Handler]
		if !ok {
			continue
		}
		checked[rt.Handler] = true
		if stmtsUseExplicitLock(fn.Body) {
			continue
		}
		// Locals declared in params shadow module VARs
		shadow := map[string]bool{}
		for _, p := range fn.Params {
			shadow[p.Name] = true
		}
		c.scanVarMutations(rt, fn.Body, shadow)
	}
}

func stmtsUseExplicitLock(stmts []Stmt) bool {
	for _, st := range stmts {
		switch s := st.(type) {
		case *ExprStmt:
			if exprUsesExplicitLock(s.Expr) {
				return true
			}
		case *BlockStmt:
			if stmtsUseExplicitLock(s.Stmts) || stmtsUseExplicitLock(s.ElseStmts) {
				return true
			}
		}
	}
	return false
}

func exprUsesExplicitLock(ex Expr) bool {
	if ce, ok := ex.(*CallExpr); ok {
		if fe, ok := ce.Fun.(*FieldExpr); ok && (fe.Field == "Lock" || fe.Field == "RLock") {
			return true
		}
	}
	return false
}

func (c *checker) scanVarMutations(rt *HTTPRoute, stmts []Stmt, shadow map[string]bool) {
	for _, st := range stmts {
		switch s := st.(type) {
		case *AssignStmt:
			if s.Op == TokDefine {
				for _, l := range s.Left {
					if id, ok := l.(*IdentExpr); ok {
						shadow[id.Name] = true
					}
				}
				continue
			}
			for _, l := range s.Left {
				root := rootIdentName(l)
				if root != "" && !shadow[root] {
					if _, isModVar := c.vars[root]; isModVar {
						c.raceDiag(l.GetSpan(),
							fmt.Sprintf("possible data race: HTTP handler %q (%s %s) mutates module VAR %q without [lock]", rt.Handler, rt.Method, rt.Path, root),
							fmt.Sprintf("add `[lock]` to `HTTP %s %s %s [lock]` (or `HTTP * [lock]`), guard `%s` with a sync.Mutex, or pass `--allow-races` to downgrade to a warning", rt.Method, rt.Path, rt.Handler, root))
					}
				}
			}
		case *ExprStmt:
			// Detect `delete(modVar, key)`
			if ce, ok := s.Expr.(*CallExpr); ok {
				if id, ok := ce.Fun.(*IdentExpr); ok && id.Name == "delete" && len(ce.Args) >= 1 {
					root := rootIdentName(ce.Args[0])
					if root != "" && !shadow[root] {
						if _, isModVar := c.vars[root]; isModVar {
							c.raceDiag(ce.Args[0].GetSpan(),
								fmt.Sprintf("possible data race: HTTP handler %q (%s %s) mutates module VAR %q via delete() without [lock]", rt.Handler, rt.Method, rt.Path, root),
								fmt.Sprintf("add `[lock]` to `HTTP %s %s %s [lock]` (or `HTTP * [lock]`), guard `%s` with a sync.Mutex, or pass `--allow-races` to downgrade to a warning", rt.Method, rt.Path, rt.Handler, root))
						}
					}
				}
			}
		case *BlockStmt:
			c.scanVarMutations(rt, s.Stmts, shadow)
			c.scanVarMutations(rt, s.ElseStmts, shadow)
		}
	}
}

func rootIdentName(ex Expr) string {
	switch e := ex.(type) {
	case *IdentExpr:
		return e.Name
	case *IndexExpr:
		return rootIdentName(e.X)
	case *FieldExpr:
		if e.X != nil {
			return rootIdentName(e.X)
		}
	}
	return ""
}

func (c *checker) err(code string, sp Span, msg, hint string) {
	srcLine := ""
	if lines, ok := c.mod.Sources[sp.File]; ok && sp.Line >= 1 && sp.Line <= len(lines) {
		srcLine = lines[sp.Line-1]
	}
	c.diags = append(c.diags, Diagnostic{
		Code:    code,
		Level:   "error",
		Span:    sp,
		Message: msg,
		Hint:    hint,
		SrcLine: srcLine,
	})
}

func (c *checker) typeNames() string {
	var names []string
	for k := range c.types {
		names = append(names, k)
	}
	if len(names) == 0 {
		return "(none)"
	}
	return strings.Join(names, ", ")
}

func normalizeType(t string) string {
	t = strings.TrimPrefix(t, "?")
	switch t {
	case "s":
		return "string"
	case "i":
		return "int"
	case "f":
		return "float64"
	case "b":
		return "bool"
	}
	return t
}

func (c *checker) checkFunc(fn *FuncDecl) {
	canFail := strings.HasPrefix(fn.Return, "?") || strings.Contains(fn.Return, "error")
	if _, isFSM := c.fsms[strings.TrimPrefix(fn.Return, "?")]; isFSM {
		fn.ReturnIsFSM = true
	}
	env := map[string]string{}
	for k, v := range c.vars {
		env[k] = v
	}
	for _, p := range fn.Params {
		env[p.Name] = normalizeType(p.Type)
	}
	c.checkStmts(fn, fn.Body, env, canFail)
}

func (c *checker) checkStmts(fn *FuncDecl, stmts []Stmt, env map[string]string, canFail bool) {
	for _, st := range stmts {
		switch s := st.(type) {
		case *FailStmt:
			if !canFail {
				c.err("E001", s.Span,
					fmt.Sprintf("FAIL used in function %q which does not return an error (`-> %s`)", fn.Name, displayRet(fn.Return)),
					fmt.Sprintf("change signature to `F %s(...)->?%s` so FAIL can return an error", fn.Name, suggestErrRet(fn.Return)))
			}
			c.checkExpr(fn, s.Cond, env, canFail, "")
			if s.Msg != nil {
				c.checkExpr(fn, s.Msg, env, canFail, "")
			}
		case *ReturnStmt:
			if s.Cond != nil {
				c.checkExpr(fn, s.Cond, env, canFail, "")
			}
			if s.Value != nil {
				c.checkExpr(fn, s.Value, env, canFail, "")
				if me, ok := s.Value.(*MatchExpr); ok && me.ValType == "" && fn.Return != "" {
					me.ValType = normalizeType(fn.Return)
				}
				// Tail-call forwarding: `R otherErrFunc(...)` inside a `?T` function returns (T, error) directly
				if canFail && len(s.Values) == 0 {
					if ce, ok := s.Value.(*CallExpr); ok {
						if id, ok := ce.Fun.(*IdentExpr); ok {
							if targetFn, ok := c.funcs[id.Name]; ok && strings.HasPrefix(targetFn.Return, "?") {
								s.IsDirectErrReturn = true
							}
						}
					}
				}
			}
		case *RawStmt:
			if trimmed := strings.TrimSpace(s.Code); strings.HasPrefix(trimmed, "var ") {
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "var "))
				if eq := strings.IndexByte(rest, '='); eq >= 0 {
					rest = strings.TrimSpace(rest[:eq])
				}
				fields := strings.Fields(rest)
				if len(fields) >= 2 {
					typ := compactTypeSpaces(strings.Join(fields[1:], " "))
					if typ != "" {
						env[fields[0]] = normalizeType(typ)
					}
				}
			}
		case *AssignStmt:
			for _, r := range s.Right {
				c.checkExpr(fn, r, env, canFail, "")
			}
			for _, l := range s.Left {
				c.checkExpr(fn, l, env, canFail, "")
			}
			if s.Op == TokDefine && len(s.Left) == 1 && len(s.Right) == 1 {
				if id, ok := s.Left[0].(*IdentExpr); ok {
					if fl, ok := s.Right[0].(*FuncLitExpr); ok {
						if ret := funcLitReturnType(fl.Sig); ret != "" {
							env[id.Name] = "func->" + ret
						}
					} else if inferred := c.inferExprType(s.Right[0], env); inferred != "" {
						env[id.Name] = inferred
					}
				}
			} else if s.Op == TokDefine && len(s.Left) > 1 && len(s.Right) == 1 {
				if inferred := c.inferExprType(s.Right[0], env); strings.HasPrefix(inferred, "(") && strings.HasSuffix(inferred, ")") {
					parts := splitTupleTypes(inferred)
					for i, l := range s.Left {
						if i < len(parts) {
							if id, ok := l.(*IdentExpr); ok && id.Name != "_" && parts[i] != "" {
								env[id.Name] = normalizeType(parts[i])
							}
						}
					}
				}
			}
			if s.Op == TokPlusEq && len(s.Left) == 1 {
				lhsType := c.inferExprType(s.Left[0], env)
				if strings.HasPrefix(lhsType, "[]") {
					s.IsSliceAppend = true
				} else if lhsType == "" && len(s.Right) == 1 {
					if _, isComp := s.Right[0].(*CompLitExpr); isComp {
						s.IsSliceAppend = true
					} else if rt := strings.TrimPrefix(c.inferExprType(s.Right[0], env), "*"); rt != "" {
						if _, ok := c.types[rt]; ok {
							s.IsSliceAppend = true
						}
					}
				}
			}
		case *BlockStmt:
			if s.Kind == "tx" {
				if !canFail {
					c.err("E014", s.Span,
						fmt.Sprintf("TX block used in function %q which does not return an error (`-> %s`)", fn.Name, displayRet(fn.Return)),
						fmt.Sprintf("change signature to `F %s(...)->?%s` so TX can propagate rollback errors", fn.Name, suggestErrRet(fn.Return)))
				}
				if s.DBVar != "" {
					if _, ok := env[s.DBVar]; !ok {
						c.err("E014", s.Span,
							fmt.Sprintf("TX references unknown database variable %q", s.DBVar),
							fmt.Sprintf("declare `VAR %s:*sql.DB` or pass `%s` as a parameter", s.DBVar, s.DBVar))
					}
				} else if _, hasDB := env["db"]; !hasDB {
					s.InMemory = true
				}
			}
			if s.Arg != nil {
				c.checkExpr(fn, s.Arg, env, canFail, "")
			}
			// Child scope inherits outer locals
			child := map[string]string{}
			for k, v := range env {
				child[k] = v
			}
			if s.Kind == "for" && strings.Contains(s.HeaderRaw, ":= range ") {
				c.bindRangeLoopVars(s.HeaderRaw, child)
			}
			if s.HeaderRaw != "" {
				s.HeaderRaw = c.normalizeHeaderFieldCasing(s.HeaderRaw, child)
			}
			c.checkStmts(fn, s.Stmts, child, canFail)
			if len(s.ElseStmts) > 0 {
				elseChild := map[string]string{}
				for k, v := range env {
					elseChild[k] = v
				}
				c.checkStmts(fn, s.ElseStmts, elseChild, canFail)
			}
		case *ExprStmt:
			c.checkExpr(fn, s.Expr, env, canFail, "")
		}
	}
}

var validPipeOps = map[string]bool{
	"?": true, "@": true, "fold": true, "first": true, "last": true,
	"sum": true, "count": true, "sort": true, "take": true, "rev": true,
	"uniq": true, "join": true,
}

func (c *checker) checkExpr(fn *FuncDecl, ex Expr, env map[string]string, canFail bool, pipeElemType string) {
	if ex == nil {
		return
	}
	switch e := ex.(type) {
	case *BangExpr:
		if !canFail {
			c.err("E002", e.Span,
				fmt.Sprintf("error propagation `!` used in function %q which does not return an error (`-> %s`)", fn.Name, displayRet(fn.Return)),
				fmt.Sprintf("change signature to `F %s(...)->?%s` so `!` can propagate errors", fn.Name, suggestErrRet(fn.Return)))
		}
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
	case *UnaryExpr:
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
	case *BinaryExpr:
		c.checkExpr(fn, e.Left, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Right, env, canFail, pipeElemType)
	case *CoalesceExpr:
		c.checkExpr(fn, e.Left, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Right, env, canFail, pipeElemType)
		e.LeftCanFail = c.isErrCall(e.Left)
		if lt := c.inferExprType(e.Left, env); lt != "" {
			e.LeftType = lt
		}
	case *CallExpr:
		if len(e.Args) == 1 {
			if id, ok := e.Fun.(*IdentExpr); ok && env[id.Name] == "" && c.funcs[id.Name] == nil {
				switch id.Name {
				case "s", "i", "i64", "f", "b", "money":
					id.Name = goTypeName(id.Name)
				}
			}
		}
		c.checkExpr(fn, e.Fun, env, canFail, pipeElemType)
		for _, a := range e.Args {
			c.checkExpr(fn, a, env, canFail, pipeElemType)
		}
		c.checkCallArityAndFSM(e)
	case *IndexExpr:
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Index, env, canFail, pipeElemType)
	case *CompLitExpr:
		td := c.types[e.TypeName]
		for _, el := range e.Elems {
			if td != nil && len(td.Fields) > 0 {
				if k, ok := el.Key.(*IdentExpr); ok {
					if canon := canonicalFieldName(td, k.Name); canon != "" {
						k.Name = canon
					}
				}
			}
			if el.Val != nil {
				c.checkExpr(fn, el.Val, env, canFail, pipeElemType)
			}
		}
	case *FieldExpr:
		if e.X == nil && pipeElemType != "" {
			// Implicit pipeline item `.field`: verify field exists on struct T!
			if td, ok := c.types[pipeElemType]; ok && len(td.Fields) > 0 {
				if !hasField(td, e.Field) {
					c.err("E003", e.Span,
						fmt.Sprintf("type %q has no field %q in pipeline expression", td.Name, e.Field),
						fmt.Sprintf("valid fields on %s: %s", td.Name, fieldList(td)))
				}
			}
		} else if e.X != nil {
			c.checkExpr(fn, e.X, env, canFail, pipeElemType)
			// Direct struct field access `x.Foo` or `x.foo`: normalize casing or emit E015!
			recvType := strings.TrimPrefix(c.inferExprType(e.X, env), "*")
			if td, ok := c.types[recvType]; ok && len(td.Fields) > 0 {
				if canon := canonicalFieldName(td, e.Field); canon != "" {
					e.Field = canon
				} else if e.Field != "Validate" {
					c.err("E015", e.Span,
						fmt.Sprintf("type %q has no field or method %q", td.Name, e.Field),
						fmt.Sprintf("valid fields on %s: %s", td.Name, fieldList(td)))
				}
			}
		}
	case *MatchExpr:
		for _, arm := range e.Arms {
			if arm.Cond != nil {
				c.checkExpr(fn, arm.Cond, env, canFail, pipeElemType)
			}
			if arm.Val != nil {
				c.checkExpr(fn, arm.Val, env, canFail, pipeElemType)
				if e.ValType == "" {
					e.ValType = c.inferExprType(arm.Val, env)
				}
			}
		}
	case *CatchExpr:
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Handler, env, canFail, pipeElemType)
	case *LambdaExpr:
		c.checkExpr(fn, e.Body, env, canFail, pipeElemType)
	case *FuncLitExpr:
		child := map[string]string{}
		for k, v := range env {
			child[k] = v
		}
		for k, v := range parseFuncLitParams(e.Sig) {
			child[k] = v
		}
		c.checkStmts(&FuncDecl{Name: "closure", Return: funcLitReturnType(e.Sig)}, e.Body, child, false)
	case *PipeExpr:
		c.checkExpr(fn, e.Source, env, canFail, pipeElemType)
		srcType := c.inferExprType(e.Source, env)
		elemType := ""
		if strings.HasPrefix(srcType, "[]") {
			elemType = strings.TrimPrefix(srcType, "[]")
		}
		e.ElemType = elemType
		prevPipe, hadPrev := env["__pipe_elem__"]
		for i := range e.Stages {
			st := &e.Stages[i]
			env["__pipe_elem__"] = elemType
			if !validPipeOps[st.Op] {
				c.err("E009", st.Span,
					fmt.Sprintf("unknown pipeline stage %q", st.Op),
					"valid stages: ?(pred), @(proj), fold(init, fn), first, sum, count, sort, take, rev")
			}
			for _, a := range st.Args {
				c.checkExpr(fn, a, env, canFail, elemType)
			}
			// Infer real projected element type for `@(.field)` or `@(expr)`, and propagate elemType to `sum`
			if st.Op == "@" && len(st.Args) > 0 {
				st.ProjType = c.inferPipeProjType(st.Args[0], elemType, env)
				if st.ProjType == "" && i+1 < len(e.Stages) && e.Stages[i+1].Op == "sum" {
					st.ProjType = "int"
				}
				elemType = st.ProjType
			} else if st.Op == "sum" {
				st.ProjType = elemType
			}
		}
		if hadPrev {
			env["__pipe_elem__"] = prevPipe
		} else {
			delete(env, "__pipe_elem__")
		}
	}
}

func (c *checker) checkCallArityAndFSM(e *CallExpr) {
	id, ok := e.Fun.(*IdentExpr)
	if !ok {
		return
	}
	name := id.Name

	// E018: validate literal state names passed to FSM type conversions `OrderStatus("SHIPED")` or transition helpers
	for _, fd := range c.fsms {
		if len(fd.States) == 0 {
			continue
		}
		if name == fd.Name || name == "CanTransition"+fd.Name || name == "Transition"+fd.Name || name == "Next"+fd.Name {
			valid := map[string]bool{}
			var uniqStates []string
			for _, st := range fd.States {
				if !valid[st] {
					valid[st] = true
					uniqStates = append(uniqStates, st)
				}
			}
			for _, arg := range e.Args {
				if lit, ok := arg.(*LitExpr); ok && (lit.Kind == TokString || lit.Kind == TokRawString) {
					sv := strings.Trim(lit.Val, `"`+"`")
					if !valid[sv] {
						c.err("E018", lit.Span,
							fmt.Sprintf("unknown state %q for FSM %q in %s()", sv, fd.Name, name),
							fmt.Sprintf("valid states for %s: %s", fd.Name, strings.Join(uniqStates, ", ")))
					}
				}
			}
		}
	}

	// E019: check argument count on local F calls (skip variadic functions)
	if target, ok := c.funcs[name]; ok {
		isVariadic := len(target.Params) > 0 && strings.HasPrefix(target.Params[len(target.Params)-1].Type, "...")
		hasSpread := len(e.Args) > 0
		if hasSpread {
			if u, ok := e.Args[len(e.Args)-1].(*UnaryExpr); !ok || u.Op != TokEllipsis {
				hasSpread = false
			}
		}
		if !isVariadic && !hasSpread && len(e.Args) != len(target.Params) {
			c.err("E019", e.Span,
				fmt.Sprintf("wrong number of arguments in call to %s(): got %d, want %d", name, len(e.Args), len(target.Params)),
				fmt.Sprintf("signature: F %s(%s)", target.Name, formatParams(target.Params)))
		}
		return
	}

	// E019: check argument count on generated STORE CRUD functions
	for tName := range c.stores {
		wantMin, wantMax := -1, -1
		switch name {
		case "Save" + tName, "Get" + tName, "Delete" + tName:
			wantMin, wantMax = 1, 1
		case "Save" + tName + "Tx", "Get" + tName + "Tx", "Delete" + tName + "Tx":
			wantMin, wantMax = 2, 2
		case "List" + tName, "Count" + tName:
			// Variadic: ListT(whereAndArgs ...any)
			wantMin, wantMax = 0, 999
		case "List" + tName + "Tx", "Count" + tName + "Tx":
			// Variadic: ListTTx(tx, whereAndArgs ...any)
			wantMin, wantMax = 1, 999
		}
		if wantMin >= 0 && (len(e.Args) < wantMin || len(e.Args) > wantMax) {
			wantStr := fmt.Sprintf("%d", wantMin)
			if wantMin != wantMax {
				wantStr = fmt.Sprintf("%d..%d", wantMin, wantMax)
			}
			c.err("E019", e.Span,
				fmt.Sprintf("wrong number of arguments in STORE call %s(): got %d, want %s", name, len(e.Args), wantStr),
				fmt.Sprintf("STORE %s generates %s with %s argument(s)", tName, name, wantStr))
			return
		}
	}
}

func formatParams(ps []ParamDecl) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name+":"+p.Type)
	}
	return strings.Join(out, ", ")
}

var singleValStdlibCalls = map[string]bool{
	"os.Getenv": true, "strings.TrimSpace": true, "strings.Trim": true, "strings.TrimLeft": true,
	"strings.TrimRight": true, "strings.TrimPrefix": true, "strings.TrimSuffix": true,
	"strings.ToLower": true, "strings.ToUpper": true, "strings.ReplaceAll": true, "strings.Join": true,
	"fmt.Sprint": true, "fmt.Sprintf": true, "strconv.Itoa": true, "strconv.Quote": true,
	"filepath.Base": true, "filepath.Dir": true, "filepath.Ext": true, "filepath.Join": true, "filepath.Clean": true,
	"time.Now": true,
}

var errStdlibCalls = map[string]bool{
	"os.Getwd": true, "os.ReadFile": true, "os.ReadDir": true, "os.Stat": true, "os.Lstat": true,
	"os.Open": true, "os.OpenFile": true, "os.Create": true, "os.Hostname": true, "os.Executable": true,
	"os.MkdirTemp": true, "filepath.Abs": true, "exec.LookPath": true,
	"strconv.Atoi": true, "strconv.ParseFloat": true, "strconv.ParseInt": true, "strconv.ParseBool": true,
	"strconv.ParseUint": true, "strconv.Unquote": true,
	"time.Parse": true, "time.ParseDuration": true, "time.LoadLocation": true,
	"url.Parse": true, "url.ParseRequestURI": true, "regexp.Compile": true, "io.ReadAll": true,
	"http.Get": true, "http.Post": true, "http.NewRequest": true, "NET.get": true, "NET.post": true,
}

var errMethodCalls = map[string]bool{
	"RowsAffected": true, "LastInsertId": true, "Begin": true, "Exec": true,
	"Query": true, "QueryRow": true, "Scan": true, "Decode": true,
}

// isErrCall reports whether ex is a call returning (T, error), matching Dens `??` error-fallback semantics.
func (c *checker) isErrCall(ex Expr) bool {
	ce, ok := ex.(*CallExpr)
	if !ok {
		return false
	}
	if id, ok := ce.Fun.(*IdentExpr); ok {
		if fn, ok := c.funcs[id.Name]; ok {
			return strings.HasPrefix(fn.Return, "?") || strings.Contains(fn.Return, "error")
		}
		for tName := range c.stores {
			switch id.Name {
			case "List" + tName, "List" + tName + "Tx",
				"Get" + tName, "Get" + tName + "Tx",
				"Save" + tName, "Save" + tName + "Tx",
				"Count" + tName, "Count" + tName + "Tx",
				"Delete" + tName, "Delete" + tName + "Tx":
				return true
			}
		}
		return false
	}
	if fe, ok := ce.Fun.(*FieldExpr); ok && fe.X != nil {
		if pkg, ok := fe.X.(*IdentExpr); ok {
			full := pkg.Name + "." + fe.Field
			if singleValStdlibCalls[full] {
				return false
			}
			if pkg.Name == "J" || pkg.Name == "strings" || pkg.Name == "math" || pkg.Name == "slices" || pkg.Name == "maps" {
				return false
			}
			if errStdlibCalls[full] {
				return true
			}
		}
		if errMethodCalls[fe.Field] {
			return true
		}
	}
	return false
}

func (c *checker) inferExprType(ex Expr, env map[string]string) string {
	switch e := ex.(type) {
	case *LitExpr:
		switch e.Kind {
		case TokInt:
			return "int"
		case TokFloat:
			return "float64"
		case TokString, TokRawString:
			return "string"
		}
	case *MatchExpr:
		return e.ValType
	case *IdentExpr:
		if e.Name == "true" || e.Name == "false" {
			return "bool"
		}
		if t := env[e.Name]; t != "" {
			return t
		}
		return c.fsmStates[e.Name]
	case *IndexExpr:
		xt := c.inferExprType(e.X, env)
		if e.IsSlice {
			return xt
		}
		if strings.HasPrefix(xt, "[]") {
			return strings.TrimPrefix(xt, "[]")
		}
		if strings.HasPrefix(xt, "map[") {
			if rb := strings.IndexByte(xt, ']'); rb > 0 && rb+1 < len(xt) {
				return xt[rb+1:]
			}
		}
	case *BangExpr:
		return strings.TrimPrefix(c.inferExprType(e.X, env), "?")
	case *CompLitExpr:
		return e.TypeName
	case *PipeExpr:
		srcT := c.inferExprType(e.Source, env)
		for _, st := range e.Stages {
			switch st.Op {
			case "@":
				if st.ProjType != "" {
					srcT = "[]" + st.ProjType
				}
			case "sum":
				if st.ProjType != "" {
					srcT = st.ProjType
				} else {
					srcT = "int"
				}
			case "first", "last":
				srcT = strings.TrimPrefix(srcT, "[]")
			case "count":
				srcT = "int"
			}
		}
		return srcT
	case *UnaryExpr:
		switch e.Op {
		case TokAmp:
			if t := c.inferExprType(e.X, env); t != "" {
				return "*" + t
			}
		case TokStar:
			return strings.TrimPrefix(c.inferExprType(e.X, env), "*")
		case TokBang:
			return "bool"
		}
	case *BinaryExpr:
		if e.Op == TokPlus || e.Op == TokMinus || e.Op == TokStar || e.Op == TokSlash || e.Op == TokPercent {
			lt := c.inferExprType(e.Left, env)
			rt := c.inferExprType(e.Right, env)
			if e.Op == TokPlus && (lt == "string" || rt == "string") {
				return "string"
			}
			if lt == "float64" || rt == "float64" {
				return "float64"
			}
			if lt == "int64" || rt == "int64" {
				return "int64"
			}
			if lt != "" {
				return lt
			}
			return rt
		}
		if e.Op == TokEqEq || e.Op == TokNotEq || e.Op == TokLT || e.Op == TokLE || e.Op == TokGT || e.Op == TokGE || e.Op == TokAnd || e.Op == TokOr {
			return "bool"
		}
	case *FieldExpr:
		recv := ""
		if e.X != nil {
			recv = strings.TrimPrefix(c.inferExprType(e.X, env), "*")
		} else if pe := env["__pipe_elem__"]; pe != "" {
			recv = strings.TrimPrefix(pe, "*")
		}
		if recv != "" {
			if td, ok := c.types[recv]; ok {
				want := toGoExported(e.Field)
				for _, f := range td.Fields {
					if strings.EqualFold(f.Name, e.Field) || strings.EqualFold(toGoExported(f.Name), want) {
						return normalizeType(f.Type)
					}
				}
			}
		}
	case *CallExpr:
		if id, ok := e.Fun.(*IdentExpr); ok {
			switch id.Name {
			case "make":
				if len(e.Args) >= 1 {
					if aid, ok := e.Args[0].(*IdentExpr); ok {
						return normalizeType(aid.Name)
					}
				}
			case "append":
				if len(e.Args) >= 1 {
					return c.inferExprType(e.Args[0], env)
				}
			case "len", "cap":
				return "int"
			case "string":
				return "string"
			case "int", "int64", "float64":
				return id.Name
			}
			if ft := env[id.Name]; strings.HasPrefix(ft, "func->") {
				return strings.TrimPrefix(ft, "func->")
			}
			// User-defined F
			if fn, ok := c.funcs[id.Name]; ok {
				return normalizeType(fn.Return)
			}
			// STORE generated CRUD functions
			for tName := range c.stores {
				switch id.Name {
				case "List" + tName, "List" + tName + "Tx":
					return "[]" + tName
				case "Get" + tName, "Get" + tName + "Tx", "Save" + tName, "Save" + tName + "Tx":
					return tName
				case "Count" + tName, "Count" + tName + "Tx":
					return "int"
				}
			}
		}
		if fe, ok := e.Fun.(*FieldExpr); ok && fe.X != nil {
			if pkg, ok := fe.X.(*IdentExpr); ok {
				full := pkg.Name + "." + fe.Field
				switch full {
				case "J.str", "os.Getenv", "os.Getwd", "filepath.Abs", "filepath.Base", "filepath.Dir", "filepath.Ext", "filepath.Join", "filepath.Clean",
					"fmt.Sprint", "fmt.Sprintf", "strconv.Itoa", "strconv.Quote", "exec.LookPath":
					return "string"
				case "J.int", "strconv.Atoi":
					return "int"
				case "J.bool", "strings.Contains", "strings.HasPrefix", "strings.HasSuffix", "strings.EqualFold":
					return "bool"
				case "J.float", "strconv.ParseFloat":
					return "float64"
				case "J.obj":
					return "map[string]any"
				case "J.arr":
					return "[]any"
				case "strings.Split":
					return "[]string"
				}
				if pkg.Name == "strings" {
					return "string"
				}
			}
		}
	}
	return ""
}

func (c *checker) inferPipeProjType(arg Expr, elemType string, env map[string]string) string {
	if fe, ok := arg.(*FieldExpr); ok && fe.X == nil && elemType != "" {
		if td, ok := c.types[elemType]; ok {
			want := toGoExported(fe.Field)
			for _, f := range td.Fields {
				if strings.EqualFold(f.Name, fe.Field) || strings.EqualFold(toGoExported(f.Name), want) {
					return normalizeType(f.Type)
				}
			}
		}
	}
	return c.inferExprType(arg, env)
}

func toGoExported(name string) string {
	parts := strings.Split(name, "_")
	var b strings.Builder
	for _, p := range parts {
		if len(p) > 0 {
			b.WriteString(strings.ToUpper(p[:1]))
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

func canonicalFieldName(td *TypeDecl, name string) string {
	want := toGoExported(name)
	for _, f := range td.Fields {
		if strings.EqualFold(f.Name, name) || strings.EqualFold(toGoExported(f.Name), want) {
			return toGoExported(f.Name)
		}
	}
	return ""
}

func (c *checker) normalizeHeaderFieldCasing(header string, env map[string]string) string {
	toks, _ := Lex("", header)
	var out []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Kind == TokEOF || t.Kind == TokNewline {
			continue
		}
		if t.Kind == TokIdent && i+2 < len(toks) && toks[i+1].Kind == TokDot && toks[i+2].Kind == TokIdent {
			curType := strings.TrimPrefix(env[t.Lit], "*")
			out = append(out, t.Lit)
			for i+2 < len(toks) && toks[i+1].Kind == TokDot && toks[i+2].Kind == TokIdent {
				field := toks[i+2].Lit
				if td, ok := c.types[curType]; ok && len(td.Fields) > 0 {
					if canon := canonicalFieldName(td, field); canon != "" {
						field = canon
						nextType := ""
						want := toGoExported(canon)
						for _, f := range td.Fields {
							if strings.EqualFold(toGoExported(f.Name), want) {
								nextType = strings.TrimPrefix(normalizeType(f.Type), "*")
								break
							}
						}
						curType = nextType
					} else {
						curType = ""
					}
				} else {
					curType = ""
				}
				out = append(out, ".", field)
				i += 2
			}
			continue
		}
		out = append(out, t.Lit)
	}
	return strings.Join(out, " ")
}

func hasField(td *TypeDecl, name string) bool {
	return canonicalFieldName(td, name) != ""
}

func fieldList(td *TypeDecl) string {
	var out []string
	for _, f := range td.Fields {
		if len(f.Name) > 0 {
			out = append(out, toGoExported(f.Name))
		}
	}
	return strings.Join(out, ", ")
}

func displayRet(ret string) string {
	if ret == "" {
		return "void"
	}
	return ret
}

func suggestErrRet(ret string) string {
	if ret == "" {
		return "any"
	}
	return ret
}

func compactTypeSpaces(t string) string {
	t = strings.TrimSpace(t)
	for _, pair := range [][2]string{
		{"* ", "*"}, {"( ", "("}, {" )", ")"}, {" ,", ","}, {", ", ","},
		{"[ ", "["}, {" ]", "]"}, {"] ", "]"}, {" ?", "?"}, {"? ", "?"},
	} {
		for strings.Contains(t, pair[0]) {
			t = strings.ReplaceAll(t, pair[0], pair[1])
		}
	}
	return strings.ReplaceAll(t, ",", ", ")
}

func funcLitReturnType(sig string) string {
	open := strings.IndexByte(sig, '(')
	if open < 0 {
		return ""
	}
	depth := 0
	closeIdx := -1
	for i := open; i < len(sig); i++ {
		if sig[i] == '(' {
			depth++
		} else if sig[i] == ')' {
			depth--
			if depth == 0 {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx < 0 || closeIdx+1 >= len(sig) {
		return ""
	}
	return compactTypeSpaces(sig[closeIdx+1:])
}

func parseFuncLitParams(sig string) map[string]string {
	out := map[string]string{}
	open := strings.IndexByte(sig, '(')
	if open < 0 {
		return out
	}
	depth := 0
	closeIdx := -1
	for i := open; i < len(sig); i++ {
		if sig[i] == '(' {
			depth++
		} else if sig[i] == ')' {
			depth--
			if depth == 0 {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx <= open+1 {
		return out
	}
	inner := sig[open+1 : closeIdx]
	groups := splitTopLevelComma(inner)
	var pending []string
	for _, g := range groups {
		g = compactTypeSpaces(g)
		if g == "" {
			continue
		}
		if colon := strings.IndexByte(g, ':'); colon > 0 {
			name := strings.TrimSpace(g[:colon])
			typ := normalizeType(strings.TrimSpace(g[colon+1:]))
			out[name] = typ
			continue
		}
		fields := strings.Fields(g)
		if len(fields) == 1 {
			pending = append(pending, fields[0])
		} else if len(fields) >= 2 {
			typ := normalizeType(strings.Join(fields[1:], " "))
			out[fields[0]] = typ
			for _, p := range pending {
				out[p] = typ
			}
			pending = nil
		}
	}
	return out
}

func splitTopLevelComma(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func splitTupleTypes(ret string) []string {
	ret = strings.TrimSpace(ret)
	if strings.HasPrefix(ret, "(") && strings.HasSuffix(ret, ")") {
		return splitTopLevelComma(ret[1 : len(ret)-1])
	}
	return nil
}

func (c *checker) bindRangeLoopVars(headerRaw string, env map[string]string) {
	idx := strings.Index(headerRaw, ":= range ")
	if idx < 0 {
		return
	}
	lhs := strings.TrimSpace(headerRaw[:idx])
	iterRaw := strings.ReplaceAll(strings.TrimSpace(headerRaw[idx+len(":= range "):]), " ", "")
	iterType := c.resolveIdentOrFieldChain(iterRaw, env)
	if iterType == "" {
		return
	}
	vars := splitTopLevelComma(lhs)
	if strings.HasPrefix(iterType, "[]") {
		elem := strings.TrimPrefix(iterType, "[]")
		if len(vars) >= 1 && vars[0] != "_" && vars[0] != "" {
			env[vars[0]] = "int"
		}
		if len(vars) >= 2 && vars[1] != "_" && vars[1] != "" {
			env[vars[1]] = elem
		}
	} else if strings.HasPrefix(iterType, "map[") {
		if rb := strings.IndexByte(iterType, ']'); rb > 4 && rb+1 < len(iterType) {
			kType := normalizeType(iterType[4:rb])
			vType := normalizeType(iterType[rb+1:])
			if len(vars) >= 1 && vars[0] != "_" && vars[0] != "" {
				env[vars[0]] = kType
			}
			if len(vars) >= 2 && vars[1] != "_" && vars[1] != "" {
				env[vars[1]] = vType
			}
		}
	}
}

func (c *checker) resolveIdentOrFieldChain(chain string, env map[string]string) string {
	parts := strings.Split(chain, ".")
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	cur := env[parts[0]]
	for _, field := range parts[1:] {
		if cur == "" {
			return ""
		}
		recv := strings.TrimPrefix(cur, "*")
		td, ok := c.types[recv]
		if !ok {
			return ""
		}
		want := toGoExported(field)
		found := ""
		for _, f := range td.Fields {
			if strings.EqualFold(f.Name, field) || strings.EqualFold(toGoExported(f.Name), want) {
				found = normalizeType(f.Type)
				break
			}
		}
		cur = found
	}
	return cur
}
