package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Nextmind-srl/dens-lang/internal/lexer"
	"github.com/Nextmind-srl/dens-lang/internal/parser"
	"github.com/Nextmind-srl/dens-lang/internal/parser2"
)

type Output struct {
	GoSource   string
	TestSource string
}

// Options configures code generation (v2 AST emitter and clean emit without //line comments).
type Options struct {
	V2Module      *parser2.Module
	StripLineDirs bool
}

func pascal(name string) string {
	if name == "" {
		return ""
	}
	parts := strings.Split(name, "_")
	var sb strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		r := []rune(p)
		r[0] = unicode.ToUpper(r[0])
		sb.WriteString(string(r))
	}
	return sb.String()
}

func goType(t string) (string, bool) {
	t = strings.TrimSpace(t)
	if t == "" {
		return "", false
	}
	isErr := false
	if strings.HasPrefix(t, "?") {
		isErr = true
		t = strings.TrimSpace(t[1:])
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		inner := strings.TrimSpace(t[1 : len(t)-1])
		var parts []string
		for _, item := range lexer.SplitTopLevel(inner, ',') {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if kv := strings.SplitN(item, ":", 2); len(kv) == 2 {
				gt, _ := goType(strings.TrimSpace(kv[1]))
				parts = append(parts, strings.TrimSpace(kv[0])+" "+gt)
			} else {
				gt, _ := goType(item)
				parts = append(parts, gt)
			}
		}
		return "(" + strings.Join(parts, ", ") + ")", false
	}
	if strings.HasPrefix(t, "[]") {
		inner, _ := goType(t[2:])
		return "[]" + inner, isErr
	}
	if strings.HasPrefix(t, "*") && len(t) > 1 {
		inner, _ := goType(t[1:])
		return "*" + inner, isErr
	}
	if strings.HasPrefix(t, "map[") {
		if idx := strings.IndexByte(t, ']'); idx > 4 {
			kt, _ := goType(t[4:idx])
			vt, _ := goType(t[idx+1:])
			return "map[" + kt + "]" + vt, isErr
		}
	}
	if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
		kv := strings.SplitN(t[1:len(t)-1], ":", 2)
		if len(kv) == 2 {
			kt, _ := goType(kv[0])
			vt, _ := goType(kv[1])
			return "map[" + kt + "]" + vt, isErr
		}
	}
	switch t {
	case "s", "str":
		return "string", isErr
	case "i", "int":
		return "int", isErr
	case "i64", "int64", "m", "money":
		return "int64", isErr
	case "f", "num", "float":
		return "float64", isErr
	case "b", "bool":
		return "bool", isErr
	case "d", "date", "ts", "timestamp":
		return "string", isErr
	case "file":
		return "map[string]any", isErr
	case "err", "error":
		return "error", false
	default:
		return t, isErr
	}
}

var (
	currentFSMSet    map[string]bool
	currentVarSet    map[string]bool
	currentVars      []*parser.VarDecl
	currentSliceVars map[string]bool
	currentTypeSet   map[string]*parser.TypeDecl
	currentSrcFile   string
	currentFuncSet   map[string]*parser.FuncDecl
	selfPipeSeq      int
)

// reClosureOpen matches a line that opens a Go func literal body: `... func(a T) bool {`
var reClosureOpen = regexp.MustCompile(`\bfunc\s*\([^()]*\)\s*([^{]*?)\s*\{\s*$`)

// closureRet maps a func-literal result list to (retType, hasErr) for R/FAIL inside the literal.
func closureRet(res string) (string, bool) {
	res = strings.TrimSpace(res)
	switch {
	case res == "":
		return "", false
	case res == "error":
		return "", true
	case strings.HasPrefix(res, "(") && strings.HasSuffix(res, ")"):
		parts := lexer.SplitTopLevel(res[1:len(res)-1], ',')
		if n := len(parts); n >= 2 && strings.TrimSpace(parts[n-1]) == "error" {
			vals := make([]string, 0, n-1)
			for _, p := range parts[:n-1] {
				vals = append(vals, strings.TrimSpace(p))
			}
			return strings.Join(vals, ", "), true
		}
		return res, false
	}
	return res, false
}

// reCompositeLitStart matches an expression that begins with a composite literal, e.g. `User{...}.Validate()`.
var reCompositeLitStart = regexp.MustCompile(`^[A-Za-z_][\w.]*(\[[^\]]*\])?\{`)

// ifSafe wraps an expression in parentheses when it starts with a composite literal,
// because Go cannot parse `if err := User{...}.Validate(); ...` without them.
func ifSafe(expr string) string {
	if reCompositeLitStart.MatchString(strings.TrimSpace(expr)) {
		return "(" + expr + ")"
	}
	return expr
}

// testMsg turns a TEST expression into text that is safe inside the Fatalf format
// string generated for auto-asserts: quotes and backslashes escaped, '%' doubled.
func testMsg(expr string) string {
	q := strconv.Quote(expr)
	return strings.ReplaceAll(q[1:len(q)-1], "%", "%%")
}

// errPrefix returns "CODE: " for an optional err="CODE" option on T / FSM, or "".
func errPrefix(code string) string {
	if code == "" {
		return ""
	}
	return code + ": "
}

func emitLineDir(out *bytes.Buffer, line int) {
	if currentSrcFile != "" && line > 0 {
		fmt.Fprintf(out, "//line %s:%d\n", currentSrcFile, line)
	}
}

func emitLineDirFile(out *bytes.Buffer, srcFile string, line int) {
	f := srcFile
	if f == "" {
		f = currentSrcFile
	}
	if f != "" && line > 0 {
		fmt.Fprintf(out, "//line %s:%d\n", f, line)
	}
}

func zeroVal(goT string) string {
	// multi-value result list ("int, string" of a func literal returning (int, string, error))
	if parts := lexer.SplitTopLevel(goT, ','); len(parts) > 1 {
		zs := make([]string, len(parts))
		for i, p := range parts {
			zs[i] = zeroVal(strings.TrimSpace(p))
		}
		return strings.Join(zs, ", ")
	}
	if currentFSMSet != nil && currentFSMSet[goT] {
		return `""`
	}
	switch {
	case goT == "":
		return ""
	case goT == "string":
		return `""`
	case goT == "int" || goT == "int64" || goT == "float64":
		return "0"
	case goT == "bool":
		return "false"
	case goT == "any" || goT == "interface{}":
		return "nil"
	case strings.HasPrefix(goT, "[]") || strings.HasPrefix(goT, "map[") || strings.HasPrefix(goT, "*") || goT == "error":
		return "nil"
	default:
		return goT + "{}"
	}
}

func isIdentChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_'
}

// rewriteDotFields performs token-aware rewriting of standalone `.field` references
// (e.g. `.status`, `.amount`) inside pipeline stages, never touching string/char literals
// or member accesses on named objects (e.g. `".com"`, `strings.Contains`, `other.x`).
func rewriteDotFields(expr, itemVar string) string {
	var sb strings.Builder
	inDbl, inRaw, inChr, esc := false, false, false, false
	n := len(expr)
	for i := 0; i < n; i++ {
		ch := expr[i]
		if esc {
			sb.WriteByte(ch)
			esc = false
			continue
		}
		if ch == '\\' && (inDbl || inChr) {
			sb.WriteByte(ch)
			esc = true
			continue
		}
		if !inRaw && !inChr && ch == '"' {
			inDbl = !inDbl
			sb.WriteByte(ch)
			continue
		}
		if !inDbl && !inChr && ch == '`' {
			inRaw = !inRaw
			sb.WriteByte(ch)
			continue
		}
		if !inDbl && !inRaw && ch == '\'' {
			inChr = !inChr
			sb.WriteByte(ch)
			continue
		}
		// bare `.` (e.g. `?(matches(., tag))`, `@(view(.))`) is the whole pipeline item
		if !inDbl && !inRaw && !inChr && ch == '.' && (i+1 >= n || strings.IndexByte(",)] ", expr[i+1]) >= 0) &&
			(i == 0 || strings.IndexByte("(,[ !*&", expr[i-1]) >= 0) {
			sb.WriteString(itemVar)
			continue
		}
		if !inDbl && !inRaw && !inChr && ch == '.' && i+1 < n && expr[i+1] >= 'a' && expr[i+1] <= 'z' {
			prevBlocked := false
			if i > 0 {
				p := expr[i-1]
				if isIdentChar(p) || p == ')' || p == ']' {
					prevBlocked = true
				}
			}
			if !prevBlocked {
				j := i + 1
				for j < n && isIdentChar(expr[j]) {
					j++
				}
				field := expr[i+1 : j]
				sb.WriteString(itemVar)
				sb.WriteByte('.')
				sb.WriteString(pascal(field))
				i = j - 1
				continue
			}
		}
		sb.WriteByte(ch)
	}
	return sb.String()
}

// Generate transpiles a Dens AST into idiomatic, gofmt-formatted Go source + *_test.go.
func Generate(f *parser.File) (*Output, error) {
	return GenerateWithOptions(f, Options{})
}

