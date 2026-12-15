import os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import matplotlib.patches as mpatches
from docx import Document
from docx.shared import Inches, Pt, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml import parse_xml
from docx.oxml.ns import nsdecls

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DOCS = os.path.join(ROOT, "docs")
ASSETS = os.path.join(DOCS, "assets")
os.makedirs(ASSETS, exist_ok=True)

# --- GENERATE CONCEPTUAL ARCHITECTURE DIAGRAM (PNG) ---
fig, ax = plt.subplots(figsize=(10.2, 4.3), dpi=220)
ax.set_xlim(0, 100)
ax.set_ylim(0, 46)
ax.axis("off")

def box(x, y, w, h, title, sub, fc, ec="#0F294A", tc="#FFFFFF", sc="#E2E8F0"):
    p = mpatches.FancyBboxPatch((x, y), w, h, boxstyle="round,pad=0.6,rounding_size=1.8", facecolor=fc, edgecolor=ec, linewidth=1.6)
    ax.add_patch(p)
    ax.text(x + w/2, y + h*0.64, title, ha="center", va="center", fontsize=10, fontweight="bold", color=tc)
    ax.text(x + w/2, y + h*0.28, sub, ha="center", va="center", fontsize=7.8, color=sc)

def arrow(x1, y1, x2, y2, lbl="", lx=None, ly=None):
    ax.annotate("", xy=(x2, y2), xytext=(x1, y1), arrowprops=dict(arrowstyle="-|>,head_width=0.35,head_length=0.55", color="#334155", lw=1.6))
    if lbl:
        ax.text(lx if lx is not None else (x1+x2)/2, ly if ly is not None else (y1+y2)/2 + 1.4, lbl, ha="center", va="center", fontsize=7.6, fontweight="bold", color="#0F294A")

ax.text(50, 43.2, "Architettura DENS: Dal Prompt AI al Codice Nativo & Ricerca Chirurgica su Grafo", ha="center", va="center", fontsize=12, fontweight="bold", color="#0F294A")

# Row 1: LLM -> .dens -> Core / Web
box(2, 22, 18, 14, "Agente AI / Umano", "Gemini, Claude, GPT\no Local AI (3B-7B)", "#0F294A")
box(26, 22, 20, 14, "Sorgente .dens", "Piatto, ASCII, 0 indent\nT, FSM, F, ?, |, par()\n-60% / -93% token", "#0284C7")

# Branch A: Transpiler Core
box(54, 29, 20, 10, "dens build / emit", "Lexer -> AST -> Codegen\n(gofmt + *_test.go)", "#059669")
box(79, 29, 19, 10, "Binario Go Nativo", "Win / Linux / macOS\n11,8x vs Python\nZero Dipendenze", "#1E293B")

# Branch B: Web Server
box(54, 15.5, 20, 10, "dens serve", "SQLite + RBAC + FSM\nUpload PDF 20 MB\nSecurity Gate VERIFY", "#7C3AED")
box(79, 15.5, 19, 10, "WebApp Full-Stack", "UI Kanban / Tabella\nAI Copilot SSE\nZero-Trust PROD", "#1E293B")

# Branch C: Surgical Graph Search (feedback loop back to LLM!)
box(25, 2.5, 58, 9.0, "Grafo Dipendenze DAG (dens graph / dens context)", "Estrae SOLO il simbolo e le sue dipendenze (12/41 nodi = -77% su .dens, -90,8% vs Go)", "#F0F9FF", ec="#0284C7", tc="#0F294A", sc="#334155")

arrow(20.6, 29, 25.4, 29, "genera", 23, 31.2)
arrow(46.6, 31.5, 53.4, 34, "Core", 49.8, 35.2)
arrow(74.6, 34, 78.4, 34)
arrow(46.6, 26.5, 53.4, 20.5, "Web", 49.5, 21.0)
arrow(74.6, 20.5, 78.4, 20.5)
arrow(36, 21.4, 36, 12.4, "indicizza", 41.2, 16.8)
ax.annotate("", xy=(11, 21.4), xytext=(24.2, 7.0), arrowprops=dict(arrowstyle="-|>,head_width=0.35,head_length=0.55", color="#0284C7", lw=1.6, connectionstyle="arc3,rad=-0.22"))
ax.text(10.0, 9.2, "Contesto chirurgico\n(-90,8% token)", ha="center", va="center", fontsize=7.6, fontweight="bold", color="#0284C7")

plt.tight_layout()
diag_path = os.path.join(ASSETS, "dens_how_it_works.png")
plt.savefig(diag_path, dpi=220)
plt.close()

