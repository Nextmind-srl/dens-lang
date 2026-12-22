package codegen

import (
	"bytes"
	"regexp"
	"strings"
)

var reXUse = regexp.MustCompile("\\bX\\.(str|strs|int|float|bool|has|count|valid|esc)\\(")

// emitBuiltins appends on-demand standard runtime helpers (J, NET, SH) only when
// referenced in the module body, keeping generated Go binaries lean.
func emitBuiltins(body *bytes.Buffer, imports map[string]string) {
	code := body.String()

	if strings.Contains(code, "J.") {
		addImportIfMissing(imports, "encoding/json")
		addImportIfMissing(imports, "fmt")
		addImportIfMissing(imports, "strconv")
		addImportIfMissing(imports, "strings")
		addImportIfMissing(imports, "sync")
		body.WriteString(builtinJSON)
	}

	if reXUse.MatchString(code) {
		for _, im := range []string{"encoding/xml", "io", "strconv", "strings", "sync"} {
			addImportIfMissing(imports, im)
		}
		body.WriteString(builtinXML)
	}

	if strings.Contains(code, "_parseForm(") {
		for _, im := range []string{"bytes", "io", "mime", "mime/multipart", "net/url"} {
			addImportIfMissing(imports, im)
		}
		body.WriteString(builtinForm)
	}

	if strings.Contains(code, "_densOr(") {
		body.WriteString(`
// _densOr returns a unless it is the zero value ("", 0, false, nil), else b  (Dens: x := a ?? b).
func _densOr[T comparable](a, b T) T {
	var zero T
	if a != zero {
		return a
	}
	return b
}
`)
	}

	if strings.Contains(code, "_densFirst(") {
		body.WriteString(`
// _densFirst returns the first element of xs, or the zero value when xs is empty (Dens: xs | first).
func _densFirst[T any](xs []T) T {
	var zero T
	if len(xs) > 0 {
		return xs[0]
	}
	return zero
}
`)
	}

	if strings.Contains(code, "NET.") {
		addImportIfMissing(imports, "bytes")
		addImportIfMissing(imports, "encoding/json")
		addImportIfMissing(imports, "fmt")
		addImportIfMissing(imports, "io")
		addImportIfMissing(imports, "net/http")
		addImportIfMissing(imports, "time")
		body.WriteString(builtinNET)
	}

	if strings.Contains(code, "SH.") {
		addImportIfMissing(imports, "context")
		addImportIfMissing(imports, "os/exec")
		addImportIfMissing(imports, "time")
		body.WriteString(builtinSH)
	}

	if strings.Contains(code, "MONEY.") {
		addImportIfMissing(imports, "fmt")
		addImportIfMissing(imports, "math")
		body.WriteString(builtinMONEY)
	}

	needHTTPPrim := strings.Contains(code, "ReqCtx") || strings.Contains(code, "AUTH.") || strings.Contains(code, "HTTPErr(") || strings.Contains(code, "AuditHook") || strings.Contains(code, "HTTPErrorBody") || strings.Contains(code, "AuthCheck")
	if needHTTPPrim {
		addImportIfMissing(imports, "crypto/hmac")
		addImportIfMissing(imports, "crypto/sha256")
		addImportIfMissing(imports, "encoding/base64")
		addImportIfMissing(imports, "encoding/json")
		addImportIfMissing(imports, "errors")
		addImportIfMissing(imports, "fmt")
		addImportIfMissing(imports, "io")
		addImportIfMissing(imports, "net/http")
		addImportIfMissing(imports, "strconv")
		addImportIfMissing(imports, "strings")
		addImportIfMissing(imports, "time")
		body.WriteString(builtinEnterpriseHTTP)
	}

	reconcileStdlibImports(body.String(), imports)
}

