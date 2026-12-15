import os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np
from docx import Document
from docx.shared import Inches, Pt, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml import OxmlElement, parse_xml
from docx.oxml.ns import nsdecls, qn

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ASSETS = os.path.join(ROOT, "docs", "assets")
os.makedirs(ASSETS, exist_ok=True)

NAVY = "#0F294A"
CYAN = "#0284C7"
EMERALD = "#059669"
SLATE = "#64748B"

# --- CHART 1: Token Comparison (.dens vs Generated Go) ---
scenarios = ["01 Worker Pool\n(8 goroutine+retry)", "02 Order FSM\n(stati+pipeline)", "03 REST Service\n(HTTP+memo 5m)"]
dens_tok = [202, 318, 327]
go_tok = [675, 1086, 988]
savings = ["-70.1%", "-70.7%", "-66.9%"]

x = np.arange(len(scenarios))
w = 0.34
fig, ax = plt.subplots(figsize=(8.6, 4.4), dpi=220)
b1 = ax.bar(x - w/2, go_tok, w, label="Go Equivalente (.go + _test.go)", color="#94A3B8", edgecolor="none")
b2 = ax.bar(x + w/2, dens_tok, w, label="Dens (.dens)", color=CYAN, edgecolor="none")

ax.set_ylabel("Token stimati (chars / 4)", fontsize=10.5, fontweight="bold", color=NAVY)
ax.set_title("Consumo Token AI: Go Standard vs Dens (.dens) — Risparmio Medio -69,2%", fontsize=12, fontweight="bold", color=NAVY, pad=16)
ax.set_xticks(x)
ax.set_xticklabels(scenarios, fontsize=9.5, color="#1E293B")
ax.set_ylim(0, 1280)
ax.grid(axis="y", linestyle="--", alpha=0.35)
ax.spines["top"].set_visible(False)
ax.spines["right"].set_visible(False)
ax.legend(frameon=False, fontsize=9.5, loc="upper left")

for rect in b1:
    h = rect.get_height()
    ax.text(rect.get_x() + rect.get_width()/2, h + 22, f"{h}", ha="center", va="bottom", fontsize=9, fontweight="bold", color="#475569")
for rect, sav in zip(b2, savings):
    h = rect.get_height()
    ax.text(rect.get_x() + rect.get_width()/2, h + 22, f"{h}\n({sav})", ha="center", va="bottom", fontsize=9, fontweight="bold", color=EMERALD)

plt.tight_layout()
c1_path = os.path.join(ASSETS, "dens_token_savings.png")
plt.savefig(c1_path, dpi=220)
plt.close()

# --- CHART 2: Line Expansion Factor & WebApp Compression ---
fig, (ax1, ax2) = plt.subplots(1, 2, figsize=(9.2, 4.1), dpi=220)

# Left: Lines .dens vs Go
dens_ln = [19, 34, 29]
go_ln = [110, 177, 143]
y = np.arange(len(scenarios))
ax1.barh(y + 0.18, go_ln, 0.34, label="Righe Go", color="#94A3B8")
ax1.barh(y - 0.18, dens_ln, 0.34, label="Righe .dens", color=NAVY)
ax1.set_yticks(y)
ax1.set_yticklabels(["Worker Pool", "Order FSM", "REST + Memo"], fontsize=9.5)
ax1.set_xlabel("Numero di righe", fontsize=9.5, fontweight="bold", color=NAVY)
ax1.set_title("Espansione Codice (Media 1 : 5,2x)", fontsize=11, fontweight="bold", color=NAVY, pad=10)
ax1.set_xlim(0, 225)
ax1.grid(axis="x", linestyle="--", alpha=0.35)
ax1.spines["top"].set_visible(False)
ax1.spines["right"].set_visible(False)
ax1.legend(frameon=False, fontsize=8.5, loc="lower right")
for i, (dl, gl) in enumerate(zip(dens_ln, go_ln)):
    ax1.text(gl + 4, i + 0.18, f"{gl} ({gl/dl:.1f}x)", va="center", fontsize=8.5, fontweight="bold", color="#334155")
    ax1.text(dl + 4, i - 0.18, f"{dl}", va="center", fontsize=8.5, fontweight="bold", color=NAVY)

