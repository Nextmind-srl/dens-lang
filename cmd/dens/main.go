package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Nextmind-srl/dens-lang/internal/codegen"
	"github.com/Nextmind-srl/dens-lang/internal/graph"
	"github.com/Nextmind-srl/dens-lang/internal/parser"
	"github.com/Nextmind-srl/dens-lang/internal/parser2"
	"github.com/Nextmind-srl/dens-lang/internal/sdkgen"
	"github.com/Nextmind-srl/dens-lang/internal/webserver"
)

// version is set at build time for the release binaries: go build -ldflags "-X main.version=0.9.0-rc.8".
var version string

var reReleaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-(rc|beta|alpha)\.\d+)?$`)

// appVersion: the -ldflags value if present; else the module version when installed with
// `go install github.com/Nextmind-srl/dens-lang/cmd/dens@vX.Y.Z`; else a marker for a source build.
func appVersion() string {
	if version != "" {
		return version
	}
	// only a real release tag counts: a pseudo-version ("v0.9.0-rc.8.0.2026...+dirty") from a local build does not
	if bi, ok := debug.ReadBuildInfo(); ok && reReleaseTag.MatchString(bi.Main.Version) {
		return strings.TrimPrefix(bi.Main.Version, "v")
	}
	return "0.9.0-rc.8+src"
}

func usage() {
	fmt.Printf(`⚡ Dens v%s — AI-Native Dense Language Transpiler & Web Application Server
Universal Pure Go (%s/%s · Zero CGo)