func GenerateWithOptions(f *parser.File, opts Options) (*Output, error) {
	fsmSet := map[string]bool{}
	for _, fsm := range f.FSMs {
		fsmSet[fsm.Name] = true
	}
	currentFSMSet = fsmSet
	defer func() { currentFSMSet = nil }()
	varSet := map[string]bool{}
	for _, vd := range f.Vars {
		varSet[vd.Name] = true
	}
	currentVarSet = varSet
	currentVars = f.Vars
	defer func() { currentVarSet = nil; currentVars = nil }()
	typeSet := map[string]*parser.TypeDecl{}
	for _, td := range f.Types {
		typeSet[td.Name] = td
	}
	currentTypeSet = typeSet
	defer func() { currentTypeSet = nil }()
	srcBase := filepath.Base(f.FileName)
	if srcBase == "" || srcBase == "." {
		srcBase = "main.dens"
	}
	currentSrcFile = srcBase
	defer func() { currentSrcFile = "" }()
	funcSet := map[string]*parser.FuncDecl{}
	for _, fn := range f.Funcs {
		funcSet[fn.Name] = fn
	}
	currentFuncSet = funcSet
	defer func() { currentFuncSet = nil }()

	imports := map[string]string{} // path -> alias (empty for default)
	for _, imp := range f.Imports {
		imports[imp.Path] = imp.Alias
	}
	addImp := func(path string) {
		if _, exists := imports[path]; !exists {
			imports[path] = ""
		}
	}

	var body bytes.Buffer

	// 0. Emit module-level VAR declarations & optional raw GO { ... } blocks
	if len(f.Vars) > 0 {
		fmt.Fprintf(&body, "var (\n")
		for _, vd := range f.Vars {
			gt, _ := goType(vd.Type)
			if vd.Init != "" {
				init := vd.Init
				// VAR x:s=os.Getenv("X") ?? "dev"  (single value -> default when empty)
				if idx := findOpOutsideStrings(init, "??"); idx > 0 && !fallbackOnError(strings.TrimSpace(init[:idx])) {
					init = "_densOr(" + strings.TrimSpace(init[:idx]) + ", " + strings.TrimSpace(init[idx+2:]) + ")"
				}
				fmt.Fprintf(&body, "\t%s %s = %s\n", vd.Name, gt, init)
			} else {
				fmt.Fprintf(&body, "\t%s %s\n", vd.Name, gt)
			}
		}
		fmt.Fprintf(&body, ")\n\n")
	}
	for _, rg := range f.RawGo {
		fmt.Fprintf(&body, "%s\n\n", rg.Code)
	}

	// 1. Emit FSM declarations
	for _, fsm := range f.FSMs {
		emitLineDirFile(&body, fsm.SourceFile, fsm.Line)
		addImp("fmt")
		fmt.Fprintf(&body, "type %s string\n\nconst (\n", fsm.Name)
		for _, st := range fsm.States {
			fmt.Fprintf(&body, "\t%s %s = %q\n", st, fsm.Name, st)
		}
		fmt.Fprintf(&body, ")\n\n")
		fmt.Fprintf(&body, "var %sTransitions = map[%s][]%s{\n", strings.ToLower(fsm.Name[:1])+fsm.Name[1:], fsm.Name, fsm.Name)
		keys := make([]string, 0, len(fsm.Transitions))
		for k := range fsm.Transitions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, from := range keys {
			fmt.Fprintf(&body, "\t%s: {%s},\n", from, strings.Join(fsm.Transitions[from], ", "))
		}
		fmt.Fprintf(&body, "}\n\n")
		fmt.Fprintf(&body, "func (s %s) Valid() bool {\n\tswitch s {\n\tcase %s:\n\t\treturn true\n\t}\n\treturn false\n}\n\n",
			fsm.Name, strings.Join(fsm.States, ", "))
		fmt.Fprintf(&body, "func (s %s) CanTransition(to %s) error {\n\tfor _, next := range %sTransitions[s] {\n\t\tif next == to {\n\t\t\treturn nil\n\t\t}\n\t}\n\treturn fmt.Errorf(\"%sinvalid %s transition: %%s -> %%s\", s, to)\n}\n\n",
			fsm.Name, fsm.Name, strings.ToLower(fsm.Name[:1])+fsm.Name[1:], errPrefix(fsm.ErrCode), fsm.Name)
	}

	// 2. Emit Type declarations + Validate() error
	sliceFieldNames, scalarFieldNames = map[string]bool{}, map[string]bool{}
	for _, td := range f.Types {
		for _, fd := range td.Fields {
			if gt, _ := goType(fd.Type); strings.HasPrefix(gt, "[]") {
				sliceFieldNames[pascal(fd.Name)] = true
			} else {
				scalarFieldNames[pascal(fd.Name)] = true
			}
		}
	}
	for _, td := range f.Types {
		emitLineDirFile(&body, td.SourceFile, td.Line)
		fmt.Fprintf(&body, "type %s struct {\n", td.Name)
		for _, fd := range td.Fields {
			gt, _ := goType(fd.Type)
			if fd.Type == "enum" {
				gt = "string"
			}
			fmt.Fprintf(&body, "\t%s %s `json:%q`\n", pascal(fd.Name), gt, fd.Name)
		}
		fmt.Fprintf(&body, "}\n\n")

		// Always emit Validate() error for every T
		var checks bytes.Buffer
		for _, fd := range td.Fields {
			pField := "v." + pascal(fd.Name)
			c := fd.Constraint
			if c != "" {
				addImp("fmt")
				switch {
				case c == "email":
					addImp("strings")
					// [email]: exactly one '@', non-empty local part, a '.' inside the domain
					// (not its first or last character), no whitespace anywhere.
					fmt.Fprintf(&checks, "\tif !func(e string) bool {\n\t\tif strings.ContainsAny(e, \" \\t\\n\\r\\v\\f\") || strings.Count(e, \"@\") != 1 {\n\t\t\treturn false\n\t\t}\n\t\tat := strings.Index(e, \"@\")\n\t\td := e[at+1:]\n\t\treturn at > 0 && len(d) >= 3 && strings.Contains(d[1:len(d)-1], \".\")\n\t}(%s) {\n\t\treturn fmt.Errorf(\"invalid email for %s: %%q\", %s)\n\t}\n", pField, fd.Name, pField)
				case strings.Contains(c, "|"):
					// [A|B|C] on a string field: value must be one of the listed strings (exact, case-sensitive).
					vals := strings.Split(c, "|")
					quoted := make([]string, len(vals))
					for k, ev := range vals {
						quoted[k] = strconv.Quote(strings.TrimSpace(ev))
					}
					fmt.Fprintf(&checks, "\tswitch %s {\n\tcase %s:\n\tdefault:\n\t\treturn fmt.Errorf(\"invalid %s: %%q\", %s)\n\t}\n", pField, strings.Join(quoted, ", "), fd.Name, pField)
				case c == "nonempty":
					addImp("strings")
					fmt.Fprintf(&checks, "\tif strings.TrimSpace(%s) == \"\" {\n\t\treturn fmt.Errorf(\"%s cannot be empty\")\n\t}\n", pField, fd.Name)
				case strings.HasPrefix(c, "len>="):
					n := strings.TrimPrefix(c, "len>=")
					fmt.Fprintf(&checks, "\tif len(%s) < %s {\n\t\treturn fmt.Errorf(\"%s length must be >= %s\")\n\t}\n", pField, n, fd.Name, n)
				case strings.HasPrefix(c, "len>"):
					n := strings.TrimPrefix(c, "len>")
					fmt.Fprintf(&checks, "\tif len(%s) <= %s {\n\t\treturn fmt.Errorf(\"%s length must be > %s\")\n\t}\n", pField, n, fd.Name, n)
				case strings.Contains(c, ".."):
					rng := strings.SplitN(c, "..", 2)
					fmt.Fprintf(&checks, "\tif %s < %s || %s > %s {\n\t\treturn fmt.Errorf(\"%s out of range [%s..%s]: %%v\", %s)\n\t}\n", pField, rng[0], pField, rng[1], fd.Name, rng[0], rng[1], pField)
				case strings.HasPrefix(c, ">="):
					n := strings.TrimPrefix(c, ">=")
					fmt.Fprintf(&checks, "\tif %s < %s {\n\t\treturn fmt.Errorf(\"%s must be >= %s\")\n\t}\n", pField, n, fd.Name, n)
				case strings.HasPrefix(c, ">"):
					n := strings.TrimPrefix(c, ">")
					fmt.Fprintf(&checks, "\tif %s <= %s {\n\t\treturn fmt.Errorf(\"%s must be > %s\")\n\t}\n", pField, n, fd.Name, n)
				case strings.HasPrefix(c, "<="):
					n := strings.TrimPrefix(c, "<=")
					fmt.Fprintf(&checks, "\tif %s > %s {\n\t\treturn fmt.Errorf(\"%s must be <= %s\")\n\t}\n", pField, n, fd.Name, n)
				case strings.HasPrefix(c, "<"):
					n := strings.TrimPrefix(c, "<")
					fmt.Fprintf(&checks, "\tif %s >= %s {\n\t\treturn fmt.Errorf(\"%s must be < %s\")\n\t}\n", pField, n, fd.Name, n)
				}
			}
			if fsmSet[fd.Type] {
				addImp("fmt")
				fmt.Fprintf(&checks, "\tif !%s.Valid() {\n\t\treturn fmt.Errorf(\"invalid %s value: %%q\", %s)\n\t}\n", pField, fd.Name, pField)
			}
			if fd.Type == "enum" && len(fd.EnumValues) > 0 {
				addImp("fmt")
				quoted := make([]string, len(fd.EnumValues))
				for k, ev := range fd.EnumValues {
					quoted[k] = strconv.Quote(ev)
				}
				fmt.Fprintf(&checks, "\tswitch %s {\n\tcase %s:\n\tdefault:\n\t\treturn fmt.Errorf(\"invalid %s: %%q\", %s)\n\t}\n", pField, strings.Join(quoted, ", "), fd.Name, pField)
			}
		}
		checkSrc := checks.String()
		if td.ErrCode != "" {
			checkSrc = strings.ReplaceAll(checkSrc, "fmt.Errorf(\"", "fmt.Errorf(\""+errPrefix(td.ErrCode))
		}
		fmt.Fprintf(&body, "func (v %s) Validate() error {\n%s\treturn nil\n}\n\n", td.Name, checkSrc)
	}

	// 2b. Emit declarative SQLite STORE CRUD helpers
	if err := emitStores(&body, f, typeSet, fsmSet, imports); err != nil {
		return nil, err
	}
	if err := emitQueries(&body, f, typeSet, fsmSet, imports); err != nil {
		return nil, err
	}

	// 3. Emit Functions (F) — use parser2 AST emitter when --v2 is active (zero regexes)
	var v2FuncMap map[string]*parser2.FuncDecl
	if opts.V2Module != nil {
		v2FuncMap = make(map[string]*parser2.FuncDecl, len(opts.V2Module.Funcs))
		for _, vfn := range opts.V2Module.Funcs {
			v2FuncMap[vfn.Name] = vfn
		}
	}
	for _, fn := range f.Funcs {
		if v2Fn, ok := v2FuncMap[fn.Name]; ok && fn.MemoTTL == "" {
			if !opts.StripLineDirs {
				emitLineDirFile(&body, fn.SourceFile, fn.StartLine)
			}
			goCode, err := parser2.EmitFuncGo(v2Fn)
			if err != nil {
				return nil, fmt.Errorf("function %s (parser-v2): %w", fn.Name, err)
			}
			body.WriteString(goCode)
			body.WriteByte('\n')
			continue
		}
		if err := emitFunc(&body, fn, imports); err != nil {
			return nil, fmt.Errorf("function %s: %w", fn.Name, err)
		}
	}

	// 4. Emit Enterprise HTTP super-operator route registration if present
	parser.ApplyHTTPDefaults(f)
	if len(f.HTTPRtes) > 0 {
		addImp("net/http")
		addImp("encoding/json")
		addImp("bytes")
		addImp("fmt")
		addImp("io")
		addImp("strconv")
		anyLock := false
		for _, hr := range f.HTTPRtes {
			if hr.Lock {
				anyLock = true
				break
			}
		}
		usesForm := false
		for _, fn := range f.Funcs {
			for _, bl := range fn.Body {
				if strings.Contains(bl.Text, ".Form") {
					usesForm = true
					break
				}
			}
		}
		if !usesForm {
			for _, ts := range f.Tests {
				for _, ch := range ts.Cases {
					if strings.Contains(ch.Text, ".Form") {
						usesForm = true
						break
					}
				}
			}
		}
		if anyLock {
			addImp("sync")
			fmt.Fprintf(&body, "// _densHTTPMu serializes routes declared with [lock] (GET/HEAD = shared read lock, others = exclusive).\nvar _densHTTPMu sync.RWMutex\n\n")
		}
		// Emit one shared HTTP route dispatcher instead of repeating auth/ctx/response boilerplate per route.
		fmt.Fprintf(&body, "type _densRoute struct {\n\tmethod      string\n\tcontentType string\n\taudit       string\n\troles       []string\n\tpathParams  []string\n\tstatus      int\n\tisRaw       bool\n\tlock        bool\n\tstream      bool\n\tsse         bool\n\tneedCtx     bool\n}\n\n")
		fmt.Fprintf(&body, "func _densHandler(rt _densRoute, fn func(ReqCtx, *http.Request) (any, error)) http.HandlerFunc {\n")
		fmt.Fprintf(&body, "\treturn func(w http.ResponseWriter, r *http.Request) {\n")
		fmt.Fprintf(&body, "\t\tct := rt.contentType\n\t\tif ct == \"\" {\n\t\t\tct = \"application/json\"\n\t\t}\n\t\tw.Header().Set(\"Content-Type\", ct)\n")
		if anyLock {
			fmt.Fprintf(&body, "\t\tif rt.lock {\n\t\t\tif rt.method == \"GET\" || rt.method == \"HEAD\" {\n\t\t\t\t_densHTTPMu.RLock()\n\t\t\t\tdefer _densHTTPMu.RUnlock()\n\t\t\t} else {\n\t\t\t\t_densHTTPMu.Lock()\n\t\t\t\tdefer _densHTTPMu.Unlock()\n\t\t\t}\n\t\t}\n")
		}
		fmt.Fprintf(&body, "\t\tvar _ctx ReqCtx\n")
		fmt.Fprintf(&body, "\t\tif rt.needCtx {\n")
		fmt.Fprintf(&body, "\t\t\tif len(rt.roles) > 0 {\n")
		fmt.Fprintf(&body, "\t\t\t\t_authCtx, _authErr := AuthResolver(r)\n\t\t\t\tif _authErr != nil {\n")
		fmt.Fprintf(&body, "\t\t\t\t\tif rt.audit != \"\" {\n\t\t\t\t\t\tAuditHook(ReqCtx{}, rt.audit, r.Method, r.URL.Path, http.StatusUnauthorized, _authErr.Error())\n\t\t\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t\t\tw.WriteHeader(http.StatusUnauthorized)\n\t\t\t\t\t_ = json.NewEncoder(w).Encode(HTTPErrorBody(http.StatusUnauthorized, _authErr.Error()))\n\t\t\t\t\treturn\n\t\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t\tif !_roleAllowed(_authCtx.Role, rt.roles) {\n")
		fmt.Fprintf(&body, "\t\t\t\t\tif rt.audit != \"\" {\n\t\t\t\t\t\tAuditHook(_authCtx, rt.audit, r.Method, r.URL.Path, http.StatusForbidden, \"forbidden\")\n\t\t\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t\t\tw.WriteHeader(http.StatusForbidden)\n\t\t\t\t\t_ = json.NewEncoder(w).Encode(HTTPErrorBody(http.StatusForbidden, \"forbidden\"))\n\t\t\t\t\treturn\n\t\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t\t_ctx = _authCtx\n")
		fmt.Fprintf(&body, "\t\t\t} else if _ac, _ae := AuthResolver(r); _ae == nil {\n\t\t\t\t_ctx = _ac\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t_ctx.Method = r.Method\n\t\t\t_ctx.Path = r.URL.EscapedPath()\n\t\t\t_ctx.RawQuery = r.URL.RawQuery\n\t\t\t_ctx.Params = map[string]string{}\n\t\t\t_ctx.Query = map[string]string{}\n\t\t\t_ctx.Headers = map[string]string{}\n\t\t\t_ctx.Out = map[string]string{}\n\t\t\t_ctx.QueryAll = map[string][]string(r.URL.Query())\n")
		fmt.Fprintf(&body, "\t\t\tfor _, _pn := range rt.pathParams {\n\t\t\t\t_ctx.Params[_pn] = r.PathValue(_pn)\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\tfor _qk, _qv := range r.URL.Query() {\n\t\t\t\tif len(_qv) > 0 {\n\t\t\t\t\t_ctx.Query[_qk] = _qv[0]\n\t\t\t\t}\n\t\t\t}\n")
		if usesForm {
			fmt.Fprintf(&body, "\t\t\tif rt.stream {\n\t\t\t\t_ctx.BodyReader = r.Body\n\t\t\t} else {\n\t\t\t\t_rawBody, _ := io.ReadAll(r.Body)\n\t\t\t\t_ctx.Body = string(_rawBody)\n\t\t\t\t_ctx.Form, _ctx.FormAll = _parseForm(r.Header.Get(\"Content-Type\"), _rawBody)\n\t\t\t\tr.Body = io.NopCloser(bytes.NewReader(_rawBody))\n\t\t\t\t_ctx.BodyReader = r.Body\n\t\t\t}\n")
		} else {
			fmt.Fprintf(&body, "\t\t\tif rt.stream {\n\t\t\t\t_ctx.BodyReader = r.Body\n\t\t\t} else {\n\t\t\t\t_rawBody, _ := io.ReadAll(r.Body)\n\t\t\t\t_ctx.Body = string(_rawBody)\n\t\t\t\tr.Body = io.NopCloser(bytes.NewReader(_rawBody))\n\t\t\t\t_ctx.BodyReader = r.Body\n\t\t\t}\n")
		}
		fmt.Fprintf(&body, "\t\t\tfor _hk, _hv := range r.Header {\n\t\t\t\tif len(_hv) > 0 {\n\t\t\t\t\t_ctx.Headers[_hk] = _hv[0]\n\t\t\t\t}\n\t\t\t}\n\t\t\t_ctx.Headers[\"Host\"] = r.Host\n")
		fmt.Fprintf(&body, "\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.sse {\n\t\t\t_fl, _flOk := w.(http.Flusher)\n\t\t\tif !_flOk {\n\t\t\t\tw.WriteHeader(http.StatusInternalServerError)\n\t\t\t\t_ = json.NewEncoder(w).Encode(HTTPErrorBody(http.StatusInternalServerError, \"streaming unsupported\"))\n\t\t\t\treturn\n\t\t\t}\n\t\t\t_ctx.SSE = &SSE{w: w, f: _fl, done: r.Context().Done()}\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tres, err := fn(_ctx, r)\n")
		fmt.Fprintf(&body, "\t\tif rt.sse {\n\t\t\tif _ctx.SSE != nil \u0026\u0026 _ctx.SSE.Started() {\n\t\t\t\treturn\n\t\t\t}\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif err != nil {\n")
		fmt.Fprintf(&body, "\t\t\t_code := _httpErrStatus(err)\n")
		fmt.Fprintf(&body, "\t\t\tvar _eb any\n")
		fmt.Fprintf(&body, "\t\t\tif rt.method != \"HEAD\" {\n\t\t\t\tif rt.needCtx {\n\t\t\t\t\t_eb = _errBody(_ctx, _code, err.Error())\n\t\t\t\t} else {\n\t\t\t\t\t_eb = HTTPErrorBody(_code, err.Error())\n\t\t\t\t}\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\tif rt.needCtx {\n\t\t\t\t_setOutHeaders(w, _ctx.Out)\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\tif rt.audit != \"\" {\n\t\t\t\tAuditHook(_ctx, rt.audit, r.Method, r.URL.Path, _code, err.Error())\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\tw.WriteHeader(_code)\n")
		fmt.Fprintf(&body, "\t\t\tif rt.method == \"HEAD\" {\n\t\t\t\treturn\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\tif rt.isRaw {\n\t\t\t\tif _es, _ok := _eb.(string); _ok {\n\t\t\t\t\t_, _ = fmt.Fprint(w, _es)\n\t\t\t\t\treturn\n\t\t\t\t}\n\t\t\t}\n")
		fmt.Fprintf(&body, "\t\t\t_ = json.NewEncoder(w).Encode(_eb)\n\t\t\treturn\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.needCtx {\n\t\t\t_setOutHeaders(w, _ctx.Out)\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.audit != \"\" {\n\t\t\tAuditHook(_ctx, rt.audit, r.Method, r.URL.Path, http.StatusOK, \"\")\n\t\t}\n")
		fmt.Fprintf(&body, "\t\t_st := rt.status\n\t\tif _st == 0 {\n\t\t\t_st = http.StatusOK\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.needCtx {\n\t\t\tif _sv, _ok := _ctx.Out[\":status\"]; _ok {\n\t\t\t\tif _sn, _se := strconv.Atoi(_sv); _se == nil && _sn > 0 {\n\t\t\t\t\t_st = _sn\n\t\t\t\t}\n\t\t\t}\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.method == \"HEAD\" || _st == 204 || _st == 304 {\n\t\t\t_ = res\n\t\t\tw.WriteHeader(_st)\n\t\t\treturn\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif _st != http.StatusOK {\n\t\t\tw.WriteHeader(_st)\n\t\t}\n")
		fmt.Fprintf(&body, "\t\tif rt.isRaw {\n\t\t\tif res != nil {\n\t\t\t\tswitch _rv := res.(type) {\n\t\t\t\tcase io.ReadCloser:\n\t\t\t\t\tdefer _rv.Close()\n\t\t\t\t\t_, _ = io.Copy(w, _rv)\n\t\t\t\tcase io.Reader:\n\t\t\t\t\t_, _ = io.Copy(w, _rv)\n\t\t\t\tcase []byte:\n\t\t\t\t\t_, _ = w.Write(_rv)\n\t\t\t\tdefault:\n\t\t\t\t\t_, _ = fmt.Fprint(w, _rv)\n\t\t\t\t}\n\t\t\t}\n\t\t\treturn\n\t\t}\n")
		fmt.Fprintf(&body, "\t\t_ = json.NewEncoder(w).Encode(res)\n\t}\n}\n\n")

		fmt.Fprintf(&body, "func RegisterRoutes(mux *http.ServeMux) {\n")
		for _, hr := range f.HTTPRtes {
			hFn := funcSet[hr.Handler]
			var pathParams []string
			segs := strings.Split(hr.Path, "/")
			for idx, seg := range segs {
				if strings.HasPrefix(seg, ":") && len(seg) > 1 {
					rawPn := seg[1:]
					pn := strings.TrimSuffix(rawPn, "...")
					pathParams = append(pathParams, pn)
					segs[idx] = "{" + rawPn + "}"
				}
			}
			goPattern := hr.Method + " " + strings.Join(segs, "/")
			needCtx := len(hr.AuthRoles) > 0 || hr.AuditAction != "" || hr.SSE
			if hFn != nil {
				for _, p := range hFn.Params {
					if p.Type == "ReqCtx" {
						needCtx = true
					}
				}
			}
			var fields []string
			fields = append(fields, fmt.Sprintf("method: %q", hr.Method))
			if hr.ContentType != "" {
				fields = append(fields, fmt.Sprintf("contentType: %q, isRaw: true", hr.ContentType))
			}
			if hr.AuditAction != "" {
				fields = append(fields, fmt.Sprintf("audit: %q", hr.AuditAction))
			}
			if len(hr.AuthRoles) > 0 {
				qr := make([]string, len(hr.AuthRoles))
				for ri, rl := range hr.AuthRoles {
					qr[ri] = strconv.Quote(rl)
				}
				fields = append(fields, fmt.Sprintf("roles: []string{%s}", strings.Join(qr, ", ")))
			}
			if len(pathParams) > 0 {
				qp := make([]string, len(pathParams))
				for pi, pn := range pathParams {
					qp[pi] = strconv.Quote(pn)
				}
				fields = append(fields, fmt.Sprintf("pathParams: []string{%s}", strings.Join(qp, ", ")))
			}
			if hr.Status != 0 {
				fields = append(fields, fmt.Sprintf("status: %d", hr.Status))
			}
			if hr.Lock {
				fields = append(fields, "lock: true")
			}
			if hr.Stream {
				fields = append(fields, "stream: true")
			}
			if hr.SSE {
				fields = append(fields, "sse: true")
			}
			if needCtx {
				fields = append(fields, "needCtx: true")
			}

			fmt.Fprintf(&body, "\tmux.HandleFunc(%q, _densHandler(_densRoute{%s}, func(_ctx ReqCtx, r *http.Request) (any, error) {\n", goPattern, strings.Join(fields, ", "))
			emitParamDecode := func(p parser.ParamDecl) string {
				pt, _ := goType(p.Type)
				if pt == "string" && (hr.Method == "GET" || hr.Method == "DELETE" || len(pathParams) > 0) {
					if len(pathParams) > 0 {
						fmt.Fprintf(&body, "\t\tparam := r.PathValue(%q)\n\t\tif param == \"\" {\n\t\t\tparam = r.URL.Query().Get(%q)\n\t\t}\n", pathParams[0], p.Name)
					} else {
						fmt.Fprintf(&body, "\t\tparam := r.URL.Query().Get(%q)\n", p.Name)
					}
					return "param"
				}
				fmt.Fprintf(&body, "\t\tvar req %s\n\t\tif err := json.NewDecoder(r.Body).Decode(&req); err != nil {\n\t\t\treturn nil, HTTPErr(http.StatusBadRequest, \"invalid JSON\")\n\t\t}\n", pt)
				if _, isStruct := typeSet[pt]; isStruct {
					fmt.Fprintf(&body, "\t\tif err := req.Validate(); err != nil {\n\t\t\treturn nil, HTTPErr(http.StatusBadRequest, err.Error())\n\t\t}\n")
				}
				return "req"
			}
			emitCall := func(callArgs string, hasErr bool) {
				if hasErr {
					fmt.Fprintf(&body, "\t\treturn %s(%s)\n", hr.Handler, callArgs)
				} else {
					fmt.Fprintf(&body, "\t\treturn %s(%s), nil\n", hr.Handler, callArgs)
				}
			}
			if hFn != nil {
				_, hasErr := goType(hFn.Return)
				switch len(hFn.Params) {
				case 0:
					emitCall("", hasErr)
				case 1:
					if hFn.Params[0].Type == "ReqCtx" {
						emitCall("_ctx", hasErr)
					} else {
						arg := emitParamDecode(hFn.Params[0])
						emitCall(arg, hasErr)
					}
				case 2:
					if hFn.Params[0].Type == "ReqCtx" {
						arg := emitParamDecode(hFn.Params[1])
						emitCall("_ctx, "+arg, hasErr)
					} else {
						arg := emitParamDecode(hFn.Params[0])
						emitCall(arg+", _ctx", hasErr)
					}
				}
			} else {
				fmt.Fprintf(&body, "\t\treturn nil, nil\n")
			}
			fmt.Fprintf(&body, "\t}))\n")
		}
		fmt.Fprintf(&body, "}\n\n")
	}

	// 4b. Emit CRON scheduler if any CRON declarations exist
	if len(f.Crons) > 0 {
		addImp("context")
		addImp("strconv")
		addImp("strings")
		addImp("time")
		fmt.Fprintf(&body, "func _cronFieldMatch(field string, val int) bool {\n\tif field == \"*\" {\n\t\treturn true\n\t}\n\tif strings.HasPrefix(field, \"*/\") {\n\t\tstep, err := strconv.Atoi(field[2:])\n\t\treturn err == nil && step > 0 && val%%step == 0\n\t}\n\tfor _, part := range strings.Split(field, \",\") {\n\t\tif n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n == val {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n\n")
		fmt.Fprintf(&body, "func _cronExprMatch(expr string, t time.Time) bool {\n\tf := strings.Fields(expr)\n\tif len(f) != 5 {\n\t\treturn false\n\t}\n\treturn _cronFieldMatch(f[0], t.Minute()) && _cronFieldMatch(f[1], t.Hour()) && _cronFieldMatch(f[2], t.Day()) && _cronFieldMatch(f[3], int(t.Month())) && _cronFieldMatch(f[4], int(t.Weekday()))\n}\n\n")
		fmt.Fprintf(&body, "func StartCrons(ctx context.Context) {\n")
		for _, cr := range f.Crons {
			emitLineDirFile(&body, cr.SourceFile, cr.Line)
			sched := strings.TrimSpace(cr.Schedule)
			if strings.HasPrefix(strings.ToLower(sched), "every ") {
				dur := strings.TrimSpace(sched[6:])
				fmt.Fprintf(&body, "\tgo func() {\n\t\td, err := time.ParseDuration(%q)\n\t\tif err != nil || d <= 0 {\n\t\t\td = time.Minute\n\t\t}\n\t\tticker := time.NewTicker(d)\n\t\tdefer ticker.Stop()\n\t\tfor {\n\t\t\tselect {\n\t\t\tcase <-ctx.Done():\n\t\t\t\treturn\n\t\t\tcase <-ticker.C:\n\t\t\t\t%s()\n\t\t\t}\n\t\t}\n\t}()\n", dur, cr.Handler)
			} else {
				fmt.Fprintf(&body, "\tgo func() {\n\t\tticker := time.NewTicker(time.Minute)\n\t\tdefer ticker.Stop()\n\t\tfor {\n\t\t\tselect {\n\t\t\tcase <-ctx.Done():\n\t\t\t\treturn\n\t\t\tcase now := <-ticker.C:\n\t\t\t\tif _cronExprMatch(%q, now) {\n\t\t\t\t\t%s()\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}()\n", sched, cr.Handler)
			}
		}
		fmt.Fprintf(&body, "}\n\n")
	}

	// 4c. Emit on-demand standard runtime built-ins (J, NET, SH, MONEY, ReqCtx/AUTH) only if referenced
	emitBuiltins(&body, imports)

	if opts.StripLineDirs {
		var cleaned bytes.Buffer
		for _, ln := range strings.Split(body.String(), "\n") {
			if strings.HasPrefix(ln, "//line ") {
				continue
			}
			cleaned.WriteString(ln)
			cleaned.WriteByte('\n')
		}
		body = cleaned
	}

	// Assemble final Go source with sorted imports + gofmt
	var full bytes.Buffer
	fmt.Fprintf(&full, "// Code generated by Dens Transpiler from %s. DO NOT EDIT.\n", f.FileName)
	fmt.Fprintf(&full, "package %s\n\n", f.Module)
	if len(imports) > 0 {
		impList := make([]string, 0, len(imports))
		for k := range imports {
			impList = append(impList, k)
		}
		sort.Strings(impList)
		fmt.Fprintf(&full, "import (\n")
		for _, imp := range impList {
			if alias := imports[imp]; alias != "" {
				fmt.Fprintf(&full, "\t%s %q\n", alias, imp)
			} else {
				fmt.Fprintf(&full, "\t%q\n", imp)
			}
		}
		fmt.Fprintf(&full, ")\n\n")
	}
	full.Write(body.Bytes())

	formatted, err := format.Source(full.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gofmt error on generated Go: %w\n--- RAW GO ---\n%s", err, full.String())
	}

	// 5. Generate *_test.go if TEST blocks exist
	testSrc := ""
	if len(f.Tests) > 0 {
		ts, err := emitTests(f)
		if err != nil {
			return nil, err
		}
		testSrc = ts
	}

	return &Output{GoSource: string(formatted), TestSource: testSrc}, nil
}

