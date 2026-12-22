package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Nextmind-srl/dens-lang/internal/lexer"
)

var (
	reMod          = regexp.MustCompile(`^M\s+(\w+)$`)
	reImp          = regexp.MustCompile(`^(?:I|USE)\s+(.+)$`)
	reVar          = regexp.MustCompile(`^VAR\s+(\w+):([^=\s]+)(?:\s*=\s*(.+))?$`)
	reQuery        = regexp.MustCompile(`^QUERY\s+(\w+)\(([^)]*)\)\s*->\s*(\[\]\w+|\w+)\s+in\s+(\w+)(?:\s+dialect=(\w+))?\s+("(?:[^"\\]|\\.)*"|` + "`[^`]*`" + `)(?:\s+dialect=(\w+))?$`)
	reStore        = regexp.MustCompile(`^STORE\s+(\w+)\s+in\s+(\w+)(?:\s+as\s+"([^"]+)")?(?:\s+dialect=(\w+))?$`)
	reCron         = regexp.MustCompile(`^CRON\s+"([^"]+)"\s+(\w+)$`)
	reRawGo        = regexp.MustCompile(`^(?:GO|@go)\s*\{(.*)$`)
	reType         = regexp.MustCompile(`^T\s+(\w+)\((.+)\)(?:\s+\[?err="?([A-Za-z][A-Za-z0-9_]*)"?\]?)?$`)
	reFSM          = regexp.MustCompile(`^FSM\s+(\w+)\((.+)\)(?:\s+\[?err="?([A-Za-z][A-Za-z0-9_]*)"?\]?)?$`)
	reFunc         = regexp.MustCompile(`^(?:memo\(([^)]+)\)\s+)?F\s+(\w+)\(((?:[^()]|\([^()]*\))*)\)(?:\s*->\s*(\([^)]+\)|\?(?:(?:\[\]|\*)*(?:map\[[\w\.\*]+\](?:\[\]|\*)*)?[\w\.]+|\{[^}]+\})?|(?:(?:\[\]|\*)*(?:map\[[\w\.\*]+\](?:\[\]|\*)*)?[\w\.]+|\{[^}]+\})))?(?:\s*\[([^\]]*)\])?\s*\{(.*)$`)
	reHTTP         = regexp.MustCompile(`^HTTP\s+(G|P|U|D|GET|POST|PUT|DELETE|PATCH|OPTIONS|HEAD)\s+(\S+)\s+(\w+)(?:\s+(.*))?$`)
	reHTTPDefaults = regexp.MustCompile(`^HTTP\s+\*\s+(.+)$`)
	reHTTPBrk      = regexp.MustCompile(`\[(\w+)(?:=([^\]]+))?\]`)
	reHTTPAsBrk    = regexp.MustCompile(`\[as\s+([^\]\s]+)\]`)
	reTest         = regexp.MustCompile(`^TEST\s+(\w+)\s*\{(.*)$`)
	reApp          = regexp.MustCompile(`^APP\s+"([^"]+)"\s*(.*)$`)
	reCRUD         = regexp.MustCompile(`^CRUD\s+(\S+)\s+(\w+)\s+\[([^\]]+)\](?:\s+(.*))?$`)
	reWidget       = regexp.MustCompile(`^WIDGET\s+(\w+)\s+"([^"]+)"(?:\s*->\s*(G|P|U|D)\s+(\S+))?$`)
	reAttr         = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|(\S+))`)
	reVerify1      = regexp.MustCompile(`^(G|P|U|D)\s+(\S+)\s+@(\S+)(?:\s+(\{.*\}))?\s*->\s*(\d+)(?::(.+))?$`)
	reVerify2      = regexp.MustCompile(`^!?(G|P|U|D)(/\S*)@(\S+)(?:\s+(\{.*\}))?=(\d+)(?::(.+))?$`)
)

func ExpandMethod(m string) string {
	switch strings.ToUpper(strings.TrimSpace(m)) {
	case "G", "GET":
		return "GET"
	case "P", "POST":
		return "POST"
	case "U", "PUT":
		return "PUT"
	case "D", "DELETE":
		return "DELETE"
	default:
		return strings.ToUpper(m)
	}
}

func ExpandRole(r string) []string {
	switch strings.TrimSpace(r) {
	case "G":
		return []string{"Guest"}
	case "V":
		return []string{"Viewer"}
	case "C":
		return []string{"Contributor"}
	case "A":
		return []string{"Admin"}
	case "*":
		return []string{"Viewer", "Contributor", "Admin"}
	default:
		return []string{strings.TrimSpace(r)}
	}
}

func ExpandRoleList(spec string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Split(spec, ",") {
		for _, r := range ExpandRole(tok) {
			if r != "" && !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

func NormAPIPath(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasPrefix(p, "/api/") && p != "/api" {
		p = "/api" + p
	}
	return p
}

func ParseFieldList(spec string) []FieldDecl {
	var fields []FieldDecl
	for _, item := range lexer.SplitTopLevel(spec, ',') {
		kv := strings.SplitN(item, ":", 2)
		if len(kv) != 2 {
			continue
		}
		fn := strings.TrimSpace(kv[0])
		ft := strings.TrimSpace(kv[1])
		fd := FieldDecl{Name: fn, Type: ft}
		// Extract inline constraint [...] at end of type, e.g. i[18..120], s[email], f[>0]
		if bi := strings.Index(ft, "["); bi > 0 && strings.HasSuffix(ft, "]") {
			fd.Type = strings.TrimSpace(ft[:bi])
			fd.Constraint = strings.TrimSpace(ft[bi+1 : len(ft)-1])
		} else if strings.Contains(ft, "|") {
			fd.Type = "enum"
			fd.EnumValues = strings.Split(ft, "|")
		}
		fields = append(fields, fd)
	}
	return fields
}

func Parse(src, fileName string) (*File, error) {
	lines, err := lexer.TokenizeLines(src)
	if err != nil {
		return nil, err
	}
	f := &File{
		FileName: fileName,
		Source:   src,
	}
	pathType := map[string]string{}
	typeMap := map[string]*TypeDecl{}

	i := 0
	for i < len(lines) {
		ln := lines[i]
		txt := ln.Text

		if sm := reMod.FindStringSubmatch(txt); sm != nil {
			f.Module = sm[1]
			i++
			continue
		}
		if sm := reImp.FindStringSubmatch(txt); sm != nil {
			for _, item := range lexer.SplitTopLevel(sm[1], ',') {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				alias := ""
				pkgPath := item
				// Support: "github.com/pkg/v2" as myalias  OR  net/http as h
				if idx := strings.Index(item, " as "); idx > 0 {
					pkgPath = strings.TrimSpace(item[:idx])
					alias = strings.TrimSpace(item[idx+4:])
				} else if fields := strings.Fields(item); len(fields) == 2 && (strings.HasPrefix(fields[1], "\"") || strings.Contains(fields[1], "/")) {
					// Also support Go-style: alias "github.com/pkg"
					alias = fields[0]
					pkgPath = fields[1]
				}
				pkgPath = strings.Trim(pkgPath, `"`)
				if pkgPath != "" {
					f.Imports = append(f.Imports, ImportDecl{Alias: alias, Path: pkgPath})
				}
			}
			i++
			continue
		}
		if sm := reVar.FindStringSubmatch(txt); sm != nil {
			f.Vars = append(f.Vars, &VarDecl{
				Name:    sm[1],
				Type:    strings.TrimSpace(sm[2]),
				Init:    strings.TrimSpace(sm[3]),
				Line:    ln.Number,
				RawLine: txt,
			})
			i++
			continue
		}
		if sm := reRawGo.FindStringSubmatch(txt); sm != nil {
			body, endLine, rawBlock, nextI, err := collectBraceBlock(lines, i, sm[1])
			if err != nil {
				return nil, err
			}
			var codeLines []string
			for _, bl := range body {
				codeLines = append(codeLines, bl.Text)
			}
			f.RawGo = append(f.RawGo, &RawGoDecl{
				Code:      strings.Join(codeLines, "\n"),
				StartLine: ln.Number,
				EndLine:   endLine,
				RawBlock:  rawBlock,
			})
			i = nextI
			continue
		}
		if sm := reApp.FindStringSubmatch(txt); sm != nil {
			app := &AppDecl{Title: sm[1], Theme: "corporate", Line: ln.Number}
			for _, am := range reAttr.FindAllStringSubmatch(sm[2], -1) {
				val := am[2]
				if val == "" {
					val = am[3]
				}
				switch am[1] {
				case "sub", "subtitle":
					app.Subtitle = val
				case "theme":
					if val == "dark" || val == "d" {
						app.Theme = "dark"
					} else {
						app.Theme = "corporate"
					}
				case "accent":
					app.Accent = val
				case "net":
					for _, d := range strings.Split(val, ",") {
						if td := strings.TrimSpace(d); td != "" {
							app.AllowNet = append(app.AllowNet, td)
						}
					}
				}
			}
			f.App = app
			i++
			continue
		}
		if sm := reType.FindStringSubmatch(txt); sm != nil {
			td := &TypeDecl{
				Name:       sm[1],
				Fields:     ParseFieldList(sm[2]),
				ErrCode:    sm[3],
				Line:       ln.Number,
				SourceFile: filepath.Base(fileName),
				RawLine:    txt,
			}
			f.Types = append(f.Types, td)
			typeMap[td.Name] = td
			i++
			continue
		}
		if sm := reQuery.FindStringSubmatch(txt); sm != nil {
			dialect := strings.ToLower(sm[5])
			if dialect == "" {
				dialect = strings.ToLower(sm[7])
			}
			q := &QueryDecl{Name: sm[1], Return: sm[3], DBVar: sm[4], Dialect: dialect, Line: ln.Number, SourceFile: filepath.Base(fileName), RawLine: txt}
			sqlText := sm[6]
			if strings.HasPrefix(sqlText, "`") {
				q.SQL = sqlText[1 : len(sqlText)-1]
			} else if uq, err := strconv.Unquote(sqlText); err == nil {
				q.SQL = uq
			} else {
				return nil, fmt.Errorf("line %d: invalid QUERY SQL string", ln.Number)
			}
			for _, p := range strings.Split(sm[2], ",") {
				if kv := strings.SplitN(strings.TrimSpace(p), ":", 2); len(kv) == 2 {
					q.Params = append(q.Params, ParamDecl{Name: strings.TrimSpace(kv[0]), Type: strings.TrimSpace(kv[1])})
				}
			}
			f.Queries = append(f.Queries, q)
			i++
			continue
		}
		if sm := reStore.FindStringSubmatch(txt); sm != nil {
			tbl := sm[3]
			if tbl == "" {
				tbl = strings.ToLower(sm[1])
			}
			dial := strings.ToLower(strings.TrimSpace(sm[4]))
			if dial == "" {
				dial = "sqlite"
			}
			f.Stores = append(f.Stores, &StoreDecl{
				TypeName:   sm[1],
				DBVar:      sm[2],
				TableName:  tbl,
				Dialect:    dial,
				Line:       ln.Number,
				SourceFile: filepath.Base(fileName),
				RawLine:    txt,
			})
			i++
			continue
		}
		if sm := reCron.FindStringSubmatch(txt); sm != nil {
			f.Crons = append(f.Crons, &CronDecl{
				Schedule:   strings.TrimSpace(sm[1]),
				Handler:    strings.TrimSpace(sm[2]),
				Line:       ln.Number,
				SourceFile: filepath.Base(fileName),
				RawLine:    txt,
			})
			i++
			continue
		}
		if sm := reFSM.FindStringSubmatch(txt); sm != nil {
			fsm := &FSMDecl{
				Name:        sm[1],
				ErrCode:     sm[3],
				Transitions: map[string][]string{},
				Line:        ln.Number,
				SourceFile:  filepath.Base(fileName),
				RawLine:     txt,
			}
			seen := map[string]bool{}
			addState := func(s string) {
				if s != "" && !seen[s] {
					seen[s] = true
					fsm.States = append(fsm.States, s)
				}
			}
			for _, edge := range lexer.SplitTopLevel(sm[2], ',') {
				edge = strings.TrimSpace(edge)
				if edge == "" {
					continue
				}
				if !strings.Contains(edge, "->") {
					if !strings.ContainsAny(edge, " \t|") {
						addState(edge)
						continue
					}
					return nil, fmt.Errorf("line %d: invalid FSM transition %q (expected From->To1|To2)", ln.Number, edge)
				}
				parts := strings.SplitN(edge, "->", 2)
				from := strings.TrimSpace(parts[0])
				addState(from)
				for _, to := range strings.Split(parts[1], "|") {
					to = strings.TrimSpace(to)
					if to == "" {
						continue
					}
					addState(to)
					fsm.Transitions[from] = append(fsm.Transitions[from], to)
				}
			}
			f.FSMs = append(f.FSMs, fsm)
			i++
			continue
		}
		if sm := reHTTPDefaults.FindStringSubmatch(txt); sm != nil {
			f.HTTPDefaults = strings.TrimSpace(f.HTTPDefaults + " " + sm[1])
			i++
			continue
		}
		if sm := reHTTP.FindStringSubmatch(txt); sm != nil {
			hd := &HTTPDecl{
				Method:     ExpandMethod(sm[1]),
				Path:       sm[2],
				Handler:    sm[3],
				Line:       ln.Number,
				SourceFile: filepath.Base(fileName),
				RawLine:    txt,
			}
			rest := strings.TrimSpace(sm[4])
			ApplyHTTPOptions(hd, rest)
			restNoBrk := strings.TrimSpace(reHTTPBrk.ReplaceAllString(rest, ""))
			if strings.HasPrefix(restNoBrk, "as ") {
				hd.ContentType = strings.TrimSpace(strings.TrimPrefix(restNoBrk, "as "))
			}
			if am := reHTTPAsBrk.FindStringSubmatch(rest); am != nil { // documented form: [as text/html]
				hd.ContentType = am[1]
			}
			f.HTTPRtes = append(f.HTTPRtes, hd)
			i++
			continue
		}
		if sm := reCRUD.FindStringSubmatch(txt); sm != nil {
			basePath := NormAPIPath(sm[1])
			tName := sm[2]
			pathType[basePath] = tName
			var rRoles, wRoles []string
			for _, tok := range strings.Fields(sm[3]) {
				if strings.HasPrefix(tok, "R:") {
					rRoles = ExpandRoleList(tok[2:])
				} else if strings.HasPrefix(tok, "W:") {
					wRoles = ExpandRoleList(tok[2:])
				}
			}
			if len(rRoles) == 0 || len(wRoles) == 0 {
				return nil, fmt.Errorf("line %d: CRUD requires [R:... W:...]", ln.Number)
			}
			vSpec := "table"
			for _, am := range reAttr.FindAllStringSubmatch(sm[4], -1) {
				if am[1] == "view" {
					v := am[2]
					if v == "" {
						v = am[3]
					}
					vSpec = v
				}
			}
			f.CRUDs = append(f.CRUDs, &CRUDDecl{
				Path: basePath, TypeName: tName, ReadRole: rRoles, WriteRole: wRoles,
				ViewSpec: vSpec, Line: ln.Number, RawLine: txt,
			})
			i++
			continue
		}
		if sm := reWidget.FindStringSubmatch(txt); sm != nil {
			wd := &WidgetDcl{Name: sm[1], Title: sm[2], Line: ln.Number}
			if sm[4] != "" {
				wd.Method = ExpandMethod(sm[3])
				wd.Path = NormAPIPath(sm[4])
			}
			f.Widgets = append(f.Widgets, wd)
			i++
			continue
		}
		if strings.HasPrefix(txt, "ROUTE ") {
			rd, nextI, err := parseRouteBlock(lines, i)
			if err != nil {
				return nil, err
			}
			f.Routes = append(f.Routes, rd)
			i = nextI
			continue
		}
		if sm := reFunc.FindStringSubmatch(txt); sm != nil {
			fn := &FuncDecl{
				MemoTTL:    strings.TrimSpace(sm[1]),
				Name:       sm[2],
				Return:     strings.TrimSpace(sm[4]),
				StartLine:  ln.Number,
				SourceFile: filepath.Base(fileName),
			}
			if pStr := strings.TrimSpace(sm[3]); pStr != "" {
				for _, p := range lexer.SplitTopLevel(pStr, ',') {
					kv := strings.SplitN(p, ":", 2)
					if len(kv) == 2 {
						fn.Params = append(fn.Params, ParamDecl{Name: strings.TrimSpace(kv[0]), Type: strings.TrimSpace(kv[1])})
					}
				}
			}
			if effStr := strings.TrimSpace(sm[5]); effStr != "" {
				for _, e := range strings.Split(effStr, ",") {
					if te := strings.TrimSpace(e); te != "" {
						fn.Effects = append(fn.Effects, te)
					}
				}
			}
			body, endLine, rawBlock, nextI, err := collectBraceBlock(lines, i, sm[6])
			if err != nil {
				return nil, err
			}
			fn.Body = body
			fn.EndLine = endLine
			fn.RawBlock = rawBlock
			f.Funcs = append(f.Funcs, fn)
			i = nextI
			continue
		}
		if sm := reTest.FindStringSubmatch(txt); sm != nil {
			body, endLine, rawBlock, nextI, err := collectBraceBlock(lines, i, sm[2])
			if err != nil {
				return nil, err
			}
			f.Tests = append(f.Tests, &TestDecl{
				Name: sm[1], Cases: body, StartLine: ln.Number, EndLine: endLine, SourceFile: filepath.Base(fileName), RawBlock: rawBlock,
			})
			i = nextI
			continue
		}
		if strings.HasPrefix(txt, "VERIFY") {
			rest := strings.TrimSpace(strings.TrimPrefix(txt, "VERIFY"))
			rest = strings.TrimPrefix(rest, "{")
			body, _, _, nextI, err := collectBraceBlock(lines, i, rest)
			if err != nil {
				return nil, err
			}
			for _, bl := range body {
				vl, err := parseVerifyLine(bl.Text, bl.Line, pathType, typeMap)
				if err != nil {
					return nil, err
				}
				f.Verifies = append(f.Verifies, vl)
			}
			i = nextI
			continue
		}

		return nil, fmt.Errorf("line %d: unrecognized Dens directive: %s", ln.Number, txt)
	}

	if f.Module == "" {
		return nil, fmt.Errorf("missing module declaration: M <module_name>")
	}
	return f, nil
}

