package parser2

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNimStyleDiagnosticsPreTranspilation(t *testing.T) {
	src := `M main
T Todo(id:i, title:s, completed:b)
STORE Todo in db as "todos"
STORE Ghost in db as "ghosts"
HTTP POST /todos missingHandler

F badHelper(xs:[]Todo)->int {
	FAIL len(xs) == 0 422 "empty"
	items := ListTodo()!
	done := items | ?(.complted == true) | count
	R done
}
`
	mod := &Module{}
	diags := ParseFile("broken.dens", src, mod)
	diags = append(diags, Check(mod)...)

	var codes []string
	var formatted strings.Builder
	for _, d := range diags {
		codes = append(codes, d.Code)
		formatted.WriteString(d.Format())
	}
	t.Log("\n" + formatted.String())

	want := []string{"E004", "E005", "E001", "E002", "E003"}
	for _, w := range want {
		found := false
		for _, c := range codes {
			if c == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected diagnostic %s, got %v", w, codes)
		}
	}
}

func TestPrattNestedCoalesceAndPipelineInCallArg(t *testing.T) {
	// Two real blind-test bugs that broke regexes: nested ?? and pipeline inside function call args!
	src := `M main
T Item(id:i, price:i, active:b)

F calc(xs:[]Item, a:s, b:s)->?any {
	name := a ?? b ?? "fallback"
	total := fmt.Sprintf("%d", xs | ?(.active == true) | @(.price) | sum)
	FAIL name == "" 422 => "bad: " + total
	R total
}
`
	mod := &Module{}
	diags := ParseFile("pratt.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Error(d.Format())
		}
	}
	// Verify AST structure of nested `a ?? b ?? "fallback"` (right-associative)
	fn := mod.Funcs[0]
	asgn, ok := fn.Body[0].(*AssignStmt)
	if !ok {
		t.Fatalf("expected AssignStmt, got %T", fn.Body[0])
	}
	c1, ok := asgn.Right[0].(*CoalesceExpr)
	if !ok {
		t.Fatalf("expected CoalesceExpr, got %T", asgn.Right[0])
	}
	if _, ok := c1.Right.(*CoalesceExpr); !ok {
		t.Fatalf("expected right-associative nested CoalesceExpr, got %T", c1.Right)
	}
}

func TestRealExamplesZeroFalsePositives(t *testing.T) {
	examples := []string{
		filepath.Join("..", "..", "examples", "todobackend"),
		filepath.Join("..", "..", "examples", "petstore"),
		filepath.Join("..", "..", "examples", "order_fulfillment"),
		filepath.Join("..", "..", "examples", "google_login"),
		filepath.Join("..", "..", "examples", "realworld"),
		filepath.Join("..", "..", "examples", "s3_server"),
	}
	for _, dir := range examples {
		if _, err := os.Stat(dir); err != nil {
			t.Skipf("skipping %s: %v", dir, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		mod := &Module{}
		var diags []Diagnostic
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
				raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				diags = append(diags, ParseFile(e.Name(), string(raw), mod)...)
			}
		}
		diags = append(diags, Check(mod)...)
		if len(diags) != 0 {
			for _, d := range diags {
				t.Errorf("%s:\n%s", filepath.Base(dir), d.Format())
			}
		} else {
			t.Logf("OK %s: %d types, %d stores, %d routes, %d funcs — 0 errors",
				filepath.Base(dir), len(mod.Types), len(mod.Stores), len(mod.Routes), len(mod.Funcs))
		}
	}
}

