import os
from docx import Document
from docx.shared import Inches, Pt, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml import parse_xml
from docx.oxml.ns import nsdecls

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DOCS = os.path.join(ROOT, "docs")
ASSETS = os.path.join(DOCS, "assets")

NAVY_RGB = RGBColor(0x0F, 0x29, 0x4A)
CYAN_RGB = RGBColor(0x02, 0x84, 0xC7)
TEXT_RGB = RGBColor(0x1E, 0x29, 0x3B)
MUTED_RGB = RGBColor(0x47, 0x55, 0x69)

def set_bg(cell, hex_c):
    tcPr = cell._tc.get_or_add_tcPr()
    tcPr.append(parse_xml(f'<w:shd {nsdecls("w")} w:fill="{hex_c}"/>'))

def init_doc():
    doc = Document()
    for sec in doc.sections:
        sec.top_margin = Inches(0.8)
        sec.bottom_margin = Inches(0.8)
        sec.left_margin = Inches(0.8)
        sec.right_margin = Inches(0.8)
    st = doc.styles["Normal"]
    st.font.name = "Calibri"
    st.font.size = Pt(10.5)
    st.font.color.rgb = TEXT_RGB
    return doc

def add_banner(doc, title, subtitle, meta):
    tb = doc.add_table(rows=1, cols=1)
    tb.alignment = WD_TABLE_ALIGNMENT.CENTER
    c = tb.rows[0].cells[0]
    set_bg(c, "0F294A")
    p0 = c.paragraphs[0]
    p0.paragraph_format.space_before = Pt(16)
    p0.paragraph_format.space_after = Pt(4)
    r0 = p0.add_run(title)
    r0.bold = True; r0.font.size = Pt(21); r0.font.color.rgb = RGBColor(0x38, 0xBD, 0xF8)
    p1 = c.add_paragraph()
    p1.paragraph_format.space_after = Pt(5)
    r1 = p1.add_run(subtitle)
    r1.bold = True; r1.font.size = Pt(12); r1.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)
    p2 = c.add_paragraph()
    p2.paragraph_format.space_after = Pt(14)
    r2 = p2.add_run(meta)
    r2.font.size = Pt(9.2); r2.font.color.rgb = RGBColor(0xCB, 0xD5, 0xE1)
    doc.add_paragraph()

def add_h(doc, text, level=1):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(13 if level == 1 else 9)
    p.paragraph_format.space_after = Pt(4)
    r = p.add_run(text)
    r.bold = True
    r.font.size = Pt(14.5 if level == 1 else 11.5)
    r.font.color.rgb = NAVY_RGB if level == 1 else CYAN_RGB
    if level == 1:
        p._p.get_or_add_pPr().append(parse_xml(f'<w:pBdr {nsdecls("w")}><w:bottom w:val="single" w:sz="8" w:space="3" w:color="0284C7"/></w:pBdr>'))
    return p

def add_callout(doc, title, body, bg="F0F9FF", border="0284C7"):
    tb = doc.add_table(rows=1, cols=1)
    tb.alignment = WD_TABLE_ALIGNMENT.CENTER
    c = tb.rows[0].cells[0]
    set_bg(c, bg)
    tcPr = c._tc.get_or_add_tcPr()
    tcPr.append(parse_xml(f'<w:tcBorders {nsdecls("w")}><w:left w:val="single" w:sz="18" w:space="0" w:color="{border}"/><w:top w:val="none"/><w:right w:val="none"/><w:bottom w:val="none"/></w:tcBorders>'))
    p = c.paragraphs[0]
    p.paragraph_format.space_before = Pt(5); p.paragraph_format.space_after = Pt(5)
    rt = p.add_run(title + "\n"); rt.bold = True; rt.font.size = Pt(10.5); rt.font.color.rgb = NAVY_RGB
    rb = p.add_run(body); rb.font.size = Pt(10); rb.font.color.rgb = TEXT_RGB
    doc.add_paragraph()