func collectBraceBlock(lines []lexer.Line, startIdx int, firstRest string) ([]StmtLine, int, string, int, error) {
	depth := 1
	var body []StmtLine
	var rawParts []string
	rawParts = append(rawParts, lines[startIdx].Text)

	countBraces := func(s string) int {
		d := 0
		inDbl, inRaw, inChr, esc := false, false, false, false
		for k := 0; k < len(s); k++ {
			ch := s[k]
			if esc {
				esc = false
				continue
			}
			if ch == '\\' && (inDbl || inChr) {
				esc = true
				continue
			}
			if !inRaw && !inChr && ch == '"' {
				inDbl = !inDbl
				continue
			}
			if !inDbl && !inChr && ch == '`' {
				inRaw = !inRaw
				continue
			}
			if !inDbl && !inRaw && ch == '\'' {
				inChr = !inChr
				continue
			}
			if inDbl || inRaw || inChr {
				continue
			}
			if ch == '{' {
				d++
			} else if ch == '}' {
				d--
			}
		}
		return d
	}

	if tr := strings.TrimSpace(firstRest); tr != "" {
		depth += countBraces(tr)
		if depth <= 0 {
			inner := strings.TrimSpace(strings.TrimSuffix(tr, "}"))
			if inner != "" {
				body = append(body, StmtLine{Line: lines[startIdx].Number, Text: inner})
			}
			return body, lines[startIdx].Number, strings.Join(rawParts, "\n"), startIdx + 1, nil
		}
		body = append(body, StmtLine{Line: lines[startIdx].Number, Text: tr})
	}

	j := startIdx + 1
	for j < len(lines) {
		cur := lines[j]
		rawParts = append(rawParts, cur.Text)
		depth += countBraces(cur.Text)
		if depth <= 0 {
			if cur.Text != "}" {
				if idx := strings.LastIndex(cur.Text, "}"); idx > 0 {
					body = append(body, StmtLine{Line: cur.Number, Text: strings.TrimSpace(cur.Text[:idx])})
				}
			}
			return body, cur.Number, strings.Join(rawParts, "\n"), j + 1, nil
		}
		body = append(body, StmtLine{Line: cur.Number, Text: cur.Text})
		j++
	}
	return nil, 0, "", 0, fmt.Errorf("line %d: unclosed '{' block", lines[startIdx].Number)
}