func TestPhase2ChecksAndASTGoEmitter(t *testing.T) {
	// 1. Verify E014 (TX in non-error func + unknown db) and E015 (direct struct field typo x.Titl)
	bad := `M main
T Todo(id:i, title:s)
F oops(td:Todo)->s {
	TX in ghostDB {
		R td.Titl
	}
	R td.Title
}
`
	mBad := &Module{}
	diags := ParseFile("oops.dens", bad, mBad)
	diags = append(diags, Check(mBad)...)
	var codes []string
	var buf strings.Builder
	for _, d := range diags {
		codes = append(codes, d.Code)
		buf.WriteString(d.Format())
	}
	t.Log("\n" + buf.String())
	for _, want := range []string{"E014", "E015"} {
		found := false
		for _, c := range codes {
			if c == want {
				found = true
			}
		}
		if !found {
			t.Errorf("expected %s, got %v", want, codes)
		}
	}

	// 2. Verify AST-driven Go emitter on nested ??, pipeline inside call arg, inferred slice +=, FAIL => expr, R cond => val
	good := `M main
T Item(id:i, price:i, active:b)
STORE Item in db as "items"

F summarize(a:s, b:s, extra:Item)->?any {
	items := ListItem()!
	items += extra
	label := a ?? b ?? "default"
	msg := fmt.Sprintf("%s=%d", label, items | ?(.active == true) | @(.price) | sum)
	FAIL msg == "" 422 => "bad: " + label
	R label == "skip" => "skipped"
	R msg
}
`
	mGood := &Module{}
	gDiags := ParseFile("good.dens", good, mGood)
	gDiags = append(gDiags, Check(mGood)...)
	if len(gDiags) != 0 {
		for _, d := range gDiags {
			t.Fatal(d.Format())
		}
	}
	emitted, err := EmitFuncGo(mGood.Funcs[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n--- EMITTED GO (AST-DRIVEN, ZERO REGEX) ---\n" + emitted)

	// Parse emitted Go with Go's own stdlib go/parser to guarantee 100% valid Go syntax!
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "emitted.go", "package main\n"+emitted, 0); err != nil {
		t.Fatalf("go/parser rejected emitted Go: %v\n%s", err, emitted)
	}
	if !strings.Contains(emitted, "items = append(items, extra)") {
		t.Errorf("expected inferred slice append `items = append(items, extra)`, got:\n%s", emitted)
	}
}

func TestPhase2bFoldMatchTXAndTodobackendEmit(t *testing.T) {
	// 1. Typed @(.title) -> []string, fold with lambda, MatchExpr `? ... | _ => ...`, and `TX in db { ... }`
	src := `M main
T Item(id:i, title:s, price:i)
VAR db:*sql.DB
STORE Item in db as "items"

F report(xs:[]Item)->?any {
	titles := xs | @(.title)
	total := xs | fold(0, (acc, x) => acc + x.Price)
	tier := ? total > 100 => "high" | total > 50 => "mid" | _ => "low"
	TX in db {
		SaveItemTx(tx, Item{Title: tier, Price: total})!
	}
	R titles
}
`
	mod := &Module{}
	diags := ParseFile("phase2b.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Fatal(d.Format())
		}
	}
	emitted, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n--- PHASE 2B EMITTED GO ---\n" + emitted)
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "p2b.go", "package main\n"+emitted, 0); err != nil {
		t.Fatalf("go/parser rejected Phase 2b Go: %v\n%s", err, emitted)
	}
	if !strings.Contains(emitted, "[]string") {
		t.Errorf("expected inferred []string for @(.title), got:\n%s", emitted)
	}
	if !strings.Contains(emitted, "db.Begin()") || !strings.Contains(emitted, "tx.Commit()") {
		t.Errorf("expected TX begin/commit block, got:\n%s", emitted)
	}

	// 2. Real end-to-end test: emit ALL functions of examples/todobackend and validate with go/parser!
	todoDir := filepath.Join("..", "..", "examples", "todobackend")
	if _, err := os.Stat(todoDir); err != nil {
		t.Skipf("skipping todobackend: %v", err)
	}
	entries, _ := os.ReadDir(todoDir)
	tMod := &Module{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
			raw, _ := os.ReadFile(filepath.Join(todoDir, e.Name()))
			if ds := ParseFile(e.Name(), string(raw), tMod); len(ds) != 0 {
				t.Fatalf("parse errors on %s: %v", e.Name(), ds)
			}
		}
	}
	if ds := Check(tMod); len(ds) != 0 {
		for _, d := range ds {
			t.Fatalf("check error: %s", d.Format())
		}
	}
	var allGo strings.Builder
	allGo.WriteString("package main\n")
	for _, fn := range tMod.Funcs {
		g, err := EmitFuncGo(fn)
		if err != nil {
			t.Fatalf("EmitFuncGo(%s): %v", fn.Name, err)
		}
		allGo.WriteString(g)
		allGo.WriteByte('\n')
	}
	if _, err := parser.ParseFile(fset, "todobackend_v2.go", allGo.String(), 0); err != nil {
		t.Fatalf("go/parser rejected emitted todobackend: %v\n%s", err, allGo.String())
	}
	t.Logf("OK: all %d functions of real examples/todobackend emitted from AST and validated by go/parser!", len(tMod.Funcs))
}