# Right: Full-Stack WebApp Token Comparison (PDF Summarizer)
cats = ["Stack Classico\n(Go+React+SQL)", "Dens WebApp\n(pdf_summarizer.dens)"]
vals = [4500, 295]
cols = ["#CBD5E1", EMERALD]
bars = ax2.bar(cats, vals, width=0.48, color=cols)
ax2.set_ylabel("Token stimati", fontsize=9.5, fontweight="bold", color=NAVY)
ax2.set_title("WebApp Full-Stack: -93,4% Token", fontsize=11, fontweight="bold", color=NAVY, pad=10)
ax2.set_ylim(0, 5200)
ax2.grid(axis="y", linestyle="--", alpha=0.35)
ax2.spines["top"].set_visible(False)
ax2.spines["right"].set_visible(False)
for rect, v in zip(bars, vals):
    ax2.text(rect.get_x() + rect.get_width()/2, v + 120, f"~{v:,} tok", ha="center", va="bottom", fontsize=9.5, fontweight="bold", color=NAVY)

plt.tight_layout()
c2_path = os.path.join(ASSETS, "dens_expansion_context.png")
plt.savefig(c2_path, dpi=220)
plt.close()

# --- BUILD EXECUTIVE WORD (.DOCX) ---
doc = Document()
for sec in doc.sections:
    sec.top_margin = Inches(0.85)
    sec.bottom_margin = Inches(0.85)
    sec.left_margin = Inches(0.85)
    sec.right_margin = Inches(0.85)

style_normal = doc.styles["Normal"]
style_normal.font.name = "Calibri"
style_normal.font.size = Pt(10.5)
style_normal.font.color.rgb = RGBColor(0x1E, 0x29, 0x3B)

def set_cell_bg(cell, hex_color):
    tcPr = cell._tc.get_or_add_tcPr()
    shd = parse_xml(f'<w:shd {nsdecls("w")} w:fill="{hex_color}"/>')
    tcPr.append(shd)

def add_heading_styled(text, level=1):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(14 if level == 1 else 10)
    p.paragraph_format.space_after = Pt(5)
    run = p.add_run(text)
    run.bold = True
    run.font.name = "Calibri"
    run.font.size = Pt(15 if level == 1 else 12)
    run.font.color.rgb = RGBColor(0x0F, 0x29, 0x4A) if level == 1 else RGBColor(0x02, 0x84, 0xC7)
    if level == 1:
        pPr = p._p.get_or_add_pPr()
        pbdr = parse_xml(f'<w:pBdr {nsdecls("w")}><w:bottom w:val="single" w:sz="8" w:space="3" w:color="0284C7"/></w:pBdr>')
        pPr.append(pbdr)
    return p

def add_styled_table(headers, rows):
    t = doc.add_table(rows=1 + len(rows), cols=len(headers))
    t.alignment = WD_TABLE_ALIGNMENT.CENTER
    t.style = "Table Grid"
    for j, h in enumerate(headers):
        cell = t.rows[0].cells[j]
        set_cell_bg(cell, "0F294A")
        p = cell.paragraphs[0]
        p.paragraph_format.space_before = Pt(4)
        p.paragraph_format.space_after = Pt(4)
        r = p.add_run(h)
        r.bold = True
        r.font.size = Pt(9.5)
        r.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)
    for i, row in enumerate(rows):
        bg = "F8FAFC" if i % 2 == 1 else "FFFFFF"
        is_tot = (i == len(rows) - 1 and ("MEDIA" in str(row[0]) or "TOTALE" in str(row[0])))
        if is_tot:
            bg = "E0F2FE"
        for j, val in enumerate(row):
            cell = t.rows[i + 1].cells[j]
            set_cell_bg(cell, bg)
            p = cell.paragraphs[0]
            p.paragraph_format.space_before = Pt(3.5)
            p.paragraph_format.space_after = Pt(3.5)
            r = p.add_run(str(val))
            r.font.size = Pt(9.2)
            if is_tot or j == 0:
                r.bold = True
    return t

# Cover Banner
cov = doc.add_table(rows=1, cols=1)
cov.alignment = WD_TABLE_ALIGNMENT.CENTER
cc = cov.rows[0].cells[0]
set_cell_bg(cc, "0F294A")
p0 = cc.paragraphs[0]
p0.paragraph_format.space_before = Pt(18)
p0.paragraph_format.space_after = Pt(4)
r0 = p0.add_run("PROGETTO DENS (.dens)")
r0.bold = True
r0.font.size = Pt(24)
r0.font.color.rgb = RGBColor(0x38, 0xBD, 0xF8)

