#!/usr/bin/env python3
"""
Dens MCP Server (JSON-RPC 2.0 over stdio)
Permette a Claude Desktop, Cursor, Antigravity e agenti esterni di:
- Leggere DENS_AI_MANUAL.md e SYNTAX_CATALOG.md
- Estrarre sottografi chirurgici tramite `dens context <dir> <simbolo>`
- Listare app .dens attive e log di errore
- Eseguire deploy a caldo (con Security Gate + VERIFY) su Dens Server
"""
import json, os, subprocess, sys, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CFG_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), "mcp_config.json")
CFG = json.load(open(CFG_PATH, encoding="utf-8")) if os.path.exists(CFG_PATH) else {"server_url": "http://localhost:8090"}
BASE = CFG.get("server_url", "http://localhost:8090").rstrip("/")

TOOLS = [
    {"name": "dens_read_manual", "description": "Restituisce il manuale completo Dens (.dens) per agenti AI", "inputSchema": {"type": "object", "properties": {}}},
    {"name": "dens_context", "description": "Estrae solo il simbolo richiesto e le sue dipendenze dal grafo .dens", "inputSchema": {"type": "object", "properties": {"path": {"type": "string"}, "symbol": {"type": "string"}}, "required": ["path", "symbol"]}},
    {"name": "dens_list_apps", "description": "Elenca tutte le WebApp .dens attive su Dens Server", "inputSchema": {"type": "object", "properties": {}}},
    {"name": "dens_deploy_app", "description": "Verifica in sandbox SQLite e pubblica a caldo una WebApp .dens", "inputSchema": {"type": "object", "properties": {"file_name": {"type": "string"}, "source": {"type": "string"}}, "required": ["file_name", "source"]}},
    {"name": "dens_read_logs", "description": "Legge gli ultimi errori dai log del Dens Server", "inputSchema": {"type": "object", "properties": {}}},
]

def handle_tool(name, args):
    if name == "dens_read_manual":
        p = os.path.join(ROOT, "docs", "DENS_AI_MANUAL.md")
        return open(p, encoding="utf-8").read() if os.path.exists(p) else "Manuale non trovato."
    if name == "dens_context":
        exe = os.path.join(ROOT, "bin", "dens.exe" if os.name == "nt" else "dens")
        out = subprocess.check_output([exe, "context", args["path"], args["symbol"]], text=True, stderr=subprocess.STDOUT)
        return out
    if name == "dens_list_apps":
        return urllib.request.urlopen(f"{BASE}/_admin/state", timeout=8).read().decode("utf-8")
    if name == "dens_deploy_app":
        req = urllib.request.Request(f"{BASE}/_admin/deploy", data=json.dumps(args).encode(), headers={"Content-Type": "application/json"})
        return urllib.request.urlopen(req, timeout=15).read().decode("utf-8")
    if name == "dens_read_logs":
        return urllib.request.urlopen(f"{BASE}/_admin/logs", timeout=8).read().decode("utf-8")
    raise ValueError(f"Tool sconosciuto: {name}")

def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        req = json.loads(line)
        mid = req.get("id")
        method = req.get("method", "")
        try:
            if method == "initialize":
                res = {"protocolVersion": "2024-11-05", "serverInfo": {"name": "dens-mcp", "version": "1.0.0"}, "capabilities": {"tools": {}}}
            elif method == "tools/list":
                res = {"tools": TOOLS}
            elif method == "tools/call":
                p = req.get("params", {})
                txt = handle_tool(p.get("name", ""), p.get("arguments", {}))
                res = {"content": [{"type": "text", "text": txt}]}
            else:
                res = {}
            if mid is not None:
                sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": mid, "result": res}) + "\n")
                sys.stdout.flush()
        except Exception as e:
            if mid is not None:
                sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": mid, "error": {"code": -32000, "message": str(e)}}) + "\n")
                sys.stdout.flush()

if __name__ == "__main__":
    main()