func addImportIfMissing(imports map[string]string, path string) {
	if _, exists := imports[path]; !exists {
		imports[path] = ""
	}
}

func countBracesLine(s string) int {
	d := 0
	inDbl, inRaw, inChr, esc := false, false, false, false
	for k := 0; k < len(s); k++ {
		ch := s[k]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' && (inDbl || inChr) {
			esc = true
			continue
		}
		if !inRaw && !inChr && ch == '"' {
			inDbl = !inDbl
			continue
		}
		if !inDbl && !inChr && ch == '`' {
			inRaw = !inRaw
			continue
		}
		if !inDbl && !inRaw && ch == '\'' {
			inChr = !inChr
			continue
		}
		if inDbl || inRaw || inChr {
			continue
		}
		if ch == '{' {
			d++
		} else if ch == '}' {
			d--
		}
	}
	return d
}

var reInlineRawGo = regexp.MustCompile(`^(?:GO|@go)\s*\{(.*)$`)

func emitFunc(out *bytes.Buffer, fn *parser.FuncDecl, imports map[string]string) error {
	retType, hasErr := goType(fn.Return)
	var params []string
	var paramNames []string
	for _, p := range fn.Params {
		pt, _ := goType(p.Type)
		params = append(params, p.Name+" "+pt)
		paramNames = append(paramNames, p.Name)
	}
	sigRet := ""
	if retType != "" && hasErr {
		sigRet = fmt.Sprintf("(%s, error)", retType)
	} else if retType != "" {
		sigRet = retType
	} else if hasErr {
		sigRet = "error"
	}

	// Optional memo(TTL) thread-safe cache wrapper
	innerName := fn.Name
	if fn.MemoTTL != "" {
		addImportIfMissing(imports, "sync")
		addImportIfMissing(imports, "time")
		addImportIfMissing(imports, "fmt")
		cacheName := "_memo_" + fn.Name
		innerName = "_impl_" + fn.Name
		fmt.Fprintf(out, "var %s = struct {\n\tmu sync.RWMutex\n\tm  map[string]struct {\n\t\tval %s\n\t\texp time.Time\n\t}\n}{m: map[string]struct {\n\tval %s\n\texp time.Time\n}{}}\n\n", cacheName, retType, retType)
		fmt.Fprintf(out, "func %s(%s) %s {\n", fn.Name, strings.Join(params, ", "), sigRet)
		fmt.Fprintf(out, "\t_ttl, _ := time.ParseDuration(%q)\n", fn.MemoTTL)
		fmt.Fprintf(out, "\t_key := fmt.Sprint(%s)\n", strings.Join(paramNames, ", "))
		fmt.Fprintf(out, "\t%s.mu.RLock()\n\tif _e, _ok := %s.m[_key]; _ok && time.Now().Before(_e.exp) {\n\t\t%s.mu.RUnlock()\n", cacheName, cacheName, cacheName)
		if hasErr {
			fmt.Fprintf(out, "\t\treturn _e.val, nil\n")
		} else {
			fmt.Fprintf(out, "\t\treturn _e.val\n")
		}
		fmt.Fprintf(out, "\t}\n\t%s.mu.RUnlock()\n", cacheName)
		if hasErr {
			fmt.Fprintf(out, "\t_res, _err := %s(%s)\n\tif _err != nil {\n\t\treturn %s, _err\n\t}\n", innerName, strings.Join(paramNames, ", "), zeroVal(retType))
		} else {
			fmt.Fprintf(out, "\t_res := %s(%s)\n", innerName, strings.Join(paramNames, ", "))
		}
		fmt.Fprintf(out, "\t%s.mu.Lock()\n\t%s.m[_key] = struct {\n\t\tval %s\n\t\texp time.Time\n\t}{val: _res, exp: time.Now().Add(_ttl)}\n\t%s.mu.Unlock()\n", cacheName, cacheName, retType, cacheName)
		if hasErr {
			fmt.Fprintf(out, "\treturn _res, nil\n}\n\n")
		} else {
			fmt.Fprintf(out, "\treturn _res\n}\n\n")
		}
	}

	emitLineDirFile(out, fn.SourceFile, fn.StartLine)
	fmt.Fprintf(out, "func %s(%s) %s {\n", innerName, strings.Join(params, ", "), sigRet)
	declared := map[string]bool{
		"AuditHook":        true,
		"AuthResolver":     true,
		"HTTPErrorBody":    true,
		"HTTPErrorBodyCtx": true,
		"AuthCheck":        true,
	}
	for k := range currentVarSet {
		declared[k] = true
	}
	for _, pn := range paramNames {
		declared[pn] = true
	}
	sliceVars := map[string]bool{}
	for _, vd := range currentVars {
		if gt, _ := goType(vd.Type); strings.HasPrefix(gt, "[]") {
			sliceVars[vd.Name] = true
		}
	}
	for _, p := range fn.Params {
		if gt, _ := goType(p.Type); strings.HasPrefix(gt, "[]") {
			sliceVars[p.Name] = true
		}
	}
	prevSliceVars := currentSliceVars
	currentSliceVars = sliceVars
	defer func() { currentSliceVars = prevSliceVars }()
	inRawGo := false
	rawGoDepth := 0
	braceDepth := 0
	var spawnStack []int
	var txStack []int
	type memTxFrame struct{ depth, id int }
	var memTxStack []memTxFrame
	memTxSeq := 0
	type closureFrame struct {
		depth  int
		ret    string
		hasErr bool
	}
	var closureStack []closureFrame
	pipeSeq := 0
	for _, st := range fn.Body {
		t := strings.TrimSpace(st.Text)
		if t != "" {
			emitLineDirFile(out, fn.SourceFile, st.Line)
		}
		if inRawGo {
			rawGoDepth += countBracesLine(t)
			if rawGoDepth <= 0 {
				if t != "}" {
					if idx := strings.LastIndex(t, "}"); idx > 0 {
						fmt.Fprintf(out, "\t%s\n", strings.TrimSpace(t[:idx]))
					}
				}
				inRawGo = false
				continue
			}
			fmt.Fprintf(out, "\t%s\n", t)
			continue
		}
		if sm := reInlineRawGo.FindStringSubmatch(t); sm != nil {
			rest := strings.TrimSpace(sm[1])
			depth := 1 + countBracesLine(rest)
			if depth <= 0 {
				inner := strings.TrimSpace(strings.TrimSuffix(rest, "}"))
				if inner != "" {
					fmt.Fprintf(out, "\t%s\n", inner)
				}
			} else {
				inRawGo = true
				rawGoDepth = depth
				if rest != "" {
					fmt.Fprintf(out, "\t%s\n", rest)
				}
			}
			continue
		}
		// Atomic in-memory module-VAR Transaction: `TX { ... }`
		if sm := reMemTxBlock.FindStringSubmatch(t); sm != nil {
			if !hasErr && len(closureStack) == 0 {
				return fmt.Errorf("line %d: `TX { }` in F %s: the block can fail and roll back, so the function must return an error. Declare it as `F %s(...)->?` (or `->?T`)", st.Line, fn.Name, fn.Name)
			}
			rest := strings.TrimSpace(sm[1])
			memTxSeq++
			tid := memTxSeq
			memTxStack = append(memTxStack, memTxFrame{depth: braceDepth, id: tid})
			braceDepth += 1 + countBracesLine(rest)
			emitMemTxSnapshot(out, tid)
			fmt.Fprintf(out, "\t_mtxErr_%d := func() error {\n", tid)
			if rest != "" {
				_ = emitStmt(out, rest, "", true, imports, declared)
			}
			continue
		}
		if t == "}" && len(memTxStack) > 0 && braceDepth-1 == memTxStack[len(memTxStack)-1].depth {
			braceDepth--
			tid := memTxStack[len(memTxStack)-1].id
			memTxStack = memTxStack[:len(memTxStack)-1]
			fmt.Fprintf(out, "\t\treturn nil\n\t}()\n\tif _mtxErr_%d != nil {\n", tid)
			emitMemTxRestore(out, tid)
			emitErrReturn(out, fmt.Sprintf("_mtxErr_%d", tid), retType)
			fmt.Fprintf(out, "\t}\n")
			continue
		}
		// Atomic SQL Transaction: `TX in dbVar { ... }`
		if sm := reTxBlock.FindStringSubmatch(t); sm != nil {
			if !hasErr && len(closureStack) == 0 {
				return fmt.Errorf("line %d: `TX in %s { }` in F %s: the transaction can fail, so the function must return an error. Declare it as `F %s(...)->?` (or `->?T`)", st.Line, sm[1], fn.Name, fn.Name)
			}
			dbVar, rest := sm[1], strings.TrimSpace(sm[2])
			addImportIfMissing(imports, "database/sql")
			declared["tx"] = true
			txStack = append(txStack, braceDepth)
			braceDepth += 1 + countBracesLine(rest)
			fmt.Fprintf(out, "\t_txObj, _txBErr := %s.Begin()\n\tif _txBErr != nil {\n", dbVar)
			emitErrReturn(out, "_txBErr", retType)
			fmt.Fprintf(out, "\t}\n\t_txRunErr := func(tx *sql.Tx) error {\n")
			if rest != "" {
				_ = emitStmt(out, rest, "", true, imports, declared)
			}
			continue
		}
		if t == "}" && len(txStack) > 0 && braceDepth-1 == txStack[len(txStack)-1] {
			braceDepth--
			txStack = txStack[:len(txStack)-1]
			fmt.Fprintf(out, "\t\treturn nil\n\t}(_txObj)\n\tif _txRunErr != nil {\n\t\t_ = _txObj.Rollback()\n")
			emitErrReturn(out, "_txRunErr", retType)
			fmt.Fprintf(out, "\t}\n\tif _txCErr := _txObj.Commit(); _txCErr != nil {\n")
			emitErrReturn(out, "_txCErr", retType)
			fmt.Fprintf(out, "\t}\n")
			continue
		}
		// Native goroutine spawn: `spawn { ... }` or `spawn fn(args)`
		if strings.HasPrefix(t, "spawn ") || t == "spawn{" {
			after := strings.TrimSpace(strings.TrimPrefix(t, "spawn"))
			if strings.HasPrefix(after, "{") {
				rest := strings.TrimSpace(after[1:])
				d := 1 + countBracesLine(rest)
				if d <= 0 {
					inner := strings.TrimSpace(strings.TrimSuffix(rest, "}"))
					fmt.Fprintf(out, "\tgo func() {\n")
					if inner != "" {
						_ = emitStmt(out, inner, retType, hasErr, imports, declared)
					}
					fmt.Fprintf(out, "\t}()\n")
				} else {
					spawnStack = append(spawnStack, braceDepth)
					braceDepth += d
					fmt.Fprintf(out, "\tgo func() {\n")
					if rest != "" {
						_ = emitStmt(out, rest, retType, hasErr, imports, declared)
					}
				}
				continue
			}
			fmt.Fprintf(out, "\tgo %s\n", after)
			continue
		}
		if t == "}" && len(spawnStack) > 0 && braceDepth-1 == spawnStack[len(spawnStack)-1] {
			braceDepth--
			spawnStack = spawnStack[:len(spawnStack)-1]
			fmt.Fprintf(out, "\t}()\n")
			continue
		}
		prevDepth := braceDepth
		braceDepth += countBracesLine(t)
		curRet, curHasErr := retType, hasErr
		if len(txStack) > 0 || len(memTxStack) > 0 {
			curRet, curHasErr = "", true
		}
		// R / FAIL inside a Go func literal return from the literal, not from the enclosing F
		if len(closureStack) > 0 {
			top := closureStack[len(closureStack)-1]
			curRet, curHasErr = top.ret, top.hasErr
		}
		stmtText, hoisted := hoistPipelines(st.Text, func() string {
			pipeSeq++
			return fmt.Sprintf("_pipe%d", pipeSeq)
		})
		for _, h := range hoisted {
			if err := emitStmt(out, h, curRet, curHasErr, imports, declared); err != nil {
				return fmt.Errorf("line %d: %w", st.Line, err)
			}
		}
		if err := emitStmt(out, stmtText, curRet, curHasErr, imports, declared); err != nil {
			return fmt.Errorf("line %d: %w", st.Line, err)
		}
		if m := reClosureOpen.FindStringSubmatch(t); m != nil && braceDepth > prevDepth {
			r, e := closureRet(m[1])
			gr := r
			if !strings.Contains(r, ",") {
				gr, _ = goType(r)
			}
			closureStack = append(closureStack, closureFrame{depth: prevDepth, ret: gr, hasErr: e})
		}
		for len(closureStack) > 0 && braceDepth <= closureStack[len(closureStack)-1].depth {
			closureStack = closureStack[:len(closureStack)-1]
		}
	}
	fmt.Fprintf(out, "}\n\n")
	return nil
}

