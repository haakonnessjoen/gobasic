package parser

// Node is the base interface for all AST nodes.
type Node interface {
	nodeType() string
}

// Statement is an executable BASIC statement.
type Statement interface {
	Node
	statementNode()
}

// Expression produces a value.
type Expression interface {
	Node
	expressionNode()
}

// Program is the root AST node — a list of numbered lines.
type Program struct {
	Lines []*Line
}

func (p *Program) nodeType() string { return "Program" }

// Line is a single numbered BASIC line.
type Line struct {
	Number    int
	Statement Statement
}

func (l *Line) nodeType() string { return "Line" }

// PrintItem is one element in a PRINT statement's output list.
type PrintItem struct {
	Expr      Expression // the value to print
	Separator string     // "" = end, ";" = compact, "," = zone
}

// PrintStatement: PRINT [item [{;|,} item]...] [{;|,}]
type PrintStatement struct {
	Items []PrintItem
}

func (s *PrintStatement) nodeType() string  { return "Print" }
func (s *PrintStatement) statementNode()    {}

// GotoStatement: GOTO linenumber
type GotoStatement struct {
	Target int
}

func (s *GotoStatement) nodeType() string  { return "Goto" }
func (s *GotoStatement) statementNode()    {}

// LetStatement: LET var = expr (or implicit: var = expr)
type LetStatement struct {
	Variable string
	Value    Expression
}

func (s *LetStatement) nodeType() string  { return "Let" }
func (s *LetStatement) statementNode()    {}

// StringLiteral: "hello world"
type StringLiteral struct {
	Value string
}

func (e *StringLiteral) nodeType() string   { return "String" }
func (e *StringLiteral) expressionNode()    {}

// NumberLiteral: 42 or 3.14
type NumberLiteral struct {
	Value float64
}

func (e *NumberLiteral) nodeType() string   { return "Number" }
func (e *NumberLiteral) expressionNode()    {}

// BinaryExpression: left op right
type BinaryExpression struct {
	Left     Expression
	Operator string
	Right    Expression
}
func (e *BinaryExpression) nodeType() string   { return "BinaryExpr" }
func (e *BinaryExpression) expressionNode()    {}

// UnaryExpression: op expr (e.g., -X, NOT X)
type UnaryExpression struct {
	Operator string
	Operand  Expression
}
func (e *UnaryExpression) nodeType() string   { return "UnaryExpr" }
func (e *UnaryExpression) expressionNode()    {}

// VariableExpression: references a variable by name
type VariableExpression struct {
	Name string
}
func (e *VariableExpression) nodeType() string   { return "Variable" }
func (e *VariableExpression) expressionNode()    {}

// IfStatement: IF condition THEN consequent [ELSE alternative]
type IfStatement struct {
	Condition   Expression
	Consequent  Statement
	Alternative Statement // nil if no ELSE
}

func (s *IfStatement) nodeType() string  { return "If" }
func (s *IfStatement) statementNode()    {}

// InputStatement: INPUT ["prompt";] var1 [, var2, ...]
type InputStatement struct {
	Prompt    string   // optional prompt string, empty if none
	Variables []string // one or more variables to read into
}

func (s *InputStatement) nodeType() string  { return "Input" }
func (s *InputStatement) statementNode()    {}

// ForStatement: FOR var = start TO end [STEP step]
type ForStatement struct {
	Variable string
	Start    Expression
	End      Expression
	Step     Expression // nil means STEP 1
}

func (s *ForStatement) nodeType() string  { return "For" }
func (s *ForStatement) statementNode()    {}

// NextStatement: NEXT [var]
type NextStatement struct {
	Variable string // empty string means next innermost loop
}

func (s *NextStatement) nodeType() string  { return "Next" }
func (s *NextStatement) statementNode()    {}

// GosubStatement: GOSUB linenum
type GosubStatement struct {
	Target int
}

func (s *GosubStatement) nodeType() string  { return "Gosub" }
func (s *GosubStatement) statementNode()    {}

// ReturnStatement: RETURN
type ReturnStatement struct{}