def add_code_box(doc, code_text):
    tb = doc.add_table(rows=1, cols=1)
    tb.alignment = WD_TABLE_ALIGNMENT.CENTER
    c = tb.rows[0].cells[0]
    set_bg(c, "0F172A")
    p = c.paragraphs[0]
    p.paragraph_format.space_before = Pt(6); p.paragraph_format.space_after = Pt(6)
    r = p.add_run(code_text)
    r.font.name = "Consolas"; r.font.size = Pt(8.8); r.font.color.rgb = RGBColor(0xA5, 0xF3, 0xFC)
    doc.add_paragraph()

def add_table(doc, headers, rows, highlight_first=False):
    t = doc.add_table(rows=1 + len(rows), cols=len(headers))
    t.alignment = WD_TABLE_ALIGNMENT.CENTER
    t.style = "Table Grid"
    for j, h in enumerate(headers):
        c = t.rows[0].cells[j]; set_bg(c, "0F294A")
        p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(4); p.paragraph_format.space_after = Pt(4)
        r = p.add_run(h); r.bold = True; r.font.size = Pt(9.2); r.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)
    for i, row in enumerate(rows):
        bg = "E0F2FE" if (highlight_first and i == 0) else ("F8FAFC" if i % 2 == 1 else "FFFFFF")
        for j, v in enumerate(row):
            c = t.rows[i + 1].cells[j]; set_bg(c, bg)
            p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(3.5); p.paragraph_format.space_after = Pt(3.5)
            r = p.add_run(str(v)); r.font.size = Pt(9.0)
            if (highlight_first and i == 0) or j == 0:
                r.bold = True
    doc.add_paragraph()

# ==============================================================================
# DOC 1: BENCHMARK REPORT MULTI-LINGUAGGIO (Dens vs Go vs Java 25 vs Python 3.13)
# ==============================================================================
d1 = init_doc()
add_banner(
    d1,
    "BENCHMARK MULTI-LINGUAGGIO: DENS vs GO vs JAVA vs PYTHON",
    "Analisi Comparativa su Caso d'Uso Enterprise Reale: Motore FinTech di Clearing, Antifrode & Riconciliazione",
    "Verificato su Windows/amd64  |  Go 1.27.4  |  Java 25.0.2 LTS  |  Python 3.13.14  |  Dicembre 2026"
)

add_callout(
    d1,
    "Sintesi Esecutiva — Il meglio di entrambi i mondi",
    "Su un microservizio FinTech completo (3 FSM, 10 modelli validati, cache FX TTL, antifrode, riconciliazione, "
    "worker pool 8 thread con retry/timeout, 4 endpoint HTTP e 5 suite di test), Dens (.dens) dimostra che non e' piu' "
    "necessario scegliere tra compattezza del codice (Python) e prestazioni native (Go/Java):\n"
    "• -37,4% di token persino rispetto a Python, -42,2% rispetto a Java 25 e -59,7% rispetto a Go.\n"
    "• 11,8x piu' veloce di Python e 3,1x piu' veloce di Java 25 sullo stress test reale (18,61 ms totali, checksum identico 37334).\n"
    "• -90,8% di contesto di lettura per l'AI tramite ricerca chirurgica su grafo (dens context: 595 token vs 6.481 token Go)."
)

