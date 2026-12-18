package parser2

import (
	"fmt"
	"go/format"
	"strings"
)

// EmitFuncGo emits idiomatic, gofmt'd Go code for a checked FuncDecl directly from the AST (zero regexes).
func EmitFuncGo(fn *FuncDecl) (string, error) {
	e := &emitter{fn: fn, canFail: strings.HasPrefix(fn.Return, "?")}
	var params []string
	for _, p := range fn.Params {
		params = append(params, fmt.Sprintf("%s %s", p.Name, goTypeName(p.Type)))
	}
	retSig := ""
	if fn.Return != "" {
		if fn.Return == "?" {
			retSig = "error"
		} else if strings.HasPrefix(fn.Return, "?") {
			retSig = fmt.Sprintf("(%s, error)", goTypeName(strings.TrimPrefix(fn.Return, "?")))
		} else {
			retSig = goTypeName(fn.Return)
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "func %s(%s) %s {\n", fn.Name, strings.Join(params, ", "), retSig)
	for _, st := range fn.Body {
		e.emitStmt(&out, st)
	}
	if fn.Return == "?" {
		if len(fn.Body) == 0 {
			out.WriteString("\treturn nil\n")
		} else if _, isRet := fn.Body[len(fn.Body)-1].(*ReturnStmt); !isRet {
			out.WriteString("\treturn nil\n")
		}
	}
	out.WriteString("}\n")
	formatted, err := format.Source([]byte(out.String()))
	if err != nil {
		return out.String(), fmt.Errorf("gofmt failed on emitted Go for %s: %w\n%s", fn.Name, err, out.String())
	}
	return string(formatted), nil
}

type emitter struct {
	fn      *FuncDecl
	canFail bool
	tmpSeq  int
}

func (e *emitter) nextTmp(prefix string) string {
	e.tmpSeq++
	return fmt.Sprintf("_%s%d", prefix, e.tmpSeq)
}

func goTypeName(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	// Tuple return `(time.Time,b)` -> `(time.Time, bool)`
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		inner := t[1 : len(t)-1]
		parts := strings.Split(inner, ",")
		for i, p := range parts {
			parts[i] = goTypeName(p)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	// Dens map shorthand `{s:any}` -> `map[string]any`
	if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
		inner := t[1 : len(t)-1]
		if idx := strings.IndexByte(inner, ':'); idx > 0 {
			return fmt.Sprintf("map[%s]%s", goTypeName(inner[:idx]), goTypeName(inner[idx+1:]))
		}
	}
	switch t {
	case "s":
		return "string"
	case "i":
		return "int"
	case "f":
		return "float64"
	case "b":
		return "bool"
	case "i64":
		return "int64"
	case "money":
		return "int64"
	}
	if strings.HasPrefix(t, "...") {
		return "..." + goTypeName(strings.TrimPrefix(t, "..."))
	}
	if strings.HasPrefix(t, "[]") {
		return "[]" + goTypeName(strings.TrimPrefix(t, "[]"))
	}
	if strings.HasPrefix(t, "map[") {
		if idx := strings.IndexByte(t, ']'); idx > 4 {
			return fmt.Sprintf("map[%s]%s", goTypeName(t[4:idx]), goTypeName(t[idx+1:]))
		}
	}
	for _, pfx := range []string{"chan<- ", "<-chan ", "chan "} {
		if strings.HasPrefix(t, pfx) {
			return pfx + goTypeName(strings.TrimPrefix(t, pfx))
		}
	}
	if strings.HasPrefix(t, "*") {
		return "*" + goTypeName(strings.TrimPrefix(t, "*"))
	}
	return t
}

func zeroVal(ret string) string {
	t := strings.TrimPrefix(ret, "?")
	switch goTypeName(t) {
	case "int", "int64", "float64":
		return "0"
	case "string":
		return `""`
	case "bool":
		return "false"
	case "any":
		return "nil"
	default:
		gt := goTypeName(t)
		if strings.HasPrefix(gt, "[]") || strings.HasPrefix(gt, "*") || strings.HasPrefix(gt, "map") {
			return "nil"
		}
		return gt + "{}"
	}
}

func (e *emitter) errReturn(errExpr string) string {
	if e.fn.Return == "?" {
		return "return " + errExpr
	}
	if e.fn.ReturnIsFSM {
		return `return "", ` + errExpr
	}
	return fmt.Sprintf("return %s, %s", zeroVal(e.fn.Return), errExpr)
}

func (e *emitter) emitStmt(out *strings.Builder, st Stmt) {
	switch s := st.(type) {
	case *FailStmt:
		condStr := e.emitExpr(out, s.Cond, "")
		msgStr := `""`
		if s.Msg != nil {
			msgStr = e.emitExpr(out, s.Msg, "")
		}
		errExpr := fmt.Sprintf("errors.New(%s)", msgStr)
		if s.Status > 0 {
			errExpr = fmt.Sprintf("HTTPError{Code: %d, Msg: %s}", s.Status, msgStr)
		} else if strings.HasPrefix(msgStr, "HTTPErr(") || strings.HasPrefix(msgStr, "HTTPError{") || strings.HasPrefix(msgStr, "fmt.Errorf(") || strings.HasPrefix(msgStr, "errors.New(") {
			errExpr = msgStr
		}
		if condStr == "true" {
			fmt.Fprintf(out, "\t%s\n", e.errReturn(errExpr))
		} else {
			fmt.Fprintf(out, "\tif %s {\n\t\t%s\n\t}\n", condStr, e.errReturn(errExpr))
		}

	case *ReturnStmt:
		var vals []string
		if s.Value != nil {
			vals = append(vals, e.emitExpr(out, s.Value, ""))
		}
		for _, extra := range s.Values {
			vals = append(vals, e.emitExpr(out, extra, ""))
		}
		valStr := strings.Join(vals, ", ")
		retLine := "return"
		if e.fn.Return == "?" {
			if valStr == "" {
				retLine = "return nil"
			} else {
				retLine = "return " + valStr
			}
		} else if e.canFail {
			if s.IsDirectErrReturn || len(s.Values) > 0 {
				retLine = "return " + valStr
			} else {
				if valStr == "" {
					valStr = zeroVal(e.fn.Return)
				}
				retLine = fmt.Sprintf("return %s, nil", valStr)
			}
		} else if valStr != "" {
			retLine = "return " + valStr
		}
		if s.Cond != nil {
			condStr := e.emitExpr(out, s.Cond, "")
			fmt.Fprintf(out, "\tif %s {\n\t\t%s\n\t}\n", condStr, retLine)
		} else {
			fmt.Fprintf(out, "\t%s\n", retLine)
		}

	case *AssignStmt:
		// Inline catch assignment: `v := expr !! e => handler`
		if len(s.Left) == 1 && len(s.Right) == 1 {
			if ce, ok := s.Right[0].(*CatchExpr); ok {
				lhs := e.emitExpr(out, s.Left[0], "")
				errName := ce.ErrVar
				if errName == "" || errName == "_" {
					errName = e.nextTmp("err")
				}
				inner := e.emitExpr(out, ce.X, "")
				handler := ce.HandlerRaw
				if handler == "" && ce.Handler != nil {
					handler = e.emitExpr(out, ce.Handler, "")
				}
				op := ":="
				if s.Op == TokEq && lhs != "_" {
					fmt.Fprintf(out, "\tvar %s error\n", errName)
					op = "="
				}
				fmt.Fprintf(out, "\t%s, %s %s %s\n\tif %s != nil {\n\t\t%s\n\t}\n", lhs, errName, op, inner, errName, handler)
				return
			}
		}
		// Conditional update without wildcard: `x = ? cond => val` -> `if cond { x = val }` (no `any` temp var!)
		if s.Op == TokEq && len(s.Left) == 1 && len(s.Right) == 1 {
			if me, ok := s.Right[0].(*MatchExpr); ok && len(me.Arms) > 0 && me.Arms[len(me.Arms)-1].Cond != nil {
				lhs := e.emitExpr(out, s.Left[0], "")
				for i, arm := range me.Arms {
					cond := e.emitExpr(out, arm.Cond, "")
					if i == 0 {
						fmt.Fprintf(out, "\tif %s {\n", cond)
					} else {
						fmt.Fprintf(out, "\t} else if %s {\n", cond)
					}
					v := e.emitExpr(out, arm.Val, "")
					fmt.Fprintf(out, "\t\t%s = %s\n", lhs, v)
				}
				out.WriteString("\t}\n")
				return
			}
		}
		// AST-driven slice append: `xs += v` or `xs += ...ys` (no regex heuristic!)
		if s.Op == TokPlusEq && s.IsSliceAppend && len(s.Left) == 1 && len(s.Right) == 1 {
			lhs := e.emitExpr(out, s.Left[0], "")
			if u, ok := s.Right[0].(*UnaryExpr); ok && u.Op == TokEllipsis {
				rhs := e.emitExpr(out, u.X, "")
				fmt.Fprintf(out, "\t%s = append(%s, %s...)\n", lhs, lhs, rhs)
				return
			}
			rhs := e.emitExpr(out, s.Right[0], "")
			fmt.Fprintf(out, "\t%s = append(%s, %s)\n", lhs, lhs, rhs)
			return
		}
		if s.Op == TokLArrow && len(s.Left) == 1 && len(s.Right) == 1 {
			fmt.Fprintf(out, "\t%s <- %s\n", e.emitExpr(out, s.Left[0], ""), e.emitExpr(out, s.Right[0], ""))
			return
		}
		var ls, rs []string
		for _, l := range s.Left {
			ls = append(ls, e.emitExpr(out, l, ""))
		}
		for _, r := range s.Right {
			rs = append(rs, e.emitExpr(out, r, ""))
		}
		op := "="
		switch s.Op {
		case TokDefine:
			op = ":="
		case TokPlusEq:
			op = "+="
		case TokMinusEq:
			op = "-="
		}
		fmt.Fprintf(out, "\t%s %s %s\n", strings.Join(ls, ", "), op, strings.Join(rs, ", "))

	case *BlockStmt:
		switch s.Kind {
		case "tx":
			if s.InMemory {
				// In-memory transaction scope (no SQL DB): run statements inside an isolated block
				out.WriteString("\t{\n")
				for _, inner := range s.Stmts {
					e.emitStmt(out, inner)
				}
				out.WriteString("\t}\n")
			} else {
				dbVar := s.DBVar
				if dbVar == "" {
					dbVar = "db"
				}
				fmt.Fprintf(out, "\t{\n\t\ttx, _txErr := %s.Begin()\n\t\tif _txErr != nil {\n\t\t\t%s\n\t\t}\n\t\tdefer tx.Rollback()\n", dbVar, e.errReturn("_txErr"))
				for _, inner := range s.Stmts {
					e.emitStmt(out, inner)
				}
				fmt.Fprintf(out, "\t\tif _txErr = tx.Commit(); _txErr != nil {\n\t\t\t%s\n\t\t}\n\t}\n", e.errReturn("_txErr"))
			}
		case "spawn":
			out.WriteString("\tgo func() {\n")
			sub := &emitter{fn: &FuncDecl{Name: "spawn"}, canFail: false}
			for _, inner := range s.Stmts {
				sub.emitStmt(out, inner)
			}
			out.WriteString("\t}()\n")
		case "par":
			wg := e.nextTmp("wg")
			fmt.Fprintf(out, "\tvar %s sync.WaitGroup\n", wg)
			sub := &emitter{fn: &FuncDecl{Name: "par"}, canFail: false}
			for _, inner := range s.Stmts {
				fmt.Fprintf(out, "\t%s.Add(1)\n\tgo func() {\n\t\tdefer %s.Done()\n", wg, wg)
				sub.emitStmt(out, inner)
				out.WriteString("\t}()\n")
			}
			fmt.Fprintf(out, "\t%s.Wait()\n", wg)
		case "retry":
			nStr := "3"
			if s.Arg != nil {
				nStr = e.emitExpr(out, s.Arg, "")
			}
			att := e.nextTmp("att")
			rErr := e.nextTmp("rErr")
			fmt.Fprintf(out, "\tvar %s error\n\tfor %s := 0; %s < %s; %s++ {\n\t\t%s = func() error {\n", rErr, att, att, nStr, att, rErr)
			sub := &emitter{fn: &FuncDecl{Name: "retry", Return: "?"}, canFail: true}
			for _, inner := range s.Stmts {
				sub.emitStmt(out, inner)
			}
			fmt.Fprintf(out, "\t\t\treturn nil\n\t\t}()\n\t\tif %s == nil {\n\t\t\tbreak\n\t\t}\n\t}\n", rErr)
			if e.canFail {
				fmt.Fprintf(out, "\tif %s != nil {\n\t\t%s\n\t}\n", rErr, e.errReturn(rErr))
			}
		case "timeout":
			dStr := "5000"
			if s.Arg != nil {
				dStr = e.emitExpr(out, s.Arg, "")
			}
			ch := e.nextTmp("toCh")
			tErr := e.nextTmp("toErr")
			fmt.Fprintf(out, "\t%s := make(chan error, 1)\n\tgo func() {\n\t\t%s <- func() error {\n", ch, ch)
			sub := &emitter{fn: &FuncDecl{Name: "timeout", Return: "?"}, canFail: true}
			for _, inner := range s.Stmts {
				sub.emitStmt(out, inner)
			}
			fmt.Fprintf(out, "\t\t\treturn nil\n\t\t}()\n\t}()\n\tvar %s error\n\tselect {\n\tcase %s = <-%s:\n\tcase <-time.After(time.Duration(%s) * time.Millisecond):\n\t\t%s = errors.New(\"timeout\")\n\t}\n", tErr, tErr, ch, dStr, tErr)
			if e.canFail {
				fmt.Fprintf(out, "\tif %s != nil {\n\t\t%s\n\t}\n", tErr, e.errReturn(tErr))
			}
		case "if", "for", "switch":
			fmt.Fprintf(out, "\t%s %s {\n", s.Kind, s.HeaderRaw)
			for _, inner := range s.Stmts {
				e.emitStmt(out, inner)
			}
			if len(s.ElseStmts) > 0 {
				out.WriteString("\t} else {\n")
				for _, inner := range s.ElseStmts {
					e.emitStmt(out, inner)
				}
			}
			out.WriteString("\t}\n")
		default:
			out.WriteString("\t{\n")
			for _, inner := range s.Stmts {
				e.emitStmt(out, inner)
			}
			out.WriteString("\t}\n")
		}

	case *RawStmt:
		fmt.Fprintf(out, "\t%s\n", s.Code)

	case *CaseStmt:
		if s.IsDefault {
			out.WriteString("\tdefault:\n")
		} else {
			var es []string
			for _, ex := range s.Exprs {
				es = append(es, e.emitExpr(out, ex, ""))
			}
			fmt.Fprintf(out, "\tcase %s:\n", strings.Join(es, ", "))
		}

	case *IncDecStmt:
		op := "++"
		if s.Op == TokMinusMin {
			op = "--"
		}
		fmt.Fprintf(out, "\t%s%s\n", e.emitExpr(out, s.X, ""), op)

	case *ExprStmt:
		if b, ok := s.Expr.(*BangExpr); ok {
			// Statement-level `call()!`: discard value cleanly if any, propagate error
			errV := e.nextTmp("err")
			inner := e.emitExpr(out, b.X, "")
			fmt.Fprintf(out, "\tif %s := %s; %s != nil {\n\t\t%s\n\t}\n", errV, inner, errV, e.errReturn(errV))
			return
		}
		ex := e.emitExpr(out, s.Expr, "")
		if ex != "" {
			if s.Prefix != "" {
				fmt.Fprintf(out, "\t%s %s\n", s.Prefix, ex)
			} else {
				fmt.Fprintf(out, "\t%s\n", ex)
			}
		}
	}
}

// emitExpr emits an expression, hoisting multi-statement constructs (nested ??, pipelines, !) into temp vars on `out`.
func (e *emitter) emitExpr(out *strings.Builder, ex Expr, itemVar string) string {
	if ex == nil {
		return ""
	}
	switch x := ex.(type) {
	case *IdentExpr:
		if x.Name == "." && itemVar != "" {
			return itemVar
		}
		return x.Name
	case *LitExpr:
		return x.Val
	case *UnaryExpr:
		if x.Op == TokEllipsis {
			return e.emitExpr(out, x.X, itemVar) + "..."
		}
		return tokOpStr(x.Op) + e.emitExpr(out, x.X, itemVar)
	case *BinaryExpr:
		return fmt.Sprintf("(%s %s %s)", e.emitExpr(out, x.Left, itemVar), tokOpStr(x.Op), e.emitExpr(out, x.Right, itemVar))
	case *FieldExpr:
		if x.X == nil {
			// Implicit pipeline item `.user_id` -> `_it.UserId` (Go exported PascalCase)
			return itemVar + "." + toGoExported(x.Field)
		}
		return e.emitExpr(out, x.X, itemVar) + "." + x.Field
	case *IndexExpr:
		if x.IsSlice {
			return fmt.Sprintf("%s[%s:%s]", e.emitExpr(out, x.X, itemVar), e.emitExpr(out, x.Index, itemVar), e.emitExpr(out, x.High, itemVar))
		}
		return fmt.Sprintf("%s[%s]", e.emitExpr(out, x.X, itemVar), e.emitExpr(out, x.Index, itemVar))
	case *CallExpr:
		fn := e.emitExpr(out, x.Fun, itemVar)
		var args []string
		for _, a := range x.Args {
			args = append(args, e.emitExpr(out, a, itemVar))
		}
		if fn == "make" && len(args) >= 1 {
			args[0] = goTypeName(args[0])
		} else if len(args) == 1 && (fn == "i64" || fn == "money") {
			fn = "int64"
		}
		return fmt.Sprintf("%s(%s)", fn, strings.Join(args, ", "))
	case *CompLitExpr:
		var elems []string
		for _, el := range x.Elems {
			if el.Key != nil {
				elems = append(elems, fmt.Sprintf("%s: %s", e.emitExpr(out, el.Key, itemVar), e.emitExpr(out, el.Val, itemVar)))
			} else {
				elems = append(elems, e.emitExpr(out, el.Val, itemVar))
			}
		}
		return fmt.Sprintf("%s{%s}", goTypeName(x.TypeName), strings.Join(elems, ", "))

	case *BangExpr:
		v := e.nextTmp("v")
		errV := e.nextTmp("err")
		inner := e.emitExpr(out, x.X, itemVar)
		fmt.Fprintf(out, "\t%s, %s := %s\n\tif %s != nil {\n\t\t%s\n\t}\n",
			v, errV, inner, errV, e.errReturn(errV))
		return v

	case *CoalesceExpr:
		// Nested `a ?? b ?? c` cleanly hoists left-to-right; supports (T, error) calls, string, numeric, slice/pointer/map/any!
		tmp := e.nextTmp("co")
		if x.LeftCanFail {
			errV := e.nextTmp("coErr")
			lv := e.emitExpr(out, x.Left, itemVar)
			fmt.Fprintf(out, "\t%s, %s := %s\n\tif %s != nil {\n", tmp, errV, lv, errV)
			rv := e.emitExpr(out, x.Right, itemVar)
			fmt.Fprintf(out, "\t\t%s = %s\n\t}\n", tmp, rv)
			return tmp
		}
		lv := e.emitExpr(out, x.Left, itemVar)
		zeroCond := fmt.Sprintf("%s == \"\"", tmp)
		lt := goTypeName(x.LeftType)
		switch {
		case lt == "int" || lt == "int64" || lt == "float64":
			zeroCond = fmt.Sprintf("%s == 0", tmp)
		case lt == "bool":
			zeroCond = fmt.Sprintf("!%s", tmp)
		case lt == "any" || strings.HasPrefix(lt, "[]") || strings.HasPrefix(lt, "*") || strings.HasPrefix(lt, "map["):
			zeroCond = fmt.Sprintf("%s == nil", tmp)
		}
		fmt.Fprintf(out, "\t%s := %s\n\tif %s {\n", tmp, lv, zeroCond)
		rv := e.emitExpr(out, x.Right, itemVar)
		fmt.Fprintf(out, "\t\t%s = %s\n\t}\n", tmp, rv)
		return tmp

	case *MatchExpr:
		// `? cond => a | cond2 => b | _ => c` hoisted cleanly to a typed temp var
		tmp := e.nextTmp("m")
		vt := goTypeName(x.ValType)
		if vt == "" {
			vt = "any"
		}
		fmt.Fprintf(out, "\tvar %s %s\n", tmp, vt)
		for i, arm := range x.Arms {
			if arm.Cond == nil {
				if i == 0 {
					v := e.emitExpr(out, arm.Val, itemVar)
					fmt.Fprintf(out, "\t%s = %s\n", tmp, v)
				} else {
					out.WriteString("\t} else {\n")
					v := e.emitExpr(out, arm.Val, itemVar)
					fmt.Fprintf(out, "\t\t%s = %s\n\t}\n", tmp, v)
				}
			} else {
				cond := e.emitExpr(out, arm.Cond, itemVar)
				if i == 0 {
					fmt.Fprintf(out, "\tif %s {\n", cond)
				} else {
					fmt.Fprintf(out, "\t} else if %s {\n", cond)
				}
				v := e.emitExpr(out, arm.Val, itemVar)
				fmt.Fprintf(out, "\t\t%s = %s\n", tmp, v)
				if i == len(x.Arms)-1 {
					out.WriteString("\t}\n")
				}
			}
		}
		return tmp

	case *CatchExpr:
		// Bare statement `expr !! e => handler`
		errName := x.ErrVar
		if errName == "" || errName == "_" {
			errName = e.nextTmp("err")
		}
		inner := e.emitExpr(out, x.X, itemVar)
		handler := x.HandlerRaw
		if handler == "" && x.Handler != nil {
			handler = e.emitExpr(out, x.Handler, itemVar)
		}
		fmt.Fprintf(out, "\tif %s := %s; %s != nil {\n\t\t%s\n\t}\n", errName, inner, errName, handler)
		return ""

	case *FuncLitExpr:
		var fb strings.Builder
		fb.WriteString(x.Sig)
		fb.WriteString(" {\n")
		sub := &emitter{fn: &FuncDecl{Name: "closure"}, canFail: false}
		for _, st := range x.Body {
			sub.emitStmt(&fb, st)
		}
		fb.WriteString("}")
		return fb.String()

	case *TypeAssertExpr:
		return fmt.Sprintf("%s.%s", e.emitExpr(out, x.X, itemVar), x.TypeText)

	case *PipeExpr:
		return e.emitPipeline(out, x)
	}
	return ""
}

func (e *emitter) emitPipeline(out *strings.Builder, pe *PipeExpr) string {
	cur := e.emitExpr(out, pe.Source, "")
	for _, st := range pe.Stages {
		switch st.Op {
		case "?":
			// Filter: `xs | ?(pred)`
			res := e.nextTmp("flt")
			it := e.nextTmp("it")
			fmt.Fprintf(out, "\t%s := %s[:0:0]\n\tfor _, %s := range %s {\n", res, cur, it, cur)
			pred := "true"
			if len(st.Args) > 0 {
				pred = e.emitExpr(out, st.Args[0], it)
			}
			fmt.Fprintf(out, "\t\tif %s {\n\t\t\t%s = append(%s, %s)\n\t\t}\n\t}\n", pred, res, res, it)
			cur = res

		case "@":
			// Map: `xs | @(expr)` using real inferred projected type (non-nil empty slice so JSON marshals as [] not null!)
			res := e.nextTmp("mp")
			it := e.nextTmp("it")
			pt := goTypeName(st.ProjType)
			if pt == "" {
				pt = "any"
			}
			fmt.Fprintf(out, "\t%s := []%s{}\n\tfor _, %s := range %s {\n", res, pt, it, cur)
			proj := it
			if len(st.Args) > 0 {
				proj = e.emitExpr(out, st.Args[0], it)
			}
			fmt.Fprintf(out, "\t\t%s = append(%s, %s)\n\t}\n", res, res, proj)
			cur = res

		case "fold":
			// Fold: `xs | fold(init, (acc, x) => expr)` or `xs | fold(init, fn)`
			acc := e.nextTmp("acc")
			it := e.nextTmp("it")
			initStr := "0"
			if len(st.Args) > 0 {
				initStr = e.emitExpr(out, st.Args[0], "")
			}
			fmt.Fprintf(out, "\t%s := %s\n\tfor _, %s := range %s {\n", acc, initStr, it, cur)
			if len(st.Args) > 1 {
				if lam, ok := st.Args[1].(*LambdaExpr); ok {
					// Bind lambda params to acc and it
					if len(lam.Params) >= 1 {
						fmt.Fprintf(out, "\t\t%s := %s\n", lam.Params[0], acc)
					}
					if len(lam.Params) >= 2 {
						fmt.Fprintf(out, "\t\t%s := %s\n", lam.Params[1], it)
					}
					body := e.emitExpr(out, lam.Body, it)
					fmt.Fprintf(out, "\t\t%s = %s\n", acc, body)
				} else {
					fn := e.emitExpr(out, st.Args[1], "")
					fmt.Fprintf(out, "\t\t%s = %s(%s, %s)\n", acc, fn, acc, it)
				}
			}
			out.WriteString("\t}\n")
			cur = acc

		case "sum":
			res := e.nextTmp("sum")
			it := e.nextTmp("it")
			initVal := "0"
			if st.ProjType == "float64" || st.ProjType == "f" || (len(st.Args) > 0 && fmt.Sprint(st.Args[0]) != "" && strings.Contains(e.emitExpr(&strings.Builder{}, st.Args[0], ""), "f")) {
				initVal = "0.0"
			} else if st.ProjType == "int64" || st.ProjType == "i64" || st.ProjType == "money" {
				initVal = "int64(0)"
			}
			fmt.Fprintf(out, "\t%s := %s\n\tfor _, %s := range %s {\n\t\t%s += %s\n\t}\n", res, initVal, it, cur, res, it)
			cur = res

		case "count":
			cur = fmt.Sprintf("len(%s)", cur)

		case "first":
			res := e.nextTmp("fst")
			elemT := pe.ElemType
			if elemT == "" {
				elemT = "any"
			}
			fmt.Fprintf(out, "\tvar %s %s\n\tif len(%s) > 0 {\n\t\t%s = %s[0]\n\t}\n", res, elemT, cur, res, cur)
			cur = res

		case "last":
			res := e.nextTmp("lst")
			elemT := pe.ElemType
			if elemT == "" {
				elemT = "any"
			}
			fmt.Fprintf(out, "\tvar %s %s\n\tif len(%s) > 0 {\n\t\t%s = %s[len(%s)-1]\n\t}\n", res, elemT, cur, res, cur, cur)
			cur = res

		case "take":
			res := e.nextTmp("tk")
			nExpr := "0"
			if len(st.Args) > 0 {
				nExpr = e.emitExpr(out, st.Args[0], "")
			}
			fmt.Fprintf(out, "\t%s := %s\n\tif _n := %s; _n < len(%s) {\n\t\tif _n < 0 {\n\t\t\t_n = 0\n\t\t}\n\t\t%s = %s[:_n]\n\t}\n", res, cur, nExpr, res, res, res)
			cur = res

		case "rev":
			res := e.nextTmp("rev")
			fmt.Fprintf(out, "\t%s := append(%s[:0:0], %s...)\n\tfor _i, _j := 0, len(%s)-1; _i < _j; _i, _j = _i+1, _j-1 {\n\t\t%s[_i], %s[_j] = %s[_j], %s[_i]\n\t}\n", res, cur, cur, res, res, res, res, res)
			cur = res

		case "uniq":
			res := e.nextTmp("uq")
			seen := e.nextTmp("seen")
			it := e.nextTmp("it")
			fmt.Fprintf(out, "\t%s := %s[:0:0]\n\t%s := map[any]bool{}\n\tfor _, %s := range %s {\n\t\tif !%s[%s] {\n\t\t\t%s[%s] = true\n\t\t\t%s = append(%s, %s)\n\t\t}\n\t}\n", res, cur, seen, it, cur, seen, it, seen, it, res, res, it)
			cur = res

		case "join":
			res := e.nextTmp("jn")
			parts := e.nextTmp("jp")
			it := e.nextTmp("it")
			sep := `","`
			if len(st.Args) > 0 {
				sep = e.emitExpr(out, st.Args[0], "")
			}
			fmt.Fprintf(out, "\t%s := make([]string, 0, len(%s))\n\tfor _, %s := range %s {\n\t\t%s = append(%s, fmt.Sprint(%s))\n\t}\n\t%s := strings.Join(%s, %s)\n", parts, cur, it, cur, parts, parts, it, res, parts, sep)
			cur = res

		case "sort":
			res := e.nextTmp("srt")
			cmp := "<"
			if st.SortDesc {
				cmp = ">"
			}
			fmt.Fprintf(out, "\t%s := append(%s[:0:0], %s...)\n", res, cur, cur)
			if len(st.Args) > 0 {
				li := e.emitExpr(out, st.Args[0], res+"[_i]")
				lj := e.emitExpr(out, st.Args[0], res+"[_j]")
				fmt.Fprintf(out, "\tsort.SliceStable(%s, func(_i, _j int) bool { return %s %s %s })\n", res, li, cmp, lj)
			} else {
				fmt.Fprintf(out, "\tsort.SliceStable(%s, func(_i, _j int) bool { return %s[_i] %s %s[_j] })\n", res, res, cmp, res)
			}
			cur = res
		}
	}
	return cur
}

func tokOpStr(k TokKind) string {
	switch k {
	case TokOr:
		return "||"
	case TokAnd:
		return "&&"
	case TokEqEq:
		return "=="
	case TokNotEq:
		return "!="
	case TokLT:
		return "<"
	case TokLArrow:
		return "<-"
	case TokLE:
		return "<="
	case TokShl:
		return "<<"
	case TokGT:
		return ">"
	case TokGE:
		return ">="
	case TokShr:
		return ">>"
	case TokPlus:
		return "+"
	case TokMinus:
		return "-"
	case TokStar:
		return "*"
	case TokSlash:
		return "/"
	case TokPercent:
		return "%"
	case TokBang:
		return "!"
	case TokAmp:
		return "&"
	}
	return ""
}