func parseRouteBlock(lines []lexer.Line, startIdx int) (*RouteDecl, int, error) {
	ln := lines[startIdx]
	txt := ln.Text
	// ROUTE P /pdf/summarize [*] tool="Riassumi PDF" in(doc:file,mode:Rapido|AI) => { ... }
	// or ROUTE P /calc [*] -> fnName
	reHdr := regexp.MustCompile(`^ROUTE\s+(G|P|U|D)\s+(\S+)\s+\[([^\]]+)\]\s*(.*?)\s*(?:(=>)\s*(.*)|->\s*(\w+))$`)
	sm := reHdr.FindStringSubmatch(txt)
	if sm == nil {
		return nil, 0, fmt.Errorf("line %d: invalid ROUTE syntax: %s", ln.Number, txt)
	}
	rd := &RouteDecl{
		Method:    ExpandMethod(sm[1]),
		Path:      NormAPIPath(sm[2]),
		Roles:     ExpandRoleList(sm[3]),
		StartLine: ln.Number,
		EndLine:   ln.Number,
		RawBlock:  txt,
	}
	meta := sm[4]
	if tm := regexp.MustCompile(`tool="([^"]+)"`).FindStringSubmatch(meta); tm != nil {
		rd.ToolTitle = tm[1]
	}
	if im := regexp.MustCompile(`in\(([^)]*)\)`).FindStringSubmatch(meta); im != nil {
		rd.InFields = ParseFieldList(im[1])
	}
	if sm[7] != "" {
		rd.TargetFn = sm[7]
		return rd, startIdx + 1, nil
	}
	rhs := strings.TrimSpace(sm[6])
	if strings.HasPrefix(rhs, "{") {
		body, endLine, rawBlk, nextI, err := collectBraceBlock(lines, startIdx, rhs[1:])
		if err != nil {
			return nil, 0, err
		}
		var bLines []string
		for _, b := range body {
			bLines = append(bLines, b.Text)
		}
		rd.InlineJS = strings.Join(bLines, "\n")
		rd.EndLine = endLine
		rd.RawBlock = rawBlk
		return rd, nextI, nil
	}
	rd.InlineJS = "return (" + rhs + ");"
	return rd, startIdx + 1, nil
}

