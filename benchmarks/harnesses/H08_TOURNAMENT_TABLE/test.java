import java.util.*;

public class HarnessTest {
    public static void main(String[] args) {
        List<String> empty = Solution.tallyTournament(Arrays.asList("", "   ", "bad;line", ";B;win", "A;A;win", "A;B;tie"));
        if (!empty.isEmpty()) {
            throw new AssertionError("expected empty, got " + empty);
        }

        List<String> matches = Arrays.asList(
            "  Allegoric Alaskans;Blithering Badgers;win  ",
            "Devastating Donkeys;Courageous Californians;draw",
            "Devastating Donkeys;Allegoric Alaskans;win",
            "Courageous Californians;Blithering Badgers;loss",
            "invalid;row",
            "Blithering Badgers;Devastating Donkeys;loss",
            "Allegoric Alaskans;Courageous Californians;win"
        );
        List<String> got = Solution.tallyTournament(matches);
        List<String> want = Arrays.asList(
            "Devastating Donkeys|3|2|1|0|7",
            "Allegoric Alaskans|3|2|0|1|6",
            "Blithering Badgers|3|1|0|2|3",
            "Courageous Californians|3|0|1|2|1"
        );
        if (!got.equals(want)) {
            throw new AssertionError("got " + got + " want " + want);
        }

        List<String> ties = Solution.tallyTournament(Arrays.asList("Zebras;Bears;draw", "Alphas;Tigers;draw"));
        List<String> wantTies = Arrays.asList(
            "Alphas|1|0|1|0|1",
            "Bears|1|0|1|0|1",
            "Tigers|1|0|1|0|1",
            "Zebras|1|0|1|0|1"
        );
        if (!ties.equals(wantTies)) {
            throw new AssertionError("ties got " + ties);
        }

        long t0 = System.nanoTime();
        int acc = 0;
        for (int i = 0; i < 5000; i++) {
            acc += Solution.tallyTournament(matches).size();
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc != 20000) throw new AssertionError("bench sanity");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}