add_h(d1, "1. Perimetro del Caso d'Uso Enterprise (100% Equivalente sui 4 Linguaggi)")
d1.add_paragraph(
    "Per evitare benchmark giocattolo, tutte e 4 le implementazioni (Dens, Go 1.27, Java 25 LTS, Python 3.13) "
    "realizzano la stessa architettura di un motore di clearing bancario/treasury:"
)
for item in [
    "3 Macchine a Stati (FSM): PaymentState (10 stati), InvoiceState (6 stati), RiskTier (4 stati) con blocco delle transizioni illecite.",
    "10 Strutture Dati con Validazione Dichiarativa: Merchant, Counterparty (IBAN/BIC), PaymentTx, Invoice, FXQuote, FraudResult, TransitionReq/Res, ReconcileReq/Report.",
    "Cache Cambio Valuta Thread-Safe con TTL 5 minuti (EUR/USD/GBP/CHF/JPY) + calcolo spread in basis points.",
    "Motore Antifrode & Fee Dinamiche: scoring composito su paese sanzionato/offshore, soglia importo EUR, livello KYC e fascia oraria UTC.",
    "Pipeline di Riconciliazione: volumi regolati EUR, conteggi ad alto rischio, esposizione scaduta (Overdue) e contestata (Disputed), copertura netta %.",
    "Concorrenza & Resilienza: Worker Pool limitato a 8 worker paralleli con 3 retry (backoff 10 ms) e timeout 2s, piu' audit batching a blocchi di 4.",
    "4 Endpoint HTTP JSON e 5 Suite di Test Funzionali (100% PASS su tutti e 4 i linguaggi).",
]:
    p = d1.add_paragraph(style="List Bullet"); p.add_run(item)

add_h(d1, "2. Confronto Peso, Righe e Consumo Token AI")
d1.add_paragraph(
    "Sono stati misurati esclusivamente i file applicativi + test (escludendo i driver di stress esterni). "
    "I token sono stimati con metrica standard chars/4."
)
add_table(
    d1,
    ["Linguaggio", "File Sorgenti", "Righe", "Caratteri", "Token Stimati", "Delta vs Dens"],
    [
        ["Dens (.dens)", "04_enterprise_fintech_clearing.dens", "177", "10.435", "2.609", "Baseline (piu' compatto)"],
        ["Python 3.13", "clearing_engine.py", "413", "16.666", "4.166", "+60% token (Dens -37,4%)"],
        ["Java 25 LTS", "ClearingEngine.java", "321", "18.051", "4.513", "+73% token (Dens -42,2%)"],
        ["Go 1.27 Nativo", "clearing.go + clearing_test.go", "854", "25.923", "6.481", "+148% token (Dens -59,7%)"],
    ],
    highlight_first=True
)

add_h(d1, "3. Confronto Prestazioni Reali (Test Suite + Stress Benchmark)")
d1.add_paragraph(
    "Carico di stress identico eseguito su ogni runtime, verificando l'identita' del checksum finale (37334): "
    "(1) 50.000 valutazioni antifrode complete, (2) riconciliazione su 50.000 transazioni + 20.000 fatture (70.000 record), "
    "(3) 4.000 clearing in parallelo su 8 worker concorrenti."
)
add_table(
    d1,
    ["Runtime", "Test Suite (cold proc)", "50k Antifrode", "70k Riconciliazione", "4k Parallelo (8W)", "Totale Stress", "Rapporto Velocita'"],
    [
        ["Dens -> Go 1.27 Nativo", "20,9 ms (0,00s/suite)", "9,22 ms", "6,48 ms", "2,91 ms", "18,61 ms", "1,0x (Piu' veloce)"],
        ["Java 25 LTS (JVM)", "196,4 ms (in-JVM 42,4)", "16,08 ms", "12,78 ms", "29,54 ms", "58,40 ms", "3,1x piu' lento"],
        ["Python 3.13 (CPython)", "938,1 ms (in-proc 1,2)", "131,59 ms", "42,21 ms", "46,14 ms", "219,94 ms", "11,8x piu' lento"],
    ],
    highlight_first=True
)

p_c = d1.add_paragraph()
p_c.alignment = WD_ALIGN_PARAGRAPH.CENTER
p_c.add_run().add_picture(os.path.join(ASSETS, "dens_vs_go_java_python.png"), width=Inches(6.6))

