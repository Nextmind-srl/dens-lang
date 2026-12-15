package webserver

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Nextmind-srl/dens-lang/internal/parser"

	_ "modernc.org/sqlite"
)

type ServerConfig struct {
	Port      int
	AppsDir   string
	DBPath    string
	ProdMode  bool
	SingleApp string
}

type AuditEntry struct {
	Timestamp string `json:"timestamp"`
	Module    string `json:"module"`
	Action    string `json:"action"`
	Role      string `json:"role"`
	Status    int    `json:"status"`
	LatencyUs int64  `json:"latency_us"`
}

type ErrorLogEntry struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Level     string `json:"level"`
	Module    string `json:"module"`
	Path      string `json:"path"`
	Message   string `json:"message"`
}

type VerifyResult struct {
	Raw    string `json:"raw"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

type WebField struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Constraint string   `json:"constraint,omitempty"`
	EnumValues []string `json:"enum_values,omitempty"`
}

type WebEntity struct {
	Name   string     `json:"name"`
	Fields []WebField `json:"fields"`
}

type WebEndpoint struct {
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	AllowedRole []string `json:"allowed_roles"`
	Op          string   `json:"op"` // list|get|insert|update|delete|route
	Target      string   `json:"target"`
	InlineJS    string   `json:"-"`
	AuditAction string   `json:"audit_action"`
}

type WebWidget struct {
	Kind       string     `json:"kind"` // table|kanban|cards|action|widget
	Title      string     `json:"title"`
	From       string     `json:"from,omitempty"`
	GroupBy    string     `json:"group_by,omitempty"`
	Type       string     `json:"type,omitempty"`
	Cols       []string   `json:"cols,omitempty"`
	Call       string     `json:"call,omitempty"`
	FieldSpecs []WebField `json:"field_specs,omitempty"`
}

type WebModule struct {
	Name          string                      `json:"name"`
	FileName      string                      `json:"file_name"`
	Source        string                      `json:"source"`
	Title         string                      `json:"title"`
	Subtitle      string                      `json:"subtitle"`
	Theme         string                      `json:"theme"`
	Accent        string                      `json:"accent"`
	AllowNet      []string                    `json:"allow_net,omitempty"`
	Entities      map[string]*WebEntity       `json:"entities"`
	FSMs          map[string]*parser.FSMDecl  `json:"fsms,omitempty"`
	Endpoints     []*WebEndpoint              `json:"endpoints"`
	Widgets       []WebWidget                 `json:"widgets"`
	VerifyCases   []parser.VerifyLine         `json:"-"`
	VerifyResults []VerifyResult              `json:"verify_results"`
	LoadedAt      string                      `json:"loaded_at"`
}

type DensServer struct {
	mu        sync.RWMutex
	cfg       ServerConfig
	db        *sql.DB
	modules   map[string]*WebModule
	fileMtime map[string]time.Time
	audit     []AuditEntry
	secret    []byte
}

func initSQLite(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	schema := `
	CREATE TABLE IF NOT EXISTS records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		entity TEXT NOT NULL,
		data_json TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_records_entity ON records(entity);
	CREATE TABLE IF NOT EXISTS audit_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts TEXT NOT NULL, module TEXT, action TEXT, role TEXT, status INTEGER, latency_us INTEGER
	);
	CREATE TABLE IF NOT EXISTS error_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TEXT NOT NULL, level TEXT, module TEXT, path TEXT, message TEXT
	);
	CREATE TABLE IF NOT EXISTS ai_proposals (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TEXT NOT NULL, trigger_type TEXT, target_name TEXT, status TEXT,
		question TEXT, explanation TEXT, proposed_source TEXT, sandbox_ok INTEGER, sandbox_detail TEXT
	);`
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	return db, nil
}

func dbInsert(db *sql.DB, entity string, payload map[string]any) (map[string]any, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	jb, _ := json.Marshal(payload)
	res, err := db.Exec(`INSERT INTO records(entity,data_json,created_at,updated_at) VALUES(?,?,?,?)`, entity, string(jb), now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	out := map[string]any{"id": id, "_created_at": now, "_updated_at": now}
	for k, v := range payload {
		out[k] = v
	}
	return out, nil
}

func dbList(db *sql.DB, entity string, q url.Values) ([]map[string]any, error) {
	rows, err := db.Query(`SELECT id,data_json,created_at,updated_at FROM records WHERE entity=? ORDER BY id DESC`, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var raw, ca, ua string
		if rows.Scan(&id, &raw, &ca, &ua) != nil {
			continue
		}
		obj := map[string]any{}
		_ = json.Unmarshal([]byte(raw), &obj)
		obj["id"] = id
		obj["_created_at"] = ca
		obj["_updated_at"] = ua
		match := true
		for fk, fv := range q {
			if len(fv) == 0 || fv[0] == "" {
				continue
			}
			if !strings.Contains(strings.ToLower(fmt.Sprint(obj[fk])), strings.ToLower(fv[0])) {
				match = false
				break
			}
		}
		if match {
			out = append(out, obj)
		}
	}
	return out, nil
}

func dbGet(db *sql.DB, entity string, id int64) (map[string]any, bool, error) {
	var raw, ca, ua string
	err := db.QueryRow(`SELECT data_json,created_at,updated_at FROM records WHERE entity=? AND id=?`, entity, id).Scan(&raw, &ca, &ua)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	obj := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &obj)
	obj["id"] = id
	obj["_created_at"] = ca
	obj["_updated_at"] = ua
	return obj, true, nil
}

func dbUpdate(db *sql.DB, entity string, id int64, payload map[string]any) (map[string]any, bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	jb, _ := json.Marshal(payload)
	res, err := db.Exec(`UPDATE records SET data_json=?, updated_at=? WHERE entity=? AND id=?`, string(jb), now, entity, id)
	if err != nil {
		return nil, false, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return nil, false, nil
	}
	out := map[string]any{"id": id, "_updated_at": now}
	for k, v := range payload {
		out[k] = v
	}
	return out, true, nil
}

func dbDelete(db *sql.DB, entity string, id int64) (bool, error) {
	res, err := db.Exec(`DELETE FROM records WHERE entity=? AND id=?`, entity, id)
	if err != nil {
		return false, err
	}
	aff, _ := res.RowsAffected()
	return aff > 0, nil
}

func buildWebModule(src, fileName string) (*WebModule, error) {
	ast, err := parser.Parse(src, fileName)
	if err != nil {
		return nil, err
	}
	wm := &WebModule{
		Name:        ast.Module,
		FileName:    fileName,
		Source:      src,
		Title:       ast.Module,
		Theme:       "corporate",
		Entities:    map[string]*WebEntity{},
		FSMs:        map[string]*parser.FSMDecl{},
		VerifyCases: ast.Verifies,
		LoadedAt:    time.Now().Format("15:04:05"),
	}
	if ast.App != nil {
		wm.Title = ast.App.Title
		wm.Subtitle = ast.App.Subtitle
		wm.Theme = ast.App.Theme
		wm.Accent = ast.App.Accent
		wm.AllowNet = ast.App.AllowNet
	}
	for _, fsm := range ast.FSMs {
		wm.FSMs[fsm.Name] = fsm
	}
	for _, td := range ast.Types {
		we := &WebEntity{Name: td.Name}
		for _, fd := range td.Fields {
			wf := WebField{Name: fd.Name, Type: normalizeWebType(fd.Type), Constraint: fd.Constraint, EnumValues: fd.EnumValues}
			if fsm, ok := wm.FSMs[fd.Type]; ok {
				wf.Type = "enum"
				wf.EnumValues = fsm.States
			}
			we.Fields = append(we.Fields, wf)
		}
		wm.Entities[td.Name] = we
	}
	for _, cr := range ast.CRUDs {
		tag := strings.ToUpper(cr.TypeName)
		wm.Endpoints = append(wm.Endpoints,
			&WebEndpoint{Method: "GET", Path: cr.Path, AllowedRole: cr.ReadRole, Op: "list", Target: cr.TypeName, AuditAction: "LIST_" + tag},
			&WebEndpoint{Method: "GET", Path: cr.Path + "/:id", AllowedRole: cr.ReadRole, Op: "get", Target: cr.TypeName, AuditAction: "GET_" + tag},
			&WebEndpoint{Method: "POST", Path: cr.Path, AllowedRole: cr.WriteRole, Op: "insert", Target: cr.TypeName, AuditAction: "CREATE_" + tag},
			&WebEndpoint{Method: "PUT", Path: cr.Path + "/:id", AllowedRole: cr.WriteRole, Op: "update", Target: cr.TypeName, AuditAction: "UPDATE_" + tag},
			&WebEndpoint{Method: "DELETE", Path: cr.Path + "/:id", AllowedRole: cr.WriteRole, Op: "delete", Target: cr.TypeName, AuditAction: "DELETE_" + tag},
		)
		var cols []string
		if ent, ok := wm.Entities[cr.TypeName]; ok {
			for _, f := range ent.Fields {
				cols = append(cols, f.Name)
			}
		}
		for _, vp := range strings.Split(cr.ViewSpec, "+") {
			vp = strings.TrimSpace(vp)
			switch {
			case vp == "table" || vp == "t":
				wm.Widgets = append(wm.Widgets, WebWidget{Kind: "table", Title: cr.TypeName, From: cr.TypeName, Cols: cols})
			case vp == "cards" || vp == "c":
				wm.Widgets = append(wm.Widgets, WebWidget{Kind: "cards", Title: cr.TypeName, From: cr.TypeName, Cols: cols})
			case strings.HasPrefix(vp, "kanban:") || strings.HasPrefix(vp, "k:"):
				gb := strings.TrimPrefix(strings.TrimPrefix(vp, "kanban:"), "k:")
				wm.Widgets = append(wm.Widgets, WebWidget{Kind: "kanban", Title: cr.TypeName + " Kanban", From: cr.TypeName, GroupBy: gb, Cols: cols})
			}
		}
	}
	for _, rt := range ast.Routes {
		audit := rt.Method + "_" + strings.ToUpper(strings.Trim(strings.ReplaceAll(rt.Path, "/", "_"), "_"))
		wm.Endpoints = append(wm.Endpoints, &WebEndpoint{
			Method: rt.Method, Path: rt.Path, AllowedRole: rt.Roles, Op: "route",
			Target: rt.TargetFn, InlineJS: rt.InlineJS, AuditAction: audit,
		})
		if rt.ToolTitle != "" {
			var fs []WebField
			for _, fd := range rt.InFields {
				wf := WebField{Name: fd.Name, Type: normalizeWebType(fd.Type), EnumValues: fd.EnumValues}
				if fsm, ok := wm.FSMs[fd.Type]; ok {
					wf.Type = "enum"
					wf.EnumValues = fsm.States
				}
				fs = append(fs, wf)
			}
			wm.Widgets = append(wm.Widgets, WebWidget{
				Kind: "action", Title: rt.ToolTitle, Call: rt.Method + " " + rt.Path, FieldSpecs: fs,
			})
		}
	}
	for _, wd := range ast.Widgets {
		call := ""
		if wd.Path != "" {
			call = wd.Method + " " + wd.Path
		}
		wm.Widgets = append(wm.Widgets, WebWidget{Kind: "widget", Type: wd.Name, Title: wd.Title, Call: call})
	}
	if len(wm.Endpoints) == 0 {
		return nil, fmt.Errorf("SECURITY GATE: modulo web %s senza CRUD o ROUTE", wm.Name)
	}
	return wm, nil
}

func normalizeWebType(t string) string {
	switch t {
	case "s", "str":
		return "str"
	case "i", "f", "n", "num":
		return "num"
	case "b", "bool":
		return "bool"
	case "d", "date":
		return "date"
	case "file":
		return "file"
	default:
		return t
	}
}

func validateWebEntity(wm *WebModule, ent *WebEntity, payload map[string]any, existing map[string]any) error {
	for _, f := range ent.Fields {
		val, ok := payload[f.Name]
		if !ok || strings.TrimSpace(fmt.Sprint(val)) == "" {
			return fmt.Errorf("campo obbligatorio mancante: %s", f.Name)
		}
		if f.Type == "enum" && len(f.EnumValues) > 0 {
			sv := fmt.Sprint(val)
			valid := false
			for _, ev := range f.EnumValues {
				if sv == ev {
					valid = true
					break
				}
			}
			if !valid {
				return fmt.Errorf("valore non valido per %s: %q (ammessi: %s)", f.Name, sv, strings.Join(f.EnumValues, "|"))
			}
			// Enforce FSM transitions on UPDATE if field matches an FSM!
			if existing != nil {
				oldVal := fmt.Sprint(existing[f.Name])
				if oldVal != "" && oldVal != sv {
					for _, fsm := range wm.FSMs {
						if len(fsm.States) == len(f.EnumValues) && fsm.States[0] == f.EnumValues[0] {
							allowed := false
							for _, nxt := range fsm.Transitions[oldVal] {
								if nxt == sv {
									allowed = true
									break
								}
							}
							if !allowed {
								return fmt.Errorf("transizione FSM non valida su %s: %s -> %s", f.Name, oldVal, sv)
							}
						}
					}
				}
			}
		}
		if f.Constraint != "" {
			c := f.Constraint
			sv := fmt.Sprint(val)
			num, numErr := strconv.ParseFloat(sv, 64)
			switch {
			case c == "email":
				if !strings.Contains(sv, "@") || !strings.Contains(sv, ".") {
					return fmt.Errorf("email non valida per %s", f.Name)
				}
			case c == "nonempty":
				if strings.TrimSpace(sv) == "" {
					return fmt.Errorf("%s non puo' essere vuoto", f.Name)
				}
			case strings.HasPrefix(c, "len>="):
				n, _ := strconv.Atoi(strings.TrimPrefix(c, "len>="))
				if len(sv) < n {
					return fmt.Errorf("%s deve avere lunghezza >= %d", f.Name, n)
				}
			case strings.HasPrefix(c, "len>"):
				n, _ := strconv.Atoi(strings.TrimPrefix(c, "len>"))
				if len(sv) <= n {
					return fmt.Errorf("%s deve avere lunghezza > %d", f.Name, n)
				}
			case strings.Contains(c, ".."):
				rng := strings.SplitN(c, "..", 2)
				lo, _ := strconv.ParseFloat(rng[0], 64)
				hi, _ := strconv.ParseFloat(rng[1], 64)
				if numErr != nil || num < lo || num > hi {
					return fmt.Errorf("%s fuori intervallo [%s..%s]", f.Name, rng[0], rng[1])
				}
			case strings.HasPrefix(c, ">="):
				n, _ := strconv.ParseFloat(strings.TrimPrefix(c, ">="), 64)
				if numErr != nil || num < n {
					return fmt.Errorf("%s deve essere >= %v", f.Name, n)
				}
			case strings.HasPrefix(c, ">"):
				n, _ := strconv.ParseFloat(strings.TrimPrefix(c, ">"), 64)
				if numErr != nil || num <= n {
					return fmt.Errorf("%s deve essere > %v", f.Name, n)
				}
			case strings.HasPrefix(c, "<="):
				n, _ := strconv.ParseFloat(strings.TrimPrefix(c, "<="), 64)
				if numErr != nil || num > n {
					return fmt.Errorf("%s deve essere <= %v", f.Name, n)
				}
			case strings.HasPrefix(c, "<"):
				n, _ := strconv.ParseFloat(strings.TrimPrefix(c, "<"), 64)
				if numErr != nil || num >= n {
					return fmt.Errorf("%s deve essere < %v", f.Name, n)
				}
			}
		}
	}
	return nil
}

func matchRoute(pattern, actual string) (bool, map[string]string) {
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	aSegs := strings.Split(strings.Trim(actual, "/"), "/")
	if len(pSegs) != len(aSegs) {
		return false, nil
	}
	params := map[string]string{}
	for i := range pSegs {
		if strings.HasPrefix(pSegs[i], ":") {
			params[pSegs[i][1:]] = aSegs[i]
		} else if pSegs[i] != aSegs[i] {
			return false, nil
		}
	}
	return true, params
}

func roleAllowed(allowed []string, role string) bool {
	for _, r := range allowed {
		if strings.EqualFold(r, role) {
			return true
		}
	}
	return false
}

func execWebEndpoint(wm *WebModule, ep *WebEndpoint, role string, params map[string]string, query url.Values, body []byte, db *sql.DB) (int, any) {
	if !roleAllowed(ep.AllowedRole, role) {
		return http.StatusForbidden, map[string]any{"error": "Forbidden", "reason": fmt.Sprintf("Ruolo '%s' non autorizzato (ammessi: %v)", role, ep.AllowedRole)}
	}
	switch ep.Op {
	case "list":
		items, err := dbList(db, ep.Target, query)
		if err != nil {
			return 500, map[string]any{"error": err.Error()}
		}
		return 200, map[string]any{"entity": ep.Target, "count": len(items), "items": items}
	case "get":
		id, _ := strconv.ParseInt(params["id"], 10, 64)
		obj, ok, err := dbGet(db, ep.Target, id)
		if err != nil {
			return 500, map[string]any{"error": err.Error()}
		}
		if !ok {
			return 404, map[string]any{"error": "Record non trovato"}
		}
		return 200, obj
	case "insert":
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			return 400, map[string]any{"error": "JSON non valido"}
		}
		if ent, ok := wm.Entities[ep.Target]; ok {
			if err := validateWebEntity(wm, ent, payload, nil); err != nil {
				return 400, map[string]any{"error": err.Error()}
			}
		}
		saved, err := dbInsert(db, ep.Target, payload)
		if err != nil {
			return 500, map[string]any{"error": err.Error()}
		}
		return 201, saved
	case "update":
		id, _ := strconv.ParseInt(params["id"], 10, 64)
		existing, found, _ := dbGet(db, ep.Target, id)
		if !found {
			return 404, map[string]any{"error": "Record non trovato"}
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			return 400, map[string]any{"error": "JSON non valido"}
		}
		if ent, ok := wm.Entities[ep.Target]; ok {
			if err := validateWebEntity(wm, ent, payload, existing); err != nil {
				return 400, map[string]any{"error": err.Error()}
			}
		}
		upd, _, err := dbUpdate(db, ep.Target, id, payload)
		if err != nil {
			return 500, map[string]any{"error": err.Error()}
		}
		return 200, upd
	case "delete":
		id, _ := strconv.ParseInt(params["id"], 10, 64)
		ok, err := dbDelete(db, ep.Target, id)
		if err != nil {
			return 500, map[string]any{"error": err.Error()}
		}
		if !ok {
			return 404, map[string]any{"error": "Record non trovato"}
		}
		return 200, map[string]any{"deleted": true, "id": id}
	case "route":
		return execRouteJS(ep.InlineJS, body, wm.AllowNet, db)
	default:
		return 500, map[string]any{"error": "Operazione sconosciuta: " + ep.Op}
	}
}

func (s *DensServer) sandboxVerify(src, fileName string) (bool, string) {
	wm, err := buildWebModule(src, fileName)
	if err != nil {
		return false, err.Error()
	}
	sbDB, err := initSQLite(":memory:")
	if err != nil {
		return false, err.Error()
	}
	defer sbDB.Close()
	for _, vc := range wm.VerifyCases {
		u, _ := url.Parse(vc.Path)
		var ep *WebEndpoint
		var pm map[string]string
		for _, c := range wm.Endpoints {
			if c.Method == vc.Method {
				if ok, m := matchRoute(c.Path, u.Path); ok {
					ep, pm = c, m
					break
				}
			}
		}
		if ep == nil {
			return false, fmt.Sprintf("VERIFY fallito: rotta %s %s inesistente", vc.Method, u.Path)
		}
		code, resp := execWebEndpoint(wm, ep, vc.Role, pm, u.Query(), []byte(vc.Body), sbDB)
		rb, _ := json.Marshal(resp)
		if code != vc.ExpCode || (vc.ExpMatch != "" && !strings.Contains(string(rb), vc.ExpMatch)) {
			return false, fmt.Sprintf("VERIFY [%s] fallito: atteso %d (%s), ottenuto %d (%s)", vc.Raw, vc.ExpCode, vc.ExpMatch, code, string(rb))
		}
	}
	return true, fmt.Sprintf("Security Gate + %d/%d test VERIFY superati!", len(wm.VerifyCases), len(wm.VerifyCases))
}

func (s *DensServer) verifyAndLoad(src, fileName string) (*WebModule, error) {
	wm, err := buildWebModule(src, fileName)
	if err != nil {
		return nil, err
	}
	sbDB, err := initSQLite(":memory:")
	if err != nil {
		return nil, err
	}
	defer sbDB.Close()
	for _, vc := range wm.VerifyCases {
		u, _ := url.Parse(vc.Path)
		var ep *WebEndpoint
		var pm map[string]string
		for _, c := range wm.Endpoints {
			if c.Method == vc.Method {
				if ok, m := matchRoute(c.Path, u.Path); ok {
					ep, pm = c, m
					break
				}
			}
		}
		if ep == nil {
			return nil, fmt.Errorf("VERIFY fallito: rotta %s %s inesistente", vc.Method, u.Path)
		}
		code, resp := execWebEndpoint(wm, ep, vc.Role, pm, u.Query(), []byte(vc.Body), sbDB)
		rb, _ := json.Marshal(resp)
		ok := code == vc.ExpCode && (vc.ExpMatch == "" || strings.Contains(string(rb), vc.ExpMatch))
		wm.VerifyResults = append(wm.VerifyResults, VerifyResult{Raw: vc.Raw, Passed: ok, Detail: fmt.Sprintf("HTTP %d", code)})
		if !ok {
			return nil, fmt.Errorf("VERIFY FALLITO [%s]: atteso %d (%s), ottenuto %d (%s)", vc.Raw, vc.ExpCode, vc.ExpMatch, code, string(rb))
		}
	}
	s.mu.Lock()
	s.modules[wm.Name] = wm
	s.mu.Unlock()
	return wm, nil
}

func (s *DensServer) scanAppsDir() {
	entries, err := os.ReadDir(s.cfg.AppsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".dens") {
			continue
		}
		fp := filepath.Join(s.cfg.AppsDir, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		s.mu.RLock()
		prev, seen := s.fileMtime[e.Name()]
		s.mu.RUnlock()
		if seen && !fi.ModTime().After(prev) {
			continue
		}
		raw, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		s.mu.Lock()
		s.fileMtime[e.Name()] = fi.ModTime()
		s.mu.Unlock()
		if _, err := s.verifyAndLoad(string(raw), e.Name()); err != nil {
			fmt.Printf("[REJECTED] %s: %v\n", e.Name(), err)
			s.logError("VERIFY_FAIL", e.Name(), "", err.Error())
		} else {
			fmt.Printf("[LOADED  ] %s (Dens Security Gate + SQLite Sandbox VERIFY PASSED)\n", e.Name())
		}
	}
}

func (s *DensServer) logError(level, mod, path, msg string) {
	_, _ = s.db.Exec(`INSERT INTO error_log(created_at,level,module,path,message) VALUES(?,?,?,?,?)`,
		time.Now().UTC().Format(time.RFC3339), level, mod, path, msg)
}

func (s *DensServer) recentErrors(limit int) []ErrorLogEntry {
	rows, err := s.db.Query(`SELECT id,created_at,level,module,path,message FROM error_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return []ErrorLogEntry{}
	}
	defer rows.Close()
	out := []ErrorLogEntry{}
	for rows.Next() {
		var e ErrorLogEntry
		if rows.Scan(&e.ID, &e.CreatedAt, &e.Level, &e.Module, &e.Path, &e.Message) == nil {
			out = append(out, e)
		}
	}
	return out
}

