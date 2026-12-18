package eval

import (
	"fmt"
	"testing"
	"time"
)

func TestHiddenTournamentTable(t *testing.T) {
	empty := TallyTournament([]string{"", "   ", "bad;line", ";B;win", "A;A;win", "A;B;tie"})
	if len(empty) != 0 {
		t.Fatalf("expected empty on malformed input, got %v", empty)
	}

	matches := []string{
		"  Allegoric Alaskans;Blithering Badgers;win  ",
		"Devastating Donkeys;Courageous Californians;draw",
		"Devastating Donkeys;Allegoric Alaskans;win",
		"Courageous Californians;Blithering Badgers;loss",
		"invalid;row",
		"Blithering Badgers;Devastating Donkeys;loss",
		"Allegoric Alaskans;Courageous Californians;win",
	}
	got := TallyTournament(matches)
	want := []string{
		"Devastating Donkeys|3|2|1|0|7",
		"Allegoric Alaskans|3|2|0|1|6",
		"Blithering Badgers|3|1|0|2|3",
		"Courageous Californians|3|0|1|2|1",
	}
	if len(got) != len(want) {
		t.Fatalf("len got %d want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row[%d] got %q want %q", i, got[i], want[i])
		}
	}

	ties := TallyTournament([]string{"Zebras;Bears;draw", "Alphas;Tigers;draw"})
	wantTies := []string{"Alphas|1|0|1|0|1", "Bears|1|0|1|0|1", "Tigers|1|0|1|0|1", "Zebras|1|0|1|0|1"}
	if len(ties) != 4 {
		t.Fatalf("ties len got %d want 4", len(ties))
	}
	for i := range wantTies {
		if ties[i] != wantTies[i] {
			t.Fatalf("tie[%d] got %q want %q", i, ties[i], wantTies[i])
		}
	}

	t0 := time.Now()
	acc := 0
	for i := 0; i < 5000; i++ {
		acc += len(TallyTournament(matches))
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc != 20000 {
		t.Fatalf("bench sanity: %d", acc)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}