func parseVerifyLine(line string, ln int, pathType map[string]string, typeMap map[string]*TypeDecl) (VerifyLine, error) {
	var mStr, rawPath, roleTok, body, codeStr, matchStr string
	if sm := reVerify1.FindStringSubmatch(line); sm != nil {
		mStr, rawPath, roleTok, body, codeStr, matchStr = sm[1], sm[2], sm[3], sm[4], sm[5], sm[6]
	} else if sm := reVerify2.FindStringSubmatch(line); sm != nil {
		mStr, rawPath, roleTok, body, codeStr, matchStr = sm[1], sm[2], sm[3], sm[4], sm[5], sm[6]
	} else {
		return VerifyLine{}, fmt.Errorf("line %d: invalid VERIFY assertion: %s", ln, line)
	}
	pParts := strings.SplitN(rawPath, "?", 2)
	fullPath := NormAPIPath(pParts[0])
	if len(pParts) == 2 {
		fullPath += "?" + pParts[1]
	}
	role := ExpandRole(roleTok)[0]
	body = strings.TrimSpace(body)
	// Resolve positional {v1,v2,...} against TypeDecl
	if strings.HasPrefix(body, "{") && strings.HasSuffix(body, "}") && !strings.Contains(body, `":`) {
		base := strings.TrimSuffix(pParts[0], "/")
		tName, ok := pathType[NormAPIPath(base)]
		if !ok {
			if li := strings.LastIndex(base, "/"); li > 0 {
				tName, ok = pathType[NormAPIPath(base[:li])]
			}
		}
		if ok {
			if td, ok2 := typeMap[tName]; ok2 {
				vals := strings.Split(body[1:len(body)-1], ",")
				obj := map[string]any{}
				for fi, fd := range td.Fields {
					if fi < len(vals) {
						v := strings.TrimSpace(vals[fi])
						if fd.Type == "i" || fd.Type == "f" || fd.Type == "n" || fd.Type == "num" {
							if num, err := strconv.ParseFloat(v, 64); err == nil {
								obj[fd.Name] = num
								continue
							}
						}
						if fd.Type == "b" || fd.Type == "bool" {
							obj[fd.Name] = (v == "true")
							continue
						}
						obj[fd.Name] = v
					}
				}
				jb, _ := json.Marshal(obj)
				body = string(jb)
			}
		}
	}
	code, _ := strconv.Atoi(codeStr)
	return VerifyLine{
		Method:   ExpandMethod(mStr),
		Path:     fullPath,
		Role:     role,
		Body:     body,
		ExpCode:  code,
		ExpMatch: strings.TrimSpace(matchStr),
		Raw:      line,
		Line:     ln,
	}, nil
}