add_h(d1, "4. Il Moltiplicatore nascosto sui Repo Grandi: Ricerca Chirurgica (dens context)")
d1.add_paragraph(
    "Su un progetto reale da 41 nodi nel grafo, quando un agente AI deve modificare la funzione evaluatePayment, "
    "l'esecuzione di `dens context benchmarks/04_enterprise_fintech_clearing.dens evaluatePayment` estrae "
    "esattamente i 12 nodi necessari (2 FSM, 3 struct, 7 funzioni):"
)
add_table(
    d1,
    ["Modalita' di Lettura da parte dell'AI", "Token Caricati in Contesto", "Risparmio Contesto"],
    [
        ["dens context evaluatePayment (12/41 nodi .dens)", "595 token", "Baseline chirurgica"],
        ["Intero file .dens (41/41 nodi)", "2.587 token", "dens context risparmia -77,0%"],
        ["Intero microservizio Go equivalente (.go + _test.go)", "6.481 token", "dens context risparmia -90,8%"],
    ],
    highlight_first=True
)

add_h(d1, "5. Riproducibilita' in 1 Comando")
add_code_box(
    d1,
    "cd \"C:\\altro-sviluppo\\AI - Dens\"\n"
    ".\\bin\\dens.exe bench benchmarks\n"
    "python benchmarks\\multi_lang_fintech\\run_comparison.py"
)

out1 = os.path.join(DOCS, "Benchmark_DENS_vs_Go_Java_Python_2026.docx")
d1.save(out1)

# ==============================================================================
# DOC 2: GUIDA TECNICA DI COLLABORAZIONE PER IL COLLEGA SVILUPPATORE
# ==============================================================================
d2 = init_doc()
add_banner(
    d2,
    "DENS (.dens) — MANUALE TECNICO PER SVILUPPATORI",
    "Architettura Interna, Workflow di Sviluppo, Estensione Super-Operatori & Backlog Prioritizzato",
    "Guida operativa per collaboratori tecnici  |  Go 1.27 Pure (Zero CGo)  |  Dicembre 2026"
)

add_callout(
    d2,
    "Obiettivo della collaborazione",
    "La Fase 1 di Dens e' gia' funzionante, testata al 100% e cross-compilata su 5 target OS (Windows, Linux amd64/arm64, "
    "macOS Intel & Apple Silicon). Questo documento ti mette operativo in 5 minuti sulla codebase e elenca in modo trasparente "
    "le aree P0/P1/P2 dove intervenire insieme per portare il compilatore e il server a livello production-grade."
)

add_h(d2, "1. Setup Ambiente e Comandi Quotidiani (2 Minuti)")
d2.add_paragraph("Prerequisiti: solo Go 1.23+ (nessun compilatore C/gcc richiesto, CGO_ENABLED=0 sempre attivo).")
add_code_box(
    d2,
    "cd \"C:\\altro-sviluppo\\AI - Dens\"\n"
    "go test -v ./internal/...                                       # Unit test transpiler + grafo\n"
    "go build -ldflags=\"-s -w\" -o bin\\dens.exe ./cmd/dens            # Build CLI locale\n"
    ".\\bin\\dens.exe build benchmarks\\04_enterprise_fintech_clearing.dens\n"
    ".\\bin\\dens.exe context benchmarks\\04_enterprise_fintech_clearing.dens evaluatePayment\n"
    ".\\bin\\dens.exe bench benchmarks                                 # Suite 4 benchmark + REPORT.md\n"
    ".\\bin\\dens.exe serve --mode=dev --port=8090                     # Avvia Web Server DEV\n"
    "powershell -ExecutionPolicy Bypass -File .\\scripts\\build_universal.ps1"
)

