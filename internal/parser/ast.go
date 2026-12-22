package parser

type ImportDecl struct {
	Alias string `json:"alias,omitempty"`
	Path  string `json:"path"`
}

type RawGoDecl struct {
	Code      string `json:"code"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	RawBlock  string `json:"raw_block"`
}

type VarDecl struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Init    string `json:"init,omitempty"`
	Line    int    `json:"line"`
	RawLine string `json:"raw_line"`
}

type StoreDecl struct {
	TypeName   string `json:"type_name"`
	DBVar      string `json:"db_var"`
	TableName  string `json:"table_name"`
	Dialect    string `json:"dialect,omitempty"` // "sqlite" (default) or "postgres"
	Line       int    `json:"line"`
	SourceFile string `json:"source_file,omitempty"`
	RawLine    string `json:"raw_line"`
}

// QueryDecl is a typed SQL query: QUERY name(p:t,...)->[]T in dbVar "SELECT ... :p ..."
// The selected columns fill T's fields in declaration order; `:p` placeholders bind parameters by name.
type QueryDecl struct {
	Name       string      `json:"name"`
	Params     []ParamDecl `json:"params,omitempty"`
	Return     string      `json:"return"` // "[]T", "T" or a scalar type (i, s, f, b, i64)
	DBVar      string      `json:"db_var"`
	Dialect    string      `json:"dialect,omitempty"` // "sqlite" (default, also MySQL '?') or "postgres" ('$1')
	SQL        string      `json:"sql"`
	Line       int         `json:"line"`
	SourceFile string      `json:"source_file,omitempty"`
	RawLine    string      `json:"raw_line"`
}

type CronDecl struct {
	Schedule   string `json:"schedule"` // e.g. "every 1m" or "0 2 * * *"
	Handler    string `json:"handler"`
	Line       int    `json:"line"`
	SourceFile string `json:"source_file,omitempty"`
	RawLine    string `json:"raw_line"`
}

// File is the root AST for a .dens source file (or merged multi-file project).
type File struct {
	FileName     string       `json:"file_name"`
	Module       string       `json:"module"`
	Imports      []ImportDecl `json:"imports,omitempty"`
	Vars         []*VarDecl   `json:"vars,omitempty"`
	Stores       []*StoreDecl `json:"stores,omitempty"`
	Queries      []*QueryDecl `json:"queries,omitempty"`
	Crons        []*CronDecl  `json:"crons,omitempty"`
	RawGo        []*RawGoDecl `json:"raw_go,omitempty"`
	App          *AppDecl     `json:"app,omitempty"`
	Types        []*TypeDecl  `json:"types,omitempty"`
	FSMs         []*FSMDecl   `json:"fsms,omitempty"`
	Funcs        []*FuncDecl  `json:"funcs,omitempty"`
	HTTPRtes     []*HTTPDecl  `json:"http_routes,omitempty"`
	HTTPDefaults string       `json:"http_defaults,omitempty"` // `HTTP * [lock]`: options applied to every route
	CRUDs        []*CRUDDecl  `json:"cruds,omitempty"`
	Routes       []*RouteDecl `json:"routes,omitempty"`
	Widgets      []*WidgetDcl `json:"widgets,omitempty"`
	Tests        []*TestDecl  `json:"tests,omitempty"`
	Verifies     []VerifyLine `json:"verifies,omitempty"`
	Source       string       `json:"-"`
}

type TypeDecl struct {
	Name       string      `json:"name"`
	Fields     []FieldDecl `json:"fields"`
	ErrCode    string      `json:"err_code,omitempty"` // optional prefix for Validate() errors, e.g. VALIDATION -> "VALIDATION: ..."
	Line       int         `json:"line"`
	SourceFile string      `json:"source_file,omitempty"`
	RawLine    string      `json:"raw_line"`
}

type FieldDecl struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Constraint string   `json:"constraint,omitempty"` // e.g. >0, 18..120, email, len>2
	EnumValues []string `json:"enum_values,omitempty"`
}

type FSMDecl struct {
	Name        string              `json:"name"`
	ErrCode     string              `json:"err_code,omitempty"` // optional prefix for CanTransition() errors, e.g. CONFLICT -> "CONFLICT: ..."
	States      []string            `json:"states"`
	Transitions map[string][]string `json:"transitions"`
	Line        int                 `json:"line"`
	SourceFile  string              `json:"source_file,omitempty"`
	RawLine     string              `json:"raw_line"`
}

type ParamDecl struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type FuncDecl struct {
	Name       string      `json:"name"`
	Params     []ParamDecl `json:"params"`
	Return     string      `json:"return"` // empty for void, "?T" for (T, error)
	Effects    []string    `json:"effects,omitempty"`
	MemoTTL    string      `json:"memo_ttl,omitempty"` // e.g. "5m"
	Body       []StmtLine  `json:"body"`
	StartLine  int         `json:"start_line"`
	EndLine    int         `json:"end_line"`
	SourceFile string      `json:"source_file,omitempty"`
	RawBlock   string      `json:"raw_block"`
}

type StmtLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// HTTPDecl is a Dens Core super-operator for native Go HTTP endpoints:
// HTTP P /orders createOrder [auth=Admin,Accountant] [audit=ORDER_CREATE]
// HTTP G / serveUI as text/html
type HTTPDecl struct {
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Handler     string   `json:"handler"`
	ContentType string   `json:"content_type,omitempty"`
	AuthRoles   []string `json:"auth_roles,omitempty"`
	AuditAction string   `json:"audit_action,omitempty"`
	Status      int      `json:"status,omitempty"` // [status=201]: success status code (204 = no body)
	Lock        bool     `json:"lock,omitempty"`   // [lock]: serialize access to module VARs (GET=read lock, others=write lock)
	Stream      bool     `json:"stream,omitempty"` // [stream]: leave request body unread in ctx.BodyReader (io.Reader) instead of buffering ctx.Body
	SSE         bool     `json:"sse,omitempty"`    // [sse]: Server-Sent Events route; ctx.SSE is set, response is streamed instead of JSON-encoded
	Line        int      `json:"line"`
	SourceFile  string   `json:"source_file,omitempty"`
	RawLine     string   `json:"raw_line"`
}

type TestDecl struct {
	Name       string     `json:"name"`
	Cases      []StmtLine `json:"cases"`
	StartLine  int        `json:"start_line"`
	EndLine    int        `json:"end_line"`
	SourceFile string     `json:"source_file,omitempty"`
	RawBlock   string     `json:"raw_block"`
}

// --- Web Application Server Macro-Constructs (dens serve) ---

type AppDecl struct {
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle,omitempty"`
	Theme    string   `json:"theme,omitempty"`
	Accent   string   `json:"accent,omitempty"`
	AllowNet []string `json:"allow_net,omitempty"`
	Line     int      `json:"line"`
}