var stdlibPkgMap = map[string]string{
	"atomic":   "sync/atomic",
	"base64":   "encoding/base64",
	"bytes":    "bytes",
	"context":  "context",
	"csv":      "encoding/csv",
	"errors":   "errors",
	"exec":     "os/exec",
	"filepath": "path/filepath",
	"flag":     "flag",
	"fmt":      "fmt",
	"hex":      "encoding/hex",
	"hmac":     "crypto/hmac",
	"http":     "net/http",
	"io":       "io",
	"json":     "encoding/json",
	"log":      "log",
	"math":     "math",
	"os":       "os",
	"regexp":   "regexp",
	"runtime":  "runtime",
	"sha256":   "crypto/sha256",
	"slices":   "slices",
	"maps":     "maps",
	"cmp":      "cmp",
	"rand":     "math/rand",
	"utf8":     "unicode/utf8",
	"sort":     "sort",
	"sql":      "database/sql",
	"strconv":  "strconv",
	"strings":  "strings",
	"sync":     "sync",
	"time":     "time",
	"unicode":  "unicode",
	"url":      "net/url",
}

func stripStringsAndComments(code string) string {
	var sb strings.Builder
	sb.Grow(len(code))
	inDbl, inRaw, inChr, inLineCmt, esc := false, false, false, false, false
	n := len(code)
	for i := 0; i < n; i++ {
		ch := code[i]
		if inLineCmt {
			if ch == '\n' {
				inLineCmt = false
				sb.WriteByte('\n')
			}
			continue
		}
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
			sb.WriteByte(' ')
			continue
		}
		if !inDbl && !inChr && ch == '`' {
			inRaw = !inRaw
			sb.WriteByte(' ')
			continue
		}
		if !inDbl && !inRaw && ch == '\'' {
			inChr = !inChr
			sb.WriteByte(' ')
			continue
		}
		if !inDbl && !inRaw && !inChr && ch == '/' && i+1 < n && code[i+1] == '/' {
			inLineCmt = true
			i++
			continue
		}
		if inDbl || inRaw || inChr {
			continue
		}
		sb.WriteByte(ch)
	}
	return sb.String()
}

func isPkgRefUsed(cleanCode, pkg string) bool {
	needle := pkg + "."
	idx := 0
	for {
		pos := strings.Index(cleanCode[idx:], needle)
		if pos < 0 {
			return false
		}
		abs := idx + pos
		if abs == 0 || !isIdentChar(cleanCode[abs-1]) {
			return true
		}
		idx = abs + len(needle)
	}
}

// reconcileStdlibImports automatically adds missing common Go stdlib imports
// referenced in the generated body and prunes unused stdlib imports (goimports-style),
// leaving blank `_`, aliased, and external third-party imports untouched.
func hasImport(imports map[string]string, path string) bool {
	_, ok := imports[path]
	return ok
}

func reconcileStdlibImports(code string, imports map[string]string) {
	clean := stripStringsAndComments(code)
	aliasedNames := map[string]bool{}
	for _, al := range imports {
		if al != "" && al != "_" {
			aliasedNames[al] = true
		}
	}
	// an explicit import already provides its package name (e.g. `I crypto/rand` provides `rand`)
	explicitBases := map[string]bool{}
	for impPath, al := range imports {
		if al == "" {
			explicitBases[impPath[strings.LastIndex(impPath, "/")+1:]] = true
		}
	}
	// 1. Auto-add missing common stdlib imports
	for pkg, impPath := range stdlibPkgMap {
		if aliasedNames[pkg] || (explicitBases[pkg] && !hasImport(imports, impPath)) {
			continue
		}
		if _, exists := imports[impPath]; !exists && isPkgRefUsed(clean, pkg) {
			imports[impPath] = ""
		}
	}
	// 2. Auto-prune unused unaliased stdlib imports
	for impPath, al := range imports {
		if al != "" {
			continue // keep `_` and explicit aliases
		}
		firstSeg := strings.SplitN(impPath, "/", 2)[0]
		if strings.Contains(firstSeg, ".") {
			continue // keep external third-party modules
		}
		base := impPath
		if slash := strings.LastIndex(impPath, "/"); slash >= 0 {
			base = impPath[slash+1:]
		}
		if !isPkgRefUsed(clean, base) {
			delete(imports, impPath)
		}
	}
}

