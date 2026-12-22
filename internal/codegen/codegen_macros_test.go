package codegen_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nextmind-srl/dens-lang/internal/codegen"
	"github.com/Nextmind-srl/dens-lang/internal/parser"
)

// transpileAndGoTest parses src, generates Go and runs `go test` on the result.
func transpileAndGoTest(t *testing.T, src, name string) *codegen.Output {
	t.Helper()
	ast, err := parser.Parse(src, name+".dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module "+name+"_tmp\n\ngo 1.27\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmp, name+".go"), []byte(out.GoSource), 0644)
	_ = os.WriteFile(filepath.Join(tmp, name+"_test.go"), []byte(out.TestSource), 0644)
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = tmp
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated go test failed: %v\n%s\n--- GO ---\n%s", err, string(b), out.GoSource)
	}
	return out
}

// [email] is strict; err="CODE" prefixes Validate() and CanTransition() errors.
func TestMacroErrCodesAndStrictEmail(t *testing.T) {
	src := `M errcodes
T Customer(email:s[email],age:i[18..120]) err="VALIDATION"
T Plain(email:s[email])
FSM InvSt(DRAFT->ISSUED|VOID,ISSUED->PAID|VOID) err="CONFLICT"
FSM OldSt(A->B)
TEST errcodes{
Customer{Email:"anna@acme.it",Age:30}.Validate()!ok
Plain{Email:"x@y.com"}.Validate()!ok
if e := (Customer{Email:"a@b",Age:30}).Validate(); e == nil || !strings.HasPrefix(e.Error(), "VALIDATION: ") { t.Fatalf("want VALIDATION prefix, got %v", e) }
if e := (Customer{Email:"anna@acme.it",Age:5}).Validate(); e == nil || !strings.HasPrefix(e.Error(), "VALIDATION: ") { t.Fatalf("range: want VALIDATION prefix, got %v", e) }
for _, bad := range []string{"bad-email", "a@b", "a@.com", "a@b.", "@b.com", "a@@b.com", "a b@c.com", "a@b c.com"} { if (Plain{Email: bad}).Validate() == nil { t.Fatalf("email %q must be rejected", bad) } }
for _, good := range []string{"a@b.co", "first.last@sub.example.org", "x+tag@y.io"} { if e := (Plain{Email: good}).Validate(); e != nil { t.Fatalf("email %q must be accepted: %v", good, e) } }
if e := (Plain{Email:"bad"}).Validate(); e == nil || strings.HasPrefix(e.Error(), "VALIDATION") { t.Fatalf("no err= option must keep the old message, got %v", e) }
DRAFT.CanTransition(ISSUED)!ok
if e := PAID.CanTransition(VOID); e == nil || !strings.HasPrefix(e.Error(), "CONFLICT: ") { t.Fatalf("want CONFLICT prefix, got %v", e) }
if e := A.CanTransition(A); e == nil || strings.HasPrefix(e.Error(), "CONFLICT") { t.Fatalf("no err= option must keep the old message, got %v", e) }
}
`
	out := transpileAndGoTest(t, src, "errcodes")
	if !strings.Contains(out.GoSource, `"CONFLICT: invalid InvSt transition`) {
		t.Fatalf("FSM err prefix not emitted")
	}
}

// x := ? ... and x = ? ... guards; par(N) with a variable worker count and without `!`.
func TestMacroGuardAssignAndParVariable(t *testing.T) {
	src := `M guardpar
F rate(tier:s,amount:f,vip:b)->f{
r := ? tier=="PLAT"=>0.30 | tier=="GOLD"=>0.20 | tier=="SILVER"=>0.10 | _=>0.0
r = ? amount>=1000=>r+0.05 | amount>=500=>r+0.02 | _=>r
if vip { r += 0.05 }
r = ? r>0.35=>0.35
R r
}
T Acc(st:s,n:i)
F bump(a:Acc)->Acc{
a.N += 1
a.St = ? a.N>=3=>"FULL" | _=>"OPEN"
m := map[string]int{"k": 0}
m["k"] = ? a.N>1=>a.N | _=>-1
a.N = a.N + m["k"] - m["k"]
R a
}
F countPrimes(n:i)->i{
if n < 2 { R 0 }
c := 0
for p := 2; p <= n; p++ {
ok := true
for d := 2; d*d <= p; d++ { if p%d == 0 { ok = false; break } }
if ok { c++ }
}
R c
}
F countAll(limits:[]i,workers:i)->[]i{
R par(workers) limits | countPrimes
}
TEST guardpar{
for _, c := range []struct{ t string; a float64; v bool; want float64 }{{"GOLD", 1200, true, 0.30}, {"NONE", 100, false, 0.0}, {"SILVER", 600, false, 0.12}, {"BRONZE", 600, false, 0.02}, {"PLAT", 1500, true, 0.35}} { if got := rate(c.t, c.a, c.v); math.Abs(got-c.want) > 1e-9 { t.Fatalf("rate(%s,%v,%v)=%v want %v", c.t, c.a, c.v, got, c.want) } }
if got := countAll([]int{10, 100, 1, 0, 1000}, 3); len(got) != 5 || got[0] != 4 || got[1] != 25 || got[2] != 0 || got[3] != 0 || got[4] != 168 { t.Fatalf("par order/result: %v", got) }
if got := countAll([]int{10, 100}, 0); len(got) != 2 || got[0] != 4 || got[1] != 25 { t.Fatalf("workers<=0 must be treated as 1: %v", got) }
if got := countAll([]int{}, 4); len(got) != 0 { t.Fatalf("empty input: %v", got) }
if b := bump(Acc{St: "OPEN", N: 2}); b.St != "FULL" || b.N != 3 { t.Fatalf("field guard: %+v", b) }
if b := bump(Acc{St: "OPEN", N: 0}); b.St != "OPEN" || b.N != 1 { t.Fatalf("field guard 2: %+v", b) }
}
`
	transpileAndGoTest(t, src, "guardpar")
}

// `| sum(i64)` / int64 casts sum in int64 (money in cents); `T{...}.Validate()!` compiles.
func TestMacroInt64SumAndCompositeLitRailway(t *testing.T) {
	src := `M sumrail
T Line(sku:s[nonempty],qty:i[1..100],unitCents:i64[1..1000000]) err="VALIDATION"
F subtotal(lines:[]Line)->i64{
R lines | @(int64(.qty)*.unitCents) | sum
}
F subtotal2(lines:[]Line)->i64{
s := lines | @(.unitCents) | sum(i64)
R s
}
F check(sku:s,qty:i)->?{
Line{Sku: sku, Qty: qty, UnitCents: 1}.Validate()!
return nil
}
TEST sumrail{
subtotal([]Line{{Sku: "A", Qty: 3, UnitCents: 4000000000}, {Sku: "B", Qty: 1, UnitCents: 5}})==12000000005
subtotal2([]Line{{Sku: "A", Qty: 1, UnitCents: 7}, {Sku: "B", Qty: 1, UnitCents: 8}})==15
check("A", 1)!ok
if e := check("", 1); e == nil || !strings.HasPrefix(e.Error(), "VALIDATION: ") { t.Fatalf("want VALIDATION, got %v", e) }
}
`
	transpileAndGoTest(t, src, "sumrail")
}

