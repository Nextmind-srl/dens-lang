package graph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraphNoStringFalseDepsAndFSMWrites(t *testing.T) {
	src := `M demo
FSM JobSt(Queued->Done)
T Job(id:i,status:JobSt)
F helper(x:i)->i{
	if x > 0 {
		return x + 1
	}
	return 0
}
F buildPrompt()->s{
	return "Do NOT write main() or helper() in string"
}
F mutateDirect(j:Job)->Job{
	j.Status = Done
	return j
}
F main(){
	_ = helper(1)
}
`
	fp := filepath.Join(t.TempDir(), "sample.dens")
	if err := os.WriteFile(fp, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	g, err := Build(fp)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	// 1. String literals must NOT create false dependencies
	bp := g.Nodes["buildPrompt"]
	if bp == nil {
		t.Fatalf("missing buildPrompt node")
	}
	if len(bp.Deps) != 0 {
		t.Fatalf("expected 0 deps for buildPrompt (string-only refs), got %v", bp.Deps)
	}

	// 2. Indentation preserved byte-for-byte
	hlp := g.Nodes["helper"]
	if !strings.Contains(hlp.Source, "\t\treturn x + 1") {
		t.Fatalf("expected preserved tabs in helper.Source, got:\n%s", hlp.Source)
	}
	if hlp.Signature != "F helper(x:i)->i" {
		t.Fatalf("unexpected signature: %q", hlp.Signature)
	}

	// 3. Direct FSM field write tracked
	mut := g.Nodes["mutateDirect"]
	if len(mut.WritesFSM) != 1 || mut.WritesFSM[0] != "JobSt.Status" {
		t.Fatalf("expected WritesFSM=[JobSt.Status], got %v", mut.WritesFSM)
	}

	// 4. Callers finds both function callers and FSM writers
	callersH, err := g.Callers("helper")
	if err != nil || len(callersH) != 1 || callersH[0].ID != "main" {
		t.Fatalf("expected callers(helper)=[main], got %v err=%v", callersH, err)
	}
	callersFSM, err := g.Callers("JobSt")
	if err != nil {
		t.Fatalf("callers(JobSt) err=%v", err)
	}
	foundMut := false
	for _, n := range callersFSM {
		if n.ID == "mutateDirect" {
			foundMut = true
		}
	}
	if !foundMut {
		t.Fatalf("expected mutateDirect in callers(JobSt), got %v", callersFSM)
	}
}

func TestGraphQueryAndHTTPDefaults(t *testing.T) {
	src := `M api
T Row(id:i,name:s)
QUERY listRows(lim:i)->[]Row in db "SELECT id, name FROM rows LIMIT :lim"
HTTP * [lock]
HTTP G /rows handleRows
F handleRows()->?[]Row{
	rows := listRows(10)!
	R rows
}
`
	fp := filepath.Join(t.TempDir(), "api.dens")
	if err := os.WriteFile(fp, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	g, err := Build(fp)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	q := g.Nodes["listRows"]
	if q == nil || q.Kind != "QUERY" {
		t.Fatalf("expected QUERY node listRows, got %+v", q)
	}
	if len(q.Deps) != 1 || q.Deps[0] != "Row" {
		t.Fatalf("expected listRows deps=[Row], got %v", q.Deps)
	}
	ctxNodes, err := g.ExtractContext("handleRows")
	if err != nil {
		t.Fatalf("ExtractContext(handleRows) failed: %v", err)
	}
	ids := map[string]bool{}
	for _, n := range ctxNodes {
		ids[n.ID] = true
	}
	if !ids["listRows"] || !ids["Row"] {
		t.Fatalf("expected listRows and Row in handleRows context, got %v", ids)
	}
	httpDef := g.Nodes["HTTP_DEFAULTS_api"]
	if httpDef == nil || httpDef.Kind != "HTTP_DEFAULTS" || !strings.Contains(httpDef.Source, "HTTP * [lock]") {
		t.Fatalf("expected HTTP_DEFAULTS_api node, got %+v", httpDef)
	}
	rCtx, err := g.ExtractContext("HTTP_GET_handleRows")
	if err != nil {
		t.Fatalf("ExtractContext(HTTP_GET_handleRows) failed: %v", err)
	}
	foundDef := false
	for _, n := range rCtx {
		if n.ID == "HTTP_DEFAULTS_api" {
			foundDef = true
		}
	}
	if !foundDef {
		t.Fatalf("expected HTTP_DEFAULTS_api in HTTP route context")
	}
}
