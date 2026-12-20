package graph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenCounterConservative(t *testing.T) {
	densSnippet := `FAIL x == nil || y != "" 422 => fmt.Sprintf("%s:%d", x.Name, y) ?? "none"`
	got := CountTokensConservative(densSnippet)
	naive := len(densSnippet) / 4
	if got <= naive {
		t.Fatalf("expected conservative token estimate > naive char/4 (%d) on punctuation-dense Dens, got %d", naive, got)
	}
	if CountTokensConservative("   \n\t ") != 0 {
		t.Fatalf("expected 0 tokens for whitespace")
	}
}

func TestContractCardHonestyPartialRawGo(t *testing.T) {
	tmp := t.TempDir()
	src := `M eval
I fmt
USE "github.com/example/extpkg"

T Item(id:i, title:s)
STORE Item in db as "items"

F pureSave(it:Item)->?i {
	FAIL it.Title == "" 400 "missing title"
	FAIL it.Id <= 0 404 "not found"
	TX {
		SaveItem(it)!
	}
	R it.Id
}

F noFailPure(x:i)->i {
	R x + 1
}

F rawCallHelper(x:s)->?s {
	var rawBuf = extpkg.Transform(x)
	R rawBuf
}
`
	if err := os.WriteFile(filepath.Join(tmp, "app.dens"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cards, err := BuildContractCards(tmp)
	if err != nil {
		t.Fatalf("BuildContractCards failed: %v", err)
	}

	cPure := cards["pureSave"]
	if cPure == nil {
		t.Fatalf("missing pureSave card")
	}
	for _, want := range []string{"fails=[400,404,err]", "store=[SaveItem]", "tx=yes"} {
		if !strings.Contains(cPure.Formatted, want) {
			t.Errorf("pureSave card missing %q: %s", want, cPure.Formatted)
		}
	}
	if cPure.Partial || strings.Contains(cPure.Formatted, "partial") {
		t.Errorf("pureSave should NOT be marked partial: %s", cPure.Formatted)
	}

	cNoFail := cards["noFailPure"]
	if cNoFail == nil || !strings.Contains(cNoFail.Formatted, "fails=[]") || cNoFail.Partial {
		t.Errorf("noFailPure card should unambiguously show fails=[] and non-partial: %+v", cNoFail)
	}

	cRaw := cards["rawCallHelper"]
	if cRaw == nil {
		t.Fatalf("missing rawCallHelper card")
	}
	if !cRaw.Partial || !strings.Contains(cRaw.Formatted, "partial (raw Go)") {
		t.Errorf("rawCallHelper MUST carry explicit `partial (raw Go)` marker: %s", cRaw.Formatted)
	}
}

func TestQuantizedBudgetAndEditSigPriority(t *testing.T) {
	tmp := t.TempDir()
	src := `M eval

T Order(id:i, status:s)

F leafHelper(x:i)->i {
	// Helper with enough body lines to occupy noticeable budget
	a := x + 1
	b := a * 2
	c := b + 3
	R c
}

F targetFn(o:Order)->?i {
	FAIL o.Id <= 0 422 "bad id"
	v := leafHelper(o.Id)
	R v + 10
}

F callerAlpha(o:Order)->i {
	res, err := targetFn(o)
	if err != nil {
		R -1
	}
	extra := res + 100
	R extra
}

F callerBeta(o:Order)->i {
	v, _ := targetFn(o)
	R v * 2
}
`
	if err := os.WriteFile(filepath.Join(tmp, "mod.dens"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	g, err := Build(tmp)
	if err != nil {
		t.Fatalf("graph.Build: %v", err)
	}

	// Strict tight budget must never be exceeded and must emit Omitted manifest
	tight, err := g.ExtractQuantized("targetFn", QuantizedOpts{Budget: 120})
	if err != nil {
		t.Fatalf("ExtractQuantized tight: %v", err)
	}
	if tight.UsedTokens > 120 {
		t.Fatalf("tight budget exceeded: used=%d budget=120", tight.UsedTokens)
	}
	if len(tight.Omitted) == 0 {
		t.Fatalf("expected omitted nodes under tight budget 120")
	}

	// Default mode prioritizes types -> callees -> callers
	defRes, err := g.ExtractQuantized("targetFn", QuantizedOpts{Budget: 350, EditSig: false})
	if err != nil {
		t.Fatalf("ExtractQuantized default: %v", err)
	}
	if defRes.UsedTokens > 350 {
		t.Fatalf("budget exceeded: used=%d", defRes.UsedTokens)
	}

	// --edit-sig prioritizes callers FIRST inside budget
	editRes, err := g.ExtractQuantized("targetFn", QuantizedOpts{Budget: 260, EditSig: true})
	if err != nil {
		t.Fatalf("ExtractQuantized edit-sig: %v", err)
	}
	if editRes.UsedTokens > 260 {
		t.Fatalf("edit-sig budget exceeded: used=%d", editRes.UsedTokens)
	}
	if len(editRes.Items) < 2 || editRes.Items[1].Role != "caller" {
		t.Fatalf("expected Hop-1 caller immediately after target under --edit-sig, got: %+v", editRes.Items)
	}
	formatted := FormatQuantized(editRes)
	if !strings.Contains(formatted, "EDIT-SIG (CALLERS-FIRST)") || !strings.Contains(formatted, "[HOP-0 LOD-0 TARGET") {
		t.Errorf("unexpected FormatQuantized header:\n%s", formatted)
	}
}

func TestQuantizedOnRealS3Server(t *testing.T) {
	s3Dir := filepath.Join("..", "..", "examples", "s3_server")
	g, err := Build(s3Dir)
	if err != nil {
		t.Fatalf("graph.Build(s3_server): %v", err)
	}
	res, err := g.ExtractQuantized("putKey", QuantizedOpts{Budget: 1200})
	if err != nil {
		t.Fatalf("ExtractQuantized(putKey): %v", err)
	}
	if res.UsedTokens > 1200 {
		t.Fatalf("s3_server quantized exceeded budget: used=%d > 1200", res.UsedTokens)
	}
	savedPct := (1.0 - float64(res.UsedTokens)/float64(res.FullRepoTokens)) * 100.0
	t.Logf("s3_server putKey: %d/%d tokens (%.1f%% saved), %d items included, %d omitted",
		res.UsedTokens, res.FullRepoTokens, savedPct, len(res.Items), len(res.Omitted))
	if savedPct < 75.0 {
		t.Fatalf("expected >75%% savings on s3_server, got %.1f%%", savedPct)
	}
}