// Auto-assert lines whose expression holds escaped quotes or '%' must still compile.
func TestAutoAssertMessageEscaping(t *testing.T) {
	src := `M escmsg
F echo(s:s)->s{
R s
}
F mod(a:i,b:i)->i{
R a%b
}
TEST escmsg{
echo("say \"hi\"\n") == "say \"hi\"\n"
mod(7%10, 4) == 3
echo("100%") != "x"
}
`
	transpileAndGoTest(t, src, "escmsg")
}

func TestEnumConstraintInBrackets(t *testing.T) {
	src := `M enumc
T Ticket(level:s[LOW|MID|HIGH],note:s) err="VALIDATION"
TEST enumc{
if e := (Ticket{Level: "MID"}).Validate(); e != nil { t.Fatalf("MID must pass: %v", e) }
if e := (Ticket{Level: "low"}).Validate(); e == nil || e.Error() != "VALIDATION: invalid level: \"low\"" { t.Fatalf("low must fail: %v", e) }
if e := (Ticket{Level: ""}).Validate(); e == nil { t.Fatalf("empty must fail") }
}
`
	transpileAndGoTest(t, src, "enumc")
}

func TestMapGuardAndMultilinePipeline(t *testing.T) {
	src := `M mapguard
T Tx(id:s,currency:s,amount:f,status:s)
F netOf(txs:[]Tx)->(f,i){
valid := txs | ?(.status=="SETTLED" && .amount>0)
net := valid | @(? .currency=="EUR"=>.amount*0.5 | .currency=="USD"=>.amount*0.25) | sum(f)
n := valid | count
R math.Round(net*100)/100, n
}
F netSplit(txs:[]Tx)->f{
R txs
  | ?(.status=="SETTLED")
  | @(
      R ? .currency == "EUR" => .amount * 0.5
      | _ => .amount
    )
  | sum
}
F tags(txs:[]Tx)->[]s{
R txs | @(? .amount>=100=>"big" | .amount>=10=>"mid" | _=>"small") | collect
}
F cents(txs:[]Tx)->i64{
c := txs | @(? .currency=="EUR"=>int64(.amount*100) | _=>int64(0)) | sum(i64)
R c
}
F labels(txs:[]Tx)->[]s{
out := txs | ?(.amount>0) | @(? .status=="SETTLED"=>"ok" | _=>"wait")
R out
}
TEST mapguard{
xs := []Tx{{Id: "a", Currency: "EUR", Amount: 10, Status: "SETTLED"}, {Id: "b", Currency: "USD", Amount: 100, Status: "SETTLED"}, {Id: "c", Currency: "GBP", Amount: 7, Status: "SETTLED"}, {Id: "d", Currency: "EUR", Amount: 50, Status: "PENDING"}}
if net, n := netOf(xs); net != 30 || n != 3 { t.Fatalf("netOf %v %v", net, n) }
netSplit(xs)==112
if g := strings.Join(tags(xs), ","); g != "mid,big,small,mid" { t.Fatalf("tags %s", g) }
cents(xs)==6000
if g := strings.Join(labels(xs), ","); g != "ok,ok,ok,wait" { t.Fatalf("labels %s", g) }
}
`
	transpileAndGoTest(t, src, "mapguard")
}

func TestAutoAssertSkipsControlFlowAndStringImports(t *testing.T) {
	src := `M ctrl
F half(n:i)->i{
R n / 2
}
TEST ctrl{
xs := []int{}
for i := 0; i < 6; i++ {
	if i%3 == 0 {
		xs = append(xs, half(i))
	} else if i%3 == 1 {
		xs = append(xs, 1)
	}
}
ok := len(xs) == 4
if !ok { t.Fatalf("strconv.Atoi is only text here: %v", xs) }
half(9)==4
}
`
	transpileAndGoTest(t, src, "ctrl")
}

func TestV06FailAndConditionalReturn(t *testing.T) {
	src := `M v06demo
I fmt

T Rec(id:i)

F checkAccess(role:s, amount:f)->?f{
FAIL role != "ADMIN" && role != "ACCOUNTANT" "FORBIDDEN: role not allowed"
FAIL amount < 0 => fmt.Sprintf("VALIDATION: neg %.2f", amount)
R amount == 0 => 0.0
R amount * 0.9
}

F voidOnly(ok:b)->?{
FAIL !ok "CONFLICT: cannot void"
return nil
}

F isPrimeSmall(n:i)->b{
R n < 2 => false
R n == 2 => true
R n%2 != 0
}

F wrapErr(bad:b)->?s{
R bad => "", errors.New("VALIDATION: bad flag")
R "ok"
}

TEST v06{
if _, err := checkAccess("VIEWER", 10); err == nil || !strings.HasPrefix(err.Error(), "FORBIDDEN:") { t.Fatalf("want FORBIDDEN, got %v", err) }
if _, err := checkAccess("ADMIN", -5); err == nil || !strings.HasPrefix(err.Error(), "VALIDATION: neg -5.00") { t.Fatalf("want VALIDATION, got %v", err) }
v0, e0 := checkAccess("ADMIN", 0)
if e0 != nil || v0 != 0.0 { t.Fatalf("zero failed: %v %v", v0, e0) }
v1, e1 := checkAccess("ACCOUNTANT", 100)
if e1 != nil || v1 != 90.0 { t.Fatalf("100 failed: %v %v", v1, e1) }
voidOnly(true)!ok
voidOnly(false)!err
isPrimeSmall(1)==false
isPrimeSmall(2)==true
isPrimeSmall(5)==true
if _, err := wrapErr(true); err == nil || !strings.HasPrefix(err.Error(), "VALIDATION:") { t.Fatalf("wrapErr true failed") }
sOk, eOk := wrapErr(false)
if eOk != nil || sOk != "ok" { t.Fatalf("wrapErr false failed: %s %v", sOk, eOk) }
}
`
	transpileAndGoTest(t, src, "v06_control_flow")
}

