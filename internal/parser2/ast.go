package parser2

// Module represents one or more parsed .dens files belonging to the same Dens module.
type Module struct {
	Name            string
	DefaultHTTPLock bool // true when `HTTP * [lock]` is declared
	AllowRaces      bool // true when `--allow-races` downgrades E016 data-race errors to warnings
	Types           []*TypeDecl
	FSMs            []*FSMDecl
	Stores          []*StoreDecl
	Routes          []*HTTPRoute
	Vars            []*VarDecl
	Consts          []*VarDecl
	Funcs           []*FuncDecl
	Tests           []*TestDecl
	Sources         map[string][]string // file -> source lines for Nim-style snippets
}

type TestDecl struct {
	Name string
	Body []Stmt
	Span Span
}

type FieldDecl struct {
	Name string
	Type string
	Span Span
}

type TypeDecl struct {
	Name   string
	Fields []FieldDecl
	Span   Span
}

type FSMDecl struct {
	Name   string
	States []string
	Span   Span
}

type StoreDecl struct {
	TypeName  string
	DBVar     string
	TableName string
	Dialect   string
	Span      Span
}

type HTTPRoute struct {
	Method  string
	Path    string
	Handler string
	Locked  bool // true when `[lock]` is present on the route
	Span    Span
}

type VarDecl struct {
	Name string
	Type string
	Init Expr
	Span Span
}

type ParamDecl struct {
	Name string
	Type string
	Span Span
}

type FuncDecl struct {
	Name        string
	Params      []ParamDecl
	Return      string // e.g. "", "s", "?Todo", "?any", "[]Todo"
	ReturnIsFSM bool   // true when Return (without ?) is a declared FSM string enum
	Body        []Stmt
	Span        Span
}

// --- Statements ---

type Stmt interface {
	stmtNode()
	GetSpan() Span
}

type FailStmt struct {
	Cond   Expr
	Status int  // optional HTTP status code (0 if omitted)
	Msg    Expr // string literal or constructed expr after =>
	Span   Span
}

type ReturnStmt struct {
	Cond              Expr   // non-nil for `R cond => val`
	Value             Expr   // primary return value (may be nil for bare `R`)
	Values            []Expr // extra tuple return values for `R a, b`
	IsDirectErrReturn bool   // true when Value is a call to a `?T` function whose (T, error) is returned directly
	Span              Span
}

type AssignStmt struct {
	Op            TokKind // TokDefine (:=), TokEq (=), TokPlusEq (+=), TokMinusEq (-=)
	Left          []Expr
	Right         []Expr
	IsSliceAppend bool // set by checker when Op == TokPlusEq and LHS has inferred slice type []T
	Span          Span
}

type BlockStmt struct {
	Kind      string // "", "tx", "if", "for", "switch", "par", "retry", "timeout", "spawn"
	DBVar     string // for `TX in db`
	InMemory  bool   // true for `TX { ... }` without SQL DB
	Arg       Expr   // retry count `retry(3)` or timeout duration `timeout(500)`
	HeaderRaw string // raw Go header between `if`/`for`/`switch` and `{`
	Cond      Expr   // optional header expr
	Stmts     []Stmt
	ElseStmts []Stmt
	Span      Span
}

type ExprStmt struct {
	Prefix string // "", "defer", or "go"
	Expr   Expr
	Span   Span
}

type RawStmt struct {
	Code string
	Span Span
}

type CaseStmt struct {
	IsDefault bool
	Exprs     []Expr
	Span      Span
}

type IncDecStmt struct {
	X    Expr
	Op   TokKind // TokPlusPlus or TokMinusMin
	Span Span
}

func (*FailStmt) stmtNode()   {}
func (*ReturnStmt) stmtNode() {}
func (*AssignStmt) stmtNode() {}
func (*BlockStmt) stmtNode()  {}
func (*ExprStmt) stmtNode()   {}
func (*RawStmt) stmtNode()    {}
func (*CaseStmt) stmtNode()   {}
func (*IncDecStmt) stmtNode() {}

func (s *FailStmt) GetSpan() Span   { return s.Span }
func (s *ReturnStmt) GetSpan() Span { return s.Span }
func (s *AssignStmt) GetSpan() Span { return s.Span }
func (s *BlockStmt) GetSpan() Span  { return s.Span }
func (s *ExprStmt) GetSpan() Span   { return s.Span }
func (s *RawStmt) GetSpan() Span    { return s.Span }
func (s *CaseStmt) GetSpan() Span   { return s.Span }
func (s *IncDecStmt) GetSpan() Span { return s.Span }