# --- BUILD WORD DOCUMENT ---
NAVY_RGB = RGBColor(0x0F, 0x29, 0x4A)
CYAN_RGB = RGBColor(0x02, 0x84, 0xC7)
TEXT_RGB = RGBColor(0x1E, 0x29, 0x3B)

def set_bg(cell, hex_c):
    cell._tc.get_or_add_tcPr().append(parse_xml(f'<w:shd {nsdecls("w")} w:fill="{hex_c}"/>'))

doc = Document()
for sec in doc.sections:
    sec.top_margin = Inches(0.8); sec.bottom_margin = Inches(0.8)
    sec.left_margin = Inches(0.8); sec.right_margin = Inches(0.8)
doc.styles["Normal"].font.name = "Calibri"
doc.styles["Normal"].font.size = Pt(10.5)
doc.styles["Normal"].font.color.rgb = TEXT_RGB

def add_h(text, level=1):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(13 if level == 1 else 9)
    p.paragraph_format.space_after = Pt(4)
    r = p.add_run(text); r.bold = True
    r.font.size = Pt(14.5 if level == 1 else 11.5)
    r.font.color.rgb = NAVY_RGB if level == 1 else CYAN_RGB
    if level == 1:
        p._p.get_or_add_pPr().append(parse_xml(f'<w:pBdr {nsdecls("w")}><w:bottom w:val="single" w:sz="8" w:space="3" w:color="0284C7"/></w:pBdr>'))

def add_callout(title, body, bg="F0F9FF", border="0284C7"):
    tb = doc.add_table(rows=1, cols=1); tb.alignment = WD_TABLE_ALIGNMENT.CENTER
    c = tb.rows[0].cells[0]; set_bg(c, bg)
    c._tc.get_or_add_tcPr().append(parse_xml(f'<w:tcBorders {nsdecls("w")}><w:left w:val="single" w:sz="18" w:space="0" w:color="{border}"/><w:top w:val="none"/><w:right w:val="none"/><w:bottom w:val="none"/></w:tcBorders>'))
    p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(5); p.paragraph_format.space_after = Pt(5)
    rt = p.add_run(title + "\n"); rt.bold = True; rt.font.size = Pt(10.5); rt.font.color.rgb = NAVY_RGB
    rb = p.add_run(body); rb.font.size = Pt(9.8); rb.font.color.rgb = TEXT_RGB
    doc.add_paragraph()

def add_code(code_str):
    tb = doc.add_table(rows=1, cols=1); tb.alignment = WD_TABLE_ALIGNMENT.CENTER
    c = tb.rows[0].cells[0]; set_bg(c, "0F172A")
    p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(5); p.paragraph_format.space_after = Pt(5)
    r = p.add_run(code_str); r.font.name = "Consolas"; r.font.size = Pt(8.8); r.font.color.rgb = RGBColor(0xA5, 0xF3, 0xFC)
    doc.add_paragraph()

def add_table(headers, rows, hi_first=False):
    t = doc.add_table(rows=1 + len(rows), cols=len(headers))
    t.alignment = WD_TABLE_ALIGNMENT.CENTER; t.style = "Table Grid"
    for j, h in enumerate(headers):
        c = t.rows[0].cells[j]; set_bg(c, "0F294A")
        p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(4); p.paragraph_format.space_after = Pt(4)
        r = p.add_run(h); r.bold = True; r.font.size = Pt(9.2); r.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)
    for i, row in enumerate(rows):
        bg = "E0F2FE" if (hi_first and i == 0) else ("F8FAFC" if i % 2 == 1 else "FFFFFF")
        for j, v in enumerate(row):
            c = t.rows[i + 1].cells[j]; set_bg(c, bg)
            p = c.paragraphs[0]; p.paragraph_format.space_before = Pt(3.5); p.paragraph_format.space_after = Pt(3.5)
            r = p.add_run(str(v)); r.font.size = Pt(9.0)
            if (hi_first and i == 0) or j == 0: r.bold = True
    doc.add_paragraph()

# Banner
tb = doc.add_table(rows=1, cols=1); tb.alignment = WD_TABLE_ALIGNMENT.CENTER
cc = tb.rows[0].cells[0]; set_bg(cc, "0F294A")
p0 = cc.paragraphs[0]; p0.paragraph_format.space_before = Pt(16); p0.paragraph_format.space_after = Pt(4)
r0 = p0.add_run("COME FUNZIONA IL LINGUAGGIO DENS (.dens)"); r0.bold = True; r0.font.size = Pt(20); r0.font.color.rgb = RGBColor(0x38, 0xBD, 0xF8)
p1 = cc.add_paragraph(); p1.paragraph_format.space_after = Pt(5)
r1 = p1.add_run("Strutture, Compattezza Semantica, Ottimizzazione per LLM (Scrittura & Ricerca) e Leggibilita' Umana"); r1.bold = True; r1.font.size = Pt(11.5); r1.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)
p2 = cc.add_paragraph(); p2.paragraph_format.space_after = Pt(14)
r2 = p2.add_run("Guida Concettuale & Tecnica  |  Progetto DENS v1.0  |  Dicembre 2026"); r2.font.size = Pt(9.2); r2.font.color.rgb = RGBColor(0xCB, 0xD5, 0xE1)
doc.add_paragraph()