func TestV07FoldAndAppend(t *testing.T) {
	src := `M v07demo

FSM StepSt(A->B,B->C) err="CONFLICT"
T Item(name:s,val:i)

VAR logs:[]s
VAR items:[]Item
VAR balances:{i:i}
VAR meta:Item
VAR counter:i

F resetState(){
logs = []string{}
items = []Item{}
balances = map[int]int{}
meta = Item{Name: "init", Val: 0}
counter = 0
}

F advance(cur:s, nx:s)->?s{
FAIL !StepSt(nx).Valid() "VALIDATION: bad state"
StepSt(cur).CanTransition(StepSt(nx))!
R nx
}

F runChain(initSt:s, steps:[]s)->?s{
FAIL !StepSt(initSt).Valid() "VALIDATION: bad init"
R steps | fold(initSt, advance)!
}

F addInt(acc:i, x:i)->i{
R acc + x
}

F sumPosFold(xs:[]Item)->i{
res := xs | ?(.val > 0) | @(.val) | fold(10, addInt)
R res
}

F appendDemo()->([]s, []Item, i, s){
local := []string{"first"}
local += "second"
extra := []string{"third", "fourth"}
local += ...extra
items += Item{Name: "a", Val: 1}
items += Item{Name: "b", Val: 2}
n := 3
n += 4
txt := "hi"
txt += "!"
R local, items, n, txt
}

F applyTx(ops:[]Item, failAt:s)->?{
TX {
loop(k:=0,k<len(ops))->k++ {
FAIL ops[k].Name == failAt "CONFLICT: aborted"
logs += ops[k].Name
balances[ops[k].Val] = balances[ops[k].Val] + 10
meta = ops[k]
counter += 1
}
}
R nil
}

TEST v07{
end, err := runChain("A", []string{"B", "C"})
if err != nil || end != "C" { t.Fatalf("fold ok failed: %s %v", end, err) }
if _, e := runChain("A", []string{"C"}); e == nil || !strings.HasPrefix(e.Error(), "CONFLICT:") { t.Fatalf("fold err failed: %v", e) }
sumPosFold([]Item{Item{Name:"x",Val:-5}, Item{Name:"y",Val:2}, Item{Name:"z",Val:3}})==15

resetState()
loc, its, n, txt := appendDemo()
if len(loc) != 4 || loc[3] != "fourth" { t.Fatalf("slice append failed: %v", loc) }
if len(its) != 2 || its[1].Name != "b" { t.Fatalf("struct append failed: %v", its) }
n==7
txt=="hi!"

resetState()
balances[1] = 100
logs = append(logs, "seed")
if e := applyTx([]Item{Item{Name:"ok1",Val:1}, Item{Name:"boom",Val:2}}, "boom"); e == nil { t.Fatalf("expected TX fail") }
if len(logs) != 1 || logs[0] != "seed" { t.Fatalf("TX slice rollback failed: %v", logs) }
if balances[1] != 100 || balances[2] != 0 || len(balances) != 1 { t.Fatalf("TX map rollback failed: %v", balances) }
if meta.Name != "init" || counter != 0 { t.Fatalf("TX struct/scalar rollback failed: %+v %d", meta, counter) }

if e := applyTx([]Item{Item{Name:"ok1",Val:1}, Item{Name:"ok2",Val:2}}, "never"); e != nil { t.Fatalf("TX commit failed: %v", e) }
if len(logs) != 3 || balances[1] != 110 || balances[2] != 10 || meta.Name != "ok2" || counter != 2 { t.Fatalf("TX commit state mismatch") }
}
`
	transpileAndGoTest(t, src, "v07_fold_append_tx")
}

// v0.8 (RealWorld gaps): HTTP [status=N] / [lock], ctx.Body + J.present/J.strs, HTTPErrorBody hook,
// "Token" auth scheme, FAIL => HTTPErr(...), R inside func literals, bare call()! on ->?T, *T and any types.
func TestV08HTTPExtensions(t *testing.T) {
	src := `M httpx
I net/http/httptest
T Item(name:s,note:*s,tags:[]s)
VAR items:[]Item
F init(){
HTTPErrorBody = errBody
}
F errBody(status:i,msg:s)->any{
R J.obj("errors", []string{msg})
}
F mustUser(ctx:ReqCtx)->?s{
FAIL ctx.UserId == "" => HTTPErr(401, "no user")
R ctx.UserId
}
F create(ctx:ReqCtx)->?any{
mustUser(ctx)!
name := J.str(ctx.Body, "item.name")
FAIL name == "" => HTTPErr(422, "name: can't be blank")
FAIL J.present(ctx.Body, "item.tags") && J.path(ctx.Body, "item.tags") == nil => HTTPErr(422, "tags: null")
items += Item{Name: name, Tags: J.strs(ctx.Body, "item.tags")}
R J.obj("count", len(items))
}
F remove(ctx:ReqCtx)->?any{
before := len(items)
items = slices.DeleteFunc(items, func(it Item) bool {
R it.Name == ctx.Params["name"] => true
R false
})
FAIL len(items) == before => HTTPErr(404, "not found")
R nil
}
F firstNote()->any{
R len(items) == 0 || items[0].Note == nil => nil
R *items[0].Note
}
HTTP P /items create [auth=*] [status=201] [lock]
HTTP D /items/:name remove [status=204] [lock]
TEST httpx{
mux := http.NewServeMux()
RegisterRoutes(mux)
tok := AUTH.sign("u1", "user", "", "")
do := func(method, path, body, auth string) *httptest.ResponseRecorder {
req := httptest.NewRequest(method, path, strings.NewReader(body))
if auth != "" { req.Header.Set("Authorization", auth) }
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, req)
return rec
}
r1 := do("POST", "/items", "{\"item\":{\"name\":\"a\",\"tags\":[\"x\",\"y\"]}}", "Token "+tok)
r1.Code == 201
strings.Contains(r1.Body.String(), "\"count\":1") == true
len(items[0].Tags) == 2
do("POST", "/items", "{\"item\":{\"name\":\"b\"}}", "Bearer "+tok).Code == 201
r2 := do("POST", "/items", "{\"item\":{\"name\":\"\"}}", "Token "+tok)
r2.Code == 422
strings.TrimSpace(r2.Body.String()) == "{\"errors\":[\"name: can't be blank\"]}"
do("POST", "/items", "{\"item\":{\"name\":\"c\",\"tags\":null}}", "Token "+tok).Code == 422
r3 := do("POST", "/items", "{}", "")
r3.Code == 401
strings.TrimSpace(r3.Body.String()) == "{\"errors\":[\"missing token\"]}"
r4 := do("DELETE", "/items/a", "", "")
r4.Code == 204
r4.Body.Len() == 0
do("DELETE", "/items/zz", "", "").Code == 404
firstNote() == nil
}
`
	out := transpileAndGoTest(t, src, "httpx")
	for _, want := range []string{"_densHTTPMu.Lock()", "status: 201", "_ctx.Body = string(_rawBody)", "Note *string", "if _, _err := mustUser(ctx); _err != nil"} {
		if !strings.Contains(out.GoSource, want) {
			t.Fatalf("missing %q in generated Go", want)
		}
	}
}