func TestPhase2cEmitAllSixRealExamples(t *testing.T) {
	examples := []string{
		filepath.Join("..", "..", "examples", "todobackend"),
		filepath.Join("..", "..", "examples", "petstore"),
		filepath.Join("..", "..", "examples", "order_fulfillment"),
		filepath.Join("..", "..", "examples", "google_login"),
		filepath.Join("..", "..", "examples", "realworld"),
		filepath.Join("..", "..", "examples", "s3_server"),
	}
	fset := token.NewFileSet()
	for _, dir := range examples {
		if _, err := os.Stat(dir); err != nil {
			t.Skipf("skipping %s", dir)
		}
		entries, _ := os.ReadDir(dir)
		mod := &Module{}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
				raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
				if ds := ParseFile(e.Name(), string(raw), mod); len(ds) != 0 {
					t.Errorf("%s parse error: %v", e.Name(), ds[0].Format())
				}
			}
		}
		if ds := Check(mod); len(ds) != 0 {
			t.Errorf("%s check error: %s", filepath.Base(dir), ds[0].Format())
		}
		okCount, failCount := 0, 0
		for _, fn := range mod.Funcs {
			g, err := EmitFuncGo(fn)
			if err != nil {
				failCount++
				if failCount <= 3 {
					t.Errorf("[%s] EmitFuncGo(%s): %v", filepath.Base(dir), fn.Name, err)
				}
				continue
			}
			if _, err := parser.ParseFile(fset, fn.Name+".go", "package main\n"+g, 0); err != nil {
				failCount++
				if failCount <= 3 {
					t.Errorf("[%s] go/parser(%s): %v\n%s", filepath.Base(dir), fn.Name, err, g)
				}
				continue
			}
			okCount++
		}
		t.Logf("%s: %d/%d functions valid Go", filepath.Base(dir), okCount, len(mod.Funcs))
	}
}

func TestSwitchVariadicAndNestedCompLit(t *testing.T) {
	src := `M main
T Rule(label:s, keys:[]s)

F matchRules(w:s, extra:...string)->s {
	rules := []Rule{
		{Label: "A", Keys: []string{"x", "y"}},
		{Label: "B", Keys: extra},
	}
	switch w {
	case "1", "one":
		R rules[0].Label
	default:
		R pick(extra...)
	}
}
`
	mod := &Module{}
	diags := ParseFile("sv.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Fatal(d.Format())
		}
	}
	emitted, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "sv.go", "package main\n"+emitted, 0); err != nil {
		t.Fatalf("go/parser failed: %v\n%s", err, emitted)
	}
	if !strings.Contains(emitted, "extra ...string") || !strings.Contains(emitted, "pick(extra...)") || !strings.Contains(emitted, `case "1", "one":`) {
		t.Errorf("unexpected emitted Go:\n%s", emitted)
	}
}