const builtinJSON = `
type _densJSON struct{}

var J _densJSON

func (_densJSON) obj(kv ...any) map[string]any {
	m := make(map[string]any, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		if k, ok := kv[i].(string); ok {
			m[k] = kv[i+1]
		}
	}
	return m
}

func (_densJSON) arr(items ...any) []any {
	return items
}

func (_densJSON) encode(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// _densJCache keeps the last parsed documents (small ring), so repeated J.* calls on the same
// request body (and on its J.sub parts) parse it once. Parsed values are only read, never mutated.
var _densJCache struct {
	sync.Mutex
	raw  [4]string
	doc  [4]any
	ok   [4]bool
	next int
}

func (_densJSON) parse(raw string) (any, bool) {
	c := &_densJCache
	c.Lock()
	defer c.Unlock()
	for i := range c.raw {
		if c.raw[i] == raw && raw != "" {
			return c.doc[i], c.ok[i]
		}
	}
	var doc any
	err := json.Unmarshal([]byte(raw), &doc)
	c.raw[c.next], c.doc[c.next], c.ok[c.next] = raw, doc, err == nil
	c.next = (c.next + 1) % len(c.raw)
	return doc, err == nil
}

// sub returns the JSON text of the value at dotPath ("" if absent), e.g. b := J.sub(ctx.Body, "article").
func (j _densJSON) sub(raw, dotPath string) string {
	v := j.path(raw, dotPath)
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (j _densJSON) path(raw, dotPath string) any {
	cur, ok := j.parse(raw)
	if !ok {
		return nil
	}
	if dotPath == "" {
		return cur
	}
	for _, seg := range strings.Split(dotPath, ".") {
		switch node := cur.(type) {
		case map[string]any:
			var ok bool
			cur, ok = node[seg]
			if !ok {
				return nil
			}
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil
			}
			cur = node[idx]
		default:
			return nil
		}
	}
	return cur
}

func (j _densJSON) has(raw, dotPath string) bool {
	return j.path(raw, dotPath) != nil
}

// present reports whether the key at dotPath exists, even when its value is JSON null.
func (j _densJSON) present(raw, dotPath string) bool {
	parent, last := "", dotPath
	if i := strings.LastIndex(dotPath, "."); i >= 0 {
		parent, last = dotPath[:i], dotPath[i+1:]
	}
	m, ok := j.path(raw, parent).(map[string]any)
	if !ok {
		return false
	}
	_, ok = m[last]
	return ok
}

// kind reports the JSON type at dotPath: "absent", "null", "string", "number", "bool", "object" or "array".
// J.str/J.int/J.float are lenient (J.str turns the number 5 into "5"); use kind to reject a wrong type:
// FAIL J.kind(in, "title") != "string" 422 "title: must be a string".
func (j _densJSON) kind(raw, dotPath string) string {
	if !j.present(raw, dotPath) {
		return "absent"
	}
	switch j.path(raw, dotPath).(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64, int:
		return "number"
	case bool:
		return "bool"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	}
	return "null"
}

// strs returns the string items of the JSON array at dotPath (empty, never nil, if absent or not an array).
func (j _densJSON) strs(raw, dotPath string, def ...[]string) []string {
	if len(def) > 0 && !j.present(raw, dotPath) {
		return def[0]
	}
	arr, ok := j.path(raw, dotPath).([]any)
	if !ok {
		return []string{} // encodes as [] (not null)
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// str returns the string at dotPath ("" if absent or null). With a default, an ABSENT key returns
// the default (a present null still gives ""): x.Bio = J.str(in, "bio", x.Bio) keeps x.Bio when "bio" is missing.
func (j _densJSON) str(raw, dotPath string, def ...string) string {
	if len(def) > 0 && !j.present(raw, dotPath) {
		return def[0]
	}
	v := j.path(raw, dotPath)
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func (j _densJSON) int(raw, dotPath string, def ...int) int {
	if len(def) > 0 && !j.present(raw, dotPath) {
		return def[0]
	}
	v := j.path(raw, dotPath)
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

func (j _densJSON) float(raw, dotPath string, def ...float64) float64 {
	if len(def) > 0 && !j.present(raw, dotPath) {
		return def[0]
	}
	v := j.path(raw, dotPath)
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}

func (j _densJSON) bool(raw, dotPath string, def ...bool) bool {
	if len(def) > 0 && !j.present(raw, dotPath) {
		return def[0]
	}
	if b, ok := j.path(raw, dotPath).(bool); ok {
		return b
	}
	return false
}
`