type CRUDDecl struct {
	Path      string   `json:"path"`
	TypeName  string   `json:"type_name"`
	ReadRole  []string `json:"read_role"`
	WriteRole []string `json:"write_role"`
	ViewSpec  string   `json:"view_spec"` // table | kanban:field | cards | kanban:field+table
	Line      int      `json:"line"`
	RawLine   string   `json:"raw_line"`
}

type RouteDecl struct {
	Method    string      `json:"method"`
	Path      string      `json:"path"`
	Roles     []string    `json:"roles"`
	ToolTitle string      `json:"tool_title,omitempty"`
	InFields  []FieldDecl `json:"in_fields,omitempty"`
	TargetFn  string      `json:"target_fn,omitempty"`
	InlineJS  string      `json:"inline_js,omitempty"`
	StartLine int         `json:"start_line"`
	EndLine   int         `json:"end_line"`
	RawBlock  string      `json:"raw_block"`
}

type WidgetDcl struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Method string `json:"method,omitempty"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line"`
}

type VerifyLine struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Role     string `json:"role"`
	Body     string `json:"body"`
	ExpCode  int    `json:"exp_code"`
	ExpMatch string `json:"exp_match,omitempty"`
	Raw      string `json:"raw"`
	Line     int    `json:"line"`
}