// v0.8b: FAIL cond 4xx "msg", HTTP * [lock] module defaults, AuthCheck hook, bare `.` pipeline item,
// func-typed F params, @(...) typed by the return type of a Dens F.
func TestV08bShortFormsAndDefaults(t *testing.T) {
	src := `M httpy
I net/http/httptest
T Row(n:i,tag:s)
VAR rows:[]Row
VAR known:map[string]bool=map[string]bool{"u1": true}
HTTP * [lock]
HTTP G /rows/:tag listRows [auth=*]
F init(){
AuthCheck = isKnown
}
F isKnown(ctx:ReqCtx)->?{
FAIL !known[ctx.UserId] 401 "token: unknown user"
R nil
}
F label(r:Row)->s{
R fmt.Sprintf("%s-%d", r.Tag, r.N)
}
F keepIf(xs:[]Row,keep:func(Row)bool)->[]Row{
R xs | ?(keep(.))
}
F listRows(ctx:ReqCtx)->?any{
FAIL ctx.Params["tag"] == "none" 404 "tag: not found"
FAIL len(rows) > 404 "too many"
xs := keepIf(rows, func(r Row) bool {
R r.Tag == ctx.Params["tag"]
})
R xs | @(label(.))
}
TEST httpy{
rows = []Row{{N: 1, Tag: "a"}, {N: 2, Tag: "b"}, {N: 3, Tag: "a"}}
mux := http.NewServeMux()
RegisterRoutes(mux)
get := func(path, uid string) *httptest.ResponseRecorder {
req := httptest.NewRequest("GET", path, nil)
req.Header.Set("Authorization", "Token "+AUTH.sign(uid, "user", "", ""))
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, req)
return rec
}
strings.TrimSpace(get("/rows/a", "u1").Body.String()) == "[\"a-1\",\"a-3\"]"
get("/rows/none", "u1").Code == 404
get("/rows/a", "u2").Code == 401
}
`
	out := transpileAndGoTest(t, src, "httpy")
	for _, want := range []string{"_densHTTPMu.RLock()", "HTTPErr(404, \"tag: not found\")", "errors.New(\"too many\")"} {
		if !strings.Contains(out.GoSource, want) {
			t.Fatalf("missing %q in generated Go", want)
		}
	}
}