const builtinNET = `
type NetResp struct {
	Status    int
	Body      string
	LatencyMs int
}

type _densNET struct{}

var NET _densNET

func (_densNET) hdr(kv ...string) map[string]string {
	m := make(map[string]string, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i] != "" {
			m[kv[i]] = kv[i+1]
		}
	}
	return m
}

func (_densNET) do(method, url string, payload any, headers map[string]string, timeoutSec int) (NetResp, error) {
	t0 := time.Now()
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	var bodyReader io.Reader
	if payload != nil {
		switch p := payload.(type) {
		case string:
			bodyReader = bytes.NewReader([]byte(p))
		case []byte:
			bodyReader = bytes.NewReader(p)
		default:
			b, err := json.Marshal(p)
			if err != nil {
				return NetResp{LatencyMs: int(time.Since(t0).Milliseconds())}, err
			}
			bodyReader = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return NetResp{LatencyMs: int(time.Since(t0).Milliseconds())}, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{Timeout: time.Duration(timeoutSec) * time.Second}
	resp, err := client.Do(req)
	ms := int(time.Since(t0).Milliseconds())
	if err != nil {
		return NetResp{LatencyMs: ms}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	out := NetResp{Status: resp.StatusCode, Body: string(raw), LatencyMs: ms}
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	return out, nil
}

func (n _densNET) post(url string, payload any, headers map[string]string, timeoutSec int) (NetResp, error) {
	return n.do("POST", url, payload, headers, timeoutSec)
}

func (n _densNET) get(url string, headers map[string]string, timeoutSec int) (NetResp, error) {
	return n.do("GET", url, nil, headers, timeoutSec)
}
`

const builtinSH = `
type ShOut struct {
	Ok        bool
	Out       string
	TimedOut  bool
	LatencyMs int
}

type _densSH struct{}

var SH _densSH

func (_densSH) run(dir string, timeoutSec int, name string, args ...string) ShOut {
	t0 := time.Now()
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	to := ctx.Err() == context.DeadlineExceeded
	ms := int(time.Since(t0).Milliseconds())
	return ShOut{Ok: err == nil, Out: string(out), TimedOut: to, LatencyMs: ms}
}

func (_densSH) has(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
`

const builtinMONEY = `
type _densMONEY struct{}

var MONEY _densMONEY

func (_densMONEY) fromFloat(v float64) int64 {
	return int64(math.Round(v * 100.0))
}

func (_densMONEY) toFloat(cents int64) float64 {
	return float64(cents) / 100.0
}

func (_densMONEY) pct(cents int64, pct float64) int64 {
	return int64(math.Round(float64(cents) * pct / 100.0))
}

func (_densMONEY) format(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
`