// ParsePath parses either a single .dens file or a directory of *.dens files
// belonging to the same Dens module (multi-file project compilation).
func ParsePath(path string) (*File, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return Parse(string(raw), filepath.Base(path))
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".dens") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no .dens files found in directory %s", path)
	}
	sort.Strings(names)
	var files []*File
	for _, name := range names {
		fp := filepath.Join(path, name)
		raw, err := os.ReadFile(fp)
		if err != nil {
			return nil, err
		}
		f, err := Parse(string(raw), name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files = append(files, f)
	}
	return MergeFiles(files, filepath.Base(path))
}

// MergeFiles merges multiple parsed .dens files from the same directory into one unified AST.
func MergeFiles(files []*File, projectName string) (*File, error) {
	if len(files) == 1 {
		return files[0], nil
	}
	merged := &File{
		FileName: projectName,
	}
	seenImp := map[string]bool{}
	var srcParts []string
	for _, f := range files {
		if f.Module != "" {
			if merged.Module == "" {
				merged.Module = f.Module
			} else if merged.Module != f.Module {
				return nil, fmt.Errorf("module mismatch in %s: got %q, expected %q", f.FileName, f.Module, merged.Module)
			}
		}
		for _, imp := range f.Imports {
			k := imp.Alias + "|" + imp.Path
			if !seenImp[k] {
				seenImp[k] = true
				merged.Imports = append(merged.Imports, imp)
			}
		}
		merged.Vars = append(merged.Vars, f.Vars...)
		merged.Stores = append(merged.Stores, f.Stores...)
		merged.Queries = append(merged.Queries, f.Queries...)
		merged.Crons = append(merged.Crons, f.Crons...)
		merged.RawGo = append(merged.RawGo, f.RawGo...)
		if f.App != nil {
			merged.App = f.App
		}
		merged.Types = append(merged.Types, f.Types...)
		merged.FSMs = append(merged.FSMs, f.FSMs...)
		merged.Funcs = append(merged.Funcs, f.Funcs...)
		merged.HTTPRtes = append(merged.HTTPRtes, f.HTTPRtes...)
		merged.HTTPDefaults = strings.TrimSpace(merged.HTTPDefaults + " " + f.HTTPDefaults)
		merged.CRUDs = append(merged.CRUDs, f.CRUDs...)
		merged.Routes = append(merged.Routes, f.Routes...)
		merged.Widgets = append(merged.Widgets, f.Widgets...)
		merged.Tests = append(merged.Tests, f.Tests...)
		merged.Verifies = append(merged.Verifies, f.Verifies...)
		srcParts = append(srcParts, f.Source)
	}
	if merged.Module == "" {
		merged.Module = "main"
	}
	merged.Source = strings.Join(srcParts, "\n")
	return merged, nil
}

