package webserver

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

func pdfEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	return s
}

func buildSimplePDF(title string, rawLines []string) []byte {
	var lines []string
	for _, p := range rawLines {
		for _, sub := range strings.Split(strings.ReplaceAll(p, "\r\n", "\n"), "\n") {
			for len(sub) > 80 {
				lines = append(lines, sub[:80])
				sub = sub[80:]
			}
			lines = append(lines, sub)
		}
	}
	var cmds []string
	cmds = append(cmds, "BT", "/F1 16 Tf", "50 780 Td", fmt.Sprintf("(%s) Tj", pdfEscape(title)), "/F1 11 Tf", "0 -28 Td")
	for i, ln := range lines {
		if i >= 45 {
			break
		}
		cmds = append(cmds, fmt.Sprintf("(%s) Tj", pdfEscape(ln)), "0 -16 Td")
	}
	cmds = append(cmds, "ET")
	stream := []byte(strings.Join(cmds, "\n"))

	objs := [][]byte{
		[]byte("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"),
		[]byte("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n"),
		[]byte("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n"),
		[]byte("4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n"),
		append(append([]byte(fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n", len(stream))), stream...), []byte("\nendstream\nendobj\n")...),
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for _, obj := range objs {
		offsets = append(offsets, buf.Len())
		buf.Write(obj)
	}
	xref := buf.Len()
	buf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(offsets)))
	for _, off := range offsets[1:] {
		buf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	buf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref))
	return buf.Bytes()
}

func extractPDFText(pdfBytes []byte) string {
	var out strings.Builder
	reTJ := regexp.MustCompile(`\((?:\\.|[^\\()])*\)\s*Tj|\[(?:[^\[\]]*)\]\s*TJ`)
	reLit := regexp.MustCompile(`\((?:\\.|[^\\()])*\)`)
	extractFromStream := func(data []byte) {
		s := string(data)
		for _, m := range reTJ.FindAllString(s, -1) {
			for _, lit := range reLit.FindAllString(m, -1) {
				inner := lit[1 : len(lit)-1]
				inner = strings.ReplaceAll(inner, `\n`, "\n")
				inner = strings.ReplaceAll(inner, `\r`, "")
				inner = strings.ReplaceAll(inner, `\t`, " ")
				inner = strings.ReplaceAll(inner, `\(`, "(")
				inner = strings.ReplaceAll(inner, `\)`, ")")
				inner = strings.ReplaceAll(inner, `\\`, `\`)
				out.WriteString(inner)
			}
			out.WriteString(" ")
		}
		if out.Len() > 0 {
			out.WriteString("\n")
		}
	}

	pos := 0
	for {
		idx := bytes.Index(pdfBytes[pos:], []byte("stream"))
		if idx < 0 {
			break
		}
		start := pos + idx + len("stream")
		if start < len(pdfBytes) && pdfBytes[start] == '\r' {
			start++
		}
		if start < len(pdfBytes) && pdfBytes[start] == '\n' {
			start++
		}
		endRel := bytes.Index(pdfBytes[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		rawStream := bytes.TrimSpace(pdfBytes[start : start+endRel])
		pos = start + endRel + len("endstream")

		if zr, err := zlib.NewReader(bytes.NewReader(rawStream)); err == nil {
			dec, _ := io.ReadAll(io.LimitReader(zr, 4*1024*1024))
			_ = zr.Close()
			if len(dec) > 0 {
				extractFromStream(dec)
				continue
			}
		}
		if bytes.Contains(rawStream, []byte("Tj")) || bytes.Contains(rawStream, []byte("TJ")) {
			extractFromStream(rawStream)
		}
	}
	res := strings.TrimSpace(out.String())
	return regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(res, " ")
}

func parseUploadedFileObj(raw any) (name, mime, b64, text string, size int) {
	switch v := raw.(type) {
	case string:
		if strings.HasPrefix(v, "data:") && strings.Contains(v, ";base64,") {
			parts := strings.SplitN(v, ";base64,", 2)
			mime = strings.TrimPrefix(parts[0], "data:")
			b64 = parts[1]
			size = len(b64) * 3 / 4
		} else {
			text = v
			size = len(v)
		}
	case map[string]any:
		if s, ok := v["name"].(string); ok {
			name = s
		}
		if s, ok := v["mime"].(string); ok {
			mime = s
		}
		if s, ok := v["base64"].(string); ok {
			b64 = s
		}
		if s, ok := v["text"].(string); ok {
			text = s
		}
		if n, ok := v["size"].(float64); ok {
			size = int(n)
		} else if b64 != "" {
			size = len(b64) * 3 / 4
		} else {
			size = len(text)
		}
	}
	return
}

func geminiGeneratePlainText(prompt string, fileObj any) (string, error) {
	cfg := loadAIConfig()
	if cfg.APIKey == "" || strings.HasPrefix(cfg.APIKey, "INSERISCI_") {
		return "", errors.New("API Key Gemini non configurata (impostala con l'icona chiave nel chatbot)")
	}
	model := strings.TrimPrefix(cfg.Model, "models/")
	if model == "" {
		model = "gemini-3.5-flash-lite"
	}
	parts := []map[string]any{}
	extra := ""
	if fileObj != nil {
		name, mime, b64, text, _ := parseUploadedFileObj(fileObj)
		if b64 != "" && (mime == "application/pdf" || strings.HasPrefix(mime, "image/") || strings.HasSuffix(strings.ToLower(name), ".pdf")) {
			if mime == "" {
				mime = "application/pdf"
			}
			parts = append(parts, map[string]any{
				"inlineData": map[string]string{"mimeType": mime, "data": b64},
			})
		} else if text != "" {
			extra = "\n\n=== CONTENUTO FILE (" + name + ") ===\n" + text
		} else if b64 != "" {
			if dec, err := base64.StdEncoding.DecodeString(b64); err == nil && utf8.Valid(dec) {
				extra = "\n\n=== CONTENUTO FILE (" + name + ") ===\n" + string(dec)
			}
		}
	}
	parts = append(parts, map[string]any{"text": prompt + extra})
	reqBody := map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{"temperature": 0.2},
	}
	jb, _ := json.Marshal(reqBody)
	u := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", model, cfg.APIKey)
	client := &http.Client{Timeout: 55 * time.Second}
	resp, err := client.Post(u, "application/json", bytes.NewReader(jb))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("Gemini HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Candidates) == 0 {
		return "", errors.New("Risposta Gemini vuota")
	}
	var sb strings.Builder
	for _, p := range parsed.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return strings.TrimSpace(sb.String()), nil
}

func execRouteJS(code string, rawBody []byte, allowNet []string, db *sql.DB) (int, any) {
	vm := goja.New()
	var input any = map[string]any{}
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &input)
	}
	_ = vm.Set("input", input)
	_ = vm.Set("I", input)

	sysObj := vm.NewObject()

	// DB helpers (S.db.list / S.db.get / S.db.insert)
	dbObj := vm.NewObject()
	_ = dbObj.Set("list", func(call goja.FunctionCall) goja.Value {
		if db == nil || len(call.Arguments) < 1 {
			return vm.ToValue([]any{})
		}
		ent := call.Arguments[0].String()
		q := url.Values{}
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if m, ok := call.Arguments[1].Export().(map[string]any); ok {
				for k, v := range m {
					q.Set(k, fmt.Sprint(v))
				}
			}
		}
		items, err := dbList(db, ent, q)
		if err != nil {
			panic(vm.ToValue("DBError: " + err.Error()))
		}
		return vm.ToValue(items)
	})
	_ = dbObj.Set("get", func(ent string, id int64) any {
		if db == nil {
			return nil
		}
		obj, ok, err := dbGet(db, ent, id)
		if err != nil || !ok {
			return nil
		}
		return obj
	})
	_ = dbObj.Set("insert", func(ent string, obj map[string]any) any {
		if db == nil {
			return nil
		}
		saved, err := dbInsert(db, ent, obj)
		if err != nil {
			panic(vm.ToValue("DBError: " + err.Error()))
		}
		return saved
	})
	_ = sysObj.Set("db", dbObj)

	// PDF & CSV generators
	_ = sysObj.Set("pdf", func(call goja.FunctionCall) goja.Value {
		title := "Dens Document"
		if len(call.Arguments) >= 1 && !goja.IsUndefined(call.Arguments[0]) {
			title = call.Arguments[0].String()
		}
		var lines []string
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) {
			switch v := call.Arguments[1].Export().(type) {
			case []any:
				for _, it := range v {
					lines = append(lines, fmt.Sprint(it))
				}
			case string:
				lines = strings.Split(v, "\n")
			default:
				lines = []string{fmt.Sprint(v)}
			}
		}
		fn := "document.pdf"
		if len(call.Arguments) >= 3 && !goja.IsUndefined(call.Arguments[2]) && strings.TrimSpace(call.Arguments[2].String()) != "" {
			fn = call.Arguments[2].String()
		}
		b := buildSimplePDF(title, lines)
		return vm.ToValue(map[string]any{
			"result": base64.StdEncoding.EncodeToString(b), "mime": "application/pdf", "filename": fn, "size_bytes": len(b),
		})
	})
	_ = sysObj.Set("csv", func(call goja.FunctionCall) goja.Value {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		if len(call.Arguments) >= 1 {
			if hdrs, ok := call.Arguments[0].Export().([]any); ok {
				row := make([]string, len(hdrs))
				for i, h := range hdrs {
					row[i] = fmt.Sprint(h)
				}
				_ = w.Write(row)
			}
		}
		if len(call.Arguments) >= 2 {
			if rows, ok := call.Arguments[1].Export().([]any); ok {
				for _, r := range rows {
					if cols, ok2 := r.([]any); ok2 {
						row := make([]string, len(cols))
						for i, c := range cols {
							row[i] = fmt.Sprint(c)
						}
						_ = w.Write(row)
					}
				}
			}
		}
		w.Flush()
		fn := "export.csv"
		if len(call.Arguments) >= 3 && !goja.IsUndefined(call.Arguments[2]) && strings.TrimSpace(call.Arguments[2].String()) != "" {
			fn = call.Arguments[2].String()
		}
		return vm.ToValue(map[string]any{
			"result": base64.StdEncoding.EncodeToString(buf.Bytes()), "mime": "text/csv", "filename": fn, "size_bytes": buf.Len(),
		})
	})

	// File info, PDF/Text extractor & Multimodal AI
	_ = sysObj.Set("file_info", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return vm.ToValue(map[string]any{"name": "", "mime": "", "size": 0, "ext": "", "is_pdf": false, "is_image": false, "is_text": false})
		}
		name, mime, b64, text, size := parseUploadedFileObj(call.Arguments[0].Export())
		ext := strings.ToLower(filepath.Ext(name))
		return vm.ToValue(map[string]any{
			"name": name, "mime": mime, "size": size, "ext": ext,
			"is_pdf":   mime == "application/pdf" || ext == ".pdf" || strings.HasPrefix(b64, "JVBERi0"),
			"is_image": strings.HasPrefix(mime, "image/") || ext == ".png" || ext == ".jpg" || ext == ".jpeg",
			"is_text":  text != "" || strings.HasPrefix(mime, "text/") || ext == ".txt" || ext == ".csv" || ext == ".json",
		})
	})
	_ = sysObj.Set("file_text", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return vm.ToValue("")
		}
		name, mime, b64, text, _ := parseUploadedFileObj(call.Arguments[0].Export())
		if strings.TrimSpace(text) != "" {
			return vm.ToValue(text)
		}
		if b64 == "" {
			return vm.ToValue("")
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return vm.ToValue("")
		}
		if bytes.HasPrefix(raw, []byte("%PDF-")) || mime == "application/pdf" || strings.HasSuffix(strings.ToLower(name), ".pdf") {
			return vm.ToValue(extractPDFText(raw))
		}
		if utf8.Valid(raw) {
			return vm.ToValue(string(raw))
		}
		return vm.ToValue("")
	})
	_ = sysObj.Set("ai_prompt", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.ToValue("S.ai richiede un prompt"))
		}
		var fileObj any
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			fileObj = call.Arguments[1].Export()
		}
		res, err := geminiGeneratePlainText(call.Arguments[0].String(), fileObj)
		if err != nil {
			panic(vm.ToValue("AIError: " + err.Error()))
		}
		return vm.ToValue(res)
	})

	// Crypto, Random, Time & Encoding helpers
	_ = sysObj.Set("base64", func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) })
	_ = sysObj.Set("unbase64", func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return ""
		}
		return string(b)
	})
	_ = sysObj.Set("sha256", func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	})
	_ = sysObj.Set("now_iso", func() string { return time.Now().UTC().Format(time.RFC3339) })
	_ = sysObj.Set("rand_int", func(minV, maxV int64) int64 {
		if maxV <= minV {
			return minV
		}
		n, err := rand.Int(rand.Reader, big.NewInt(maxV-minV+1))
		if err != nil {
			return minV
		}
		return minV + n.Int64()
	})
	_ = sysObj.Set("uuid", func() string {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	})

	// Cross-platform external plugin bridge via JSON stdin/stdout (no Go .so plugin fragility!)
	reSafePlugin := regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	_ = sysObj.Set("exec_plugin", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.ToValue("S.plugin richiede il nome del plugin"))
		}
		pName := call.Arguments[0].String()
		if !reSafePlugin.MatchString(pName) {
			panic(vm.ToValue("Nome plugin non valido: " + pName))
		}
		var payload any = map[string]any{}
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			payload = call.Arguments[1].Export()
		}
		inJSON, _ := json.Marshal(payload)
		wd, _ := os.Getwd()
		pDir := filepath.Join(wd, "plugins")
		var cmdName string
		var cmdArgs []string
		candidates := []struct {
			file string
			run  string
		}{
			{filepath.Join(pDir, pName+".exe"), ""},
			{filepath.Join(pDir, pName), ""},
			{filepath.Join(pDir, pName+".py"), "python"},
			{filepath.Join(pDir, pName+".js"), "node"},
		}
		if runtime.GOOS != "windows" {
			candidates[0], candidates[1] = candidates[1], candidates[0]
		}
		for _, c := range candidates {
			if fi, err := os.Stat(c.file); err == nil && !fi.IsDir() {
				if c.run == "" {
					cmdName = c.file
				} else {
					cmdName = c.run
					cmdArgs = []string{c.file}
				}
				break
			}
		}
		if cmdName == "" {
			panic(vm.ToValue("Plugin non trovato in plugins/: " + pName))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
		cmd.Stdin = bytes.NewReader(inJSON)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				panic(vm.ToValue("Plugin timeout (>5s): " + pName))
			}
			panic(vm.ToValue("Plugin error (" + pName + "): " + strings.TrimSpace(stderr.String()+" "+err.Error())))
		}
		var out any
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			return vm.ToValue(strings.TrimSpace(stdout.String()))
		}
		return vm.ToValue(out)
	})

	// Short aliases on S
	for shortName, fullName := range map[string]string{
		"ft": "file_text", "fi": "file_info", "ai": "ai_prompt",
		"p": "pdf", "c": "csv", "b64": "base64", "ub64": "unbase64",
		"h256": "sha256", "now": "now_iso", "id": "uuid", "rnd": "rand_int",
		"plugin": "exec_plugin",
	} {
		if v := sysObj.Get(fullName); v != nil && !goja.IsUndefined(v) {
			_ = sysObj.Set(shortName, v)
		}
	}

	_ = vm.Set("sys", sysObj)
	_ = vm.Set("S", sysObj)

	maxDur := 250 * time.Millisecond
	if strings.Contains(code, "ai_prompt") || strings.Contains(code, "S.ai(") {
		maxDur = 60 * time.Second
	} else if len(allowNet) > 0 {
		maxDur = 12 * time.Second
	} else if strings.Contains(code, "file_text") || strings.Contains(code, "S.ft(") || strings.Contains(code, "S.plugin(") || strings.Contains(code, "exec_plugin") {
		maxDur = 6 * time.Second
	}
	timer := time.AfterFunc(maxDur, func() { vm.Interrupt("TimeoutExceeded") })
	defer timer.Stop()

	wrapped := "(function(I,input,S,sys){\n" + code + "\n})(I,input,S,sys)"
	val, err := vm.RunString(wrapped)
	if err != nil {
		if _, ok := err.(*goja.InterruptedError); ok {
			return http.StatusBadRequest, map[string]any{"error": "TimeoutExceeded"}
		}
		if ex, ok := err.(*goja.Exception); ok {
			return http.StatusBadRequest, map[string]any{"error": ex.Value().String()}
		}
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return http.StatusOK, map[string]any{"result": nil}
	}
	exported := val.Export()
	if m, ok := exported.(map[string]any); ok {
		if _, hasErr := m["error"]; hasErr {
			return http.StatusBadRequest, m
		}
		return http.StatusOK, m
	}
	return http.StatusOK, map[string]any{"result": exported}
}