Comandi:
  dens fmt     <file_or_dir> [--check] [--stdout] Normalizza i file .dens nella forma canonica unica (HTTP GET/POST/..., import, indentazione)
  dens check   <file_or_dir> [--allow-races] Analisi statica pre-transpilazione (parser v2, diagnostica stile Nim + E001-E019)
  dens emit    <file_or_dir> [--clean] [--legacy] Stampa il codice Go idiomatico (gofmt) generato (parser v2 default, senza //line)
  dens build   <file_or_dir> [-o <bin>] [--legacy] [--allow-races] Transpila (singolo file o cartella multi-file), go test e go build
  dens test    <file_or_dir> [--legacy] [--allow-races] Transpila ed esegue i test inline (go test -v)
  dens sdk     <file_or_dir> [--ts <out.ts>] [--openapi <out.json>]
                                            Genera SDK TypeScript + OpenAPI 3.0 per il Frontend (0 token AI)
  dens graph   <file_or_dir>                Esporta il grafo JSON delle dipendenze (DAG)
  dens context <file_or_dir> <simbolo> [--sigs] [--budget <N>] [--edit-sig]
                                            Estrae il sottografo chirurgico per LLM (--sigs: firme, --budget/--edit-sig: LOD quantizzato)
  dens callers <file_or_dir> <simbolo>      Elenca chi chiama il simbolo (impatto di una modifica)
  dens bench   [benchmarks_dir]             Esegue i benchmark, verifica test e genera REPORT.md
  dens serve   [--mode=dev|prod] [--port=8090] [--apps=examples/webapps] [--app=<mod>]
                                            Avvia il Dens Web Application Server
`, appVersion(), runtime.GOOS, runtime.GOARCH)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(0)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "fmt":
		if len(args) < 1 {
			fatal("Uso: dens fmt <file_or_dir> [--check] [--stdout]")
		}
		checkOnly := false
		toStdout := false
		for _, a := range args[1:] {
			switch a {
			case "--check":
				checkOnly = true
			case "--stdout":
				toStdout = true
			}
		}
		files, err := collectDensFiles(args[0])
		if err != nil {
			fatal(err.Error())
		}
		changed := 0
		for _, f := range files {
			raw, err := os.ReadFile(f)
			if err != nil {
				fatal(err.Error())
			}
			formatted := parser2.FormatDens(string(raw))
			if toStdout {
				fmt.Print(formatted)
				continue
			}
			if formatted != string(raw) {
				changed++
				if checkOnly {
					fmt.Fprintf(os.Stderr, "needs fmt: %s\n", f)
				} else {
					if err := os.WriteFile(f, []byte(formatted), 0644); err != nil {
						fatal(err.Error())
					}
					fmt.Printf("formatted: %s\n", f)
				}
			}
		}
		if checkOnly {
			if changed > 0 {
				fmt.Fprintf(os.Stderr, "\n%d file(s) not in canonical Dens form. Run `dens fmt %s`.\n", changed, args[0])
				os.Exit(1)
			}
			fmt.Printf("✅ %s: %d file(s) already in canonical Dens form\n", filepath.Base(args[0]), len(files))
		} else if !toStdout {
			fmt.Printf("✅ dens fmt: %d/%d file(s) formatted\n", changed, len(files))
		}
	case "check":
		if len(args) < 1 {
			fatal("Uso: dens check <file_or_dir> [--allow-races]")
		}
		allowRaces := false
		for _, a := range args[1:] {
			if a == "--allow-races" {
				allowRaces = true
			}
		}
		mod, diags, nFiles, err := checkPathV2(args[0], allowRaces)
		if err != nil {
			fatal(err.Error())
		}
		errCount, warnCount := 0, 0
		for _, d := range diags {
			fmt.Fprint(os.Stderr, d.Format())
			if d.Level == "warning" {
				warnCount++
			} else {
				errCount++
			}
		}
		if errCount > 0 {
			fmt.Fprintf(os.Stderr, "\nFound %d error(s), %d warning(s) before Go transpilation.\n", errCount, warnCount)
			os.Exit(1)
		}
		fmt.Printf("✅ %s: parser v2 OK (%d file, %d tipi, %d store, %d route, %d funzioni — 0 errori, %d warning)\n",
			filepath.Base(args[0]), nFiles, len(mod.Types), len(mod.Stores), len(mod.Routes), len(mod.Funcs), warnCount)
	case "emit":
		if len(args) < 1 {
			fatal("Uso: dens emit <file_or_dir> [--clean] [--legacy] [--allow-races]")
		}
		useV2 := os.Getenv("DENS_PARSER_LEGACY") != "1"
		cleanEmit := useV2
		allowRaces := false
		for _, a := range args[1:] {
			switch a {
			case "--v2":
				useV2 = true
				cleanEmit = true
			case "--legacy":
				useV2 = false
				cleanEmit = false
			case "--clean":
				cleanEmit = true
			case "--allow-races":
				allowRaces = true
			}
		}
		var mod2 *parser2.Module
		if useV2 {
			m2, diags, _, err := checkPathV2(args[0], allowRaces)
			if err != nil {
				fatal(err.Error())
			}
			errCount := 0
			for _, d := range diags {
				fmt.Fprint(os.Stderr, d.Format())
				if d.Level != "warning" {
					errCount++
				}
			}
			if errCount > 0 {
				fmt.Fprintf(os.Stderr, "\nFound %d error(s) before Go transpilation.\n", errCount)
				os.Exit(1)
			}
			mod2 = m2
		}
		out := transpileFileWithOptions(args[0], codegen.Options{V2Module: mod2, StripLineDirs: cleanEmit})
		fmt.Print(out.GoSource)
	case "build", "test":
		if len(args) < 1 {
			fatal("Uso: dens " + cmd + " <file.dens> [-o <output_binary>] [--legacy] [--allow-races]")
		}
		outBin := ""
		useV2 := os.Getenv("DENS_PARSER_LEGACY") != "1"
		allowRaces := false
		for i := 1; i < len(args); i++ {
			if args[i] == "-o" && i+1 < len(args) {
				outBin = args[i+1]
				i++
			} else if args[i] == "--v2" {
				useV2 = true
			} else if args[i] == "--legacy" {
				useV2 = false
			} else if args[i] == "--allow-races" {
				allowRaces = true
			}
		}
		var mod2 *parser2.Module
		if useV2 {
			m2, diags, _, err := checkPathV2(args[0], allowRaces)
			if err != nil {
				fatal(err.Error())
			}
			errCount := 0
			for _, d := range diags {
				fmt.Fprint(os.Stderr, d.Format())
				if d.Level != "warning" {
					errCount++
				}
			}
			if errCount > 0 {
				fmt.Fprintf(os.Stderr, "\nFound %d error(s) before Go transpilation.\n", errCount)
				os.Exit(1)
			}
			mod2 = m2
		}
		t0 := time.Now()
		res, err := buildAndTestWithOptions(args[0], outBin, codegen.Options{V2Module: mod2})
		if err != nil {
			fatal(err.Error())
		}
		if cmd == "test" && res.TestOutput != "" {
			fmt.Print(res.TestOutput)
		}
		fmt.Printf("✅ %s: transpilato (%d -> %d righe Go), go test PASS, build OK in %dms (binario/pkg: %s)\n",
			filepath.Base(args[0]), res.DensLines, res.GoLines, time.Since(t0).Milliseconds(), res.BuildArtifact)
	case "sdk":
		if len(args) < 1 {
			fatal("Uso: dens sdk <file_or_dir> [--ts <out.ts>] [--openapi <out.json>]")
		}
		srcPath := args[0]
		fs := flag.NewFlagSet("sdk", flag.ExitOnError)
		tsOut := fs.String("ts", "", "Output path for TypeScript SDK (e.g. api.ts)")
		oaOut := fs.String("openapi", "", "Output path for OpenAPI 3.0 JSON (e.g. openapi.json)")
		_ = fs.Parse(args[1:])
		ast, err := parser.ParsePath(srcPath)
		if err != nil {
			fatal(err.Error())
		}
		if *tsOut == "" && *oaOut == "" {
			fmt.Print(sdkgen.GenerateTypeScript(ast))
			break
		}
		if *tsOut != "" {
			_ = os.MkdirAll(filepath.Dir(*tsOut), 0755)
			if err := os.WriteFile(*tsOut, []byte(sdkgen.GenerateTypeScript(ast)), 0644); err != nil {
				fatal(err.Error())
			}
			fmt.Printf("✅ TypeScript SDK generato: %s (%d tipi, %d FSM, %d route HTTP)\n", *tsOut, len(ast.Types), len(ast.FSMs), len(ast.HTTPRtes))
		}
		if *oaOut != "" {
			oa, err := sdkgen.GenerateOpenAPI(ast)
			if err != nil {
				fatal(err.Error())
			}
			_ = os.MkdirAll(filepath.Dir(*oaOut), 0755)
			if err := os.WriteFile(*oaOut, []byte(oa), 0644); err != nil {
				fatal(err.Error())
			}
			fmt.Printf("✅ OpenAPI 3.0 JSON generato: %s\n", *oaOut)
		}
	case "graph":
		if len(args) < 1 {
			fatal("Uso: dens graph <file_or_dir>")
		}
		g, err := graph.Build(args[0])
		if err != nil {
			fatal(err.Error())
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(g)
	case "context":
		if len(args) < 2 {
			fatal("Uso: dens context <file_or_dir> <simbolo> [--sigs] [--budget <N>] [--edit-sig]")
		}
		sigsOnly := false
		budget := 0
		budgetSet := false
		budgetInvalid := false
		editSig := false
		for i := 2; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--sigs" || a == "-sigs":
				sigsOnly = true
			case a == "--edit-sig" || a == "-edit-sig":
				editSig = true
			case a == "--budget" || a == "-budget":
				budgetSet = true
				if i+1 < len(args) {
					i++
					if n, err := strconv.Atoi(args[i]); err == nil {
						budget = n
					} else {
						budgetInvalid = true
						fmt.Fprintf(os.Stderr, "warning: --budget value %q is not a valid integer; using default budget (1500 tokens)\n", args[i])
					}
				} else {
					budgetInvalid = true
					fmt.Fprintf(os.Stderr, "warning: --budget requires an integer value; using default budget (1500 tokens)\n")
				}
			case strings.HasPrefix(a, "--budget=") || strings.HasPrefix(a, "-budget="):
				val := strings.TrimPrefix(strings.TrimPrefix(a, "--budget="), "-budget=")
				budgetSet = true
				if n, err := strconv.Atoi(val); err == nil {
					budget = n
				} else {
					budgetInvalid = true
					fmt.Fprintf(os.Stderr, "warning: --budget value %q is not a valid integer; using default budget (1500 tokens)\n", val)
				}
			}
		}
		g, err := graph.Build(args[0])
		if err != nil {
			fatal(err.Error())
		}
		if budgetSet || editSig {
			if budgetSet && !budgetInvalid && budget <= 0 {
				fmt.Fprintf(os.Stderr, "warning: --budget %d is not positive; using default budget (1500 tokens) instead of the unbounded full dump\n", budget)
			}
			res, err := g.ExtractQuantized(args[1], graph.QuantizedOpts{Budget: budget, EditSig: editSig})
			if err != nil {
				fatal(err.Error())
			}
			fmt.Print(graph.FormatQuantized(res))
			break
		}
		nodes, err := g.ExtractContext(args[1])
		if err != nil {
			fatal(err.Error())
		}
		totalChars := 0
		for _, n := range g.Nodes {
			totalChars += len(n.Source)
		}
		ctxChars := 0
		modeLabel := "FULL"
		if sigsOnly {
			modeLabel = "SIGS"
		}
		fmt.Printf("// === DENS SURGICAL CONTEXT [%s]: %s (%d/%d nodi) ===\n", modeLabel, args[1], len(nodes), len(g.Nodes))
		for _, n := range nodes {
			body := n.Source
			if sigsOnly && n.ID != args[1] && n.Signature != "" {
				body = n.Signature
			}
			ctxChars += len(body)
			extra := ""
			if len(n.WritesFSM) > 0 {
				extra = fmt.Sprintf(" [writes_fsm=%s]", strings.Join(n.WritesFSM, ","))
			}
			fmt.Printf("// [%s] %s (%s:%d-%d)%s\n%s\n", n.Kind, n.ID, filepath.Base(n.File), n.StartLine, n.EndLine, extra, body)
		}
		savedPct := 0.0
		if totalChars > 0 {
			savedPct = (1.0 - float64(ctxChars)/float64(totalChars)) * 100.0
		}
		fmt.Printf("// Context size: ~%d tokens vs ~%d full repo (%.1f%% context saved)\n", ctxChars/4, totalChars/4, savedPct)
	case "callers":
		if len(args) < 2 {
			fatal("Uso: dens callers <file_or_dir> <simbolo>")
		}
		g, err := graph.Build(args[0])
		if err != nil {
			fatal(err.Error())
		}
		callers, err := g.Callers(args[1])
		if err != nil {
			fatal(err.Error())
		}
		fmt.Printf("// === DENS CALLERS / FSM WRITERS OF %s (%d) ===\n", args[1], len(callers))
		for _, n := range callers {
			extra := ""
			if len(n.WritesFSM) > 0 {
				extra = fmt.Sprintf(" [writes_fsm=%s]", strings.Join(n.WritesFSM, ","))
			}
			fmt.Printf("- [%s] %s (%s:%d-%d)%s :: %s\n", n.Kind, n.ID, filepath.Base(n.File), n.StartLine, n.EndLine, extra, n.Signature)
		}
	case "bench":
		dir := "benchmarks"
		if len(args) >= 1 {
			dir = args[0]
		}
		if err := runBench(dir); err != nil {
			fatal(err.Error())
		}
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		mode := fs.String("mode", "dev", "dev | prod")
		port := fs.Int("port", 8090, "HTTP port")
		apps := fs.String("apps", filepath.Join("examples", "webapps"), "Directory containing .dens webapps")
		dbPath := fs.String("db", "dens.db", "SQLite database path")
		app := fs.String("app", "", "Single-app lock in PROD mode")
		_ = fs.Parse(args)
		if err := webserver.Run(webserver.ServerConfig{
			Port: *port, AppsDir: *apps, DBPath: *dbPath,
			ProdMode: strings.EqualFold(*mode, "prod"), SingleApp: *app,
		}); err != nil {
			fatal(err.Error())
		}
	case "-v", "--version", "version":
		fmt.Printf("dens v%s (%s/%s)\n", appVersion(), runtime.GOOS, runtime.GOARCH)
	default:
		usage()
		os.Exit(1)
	}
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "❌", msg)
	os.Exit(1)
}

func transpileFile(fp string) *codegen.Output {
	return transpileFileWithOptions(fp, codegen.Options{})
}

func transpileFileWithOptions(fp string, opts codegen.Options) *codegen.Output {
	ast, err := parser.ParsePath(fp)
	if err != nil {
		fatal(err.Error())
	}
	out, err := codegen.GenerateWithOptions(ast, opts)
	if err != nil {
		fatal(err.Error())
	}
	return out
}

type buildMetrics struct {
	Name          string
	DensLines     int
	DensChars     int
	GoLines       int
	GoChars       int
	ManualLines   int
	ManualChars   int
	BuildMs       int64
	BinaryBytes   int64
	TestsPassed   bool
	BuildArtifact string
	TestOutput    string
}

func nonEmptyLines(s string) int {
	cnt := 0
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			cnt++
		}
	}
	return cnt
}

var reDensLineRef = regexp.MustCompile(`([\w\.\-]+\.dens):(\d+)`)

// formatDensDiagnostics enriches Go/gofmt compiler errors with the exact offending .dens
// source lines (per-file aware for multi-file directory builds) and targeted Dens hints.
func formatDensDiagnostics(errOut, densSrc, srcPath string) string {
	// Strip huge raw Go dumps from gofmt errors so the LLM stays focused on the .dens lines
	cleanErr := errOut
	if idx := strings.Index(cleanErr, "\n--- RAW GO ---"); idx > 0 {
		cleanErr = cleanErr[:idx]
	}
	fallbackLines := strings.Split(strings.ReplaceAll(densSrc, "\r\n", "\n"), "\n")
	fileCache := map[string][]string{}
	loadLines := func(fname string) []string {
		if ls, ok := fileCache[fname]; ok {
			return ls
		}
		if srcPath != "" {
			cand := srcPath
			if fi, err := os.Stat(srcPath); err == nil && fi.IsDir() {
				cand = filepath.Join(srcPath, fname)
			}
			if b, err := os.ReadFile(cand); err == nil {
				ls := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
				fileCache[fname] = ls
				return ls
			}
		}
		fileCache[fname] = fallbackLines
		return fallbackLines
	}
	seen := map[string]bool{}
	var snippets []string
	for _, m := range reDensLineRef.FindAllStringSubmatch(cleanErr, -1) {
		fname := m[1]
		ln, err := strconv.Atoi(m[2])
		key := fmt.Sprintf("%s:%d", fname, ln)
		if err != nil || seen[key] {
			continue
		}
		ls := loadLines(fname)
		if ln >= 1 && ln <= len(ls) {
			seen[key] = true
			snippets = append(snippets, fmt.Sprintf("  %s:%d: %s", fname, ln, strings.TrimSpace(ls[ln-1])))
		}
	}
	low := strings.ToLower(cleanErr)
	var hints []string
	if strings.Contains(low, "assignment mismatch: 1 variable") || strings.Contains(low, "assignment mismatch: 2 variables") {
		hints = append(hints, "In Dens TEST, `fn()!ok` / `fn()!err` ONLY work on functions returning a single `error` (`->?`, `.Validate()`, `.CanTransition()`). For `->?T` functions returning `(T, error)`, use `v, err := fn()`.")
	}
	if strings.Contains(low, "imported and not used") {
		hints = append(hints, "Remove unused packages from `I ...` (packages used only inside `TEST` are auto-imported).")
	}
	// `undefined: strings.All` = the function does not exist (the package is fine);
	// `undefined: strings` alone = missing import.
	for _, m := range regexp.MustCompile(`undefined: ([a-z]\w*)\.(\w+)`).FindAllStringSubmatch(cleanErr, -1) {
		hints = append(hints, fmt.Sprintf("`%s.%s` does not exist in Go's standard library (the package is imported automatically). Do not invent library functions: write the logic with a plain loop.", m[1], m[2]))
	}
	if regexp.MustCompile(`undefined: (fmt|strings|errors|context|math|time|strconv)\b[^.]`).MatchString(cleanErr + " ") {
		hints = append(hints, "Add the missing Go stdlib package to `I ...` at the top of the `.dens` file.")
	}
	if m := regexp.MustCompile(`has no field or method (\w+)`).FindStringSubmatch(cleanErr); m != nil {
		hints = append(hints, fmt.Sprintf("`%s` does not exist on that value. FSM values have `Valid()` and `CanTransition(to)`; T values have `Validate()` and PascalCase fields.", m[1]))
	}
	if strings.Contains(low, "expected ';', found") || strings.Contains(low, "illegal character") {
		hints = append(hints, "Check Dens syntax on the highlighted `.dens` line(s): keep 1 statement per line, use `R ? c=>v | _=>d` for guards, `:=` or `=` for variables, and `==` assertions only inside `TEST`.")
	}
	if strings.Contains(low, "declared and not used") {
		hints = append(hints, "Remove unused local variables or assign to `_`.")
	}
	if strings.Contains(low, "slice can only be compared to nil") {
		hints = append(hints, "Slices cannot be compared directly with `==` in Go/Dens TEST; check `len(res)` and elements instead.")
	}
	var sb strings.Builder
	sb.WriteString(strings.TrimSpace(cleanErr))
	if len(snippets) > 0 {
		sb.WriteString("\n\n[Dens Source Context]\n")
		sb.WriteString(strings.Join(snippets, "\n"))
	}
	if len(hints) > 0 {
		sb.WriteString("\n\n[Dens Fix Hints]\n- ")
		sb.WriteString(strings.Join(hints, "\n- "))
	}
	return sb.String()
}

var reGoMajMin = regexp.MustCompile(`go(\d+\.\d+)`)

func detectGoModVersion() string {
	if out, err := exec.Command("go", "env", "GOVERSION").Output(); err == nil {
		if m := reGoMajMin.FindStringSubmatch(strings.TrimSpace(string(out))); len(m) == 2 {
			return m[1]
		}
	}
	if m := reGoMajMin.FindStringSubmatch(runtime.Version()); len(m) == 2 {
		return m[1]
	}
	return "1.23"
}

func buildAndTest(fp, customOut string) (*buildMetrics, error) {
	return buildAndTestWithOptions(fp, customOut, codegen.Options{})
}

func buildAndTestWithOptions(fp, customOut string, opts codegen.Options) (*buildMetrics, error) {
	t0 := time.Now()
	ast, err := parser.ParsePath(fp)
	if err != nil {
		return nil, err
	}
	raw := ast.Source
	out, err := codegen.GenerateWithOptions(ast, opts)
	if err != nil {
		return nil, fmt.Errorf("%s", formatDensDiagnostics(err.Error(), raw, fp))
	}

	// "dens build ." must name the build after the folder, not after "."
	absFp := fp
	if abs, err := filepath.Abs(fp); err == nil {
		absFp = abs
	}
	baseName := strings.TrimSuffix(filepath.Base(absFp), ".dens")
	buildDir := filepath.Join(".dens_build", baseName)
	_ = os.RemoveAll(buildDir)
	_ = os.MkdirAll(buildDir, 0755)
	_ = os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte(fmt.Sprintf("module dens_gen_%s\n\ngo %s\n", ast.Module, detectGoModVersion())), 0644)
	_ = os.WriteFile(filepath.Join(buildDir, baseName+".go"), []byte(out.GoSource), 0644)
	if out.TestSource != "" {
		_ = os.WriteFile(filepath.Join(buildDir, baseName+"_test.go"), []byte(out.TestSource), 0644)
	}

	// Automatically run `go mod tidy` if any external (non-stdlib) Go module is imported
	hasExternal := false
	for _, imp := range ast.Imports {
		firstSeg := strings.SplitN(imp.Path, "/", 2)[0]
		if strings.Contains(firstSeg, ".") {
			hasExternal = true
			break
		}
	}
	if hasExternal {
		cmdTidy := exec.Command("go", "mod", "tidy")
		cmdTidy.Dir = buildDir
		if tb, err := cmdTidy.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go mod tidy FAILED for %s:\n%s", fp, string(tb))
		}
	}

	// Run go test
	testOut := ""
	if out.TestSource != "" {
		cmdT := exec.Command("go", "test", "-v", "./...")
		cmdT.Dir = buildDir
		tb, err := cmdT.CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("go test FAILED for %s:\n%s", fp, formatDensDiagnostics(string(tb), raw, fp))
		}
		testOut = string(tb)
	}

	// Build native binary (if package main) or compile standalone harness binary to measure real native binary size
	binName := baseName
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(buildDir, binName)
	hasMainFn := false
	for _, fn := range ast.Funcs {
		if fn.Name == "main" {
			hasMainFn = true
			break
		}
	}
	if ast.Module == "main" && !hasMainFn && len(ast.HTTPRtes) > 0 {
		return nil, fmt.Errorf("%s: `M main` with HTTP routes but no `F main()`: no server binary can be built.\nAdd:\nF main(){\nmux := http.NewServeMux()\nRegisterRoutes(mux)\nlog.Fatal(http.ListenAndServe(\":\"+port, mux))\n}", fp)
	}
	if ast.Module == "main" && hasMainFn {
		cmdB := exec.Command("go", "build", "-o", binName, ".")
		cmdB.Dir = buildDir
		if bb, err := cmdB.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go build FAILED for %s:\n%s", fp, formatDensDiagnostics(string(bb), raw, fp))
		}
	} else {
		// Also build the compiled test binary (-c) to verify native executable linking and measure size
		cmdB := exec.Command("go", "test", "-c", "-o", binName, ".")
		cmdB.Dir = buildDir
		if bb, err := cmdB.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go test -c FAILED for %s:\n%s", fp, formatDensDiagnostics(string(bb), raw, fp))
		}
	}
	if customOut != "" {
		if abs, err := filepath.Abs(customOut); err == nil {
			_ = os.MkdirAll(filepath.Dir(abs), 0755)
			if rawBin, err := os.ReadFile(binPath); err == nil {
				_ = os.WriteFile(abs, rawBin, 0755)
				binPath = abs
			}
		}
	}
	var binSize int64
	if fi, err := os.Stat(binPath); err == nil {
		binSize = fi.Size()
	}

	// Write generated .go alongside benchmark for inspection if in benchmarks/
	// (not for `dens build .`: it would leave a stray "._generated.go.txt" in the project folder)
	if b := filepath.Base(fp); b != "." && b != ".." {
		genOutPath := strings.TrimSuffix(fp, ".dens") + "_generated.go.txt"
		_ = os.WriteFile(genOutPath, []byte(out.GoSource), 0644)
	}

	manualLines, manualChars := 0, 0
	manualPath := strings.TrimSuffix(fp, ".dens") + "_manual.go.txt"
	if mb, err := os.ReadFile(manualPath); err == nil {
		manualLines = nonEmptyLines(string(mb))
		manualChars = len(mb)
	}

	fullGo := out.GoSource
	if out.TestSource != "" {
		fullGo += "\n" + out.TestSource
	}
	return &buildMetrics{
		Name:          baseName,
		DensLines:     nonEmptyLines(raw),
		DensChars:     len(raw),
		GoLines:       nonEmptyLines(fullGo),
		GoChars:       len(fullGo),
		ManualLines:   manualLines,
		ManualChars:   manualChars,
		BuildMs:       time.Since(t0).Milliseconds(),
		BinaryBytes:   binSize,
		TestsPassed:   true,
		BuildArtifact: binPath,
		TestOutput:    testOut,
	}, nil
}

func runBench(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var densFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
			densFiles = append(densFiles, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(densFiles)
	if len(densFiles) == 0 {
		return fmt.Errorf("nessun file .dens trovato in %s", dir)
	}

	var results []*buildMetrics
	var totDensTok, totGoTok, totDensLn, totGoLn int
	for _, fp := range densFiles {
		fmt.Printf("🔬 Benchmarking %s ...\n", filepath.Base(fp))
		m, err := buildAndTest(fp, "")
		if err != nil {
			return err
		}
		results = append(results, m)
		totDensTok += m.DensChars / 4
		totGoTok += m.GoChars / 4
		totDensLn += m.DensLines
		totGoLn += m.GoLines
	}

	var md strings.Builder
	md.WriteString("# Dens Benchmark Report (Verified Automated Run)\n\n")
	md.WriteString(fmt.Sprintf("- **Generated:** %s\n", time.Now().Format("2006-01-02 15:04:05")))
	md.WriteString(fmt.Sprintf("- **Platform:** `%s/%s` · Go `%s` · **100%% Tests Passed**\n\n", runtime.GOOS, runtime.GOARCH, runtime.Version()))
	md.WriteString("| Scenario | `.dens` Lines | Generated Go Lines | Expansion | `.dens` Tokens | Go Tokens | Token Savings | Build + Test | Native Binary |\n")
	md.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")

	for _, r := range results {
		dTok := r.DensChars / 4
		gTok := r.GoChars / 4
		sav := (1.0 - float64(dTok)/float64(gTok)) * 100.0
		exp := float64(r.GoLines) / float64(r.DensLines)
		md.WriteString(fmt.Sprintf("| `%s` | %d | %d | **1 : %.1fx** | %d | %d | **-%.1f%%** | %d ms | %.2f MB |\n",
			r.Name, r.DensLines, r.GoLines, exp, dTok, gTok, sav, r.BuildMs, float64(r.BinaryBytes)/(1024*1024)))
	}

	avgSav := (1.0 - float64(totDensTok)/float64(totGoTok)) * 100.0
	avgExp := float64(totGoLn) / float64(totDensLn)
	md.WriteString(fmt.Sprintf("| **TOTAL / AVG** | **%d** | **%d** | **1 : %.1fx** | **%d** | **%d** | **-%.1f%%** | **100%% PASS** | — |\n",
		totDensLn, totGoLn, avgExp, totDensTok, totGoTok, avgSav))

	reportPath := filepath.Join(dir, "REPORT.md")
	_ = os.WriteFile(reportPath, []byte(md.String()), 0644)
	fmt.Println("\n" + md.String())
	fmt.Printf("📄 Report salvato in %s\n", reportPath)
	return nil
}

func collectDensFiles(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{target}, nil
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
			files = append(files, filepath.Join(target, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

func checkPathV2(target string, allowRaces bool) (*parser2.Module, []parser2.Diagnostic, int, error) {
	files, err := collectDensFiles(target)
	if err != nil {
		return nil, nil, 0, err
	}
	mod := &parser2.Module{AllowRaces: allowRaces}
	var allDiags []parser2.Diagnostic
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, nil, 0, err
		}
		allDiags = append(allDiags, parser2.ParseFile(filepath.Base(f), string(raw), mod)...)
	}
	allDiags = append(allDiags, parser2.Check(mod)...)
	return mod, allDiags, len(files), nil
}