add_h(d2, "2. Mappa della Codebase (Package Go & Responsabilita')")
add_table(
    d2,
    ["Package / File", "Responsabilita'", "Punti Critici da Conoscere"],
    [
        ["cmd/dens/main.go", "CLI universale (7 comandi)", "Gestisce build temporanee in .dens_build/ e rigenera benchmarks/REPORT.md"],
        ["internal/lexer/lexer.go", "Scanner lineare (newline-only, ASCII)", "SplitTopLevel ignora || quando splitta su | (gia' fissato)"],
        ["internal/parser/ast.go & parser.go", "AST unificato Core + Web", "Traccia numeri di riga esatti (StartLine/EndLine) per il grafo DAG"],
        ["internal/codegen/codegen.go", "Transpiler Go gofmt + *_test.go", "Implementa tutti i 12 super-operatori; passa sempre da go/format.Source"],
        ["internal/graph/graph.go", "Costruttore DAG & BFS dens context", "Identifica dipendenze tra simboli T, FSM, F, HTTP, CRUD, ROUTE"],
        ["internal/webserver/server.go", "Web Server SQLite + RBAC + PROD", "Enforce inline T + transizioni FSM su PUT; blocca /_admin/* (404) in PROD"],
        ["internal/webserver/js_runtime.go", "Sandbox goja + PDF puro Go + S.ai", "ATTENZIONE: mai rinominare in *_js.go (Go lo interpreta come build tag WASM!)"],
        ["internal/webserver/ai_copilot.go", "Motore Copilot SSE Gemini + retry", "Timeout 300s, heartbeat 2s, preview live, auto-correzione 1x su fail sandbox"],
        ["internal/webserver/ui.go", "Console DEV + Renderer + Chatbot", "File picker Drag&Drop fino 20 MB; chatbot iniettato solo se !ProdMode"],
        ["mcp/dens_mcp.py", "Server MCP JSON-RPC 2.0 (stdio)", "Integra Dens direttamente con Claude Desktop, Cursor e Antigravity"],
    ]
)

add_h(d2, "3. Pipeline Interna & Come Aggiungere un Nuovo Super-Operatore")
d2.add_paragraph(
    "Il flusso di compilazione segue 4 stadi lineari e facilmente debuggabili: "
    "TokenizeLines (lexer) -> Parse (AST piatto con righe) -> Generate (codegen + go/format) -> Build/Test (go test + go build). "
    "Per aggiungere un nuovo super-operatore (es. rateLimit(100/s) o circuitBreaker):"
)
for step in [
    "Passo 1 (Parser/AST): se e' una direttiva top-level aggiungila in ast.go e parser.go; se e' uno statement dentro F vai direttamente al Passo 2.",
    "Passo 2 (Codegen): aggiungi il pattern in emitStmt(...) in internal/codegen/codegen.go e registra gli eventuali import standard nella mappa imports[...] = true.",
    "Passo 3 (Test reale): aggiungi un test in internal/codegen/codegen_test.go che non si limiti a controllare la stringa Go, ma esegua realmente `go test` in t.TempDir().",
    "Passo 4 (Catalogo AI): documenta la nuova sintassi in SYNTAX_CATALOG.md e docs/DENS_AI_MANUAL.md cosi' anche il Chatbot Copilot inizia subito a generarla.",
]:
    p = d2.add_paragraph(style="List Bullet"); p.add_run(step)

add_h(d2, "4. Backlog Tecnico Prioritizzato (Dove Serve il Tuo Aiuto Adesso)")
add_h(d2, "Priorita' P0 — Hardening del Transpiler Core", level=2)
add_table(
    d2,
    ["ID", "Intervento Tecnico", "Perche' conta (Impatto)", "File Coinvolti"],
    [
        ["P0.1", "Sostituire le regex di emitStmt con un mini-parser ricorsivo di espressioni", "Abilita composizione arbitraria di super-operatori (es. par + pipeline + guardie annidate) senza fragilita' regex.", "internal/codegen/codegen.go"],
        ["P0.2", "Symbol Table & Type Inference locale", "Permette pipeline assegnate a variabili locali (x = list | ?(...) | collect), deduzione int vs float64 e check errori pre-go-build.", "internal/parser/, internal/codegen/"],
        ["P0.3", "Auto-import dinamico in emitTests + confronto float con epsilon (1e-9)", "Evita errori di import mancanti o arrotondamenti IEEE-754 nei blocchi TEST complessi.", "internal/codegen/codegen.go"],
        ["P0.4", "Comando `dens export-server <app.dens>`", "Genera un binario Go standalone per una WebApp .dens senza bisogno di goja JS a runtime.", "cmd/dens/, internal/codegen/"],
    ]
)