# Sec 1
add_h("1. Cos'e' Dens e Come Funziona la Pipeline")
doc.add_paragraph(
    "Dens (.dens) e' un linguaggio di programmazione AI-Native progettato per eliminare la 'Readability Tax': "
    "lo spreco di token, tempo e probabilita' di errore causato dal far scrivere agli LLM linguaggi nati negli anni '70 per occhi umani. "
    "Un singolo comando universale (dens, in Go puro senza dipendenze C su Windows, Linux e macOS) gestisce l'intero ciclo:"
)
for b in [
    "Dens Core (dens build / dens emit): transpila il file .dens in codice Go standard (gofmt) + test *_test.go e compila un binario nativo ad altissime prestazioni.",
    "Dens Web Server (dens serve): espande i macro-costrutti web (APP, CRUD, ROUTE, VERIFY) in una WebApp full-stack completa con SQLite, permessi RBAC, upload PDF/file 20 MB, interfaccia reattiva e Chatbot AI Copilot.",
    "Grafo Chirurgico AI (dens graph / dens context): indicizza ogni simbolo e dipendenza in un DAG piatto per far leggere all'AI solo le righe strettamente necessarie.",
]:
    p = doc.add_paragraph(style="List Bullet"); p.add_run(b)

p_d = doc.add_paragraph(); p_d.alignment = WD_ALIGN_PARAGRAPH.CENTER
p_d.add_run().add_picture(diag_path, width=Inches(6.6))

# Sec 2
add_h("2. Le Strutture Portanti (Data-Oriented Functional Graph)")
doc.add_paragraph(
    "Dens elimina classi, ereditarieta', gerarchie OOP e stato nascosto. Un programma Dens e' un insieme piatto di nodi espliciti e componibili:"
)
add_table(
    ["Struttura", "Sigla", "Cosa definisce", "Cosa genera automaticamente"],
    [
        ["Modulo & Import", "M, I", "Package e librerie standard", "Header Go package + import (...)"],
        ["Dati + Vincoli", "T", "Struct piatta con vincoli inline ([>0], [email], [18..120], [len>2])", "struct Go + JSON tags + metodo Validate() error"],
        ["Macchina a Stati", "FSM", "Stati e transizioni legali (Nuovo->Pagato|Annullato)", "Enum tipizzato + mappa + Valid() + CanTransition(to) error"],
        ["Funzioni + Effetti", "F", "Funzioni pure o con effetti [net,conc,db], opzionalmente memo(5m)", "Funzione Go + eventuale cache TTL sync.RWMutex"],
        ["Super-Operatori", "?, |, !, par, retry, HTTP", "Guardie piatte, pipeline, errori railway, worker pool, API JSON", "Da 15 a 80 righe di Go thread-safe per ogni riga .dens"],
        ["Test & Verifica", "TEST / VERIFY", "Asserzioni deterministiche inline", "File *_test.go (go test) o test HTTP in SQLite :memory:"],
    ]
)

# Sec 3
add_h("3. Perche' e' Cosi' Compatto: Compressione Semantica, NON Offuscamento")
doc.add_paragraph(
    "Dens non risparmia token togliendo nomi alle variabili o rendendo il codice criptico: risparmia token comprimendo "
    "interi pattern architetturali ripetitivi in un solo super-operatore dichiarativo. Esempio reale dal benchmark 01_worker_pool.dens:"
)
add_code(
    "// 1 RIGA DI DENS (~14 token):\n"
    "R par(8) urls | retry(3,10ms) timeout(2s) mockFetch!\n\n"
    "// ESPANSA DAL TRANSPILER IN ~55 RIGHE DI GO THREAD-SAFE (~260 token):\n"
    "// -> chan int bufferizzato + pool limitato a 8 goroutine + sync.WaitGroup\n"
    "// -> loop 3 retry con backoff 10ms + context.WithTimeout(2s) + defer cancel()\n"
    "// -> raccolta risultati ed errori protetta da sync.Mutex (zero data race!)"
)
doc.add_paragraph(
    "Sul caso d'uso enterprise FinTech (Motore di Clearing, Antifrode, FX Cache & Riconciliazione, 100% test PASS), "
    "Dens e' risultato piu' compatto persino di Python, mantenendo la velocita' nativa di Go:"
)
add_table(
    ["Linguaggio", "Righe", "Token Stimati", "Risparmio Dens", "Tempo Stress Reale"],
    [
        ["Dens (.dens -> Go Nativo)", "177", "2.609", "Baseline (migliore)", "18,61 ms (1,0x)"],
        ["Python 3.13", "413", "4.166", "Dens risparmia -37,4%", "219,94 ms (11,8x piu' lento)"],
        ["Java 25 LTS", "321", "4.513", "Dens risparmia -42,2%", "58,40 ms (3,1x piu' lento)"],
        ["Go 1.27 Nativo", "854", "6.481", "Dens risparmia -59,7%", "18,61 ms (1,0x)"],
    ],
    hi_first=True
)