func (s *DensServer) saveProposal(p *AIProposal) {
	sb := 0
	if p.SandboxOK {
		sb = 1
	}
	res, err := s.db.Exec(`INSERT INTO ai_proposals(created_at,trigger_type,target_name,status,question,explanation,proposed_source,sandbox_ok,sandbox_detail) VALUES(?,?,?,?,?,?,?,?,?)`,
		p.CreatedAt, p.TriggerType, p.TargetName, p.Status, p.Question, p.Explanation, p.ProposedSource, sb, p.SandboxDetail)
	if err == nil {
		p.ID, _ = res.LastInsertId()
	}
}

func (s *DensServer) listProposals(limit int) []AIProposal {
	rows, err := s.db.Query(`SELECT id,created_at,trigger_type,target_name,status,question,explanation,proposed_source,sandbox_ok,sandbox_detail FROM ai_proposals ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return []AIProposal{}
	}
	defer rows.Close()
	out := []AIProposal{}
	for rows.Next() {
		var p AIProposal
		var sb int
		if rows.Scan(&p.ID, &p.CreatedAt, &p.TriggerType, &p.TargetName, &p.Status, &p.Question, &p.Explanation, &p.ProposedSource, &sb, &p.SandboxDetail) == nil {
			p.SandboxOK = (sb == 1)
			out = append(out, p)
		}
	}
	return out
}

func (s *DensServer) signSession(user, role string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(user + "|" + role))
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *DensServer) verifySession(r *http.Request) (string, string, bool) {
	ck, err := r.Cookie("dens_session")
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(ck.Value, ".", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(parts[0]))
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(parts[1])) {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", false
	}
	ur := strings.SplitN(string(raw), "|", 2)
	if len(ur) != 2 {
		return "", "", false
	}
	return ur[0], ur[1], true
}

func (s *DensServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			msg := fmt.Sprintf("PANIC: %v\n%s", rec, string(debug.Stack()))
			s.logError("PANIC", "runtime", r.URL.Path, msg)
			http.Error(w, "Internal Server Error (logged)", 500)
		}
	}()

	// STRICT PROD SECURITY: block ALL /_admin/* routes server-side in --mode=prod!
	if s.cfg.ProdMode && strings.HasPrefix(r.URL.Path, "/_admin") {
		http.NotFound(w, r)
		return
	}

	if r.URL.Path == "/login" {
		if r.Method == http.MethodPost {
			u := r.FormValue("user")
			p := r.FormValue("pass")
			role := ""
			if u == "admin" && p == "admin123" {
				role = "Admin"
			} else if u == "editor" && p == "editor123" {
				role = "Contributor"
			} else if u == "viewer" && p == "viewer123" {
				role = "Viewer"
			}
			if role != "" {
				http.SetCookie(w, &http.Cookie{Name: "dens_session", Value: s.signSession(u, role), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
				target := "/"
				if s.cfg.SingleApp != "" {
					target = "/app/" + s.cfg.SingleApp
				}
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, loginPageHTML)
		return
	}
	if r.URL.Path == "/logout" {
		http.SetCookie(w, &http.Cookie{Name: "dens_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	// Home / Console
	if r.URL.Path == "/" {
		if s.cfg.ProdMode {
			if _, _, ok := s.verifySession(r); !ok {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			if s.cfg.SingleApp != "" {
				http.Redirect(w, r, "/app/"+s.cfg.SingleApp, http.StatusFound)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		html := adminConsoleHTML
		if !s.cfg.ProdMode {
			html = strings.Replace(html, "</body>", chatbotWidgetHTML+"</body>", 1)
		}
		fmt.Fprint(w, html)
		return
	}

	// Live WebApp route: /app/<mod>
	if strings.HasPrefix(r.URL.Path, "/app/") {
		if s.cfg.ProdMode {
			if _, _, ok := s.verifySession(r); !ok {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		html := appRendererHTML
		if !s.cfg.ProdMode {
			html = strings.Replace(html, "</body>", chatbotWidgetHTML+"</body>", 1)
		}
		fmt.Fprint(w, html)
		return
	}

	// Public app metadata endpoint (works in PROD + DEV)
	if r.URL.Path == "/_app/meta" {
		s.mu.RLock()
		defer s.mu.RUnlock()
		u, rle, _ := s.verifySession(r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"prod_mode": s.cfg.ProdMode, "single_app": s.cfg.SingleApp,
			"user": map[string]string{"name": u, "role": rle}, "modules": s.modules,
		})
		return
	}

	// DEV Admin & AI Copilot endpoints
	if strings.HasPrefix(r.URL.Path, "/_admin/") {
		s.handleAdmin(w, r)
		return
	}

	// Dispatch API routes across loaded .dens modules
	s.mu.RLock()
	var matchedMod *WebModule
	var matchedEp *WebEndpoint
	var params map[string]string
	for _, wm := range s.modules {
		for _, ep := range wm.Endpoints {
			if ep.Method == r.Method {
				if ok, pm := matchRoute(ep.Path, r.URL.Path); ok {
					matchedMod, matchedEp, params = wm, ep, pm
					break
				}
			}
		}
		if matchedEp != nil {
			break
		}
	}
	s.mu.RUnlock()

	if matchedEp == nil {
		http.NotFound(w, r)
		return
	}

	t0 := time.Now()
	body, _ := io.ReadAll(io.LimitReader(r.Body, 20<<20))
	role := "Guest"
	if s.cfg.ProdMode {
		if _, rle, ok := s.verifySession(r); ok {
			role = rle
		}
	} else if hr := strings.TrimSpace(r.Header.Get("X-Role")); hr != "" {
		role = hr
	}

	code, resp := execWebEndpoint(matchedMod, matchedEp, role, params, r.URL.Query(), body, s.db)
	latUs := time.Since(t0).Microseconds()
	s.mu.Lock()
	s.audit = append([]AuditEntry{{Timestamp: time.Now().Format("15:04:05"), Module: matchedMod.Name, Action: matchedEp.AuditAction, Role: role, Status: code, LatencyUs: latUs}}, s.audit...)
	if len(s.audit) > 100 {
		s.audit = s.audit[:100]
	}
	s.mu.Unlock()
	if code >= 500 {
		rb, _ := json.Marshal(resp)
		s.logError("ERROR", matchedMod.Name, r.URL.Path, string(rb))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *DensServer) handleAdmin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/_admin/state":
		s.mu.RLock()
		defer s.mu.RUnlock()
		var cnt int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM records`).Scan(&cnt)
		names := make([]string, 0, len(s.modules))
		for k := range s.modules {
			names = append(names, k)
		}
		sort.Strings(names)
		_ = json.NewEncoder(w).Encode(map[string]any{"modules": s.modules, "module_names": names, "audit": s.audit, "db_rows": cnt})
	case "/_admin/logs":
		_ = json.NewEncoder(w).Encode(map[string]any{"errors": s.recentErrors(30)})
	case "/_admin/deploy":
		var req struct {
			FileName string `json:"file_name"`
			Source   string `json:"source"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid json", 400)
			return
		}
		if req.FileName == "" {
			req.FileName = "app.dens"
		}
		if !strings.HasSuffix(req.FileName, ".dens") {
			req.FileName += ".dens"
		}
		wm, err := s.verifyAndLoad(req.Source, filepath.Base(req.FileName))
		if err != nil {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = os.WriteFile(filepath.Join(s.cfg.AppsDir, filepath.Base(req.FileName)), []byte(req.Source), 0644)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "module": wm.Name, "verify": wm.VerifyResults})
	case "/_admin/ai/models":
		cfg := loadAIConfig()
		keySet := cfg.APIKey != "" && !strings.HasPrefix(cfg.APIKey, "INSERISCI_")
		models, err := ListGeminiModels(cfg.APIKey)
		if err != nil || len(models) == 0 {
			models = []AIModelInfo{{ID: "gemini-3.5-flash-lite", DisplayName: "⚡ Gemini 3.5 Flash-Lite"}, {ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"key_set": keySet, "active_model": cfg.Model, "models": models})
	case "/_admin/ai/config":
		var req struct {
			APIKey string `json:"api_key"`
			Model  string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		cfg := loadAIConfig()
		if strings.TrimSpace(req.APIKey) != "" {
			cfg.APIKey = strings.TrimSpace(req.APIKey)
		}
		if strings.TrimSpace(req.Model) != "" {
			cfg.Model = strings.TrimSpace(req.Model)
		}
		_ = saveAIConfig(cfg)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "model": cfg.Model})
	case "/_admin/ai/proposals":
		_ = json.NewEncoder(w).Encode(map[string]any{"proposals": s.listProposals(20)})
	case "/_admin/ai/propose-stream":
		var req struct {
			Prompt      string         `json:"prompt"`
			TargetName  string         `json:"target_name"`
			Model       string         `json:"model"`
			ErrorID     int64          `json:"error_id"`
			Attachments []AIAttachment `json:"attachments"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid json", 400)
			return
		}
		var errEntry *ErrorLogEntry
		trig := "user_request"
		if req.ErrorID > 0 {
			trig = "error_self_heal"
			for _, e := range s.recentErrors(30) {
				if e.ID == req.ErrorID {
					ec := e
					errEntry = &ec
					if req.TargetName == "" {
						req.TargetName = e.Module
					}
					if req.Prompt == "" {
						req.Prompt = "Diagnostica e proponi il fix per questo errore."
					}
					break
				}
			}
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, _ := w.(http.Flusher)
		var wmu sync.Mutex
		sendSSE := func(ev string, p any) {
			b, _ := json.Marshal(p)
			wmu.Lock()
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, string(b))
			if flusher != nil {
				flusher.Flush()
			}
			wmu.Unlock()
		}
		stopHB := make(chan struct{})
		t0 := time.Now()
		go func() {
			tk := time.NewTicker(2 * time.Second)
			defer tk.Stop()
			for {
				select {
				case <-tk.C:
					sendSSE("heartbeat", map[string]any{"elapsed_s": int(time.Since(t0).Seconds())})
				case <-stopHB:
					return
				case <-r.Context().Done():
					return
				}
			}
		}()
		prop, err := s.askAIStream(r.Context(), trig, req.Prompt, req.TargetName, req.Model, req.Attachments, errEntry, func(st, det, pv string, ch int) {
			sendSSE("status", map[string]any{"stage": st, "detail": det, "preview": pv, "chars": ch})
		})
		close(stopHB)
		if err != nil {
			sendSSE("error", map[string]any{"error": err.Error()})
			return
		}
		sendSSE("result", prop)
	case "/_admin/ai/decide":
		var req struct {
			ID       int64  `json:"id"`
			Decision string `json:"decision"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var found *AIProposal
		for _, p := range s.listProposals(50) {
			if p.ID == req.ID {
				pc := p
				found = &pc
				break
			}
		}
		if found == nil {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Proposta non trovata"})
			return
		}
		if strings.EqualFold(req.Decision, "reject") {
			_, _ = s.db.Exec(`UPDATE ai_proposals SET status='REJECTED' WHERE id=?`, found.ID)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "REJECTED", "id": found.ID})
			return
		}
		fn := filepath.Base(found.TargetName)
		if !strings.HasSuffix(fn, ".dens") {
			fn += ".dens"
		}
		wm, err := s.verifyAndLoad(found.ProposedSource, fn)
		if err != nil {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = os.WriteFile(filepath.Join(s.cfg.AppsDir, fn), []byte(found.ProposedSource), 0644)
		_, _ = s.db.Exec(`UPDATE ai_proposals SET status='APPROVED' WHERE id=?`, found.ID)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "APPROVED", "id": found.ID, "module_name": wm.Name})
	default:
		http.NotFound(w, r)
	}
}

func Run(cfg ServerConfig) error {
	if cfg.Port == 0 {
		cfg.Port = 8090
	}
	if cfg.AppsDir == "" {
		cfg.AppsDir = filepath.Join("examples", "webapps")
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "dens.db"
	}
	_ = os.MkdirAll(cfg.AppsDir, 0755)
	db, err := initSQLite(cfg.DBPath)
	if err != nil {
		return err
	}
	srv := &DensServer{
		cfg:       cfg,
		db:        db,
		modules:   map[string]*WebModule{},
		fileMtime: map[string]time.Time{},
		secret:    []byte("dens-hmac-prod-secret-v1"),
	}
	srv.scanAppsDir()
	if !cfg.ProdMode {
		go func() {
			for range time.Tick(2 * time.Second) {
				srv.scanAppsDir()
			}
		}()
	}
	mode := "DEV (Auto-Watcher 2s | Console & Copilot ON)"
	if cfg.ProdMode {
		mode = "PROD (Zero-Trust Cookie Auth | Admin & Copilot BLOCKED)"
	}
	fmt.Printf("⚡ Dens Server [%s] -> http://localhost:%d (apps: %s)\n", mode, cfg.Port, cfg.AppsDir)
	return http.ListenAndServe(fmt.Sprintf(":%d", cfg.Port), srv)
}