func TestDataRaceErrorE016AndAllowRacesOptOut(t *testing.T) {
	// 1. Default strict mode: unguarded module VAR mutation in HTTP handler -> blocking error[E016]
	unsafeSrc := `M main
VAR hits:i = 0
VAR cache:map[string]string = map[string]string{}
HTTP POST /hit incHits
HTTP POST /safe safeInc [lock]

F incHits(ctx:ReqCtx)->?any {
	hits += 1
	cache["last"] = ctx.Path
	R hits
}

F safeInc(ctx:ReqCtx)->?any {
	hits += 1
	R hits
}
`
	m1 := &Module{}
	d1 := ParseFile("race.dens", unsafeSrc, m1)
	d1 = append(d1, Check(m1)...)
	e016 := 0
	for _, d := range d1 {
		t.Log("\n" + d.Format())
		if d.Code == "E016" && d.Level == "error" {
			e016++
		}
	}
	if e016 != 2 {
		t.Fatalf("expected 2 blocking E016 errors on incHits (and 0 on safeInc [lock]), got %d", e016)
	}

	// 2. With --allow-races (AllowRaces=true): downgraded to warning[E016]
	mWarn := &Module{AllowRaces: true}
	dWarn := ParseFile("race.dens", unsafeSrc, mWarn)
	dWarn = append(dWarn, Check(mWarn)...)
	wCount := 0
	for _, d := range dWarn {
		if d.Code == "E016" && d.Level == "warning" {
			wCount++
		}
	}
	if wCount != 2 {
		t.Fatalf("expected 2 E016 warnings with AllowRaces=true, got %d", wCount)
	}

	// 3. Module-wide `HTTP * [lock]` satisfies the check with 0 diagnostics
	safeSrc := "HTTP * [lock]\n" + unsafeSrc
	m2 := &Module{}
	d2 := ParseFile("safe.dens", safeSrc, m2)
	d2 = append(d2, Check(m2)...)
	if len(d2) != 0 {
		t.Fatalf("expected 0 diagnostics with HTTP * [lock], got %v", d2)
	}
}