// --- Expressions ---

type Expr interface {
	exprNode()
	GetSpan() Span
}

type IdentExpr struct {
	Name string
	Span Span
}

type LitExpr struct {
	Kind TokKind
	Val  string
	Span Span
}

type UnaryExpr struct {
	Op   TokKind
	X    Expr
	Span Span
}

type BinaryExpr struct {
	Op    TokKind
	Left  Expr
	Right Expr
	Span  Span
}

type CoalesceExpr struct {
	Left        Expr
	Right       Expr
	LeftType    string // inferred by checker for numeric/slice/pointer ??
	LeftCanFail bool   // true when Left is a (T, error) call
	Span        Span
}

type BangExpr struct {
	X    Expr
	Span Span
}

type FieldExpr struct {
	X     Expr // nil for implicit pipeline item `.field`
	Field string
	Span  Span
}

type CallExpr struct {
	Fun  Expr
	Args []Expr
	Span Span
}

type IndexExpr struct {
	X       Expr
	Index   Expr
	High    Expr // non-nil for slice `a[i:j]`
	IsSlice bool // true for `a[:]`, `a[i:]`, `a[:j]`, `a[i:j]`
	Span    Span
}

type CompLitElem struct {
	Key Expr // nil for unkeyed elements
	Val Expr
}

type CompLitExpr struct {
	TypeName string
	Elems    []CompLitElem
	Span     Span
}

type PipeStage struct {
	Op       string // "?", "@", "fold", "first", "last", "sum", "count", "sort", "take", "rev", "uniq", "join"
	Args     []Expr
	ProjType string // inferred element type after `@(...)` (e.g. "string", "int", "Todo")
	SortDesc bool   // true for `| sort(.field desc)`
	Span     Span
}

type MatchArm struct {
	Cond Expr // nil for wildcard `_`
	Val  Expr
	Span Span
}

type MatchExpr struct {
	Arms    []MatchArm
	ValType string // inferred result type from arm values
	Span    Span
}

type CatchExpr struct {
	X          Expr
	ErrVar     string
	Handler    Expr
	HandlerRaw string
	Span       Span
}

type LambdaExpr struct {
	Params []string
	Body   Expr
	Span   Span
}

type PipeExpr struct {
	Source   Expr
	Stages   []PipeStage
	ElemType string // set by checker from inferred source slice type []T
	Span     Span
}

func (*IdentExpr) exprNode()    {}
func (*LitExpr) exprNode()      {}
func (*UnaryExpr) exprNode()    {}
func (*BinaryExpr) exprNode()   {}
func (*CoalesceExpr) exprNode() {}
func (*BangExpr) exprNode()     {}
func (*FieldExpr) exprNode()    {}
func (*CallExpr) exprNode()     {}
func (*IndexExpr) exprNode()    {}

type FuncLitExpr struct {
	Sig  string // e.g. "func(a *Article) bool"
	Body []Stmt
	Span Span
}

type TypeAssertExpr struct {
	X        Expr
	TypeText string // e.g. "(string)" or "([]any)"
	Span     Span
}

func (*CompLitExpr) exprNode()    {}
func (*PipeExpr) exprNode()       {}
func (*MatchExpr) exprNode()      {}
func (*CatchExpr) exprNode()      {}
func (*LambdaExpr) exprNode()     {}
func (*FuncLitExpr) exprNode()    {}
func (*TypeAssertExpr) exprNode() {}

func (e *IdentExpr) GetSpan() Span      { return e.Span }
func (e *LitExpr) GetSpan() Span        { return e.Span }
func (e *UnaryExpr) GetSpan() Span      { return e.Span }
func (e *BinaryExpr) GetSpan() Span     { return e.Span }
func (e *CoalesceExpr) GetSpan() Span   { return e.Span }
func (e *BangExpr) GetSpan() Span       { return e.Span }
func (e *FieldExpr) GetSpan() Span      { return e.Span }
func (e *CallExpr) GetSpan() Span       { return e.Span }
func (e *IndexExpr) GetSpan() Span      { return e.Span }
func (e *CompLitExpr) GetSpan() Span    { return e.Span }
func (e *PipeExpr) GetSpan() Span       { return e.Span }
func (e *MatchExpr) GetSpan() Span      { return e.Span }
func (e *CatchExpr) GetSpan() Span      { return e.Span }
func (e *LambdaExpr) GetSpan() Span     { return e.Span }
func (e *FuncLitExpr) GetSpan() Span    { return e.Span }
func (e *TypeAssertExpr) GetSpan() Span { return e.Span }