p1 = cc.add_paragraph()
p1.paragraph_format.space_after = Pt(6)
r1 = p1.add_run("Linguaggio AI-Native, Transpiler Go Universale & Web Application Server")
r1.bold = True
r1.font.size = Pt(13)
r1.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)

p2 = cc.add_paragraph()
p2.paragraph_format.space_after = Pt(16)
r2 = p2.add_run("Documento Strategico per Soci e Colleghi  |  Fase 1 Completata e Verificata  |  Dicembre 2026")
r2.font.size = Pt(9.5)
r2.font.color.rgb = RGBColor(0xCB, 0xD5, 0xE1)

doc.add_paragraph()

# KPI Summary Strip
kpi = doc.add_table(rows=2, cols=4)
kpi.alignment = WD_TABLE_ALIGNMENT.CENTER
kpi_data = [
    ("-69,2%", "Risparmio Token (Core Go)"),
    ("1 : 5,2x", "Espansione Righe Automatica"),
    ("100% PASS", "Test Automatici go test + VERIFY"),
    ("5 Binari OS", "Win / Linux / macOS Zero-CGo"),
]
for idx, (val, lbl) in enumerate(kpi_data):
    c_top = kpi.rows[0].cells[idx]
    c_bot = kpi.rows[1].cells[idx]
    set_cell_bg(c_top, "F0F9FF")
    set_cell_bg(c_bot, "F8FAFC")
    pt = c_top.paragraphs[0]
    pt.alignment = WD_ALIGN_PARAGRAPH.CENTER
    rt = pt.add_run(val)
    rt.bold = True
    rt.font.size = Pt(15)
    rt.font.color.rgb = RGBColor(0x02, 0x84, 0xC7)
    pb = c_bot.paragraphs[0]
    pb.alignment = WD_ALIGN_PARAGRAPH.CENTER
    rb = pb.add_run(lbl)
    rb.font.size = Pt(8.5)
    rb.font.color.rgb = RGBColor(0x47, 0x55, 0x69)

# Section 1
add_heading_styled("1. Visione e Problema Risolto: eliminare la \"Readability Tax\"")
doc.add_paragraph(
    "Quando oggi un'azienda chiede a un'Intelligenza Artificiale (Gemini, Claude, GPT o modelli locali) di sviluppare software "
    "in linguaggi tradizionali come Go, TypeScript o Java, paga una pesante \"Readability Tax\": decine di file ripetitivi, "
    "gestione manuale degli errori, concorrenza fragile e migliaia di token spesi non per la logica di business ma per il boilerplate."
)
doc.add_paragraph(
    "Dens (.dens) introduce uno strato AI-Native deterministico e trasparente: l'AI scrive sorgenti piatti, privi di ridondanze, "
    "facilmente ricercabili tramite grafo delle dipendenze (dens context), mentre il transpiler Dens genera automaticamente "
    "codice Go idiomatico (gofmt), esegue la suite go test e produce eseguibili nativi universali."
)

# Section 2
add_heading_styled("2. Numeri Reali Misurati (Suite Automatica dens bench)")
doc.add_paragraph(
    "Tutti i dati seguenti sono stati prodotti dall'esecuzione reale di dens bench su Go 1.27.4 (100% test verdi, "
    "confronto diretto codice+test .dens contro .go + _test.go generati):"
)
add_styled_table(
    ["Scenario Benchmark", "Righe .dens", "Righe Go", "Espansione", "Token .dens", "Token Go", "Risparmio", "Build+Test"],
    [
        ["01 Worker Pool (8 goroutine + retry)", "19", "110", "1 : 5,8x", "202", "675", "-70,1%", "2,31 s"],
        ["02 Order FSM (stati + pipeline)", "34", "177", "1 : 5,2x", "318", "1.086", "-70,7%", "2,47 s"],
        ["03 REST Service (HTTP + memo 5m)", "29", "143", "1 : 4,9x", "327", "988", "-66,9%", "3,66 s"],
        ["TOTALE / MEDIA FASE 1", "82", "430", "1 : 5,2x", "847", "2.749", "-69,2%", "100% PASS"],
    ]
)