func TestStep3MacrosConcurrencyPipelinesAndTypedCoalesce(t *testing.T) {
	src := `M main
T Item(id:i, name:s, price:i)

F process(xs:[]Item, limit:i)->?s {
	effLimit := limit ?? 10
	top := xs | sort(.price desc) | take(effLimit) | rev | uniq | @(.name) | join(",")
	lastItem := xs | last
	_ = lastItem
	par {
		fmt.Println("a")
		fmt.Println("b")
	}
	spawn {
		fmt.Println("bg")
	}
	retry(3) {
		FAIL top == "" 500 "empty"
	}
	timeout(250) {
		FAIL effLimit < 0 400 "neg"
	}
	TX {
		_ = top
	}
	R top
}

TEST "inline test checked" {
	x := Item{Id: 1, Name: "ok", Price: 5}
	_ = x.Name
}
`
	mod := &Module{}
	diags := ParseFile("step3.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	if len(mod.Tests) != 1 || mod.Tests[0].Name != "inline test checked" {
		t.Fatalf("expected 1 parsed TEST block, got %d", len(mod.Tests))
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{"== 0", "sort.SliceStable", "strings.Join", "sync.WaitGroup", "go func()", "time.After("} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "step3.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestStep4StaticChecksE017E018E019(t *testing.T) {
	src := `M main
FSM OrderStatus(CREATED->PAID|CANCELLED, PAID->SHIPPED)
T Order(id:i, status:OrderStatus, broken:GhostType)
STORE Order in db as "orders"

F helper(a:i, b:s)->s {
	R b
}

F badCalls(o:Order)->?any {
	_ = CanTransitionOrderStatus("PAID", "SHIPED")
	_ = helper(1)
	_ = SaveOrder(o, 123)!
	R o
}

TEST "catches field typo in TEST" {
	o := Order{Id: 1}
	_ = o.NonExistentField
}
`
	mod := &Module{}
	diags := ParseFile("step4.dens", src, mod)
	diags = append(diags, Check(mod)...)
	got := map[string]int{}
	for _, d := range diags {
		got[d.Code]++
		t.Log("\n" + d.Format())
	}
	if got["E017"] != 1 {
		t.Errorf("expected 1 E017 (unknown field type), got %d", got["E017"])
	}
	if got["E018"] != 1 {
		t.Errorf("expected 1 E018 (unknown FSM state), got %d", got["E018"])
	}
	if got["E019"] != 2 {
		t.Errorf("expected 2 E019 (local F + STORE arity), got %d", got["E019"])
	}
	if got["E015"] != 1 {
		t.Errorf("expected 1 E015 (field typo inside TEST block), got %d", got["E015"])
	}
}

func TestDensFmtCanonicalAndIdempotent(t *testing.T) {
	messy := "M main   \r\nI \"fmt\"\r\nI \"encoding/json\"\r\nUSE \"github.com/redis/go-redis/v9\"\r\n\r\n\r\n\r\nHTTP G /todos listTodos\r\nHTTP P /todos addTodo [status=201]\r\nHTTP U /todos/:id updTodo\r\nHTTP D /todos/:id delTodo\r\n\r\nF addTodo(ctx:ReqCtx)->?any {\r\n    x := 1   \r\n  if x > 0 {\r\nR x\r\n}\r\n  R 0\r\n}\r\n"
	got := FormatDens(messy)
	for _, want := range []string{
		"I fmt\n",
		"I encoding/json\n",
		`USE "github.com/redis/go-redis/v9"`,
		"HTTP GET /todos listTodos\n",
		"HTTP POST /todos addTodo [status=201]\n",
		"HTTP PUT /todos/:id updTodo\n",
		"HTTP DELETE /todos/:id delTodo\n",
		"  x := 1\n",
		"  if x > 0 {\n    R x\n  }\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("FormatDens missing %q in:\n%s", want, got)
		}
	}
	if FormatDens(got) != got {
		t.Fatalf("FormatDens is not idempotent!\nFirst:\n%s\nSecond:\n%s", got, FormatDens(got))
	}

	// Verify idempotency + zero parse/check regressions across all 6 real examples
	examples := []string{"todobackend", "petstore", "order_fulfillment", "google_login", "realworld", "s3_server"}
	for _, ex := range examples {
		dir := filepath.Join("..", "..", "examples", ex)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("readdir %s: %v", ex, err)
		}
		mod := &Module{}
		var diags []Diagnostic
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".dens") {
				continue
			}
			raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			f1 := FormatDens(string(raw))
			f2 := FormatDens(f1)
			if f1 != f2 {
				t.Fatalf("%s/%s: FormatDens not idempotent", ex, e.Name())
			}
			diags = append(diags, ParseFile(e.Name(), f1, mod)...)
		}
		diags = append(diags, Check(mod)...)
		if len(diags) != 0 {
			t.Fatalf("%s failed Check after FormatDens: %s", ex, diags[0].Format())
		}
	}
}

func TestE020UppercaseKeywordAndFSMConversionE018(t *testing.T) {
	src := `M main
FSM OrderStatus(CREATED->PAID|CANCELLED, PAID->SHIPPED)

F testFn(x:i)->i {
	IF x > 0 {
		R 1
	}
	_ = OrderStatus("PAID").CanTransition(OrderStatus("SHIPED"))
	R 0
}
`
	mod := &Module{}
	diags := ParseFile("e020.dens", src, mod)
	diags = append(diags, Check(mod)...)
	var gotE020, gotE018 int
	var e020Hint, e018Hint string
	for _, d := range diags {
		t.Log("\n" + d.Format())
		if d.Code == "E020" {
			gotE020++
			e020Hint = d.Hint
		}
		if d.Code == "E018" {
			gotE018++
			e018Hint = d.Hint
		}
	}
	if gotE020 != 1 {
		t.Fatalf("expected 1 E020 diagnostic, got %d", gotE020)
	}
	if !strings.Contains(e020Hint, "use lowercase `if`") {
		t.Errorf("unexpected E020 hint: %q", e020Hint)
	}
	if gotE018 != 1 {
		t.Fatalf("expected 1 E018 diagnostic, got %d", gotE018)
	}
	if e018Hint != "valid states for OrderStatus: CREATED, PAID, CANCELLED, SHIPPED" {
		t.Errorf("expected deduplicated E018 hint, got: %q", e018Hint)
	}
}