// ApplyHTTPOptions applies bracket options ([auth=..] [audit=..] [status=..] [lock]) to a route.
// Used for each route line and for module defaults declared with `HTTP * [opts]` (additive).
func ApplyHTTPOptions(hd *HTTPDecl, rest string) {
	for _, bm := range reHTTPBrk.FindAllStringSubmatch(rest, -1) {
		switch strings.ToLower(bm[1]) {
		case "auth":
			for _, r := range strings.Split(bm[2], ",") {
				if tr := strings.TrimSpace(r); tr != "" {
					hd.AuthRoles = append(hd.AuthRoles, tr)
				}
			}
		case "audit":
			hd.AuditAction = strings.TrimSpace(bm[2])
		case "status":
			if n, err := strconv.Atoi(strings.TrimSpace(bm[2])); err == nil && n >= 100 && n < 600 {
				hd.Status = n
			}
		case "lock":
			hd.Lock = true
		case "stream":
			hd.Stream = true
		case "sse":
			hd.SSE = true
		}
	}
}

// ApplyHTTPDefaults applies the module's `HTTP * [...]` options to every route.
func ApplyHTTPDefaults(f *File) {
	if f.HTTPDefaults == "" {
		return
	}
	for _, hd := range f.HTTPRtes {
		ApplyHTTPOptions(hd, f.HTTPDefaults)
	}
	f.HTTPDefaults = ""
}