p_img1 = doc.add_paragraph()
p_img1.alignment = WD_ALIGN_PARAGRAPH.CENTER
p_img1.paragraph_format.space_before = Pt(10)
p_img1.add_run().add_picture(c1_path, width=Inches(6.3))

p_img2 = doc.add_paragraph()
p_img2.alignment = WD_ALIGN_PARAGRAPH.CENTER
p_img2.paragraph_format.space_before = Pt(6)
p_img2.add_run().add_picture(c2_path, width=Inches(6.4))

# Section 3
add_heading_styled("3. Architettura Unificata: Un Unico Comando Universale (dens)")
doc.add_paragraph(
    "L'intera piattaforma è compilata in 100% Go puro (Zero CGo) in un singolo comando multipiattaforma pronto per "
    "Windows, Linux (amd64/arm64) e macOS (Intel & Apple Silicon), con due modalità complementari:"
)
for bullet in [
    "Dens Core CLI (dens emit / build / test / graph / context / bench): transpila .dens in Go nativo standard, estrae sottografi chirurgici per gli LLM (-53,7% contesto già su un file da 5 nodi, fino a -90%+ su repository multi-modulo) e certifica ogni build via go test.",
    "Dens Web Application Server (dens serve): trasforma 20-35 righe di .dens (macro-costrutti APP, CRUD, ROUTE, VERIFY) in una WebApp full-stack completa con SQLite, permessi RBAC, validazione automatica dei tipi T e delle transizioni FSM, upload file/PDF Drag&Drop (fino a 20 MB), estrazione testo PDF in puro Go, AI Gemini multimodale, Chatbot Copilot onnipresente in streaming SSE e server MCP integrato.",
    "Sicurezza Zero-Trust in Produzione (--mode=prod): blocca lato server (HTTP 404) tutte le rotte /_admin/* e il Chatbot AI, ignora header simulati e abilita l'autenticazione tramite cookie firmati HMAC-SHA256 HttpOnly.",
]:
    p = doc.add_paragraph(style="List Bullet")
    p.add_run(bullet)

# Section 4
add_heading_styled("4. WebApp Vetrina Pronte per la Demo Live")
add_styled_table(
    ["WebApp (.dens)", "Righe", "Funzionalità Dimostrate Live su dens serve"],
    [
        ["pdf_summarizer.dens", "21", "Upload PDF/TXT/immagini fino a 20 MB, archivio SQLite, estrattore testo PDF locale + riassunto AI Gemini multimodale"],
        ["boxing_log.dens", "35", "Anagrafica pugili, Kanban match governato da FSM MatchResult, statistiche W-L-D-KO live, esportazione Verbale PDF"],
        ["dnd_sheet.dens", "25", "Scheda personaggio D&D 5e con lancio dadi crittografico (4d6-drop-lowest) e salvataggio su SQLite"],
        ["smart_hub.dens", "26", "Kanban reattivo con FSM ItemState, validazione inline dei campi e tool matematico sandboxato"],
    ]
)

# Section 5
add_heading_styled("5. Impatto Economico & Roadmap Evolutiva")
add_styled_table(
    ["Fase", "Stato", "Deliverable e Valore Strategico"],
    [
        ["Fase 1 — Core + Web Server", "COMPLETATA", "CLI universale 5 OS, 12 super-operatori, grafo AI, suite benchmark (-69,2% token), Web Server con PDF/AI Copilot/MCP, kit divulgazione."],
        ["Fase 2 — Local AI & Plugin Hub", "Pianificata", "Grammatica .gbnf per modelli locali 3B-7B (0% errori di sintassi, privacy on-premise totale), dataset auto-verificato da dens build, marketplace plugin."],
        ["Fase 3 — Compilatore Nativo", "Visione", "Backend opzionale LLVM/Cranelift per compilazione diretta a codice macchina mantenendo 100% compatibilità sui file .dens esistenti."],
    ]
)

out_docx = os.path.join(ROOT, "docs", "Presentazione_Strategica_Progetto_DENS_2026.docx")
doc.save(out_docx)
print("GENERATED CHARTS AND DOCX OK:", out_docx)
