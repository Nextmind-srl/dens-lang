"""Builds docs/DENS_AI_MANUAL.md (full manual) from the modules in docs/manual/.
The harness loads core.md always (fixed prefix, cacheable) + the modules of the task's macro-category."""
from pathlib import Path

HERE = Path(__file__).resolve().parent
PARTS = ["core", "http", "sql", "fsm", "concurrency"]
CATEGORIES = {  # macro-category -> modules appended after core
    "logic": ["fsm"],
    "concurrency": ["fsm", "concurrency"],
    "web-db": ["http", "sql"],
    "all": ["http", "sql", "fsm", "concurrency"],
}

def build(modules):
    return "\n\n".join((HERE / f"{p}.md").read_text(encoding="utf-8").strip() for p in ["core"] + modules) + "\n"

if __name__ == "__main__":
    hdr = "<!-- GENERATED from docs/manual/*.md (core + http + sql + fsm + concurrency). Edit the modules, then rebuild:\n     python docs/manual/build_manual.py  -->\n"
    (HERE.parent / "DENS_AI_MANUAL.md").write_text(hdr + build(PARTS[1:]), encoding="utf-8")
    for cat, mods in CATEGORIES.items():
        print(cat, len(build(mods)), "chars")
