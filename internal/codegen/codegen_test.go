package codegen_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nextmind-srl/dens-lang/internal/codegen"
	"github.com/Nextmind-srl/dens-lang/internal/graph"
	"github.com/Nextmind-srl/dens-lang/internal/parser"
)

func TestGoldenBillingTranspileAndGoTest(t *testing.T) {
	src := `M billing
T Order(code:s[len>2],amount:f[>0],status:OrderState)
FSM OrderState(Nuovo->Pagato|Annullato,Pagato->Spedito|Rimborsato,Spedito->Consegnato)
F discount(a:f)->f{
R ? a>=500=>0.20 | a>=100=>0.10 | _=>0.0
}
F totalPaid(orders:[]Order)->f{
R orders | ?(.status==Pagato) | @(.amount*(1-discount(.amount))) | sum
}
TEST billing{
discount(600)==0.20
discount(150)==0.10
discount(50)==0.0
Order{Code:"ORD1",Amount:200,Status:Pagato}.Validate()!ok
Order{Code:"A",Amount:200,Status:Pagato}.Validate()!err
Pagato.CanTransition(Spedito)!ok
Nuovo.CanTransition(Consegnato)!err
totalPaid([]Order{{Code:"O1",Amount:500,Status:Pagato},{Code:"O2",Amount:100,Status:Nuovo}})==400
}
`
	ast, err := parser.Parse(src, "billing.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	if !strings.Contains(out.GoSource, "func (v Order) Validate() error") {
		t.Fatalf("missing Validate method")
	}
	if !strings.Contains(out.GoSource, "CanTransition") {
		t.Fatalf("missing CanTransition method")
	}

	// Actually compile & execute `go test` on the generated Go!
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module billing_tmp\n\ngo 1.27\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "billing.go"), []byte(out.GoSource), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "billing_test.go"), []byte(out.TestSource), 0644)
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = tmp
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated go test failed: %v\n%s", err, string(b))
	}

	// Test surgical graph context extraction
	fp := filepath.Join(tmp, "billing.dens")
	_ = os.WriteFile(fp, []byte(src), 0644)
	g, err := graph.Build(fp)
	if err != nil {
		t.Fatalf("graph build failed: %v", err)
	}
	ctxNodes, err := g.ExtractContext("totalPaid")
	if err != nil {
		t.Fatalf("ExtractContext failed: %v", err)
	}
	if len(ctxNodes) < 4 {
		t.Fatalf("expected >=4 context nodes (OrderState, Order, discount, totalPaid), got %d", len(ctxNodes))
	}
}

func TestGoInteropImportsAndRawGoBlock(t *testing.T) {
	src := `M interopunit
I strings
USE "encoding/json" as jsn
GO {
func helperRaw(s string) string {
	if len(s) > 0 {
		return strings.ToUpper(s)
	}
	return ""
}
}
F encodeUpper(v:s)->?s{
out := ""
GO {
if v != "" {
	out = helperRaw(v)
} else {
	out = "EMPTY"
}
}
b=jsn.Marshal(out)!
R string(b)
}
TEST interopUnit{
got, err := encodeUpper("dens")
if err != nil || got != "\"DENS\"" { t.Fatalf("unexpected: %q %v", got, err) }
}
`
	ast, err := parser.Parse(src, "interop_unit.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	if !strings.Contains(out.GoSource, `jsn "encoding/json"`) {
		t.Fatalf("missing aliased import in generated Go:\n%s", out.GoSource)
	}
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module interop_unit_tmp\n\ngo 1.27\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "interop.go"), []byte(out.GoSource), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "interop_test.go"), []byte(out.TestSource), 0644)
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = tmp
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated go test failed: %v\n%s", err, string(b))
	}
}

func TestDensV2Features(t *testing.T) {
	src := `M v2unit
I math
I database/sql
VAR fakeDB:*sql.DB
FSM St(Open->Closed)
T Entry(id:i,email:s,score:i,active:b,st:St)
STORE Entry in fakeDB as "entries"
F risky(ok:b)->?i{
if !ok { return 0, errors.New("boom") }
R 42
}
F testInlineCatch(ok:b)->s{
v := risky(ok) !! e => return "ERR:" + e.Error()
R "OK:" + J.encode(J.obj("v", v))
}
F testColonBang(ok:b)->?i{
v := risky(ok)!
R v + 1
}
F testPipeAndStrings(xs:[]Entry)->i{
valid := xs | ?(strings.HasSuffix(.email, ".com") && .active) | collect
tot := valid | @(.score) | sum
R tot
}
F testSpawnAndBuiltins(url:s)->s{
var wg sync.WaitGroup
wg.Add(1)
spawn {
	wg.Done()
}
wg.Wait()
payload := J.obj("items", J.arr("a", "b"), "n", 7)
res := NET.post(url, payload, NET.hdr("X-Test", "1"), 5) !! e => return "NET_ERR:" + e.Error()
R J.str(res.Body, "reply.0.msg") + ":" + J.encode(SH.has("go"))
}
F testMultiLineGuardAndTuple(x:i) -> (f, i) {
	rate := testMultiGuard(x)
	R rate, x * 2
}
F testMultiGuard(x:i) -> f {
	R ? x >= 100 => 0.25 |
		x >= 50 => 0.10 |
		_ => 0.0
}
TEST v2Features{
r1, d1 := testMultiLineGuardAndTuple(120)
if r1 != 0.25 || d1 != 240 { t.Fatalf("tuple/multiline guard: %v %v", r1, d1) }
testInlineCatch(true)=="OK:{\"v\":42}"
testInlineCatch(false)=="ERR:boom"
v, err := testColonBang(true)
if err != nil || v != 43 { t.Fatalf("colon bang: %d %v", v, err) }
items := []Entry{{Email: "a@x.com", Score: 10, Active: true}, {Email: "b@x.org", Score: 99, Active: true}, {Email: "c@y.com", Score: 15, Active: true}}
testPipeAndStrings(items)==25
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{\"reply\":[{\"msg\":\"pong\"}]}"))
}))
defer srv.Close()
testSpawnAndBuiltins(srv.URL)=="pong:true"
}
`
	ast, err := parser.Parse(src, "v2_unit.dens")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	out, err := codegen.Generate(ast)
	if err != nil {
		t.Fatalf("codegen failed: %v", err)
	}
	if !strings.Contains(out.GoSource, "//line v2_unit.dens:") {
		t.Fatalf("missing //line source map directive:\n%s", out.GoSource)
	}
	if !strings.Contains(out.GoSource, "func SaveEntry(") || !strings.Contains(out.GoSource, "func ListEntry(") {
		t.Fatalf("missing STORE generated CRUD functions:\n%s", out.GoSource)
	}
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module v2_unit_tmp\n\ngo 1.27\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "v2.go"), []byte(out.GoSource), 0644)
	_ = os.WriteFile(filepath.Join(tmp, "v2_test.go"), []byte(out.TestSource), 0644)
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = tmp
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated go test failed: %v\n%s\n--- GO ---\n%s", err, string(b), out.GoSource)
	}
}
