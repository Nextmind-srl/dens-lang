package parser2

import (
	"fmt"
	"strings"
)

// Check runs Nim-style pre-transpilation static checks with local type inference on a parsed Module.
func Check(mod *Module) []Diagnostic {
	c := &checker{
		mod:    mod,
		types:  map[string]*TypeDecl{},
		funcs:  map[string]*FuncDecl{},
		stores: map[string]*StoreDecl{},
		vars:   map[string]string{},
	}
	for _, td := range mod.Types {
		c.types[td.Name] = td
	}
	for _, fn := range mod.Funcs {
		c.funcs[fn.Name] = fn
	}
	for _, vd := range mod.Vars {
		c.vars[vd.Name] = normalizeType(vd.Type)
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
	c.checkHTTPDataRaces()
	return c.diags
}

type checker struct {
	mod    *Module
	types  map[string]*TypeDecl
	funcs  map[string]*FuncDecl
	stores map[string]*StoreDecl
	vars   map[string]string
	diags  []Diagnostic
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
		case *AssignStmt:
			for _, r := range s.Right {
				c.checkExpr(fn, r, env, canFail, "")
			}
			for _, l := range s.Left {
				c.checkExpr(fn, l, env, canFail, "")
			}
			if s.Op == TokDefine && len(s.Left) == 1 && len(s.Right) == 1 {
				if id, ok := s.Left[0].(*IdentExpr); ok {
					if inferred := c.inferExprType(s.Right[0], env); inferred != "" {
						env[id.Name] = inferred
					}
				}
			}
			if s.Op == TokPlusEq && len(s.Left) == 1 {
				lhsType := c.inferExprType(s.Left[0], env)
				if strings.HasPrefix(lhsType, "[]") {
					s.IsSliceAppend = true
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
				}
			}
			// Child scope inherits outer locals
			child := map[string]string{}
			for k, v := range env {
				child[k] = v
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
				fmt.Sprintf("change signature to `F %s(...)->?%s` or handle the error explicitly with `v, err := ...`", fn.Name, suggestErrRet(fn.Return)))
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
	case *CallExpr:
		c.checkExpr(fn, e.Fun, env, canFail, pipeElemType)
		for _, a := range e.Args {
			c.checkExpr(fn, a, env, canFail, pipeElemType)
		}
	case *IndexExpr:
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Index, env, canFail, pipeElemType)
	case *CompLitExpr:
		for _, el := range e.Elems {
			if el.Val != nil {
				c.checkExpr(fn, el.Val, env, canFail, pipeElemType)
			}
		}
	case *FieldExpr:
		if e.X == nil && pipeElemType != "" {
			// Implicit pipeline item `.field`: verify field exists on struct T!
			if td, ok := c.types[pipeElemType]; ok {
				if !hasField(td, e.Field) {
					c.err("E003", e.Span,
						fmt.Sprintf("type %q has no field %q in pipeline expression", td.Name, e.Field),
						fmt.Sprintf("valid fields on %s: %s", td.Name, fieldList(td)))
				}
			}
		} else if e.X != nil {
			c.checkExpr(fn, e.X, env, canFail, pipeElemType)
			// Direct struct field access `x.Foo`: verify field exists on declared T!
			recvType := strings.TrimPrefix(c.inferExprType(e.X, env), "*")
			if td, ok := c.types[recvType]; ok {
				// Allow generated Validate() method on T structs
				if e.Field != "Validate" && !hasField(td, e.Field) {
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
		// Fallback to enclosing function's return type if ValType is still unknown
		if e.ValType == "" && fn.Return != "" {
			e.ValType = normalizeType(fn.Return)
		}
	case *CatchExpr:
		c.checkExpr(fn, e.X, env, canFail, pipeElemType)
		c.checkExpr(fn, e.Handler, env, canFail, pipeElemType)
	case *LambdaExpr:
		c.checkExpr(fn, e.Body, env, canFail, pipeElemType)
	case *PipeExpr:
		c.checkExpr(fn, e.Source, env, canFail, pipeElemType)
		srcType := c.inferExprType(e.Source, env)
		elemType := ""
		if strings.HasPrefix(srcType, "[]") {
			elemType = strings.TrimPrefix(srcType, "[]")
		}
		e.ElemType = elemType
		for i := range e.Stages {
			st := &e.Stages[i]
			if !validPipeOps[st.Op] {
				c.err("E009", st.Span,
					fmt.Sprintf("unknown pipeline stage %q", st.Op),
					"valid stages: ?(pred), @(proj), fold(init, fn), first, sum, count, sort, take, rev")
			}
			for _, a := range st.Args {
				c.checkExpr(fn, a, env, canFail, elemType)
			}
			// Infer real projected element type for `@(.field)` or `@(expr)`!
			if st.Op == "@" && len(st.Args) > 0 {
				st.ProjType = c.inferPipeProjType(st.Args[0], elemType, env)
				// If next stage is `sum` and ProjType couldn't be inferred, default to int
				if st.ProjType == "" && i+1 < len(e.Stages) && e.Stages[i+1].Op == "sum" {
					st.ProjType = "int"
				}
				elemType = st.ProjType
			}
		}
	}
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
		return env[e.Name]
	case *BangExpr:
		return strings.TrimPrefix(c.inferExprType(e.X, env), "?")
	case *CompLitExpr:
		return e.TypeName
	case *PipeExpr:
		srcT := c.inferExprType(e.Source, env)
		for _, st := range e.Stages {
			switch st.Op {
			case "first", "last":
				srcT = strings.TrimPrefix(srcT, "[]")
			case "count":
				srcT = "int"
			}
		}
		return srcT
	case *CallExpr:
		if id, ok := e.Fun.(*IdentExpr); ok {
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

func hasField(td *TypeDecl, name string) bool {
	want := toGoExported(name)
	for _, f := range td.Fields {
		if strings.EqualFold(f.Name, name) || strings.EqualFold(toGoExported(f.Name), want) {
			return true
		}
	}
	return false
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