const builtinEnterpriseHTTP = `
type ReqCtx struct {
	UserId   string
	Role     string
	TenantId string
	Method   string
	Path     string // raw escaped URL path (e.g. for AWS SigV4)
	RawQuery string // raw query string (e.g. for AWS SigV4)
	Params   map[string]string
	Query    map[string]string   // first value of each query parameter
	QueryAll map[string][]string // every value of each query parameter (?tags=a&tags=b)
	Form     map[string]string   // first value of each form field (urlencoded or multipart text fields; empty otherwise)
	FormAll  map[string][]string // every value of each form field
	Headers  map[string]string
	Out        map[string]string // response headers: ctx.Out["Allow"] = "GET" (ctx.Out[":status"] overrides status code)
	Body       string            // raw request body (empty on [stream] routes; use BodyReader instead)
	BodyReader io.Reader         // streaming request body (unread r.Body on [stream] routes)
	SSE        *SSE              // live SSE stream handle on [sse] routes; nil otherwise (methods are nil-safe)
}

// SSE streams Server-Sent Events on a route declared with [sse]. Call Send (or Comment) from the
// handler; each call writes one event and flushes it immediately. A nil *SSE (any route without
// [sse]) makes every method a safe no-op that returns an error, so calling ctx.SSE.Send on a plain
// route never panics.
type SSE struct {
	w       http.ResponseWriter
	f       http.Flusher
	done    <-chan struct{}
	started bool
}

// start sets SSE streaming response headers lazily on the first flushed event or comment so that
// auth rejections and pre-flush handler errors still use the standard JSON Content-Type.
func (s *SSE) start() {
	if s.started {
		return
	}
	s.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	s.w.Header().Set("Cache-Control", "no-cache")
	s.w.Header().Set("Connection", "keep-alive")
	s.w.Header().Set("X-Accel-Buffering", "no")
	s.started = true
}

// Started reports whether at least one event (or comment) has been flushed. Once true, the HTTP
// status is implicitly committed to 200 and can no longer change.
func (s *SSE) Started() bool {
	if s == nil {
		return false
	}
	return s.started
}

// Send writes one SSE event ("event: name\ndata: <json>\n\n") and flushes it immediately.
// event may be "" to omit the event name (CR/LF are stripped to prevent frame injection). data is JSON-encoded.
func (s *SSE) Send(event string, data any) error {
	if s == nil || s.w == nil {
		return errors.New("SSE: route is missing [sse]")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	s.start()
	if event != "" {
		safeEvent := strings.NewReplacer("\r", "", "\n", "").Replace(event)
		if safeEvent != "" {
			if _, err := fmt.Fprintf(s.w, "event: %s\n", safeEvent); err != nil {
				return err
			}
		}
	}
	for _, line := range strings.Split(string(b), "\n") {
		if _, err := fmt.Fprintf(s.w, "data: %s\n", line); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprint(s.w, "\n"); err != nil {
		return err
	}
	if s.f != nil {
		s.f.Flush()
	}
	return nil
}

// Comment writes an SSE comment frame (": text\n\n"), splitting multi-line input into ": <line>"
// lines, commonly used as a keep-alive ping that does not surface as an event to EventSource.
func (s *SSE) Comment(text string) error {
	if s == nil || s.w == nil {
		return errors.New("SSE: route is missing [sse]")
	}
	s.start()
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if _, err := fmt.Fprintf(s.w, ": %s\n", line); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprint(s.w, "\n"); err != nil {
		return err
	}
	if s.f != nil {
		s.f.Flush()
	}
	return nil
}

// Done returns a channel closed when the client disconnects (request context cancelled). A nil
// *SSE returns a nil channel, which blocks forever in a select -- the same behavior as an unused
// channel, so it is safe to range over Done() on a route without [sse].
func (s *SSE) Done() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.done
}

func _setOutHeaders(w http.ResponseWriter, h map[string]string) {
	for k, v := range h {
		if k == ":status" {
			continue
		}
		if strings.HasPrefix(k, "x-") {
			w.Header()[k] = []string{v}
		} else {
			w.Header().Set(k, v)
		}
	}
}

type HTTPError struct {
	Code int
	Msg  string
}

func (e HTTPError) Error() string { return e.Msg }

func HTTPErr(code int, msg string) error {
	return HTTPError{Code: code, Msg: msg}
}

func _httpErrStatus(err error) int {
	var he HTTPError
	if errors.As(err, &he) && he.Code >= 400 && he.Code < 600 {
		return he.Code
	}
	return http.StatusBadRequest
}

type _densAUTH struct{}

var AUTH _densAUTH
var _densAuthSecret = "dens-dev-secret-change-me"

func (_densAUTH) setSecret(s string) {
	if strings.TrimSpace(s) != "" {
		_densAuthSecret = s
	}
}

func (_densAUTH) sign(userId, role, tenantId, secret string) string {
	return AUTH.signTTL(userId, role, tenantId, 0, secret)
}

// signTTL is like sign but adds an "exp" claim when ttlSeconds > 0, checked by verify. A token
// made with ttlSeconds <= 0 never expires, same as plain sign() (kept for existing callers).
func (_densAUTH) signTTL(userId, role, tenantId string, ttlSeconds int, secret string) string {
	if secret == "" {
		secret = _densAuthSecret
	}
	claims := map[string]string{"u": userId, "r": role, "t": tenantId}
	if ttlSeconds > 0 {
		claims["exp"] = strconv.FormatInt(time.Now().Add(time.Duration(ttlSeconds)*time.Second).Unix(), 10)
	}
	payload, _ := json.Marshal(claims)
	p64 := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(p64))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return p64 + "." + sig
}

func (_densAUTH) verify(token, secret string) (ReqCtx, error) {
	if secret == "" {
		secret = _densAuthSecret
	}
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 {
		return ReqCtx{}, HTTPErr(401, "invalid token format")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	exp := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(exp)) {
		return ReqCtx{}, HTTPErr(401, "invalid token signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ReqCtx{}, HTTPErr(401, "invalid token payload")
	}
	var claims map[string]string
	if err := json.Unmarshal(raw, &claims); err != nil {
		return ReqCtx{}, HTTPErr(401, "corrupt token claims")
	}
	if expStr, ok := claims["exp"]; ok && expStr != "" {
		expUnix, perr := strconv.ParseInt(expStr, 10, 64)
		if perr != nil {
			return ReqCtx{}, HTTPErr(401, "invalid token expiry")
		}
		if time.Now().Unix() >= expUnix {
			return ReqCtx{}, HTTPErr(401, "token expired")
		}
	}
	return ReqCtx{UserId: claims["u"], Role: claims["r"], TenantId: claims["t"]}, nil
}

// _densAuthSchemes lists the accepted Authorization schemes ("Bearer <tok>", "Token <tok>"); change with AUTH.setSchemes.
var _densAuthSchemes = []string{"Bearer", "Token"}

func (_densAUTH) setSchemes(s ...string) {
	if len(s) > 0 {
		_densAuthSchemes = s
	}
}

var AuthResolver func(r *http.Request) (ReqCtx, error) = func(r *http.Request) (ReqCtx, error) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	for _, sc := range _densAuthSchemes {
		if strings.HasPrefix(auth, sc+" ") {
			ctx, err := AUTH.verify(strings.TrimSpace(auth[len(sc)+1:]), _densAuthSecret)
			if err == nil && AuthCheck != nil {
				err = AuthCheck(ctx)
			}
			return ctx, err
		}
	}
	return ReqCtx{}, HTTPErr(401, "missing token")
}

// AuthCheck, if set, runs after a valid token (e.g. reject tokens of users that no longer exist).
var AuthCheck func(ctx ReqCtx) error

// HTTPErrorBody builds the JSON body of every HTTP error response (auth, validation, handler errors).
// Override it to match an API's error format, e.g. in F init(){ HTTPErrorBody = myErrorBody }.
var HTTPErrorBody func(status int, msg string) any = func(status int, msg string) any {
	return map[string]string{"error": msg}
}

// HTTPErrorBodyCtx, if set, replaces HTTPErrorBody on routes that take a ReqCtx. It runs before the
// response headers are written, so it may set ctx.Out entries (e.g. an x-amz-request-id echoed in the body).
var HTTPErrorBodyCtx func(ctx ReqCtx, status int, msg string) any

func _errBody(ctx ReqCtx, status int, msg string) any {
	if HTTPErrorBodyCtx != nil {
		return HTTPErrorBodyCtx(ctx, status, msg)
	}
	return HTTPErrorBody(status, msg)
}

var AuditHook func(ctx ReqCtx, action, method, path string, status int, errMsg string) = func(ctx ReqCtx, action, method, path string, status int, errMsg string) {
	b, _ := json.Marshal(map[string]any{"audit": action, "user": ctx.UserId, "role": ctx.Role, "tenant": ctx.TenantId, "method": method, "path": path, "status": status, "error": errMsg})
	fmt.Println(string(b))
}

func _roleAllowed(role string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == "*" { // any authenticated caller, whatever its role (also an empty role)
			return true
		}
		if strings.EqualFold(a, role) {
			return true
		}
	}
	return false
}
`