func (s *ReturnStatement) nodeType() string  { return "Return" }
func (s *ReturnStatement) statementNode()    {}

// EndStatement: END
type EndStatement struct{}

func (s *EndStatement) nodeType() string  { return "End" }
func (s *EndStatement) statementNode()    {}

// RemStatement: REM (comment — no-op)
type RemStatement struct{}

func (s *RemStatement) nodeType() string { return "Rem" }
func (s *RemStatement) statementNode()   {}

// ReadTarget is a variable or array element to read into.
type ReadTarget struct {
	Name    string       // variable name
	Indices []Expression // nil for simple variables, non-nil for array elements
}

// ReadStatement: READ var1, var2, A$(I), ...
type ReadStatement struct {
	Targets []ReadTarget
}

func (s *ReadStatement) nodeType() string { return "Read" }
func (s *ReadStatement) statementNode()   {}

// DataStatement: DATA val1, val2, ...
type DataStatement struct {
	Values []Expression
}

func (s *DataStatement) nodeType() string { return "Data" }
func (s *DataStatement) statementNode()   {}

// RestoreStatement: RESTORE
type RestoreStatement struct{}

func (s *RestoreStatement) nodeType() string { return "Restore" }
func (s *RestoreStatement) statementNode()   {}

// DimStatement: DIM A(10), B(3,4)
type DimStatement struct {
	Arrays []ArrayDecl
}
func (s *DimStatement) nodeType() string { return "Dim" }
func (s *DimStatement) statementNode()   {}

type ArrayDecl struct {
	Name       string
	Dimensions []Expression
}

// ArrayAccessExpression: A(I) or M(I,J) — also used for function calls
type ArrayAccessExpression struct {
	Name    string
	Indices []Expression
}
func (e *ArrayAccessExpression) nodeType() string { return "ArrayAccess" }
func (e *ArrayAccessExpression) expressionNode()  {}

// ArrayAssignStatement: A(I) = expr
type ArrayAssignStatement struct {
	Name    string
	Indices []Expression
	Value   Expression
}
func (s *ArrayAssignStatement) nodeType() string { return "ArrayAssign" }
func (s *ArrayAssignStatement) statementNode()   {}

// OnGotoStatement: ON expr GOTO line1, line2, ...
type OnGotoStatement struct {
	Expr    Expression
	Targets []int
}
func (s *OnGotoStatement) nodeType() string { return "OnGoto" }
func (s *OnGotoStatement) statementNode()   {}

// OnGosubStatement: ON expr GOSUB line1, line2, ...
type OnGosubStatement struct {
	Expr    Expression
	Targets []int
}
func (s *OnGosubStatement) nodeType() string { return "OnGosub" }
func (s *OnGosubStatement) statementNode()   {}

// WhileStatement: WHILE condition
type WhileStatement struct {
	Condition Expression
}
func (s *WhileStatement) nodeType() string { return "While" }
func (s *WhileStatement) statementNode()   {}

// WendStatement: WEND
type WendStatement struct{}
func (s *WendStatement) nodeType() string { return "Wend" }
func (s *WendStatement) statementNode()   {}

// DefFnStatement: DEF FNname(params) = expression
type DefFnStatement struct {
	Name   string     // e.g., "FNSQUARE"
	Params []string   // parameter names
	Body   Expression // single expression
}
func (s *DefFnStatement) nodeType() string { return "DefFn" }
func (s *DefFnStatement) statementNode()   {}

// ClsStatement: CLS (clear screen)
type ClsStatement struct{}
func (s *ClsStatement) nodeType() string { return "Cls" }
func (s *ClsStatement) statementNode()   {}

// ClearStatement: CLEAR [string-space [, stack-space]]
// Arguments are accepted but ignored (no manual memory management needed).
type ClearStatement struct{}
func (s *ClearStatement) nodeType() string { return "Clear" }
func (s *ClearStatement) statementNode()   {}

// CompoundStatement: stmt : stmt : stmt (colon-separated statements on one line)
type CompoundStatement struct {
	Statements []Statement
}
func (s *CompoundStatement) nodeType() string { return "Compound" }
func (s *CompoundStatement) statementNode()   {}