add_h(d2, "Priorita' P1 — Grafo AI, DX & Local AI (Modelli 3B-7B)", level=2)
add_table(
    d2,
    ["ID", "Intervento Tecnico", "Perche' conta (Impatto)", "File Coinvolti"],
    [
        ["P1.1", "Generatore grammatica GBNF (`dens gbnf`)", "Vincola la decodifica su llama.cpp/Ollama azzerando al 100% gli errori di sintassi su modelli locali 3B-7B.", "cmd/dens/, internal/parser/"],
        ["P1.2", "Formatter & Linter (`dens fmt`, `dens lint`)", "Impone automaticamente stile canonico (0 indentazione, ASCII) e verifica che gli effetti [net]/[db] siano dichiarati.", "cmd/dens/, internal/lexer/"],
        ["P1.3", "Ricerca inversa sul grafo (`dens callers <sym>` + `--depth=N`)", "Mostra all'AI chi chiama una funzione prima di modificarne la firma su codebase grandi.", "internal/graph/graph.go"],
    ]
)

add_h(d2, "Priorita' P2 — Web Server Enterprise & Multi-Provider AI", level=2)
add_table(
    d2,
    ["ID", "Intervento Tecnico", "Perche' conta (Impatto)", "File Coinvolti"],
    [
        ["P2.1", "Auth Produzione su SQLite (Argon2/bcrypt) + env DENS_SECRET + OIDC", "Sostituisce gli utenti demo hardcoded rendendo `--mode=prod` pronto per deploy aziendali reali.", "internal/webserver/server.go"],
        ["P2.2", "Blob Storage su disco/S3 per allegati `file` > 5 MB", "Evita che PDF/immagini pesanti in base64 gonfino il file SQLite dens.db.", "internal/webserver/server.go, ui.go"],
        ["P2.3", "Interfaccia StreamProvider multi-AI (Gemini, Ollama locale, Claude, OpenAI)", "Elimina dipendenza da un solo provider e abilita il Copilot 100% offline on-premise.", "internal/webserver/ai_copilot.go"],
    ]
)

add_h(d2, "5. Invarianti Non Negoziabili & Checklist Pre-Commit")
for inv in [
    "ZERO CGo sempre: nessuna dipendenza che richieda gcc/libc C, per preservare la cross-compilazione istantanea su 5 OS.",
    "Attenzione ai suffissi Go: mai usare `*_js.go`, `*_linux.go`, `*_darwin.go` se il file deve compilare ovunque.",
    "Sicurezza Server-Side in PROD: mai nascondere una rotta solo nell'HTML — ogni blocco `/_admin/*` e RBAC va verificato lato server.",
    "Checklist prima di ogni push: (1) `go test -v ./internal/...` PASS, (2) `dens bench benchmarks` 100% PASS, (3) `build_universal.ps1` OK, (4) nessuna chiave API fuori da `ai_config.json` (gitignored).",
]:
    p = d2.add_paragraph(style="List Bullet"); p.add_run(inv)

out2 = os.path.join(DOCS, "Guida_Tecnica_Collaborazione_Sviluppatore_DENS.docx")
d2.save(out2)
print("CREATED BOTH DOCX OK:\n ", out1, os.path.getsize(out1), "bytes\n ", out2, os.path.getsize(out2), "bytes")