var (
	reParPipe       = regexp.MustCompile(`^par\((\d+|[A-Za-z_][\w.]*)\)\s+(\w+)\s*\|\s*(.+)$`)
	reGuardSet      = regexp.MustCompile(`^([A-Za-z_]\w*(?:\.[A-Za-z_]\w*|\[[^\]]+\])*)\s*(:=|=)\s*\?\s*(.+=>.+)$`)
	reBatch         = regexp.MustCompile(`^batch\((\d+)\)\s+(\w+)\s*\|\s*(\w+)(!)?$`)
	reWith          = regexp.MustCompile(`^WITH\s+(\w+)\s*:?=\s*(.+?)(!)?\s*\{(.*)$`)
	reTxBlock       = regexp.MustCompile(`^TX\s+in\s+(\w+)\s*\{(.*)$`)
	reMemTxBlock    = regexp.MustCompile(`^TX\s*\{(.*)$`)
	rePlusAssign    = regexp.MustCompile(`^([A-Za-z_]\w*(?:\.[A-Za-z_]\w*|\[[^\]]+\])*)\s*\+=\s*(.+)$`)
	reLoop          = regexp.MustCompile(`^loop\(([^,]+),(.+)\)->([^\s{]+)\s*\{(.*)$`)
	reRetry         = regexp.MustCompile(`retry\((\d+),([^)]+)\)`)
	reTimeout       = regexp.MustCompile(`timeout\(([^)]+)\)`)
	reAssign        = regexp.MustCompile(`^([\w\.]+)\s*(:?=)\s*(.+)$`)
	reShortSlice    = regexp.MustCompile(`\[\](i64|i|s|f|b)\b`)
	reShortChan     = regexp.MustCompile(`\bchan\s+(i64|i|s|f|b)\b`)
	reInlineFunc    = regexp.MustCompile(`\bfunc\s*\(([^)]*)\)`)
	reFailStatus    = regexp.MustCompile(`^(.*[\w)\]"])\s+([45]\d\d)$`)
	reCompositeType = regexp.MustCompile(`^(&?(?:\[\])*[A-Z]\w*)\{`)
	reMultiRail     = regexp.MustCompile(`^([A-Za-z_][\w.]*(?:\s*,\s*[A-Za-z_][\w.]*)+)\s*(:=|=)\s*(.+\))!$`)
	reCallName      = regexp.MustCompile(`^([A-Za-z_]\w*)\(.*\)$`)
)

func rewriteDensExprTypes(line string) string {
	// Fast path: skip if no short-type markers appear anywhere in line
	if !strings.Contains(line, "[]") && !strings.Contains(line, "chan ") && !strings.Contains(line, "func(") && !strings.Contains(line, "func (") {
		return line
	}
	var out strings.Builder
	var seg strings.Builder
	flush := func() {
		if seg.Len() == 0 {
			return
		}
		chunk := seg.String()
		seg.Reset()
		chunk = reShortSlice.ReplaceAllStringFunc(chunk, func(m string) string {
			gt, _ := goType(m)
			return gt
		})
		chunk = reShortChan.ReplaceAllStringFunc(chunk, func(m string) string {
			parts := strings.Fields(m)
			if len(parts) == 2 {
				gt, _ := goType(parts[1])
				return "chan " + gt
			}
			return m
		})
		chunk = reInlineFunc.ReplaceAllStringFunc(chunk, func(m string) string {
			openIdx := strings.Index(m, "(")
			closeIdx := strings.LastIndex(m, ")")
			if openIdx < 0 || closeIdx <= openIdx {
				return m
			}
			inner := strings.TrimSpace(m[openIdx+1 : closeIdx])
			if !strings.Contains(inner, ":") {
				return m
			}
			parts := lexer.SplitTopLevel(inner, ',')
			var rebuilt []string
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if kv := strings.SplitN(p, ":", 2); len(kv) == 2 {
					gt, _ := goType(strings.TrimSpace(kv[1]))
					rebuilt = append(rebuilt, strings.TrimSpace(kv[0])+" "+gt)
				} else {
					rebuilt = append(rebuilt, p)
				}
			}
			return m[:openIdx+1] + strings.Join(rebuilt, ", ") + ")"
		})
		out.WriteString(chunk)
	}
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote != 0 {
			out.WriteByte(c)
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
		if c == '"' || c == '\'' || c == '`' {
			flush()
			inQuote = c
			out.WriteByte(c)
			continue
		}
		seg.WriteByte(c)
	}
	flush()
	return out.String()
}

func isTxStatefulType(gt string) bool {
	if gt == "" || strings.HasPrefix(gt, "*") || strings.HasPrefix(gt, "chan ") || strings.Contains(gt, "sync.") || strings.Contains(gt, "sql.") {
		return false
	}
	return true
}

func emitMemTxSnapshot(out *bytes.Buffer, tid int) {
	for _, vd := range currentVars {
		gt, _ := goType(vd.Type)
		if !isTxStatefulType(gt) {
			continue
		}
		sn := fmt.Sprintf("_snap_%s_%d", vd.Name, tid)
		switch {
		case strings.HasPrefix(gt, "[]"):
			fmt.Fprintf(out, "\tvar %s %s\n\tif %s != nil {\n\t\t%s = append(%s(nil), %s...)\n\t}\n", sn, gt, vd.Name, sn, gt, vd.Name)
		case strings.HasPrefix(gt, "map["):
			fmt.Fprintf(out, "\tvar %s %s\n\tif %s != nil {\n\t\t%s = make(%s, len(%s))\n\t\tfor _sk, _sv := range %s {\n\t\t\t%s[_sk] = _sv\n\t\t}\n\t}\n", sn, gt, vd.Name, sn, gt, vd.Name, vd.Name, sn)
		default:
			fmt.Fprintf(out, "\t%s := %s\n", sn, vd.Name)
		}
	}
}

func emitMemTxRestore(out *bytes.Buffer, tid int) {
	for _, vd := range currentVars {
		gt, _ := goType(vd.Type)
		if !isTxStatefulType(gt) {
			continue
		}
		fmt.Fprintf(out, "\t\t%s = _snap_%s_%d\n", vd.Name, vd.Name, tid)
	}
}

// isErrorExpr reports whether a FAIL message expression already builds an error value
// (`FAIL cond => HTTPErr(404, "not found")`), so it is returned as-is instead of wrapped in errors.New.
func isErrorExpr(e string) bool {
	e = strings.TrimSpace(e)
	for _, p := range []string{"HTTPErr(", "errors.New(", "fmt.Errorf(", "errors.Join("} {
		if strings.HasPrefix(e, p) && strings.HasSuffix(e, ")") {
			return true
		}
	}
	return false
}

// splitFailCondMsg parses `FAIL <cond> "<msg>"`, `FAIL <cond> => <expr>`, or bare `FAIL <cond>`.
func splitFailCondMsg(rest string) (string, string) {
	if idx := findOpOutsideStrings(rest, "=>"); idx > 0 {
		return strings.TrimSpace(rest[:idx]), strings.TrimSpace(rest[idx+2:])
	}
	// Scan top-level tokens to locate a trailing string literal message (not preceded by an operator)
	lastStrStart := -1
	inQuote := byte(0)
	escaped := false
	depth := 0
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if inQuote != 0 {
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
		if c == '(' || c == '[' || c == '{' {
			depth++
		} else if c == ')' || c == ']' || c == '}' {
			if depth > 0 {
				depth--
			}
		} else if depth == 0 && (c == '"' || c == '`') {
			inQuote = c
			lastStrStart = i
		}
	}
	if lastStrStart > 0 && inQuote == 0 && (rest[len(rest)-1] == '"' || rest[len(rest)-1] == '`') {
		before := strings.TrimSpace(rest[:lastStrStart])
		if before != "" {
			lastCh := before[len(before)-1]
			isOp := lastCh == '=' || lastCh == '!' || lastCh == '<' || lastCh == '>' || lastCh == '+' || lastCh == ',' || lastCh == '(' || lastCh == ':'
			if !isOp {
				return before, strings.TrimSpace(rest[lastStrStart:])
			}
		}
	}
	cond := strings.TrimSpace(rest)
	return cond, fmt.Sprintf("%q", cond)
}

func emitReturn(out *bytes.Buffer, expr, retType string, hasErr bool) {
	if hasErr {
		if retType == "" {
			if expr == "" || expr == "nil" {
				fmt.Fprintf(out, "\treturn nil\n")
			} else {
				fmt.Fprintf(out, "\treturn %s\n", expr)
			}
		} else if len(lexer.SplitTopLevel(expr, ',')) >= 2 {
			fmt.Fprintf(out, "\treturn %s\n", expr)
		} else {
			fmt.Fprintf(out, "\treturn %s, nil\n", expr)
		}
	} else {
		fmt.Fprintf(out, "\treturn %s\n", expr)
	}
}

func emitErrReturn(out *bytes.Buffer, errVar, retType string) {
	if retType == "" {
		fmt.Fprintf(out, "\t\treturn %s\n", errVar)
	} else {
		fmt.Fprintf(out, "\t\treturn %s, %s\n", zeroVal(retType), errVar)
	}
}

