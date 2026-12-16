package codegen

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/Nextmind-srl/dens-lang/internal/parser"
)

// emitStores generates zero-boilerplate Enterprise SQL CRUD + Auto-Migration + Pagination + TX helpers
// for every `STORE <Type> in <dbVar> [as "<table>"] [dialect=sqlite|postgres]` declaration:
//   - Init<Type>Table() error                       (CREATE TABLE + idempotent ALTER TABLE ADD COLUMN)
//   - Save<Type>(v <Type>) (<Type>, error)          (UPSERT: INSERT if Id==0, UPDATE if Id>0)
//   - Save<Type>Tx(tx *sql.Tx, v <Type>) (<Type>, error)
//   - Get<Type>(id int) (<Type>, error)                 and Get<Type>Tx(tx *sql.Tx, id int)
//   - List<Type>(whereSQL string, args ...any) ([]<Type>, error)   and List<Type>Tx(tx *sql.Tx, whereSQL string, args ...any)
//   - Page<Type>(whereSQL string, limit, offset int, args ...any) ([]<Type>, int, error)
//   - Delete<Type>(id int) error
//   - Delete<Type>Tx(tx *sql.Tx, id int) error
//   - Count<Type>(whereSQL string, args ...any) (int, error)       and Count<Type>Tx(tx *sql.Tx, whereSQL string, args ...any)
//
// Inside `TX in db { }` use the *Tx variants: a read through the global db would wait for a connection that the
// transaction already holds (a deadlock when the pool is limited to one connection, as for SQLite).
func emitStores(out *bytes.Buffer, f *parser.File, typeSet map[string]*parser.TypeDecl, fsmSet map[string]bool, imports map[string]string) error {
	pgHelperDone := false
	if len(f.Stores) == 0 {
		return nil
	}
	// *sql.DB and *sql.Tx both satisfy it: the Get/List/Count implementations run on either
	out.WriteString("type _densQuerier interface {\n\tQueryRow(query string, args ...any) *sql.Row\n\tQuery(query string, args ...any) (*sql.Rows, error)\n}\n\n")
	addImportIfMissing(imports, "database/sql")
	addImportIfMissing(imports, "fmt")
	addImportIfMissing(imports, "strings")

	// Tree-shake unused STORE methods only in executable `M main` packages (library packages export all CRUD methods as public API).
	var refBuf strings.Builder
	treeShake := f.Module == "main" && len(f.Funcs) > 0
	if treeShake {
		for _, fn := range f.Funcs {
			for _, bl := range fn.Body {
				refBuf.WriteString(bl.Text)
				refBuf.WriteByte('\n')
			}
		}
		for _, ts := range f.Tests {
			for _, ch := range ts.Cases {
				refBuf.WriteString(ch.Text)
				refBuf.WriteByte('\n')
			}
		}
	}
	allRefs := refBuf.String()
	wantFn := func(name string) bool {
		return !treeShake || strings.Contains(allRefs, name)
	}

	for _, st := range f.Stores {
		td, ok := typeSet[st.TypeName]
		if !ok {
			return fmt.Errorf("line %d: STORE references unknown type %q", st.Line, st.TypeName)
		}
		emitLineDirFile(out, st.SourceFile, st.Line)

		tName := td.Name
		tbl := st.TableName
		db := st.DBVar
		isPG := st.Dialect == "postgres" || st.Dialect == "pg"
		isMy := st.Dialect == "mysql" || st.Dialect == "mariadb"
		// column names: reserved words are quoted ("order" on SQLite/Postgres, `order` on MySQL/MariaDB)
		qi := sqlIdent
		if isMy {
			qi = sqlIdentMy
		}
		if isPG && !pgHelperDone {
			pgHelperDone = true
			out.WriteString(pgPlaceholderHelper)
		}
		// Postgres: the free WHERE clause of List/Count is written with '?'; rewrite to $1, $2, ... at run time
		pgw := func(v string) string {
			if isPG {
				return "\t" + v + " = _pgPlaceholders(" + v + ")\n"
			}
			return ""
		}

		ph := func(idx int) string {
			if isPG {
				return fmt.Sprintf("$%d", idx)
			}
			return "?"
		}

		var colDefs []string
		var alterCols []string
		var allCols []string
		var nonPKCols []string
		var nonPKPlaceholders []string
		var nonPKSet []string
		hasID := false

		for _, fd := range td.Fields {
			col := fd.Name
			qc := qi(col) // quoted only when the name is an SQL reserved word (e.g. "order")
			gt, _ := goType(fd.Type)
			if fd.Type == "enum" {
				gt = "string"
			}
			allCols = append(allCols, qc)
			if col == "id" && (gt == "int" || gt == "int64") {
				hasID = true
				if isPG {
					colDefs = append(colDefs, "id SERIAL PRIMARY KEY")
				} else if isMy {
					colDefs = append(colDefs, "id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY")
				} else {
					colDefs = append(colDefs, "id INTEGER PRIMARY KEY AUTOINCREMENT")
				}
				continue
			}
			nonPKCols = append(nonPKCols, qc)
			nonPKPlaceholders = append(nonPKPlaceholders, ph(len(nonPKCols)))
			nonPKSet = append(nonPKSet, fmt.Sprintf("%s=%s", qc, ph(len(nonPKCols))))
			var def string
			switch {
			case gt == "int64" || gt == "int":
				if isPG || isMy {
					def = qc + " BIGINT NOT NULL DEFAULT 0"
				} else {
					def = qc + " INTEGER NOT NULL DEFAULT 0"
				}
			case gt == "bool":
				def = qc + " INTEGER NOT NULL DEFAULT 0"
			case gt == "float64":
				if isPG {
					def = qc + " DOUBLE PRECISION NOT NULL DEFAULT 0"
				} else if isMy {
					def = qc + " DOUBLE NOT NULL DEFAULT 0"
				} else {
					def = qc + " REAL NOT NULL DEFAULT 0"
				}
			default:
				if isMy {
					def = qc + " LONGTEXT NOT NULL DEFAULT ('')" // expression default: MySQL >= 8.0.13, MariaDB >= 10.2.1 (TEXT has no literal DEFAULT before)
				} else {
					def = qc + " TEXT NOT NULL DEFAULT ''"
				}
			}
			colDefs = append(colDefs, def)
			alterCols = append(alterCols, def)
		}

		sqlArg := func(fd parser.FieldDecl) string {
			gt, _ := goType(fd.Type)
			pf := "v." + pascal(fd.Name)
			if gt == "bool" {
				return fmt.Sprintf("func(b bool) int { if b { return 1 }; return 0 }(%s)", pf)
			}
			if fsmSet[gt] {
				return fmt.Sprintf("string(%s)", pf)
			}
			if isJSONCol(gt) {
				return fmt.Sprintf("func() string { b, _ := json.Marshal(%s); return string(b) }()", pf)
			}
			return pf
		}

		var nonPKArgs []string
		for _, fd := range td.Fields {
			if fd.Name == "id" && hasID {
				continue
			}
			nonPKArgs = append(nonPKArgs, sqlArg(fd))
		}

		// 1. Init<Type>Table() error (CREATE TABLE + idempotent auto-migration ALTER TABLE ADD COLUMN)
		fmt.Fprintf(out, "func Init%sTable() error {\n", tName)
		fmt.Fprintf(out, "\tif _, err := %s.Exec(%q); err != nil {\n\t\treturn err\n\t}\n",
			db, fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", tbl, strings.Join(colDefs, ", ")))
		for _, ac := range alterCols {
			if isPG {
				fmt.Fprintf(out, "\t_, _ = %s.Exec(%q)\n", db, fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s", tbl, ac))
			} else {
				fmt.Fprintf(out, "\t_, _ = %s.Exec(%q)\n", db, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s", tbl, ac))
			}
		}
		fmt.Fprintf(out, "\treturn nil\n}\n\n")

		// Internal save helper accepting any sql execer (*sql.DB or *sql.Tx)
		emitSaveBody := func(target string) {
			if hasID {
				idPH := ph(len(nonPKCols) + 1)
				fmt.Fprintf(out, "\tif v.Id > 0 {\n")
				fmt.Fprintf(out, "\t\t_, err := %s.Exec(%q, %s, v.Id)\n", target,
					fmt.Sprintf("UPDATE %s SET %s WHERE id=%s", tbl, strings.Join(nonPKSet, ", "), idPH),
					strings.Join(nonPKArgs, ", "))
				fmt.Fprintf(out, "\t\treturn v, err\n\t}\n")
			}
			if isPG && hasID {
				fmt.Fprintf(out, "\terr := %s.QueryRow(%q, %s).Scan(&v.Id)\n\treturn v, err\n", target,
					fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING id", tbl, strings.Join(nonPKCols, ", "), strings.Join(nonPKPlaceholders, ", ")),
					strings.Join(nonPKArgs, ", "))
			} else {
				fmt.Fprintf(out, "\tres, err := %s.Exec(%q, %s)\n", target,
					fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", tbl, strings.Join(nonPKCols, ", "), strings.Join(nonPKPlaceholders, ", ")),
					strings.Join(nonPKArgs, ", "))
				fmt.Fprintf(out, "\tif err != nil {\n\t\treturn v, err\n\t}\n")
				if hasID {
					fmt.Fprintf(out, "\tif lid, err := res.LastInsertId(); err == nil {\n\t\tv.Id = int(lid)\n\t}\n")
				} else {
					fmt.Fprintf(out, "\t_ = res\n")
				}
				fmt.Fprintf(out, "\treturn v, nil\n")
			}
		}

		wantSave := wantFn("Save" + tName + "(")
		wantSaveTx := wantFn("Save" + tName + "Tx(")
		wantGet := hasID && wantFn("Get"+tName+"(")
		wantGetTx := hasID && wantFn("Get"+tName+"Tx(")
		wantPage := wantFn("Page" + tName + "(")
		wantList := wantFn("List"+tName+"(") || wantPage
		wantListTx := wantFn("List" + tName + "Tx(")
		wantDel := hasID && wantFn("Delete"+tName+"(")
		wantDelTx := hasID && wantFn("Delete"+tName+"Tx(")
		wantCount := wantFn("Count"+tName+"(") || wantPage
		wantCountTx := wantFn("Count" + tName + "Tx(")

		// 2a/2b. Save<Type> / Save<Type>Tx
		if wantSave {
			fmt.Fprintf(out, "func Save%s(v %s) (%s, error) {\n", tName, tName, tName)
			emitSaveBody(db)
			fmt.Fprintf(out, "}\n\n")
		}
		if wantSaveTx {
			fmt.Fprintf(out, "func Save%sTx(tx *sql.Tx, v %s) (%s, error) {\n", tName, tName, tName)
			emitSaveBody("tx")
			fmt.Fprintf(out, "}\n\n")
		}

		// Scan helper snippet
		emitScan := func(rowExpr string, indent string) {
			var preDecls []string
			var scanTargets []string
			var postAssigns []string
			for _, fd := range td.Fields {
				gt, _ := goType(fd.Type)
				pf := "v." + pascal(fd.Name)
				if gt == "bool" {
					tmp := "_b_" + fd.Name
					preDecls = append(preDecls, fmt.Sprintf("%svar %s int\n", indent, tmp))
					scanTargets = append(scanTargets, "&"+tmp)
					postAssigns = append(postAssigns, fmt.Sprintf("%s%s = (%s != 0)\n", indent, pf, tmp))
				} else if isJSONCol(gt) {
					tmp := "_j_" + fd.Name
					preDecls = append(preDecls, fmt.Sprintf("%svar %s string\n", indent, tmp))
					scanTargets = append(scanTargets, "&"+tmp)
					postAssigns = append(postAssigns, fmt.Sprintf("%s_ = json.Unmarshal([]byte(%s), &%s)\n", indent, tmp, pf))
				} else if fsmSet[gt] {
					tmp := "_s_" + fd.Name
					preDecls = append(preDecls, fmt.Sprintf("%svar %s string\n", indent, tmp))
					scanTargets = append(scanTargets, "&"+tmp)
					postAssigns = append(postAssigns, fmt.Sprintf("%s%s = %s(%s)\n", indent, pf, gt, tmp))
				} else {
					scanTargets = append(scanTargets, "&"+pf)
				}
			}
			for _, d := range preDecls {
				out.WriteString(d)
			}
			fmt.Fprintf(out, "%sif err := %s.Scan(%s); err != nil {\n", indent, rowExpr, strings.Join(scanTargets, ", "))
			if rowExpr == "row" {
				fmt.Fprintf(out, "%s\treturn v, err\n%s}\n", indent, indent)
			} else {
				fmt.Fprintf(out, "%s\tcontinue\n%s}\n", indent, indent)
			}
			for _, a := range postAssigns {
				out.WriteString(a)
			}
		}

		// 3. Get<Type>(id int) (<Type>, error)
		if wantGet || wantGetTx {
			if wantGet {
				fmt.Fprintf(out, "func Get%s(id int) (%s, error) {\n\treturn get%sQ(%s, id)\n}\n\n", tName, tName, tName, db)
			}
			if wantGetTx {
				fmt.Fprintf(out, "func Get%sTx(tx *sql.Tx, id int) (%s, error) {\n\treturn get%sQ(tx, id)\n}\n\n", tName, tName, tName)
			}
			fmt.Fprintf(out, "func get%sQ(x _densQuerier, id int) (%s, error) {\n\tvar v %s\n", tName, tName, tName)
			fmt.Fprintf(out, "\trow := x.QueryRow(%q, id)\n", fmt.Sprintf("SELECT %s FROM %s WHERE id=%s", strings.Join(allCols, ", "), tbl, ph(1)))
			emitScan("row", "\t")
			fmt.Fprintf(out, "\treturn v, nil\n}\n\n")
		}

		// 4. List<Type>(whereSQL string, args ...any) ([]<Type>, error)
		if wantList || wantListTx {
			if wantList {
				fmt.Fprintf(out, "func List%s(whereSQL string, args ...any) ([]%s, error) {\n\treturn list%sQ(%s, whereSQL, args...)\n}\n\n", tName, tName, tName, db)
			}
			if wantListTx {
				fmt.Fprintf(out, "func List%sTx(tx *sql.Tx, whereSQL string, args ...any) ([]%s, error) {\n\treturn list%sQ(tx, whereSQL, args...)\n}\n\n", tName, tName, tName)
			}
			fmt.Fprintf(out, "func list%sQ(x _densQuerier, whereSQL string, args ...any) ([]%s, error) {\n", tName, tName)
			fmt.Fprintf(out, "\tq := %q\n", fmt.Sprintf("SELECT %s FROM %s", strings.Join(allCols, ", "), tbl))
			fmt.Fprintf(out, "\tw := strings.TrimSpace(whereSQL)\n")
			out.WriteString(pgw("w"))
			fmt.Fprintf(out, "\tif w == \"\" {\n")
			if hasID {
				fmt.Fprintf(out, "\t\tq += \" ORDER BY id DESC\"\n")
			}
			fmt.Fprintf(out, "\t} else if strings.HasPrefix(strings.ToUpper(w), \"ORDER BY\") {\n\t\tq += \" \" + w\n\t} else {\n\t\tq += \" WHERE \" + w\n\t}\n")
			fmt.Fprintf(out, "\trows, err := x.Query(q, args...)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tdefer rows.Close()\n")
			fmt.Fprintf(out, "\tout := make([]%s, 0)\n\tfor rows.Next() {\n\t\tvar v %s\n", tName, tName)
			emitScan("rows", "\t\t")
			fmt.Fprintf(out, "\t\tout = append(out, v)\n\t}\n\treturn out, nil\n}\n\n")
		}

		// 4b. Page<Type>(whereSQL string, limit, offset int, args ...any) ([]<Type>, int, error)
		if wantPage {
			fmt.Fprintf(out, "func Page%s(whereSQL string, limit, offset int, args ...any) ([]%s, int, error) {\n", tName, tName)
			fmt.Fprintf(out, "\tif limit <= 0 {\n\t\tlimit = 50\n\t}\n\tif offset < 0 {\n\t\toffset = 0\n\t}\n")
			fmt.Fprintf(out, "\tw := strings.TrimSpace(whereSQL)\n\tcountWhere := w\n")
			fmt.Fprintf(out, "\tif idx := strings.Index(strings.ToUpper(countWhere), \"ORDER BY\"); idx >= 0 {\n\t\tcountWhere = strings.TrimSpace(countWhere[:idx])\n\t}\n")
			fmt.Fprintf(out, "\ttot, err := Count%s(countWhere, args...)\n\tif err != nil {\n\t\treturn nil, 0, err\n\t}\n", tName)
			fmt.Fprintf(out, "\tif w == \"\" {\n")
			if hasID {
				fmt.Fprintf(out, "\t\tw = fmt.Sprintf(\"ORDER BY id DESC LIMIT %%d OFFSET %%d\", limit, offset)\n")
			} else {
				fmt.Fprintf(out, "\t\tw = fmt.Sprintf(\"LIMIT %%d OFFSET %%d\", limit, offset)\n")
			}
			fmt.Fprintf(out, "\t} else {\n\t\tw = fmt.Sprintf(\"%%s LIMIT %%d OFFSET %%d\", w, limit, offset)\n\t}\n")
			fmt.Fprintf(out, "\titems, err := List%s(w, args...)\n\treturn items, tot, err\n}\n\n", tName)
		}

		// 5a. Delete<Type>(id int) error + 5b. Delete<Type>Tx(tx *sql.Tx, id int) error
		if wantDel || wantDelTx {
			delSQL := fmt.Sprintf("DELETE FROM %s WHERE id=%s", tbl, ph(1))
			if wantDel {
				fmt.Fprintf(out, "func Delete%s(id int) error {\n\t_, err := %s.Exec(%q, id)\n\treturn err\n}\n\n", tName, db, delSQL)
			}
			if wantDelTx {
				fmt.Fprintf(out, "func Delete%sTx(tx *sql.Tx, id int) error {\n\t_, err := tx.Exec(%q, id)\n\treturn err\n}\n\n", tName, delSQL)
			}
		}

		// 6. Count<Type>(whereSQL string, args ...any) (int, error)
		if wantCount || wantCountTx {
			if wantCount {
				fmt.Fprintf(out, "func Count%s(whereSQL string, args ...any) (int, error) {\n\treturn count%sQ(%s, whereSQL, args...)\n}\n\n", tName, tName, db)
			}
			if wantCountTx {
				fmt.Fprintf(out, "func Count%sTx(tx *sql.Tx, whereSQL string, args ...any) (int, error) {\n\treturn count%sQ(tx, whereSQL, args...)\n}\n\n", tName, tName)
			}
			fmt.Fprintf(out, "func count%sQ(x _densQuerier, whereSQL string, args ...any) (int, error) {\n", tName)
			fmt.Fprintf(out, "\tq := %q\n", fmt.Sprintf("SELECT COUNT(*) FROM %s", tbl))
			fmt.Fprintf(out, "\tif w := strings.TrimSpace(whereSQL); w != \"\" {\n")
			if isPG {
				fmt.Fprintf(out, "\t\tw = _pgPlaceholders(w)\n")
			}
			fmt.Fprintf(out, "\t\tq += \" WHERE \" + w\n\t}\n")
			fmt.Fprintf(out, "\tvar c int\n\terr := x.QueryRow(q, args...).Scan(&c)\n\treturn c, err\n}\n\n")
		}
	}
	return nil
}

// isJSONCol reports whether a STORE field is persisted as JSON text (slices and maps: tags, sets, ...).
func isJSONCol(gt string) bool {
	return strings.HasPrefix(gt, "[]") || strings.HasPrefix(gt, "map[")
}

var reNamedParam = regexp.MustCompile(`:([A-Za-z_]\w*)`)

// emitQueries generates one typed Go function per QUERY declaration:
//
//	QUERY rows(viewer:i,tag:s)->[]Row in db "SELECT ... WHERE (:tag='' OR t=:tag) AND u=:viewer"
//
// -> func rows(viewer int, tag string) ([]Row, error)   (columns fill Row's fields in order)
// `->Row` returns the first row (sql.ErrNoRows if none); `->i`/`->s`/... scans a single value.
func emitQueries(out *bytes.Buffer, f *parser.File, typeSet map[string]*parser.TypeDecl, fsmSet map[string]bool, imports map[string]string) error {
	if len(f.Queries) == 0 {
		return nil
	}
	addImportIfMissing(imports, "database/sql")
	out.WriteString(nullZeroHelper)
	// Inherit dialect from STORE declarations on the same db var when QUERY omits dialect=
	dbDialects := map[string]string{}
	for _, st := range f.Stores {
		if st.Dialect != "" {
			dbDialects[st.DBVar] = strings.ToLower(st.Dialect)
		}
	}
	for _, q := range f.Queries {
		emitLineDirFile(out, q.SourceFile, q.Line)
		dialect := strings.ToLower(q.Dialect)
		if dialect == "" {
			dialect = dbDialects[q.DBVar]
		}
		isPG := dialect == "postgres" || dialect == "pg"
		pset := map[string]bool{}
		var params []string
		for _, p := range q.Params {
			gt, _ := goType(p.Type)
			params = append(params, p.Name+" "+gt)
			pset[p.Name] = true
		}
		// :name -> ? (SQLite/MySQL) or $1/$2/... (Postgres); string literals are left alone
		var args []string
		var sb strings.Builder
		inStr := false
		for i := 0; i < len(q.SQL); i++ {
			c := q.SQL[i]
			if c == '\'' {
				inStr = !inStr
			}
			if !inStr && c == ':' {
				if m := reNamedParam.FindStringSubmatch(q.SQL[i:]); m != nil && strings.HasPrefix(q.SQL[i:], m[0]) && pset[m[1]] {
					args = append(args, m[1])
					if isPG {
						fmt.Fprintf(&sb, "$%d", len(args))
					} else {
						sb.WriteByte('?')
					}
					i += len(m[0]) - 1
					continue
				}
			}
			sb.WriteByte(c)
		}
		sqlText := sb.String()
		argList := ""
		if len(args) > 0 {
			argList = ", " + strings.Join(args, ", ")
		}
		ret := q.Return
		many := strings.HasPrefix(ret, "[]")
		elem := strings.TrimPrefix(ret, "[]")
		td := typeSet[elem]
		elemGo, _ := goType(elem)
		if td == nil {
			if many {
				return fmt.Errorf("line %d: QUERY %s: []%s needs a T type", q.Line, q.Name, elem)
			}
			// scalar
			fmt.Fprintf(out, "func %s(%s) (%s, error) {\n\tvar v %s\n", q.Name, strings.Join(params, ", "), elemGo, elemGo)
			fmt.Fprintf(out, "\terr := %s.QueryRow(%q%s).Scan(_nz(&v))\n\treturn v, err\n}\n\n", q.DBVar, sqlText, argList)
			continue
		}
		pre, targets, post := scanParts(td, fsmSet, imports)
		if many {
			fmt.Fprintf(out, "func %s(%s) ([]%s, error) {\n", q.Name, strings.Join(params, ", "), elem)
			fmt.Fprintf(out, "\trows, err := %s.Query(%q%s)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tdefer rows.Close()\n", q.DBVar, sqlText, argList)
			fmt.Fprintf(out, "\tout := []%s{}\n\tfor rows.Next() {\n\t\tvar v %s\n", elem, elem)
			for _, d := range pre {
				fmt.Fprintf(out, "\t\t%s\n", d)
			}
			fmt.Fprintf(out, "\t\tif err := rows.Scan(%s); err != nil {\n\t\t\treturn nil, err\n\t\t}\n", strings.Join(targets, ", "))
			for _, a := range post {
				fmt.Fprintf(out, "\t\t%s\n", a)
			}
			fmt.Fprintf(out, "\t\tout = append(out, v)\n\t}\n\treturn out, rows.Err()\n}\n\n")
		} else {
			fmt.Fprintf(out, "func %s(%s) (%s, error) {\n\tvar v %s\n", q.Name, strings.Join(params, ", "), elem, elem)
			for _, d := range pre {
				fmt.Fprintf(out, "\t%s\n", d)
			}
			fmt.Fprintf(out, "\tif err := %s.QueryRow(%q%s).Scan(%s); err != nil {\n\t\treturn v, err\n\t}\n", q.DBVar, sqlText, argList, strings.Join(targets, ", "))
			for _, a := range post {
				fmt.Fprintf(out, "\t%s\n", a)
			}
			fmt.Fprintf(out, "\treturn v, nil\n}\n\n")
		}
	}
	return nil
}

// scanParts returns temp declarations, Scan targets and post-scan assignments for every field of td
// (bool from INTEGER, FSM from TEXT, slices/maps from JSON text).
func scanParts(td *parser.TypeDecl, fsmSet map[string]bool, imports map[string]string) (pre, targets, post []string) {
	for _, fd := range td.Fields {
		gt, _ := goType(fd.Type)
		pf := "v." + pascal(fd.Name)
		switch {
		case gt == "bool":
			// native BOOLEAN (Postgres), 0/1 integers (SQLite, MySQL) and NULL are all accepted
			targets = append(targets, "_nz(&"+pf+")")
		case isJSONCol(gt):
			addImportIfMissing(imports, "encoding/json")
			tmp := "_j_" + fd.Name
			pre = append(pre, "var "+tmp+" string")
			targets = append(targets, "_nz(&"+tmp+")")
			post = append(post, fmt.Sprintf("_ = json.Unmarshal([]byte(%s), &%s)", tmp, pf))
		case fsmSet[gt]:
			tmp := "_s_" + fd.Name
			pre = append(pre, "var "+tmp+" string")
			targets = append(targets, "_nz(&"+tmp+")")
			post = append(post, fmt.Sprintf("%s = %s(%s)", pf, gt, tmp))
		default:
			targets = append(targets, "_nz(&"+pf+")")
		}
	}
	return
}

// sqlReserved lists SQL words that cannot be used as bare column names in SQLite/Postgres/MySQL.
var sqlReserved = map[string]bool{"order": true, "group": true, "user": true, "select": true, "from": true, "where": true,
	"table": true, "index": true, "limit": true, "offset": true, "key": true, "values": true, "default": true, "check": true,
	"primary": true, "references": true, "constraint": true, "desc": true, "asc": true, "by": true, "in": true, "is": true,
	"like": true, "not": true, "null": true, "or": true, "and": true, "join": true, "left": true, "right": true, "union": true,
	"update": true, "delete": true, "insert": true, "into": true, "set": true, "to": true, "end": true, "case": true,
	"when": true, "then": true, "else": true, "all": true, "as": true, "create": true, "drop": true, "alter": true,
	"column": true, "unique": true, "having": true, "distinct": true, "exists": true, "between": true, "with": true}

// sqlReservedMy are the extra MySQL/MariaDB reserved words (on top of sqlReserved) that cannot be bare column names.
var sqlReservedMy = map[string]bool{"range": true, "rank": true, "condition": true, "usage": true, "read": true, "write": true,
	"lock": true, "interval": true, "match": true, "option": true, "row": true, "rows": true, "system": true, "window": true,
	"function": true, "trigger": true, "analyze": true, "explain": true, "show": true, "describe": true, "release": true,
	"schema": true, "database": true, "databases": true, "load": true, "kill": true, "leave": true, "loop": true, "repeat": true,
	"signal": true, "status": false, "force": true, "ignore": true, "keys": true, "procedure": true, "mod": true, "div": true,
	"xor": true, "cube": true, "groups": true, "lead": true, "lag": true, "over": true, "partition": true, "recursive": true, "grant": true}

// sqlIdentMy quotes with backticks (MySQL/MariaDB) when the name is reserved there.
func sqlIdentMy(name string) string {
	n := strings.ToLower(name)
	if sqlReserved[n] || sqlReservedMy[n] {
		return "`" + name + "`"
	}
	return name
}

// sqlIdent quotes a column name only when it is a reserved word, so existing unquoted names keep their behaviour
// (Postgres folds unquoted identifiers to lowercase; quoting every name would break hand-written WHERE clauses).
func sqlIdent(name string) string {
	if sqlReserved[strings.ToLower(name)] {
		return "\"" + name + "\""
	}
	return name
}

// pgPlaceholderHelper is emitted once when a Postgres STORE exists: the free WHERE clause of List<T>/Count<T>
// is written with '?' by the user; Postgres wants $1, $2, ... ('?' inside string literals is left alone,
// and so is a clause that already uses $n).
const pgPlaceholderHelper = `func _pgPlaceholders(w string) string {
	var sb strings.Builder
	n, inStr := 0, false
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c == '\'' {
			inStr = !inStr
		}
		if c == '?' && !inStr {
			n++
			sb.WriteString("$" + strconv.Itoa(n))
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

`

// nullZeroHelper is emitted with every QUERY: result columns are scanned through _nz, so a NULL (LEFT JOIN, aggregate over
// no rows, nullable column) reads as the zero value (0, "", false) and a native BOOLEAN reads as a bool.
const nullZeroHelper = `type _nzScan[T any] struct{ p *T }

func (s _nzScan[T]) Scan(src any) error {
	var n sql.Null[T]
	if err := n.Scan(src); err != nil {
		return err
	}
	*s.p = n.V
	return nil
}

func _nz[T any](p *T) sql.Scanner { return _nzScan[T]{p} }

`