func TestCatchLoopAndErrCoalesceEmit(t *testing.T) {
	src := `M main
I os, fmt, net/http

F work(paths:[]s)->?s {
	wd := os.Getwd() ?? "."
	n := len(paths)
	loop(i:=0, i<n)->i++ {
		fi := os.Stat(paths[i]) !! _ => continue
		_ = fi
	}
	http.ListenAndServe(":0", nil) !! e => { fmt.Println(e) }
	R wd
}
`
	mod := &Module{}
	diags := ParseFile("idioms.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{"os.Getwd()", "!= nil", "for i := 0; i < n; i++", "fi, _err", "continue", "if e := http.ListenAndServe"} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "idioms.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestNestedSliceAndMapTypes(t *testing.T) {
	src := `M main

F grid()->?[][]s {
	R nil
}

F remap(m:map[s][]s)->[][]s {
	R m["k"]
}
`
	mod := &Module{}
	diags := ParseFile("nested.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	if len(mod.Funcs) != 2 {
		t.Fatalf("expected 2 funcs, got %d", len(mod.Funcs))
	}
	go0, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo grid failed: %v", err)
	}
	if !strings.Contains(go0, "func grid() ([][]string, error)") {
		t.Errorf("unexpected grid signature:\n%s", go0)
	}
	go1, err := EmitFuncGo(mod.Funcs[1])
	if err != nil {
		t.Fatalf("EmitFuncGo remap failed: %v", err)
	}
	if !strings.Contains(go1, "func remap(m map[string][]string) [][]string") {
		t.Errorf("unexpected remap signature:\n%s", go1)
	}
}

func TestMultiLineFuncLitInvocation(t *testing.T) {
	src := `M main
I fmt

F launch() {
	go func() {
		fmt.Println("ok")
	}()
}
`
	mod := &Module{}
	diags := ParseFile("goroutine.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	if !strings.Contains(goCode, "}()") {
		t.Errorf("expected multiline func lit call }() in emitted Go:\n%s", goCode)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "goroutine.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestConditionalTupleReturn(t *testing.T) {
	src := `M main

F split(x:s)->(s, i, error) {
	R x == "" => "", 0, nil
	R x, len(x), nil
}
`
	mod := &Module{}
	diags := ParseFile("cond_tuple.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	if !strings.Contains(goCode, `return "", 0, nil`) {
		t.Errorf("expected conditional tuple return in emitted Go:\n%s", goCode)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "cond_tuple.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestStructEmptyLitSliceAppendAndTypedMatch(t *testing.T) {
	src := `M main

T Item(title:s)
T Box(items:[]Item)
type Level string
const (
	LvlInfo Level = "INFO"
	LvlWarn Level = "WARN"
)

F collect(flag:b)->s {
	seen := make(map[string]struct{})
	seen["k"] = struct{}{}
	xs := make([]Item, 0, 8)
	xs += Item{Title: "a"}
	var ys []Item
	ys += Item{Title: "b"}
	getBox := func(k string) *Box {
		R &Box{}
	}
	b := getBox("x")
	b.Items += Item{Title: "c"}
	lv := ? flag => LvlInfo | _ => LvlWarn
	_ = lv
	find := func(k string) (*Item, bool) {
		R &Item{Title: "found"}, true
	}
	it, ok := find("a")
	name := ? ok => it.Title | _ => "none"
	_ = xs
	_ = ys
	R name
}
`
	mod := &Module{}
	diags := ParseFile("infer.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{
		`seen["k"] = struct{}{}`,
		`xs = append(xs, Item{Title: "a"})`,
		`ys = append(ys, Item{Title: "b"})`,
		`b.Items = append(b.Items, Item{Title: "c"})`,
		`Level`,
		`string`,
	} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	if strings.Contains(goCode, " any\n") {
		t.Errorf("unexpected 'any' fallback in MatchExpr emission:\n%s", goCode)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "infer.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestPipelineMatchArithmeticFloatSum(t *testing.T) {
	src := `M main
T Tx(currency:s, amount:f, status:s)

F netSum(txs:[]Tx)->f {
	R txs | ?(.status == "SETTLED") | @(? .currency == "EUR" => .amount*0.985 | _ => .amount*0.980) | sum
}
`
	mod := &Module{}
	diags := ParseFile("pipe_arith.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{"[]float64{}", "0.0", "float64"} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	for _, bad := range []string{"any", "[]int"} {
		if strings.Contains(goCode, bad) {
			t.Errorf("unexpected %q fallback in emitted Go:\n%s", bad, goCode)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "pipe_arith.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestChannelsMakeSendReceive(t *testing.T) {
	src := `M main

F pipeChan(bufSize:i)->i64 {
	ch := make(chan int64, bufSize)
	ch <- int64(42)
	v := <-ch
	R v
}
`
	mod := &Module{}
	diags := ParseFile("chan.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{"make(chan int64, bufSize)", "ch <- int64(42)", "v := <-ch"} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "chan.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestPureDensTypesInMakeCastAndVoidErrReturn(t *testing.T) {
	src := `M main

F save(cap:i, x:i)->? {
	FAIL x < 0 "neg"
	buf := make([]i64, cap)
	m := make(map[s]i64)
	m["k"] = i64(0)
	a := []i64{1}
	b := map[s]i64{}
	_, _, _, _ = buf, m, a, b
}
`
	mod := &Module{}
	diags := ParseFile("pure_types.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Errorf("unexpected diag:\n%s", d.Format())
		}
		t.FailNow()
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{
		"make([]int64, cap)",
		"make(map[string]int64)",
		"int64(0)",
		"[]int64{1}",
		"map[string]int64{}",
		"return nil",
	} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "pure_types.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}

func TestErgonomicDensFieldCasingCastsAndUnconditionalFail(t *testing.T) {
	src := `M main

T TxStep(from:s, to:s, amount:i64)

F apply(step:TxStep, raw:i64, flag:b)->?s {
	if step.amount <= 0 {
		FAIL "bad amount"
	}
	if flag {
		FAIL "rejected" 422
	}
	if step.from == "" {
		FAIL 400 "missing from"
	}
	alt := TxStep{from: step.from, to: step.to, amount: i64(10)}
	_ = alt.amount
	_ = i(raw)
	_ = f(raw)
	_ = s(step.from)
	_ = b(flag)
	R step.from
}

F badTypo(step:TxStep)->s {
	R step.frm
}
`
	mod := &Module{}
	diags := ParseFile("ergo.dens", src, mod)
	diags = append(diags, Check(mod)...)
	if len(diags) != 1 || diags[0].Code != "E015" {
		for _, d := range diags {
			t.Log("\n" + d.Format())
		}
		t.Fatalf("expected exactly 1 E015 typo diagnostic, got %d", len(diags))
	}
	goCode, err := EmitFuncGo(mod.Funcs[0])
	if err != nil {
		t.Fatalf("EmitFuncGo failed: %v", err)
	}
	for _, want := range []string{
		"step.Amount",
		"step.From",
		`TxStep{From: step.From, To: step.To, Amount: int64(10)}`,
		"alt.Amount",
		"int(raw)",
		"float64(raw)",
		"string(step.From)",
		"bool(flag)",
		`return "", errors.New("bad amount")`,
		`return "", HTTPError{Code: 422, Msg: "rejected"}`,
		`return "", HTTPError{Code: 400, Msg: "missing from"}`,
	} {
		if !strings.Contains(goCode, want) {
			t.Errorf("expected %q in emitted Go:\n%s", want, goCode)
		}
	}
	if strings.Contains(goCode, "if true") {
		t.Errorf("unexpected 'if true' for unconditional FAIL:\n%s", goCode)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ergo.go", "package main\n"+goCode, 0); err != nil {
		t.Fatalf("emitted Go failed go/parser: %v\n%s", err, goCode)
	}
}