// v0.8c: J.sub, J.str/J.strs with default (absent key), multi-value railway `a, b := f()!`,
// `R f()` forwarding (T, error), STORE slice fields stored as JSON text.
func TestV08cJSONDefaultsAndMultiRail(t *testing.T) {
	src := `M jx
T Doc(id:i,title:s,tags:[]s)
F both(n:i)->?s{
pair := func(n int) (int, string, error) {
FAIL n < 0 "neg"
return n * 2, "ok", nil
}
d, label := pair(n)!
R fmt.Sprintf("%d-%s", d, label)
}
F forward(n:i)->?s{
R both(n)
}
F patch(d:Doc,raw:s)->Doc{
in := J.sub(raw, "doc")
d.Title = J.str(in, "title", d.Title)
d.Tags = J.strs(in, "tags", d.Tags)
R d
}
TEST jx{
d := Doc{Title: "a", Tags: []string{"x"}}
patch(d, "{\"doc\":{}}").Title == "a"
patch(d, "{\"doc\":{\"title\":null}}").Title == ""
patch(d, "{\"doc\":{\"title\":\"b\",\"tags\":[]}}").Title == "b"
len(patch(d, "{\"doc\":{\"tags\":[]}}").Tags) == 0
len(patch(d, "{\"doc\":{}}").Tags) == 1
v, err := forward(3)
v == "6-ok"
err == nil
_, e2 := forward(-1)
e2 != nil
}
`
	transpileAndGoTest(t, src, "jx")
	st := `M sx
I database/sql
T Doc(id:i,title:s,tags:[]s)
VAR db:*sql.DB
STORE Doc in db as "docs"
`
	ast, err := parser.Parse(st, "sx.dens")
	if err != nil {
		t.Fatal(err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.GoSource, "json.Marshal(v.Tags)") || !strings.Contains(out.GoSource, "json.Unmarshal([]byte(_j_tags), &v.Tags)") {
		t.Fatalf("STORE slice field not stored as JSON")
	}
}

// v0.8d: QUERY name(params)->[]T|T|scalar in db "SQL with :param" -> typed function, named params bound positionally.
func TestV08dQuery(t *testing.T) {
	src := `M qx
I database/sql
T Row(id:i,name:s,tags:[]s,active:b)
VAR db:*sql.DB
QUERY rowsByTag(tag:s,limit:i)->[]Row in db "SELECT id, name, tags, active FROM t WHERE (:tag = '' OR tags LIKE '%' || :tag || '%') AND note <> ':tag' LIMIT :limit"
QUERY oneRow(id:i)->Row in db "SELECT id, name, tags, active FROM t WHERE id = :id"
QUERY countRows(tag:s)->i in db ` + "`SELECT COUNT(*) FROM t WHERE tags LIKE :tag`" + `
`
	ast, err := parser.Parse(src, "qx.dens")
	if err != nil {
		t.Fatal(err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func rowsByTag(tag string, limit int) ([]Row, error)",
		`LIMIT ?", tag, tag, limit)`,
		`note <> ':tag'`,
		"func oneRow(id int) (Row, error)",
		"func countRows(tag string) (int, error)",
		"_nz(&v.Active)", // bool columns: native BOOLEAN, 0/1 and NULL are all read
		"json.Unmarshal([]byte(_j_tags), &v.Tags)",
	} {
		if !strings.Contains(out.GoSource, want) {
			t.Fatalf("missing %q in:\n%s", want, out.GoSource)
		}
	}
}

// v0.8e (blind-test fixes): pipelines as expressions (FAIL condition, call args, parentheses),
// `a ?? b` on single values (zero -> b), maps/cmp auto-import.
func TestV08eBlindFixes(t *testing.T) {
	src := `M hx
T U(name:s,age:i,tags:[]s)
VAR us:[]U
F label(u:U)->s{
R u.Name + "!"
}
F add(name:s,age:i)->?int{
FAIL us | ?(.name == name) | count > 0 => "DUP: " + name
FAIL (us | ?(.age > 200) | count) > 0 "BAD: old"
us += U{Name: name, Age: age}
R len(us | ?(.age >= 18))
}
F names()->any{
R J.obj("names", us | @(label(.)), "n", len(us))
}
F port()->s{
p := os.Getenv("DENS_NO_SUCH_VAR") ?? "8000"
R p
}
F num(s:s)->i{
n := strconv.Atoi(s) ?? -1
R n
}
F firstTag(m:map[string]string,k:s)->s{
R m[k] ?? "none"
}
F keys(m:map[string]int)->[]s{
ks := slices.Sorted(maps.Keys(m))
R ks
}
TEST hx{
n, err := add("ann", 30)
n == 1
err == nil
_, e2 := add("ann", 40)
e2 != nil
add("kid", 10)
J.encode(names()) == "{\"n\":2,\"names\":[\"ann!\",\"kid!\"]}"
port() == "8000"
num("12") == 12
num("x") == -1
firstTag(map[string]string{"a": "go"}, "b") == "none"
strings.Join(keys(map[string]int{"b": 1, "a": 2}), ",") == "a,b"
}
`
	transpileAndGoTest(t, src, "hx")
}

// v0.8f: `xs = xs | ?(...)` must filter xs, not clear it (self-referencing pipeline assignment).
func TestV08fSelfPipeline(t *testing.T) {
	src := `M sp
F dropOdd(xs:[]i)->[]i{
xs = xs | ?(. % 2 == 0)
R xs
}
F keep(xs:[]i,min:i)->i{
xs = xs | ?(. >= min)
n := 0
n = xs | count
R n
}
TEST sp{
len(dropOdd([]int{1, 2, 3, 4})) == 2
dropOdd([]int{1, 2, 3, 4})[1] == 4
keep([]int{1, 5, 7}, 5) == 2
}
`
	transpileAndGoTest(t, src, "sp")
}

// v0.8g (blind test B): `->map[K]V` return types, `??` in a VAR initializer, `x := xs | ?(...) | first` = element,
// composite literal inside a FAIL condition, J.strs never nil ([] in JSON).
func TestV08gBlindB(t *testing.T) {
	src := `M bx
T Creds(email:s[email]) err="VALIDATION"
T It(name:s,n:i)
VAR secret:string=os.Getenv("NO_SUCH_SECRET_X") ?? "dev"
F m(k:s)->map[string]any{
R map[string]any{"k": k}
}
F firstBig(xs:[]It)->It{
x := xs | ?(.n > 1) | first
R x
}
F check(email:s)->?{
FAIL Creds{Email: email}.Validate() != nil 422 "email: is invalid"
R nil
}
F tags(raw:s)->any{
R J.obj("t", J.strs(raw, "tags"))
}
TEST bx{
m("a")["k"] == "a"
secret == "dev"
firstBig([]It{{Name: "a", N: 1}, {Name: "b", N: 5}}).Name == "b"
check("x@y.io") == nil
check("bad") != nil
J.encode(tags("{}")) == "{\"t\":[]}"
}
`
	transpileAndGoTest(t, src, "bx")
}

// v0.8h (blind test A3/A4/B3): `FAIL cond 422 => expr`, pipelines as composite-literal values and inside
// parenthesized sub-expressions of a guard, HTTP PATCH / full method names.
func TestV08hMore(t *testing.T) {
	src := `M gx
T It(name:s,n:i)
F view(i:It)->s{
R i.Name
}
F check(field:s,v:s)->?{
FAIL v == "" 422 => field + ": can't be blank"
R nil
}
F out(xs:[]It)->map[string]any{
R map[string]any{"items": xs | @(view(.)), "count": len(xs)}
}
F cnt(xs:[]It,ok:b)->i{
R ? ok && (xs | ?(.n > 1) | count) > 0 => 1 | _ => 0
}
HTTP PATCH /x/:id patchX
F patchX(ctx:ReqCtx)->any{
R ctx.Params["id"]
}
TEST gx{
check("title", "").Error() == "title: can't be blank"
check("title", "x") == nil
fmt.Sprint(out([]It{{Name: "a"}, {Name: "b"}})["items"]) == "[a b]"
cnt([]It{{N: 5}}, true) == 1
}
`
	transpileAndGoTest(t, src, "gx")
}

// v0.8i (found by H07): `@(T{...})` in a pipeline is typed as T (composite literal), not int.
func TestV08iCompositeMapType(t *testing.T) {
	src := `M cm
T Iv(a:i,b:i)
F clip(xs:[]Iv,lo:i)->[]Iv{
R xs | ?(.b > lo) | @(Iv{A: max(.a, lo), B: .b})
}
F clipAssign(xs:[]Iv,lo:i)->i{
ys := xs | @(Iv{A: max(.a, lo), B: .b})
R len(ys)
}
TEST cm{
clip([]Iv{{A: 1, B: 5}, {A: 1, B: 2}}, 3)[0].A == 3
clipAssign([]Iv{{A: 1, B: 5}}, 3) == 1
}
`
	transpileAndGoTest(t, src, "cm")
}

// v0.8j (modular-manual blind test): `??` inside call arguments, `[auth=*]` accepts any authenticated role (also empty).
func TestV08jCallArgFallback(t *testing.T) {
	src := `M ca
I net/http/httptest
HTTP GET /me me [auth=*]
F me(ctx:ReqCtx)->any{
R ctx.UserId
}
F greet(name:s)->s{
R "hi " + name
}
F hello(n:s)->s{
R greet(n ?? "anon")
}
F parsed(s:s)->i{
R max(strconv.Atoi(s) ?? 7, 0)
}
TEST ca{
hello("") == "hi anon"
hello("bo") == "hi bo"
parsed("x") == 7
parsed("3") == 3
mux := http.NewServeMux()
RegisterRoutes(mux)
req := httptest.NewRequest("GET", "/me", nil)
req.Header.Set("Authorization", "Token "+AUTH.sign("u9", "", "", ""))
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, req)
rec.Code == 200
}
`
	transpileAndGoTest(t, src, "ca")
}

// v0.8k (final blind run): nested `??` in a call inside a call, `+=` on a slice field, clear error for a pipeline in a stage.
func TestV08kFinalBlind(t *testing.T) {
	src := `M fb
T Art(id:i,favs:[]i)
VAR arts:[]Art
F addr(env:s)->s{
R strings.ToUpper(":" + (env ?? "8080"))
}
F fav(a:*Art, u:i){
a.Favs += u
}
F favCount(u:i)->i{
R arts | ?(slices.Contains(.favs, u)) | count
}
TEST fb{
addr("") == ":8080"
addr("x") == ":X"
a := Art{Id: 1}
fav(&a, 7)
fav(&a, 8)
len(a.Favs) == 2
arts = append(arts, a)
favCount(8) == 1
}
`
	transpileAndGoTest(t, src, "fb")

	bad := `M nb
T Art(id:i)
T Fav(user:i,art:i)
VAR arts:[]Art
VAR favs:[]Fav
F favBy(u:i)->[]Art{
R arts | ?(favs | ?(.user == u) | count > 0) | collect
}
`
	ast, err := parser.Parse(bad, "nb.dens")
	if err == nil {
		_, err = codegen.Generate(ast)
	}
	if err == nil || !strings.Contains(err.Error(), "helper F") {
		t.Fatalf("expected a clear nested-pipeline error, got %v", err)
	}
}

// v0.9.1 (maintenance blind test): built-in calls as map-stage values have a known element type.
func TestV09MapStageBuiltinType(t *testing.T) {
	src := `M jo
T TC(tag:s,count:i)
F pop(xs:[]TC)->i{
out := xs | @(J.obj("tag", .tag, "count", .count)) | collect
R len(out)
}
F names(xs:[]TC)->[]string{
R xs | @(strings.ToUpper(.tag)) | collect
}
F big(xs:[]TC)->[]string{
out := []string{}
for _, x := range xs {
if x.Count > 1 { out += x.Tag }
}
R out
}
TEST jo{
len(big([]TC{{Tag: "a", Count: 2}, {Tag: "b", Count: 1}})) == 1
pop([]TC{{Tag: "a", Count: 2}}) == 1
names([]TC{{Tag: "a", Count: 2}})[0] == "A"
}
`
	transpileAndGoTest(t, src, "jo")
}

// v0.9.2 (H07 external run): `TX { }` in a function without an error return gave an opaque Go error;
// now it is rejected with a clear message, while TX in a `->?` function keeps working.
func TestV092TxRequiresErrorReturn(t *testing.T) {
	bad := "M tx\nVAR n:i=0\nF reset(){\nTX {\nn = 0\n}\n}\n"
	ast, err := parser.Parse(bad, "tx.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	_, err = codegen.Generate(ast)
	if err == nil || !strings.Contains(err.Error(), "must return an error") || !strings.Contains(err.Error(), "F reset(...)->?") {
		t.Fatalf("expected a clear TX error, got %v", err)
	}
	good := "M tx\nVAR n:i=0\nF reset()->?{\nTX {\nn = 0\n}\nR nil\n}\nTEST tx{\nreset()!ok\nn == 0\n}\n"
	transpileAndGoTest(t, good, "tx")
}

// v0.9.3: QUERY supports [dialect=sqlite|postgres] (explicit or inherited from STORE on the same db var).
func TestV093QueryPostgresDialect(t *testing.T) {
	src := `M pgq
I database/sql
VAR pgdb:*sql.DB
VAR mydb:*sql.DB
T Row(id:i,name:s)
STORE Row in pgdb as "rows" dialect=postgres
QUERY byFilterInherited(tag:s,lim:i)->[]Row in pgdb "SELECT id, name FROM rows WHERE (:tag='' OR name=:tag) LIMIT :lim"
QUERY byIdExplicit(id:i)->Row in mydb dialect=postgres "SELECT id, name FROM rows WHERE id=:id"
QUERY byIdMysql(id:i)->Row in mydb "SELECT id, name FROM rows WHERE id=:id"
`
	ast, err := parser.Parse(src, "pgq.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	if !strings.Contains(out.GoSource, "WHERE ($1='' OR name=$2) LIMIT $3") {
		t.Fatalf("expected inherited postgres $1/$2/$3 placeholders, got:\n%s", out.GoSource)
	}
	if !strings.Contains(out.GoSource, "WHERE id=$1") {
		t.Fatalf("expected explicit postgres $1 placeholder, got:\n%s", out.GoSource)
	}
	if !strings.Contains(out.GoSource, "WHERE id=?") {
		t.Fatalf("expected default sqlite/mysql ? placeholder, got:\n%s", out.GoSource)
	}
}

// ctx.Out sets response headers (also on error responses); ctx.QueryAll keeps repeated query parameters.
func TestV094ResponseHeadersAndQueryAll(t *testing.T) {
	src := `M hdrs
I net/http/httptest
HTTP * [lock]
HTTP G /h/:id hello
HTTP D /h/:id nope
HTTP OPTIONS /h/:id opts [status=204]
F hello(ctx:ReqCtx)->any{
ctx.Out["X-Test"] = "ok"
R J.obj("tags", ctx.QueryAll["t"], "first", ctx.Query["t"])
}
F opts(ctx:ReqCtx)->any{
ctx.Out["Allow"] = "GET, DELETE"
R nil
}
F nope(ctx:ReqCtx)->?any{
ctx.Out["Allow"] = "GET"
FAIL len(ctx.Body) >= 0 405 "method not allowed"
R nil
}
TEST api{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/h/1?t=a&t=b", nil))
rec.Header().Get("X-Test") == "ok"
J.encode(J.path(rec.Body.String(), "tags")) == "[\"a\",\"b\"]"
J.str(rec.Body.String(), "first") == "a"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("DELETE", "/h/1", nil))
rec.Code == 405
rec.Header().Get("Allow") == "GET"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("OPTIONS", "/h/1", nil))
rec.Code == 204
rec.Header().Get("Allow") == "GET, DELETE"
}
`
	transpileAndGoTest(t, src, "hdrs")
}

// v0.9.5 (found writing examples/todobackend): ctx.Headers["Host"], optional defaults for J.int/J.float/J.bool,
// and STORE quotes column names that are SQL reserved words (a field called `order`).
func TestV095HostJDefaultsReservedColumn(t *testing.T) {
	src := `M hx
I net/http/httptest
HTTP G /h hello
F hello(ctx:ReqCtx)->any{
R J.obj("host", ctx.Headers["Host"], "n", J.int(ctx.Body, "n", 7), "f", J.float(ctx.Body, "f", 1.5), "b", J.bool(ctx.Body, "b", true))
}
TEST hx{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
req := httptest.NewRequest("GET", "http://example.test:8080/h", strings.NewReader("{\"n\":0,\"b\":false}"))
mux.ServeHTTP(rec, req)
J.str(rec.Body.String(), "host") == "example.test:8080"
J.int(rec.Body.String(), "n") == 0
J.bool(rec.Body.String(), "b") == false
J.float(rec.Body.String(), "f") == 1.5
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/h", strings.NewReader("{}")))
J.int(rec.Body.String(), "n") == 7
J.bool(rec.Body.String(), "b") == true
}
`
	transpileAndGoTest(t, src, "hx")
	st := `M rx
I database/sql
T Item(id:i,title:s,order:i)
VAR db:*sql.DB
STORE Item in db as "items"
`
	ast, err := parser.Parse(st, "rx.dens")
	if err != nil {
		t.Fatal(err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.GoSource, `\"order\" INTEGER NOT NULL DEFAULT 0`) || !strings.Contains(out.GoSource, `\"order\"=?`) {
		t.Fatalf("STORE did not quote the reserved column name")
	}
	if strings.Contains(out.GoSource, "title TEXT") == false {
		t.Fatalf("STORE must leave ordinary column names unquoted")
	}
}

// HEAD method, wildcard /:key... catch-all path, raw []byte/XML error responses, and ctx.Out[":status"] override.
func TestV096HeadWildcardRawXMLAndStatus(t *testing.T) {
	src := `M s3base
I net/http/httptest
HTTP * [lock]
HTTP HEAD /b/:bucket/:key... headObj [as application/xml]
HTTP GET /b/:bucket/:key... getObj [as application/xml]
F init(){
HTTPErrorBody = xmlErr
}
F xmlErr(status:i,msg:s)->any{
R "<Error><Code>" + msg + "</Code></Error>"
}
F headObj(ctx:ReqCtx)->?any{
FAIL ctx.Params["key"] == "missing" 404 "NoSuchKey"
ctx.Out["ETag"] = "\"abc\""
R nil
}
F getObj(ctx:ReqCtx)->?any{
FAIL ctx.Params["key"] == "missing" 404 "NoSuchKey"
if ctx.Query["range"] == "1" {
ctx.Out[":status"] = "206"
R []byte("part")
}
R "<Ok>" + ctx.Params["bucket"] + "/" + ctx.Params["key"] + "|" + ctx.RawQuery + "</Ok>"
}
TEST raw{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/b/myb/a/b/c.txt?list=2", nil))
rec.Code == 200
rec.Body.String() == "<Ok>myb/a/b/c.txt|list=2</Ok>"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/b/myb/a/b/c.txt?range=1", nil))
rec.Code == 206
rec.Body.String() == "part"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/b/myb/missing", nil))
rec.Code == 404
rec.Body.String() == "<Error><Code>NoSuchKey</Code></Error>"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("HEAD", "/b/myb/a/b.txt", nil))
rec.Code == 200
rec.Header().Get("ETag") == "\"abc\""
rec.Body.String() == ""
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("HEAD", "/b/myb/missing", nil))
rec.Code == 404
rec.Body.String() == ""
}
`
	transpileAndGoTest(t, src, "s3base")
}

// [stream] upload via ctx.BodyReader, streaming download via io.ReadCloser, multi-var `var a, b T`, and lowercase x-* header casing.
func TestV097StreamVarMultiAndRawHeaders(t *testing.T) {
	src := `M strm
I io
I net/http/httptest
HTTP PUT /up upload [as application/octet-stream] [stream]
HTTP GET /down download [as application/octet-stream]
F upload(ctx:ReqCtx)->?any{
var a, b int
if true {
a = 2
b = 3
}
data := io.ReadAll(ctx.BodyReader)!
ctx.Out["x-amz-meta-key1"] = "val1"
R fmt.Sprintf("%d:%s:%d", len(ctx.Body), string(data), a+b)
}
F download(ctx:ReqCtx)->any{
ctx.Out["x-amz-meta-lower"] = "ok"
R io.NopCloser(strings.NewReader("streamed-bytes"))
}
TEST strm{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/up", strings.NewReader("hello")))
rec.Code == 200
rec.Body.String() == "0:hello:5"
rec.Header()["x-amz-meta-key1"][0] == "val1"
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/down", nil))
rec.Code == 200
rec.Body.String() == "streamed-bytes"
rec.Header()["x-amz-meta-lower"][0] == "ok"
}
`
	transpileAndGoTest(t, src, "strm")
}

// v0.9.6 (found writing examples/google_login): an explicit `I crypto/rand` is not shadowed by the auto-import of
// math/rand, and TEST blocks can use the packages the file imports explicitly (plus url, base64, sha256, hex).
func TestV096ExplicitImportsAndTestImports(t *testing.T) {
	src := `M ix
I crypto/rand
I crypto/rsa
F tok()->s{
b := make([]byte, 4)
_, _ = rand.Read(b)
R hex.EncodeToString(b)
}
TEST ix{
len(tok()) == 8
key, _ := rsa.GenerateKey(rand.Reader, 1024)
key != nil
sum := sha256.Sum256([]byte("a"))
len(sum) == 32
u, _ := url.Parse("http://x.test/p?q=1")
u.Query().Get("q") == "1"
base64.RawURLEncoding.EncodeToString([]byte("a")) == "YQ"
}
`
	transpileAndGoTest(t, src, "ix")
}

// the documented form `[as text/html]` sets the content type and writes the string as is (not JSON-encoded).
func TestV096HTTPAsBracket(t *testing.T) {
	src := `M asx
I net/http/httptest
HTTP GET /page page [as text/html]
F page()->any{
R "<b>hi</b>"
}
TEST asx{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/page", nil))
rec.Header().Get("Content-Type") == "text/html"
rec.Body.String() == "<b>hi</b>"
}
`
	transpileAndGoTest(t, src, "asx")
}

// v0.9.8: HTTPErrorBodyCtx builds the error body with access to ctx and can set response headers.
func TestV098HTTPErrorBodyCtx(t *testing.T) {
	src := `M ectx
I net/http/httptest
HTTP GET /boom boom [as application/xml]
F init(){
HTTPErrorBodyCtx = errCtx
}
F errCtx(ctx:ReqCtx,status:i,msg:s)->any{
ctx.Out["x-request-id"] = "rid-1"
R "<Error>" + msg + "|rid-1</Error>"
}
F boom(ctx:ReqCtx)->?any{
FAIL true 400 "Bad"
R ""
}
TEST ectx{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
rec.Code == 400
rec.Body.String() == "<Error>Bad|rid-1</Error>"
rec.Header()["x-request-id"][0] == "rid-1"
}
`
	transpileAndGoTest(t, src, "ectx")
}

// v0.9.9: on Postgres the free WHERE clause of List<T>/Count<T> is written with '?' and rewritten to $1, $2, ...
// (found by running Todo-Backend on a real Postgres 16; '?' inside string literals stays untouched).
func TestV099PostgresListWherePlaceholders(t *testing.T) {
	src := `M pgw
I database/sql
VAR pgdb:*sql.DB
T Row(id:i,name:s,total:i,active:b)
STORE Row in pgdb as "rows" dialect=postgres
TEST pgw{
_pgPlaceholders("id=? AND name='a?b' AND x>?") == "id=$1 AND name='a?b' AND x>$2"
_pgPlaceholders("ORDER BY id") == "ORDER BY id"
}
`
	out := transpileAndGoTest(t, src, "pgw")
	if !strings.Contains(out.GoSource, "w = _pgPlaceholders(w)") {
		t.Fatalf("List/Count must rewrite placeholders for postgres, got:\n%s", out.GoSource)
	}
	if !strings.Contains(out.GoSource, "total BIGINT NOT NULL DEFAULT 0") || !strings.Contains(out.GoSource, "active INTEGER NOT NULL DEFAULT 0") {
		t.Fatalf("postgres STORE must map int (64-bit in Go) to BIGINT and bool to INTEGER, got:\n%s", out.GoSource)
	}
}

// v0.9.9: ctx.Form / ctx.FormAll (urlencoded + multipart text fields) and X.* (XML twin of J.*).
func TestV099FormAndXML(t *testing.T) {
	src := `M formxml
I net/http/httptest
HTTP POST /login login
HTTP POST /del del
F login(ctx:ReqCtx)->?any{
R J.obj("user", ctx.Form["user"], "tags", ctx.FormAll["tag"], "n", len(ctx.FormAll["tag"]))
}
F del(ctx:ReqCtx)->?any{
FAIL !X.valid(ctx.Body) 400 "bad xml"
R J.obj("keys", X.strs(ctx.Body, "Object.Key"), "quiet", X.bool(ctx.Body, "Quiet", false), "ver", X.str(ctx.Body, "Object@v", "none"))
}
TEST fx{
x := "<Delete xmlns=\"http://s3\"><Quiet>true</Quiet><Object v=\"2\"><Key>a&amp;b</Key></Object><Object><Key>c</Key></Object></Delete>"
X.valid(x)
X.strs(x, "Object.Key")[0] == "a&b"
X.count(x, "Object") == 2
X.str(x, "Object@v") == "2"
X.bool(x, "Quiet") == true
X.int(x, "Missing", 7) == 7
X.has(x, "Object.Key")
X.has(x, "Nope") == false
X.valid("<a><b></a>") == false
X.valid("") == false
X.esc("a<b&c") == "a&lt;b&amp;c"
mux := http.NewServeMux()
RegisterRoutes(mux)
req := httptest.NewRequest("POST", "http://t/login", strings.NewReader("user=ana&tag=a&tag=b%20c"))
req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, req)
rec.Code == 200
J.str(rec.Body.String(), "user") == "ana"
J.int(rec.Body.String(), "n") == 2
J.strs(rec.Body.String(), "tags")[1] == "b c"
mp := "--B\r\nContent-Disposition: form-data; name=\"user\"\r\n\r\nbob\r\n--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"x.txt\"\r\n\r\nDATA\r\n--B--\r\n"
req = httptest.NewRequest("POST", "http://t/login", strings.NewReader(mp))
req.Header.Set("Content-Type", "multipart/form-data; boundary=B")
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, req)
J.str(rec.Body.String(), "user") == "bob"
req = httptest.NewRequest("POST", "http://t/del", strings.NewReader(x))
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, req)
rec.Code == 200
J.strs(rec.Body.String(), "keys")[1] == "c"
J.bool(rec.Body.String(), "quiet") == true
req = httptest.NewRequest("POST", "http://t/del", strings.NewReader("<a>"))
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, req)
rec.Code == 400
}
`
	transpileAndGoTest(t, src, "formxml")
}

// v0.9.9: J.kind reports the JSON type at a path, so a handler can reject {"title": 5} (J.str is lenient: 5 -> "5").
func TestV099JKind(t *testing.T) {
	src := `M jkind
F kind(in:s,path:s)->s{
R J.kind(in, path)
}
TEST k{
in := "{\"s\":\"a\",\"n\":5,\"b\":true,\"z\":null,\"o\":{\"x\":1},\"a\":[1]}"
kind(in, "s") == "string"
kind(in, "n") == "number"
kind(in, "b") == "bool"
kind(in, "z") == "null"
kind(in, "o") == "object"
kind(in, "a") == "array"
kind(in, "nope") == "absent"
kind(in, "o.x") == "number"
J.str(in, "n") == "5"
}
`
	transpileAndGoTest(t, src, "jkind")
}

// v0.9.9: Get/List/Count have *Tx variants, so reads inside `TX in db { }` use the transaction's own connection
// (a read through the global db would deadlock when the pool is limited to one connection, as recommended for SQLite).
func TestV099StoreTxReaders(t *testing.T) {
	src := `M txr
I database/sql
VAR db:*sql.DB
T Row(id:i,n:i)
STORE Row in db as "rows"
`
	ast, err := parser.Parse(src, "txr.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	for _, want := range []string{
		"type _densQuerier interface", "func GetRow(id int) (Row, error)", "func GetRowTx(tx *sql.Tx, id int) (Row, error)",
		"func ListRow(whereSQL string, args ...any) ([]Row, error)", "func ListRowTx(tx *sql.Tx, whereSQL string, args ...any) ([]Row, error)",
		"func CountRow(whereSQL string, args ...any) (int, error)", "func CountRowTx(tx *sql.Tx, whereSQL string, args ...any) (int, error)",
		"return getRowQ(tx, id)", "x.QueryRow(", "x.Query(q, args...)",
	} {
		if !strings.Contains(out.GoSource, want) {
			t.Fatalf("STORE Tx readers: missing %q in generated Go:\n%s", want, out.GoSource)
		}
	}
}

// v0.9.9: STORE dialect=mysql (also "mariadb"): AUTO_INCREMENT key, BIGINT/DOUBLE/LONGTEXT columns, backtick-quoted
// reserved names, LastInsertId instead of RETURNING. Verified against MySQL 9.7 (all column kinds, NULL, TX).
func TestV099StoreMySQLDialect(t *testing.T) {
	src := `M my
I database/sql
VAR db:*sql.DB
T Row(id:i,n:i64,ok:b,x:f,name:s,order:i)
STORE Row in db as "rows" dialect=mysql
`
	ast, err := parser.Parse(src, "my.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	for _, want := range []string{
		"id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY", "n BIGINT NOT NULL DEFAULT 0", "x DOUBLE NOT NULL DEFAULT 0",
		"name LONGTEXT NOT NULL DEFAULT ('')", "`order` BIGINT NOT NULL DEFAULT 0", "LastInsertId()",
	} {
		if !strings.Contains(out.GoSource, want) {
			t.Fatalf("mysql STORE: missing %q in generated Go:\n%s", want, out.GoSource)
		}
	}
	if strings.Contains(out.GoSource, "RETURNING") || strings.Contains(out.GoSource, "$1") {
		t.Fatalf("mysql STORE must not use RETURNING or $n placeholders")
	}
}

// SSE: [sse] routes get a non-nil ctx.SSE that streams multiple flushed events (with lazy headers);
// pre-flush failures fall back cleanly to JSON errors; routes without [sse] get a nil ctx.SSE
// whose methods are safe no-ops (never panic) and return a clear error.
func TestSSERouteStreamsEventsAndIsNilSafeElsewhere(t *testing.T) {
	src := `M sse1
I net/http/httptest
HTTP GET /events tick [sse]
HTTP GET /fail failBefore [sse]
HTTP GET /plain plain
F tick(ctx:ReqCtx)->?any{
ctx.SSE.Comment("keepalive")
ctx.SSE.Send("tick", map[string]any{"n": 1})
ctx.SSE.Send("", map[string]any{"n": 2})
R nil
}
F failBefore(ctx:ReqCtx)->?any{
FAIL true 400 "bad input"
R nil
}
F plain(ctx:ReqCtx)->?any{
err := ctx.SSE.Send("x", 1)
R map[string]any{"err": err.Error()}
}
TEST sse1{
mux := http.NewServeMux()
RegisterRoutes(mux)
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/events", nil))
rec.Code == 200
rec.Header().Get("Content-Type") == "text/event-stream; charset=utf-8"
rec.Header().Get("Cache-Control") == "no-cache"
rec.Body.String() == ": keepalive\n\nevent: tick\ndata: {\"n\":1}\n\ndata: {\"n\":2}\n\n"
rec.Flushed == true
rec2 := httptest.NewRecorder()
mux.ServeHTTP(rec2, httptest.NewRequest("GET", "/plain", nil))
rec2.Code == 200
rec2.Body.String() == "{\"err\":\"SSE: route is missing [sse]\"}\n"
rec3 := httptest.NewRecorder()
mux.ServeHTTP(rec3, httptest.NewRequest("GET", "/fail", nil))
rec3.Code == 400
rec3.Header().Get("Content-Type") == "application/json"
rec3.Header().Get("Cache-Control") == ""
}
`
	transpileAndGoTest(t, src, "sse1")
}

// AUTH.signTTL/verify: a token signed with a positive TTL expires after it elapses, while the
// pre-existing AUTH.sign (TTL=0 via signTTL) keeps never expiring, so no existing program breaks.
func TestAuthSignTTLExpiresVerifyChecksExp(t *testing.T) {
	src := `M auth1
I time
F init(){
AUTH.setSecret("s3cr3t")
}
TEST auth1{
tok := AUTH.signTTL("u1", "USER", "", 1, "")
ctx, err := AUTH.verify(tok, "")
ctx.UserId == "u1"
err == nil
time.Sleep(1200 * time.Millisecond)
_, err2 := AUTH.verify(tok, "")
err2 != nil
forever := AUTH.sign("u3", "USER", "", "")
ctx3, err3 := AUTH.verify(forever, "")
ctx3.UserId == "u3"
err3 == nil
}
`
	transpileAndGoTest(t, src, "auth1")
}