// StopStatement: STOP (halt with message)
type StopStatement struct{}
func (s *StopStatement) nodeType() string { return "Stop" }
func (s *StopStatement) statementNode()   {}

// ErrorStatement: ERROR n — trigger a runtime error with code n
type ErrorStatement struct {
	Code Expression
}
func (s *ErrorStatement) nodeType() string { return "Error" }
func (s *ErrorStatement) statementNode()   {}

// MidAssignStatement: MID$(var$, start, len) = expr
type MidAssignStatement struct {
	Variable string
	Start    Expression
	Length   Expression // nil if not specified
	Value    Expression
}
func (s *MidAssignStatement) nodeType() string { return "MidAssign" }
func (s *MidAssignStatement) statementNode()   {}

// SwapStatement: SWAP var1, var2
type SwapStatement struct {
	Var1 string
	Var2 string
}
func (s *SwapStatement) nodeType() string { return "Swap" }
func (s *SwapStatement) statementNode()   {}

// LineInputStatement: LINE INPUT ["prompt";] var$
type LineInputStatement struct {
	Prompt   string
	Variable string
}
func (s *LineInputStatement) nodeType() string { return "LineInput" }
func (s *LineInputStatement) statementNode()   {}

// RandomizeStatement: RANDOMIZE [seed]
type RandomizeStatement struct {
	Seed Expression // nil = use fixed default seed
}
func (s *RandomizeStatement) nodeType() string { return "Randomize" }
func (s *RandomizeStatement) statementNode()   {}

// OnErrorGotoStatement: ON ERROR GOTO linenum (0 = disable)
type OnErrorGotoStatement struct {
	Target int
}
func (s *OnErrorGotoStatement) nodeType() string { return "OnErrorGoto" }
func (s *OnErrorGotoStatement) statementNode()   {}

// ResumeStatement: RESUME [NEXT | linenum]
type ResumeStatement struct {
	Next   bool // RESUME NEXT
	Target int  // RESUME linenum (0 = retry current)
}
func (s *ResumeStatement) nodeType() string { return "Resume" }
func (s *ResumeStatement) statementNode()   {}

// PrintUsingStatement: PRINT USING format$; expr1; expr2; ...
type PrintUsingStatement struct {
	Format            Expression
	Items             []Expression
	TrailingSemicolon bool
}
func (s *PrintUsingStatement) nodeType() string { return "PrintUsing" }
func (s *PrintUsingStatement) statementNode()   {}

// ChainStatement: CHAIN "filename" [, linenum]
type ChainStatement struct {
	Filename Expression
	LineNum  Expression // nil = start from beginning
}
func (s *ChainStatement) nodeType() string { return "Chain" }
func (s *ChainStatement) statementNode()   {}

// CommonStatement: COMMON var1, var2, var3$
type CommonStatement struct {
	Variables []string
}
func (s *CommonStatement) nodeType() string { return "Common" }
func (s *CommonStatement) statementNode()   {}

// WriteStatement: WRITE expr, expr, ... (comma-delimited output, strings quoted)
type WriteStatement struct {
	Items []Expression
}
func (s *WriteStatement) nodeType() string { return "Write" }
func (s *WriteStatement) statementNode()   {}

// WriteFileStatement: WRITE #n, expr, expr, ...
type WriteFileStatement struct {
	FileNum Expression
	Items   []Expression
}
func (s *WriteFileStatement) nodeType() string { return "WriteFile" }
func (s *WriteFileStatement) statementNode()   {}

// OpenStatement: OPEN filename FOR mode AS #n
type OpenStatement struct {
	Filename Expression
	Mode     string // "INPUT", "OUTPUT", "APPEND"
	FileNum  Expression
}
func (s *OpenStatement) nodeType() string { return "Open" }
func (s *OpenStatement) statementNode()   {}

// CloseStatement: CLOSE #n [, #n ...]
type CloseStatement struct {
	FileNums []Expression
}
func (s *CloseStatement) nodeType() string { return "Close" }
func (s *CloseStatement) statementNode()   {}