# Sec 4
add_h("4. Perche' e' Ottimizzato per gli LLM: Generazione e Ricerca")
add_h("4.1 Lato Generazione (Scrittura)", level=2)
for g in [
    "Tokenizer BPE friendly (Solo ASCII): nessun simbolo Unicode esotico che brucia 2-3 token. Solo operatori ASCII ad altissima frequenza (?, |, ->, =>, !, ??).",
    "Zero spreco tipografico: niente indentazione, niente righe vuote, niente ';'. Ogni token generato porta informazione utile -> meno costi API, generazione 3x-5x piu' rapida.",
    "Zero annidamenti profondi: guardie piatte (?) e pipeline lineari (|) eliminano le piramidi di if/for dove gli LLM sbagliano parentesi e logica.",
    "Pronto per modelli locali (3B-7B): con il 60-70% di token in meno e verifica automatica dens build, anche piccoli LLM locali on-premise possono produrre software enterprise verificato.",
]:
    p = doc.add_paragraph(style="List Bullet"); p.add_run(g)

add_h("4.2 Lato Ricerca su Codebase Grandi (dens context)", level=2)
doc.add_paragraph(
    "Nei progetti reali, il 70% del consumo di token di un agente AI non e' scrivere codice, ma cercare tra i file per capire "
    "cosa modificare. Poiche' Dens e' piatto, privo di stato nascosto e con 1 istruzione per riga, `dens context <dir> <simbolo>` "
    "estrae in millisecondi solo il sottografo esatto delle dipendenze dirette e transitive. Nel benchmark FinTech (41 nodi), "
    "per modificare `evaluatePayment` l'AI carica solo 12 nodi = 595 token invece di 2.587 del file .dens (-77,0%) e invece "
    "dei 6.481 token del microservizio Go equivalente (-90,8% di token di lettura!)."
)

# Sec 5
add_h("5. Ma un Umano lo Capisce? (Risposta Onesta e Concreta)")
add_callout(
    "Verdetto: SI', si impara a leggerlo in 15 minuti — e in ogni caso esiste sempre `dens emit`!",
    "Dens non e' codice macchina né una lingua criptica: e' una notazione dichiarativa ad alta densita', simile a SQL, "
    "formule Excel avanzate e diagrammi a stati. Le regole di business emergono persino piu' chiaramente che in Java o Go."
)

doc.add_paragraph("Guarda queste 3 righe reali di Dens — anche un analista non programmatore le legge in 5 secondi:")
add_code(
    "T Customer(id:i[>0],email:s[email],age:i[18..120],active:b)\n"
    "FSM OrderState(Nuovo->Pagato|Annullato,Pagato->Spedito|Rimborsato,Spedito->Consegnato)\n"
    "R ? a>=1000=>0.25 | a>=500=>0.15 | a>=100=>0.05 | _=>0.0"
)
add_table(
    ["Aspetto della Lettura Umana", "Valutazione Reale"],
    [
        ["Regole di business (validazioni T, stati FSM, scaglioni ?)", "Immediatamente leggibile (piu' chiaro di 100 righe di if/switch in Go o Java)."],
        ["Simboli compatti (?, |, @(), !, ??, R) e zero indentazione", "Richiede 10-15 minuti di abitudine iniziale; l'umano non e' comunque obbligato a scriverlo a mano."],
        ["Audit di sicurezza, code review, debug approfondito", "Comando `dens emit file.dens`: in 1 millisecondo stampa Go 100% standard, formattato gofmt, leggibile da qualunque sviluppatore Go al mondo."],
    ]
)

out_docx = os.path.join(DOCS, "Come_Funziona_il_Linguaggio_DENS_2026.docx")
doc.save(out_docx)
print("GENERATED DIAGRAM & DOCX OK:", diag_path, out_docx, os.path.getsize(out_docx), "bytes")