func emitStmt(out *bytes.Buffer, text, retType string, hasErr bool, imports map[string]string, declared map[string]bool) error {
	t := rewriteDensExprTypes(strings.TrimSpace(text))
	if t == "" {
		return nil
	}
	if t == "}" {
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 1. WITH f=open(p)! { ... }
	if sm := reWith.FindStringSubmatch(t); sm != nil {
		vName, callExpr, bang := sm[1], strings.TrimSpace(sm[2]), sm[3]
		declared[vName] = true
		if bang == "!" {
			fmt.Fprintf(out, "\t%s, _werr := %s\n\tif _werr != nil {\n", vName, callExpr)
			emitErrReturn(out, "_werr", retType)
			fmt.Fprintf(out, "\t}\n\tdefer %s.Close()\n\t{\n", vName)
		} else {
			fmt.Fprintf(out, "\t%s := %s\n\tdefer %s.Close()\n\t{\n", vName, callExpr, vName)
		}
		if rest := strings.TrimSpace(sm[4]); rest != "" {
			_ = emitStmt(out, rest, retType, hasErr, imports, declared)
		}
		return nil
	}

	// 2. loop(init,cond)->next { ... }
	if sm := reLoop.FindStringSubmatch(t); sm != nil {
		fmt.Fprintf(out, "\tfor %s; %s; %s {\n", strings.TrimSpace(sm[1]), strings.TrimSpace(sm[2]), strings.TrimSpace(sm[3]))
		if rest := strings.TrimSpace(sm[4]); rest != "" {
			_ = emitStmt(out, rest, retType, hasErr, imports, declared)
		}
		return nil
	}

	// 3. batch(50) items | send!
	if sm := reBatch.FindStringSubmatch(t); sm != nil {
		sz, listVar, fnName, bang := sm[1], sm[2], sm[3], sm[4]
		fmt.Fprintf(out, "\tfor _bi := 0; _bi < len(%s); _bi += %s {\n", listVar, sz)
		fmt.Fprintf(out, "\t\t_bend := _bi + %s\n\t\tif _bend > len(%s) {\n\t\t\t_bend = len(%s)\n\t\t}\n", sz, listVar, listVar)
		if bang == "!" {
			fmt.Fprintf(out, "\t\tif _berr := %s(%s[_bi:_bend]); _berr != nil {\n", fnName, listVar)
			emitErrReturn(out, "_berr", retType)
			fmt.Fprintf(out, "\t\t}\n")
		} else {
			fmt.Fprintf(out, "\t\t%s(%s[_bi:_bend])\n", fnName, listVar)
		}
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 3b. Guard as expression: x := ? c1=>v1 | c2=>v2 | _=>def   (or x = ? ...)
	// With ":=" the `_` branch is mandatory: it declares x (its type comes from the `_` value).
	if sm := reGuardSet.FindStringSubmatch(t); sm != nil && !strings.HasPrefix(strings.TrimSpace(sm[3]), "?") {
		vName, op := sm[1], sm[2]
		branches := lexer.SplitTopLevel(strings.TrimSpace(sm[3]), '|')
		type gb struct{ cond, val string }
		var cases []gb
		def := ""
		for _, br := range branches {
			kv := strings.SplitN(br, "=>", 2)
			if len(kv) != 2 {
				return fmt.Errorf("invalid guard branch: %s (a pipeline cannot be a guard value: compute it on its own line first, e.g. `ids := xs | ?(...)`, then use `ids` in the guard)", br)
			}
			cond, val := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
			if cond == "_" {
				def = val
			} else {
				cases = append(cases, gb{cond, val})
			}
		}
		if op == ":=" && strings.ContainsAny(vName, ".[") {
			return fmt.Errorf("guard assignment: %s := ? ... can only declare a plain variable; use = for fields and elements", vName)
		}
		if op == ":=" && !declared[vName] {
			if def == "" {
				return fmt.Errorf("guard assignment %s := ? ... needs a `_=>default` branch", vName)
			}
			fmt.Fprintf(out, "\t%s := %s\n", vName, def)
			declared[vName] = true
			def = ""
		}
		fmt.Fprintf(out, "\tswitch {\n")
		for _, c := range cases {
			fmt.Fprintf(out, "\tcase %s:\n\t\t%s = %s\n", c.cond, vName, c.val)
		}
		if def != "" {
			fmt.Fprintf(out, "\tdefault:\n\t\t%s = %s\n", vName, def)
		}
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 3b. FAIL cond ["CODICE: msg" | => expr]
	if strings.HasPrefix(t, "FAIL ") {
		if !hasErr {
			return fmt.Errorf("FAIL is only valid inside a function returning error (->? or ->?T)")
		}
		rest := strings.TrimSpace(t[5:])
		cond, msgExpr := splitFailCondMsg(rest)
		if cond == "" {
			return fmt.Errorf("invalid FAIL statement: %s", t)
		}
		// short HTTP form: FAIL cond 404 "article: not found"
		if m := reFailStatus.FindStringSubmatch(cond); m != nil && !isErrorExpr(msgExpr) {
			cond, msgExpr = strings.TrimSpace(m[1]), "HTTPErr("+m[2]+", "+msgExpr+")"
		}
		errExpr := "errors.New(" + msgExpr + ")"
		if isErrorExpr(msgExpr) {
			errExpr = msgExpr
		} else {
			imports["errors"] = "errors"
		}
		if strings.Contains(cond, "{") {
			cond = "(" + cond + ")" // composite literal in an if condition must be parenthesized in Go
		}
		fmt.Fprintf(out, "\tif %s {\n", cond)
		if retType == "" {
			fmt.Fprintf(out, "\t\treturn %s\n", errExpr)
		} else {
			fmt.Fprintf(out, "\t\treturn %s, %s\n", zeroVal(retType), errExpr)
		}
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 4. Return statement: R <expr>
	if strings.HasPrefix(t, "R ") {
		expr := strings.TrimSpace(t[2:])
		// R f(...) where f is a Dens F that also returns (T, error): forward both values
		if hasErr && retType != "" {
			if m := reCallName.FindStringSubmatch(expr); m != nil && currentFuncSet != nil && balancedCall(expr) {
				if fd := currentFuncSet[m[1]]; fd != nil {
					if rt, he := goType(fd.Return); he && rt != "" {
						fmt.Fprintf(out, "\treturn %s\n", expr)
						return nil
					}
				}
			}
		}

		// 4a. Flat Guard: R ? c1=>v1 | c2=>v2 | _=>def
		if strings.HasPrefix(expr, "?") {
			branches := lexer.SplitTopLevel(strings.TrimSpace(expr[1:]), '|')
			fmt.Fprintf(out, "\tswitch {\n")
			for _, br := range branches {
				kv := strings.SplitN(br, "=>", 2)
				if len(kv) != 2 {
					return fmt.Errorf("invalid guard branch: %s (a pipeline cannot be a guard value: compute it on its own line first, e.g. `ids := xs | ?(...)`, then use `ids` in the guard)", br)
				}
				cond, val := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
				if cond == "_" {
					fmt.Fprintf(out, "\tdefault:\n\t")
					emitReturn(out, val, retType, hasErr)
				} else {
					fmt.Fprintf(out, "\tcase %s:\n\t", cond)
					emitReturn(out, val, retType, hasErr)
				}
			}
			fmt.Fprintf(out, "\t}\n")
			return nil
		}

		// 4a2. Conditional early return: R cond => val (only when not a pipeline/par)
		if !strings.HasPrefix(expr, "par(") && !isPipelineStages(lexer.SplitTopLevel(expr, '|')) {
			if idx := findOpOutsideStrings(expr, "=>"); idx > 0 {
				cond := strings.TrimSpace(expr[:idx])
				val := strings.TrimSpace(expr[idx+2:])
				fmt.Fprintf(out, "\tif %s {\n\t", cond)
				emitReturn(out, val, retType, hasErr)
				fmt.Fprintf(out, "\t}\n")
				return nil
			}
		}

		// 4b. Parallel Worker Pool: R par(8) urls | [retry(3,500ms)] [timeout(2s)] fetch!
		if sm := reParPipe.FindStringSubmatch(expr); sm != nil {
			return emitParPool(out, sm[1], sm[2], sm[3], retType, hasErr, imports)
		}

		// 4c. Standalone Resilience: R retry(3,500ms) timeout(2s) fn(args)!
		if findOpOutsideStrings(expr, "retry(") >= 0 || findOpOutsideStrings(expr, "timeout(") >= 0 {
			return emitResilientCall(out, "_res", expr, true, retType, hasErr, imports)
		}

		// 4d. Collection Pipeline: R orders | ?(.status==Pagato) | @(.amount*...) | sum
		if stages := lexer.SplitTopLevel(expr, '|'); len(stages) >= 2 {
			return emitPipeline(out, stages, retType, hasErr)
		}

		// 4e. Fallback return: R fn() ?? defaultVal
		if idx := findOpOutsideStrings(expr, "??"); idx > 0 {
			call, defVal := strings.TrimSpace(expr[:idx]), strings.TrimSpace(expr[idx+2:])
			if !fallbackOnError(call) {
				emitReturn(out, "_densOr("+call+", "+defVal+")", retType, hasErr)
				return nil
			}
			fmt.Fprintf(out, "\t_fval, _ferr := %s\n\tif _ferr != nil {\n\t\t_fval = %s\n\t}\n", call, defVal)
			emitReturn(out, "_fval", retType, hasErr)
			return nil
		}

		// 4f. Railway return: R fn()!
		if strings.HasSuffix(expr, "!") {
			call := strings.TrimSuffix(expr, "!")
			fmt.Fprintf(out, "\t_rval, _rerr := %s\n\tif _rerr != nil {\n", call)
			emitErrReturn(out, "_rerr", retType)
			fmt.Fprintf(out, "\t}\n\treturn _rval, nil\n")
			return nil
		}

		emitReturn(out, expr, retType, hasErr)
		return nil
	}

	// 4f'. One-line block `if c { xs += v }` / `for ... { xs += v }`: rewrite the inner append shorthand.
	if m := reOneLineAppend.FindStringSubmatch(t); m != nil {
		lhs := strings.TrimSpace(m[2])
		if (currentSliceVars != nil && currentSliceVars[lhs]) || isSliceFieldRef(lhs) {
			rhs := strings.TrimSpace(m[3])
			if strings.HasPrefix(rhs, "...") {
				rhs = strings.TrimSpace(rhs[3:]) + "..."
			}
			t = m[1] + " " + lhs + " = append(" + lhs + ", " + rhs + ") }"
		}
	}
	// 4g. Slice append shorthand: `xs += v` and `xs += ...ys`
	if sm := rePlusAssign.FindStringSubmatch(t); sm != nil {
		lhs, rhs := strings.TrimSpace(sm[1]), strings.TrimSpace(sm[2])
		if strings.HasPrefix(rhs, "...") {
			rest := strings.TrimSpace(rhs[3:])
			fmt.Fprintf(out, "\t%s = append(%s, %s...)\n", lhs, lhs, rest)
			return nil
		}
		if (currentSliceVars != nil && currentSliceVars[lhs]) || reCompositeLitStart.MatchString(rhs) || isSliceFieldRef(lhs) {
			fmt.Fprintf(out, "\t%s = append(%s, %s)\n", lhs, lhs, rhs)
			return nil
		}
	}

	// 5. Assignment (both `=` and `:=`, including `obj.Field`) with Inline Catch (!!), Pipeline (|), Railway (!), Fallback (??), or Resilience (retry/timeout)
	if sm := reAssign.FindStringSubmatch(t); sm != nil && !strings.HasPrefix(strings.TrimSpace(sm[3]), "=") {
		vName, op, rhs := sm[1], sm[2], strings.TrimSpace(sm[3])
		isExisting := vName == "_" || strings.Contains(vName, ".") || declared[vName]
		if findOpOutsideStrings(rhs, "retry(") >= 0 || findOpOutsideStrings(rhs, "timeout(") >= 0 {
			declared[vName] = true
			return emitResilientCall(out, vName, rhs, false, retType, hasErr, imports)
		}
		if idx := findOpOutsideStrings(rhs, "!!"); idx > 0 {
			call := strings.TrimSpace(rhs[:idx])
			handler := strings.TrimSpace(rhs[idx+2:])
			kv := strings.SplitN(handler, "=>", 2)
			if len(kv) != 2 {
				return fmt.Errorf("invalid inline error catch (expected `!! e => action`): %s", t)
			}
			errVar, action := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
			if errVar == "" || errVar == "_" {
				errVar = "_cerr"
			}
			isStmt := strings.HasPrefix(action, "return ") || action == "return" || strings.HasPrefix(action, "R ") || action == "continue" || action == "break" || strings.HasPrefix(action, "{")
			emitCatchAction := func() {
				if strings.HasPrefix(action, "R ") {
					fmt.Fprintf(out, "\t")
					emitReturn(out, strings.TrimSpace(action[2:]), retType, hasErr)
				} else if isStmt {
					fmt.Fprintf(out, "\t\t%s\n", action)
				} else if vName != "_" {
					fmt.Fprintf(out, "\t\t%s = %s\n", vName, action)
				} else {
					fmt.Fprintf(out, "\t\t%s\n", action)
				}
			}
			if vName == "_" {
				fmt.Fprintf(out, "\tif _, %s := %s; %s != nil {\n", errVar, ifSafe(call), errVar)
				emitCatchAction()
				fmt.Fprintf(out, "\t}\n")
				return nil
			}
			if isExisting {
				fmt.Fprintf(out, "\t{\n\t\t_cval, %s := %s\n\t\tif %s != nil {\n", errVar, call, errVar)
				emitCatchAction()
				fmt.Fprintf(out, "\t\t} else {\n\t\t\t%s = _cval\n\t\t}\n\t}\n", vName)
				return nil
			}
			declared[vName] = true
			fmt.Fprintf(out, "\t%s, %s := %s\n\tif %s != nil {\n", vName, errVar, call, errVar)
			emitCatchAction()
			fmt.Fprintf(out, "\t}\n")
			return nil
		}
		if idx := findOpOutsideStrings(rhs, "??"); idx > 0 {
			call, defVal := strings.TrimSpace(rhs[:idx]), strings.TrimSpace(rhs[idx+2:])
			if !fallbackOnError(call) {
				op := ":="
				if isExisting {
					op = "="
				}
				declared[vName] = true
				fmt.Fprintf(out, "\t%s %s _densOr(%s, %s)\n", vName, op, call, defVal)
				return nil
			}
			if isExisting {
				fmt.Fprintf(out, "\t{\n\t\t_fval, _ferr := %s\n\t\tif _ferr != nil {\n\t\t\t%s = %s\n\t\t} else {\n\t\t\t%s = _fval\n\t\t}\n\t}\n", call, vName, defVal, vName)
				return nil
			}
			declared[vName] = true
			fmt.Fprintf(out, "\t%s, _ferr := %s\n\tif _ferr != nil {\n\t\t%s = %s\n\t}\n", vName, call, vName, defVal)
			return nil
		}
		if stages := lexer.SplitTopLevel(rhs, '|'); isPipelineStages(stages) {
			return emitPipelineAssign(out, vName, declared, stages, retType)
		}
		if strings.HasSuffix(rhs, "!") {
			call := strings.TrimSuffix(rhs, "!")
			if vName == "_" {
				fmt.Fprintf(out, "\tif _, _err := %s; _err != nil {\n", ifSafe(call))
				emitErrReturn(out, "_err", retType)
				fmt.Fprintf(out, "\t}\n")
				return nil
			}
			if isExisting {
				fmt.Fprintf(out, "\t{\n\t\t_rval, _err := %s\n\t\tif _err != nil {\n", call)
				emitErrReturn(out, "_err", retType)
				fmt.Fprintf(out, "\t\t}\n\t\t%s = _rval\n\t}\n", vName)
				return nil
			}
			declared[vName] = true
			fmt.Fprintf(out, "\t%s, _err := %s\n\tif _err != nil {\n", vName, call)
			emitErrReturn(out, "_err", retType)
			fmt.Fprintf(out, "\t}\n")
			return nil
		}
		if isExisting && op == "=" {
			fmt.Fprintf(out, "\t%s = %s\n", vName, rhs)
		} else if strings.Contains(vName, ".") {
			fmt.Fprintf(out, "\t%s = %s\n", vName, rhs)
		} else {
			declared[vName] = true
			if currentSliceVars != nil && (strings.HasPrefix(rhs, "[]") || strings.HasPrefix(rhs, "make([]") || strings.HasPrefix(rhs, "append(")) {
				currentSliceVars[vName] = true
			}
			fmt.Fprintf(out, "\t%s := %s\n", vName, rhs)
		}
		return nil
	}

	// Track explicit Go short declarations (x, y := ...) and var declarations (var x ...)
	if idx := strings.Index(t, ":="); idx > 0 && !strings.HasPrefix(t, "if ") && !strings.HasPrefix(t, "for ") && !strings.HasPrefix(t, "switch ") {
		lhs := strings.TrimSpace(t[:idx])
		for _, part := range strings.Split(lhs, ",") {
			vn := strings.TrimSpace(part)
			if vn != "" && vn != "_" && !strings.ContainsAny(vn, " .()[]") {
				declared[vn] = true
			}
		}
	} else if strings.HasPrefix(t, "var ") {
		fields := strings.Fields(t)
		// Track all comma-separated variable names (e.g. `var start, end int64`) so subsequent `=` is not rewritten to `:=`.
		var names []string
		typeIdx := 2
		for fi := 1; fi < len(fields); fi++ {
			tok := fields[fi]
			hasComma := strings.HasSuffix(tok, ",")
			name := strings.TrimSuffix(tok, ",")
			if name != "" && !strings.ContainsAny(name, " .()[]=") {
				declared[name] = true
				names = append(names, name)
			}
			typeIdx = fi + 1
			if !hasComma {
				break
			}
		}
		if len(fields) > typeIdx && fields[typeIdx] != "=" && !strings.HasPrefix(fields[typeIdx], "=") {
			typeTok := fields[typeIdx]
			if mapped, _ := goType(typeTok); mapped != "" && mapped != typeTok {
				lastVar := fields[typeIdx-1]
				if pos := strings.LastIndex(t, lastVar); pos >= 0 {
					afterName := t[pos+len(lastVar):]
					if tpos := strings.Index(afterName, typeTok); tpos >= 0 {
						t = t[:pos+len(lastVar)] + afterName[:tpos] + mapped + afterName[tpos+len(typeTok):]
					}
				}
			}
			if currentSliceVars != nil {
				if mapped, _ := goType(typeTok); strings.HasPrefix(mapped, "[]") || strings.HasPrefix(typeTok, "[]") {
					for _, nm := range names {
						currentSliceVars[nm] = true
					}
				}
			}
		}
	}

	// 6a. Bare inline error catch: validate() !! e => return ...
	if idx := findOpOutsideStrings(t, "!!"); idx > 0 && !strings.HasPrefix(t, "if ") {
		call := strings.TrimSpace(t[:idx])
		handler := strings.TrimSpace(t[idx+2:])
		kv := strings.SplitN(handler, "=>", 2)
		if len(kv) == 2 {
			errVar, action := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
			if errVar == "" {
				errVar = "_cerr"
			}
			fmt.Fprintf(out, "\tif %s := %s; %s != nil {\n", errVar, ifSafe(call), errVar)
			if strings.HasPrefix(action, "R ") {
				fmt.Fprintf(out, "\t")
				emitReturn(out, strings.TrimSpace(action[2:]), retType, hasErr)
			} else {
				fmt.Fprintf(out, "\t\t%s\n", action)
			}
			fmt.Fprintf(out, "\t}\n")
			return nil
		}
	}

	// 6a2. Multi-value railway: `xs, total := PageX(...)!` -> (xs, total, err)
	if m := reMultiRail.FindStringSubmatch(t); m != nil {
		lhs, op, call := m[1], m[2], strings.TrimSpace(m[3])
		if op == ":=" {
			fmt.Fprintf(out, "\t%s, _err := %s\n", lhs, call)
			for _, n := range strings.Split(lhs, ",") {
				declared[strings.TrimSpace(n)] = true
			}
		} else {
			fmt.Fprintf(out, "\tvar _err error\n\t%s, _err = %s\n", lhs, call)
		}
		fmt.Fprintf(out, "\tif _err != nil {\n")
		emitErrReturn(out, "_err", retType)
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 6b. Bare railway call: validate()!
	if strings.HasSuffix(t, "!") && !strings.HasPrefix(t, "!") {
		call := strings.TrimSuffix(t, "!")
		lhs := "_err"
		// a Dens F returning ?T yields (T, error): discard the value
		if m := reCallName.FindStringSubmatch(call); m != nil && currentFuncSet != nil {
			if fd := currentFuncSet[m[1]]; fd != nil {
				if rt, he := goType(fd.Return); he && rt != "" {
					lhs = "_, _err"
				}
			}
		}
		fmt.Fprintf(out, "\tif %s := %s; _err != nil {\n", lhs, ifSafe(call))
		emitErrReturn(out, "_err", retType)
		fmt.Fprintf(out, "\t}\n")
		return nil
	}

	// 6c. Single-line `if cond { <densStmt> }` (e.g. `if ok { R val }`, `if ok { x = fn() ?? def }`)
	if strings.HasPrefix(t, "if ") && strings.HasSuffix(t, "}") && !strings.Contains(t, " else ") {
		if lb := findOpOutsideStrings(t, "{"); lb > 0 {
			inner := strings.TrimSpace(t[lb+1 : len(t)-1])
			if inner != "" && findOpOutsideStrings(inner, ";") < 0 && (strings.HasPrefix(inner, "R ") || findOpOutsideStrings(inner, "??") > 0 || findOpOutsideStrings(inner, "!!") > 0 || strings.HasSuffix(inner, "!")) {
				fmt.Fprintf(out, "\t%s {\n", strings.TrimSpace(t[:lb]))
				if err := emitStmt(out, inner, retType, hasErr, imports, declared); err != nil {
					return err
				}
				fmt.Fprintf(out, "\t}\n")
				return nil
			}
		}
	}

	// 7. Pass-through valid Go statement
	fmt.Fprintf(out, "\t%s\n", t)
	return nil
}

func parseFoldTerminal(term string) (initExpr, fnExpr string, bang, ok bool) {
	t := strings.TrimSpace(term)
	if strings.HasSuffix(t, "!") {
		bang = true
		t = strings.TrimSpace(t[:len(t)-1])
	}
	if !strings.HasPrefix(t, "fold(") || !strings.HasSuffix(t, ")") {
		return "", "", false, false
	}
	inner := strings.TrimSpace(t[len("fold(") : len(t)-1])
	args := lexer.SplitTopLevel(inner, ',')
	if len(args) != 2 {
		return "", "", false, false
	}
	return strings.TrimSpace(args[0]), strings.TrimSpace(args[1]), bang, true
}

func isPipelineStages(stages []string) bool {
	if len(stages) < 2 {
		return false
	}
	for _, st := range stages[1:] {
		s := strings.TrimSpace(st)
		if strings.HasPrefix(s, "?(") || strings.HasPrefix(s, "@(") {
			return true
		}
	}
	last := strings.TrimSpace(stages[len(stages)-1])
	if _, _, _, ok := parseFoldTerminal(last); ok {
		return true
	}
	return last == "sum" || last == "sum(i)" || last == "sum(f)" || last == "sum(i64)" || last == "sum(m)" || last == "count" || last == "collect" || last == "first"
}

func inferSumType(mid []string, fallback string) string {
	for i := len(mid) - 1; i >= 0; i-- {
		s := strings.TrimSpace(mid[i])
		if strings.HasPrefix(s, "@(") && strings.HasSuffix(s, ")") {
			inner := strings.TrimSpace(s[2 : len(s)-1])
			if strings.HasPrefix(inner, "?") || strings.HasPrefix(inner, "R ?") {
				if gt := inferMapType(inner); gt == "int" || gt == "int64" || gt == "float64" {
					return gt
				}
			}
			for _, cast := range []string{"int64(", "int(", "float64("} {
				if strings.HasPrefix(inner, cast) {
					return strings.TrimSuffix(cast, "(")
				}
			}
			if strings.HasPrefix(inner, ".") && !strings.ContainsAny(inner[1:], " +-*/()") {
				fld := inner[1:]
				for _, td := range currentTypeSet {
					for _, fd := range td.Fields {
						if fd.Name == fld || pascal(fd.Name) == pascal(fld) {
							gt, _ := goType(fd.Type)
							if gt == "int" || gt == "int64" || gt == "float64" {
								return gt
							}
						}
					}
				}
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "float64"
}

var (
	reFloatLit  = regexp.MustCompile(`(^|[^\w.])\d+\.\d+`)
	reIntLit    = regexp.MustCompile(`^-?\d+$`)
	reDotField  = regexp.MustCompile(`(^|[^\w)\]])\.([A-Za-z_]\w*)`)
	reTypedCast = regexp.MustCompile(`^(int64|int|float64|string|bool)\(`)
)

// fieldGoType looks a `.field` name up in the module's T declarations.
func fieldGoType(name string) string {
	for _, td := range currentTypeSet {
		for _, fd := range td.Fields {
			if fd.Name == name || pascal(fd.Name) == pascal(name) {
				if fd.Type == "enum" {
					return "string"
				}
				if gt, ok := goType(fd.Type); ok || gt != "" {
					return gt
				}
			}
		}
	}
	return ""
}

// inferMapType guesses the Go type produced by a `@(...)` stage (plain or inline guard).
func inferMapType(inner string) string {
	inner = strings.TrimSpace(inner)
	if strings.HasPrefix(inner, "R ?") {
		inner = strings.TrimSpace(inner[1:])
	}
	var exprs []string
	if strings.HasPrefix(inner, "?") && !strings.HasPrefix(inner, "??") {
		for _, br := range lexer.SplitTopLevel(strings.TrimSpace(inner[1:]), '|') {
			if kv := strings.SplitN(br, "=>", 2); len(kv) == 2 {
				exprs = append(exprs, strings.TrimSpace(kv[1]))
			}
		}
	} else {
		exprs = []string{inner}
	}
	for _, e := range exprs {
		// well-known built-in calls with a fixed result type
		if strings.HasSuffix(e, ")") {
			for pre, gt := range knownCallTypes {
				if strings.HasPrefix(e, pre) && matchParen(e, len(pre)-1) == len(e)-1 {
					return gt
				}
			}
		}
		// a composite literal `T{...}` / `&T{...}` / `[]T{...}`: its own type
		if m := reCompositeType.FindStringSubmatch(e); m != nil && strings.HasSuffix(e, "}") {
			return m[1]
		}
		// a call to a Dens F: use its declared return type
		if m := reCallName.FindStringSubmatch(e); m != nil && currentFuncSet != nil {
			if fd := currentFuncSet[m[1]]; fd != nil {
				if rt, he := goType(fd.Return); rt != "" && !he {
					return rt
				}
			}
		}
		switch {
		case strings.HasPrefix(e, "\"") || strings.HasPrefix(e, "`"):
			return "string"
		case e == "true" || e == "false":
			return "bool"
		case reTypedCast.MatchString(e):
			return reTypedCast.FindStringSubmatch(e)[1]
		case reFloatLit.MatchString(e):
			return "float64"
		}
		if m := reDotField.FindAllStringSubmatch(e, -1); len(m) > 0 {
			if gt := fieldGoType(m[0][2]); gt != "" {
				return gt
			}
		}
	}
	for _, e := range exprs {
		if reIntLit.MatchString(e) {
			return "int"
		}
	}
	return ""
}

// isAutoAssertLine reports whether a TEST line like `expr == want` should become an assertion.
// Control-flow lines, block delimiters and assignments are plain Go and pass through unchanged.
func isAutoAssertLine(ln string) bool {
	for _, p := range []string{"if ", "for ", "switch ", "case ", "return ", "go ", "defer ", "}", "{", "else"} {
		if strings.HasPrefix(ln, p) {
			return false
		}
	}
	if strings.HasSuffix(ln, "{") || findOpOutsideStrings(ln, ":=") >= 0 {
		return false
	}
	return true
}

// stripStringLits removes the content of "..." and `...` literals (used for import detection).
func stripStringLits(s string) string {
	var b strings.Builder
	inStr, inRaw, esc := false, false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case esc:
			esc = false
		case inStr && ch == '\\':
			esc = true
		case !inRaw && ch == '"':
			inStr = !inStr
			b.WriteByte(ch)
		case !inStr && ch == '`':
			inRaw = !inRaw
			b.WriteByte(ch)
		case !inStr && !inRaw:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// emitMapStage emits one `@(...)` pipeline stage into the loop body and returns the new current value.
// `@(expr)` maps each element; `@(? c1=>v1 | c2=>v2 | _=>d)` (inline guard) picks the value per element.
// typeHint is the Go type of the mapped value when known (sum accumulator / collect element type).
func emitMapStage(out *bytes.Buffer, inner, curVal, mv, typeHint string) error {
	inner = strings.TrimSpace(inner)
	if strings.HasPrefix(inner, "R ?") {
		inner = strings.TrimSpace(inner[1:]) // tolerate `@(R ? ...)`
	}
	if !strings.HasPrefix(inner, "?") || strings.HasPrefix(inner, "??") {
		fmt.Fprintf(out, "\t\t%s := %s\n", mv, rewriteDotFields(inner, curVal))
		return nil
	}
	type gb struct{ cond, val string }
	var cases []gb
	def := ""
	for _, br := range lexer.SplitTopLevel(strings.TrimSpace(inner[1:]), '|') {
		kv := strings.SplitN(br, "=>", 2)
		if len(kv) != 2 {
			return fmt.Errorf("invalid guard branch inside @(...): %s", strings.TrimSpace(br))
		}
		cond := strings.TrimSpace(kv[0])
		val := rewriteDotFields(strings.TrimSpace(kv[1]), curVal)
		if cond == "_" {
			def = val
		} else {
			cases = append(cases, gb{rewriteDotFields(cond, curVal), val})
		}
	}
	switch {
	case typeHint != "" && typeHint != "any":
		fmt.Fprintf(out, "\t\tvar %s %s\n", mv, typeHint)
	case def != "":
		fmt.Fprintf(out, "\t\t%s := %s\n", mv, def)
		def = ""
	default:
		return fmt.Errorf("guard inside @(...) needs a `_=>default` branch (its value sets the type), e.g. @(? .a>0=>.a | _=>0.0)")
	}
	fmt.Fprintf(out, "\t\tswitch {\n")
	for _, c := range cases {
		fmt.Fprintf(out, "\t\tcase %s:\n\t\t\t%s = %s\n", c.cond, mv, c.val)
	}
	if def != "" {
		fmt.Fprintf(out, "\t\tdefault:\n\t\t\t%s = %s\n", mv, def)
	}
	fmt.Fprintf(out, "\t\t}\n")
	return nil
}

// lastMapIndex returns the index in mid of the last `@(` stage, or -1.
func lastMapIndex(mid []string) int {
	last := -1
	for i, st := range mid {
		if strings.HasPrefix(strings.TrimSpace(st), "@(") {
			last = i
		}
	}
	return last
}

func emitPipelineAssign(out *bytes.Buffer, vName string, declared map[string]bool, stages []string, retType string) error {
	srcList := strings.TrimSpace(stages[0])
	// `xs = xs | ?(...)`: the result must not overwrite xs while xs is being read -> compute into a temp first
	if declared[vName] && regexp.MustCompile(`(^|[^\w.])`+regexp.QuoteMeta(vName)+`($|[^\w])`).MatchString(srcList) {
		selfPipeSeq++
		tmp := fmt.Sprintf("_pself%d", selfPipeSeq)
		if err := emitPipelineAssign(out, tmp, declared, stages, retType); err != nil {
			return err
		}
		fmt.Fprintf(out, "\t%s = %s\n", vName, tmp)
		return nil
	}
	terminal := strings.TrimSpace(stages[len(stages)-1])
	mid := stages[1 : len(stages)-1]

	// `x := xs | ?(...) | first` -> first matching element (zero value if none)
	if terminal == "first" {
		selfPipeSeq++
		tmp := fmt.Sprintf("_pfirst%d", selfPipeSeq)
		if err := emitPipelineAssign(out, tmp, declared, append(append([]string{}, stages[:len(stages)-1]...), "collect"), retType); err != nil {
			return err
		}
		op := ":="
		if declared[vName] {
			op = "="
		}
		declared[vName] = true
		fmt.Fprintf(out, "\t%s %s _densFirst(%s)\n", vName, op, tmp)
		return nil
	}
	foldInit, foldFn, foldBang, isFold := parseFoldTerminal(terminal)
	sumOverride := ""
	if isFold {
		terminal = "fold"
	} else if terminal == "sum(i)" {
		terminal = "sum"
		sumOverride = "int"
	} else if terminal == "sum(f)" {
		terminal = "sum"
		sumOverride = "float64"
	} else if terminal == "sum(i64)" || terminal == "sum(m)" {
		terminal = "sum"
		sumOverride = "int64"
	}

	isAgg := terminal == "sum" || terminal == "count" || terminal == "collect" || terminal == "fold"
	if !isAgg {
		mid = stages[1:]
		terminal = "collect"
	}
	if terminal == "collect" && currentSliceVars != nil {
		currentSliceVars[vName] = true
	}

	assignOp := ":="
	if declared[vName] {
		assignOp = "="
	} else {
		declared[vName] = true
	}

	switch terminal {
	case "sum":
		accT := sumOverride
		if accT == "" {
			accT = inferSumType(mid, "float64")
		}
		if assignOp == ":=" {
			fmt.Fprintf(out, "\tvar %s %s\n", vName, accT)
		} else {
			fmt.Fprintf(out, "\t%s = 0\n", vName)
		}
	case "count":
		fmt.Fprintf(out, "\t%s %s 0\n", vName, assignOp)
	case "fold":
		fmt.Fprintf(out, "\t%s %s %s\n", vName, assignOp, foldInit)
	case "collect":
		if li := lastMapIndex(mid); li >= 0 {
			st := strings.TrimSpace(mid[li])
			et := inferMapType(st[2 : len(st)-1])
			if et == "" {
				return fmt.Errorf("cannot infer the element type of %s; add a cast, e.g. @(string(...)) or @(float64(...))", st)
			}
			fmt.Fprintf(out, "\t%s %s make([]%s, 0, len(%s))\n", vName, assignOp, et, srcList)
		} else {
			fmt.Fprintf(out, "\t%s %s %s[:0:0]\n", vName, assignOp, srcList)
		}
	}
	mapTypeHint := ""
	if terminal == "sum" {
		mapTypeHint = sumOverride
		if mapTypeHint == "" {
			mapTypeHint = inferSumType(mid, "float64")
		}
	}
	if terminal == "collect" {
		if li := lastMapIndex(mid); li >= 0 {
			st := strings.TrimSpace(mid[li])
			mapTypeHint = inferMapType(st[2 : len(st)-1])
		}
	}

	fmt.Fprintf(out, "\tfor _, _it := range %s {\n", srcList)
	if len(mid) == 0 {
		fmt.Fprintf(out, "\t\t_ = _it\n")
	}
	curVal := "_it"
	mapIdx := 0
	lastMap := lastMapIndex(mid)
	for i, st := range mid {
		st = strings.TrimSpace(st)
		if err := checkNestedPipeline(st); err != nil {
			return err
		}
		if strings.HasPrefix(st, "?(") && strings.HasSuffix(st, ")") {
			cond := rewriteDotFields(st[2:len(st)-1], curVal)
			fmt.Fprintf(out, "\t\tif !(%s) {\n\t\t\tcontinue\n\t\t}\n", cond)
		} else if strings.HasPrefix(st, "@(") && strings.HasSuffix(st, ")") {
			mv := fmt.Sprintf("_mv%d", mapIdx)
			mapIdx++
			hint := ""
			if i == lastMap {
				hint = mapTypeHint
			}
			if err := emitMapStage(out, st[2:len(st)-1], curVal, mv, hint); err != nil {
				return err
			}
			curVal = mv
		}
	}
	switch terminal {
	case "sum":
		fmt.Fprintf(out, "\t\t%s += %s\n\t}\n", vName, curVal)
	case "count":
		fmt.Fprintf(out, "\t\t%s++\n\t}\n", vName)
	case "collect":
		fmt.Fprintf(out, "\t\t%s = append(%s, %s)\n\t}\n", vName, vName, curVal)
	case "fold":
		if foldBang {
			fmt.Fprintf(out, "\t\tvar _ferr error\n\t\t%s, _ferr = %s(%s, %s)\n\t\tif _ferr != nil {\n", vName, foldFn, vName, curVal)
			emitErrReturn(out, "_ferr", retType)
			fmt.Fprintf(out, "\t\t}\n\t}\n")
		} else {
			fmt.Fprintf(out, "\t\t%s = %s(%s, %s)\n\t}\n", vName, foldFn, vName, curVal)
		}
	}
	return nil
}

func emitPipeline(out *bytes.Buffer, stages []string, retType string, hasErr bool) error {
	srcList := strings.TrimSpace(stages[0])
	terminal := strings.TrimSpace(stages[len(stages)-1])
	mid := stages[1 : len(stages)-1]

	foldInit, foldFn, foldBang, isFold := parseFoldTerminal(terminal)
	if isFold {
		terminal = "fold"
	} else if terminal == "sum(i)" || terminal == "sum(f)" || terminal == "sum(i64)" || terminal == "sum(m)" {
		terminal = "sum"
	}
	isAgg := terminal == "sum" || terminal == "count" || terminal == "collect" || terminal == "first" || terminal == "fold"
	if !isAgg {
		mid = stages[1:]
		terminal = "collect"
	}

	switch terminal {
	case "sum":
		accT := retType
		if accT == "" {
			accT = inferSumType(mid, "float64")
		}
		fmt.Fprintf(out, "\tvar _acc %s\n", accT)
	case "count":
		fmt.Fprintf(out, "\t_cnt := 0\n")
	case "fold":
		fmt.Fprintf(out, "\t_acc := %s\n", foldInit)
	case "collect":
		elemT := strings.TrimPrefix(retType, "[]")
		if elemT == "" {
			elemT = "any"
		}
		fmt.Fprintf(out, "\t_out := make([]%s, 0, len(%s))\n", elemT, srcList)
	}
	mapTypeHint := ""
	switch terminal {
	case "sum":
		mapTypeHint = retType
		if mapTypeHint == "" {
			mapTypeHint = inferSumType(mid, "float64")
		}
	case "collect":
		mapTypeHint = strings.TrimPrefix(retType, "[]")
	case "first":
		mapTypeHint = retType
	}

	fmt.Fprintf(out, "\tfor _, _it := range %s {\n", srcList)
	if len(mid) == 0 {
		fmt.Fprintf(out, "\t\t_ = _it\n")
	}
	curVal := "_it"
	mapIdx := 0
	lastMap := lastMapIndex(mid)
	for i, st := range mid {
		st = strings.TrimSpace(st)
		if err := checkNestedPipeline(st); err != nil {
			return err
		}
		if strings.HasPrefix(st, "?(") && strings.HasSuffix(st, ")") {
			cond := rewriteDotFields(st[2:len(st)-1], curVal)
			fmt.Fprintf(out, "\t\tif !(%s) {\n\t\t\tcontinue\n\t\t}\n", cond)
		} else if strings.HasPrefix(st, "@(") && strings.HasSuffix(st, ")") {
			mv := fmt.Sprintf("_mv%d", mapIdx)
			mapIdx++
			hint := ""
			if i == lastMap {
				hint = mapTypeHint
			}
			if err := emitMapStage(out, st[2:len(st)-1], curVal, mv, hint); err != nil {
				return err
			}
			curVal = mv
		}
	}
	switch terminal {
	case "sum":
		fmt.Fprintf(out, "\t\t_acc += %s\n\t}\n", curVal)
		emitReturn(out, "_acc", retType, hasErr)
	case "count":
		fmt.Fprintf(out, "\t\t_cnt++\n\t}\n")
		emitReturn(out, "_cnt", retType, hasErr)
	case "fold":
		if foldBang {
			fmt.Fprintf(out, "\t\tvar _ferr error\n\t\t_acc, _ferr = %s(_acc, %s)\n\t\tif _ferr != nil {\n", foldFn, curVal)
			emitErrReturn(out, "_ferr", retType)
			fmt.Fprintf(out, "\t\t}\n\t}\n")
		} else {
			fmt.Fprintf(out, "\t\t_acc = %s(_acc, %s)\n\t}\n", foldFn, curVal)
		}
		emitReturn(out, "_acc", retType, hasErr)
	case "first":
		fmt.Fprintf(out, "\t\t")
		emitReturn(out, curVal, retType, hasErr)
		fmt.Fprintf(out, "\t}\n")
		emitReturn(out, zeroVal(retType), retType, hasErr)
	case "collect":
		fmt.Fprintf(out, "\t\t_out = append(_out, %s)\n\t}\n", curVal)
		emitReturn(out, "_out", retType, hasErr)
	}
	return nil
}

func emitParPool(out *bytes.Buffer, workersStr, listVar, stageSpec, retType string, hasErr bool, imports map[string]string) error {
	addImportIfMissing(imports, "sync")

	retries := 1
	backoff := "0ms"
	if rm := reRetry.FindStringSubmatch(stageSpec); rm != nil {
		retries, _ = strconv.Atoi(rm[1])
		backoff = strings.TrimSpace(rm[2])
		stageSpec = strings.TrimSpace(reRetry.ReplaceAllString(stageSpec, ""))
	}
	timeoutStr := ""
	if tm := reTimeout.FindStringSubmatch(stageSpec); tm != nil {
		timeoutStr = strings.TrimSpace(tm[1])
		stageSpec = strings.TrimSpace(reTimeout.ReplaceAllString(stageSpec, ""))
	}
	if timeoutStr != "" {
		addImportIfMissing(imports, "context")
		addImportIfMissing(imports, "time")
	} else if retries > 1 {
		addImportIfMissing(imports, "time")
	}
	bang := strings.HasSuffix(stageSpec, "!")
	fnName := strings.TrimSpace(strings.TrimSuffix(stageSpec, "!"))
	elemT := strings.TrimPrefix(retType, "[]")
	if elemT == "" {
		elemT = "string"
	}

	fmt.Fprintf(out, "\t_results := make([]%s, len(%s))\n", elemT, listVar)
	fmt.Fprintf(out, "\t_jobs := make(chan int, len(%s))\n", listVar)
	fmt.Fprintf(out, "\tfor _i := range %s {\n\t\t_jobs <- _i\n\t}\n\tclose(_jobs)\n", listVar)
	fmt.Fprintf(out, "\tvar _wg sync.WaitGroup\n\tvar _mu sync.Mutex\n\tvar _firstErr error\n")
	fmt.Fprintf(out, "\t_workers := %s\n\tif _workers < 1 {\n\t\t_workers = 1\n\t}\n\tif _workers > len(%s) && len(%s) > 0 {\n\t\t_workers = len(%s)\n\t}\n", workersStr, listVar, listVar, listVar)
	if retries > 1 {
		fmt.Fprintf(out, "\t_backoff, _ := time.ParseDuration(%q)\n", backoff)
	}
	if timeoutStr != "" {
		fmt.Fprintf(out, "\t_timeout, _ := time.ParseDuration(%q)\n", timeoutStr)
	}
	fmt.Fprintf(out, "\tfor _w := 0; _w < _workers; _w++ {\n\t\t_wg.Add(1)\n\t\tgo func() {\n\t\t\tdefer _wg.Done()\n\t\t\tfor _idx := range _jobs {\n\t\t\t\t_item := %s[_idx]\n", listVar)
	fmt.Fprintf(out, "\t\t\t\tvar _val %s\n\t\t\t\tvar _err error\n", elemT)
	fmt.Fprintf(out, "\t\t\t\tfor _att := 0; _att < %d; _att++ {\n", retries)
	if timeoutStr != "" {
		fmt.Fprintf(out, "\t\t\t\t\t_ctx, _cancel := context.WithTimeout(context.Background(), _timeout)\n")
		if bang {
			fmt.Fprintf(out, "\t\t\t\t\t_val, _err = %s(_ctx, _item)\n", fnName)
		} else {
			fmt.Fprintf(out, "\t\t\t\t\t_val = %s(_ctx, _item)\n", fnName)
		}
		fmt.Fprintf(out, "\t\t\t\t\t_cancel()\n")
	} else {
		if bang {
			fmt.Fprintf(out, "\t\t\t\t\t_val, _err = %s(_item)\n", fnName)
		} else {
			fmt.Fprintf(out, "\t\t\t\t\t_val = %s(_item)\n", fnName)
		}
	}
	fmt.Fprintf(out, "\t\t\t\t\tif _err == nil {\n\t\t\t\t\t\tbreak\n\t\t\t\t\t}\n")
	if retries > 1 {
		fmt.Fprintf(out, "\t\t\t\t\tif _att+1 < %d {\n\t\t\t\t\t\ttime.Sleep(_backoff)\n\t\t\t\t\t}\n", retries)
	}
	fmt.Fprintf(out, "\t\t\t\t}\n")
	fmt.Fprintf(out, "\t\t\t\t_mu.Lock()\n\t\t\t\tif _err != nil && _firstErr == nil {\n\t\t\t\t\t_firstErr = _err\n\t\t\t\t} else if _err == nil {\n\t\t\t\t\t_results[_idx] = _val\n\t\t\t\t}\n\t\t\t\t_mu.Unlock()\n\t\t\t}\n\t\t}()\n\t}\n\t_wg.Wait()\n")
	if hasErr {
		fmt.Fprintf(out, "\tif _firstErr != nil {\n\t\treturn nil, _firstErr\n\t}\n\treturn _results, nil\n")
	} else {
		fmt.Fprintf(out, "\t_ = _firstErr\n\treturn _results\n")
	}
	return nil
}

func emitResilientCall(out *bytes.Buffer, targetVar, spec string, doReturn bool, retType string, hasErr bool, imports map[string]string) error {
	retries := 1
	backoff := "0ms"
	if rm := reRetry.FindStringSubmatch(spec); rm != nil {
		retries, _ = strconv.Atoi(rm[1])
		backoff = strings.TrimSpace(rm[2])
		spec = strings.TrimSpace(reRetry.ReplaceAllString(spec, ""))
	}
	timeoutStr := ""
	if tm := reTimeout.FindStringSubmatch(spec); tm != nil {
		timeoutStr = strings.TrimSpace(tm[1])
		spec = strings.TrimSpace(reTimeout.ReplaceAllString(spec, ""))
	}
	if timeoutStr != "" {
		addImportIfMissing(imports, "context")
		addImportIfMissing(imports, "time")
	} else if retries > 1 {
		addImportIfMissing(imports, "time")
	}
	callExpr := strings.TrimSpace(strings.TrimSuffix(spec, "!"))
	if timeoutStr != "" && strings.Contains(callExpr, "(") {
		// Inject _ctx as first arg if timeout is used
		idx := strings.Index(callExpr, "(")
		after := strings.TrimSpace(callExpr[idx+1:])
		if strings.HasPrefix(after, ")") {
			callExpr = callExpr[:idx+1] + "_ctx" + after
		} else {
			callExpr = callExpr[:idx+1] + "_ctx, " + after
		}
	}
	fmt.Fprintf(out, "\tvar %s %s\n\tvar _rerr error\n", targetVar, retType)
	if retries > 1 {
		fmt.Fprintf(out, "\t_rbackoff, _ := time.ParseDuration(%q)\n", backoff)
	}
	if timeoutStr != "" {
		fmt.Fprintf(out, "\t_rtimeout, _ := time.ParseDuration(%q)\n", timeoutStr)
	}
	fmt.Fprintf(out, "\tfor _att := 0; _att < %d; _att++ {\n", retries)
	if timeoutStr != "" {
		fmt.Fprintf(out, "\t\t_ctx, _cancel := context.WithTimeout(context.Background(), _rtimeout)\n")
	}
	fmt.Fprintf(out, "\t\t%s, _rerr = %s\n", targetVar, callExpr)
	if timeoutStr != "" {
		fmt.Fprintf(out, "\t\t_cancel()\n")
	}
	fmt.Fprintf(out, "\t\tif _rerr == nil {\n\t\t\tbreak\n\t\t}\n")
	if retries > 1 {
		fmt.Fprintf(out, "\t\tif _att+1 < %d {\n\t\t\ttime.Sleep(_rbackoff)\n\t\t}\n", retries)
	}
	fmt.Fprintf(out, "\t}\n\tif _rerr != nil {\n")
	emitErrReturn(out, "_rerr", retType)
	fmt.Fprintf(out, "\t}\n")
	if doReturn {
		emitReturn(out, targetVar, retType, hasErr)
	}
	return nil
}

func findOpOutsideStrings(s, op string) int {
	inDbl, inRaw, esc := false, false, false
	for i := 0; i <= len(s)-len(op); i++ {
		ch := s[i]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' && inDbl {
			esc = true
			continue
		}
		if !inRaw && ch == '"' {
			inDbl = !inDbl
			continue
		}
		if !inDbl && ch == '`' {
			inRaw = !inRaw
			continue
		}
		if !inDbl && !inRaw && s[i:i+len(op)] == op {
			return i
		}
	}
	return -1
}

// usesPkgPrefix reports whether code references package prefix ("rsa.") as a whole word, not as the tail of a longer name.
func usesPkgPrefix(code, prefix string) bool {
	for i := strings.Index(code, prefix); i >= 0; {
		if i == 0 || !(isWordByte(code[i-1]) || code[i-1] == '.') {
			return true
		}
		j := strings.Index(code[i+1:], prefix)
		if j < 0 {
			return false
		}
		i += 1 + j
	}
	return false
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func emitTests(f *parser.File) (string, error) {
	var body bytes.Buffer
	testImps := map[string]bool{"testing": true}
	autoPkg := map[string]string{
		"http.":     "net/http",
		"httptest.": "net/http/httptest",
		"strings.":  "strings",
		"context.":  "context",
		"fmt.":      "fmt",
		"time.":     "time",
		"math.":     "math",
		"errors.":   "errors",
		"os.":       "os",
		"json.":     "encoding/json",
		"filepath.": "path/filepath",
		"strconv.":  "strconv",
		"sort.":     "sort",
		"bytes.":    "bytes",
		"regexp.":   "regexp",
		"sync.":     "sync",
		"atomic.":   "sync/atomic",
		"unicode.":  "unicode",
		"url.":      "net/url",
		"base64.":   "encoding/base64",
		"sha256.":   "crypto/sha256",
		"hex.":      "encoding/hex",
		"slices.":   "slices",
	}
	// packages the file imports explicitly (`I crypto/rsa`) are available to its tests too, when a test uses them
	explicitPkg := map[string]string{}
	for _, imp := range f.Imports {
		if imp.Alias == "_" {
			continue
		}
		name := imp.Alias
		if name == "" {
			name = imp.Path[strings.LastIndex(imp.Path, "/")+1:]
		}
		explicitPkg[name+"."] = imp.Path
	}
	for _, ts := range f.Tests {
		emitLineDirFile(&body, ts.SourceFile, ts.StartLine)
		fmt.Fprintf(&body, "func Test%s(t *testing.T) {\n", pascal(ts.Name))
		for _, c := range ts.Cases {
			ln := strings.TrimSpace(c.Text)
			if ln != "" {
				emitLineDirFile(&body, ts.SourceFile, c.Line)
			}
			lnCode := stripStringLits(ln)
			for prefix, pkg := range explicitPkg {
				if usesPkgPrefix(lnCode, prefix) {
					testImps[pkg] = true
				}
			}
			for prefix, pkg := range autoPkg {
				if _, explicit := explicitPkg[prefix]; !explicit && usesPkgPrefix(lnCode, prefix) {
					testImps[pkg] = true
				}
			}
			switch {
			case strings.HasSuffix(ln, "!err"):
				expr := strings.TrimSpace(strings.TrimSuffix(ln, "!err"))
				fmt.Fprintf(&body, "\t{\n\t\t_err := %s\n\t\tif _err == nil {\n\t\t\tt.Fatalf(\"expected error for %s, got nil\")\n\t\t}\n\t}\n", expr, testMsg(expr))
			case strings.HasSuffix(ln, "!ok"):
				expr := strings.TrimSpace(strings.TrimSuffix(ln, "!ok"))
				fmt.Fprintf(&body, "\t{\n\t\t_err := %s\n\t\tif _err != nil {\n\t\t\tt.Fatalf(\"expected nil error for %s, got %%v\", _err)\n\t\t}\n\t}\n", expr, testMsg(expr))
			case findOpOutsideStrings(ln, "==") > 0 && isAutoAssertLine(ln):
				idx := findOpOutsideStrings(ln, "==")
				lhs, rhs := strings.TrimSpace(ln[:idx]), strings.TrimSpace(ln[idx+2:])
				fmt.Fprintf(&body, "\t{\n\t\t_got := %s\n\t\tif _got != %s {\n\t\t\tt.Fatalf(\"%s: got %%v, want %%v\", _got, %s)\n\t\t}\n\t}\n",
					lhs, rhs, testMsg(lhs), rhs)
			case findOpOutsideStrings(ln, "!=") > 0 && isAutoAssertLine(ln):
				idx := findOpOutsideStrings(ln, "!=")
				lhs, rhs := strings.TrimSpace(ln[:idx]), strings.TrimSpace(ln[idx+2:])
				fmt.Fprintf(&body, "\t{\n\t\t_got := %s\n\t\tif _got == %s {\n\t\t\tt.Fatalf(\"%s: expected != %%v\", %s)\n\t\t}\n\t}\n",
					lhs, rhs, testMsg(lhs), rhs)
			default:
				fmt.Fprintf(&body, "\t%s\n", ln)
			}
		}
		fmt.Fprintf(&body, "}\n\n")
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by Dens Transpiler from %s. DO NOT EDIT.\n", f.FileName)
	fmt.Fprintf(&buf, "package %s\n\nimport (\n", f.Module)
	impKeys := make([]string, 0, len(testImps))
	for k := range testImps {
		impKeys = append(impKeys, k)
	}
	sort.Strings(impKeys)
	for _, k := range impKeys {
		fmt.Fprintf(&buf, "\t%q\n", k)
	}
	fmt.Fprintf(&buf, ")\n\n")
	buf.Write(body.Bytes())
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return "", fmt.Errorf("gofmt error on generated test: %w\n--- RAW GO ---\n%s", err, buf.String())
	}
	return string(formatted), nil
}

// balancedCall reports whether e is a single call `name(...)` (the first '(' closes at the end).
func balancedCall(e string) bool {
	open := strings.IndexByte(e, '(')
	if open < 0 || !strings.HasSuffix(e, ")") {
		return false
	}
	depth, inStr := 0, byte(0)
	for i := open; i < len(e); i++ {
		c := e[i]
		if inStr != 0 {
			if c == '\\' {
				i++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(e)-1 {
				return false
			}
		}
	}
	return depth == 0
}

// reErrCall lists common Go calls that return (T, error); `x := call ?? def` uses def when the call fails.
var reErrCall = regexp.MustCompile(`^(strconv\.(Atoi|Parse\w+|Unquote)|json\.\w+|os\.(ReadFile|Open\w*|Create\w*|Stat|Lstat|ReadDir|Hostname|Getwd|Executable)|time\.(Parse\w*|LoadLocation)|url\.(Parse\w*|\w*Unescape)|regexp\.Compile\w*|hex\.DecodeString|base64\.\w+\.DecodeString|io\.ReadAll|http\.(Get|Post\w*|NewRequest\w*))\(`)

// reSingleCall lists common single-value Go calls: `x := call ?? def` uses def when the result is the zero value.
var reSingleCall = regexp.MustCompile(`^(os\.Getenv|strings\.\w+|J\.\w+|fmt\.Sprint\w*|strconv\.(Itoa|Format\w+|Quote\w*)|filepath\.(Base|Dir|Ext|Join|Clean)|path\.\w+|url\.\w*Escape|unicode\.\w+|math\.\w+|slices\.(Max|Min|Index\w*)|maps\.\w+|time\.Now)\(`)

// fallbackOnError decides the meaning of `a ?? b`:
//   - a is a call returning (T, error)  -> b when the call fails (Dens F with ->?T, known Go calls, methods on values);
//   - anything else (variable, index, field, single-value call like os.Getenv) -> b when a is the zero value.
func fallbackOnError(expr string) bool {
	e := strings.TrimSpace(expr)
	if !strings.HasSuffix(e, ")") || !balancedCall(e) {
		return false // identifiers, m[k], a.b, literals
	}
	if m := reCallName.FindStringSubmatch(e); m != nil && !strings.Contains(m[1], ".") {
		if currentFuncSet != nil {
			if fd := currentFuncSet[m[1]]; fd != nil {
				_, he := goType(fd.Return)
				return he
			}
		}
		return true // unknown local function: keep the historical (error) meaning
	}
	if reErrCall.MatchString(e) {
		return true
	}
	if reSingleCall.MatchString(e) {
		return false // single-value calls: os.Getenv, strings.TrimSpace, J.str, fmt.Sprint...
	}
	return true // method calls on values (db.Exec, rows.Scan...) usually return an error
}

var (
	reTerminalCmp = regexp.MustCompile(`^\s*(count|first|collect|sum(?:\((?:i|f|i64|m)\))?)\s*((?:==|!=|<=|>=|<|>).*)$`)
	reStmtHead    = regexp.MustCompile(`^(FAIL\s+|R\s+|[A-Za-z_][\w.]*\s*:?=\s*)?(.*)$`)
)

// hoistPipelines lets a pipeline be used as an expression. It returns the statement with every embedded
// pipeline replaced by a temp variable, plus the assignments that compute them (emitted first):
//
//	FAIL (users | ?(.name == n) | count) > 0 409 "name: taken"   -> _pipe1 := users | ?(...) | count
//	FAIL users | ?(.name == n) | count > 0 409 "name: taken"     (same, unparenthesized at the start)
//	R J.obj("items", (xs | @(view(.))))
func hoistPipelines(t string, next func() string) (string, []string) {
	trim := strings.TrimSpace(t)
	if (!strings.Contains(trim, "|") && !strings.Contains(trim, "??")) || strings.HasPrefix(trim, "//") {
		return t, nil
	}
	var pre []string
	// 1) unparenthesized pipeline compared right after its terminal: `<head> src | stages | count > 0 ...`
	if parts := lexer.SplitTopLevel(trim, '|'); len(parts) >= 3 {
		last := parts[len(parts)-1]
		if m := reTerminalCmp.FindStringSubmatch(last); m != nil && isPipelineStages(append(append([]string{}, parts[:len(parts)-1]...), m[1])) {
			h := reStmtHead.FindStringSubmatch(parts[0])
			head, src := h[1], strings.TrimSpace(h[2])
			// a bare pipeline assignment (`n := xs | ... | count`) has no comparison: not this case
			name := next()
			stages := append([]string{src}, parts[1:len(parts)-1]...)
			pre = append(pre, name+" := "+strings.Join(stages, " | ")+" | "+m[1])
			trim = head + name + " " + strings.TrimSpace(m[2])
		}
	}
	// 2) parenthesized pipelines and pipeline call arguments anywhere in the statement
	out := hoistGroups(trim, next, &pre)
	if len(pre) == 0 {
		return t, nil
	}
	return out, pre
}

// hoistGroups replaces `(pipeline)` groups, pipeline arguments of calls `f(a, xs | count)` and pipeline values of
// composite literals `map[string]any{"items": xs | @(f(.))}` with temp vars.
func hoistGroups(s string, next func() string, pre *[]string) string {
	var sb strings.Builder
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			sb.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				sb.WriteByte(s[i])
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '"' || c == '`' || c == '\'' {
			inStr = c
			sb.WriteByte(c)
			continue
		}
		if c == '{' && i > 0 && (isIdentByte(s[i-1])) {
			if j := matchBrace(s, i); j > 0 {
				elems := lexer.SplitTopLevel(s[i+1:j], ',')
				for k, el := range elems {
					key, val := "", el
					if ci := topLevelColon(el); ci >= 0 {
						key, val = el[:ci+1], el[ci+1:]
					}
					if st := lexer.SplitTopLevel(strings.TrimSpace(val), '|'); isPipelineStages(st) {
						name := next()
						*pre = append(*pre, name+" := "+strings.TrimSpace(val))
						elems[k] = key + " " + name
					} else {
						elems[k] = key + hoistGroups(val, next, pre)
					}
				}
				sb.WriteString("{" + strings.Join(elems, ",") + "}")
				i = j
				continue
			}
		}
		if c == '(' && (i == 0 || (s[i-1] != '?' && s[i-1] != '@')) {
			j := matchParen(s, i)
			if j < 0 {
				sb.WriteByte(c)
				continue
			}
			inner := s[i+1 : j]
			isCall := i > 0 && isIdentByte(s[i-1])
			if !isCall {
				if hasTopLevelOp(inner, "??") && !strings.Contains(inner, "=>") {
					name := next()
					*pre = append(*pre, name+" := "+hoistGroups(strings.TrimSpace(inner), next, pre))
					sb.WriteString(name)
					i = j
					continue
				}
				if st := lexer.SplitTopLevel(strings.TrimSpace(inner), '|'); isPipelineStages(st) {
					name := next()
					*pre = append(*pre, name+" := "+strings.TrimSpace(inner))
					sb.WriteString(name)
					i = j
					continue
				}
				sb.WriteString("(" + hoistGroups(inner, next, pre) + ")")
				i = j
				continue
			}
			args := lexer.SplitTopLevel(inner, ',')
			for k, a := range args {
				if hasTopLevelOp(a, "??") && !strings.Contains(a, "=>") {
					name := next()
					*pre = append(*pre, name+" := "+strings.TrimSpace(a))
					args[k] = " " + name
					if k == 0 {
						args[k] = name
					}
					continue
				}
				if st := lexer.SplitTopLevel(strings.TrimSpace(a), '|'); isPipelineStages(st) {
					name := next()
					*pre = append(*pre, name+" := "+strings.TrimSpace(a))
					args[k] = " " + name
					if k == 0 {
						args[k] = name
					}
				} else {
					args[k] = hoistGroups(a, next, pre)
				}
			}
			sb.WriteString("(" + strings.Join(args, ",") + ")")
			i = j
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c == ']' || c == ')' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// matchParen returns the index of the ')' closing the '(' at i (strings skipped), or -1.
func matchParen(s string, i int) int {
	depth, inStr := 0, byte(0)
	for k := i; k < len(s); k++ {
		c := s[k]
		if inStr != 0 {
			if c == '\\' {
				k++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return -1
}

// matchBrace returns the index of the '}' closing the '{' at i on the same line (strings skipped), or -1.
func matchBrace(s string, i int) int {
	depth, inStr := 0, byte(0)
	for k := i; k < len(s); k++ {
		c := s[k]
		if inStr != 0 {
			if c == '\\' {
				k++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return -1
}

// topLevelColon returns the index of the first ':' outside strings/brackets (key: value), or -1.
func topLevelColon(s string) int {
	depth, inStr := 0, byte(0)
	for k := 0; k < len(s); k++ {
		c := s[k]
		if inStr != 0 {
			if c == '\\' {
				k++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ':':
			if depth == 0 && (k+1 >= len(s) || s[k+1] != '=') {
				return k
			}
		}
	}
	return -1
}

// sliceFieldNames / scalarFieldNames record the (Pascal) field names of the module's T types,
// so `x.Tags += v` on a slice field becomes an append (unambiguous names only).
var sliceFieldNames, scalarFieldNames map[string]bool

func isSliceFieldRef(lhs string) bool {
	i := strings.LastIndex(lhs, ".")
	if i < 0 || strings.HasSuffix(lhs, "]") {
		return false
	}
	f := pascal(lhs[i+1:])
	return sliceFieldNames[f] && !scalarFieldNames[f]
}

// hasTopLevelOp reports whether op occurs in s outside strings and outside (), [], {}.
func hasTopLevelOp(s, op string) bool {
	depth, inStr := 0, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if c == '\\' {
				i++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		default:
			if depth == 0 && strings.HasPrefix(s[i:], op) {
				return true
			}
		}
	}
	return false
}

// checkNestedPipeline rejects a pipeline written inside a ?() or @() stage: its `.field`s would be
// ambiguous (outer or inner item). The fix is a helper F, e.g. `arts | ?(isFav(.id, u))`.
func checkNestedPipeline(stage string) error {
	if !(strings.HasPrefix(stage, "?(") || strings.HasPrefix(stage, "@(")) || !strings.Contains(stage[2:], "|") {
		return nil
	}
	inner := stage[2 : len(stage)-1]
	var pre []string
	n := 0
	hoistGroups(inner, func() string { n++; return fmt.Sprintf("_x%d", n) }, &pre)
	if st := lexer.SplitTopLevel(strings.TrimSpace(inner), '|'); len(pre) > 0 || isPipelineStages(st) {
		return fmt.Errorf("a pipeline inside the stage %s is not supported (its .fields would be ambiguous): compute it before the pipeline, or move it into a helper F and call that, e.g. ?(isFav(.id, u))", stage)
	}
	return nil
}

// knownCallTypes: result types of built-in calls usable as a map-stage value (`@(J.obj(...))`).
var knownCallTypes = map[string]string{
	"J.obj(": "map[string]any", "J.str(": "string", "J.strs(": "[]string", "J.encode(": "string", "X.str(": "string", "X.strs(": "[]string", "X.esc(": "string",
	"fmt.Sprintf(": "string", "fmt.Sprint(": "string", "strconv.Itoa(": "string", "strings.ToLower(": "string",
	"strings.ToUpper(": "string", "strings.TrimSpace(": "string", "strings.Join(": "string", "len(": "int",
}

// reOneLineAppend matches `if c { xs += v }` / `for ... { xs += v }` written on one line.
var reOneLineAppend = regexp.MustCompile(`^((?:if|for)\b[^{]*\{)\s*([A-Za-z_]\w*(?:\.[A-Za-z_]\w*)*)\s*\+=\s*([^{}]+?)\s*\}$`)
