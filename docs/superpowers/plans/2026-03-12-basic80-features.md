# BASIC-80 Feature Expansion Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add arithmetic expressions, variables (LET), string variables ($), IF...THEN...ELSE, INPUT, FOR...NEXT, and GOSUB...RETURN to the gobasic BASIC-80 interpreter.

**Architecture:** Each feature extends 4 layers: lexer tokens → parser grammar (goyacc .y file) → AST nodes → interpreter evaluation. A new `Value` type replaces raw strings as the interpreter's internal representation, supporting both numeric and string values. Expression evaluation uses yacc operator precedence declarations.

**Tech Stack:** Go 1.25, goyacc (golang.org/x/tools/cmd/goyacc), hand-written lexer

**Build command:** `make generate && go test ./...` (always run after grammar changes)

**Key dependency order:** Task 1 (arithmetic/value) → Task 2 (variables) → Tasks 3-7 (all depend on variables/expressions)

---

## Chunk 1: Foundation — Value Type, Operators, and Arithmetic Expressions

### Task 1: Operators in Lexer + Value Type + Arithmetic Expressions

This task lays the foundation everything else needs: single-char operator tokens, multi-char comparison operators, a proper Value type, and arithmetic expression parsing/evaluation.

**Files:**
- Modify: `lexer/lexer.go` — add operator scanning
- Modify: `lexer/lexer_test.go` — test operators
- Create: `interpreter/value.go` — Value type (string or number)
- Modify: `parser/ast.go` — add BinaryExpression, UnaryExpression, ParenExpression
- Modify: `parser/parser.y` — add operator tokens, precedence declarations, expression rules
- Modify: `interpreter/interpreter.go` — use Value type, evaluate arithmetic
- Modify: `interpreter/interpreter_test.go` — arithmetic tests

#### Lexer: Operator scanning

- [ ] **Step 1: Write lexer operator tests**

Add to `lexer/lexer_test.go`:

```go
func TestLexOperators(t *testing.T) {
	l := New("+ - * / ( ) = < > <= >= <>")
	expected := []struct {
		wantType int
		wantLit  string
	}{
		{int('+'), "+"},
		{int('-'), "-"},
		{int('*'), "*"},
		{int('/'), "/"},
		{int('('), "("},
		{int(')'), ")"},
		{int('='), "="},
		{int('<'), "<"},
		{int('>'), ">"},
		{8, "<="}, // LTEQ
		{9, ">="}, // GTEQ
		{10, "<>"}, // NOTEQ
	}
	// Add LTEQ, GTEQ, NOTEQ to testTokenTypes
	tt := make(map[string]int)
	for k, v := range testTokenTypes {
		tt[k] = v
	}
	tt["LTEQ"] = 8
	tt["GTEQ"] = 9
	tt["NOTEQ"] = 10

	for i, exp := range expected {
		tok, lit := l.NextToken(tt)
		if tok != exp.wantType || lit != exp.wantLit {
			t.Errorf("token %d: got (%d, %q), want (%d, %q)", i, tok, lit, exp.wantType, exp.wantLit)
		}
	}
}
```

- [ ] **Step 2: Run test, verify it fails**

Run: `go test ./lexer/ -run TestLexOperators -v`
Expected: FAIL (operators currently return ILLEGAL)

- [ ] **Step 3: Implement operator scanning in lexer**

In `lexer/lexer.go`, modify `NextToken` — add between the letter check and the "Unknown character" fallback:

```go
// Multi-char operators
if ch == '<' {
    l.next()
    if l.peek() == '=' {
        l.next()
        return tokenTypes["LTEQ"], "<="
    }
    if l.peek() == '>' {
        l.next()
        return tokenTypes["NOTEQ"], "<>"
    }
    return int('<'), "<"
}
if ch == '>' {
    l.next()
    if l.peek() == '=' {
        l.next()
        return tokenTypes["GTEQ"], ">="
    }
    return int('>'), ">"
}

// Single-char operators (return ASCII value directly — standard yacc convention)
switch ch {
case '+', '-', '*', '/', '(', ')', '=', ',', ';':
    l.next()
    return int(ch), string(ch)
}
```

Remove the old "Unknown character" fallback and replace with:
```go
// Unknown character
l.next()
if tok, ok := tokenTypes["ILLEGAL"]; ok {
    return tok, string(ch)
}
return int(ch), string(ch)
```

- [ ] **Step 4: Run test, verify it passes**

Run: `go test ./lexer/ -v`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
git add lexer/lexer.go lexer/lexer_test.go
git commit -m "feat(lexer): add operator token scanning (+, -, *, /, comparisons)"
```

#### Value type

- [ ] **Step 6: Create interpreter/value.go**

```go
package interpreter

import (
	"fmt"
	"strconv"
)

// Value represents a BASIC runtime value — either a number or a string.
type Value struct {
	NumVal float64
	StrVal string
	IsStr  bool
}

func NumValue(n float64) Value  { return Value{NumVal: n} }
func StrValue(s string) Value   { return Value{StrVal: s, IsStr: true} }

func (v Value) String() string {
	if v.IsStr {
		return v.StrVal
	}
	if v.NumVal == float64(int(v.NumVal)) {
		return strconv.Itoa(int(v.NumVal))
	}
	return strconv.FormatFloat(v.NumVal, 'f', -1, 64)
}

func (v Value) AsNumber() (float64, error) {
	if v.IsStr {
		return 0, fmt.Errorf("type mismatch: expected number, got string")
	}
	return v.NumVal, nil
}

func (v Value) IsTruthy() bool {
	if v.IsStr {
		return v.StrVal != ""
	}
	return v.NumVal != 0
}
```

- [ ] **Step 7: Commit**

```bash
git add interpreter/value.go
git commit -m "feat(interpreter): add Value type for numeric and string values"
```

#### AST nodes for expressions

- [ ] **Step 8: Add expression AST nodes to parser/ast.go**

Append to `parser/ast.go`:

```go
// BinaryExpression: left op right (e.g., 1 + 2, A = B)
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

// VariableExpression: references a variable by name (e.g., X, A$)
type VariableExpression struct {
	Name string
}

func (e *VariableExpression) nodeType() string   { return "Variable" }
func (e *VariableExpression) expressionNode()    {}
```

- [ ] **Step 9: Commit**

```bash
git add parser/ast.go
git commit -m "feat(ast): add BinaryExpression, UnaryExpression, VariableExpression nodes"
```

#### Grammar: expression rules with precedence

- [ ] **Step 10: Update parser.y with expression grammar**

Replace the entire `parser/parser.y` with:

```yacc
%{
package parser

import (
	"gobasic/lexer"
	"strconv"
)

var result *Program
%}

%union {
	num     float64
	str     string
	line    *Line
	lines   []*Line
	stmt    Statement
	expr    Expression
	program *Program
}

%token <num> NUMBER
%token <str> STRING IDENT
%token PRINT GOTO NEWLINE ILLEGAL
%token LTEQ GTEQ NOTEQ
%token AND OR NOT

%left OR
%left AND
%right NOT
%left '=' '<' '>' LTEQ GTEQ NOTEQ
%left '+' '-'
%left '*' '/'
%right UMINUS

%type <program> program
%type <lines>   lines
%type <line>    line
%type <stmt>    statement
%type <expr>    expression

%%

program:
	lines
	{
		result = &Program{Lines: $1}
	}
	;

lines:
	/* empty */
	{
		$$ = nil
	}
	| lines line
	{
		if $2 != nil {
			$$ = append($1, $2)
		} else {
			$$ = $1
		}
	}
	;

line:
	NEWLINE
	{
		$$ = nil
	}
	| NUMBER statement NEWLINE
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	| NUMBER statement
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	;

statement:
	PRINT expression
	{
		$$ = &PrintStatement{Value: $2}
	}
	| GOTO NUMBER
	{
		$$ = &GotoStatement{Target: int($2)}
	}
	;

expression:
	expression '+' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "+", Right: $3}
	}
	| expression '-' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "-", Right: $3}
	}
	| expression '*' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "*", Right: $3}
	}
	| expression '/' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "/", Right: $3}
	}
	| expression '=' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "=", Right: $3}
	}
	| expression '<' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<", Right: $3}
	}
	| expression '>' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: ">", Right: $3}
	}
	| expression LTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<=", Right: $3}
	}
	| expression GTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: ">=", Right: $3}
	}
	| expression NOTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<>", Right: $3}
	}
	| expression AND expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "AND", Right: $3}
	}
	| expression OR expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "OR", Right: $3}
	}
	| NOT expression
	{
		$$ = &UnaryExpression{Operator: "NOT", Operand: $2}
	}
	| '-' expression %prec UMINUS
	{
		$$ = &UnaryExpression{Operator: "-", Operand: $2}
	}
	| '(' expression ')'
	{
		$$ = $2
	}
	| NUMBER
	{
		$$ = &NumberLiteral{Value: $1}
	}
	| STRING
	{
		$$ = &StringLiteral{Value: $1}
	}
	| IDENT
	{
		$$ = &VariableExpression{Name: $1}
	}
	;

%%

var TokenTypes = map[string]int{
	"NUMBER":  NUMBER,
	"STRING":  STRING,
	"PRINT":   PRINT,
	"GOTO":    GOTO,
	"NEWLINE": NEWLINE,
	"ILLEGAL": ILLEGAL,
	"IDENT":   IDENT,
	"LTEQ":   LTEQ,
	"GTEQ":   GTEQ,
	"NOTEQ":  NOTEQ,
	"AND":    AND,
	"OR":     OR,
	"NOT":    NOT,
}

type basicLex struct {
	lexer *lexer.Lexer
}

func (b *basicLex) Lex(lval *basicSymType) int {
	tok, lit := b.lexer.NextToken(TokenTypes)

	switch tok {
	case NUMBER:
		val, err := strconv.ParseFloat(lit, 64)
		if err != nil {
			b.lexer.Error("invalid number: " + lit)
			return ILLEGAL
		}
		lval.num = val
	case STRING:
		lval.str = lit
	case IDENT:
		lval.str = lit
	}

	return tok
}

func (b *basicLex) Error(s string) {
	b.lexer.Error(s)
}

func Parse(input string) (*Program, []string) {
	l := lexer.New(input)
	result = nil
	basicParse(&basicLex{lexer: l})
	return result, l.Errors()
}
```

- [ ] **Step 11: Generate and verify build**

Run: `make generate && go build ./...`
Expected: builds successfully (1 shift/reduce conflict is OK — it's the trailing-newline ambiguity)

- [ ] **Step 12: Commit**

```bash
git add parser/parser.y
git commit -m "feat(parser): add arithmetic, comparison, and logical expression grammar"
```

#### Interpreter: evaluate expressions with Value type

- [ ] **Step 13: Write arithmetic interpreter tests**

Add to `interpreter/interpreter_test.go`:

```go
func TestArithmetic(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"10 PRINT 2 + 3\n", "5\n"},
		{"10 PRINT 10 - 4\n", "6\n"},
		{"10 PRINT 3 * 7\n", "21\n"},
		{"10 PRINT 15 / 3\n", "5\n"},
		{"10 PRINT 2 + 3 * 4\n", "14\n"},       // precedence: 2 + (3*4)
		{"10 PRINT (2 + 3) * 4\n", "20\n"},      // parens override
		{"10 PRINT -5 + 10\n", "5\n"},            // unary minus
		{"10 PRINT 10 / 3\n", "3.3333333333333335\n"}, // float division
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}

func TestStringConcat(t *testing.T) {
	out := runProgram(t, `10 PRINT "Hello" + " " + "world"` + "\n", 100)
	if out != "Hello world\n" {
		t.Errorf("got %q, want %q", out, "Hello world\n")
	}
}
```

- [ ] **Step 14: Run tests, verify they fail**

Run: `make generate && go test ./interpreter/ -run "TestArithmetic|TestStringConcat" -v`
Expected: FAIL

- [ ] **Step 15: Update interpreter to use Value type and evaluate expressions**

Replace `interpreter/interpreter.go` `evalExpression` method and update `execStatement`:

Change the `evalExpression` signature from returning `(string, error)` to `(Value, error)`:

```go
func (interp *Interpreter) evalExpression(expr parser.Expression) (Value, error) {
	switch e := expr.(type) {
	case *parser.StringLiteral:
		return StrValue(e.Value), nil
	case *parser.NumberLiteral:
		return NumValue(e.Value), nil
	case *parser.VariableExpression:
		val, ok := interp.vars[e.Name]
		if !ok {
			return Value{}, fmt.Errorf("undefined variable: %s", e.Name)
		}
		return val, nil
	case *parser.BinaryExpression:
		return interp.evalBinary(e)
	case *parser.UnaryExpression:
		return interp.evalUnary(e)
	default:
		return Value{}, fmt.Errorf("unknown expression type: %T", expr)
	}
}

func (interp *Interpreter) evalBinary(e *parser.BinaryExpression) (Value, error) {
	left, err := interp.evalExpression(e.Left)
	if err != nil {
		return Value{}, err
	}
	right, err := interp.evalExpression(e.Right)
	if err != nil {
		return Value{}, err
	}

	// String concatenation
	if e.Operator == "+" && left.IsStr && right.IsStr {
		return StrValue(left.StrVal + right.StrVal), nil
	}

	// String comparison
	if left.IsStr && right.IsStr {
		switch e.Operator {
		case "=":
			return boolVal(left.StrVal == right.StrVal), nil
		case "<>":
			return boolVal(left.StrVal != right.StrVal), nil
		case "<":
			return boolVal(left.StrVal < right.StrVal), nil
		case ">":
			return boolVal(left.StrVal > right.StrVal), nil
		case "<=":
			return boolVal(left.StrVal <= right.StrVal), nil
		case ">=":
			return boolVal(left.StrVal >= right.StrVal), nil
		}
		return Value{}, fmt.Errorf("operator %s not supported for strings", e.Operator)
	}

	// Numeric operations
	l, err := left.AsNumber()
	if err != nil {
		return Value{}, err
	}
	r, err := right.AsNumber()
	if err != nil {
		return Value{}, err
	}

	switch e.Operator {
	case "+":
		return NumValue(l + r), nil
	case "-":
		return NumValue(l - r), nil
	case "*":
		return NumValue(l * r), nil
	case "/":
		if r == 0 {
			return Value{}, fmt.Errorf("division by zero")
		}
		return NumValue(l / r), nil
	case "=":
		return boolVal(l == r), nil
	case "<>":
		return boolVal(l != r), nil
	case "<":
		return boolVal(l < r), nil
	case ">":
		return boolVal(l > r), nil
	case "<=":
		return boolVal(l <= r), nil
	case ">=":
		return boolVal(l >= r), nil
	case "AND":
		return boolVal(l != 0 && r != 0), nil
	case "OR":
		return boolVal(l != 0 || r != 0), nil
	default:
		return Value{}, fmt.Errorf("unknown operator: %s", e.Operator)
	}
}

func (interp *Interpreter) evalUnary(e *parser.UnaryExpression) (Value, error) {
	operand, err := interp.evalExpression(e.Operand)
	if err != nil {
		return Value{}, err
	}
	switch e.Operator {
	case "-":
		n, err := operand.AsNumber()
		if err != nil {
			return Value{}, err
		}
		return NumValue(-n), nil
	case "NOT":
		return boolVal(!operand.IsTruthy()), nil
	default:
		return Value{}, fmt.Errorf("unknown unary operator: %s", e.Operator)
	}
}

func boolVal(b bool) Value {
	if b {
		return NumValue(-1) // BASIC-80 convention: TRUE = -1
	}
	return NumValue(0)
}
```

Update `Interpreter` struct to add `vars` field:
```go
type Interpreter struct {
	program *parser.Program
	lines   map[int]*parser.Line
	order   []int
	pc      int
	output  io.Writer
	vars    map[string]Value
}
```

Update `New` to initialize `vars`:
```go
interp := &Interpreter{
    program: program,
    lines:   make(map[int]*parser.Line),
    output:  os.Stdout,
    vars:    make(map[string]Value),
}
```

Update `execStatement` for `PrintStatement` to use `Value.String()`:
```go
case *parser.PrintStatement:
    val, err := interp.evalExpression(s.Value)
    if err != nil {
        return false, fmt.Errorf("line %d: %w", lineNum, err)
    }
    fmt.Fprintln(interp.output, val.String())
    return false, nil
```

Remove the old `strconv` import if no longer needed (it's now in `value.go`).

- [ ] **Step 16: Run all tests**

Run: `make generate && go test ./... -v`
Expected: all PASS (existing + new arithmetic tests)

- [ ] **Step 17: Commit**

```bash
git add interpreter/interpreter.go interpreter/interpreter_test.go interpreter/value.go
git commit -m "feat(interpreter): Value type, arithmetic evaluation, string concatenation"
```

---

## Chunk 2: Variables (LET) and String Variables

### Task 2: LET / Variable Assignment

**Files:**
- Modify: `parser/ast.go` — add LetStatement
- Modify: `parser/parser.y` — add LET keyword, assignment grammar
- Modify: `interpreter/interpreter.go` — execute LET
- Modify: `interpreter/interpreter_test.go` — variable tests

- [ ] **Step 1: Add LetStatement to AST**

Append to `parser/ast.go`:

```go
// LetStatement: LET var = expr (or implicit: var = expr)
type LetStatement struct {
	Variable string
	Value    Expression
}

func (s *LetStatement) nodeType() string  { return "Let" }
func (s *LetStatement) statementNode()    {}
```

- [ ] **Step 2: Update parser.y**

Add `LET` to `%token` line:
```yacc
%token PRINT GOTO LET NEWLINE ILLEGAL
```

Add to `TokenTypes` map:
```go
"LET": LET,
```

Add to `statement` rules:
```yacc
| LET IDENT '=' expression
{
    $$ = &LetStatement{Variable: $2, Value: $4}
}
| IDENT '=' expression
{
    $$ = &LetStatement{Variable: $1, Value: $3}
}
```

**Note:** The implicit LET (`X = 5` without keyword) creates a shift/reduce conflict with `expression` since IDENT is also a valid expression start. goyacc resolves this by preferring shift, which is correct — in statement position, `X = 5` is assignment, not comparison. This may add 1 more shift/reduce conflict which is expected and benign.

- [ ] **Step 3: Write variable tests**

Add to `interpreter/interpreter_test.go`:

```go
func TestLetAndPrint(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"10 LET X = 42\n20 PRINT X\n", "42\n"},
		{"10 LET X = 10\n20 LET X = X + 5\n30 PRINT X\n", "15\n"},
		{"10 X = 7\n20 PRINT X\n", "7\n"}, // implicit LET
		{"10 LET A = 3\n20 LET B = 4\n30 PRINT A + B\n", "7\n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}
```

- [ ] **Step 4: Add LetStatement execution to interpreter**

Add case to `execStatement`:
```go
case *parser.LetStatement:
    val, err := interp.evalExpression(s.Value)
    if err != nil {
        return false, fmt.Errorf("line %d: %w", lineNum, err)
    }
    interp.vars[s.Variable] = val
    return false, nil
```

- [ ] **Step 5: Generate, test, verify**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
git add parser/ast.go parser/parser.y interpreter/interpreter.go interpreter/interpreter_test.go
git commit -m "feat: add LET variable assignment (explicit and implicit)"
```

### Task 3: String Variables (A$)

**Files:**
- Modify: `lexer/lexer.go` — handle `$` suffix on identifiers
- Modify: `lexer/lexer_test.go` — string variable tests
- Modify: `interpreter/interpreter_test.go` — string variable tests

- [ ] **Step 1: Write lexer test for string variables**

Add to `lexer/lexer_test.go`:
```go
func TestLexStringVariable(t *testing.T) {
	l := New(`A$ = "hello"`)
	tok, lit := l.NextToken(testTokenTypes)
	if tok != 7 || lit != "A$" { // IDENT
		t.Errorf("got (%d, %q), want (7, \"A$\")", tok, lit)
	}
}
```

- [ ] **Step 2: Run test, verify it fails**

Run: `go test ./lexer/ -run TestLexStringVariable -v`
Expected: FAIL ($ not included in identifier)

- [ ] **Step 3: Update lexer scanWord to include $ suffix**

In `lexer/lexer.go`, modify `scanWord`:
```go
func (l *Lexer) scanWord(tokenTypes map[string]int) (int, string) {
	var sb strings.Builder
	for unicode.IsLetter(l.peek()) || unicode.IsDigit(l.peek()) {
		sb.WriteRune(l.next())
	}
	// Include $ suffix for string variables (BASIC-80 convention)
	if l.peek() == '$' {
		sb.WriteRune(l.next())
	}
	word := strings.ToUpper(sb.String())

	if tok, ok := tokenTypes[word]; ok {
		return tok, word
	}
	if tok, ok := tokenTypes["IDENT"]; ok {
		return tok, word
	}
	return tokenTypes["ILLEGAL"], word
}
```

- [ ] **Step 4: Write string variable interpreter test**

Add to `interpreter/interpreter_test.go`:
```go
func TestStringVariables(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`10 LET A$ = "Hello"` + "\n" + `20 PRINT A$` + "\n", "Hello\n"},
		{`10 A$ = "Hello"` + "\n" + `20 B$ = " world"` + "\n" + `30 PRINT A$ + B$` + "\n", "Hello world\n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}
```

- [ ] **Step 5: Run all tests**

Run: `make generate && go test ./... -v`
Expected: all PASS (string variables work via existing LET + VariableExpression + Value type)

- [ ] **Step 6: Commit**

```bash
git add lexer/lexer.go lexer/lexer_test.go interpreter/interpreter_test.go
git commit -m "feat: add string variable support (A$ naming convention)"
```

---

## Chunk 3: IF...THEN...ELSE

### Task 4: IF...THEN...ELSE Statement

**Files:**
- Modify: `parser/ast.go` — add IfStatement
- Modify: `parser/parser.y` — add IF, THEN, ELSE tokens and grammar
- Modify: `interpreter/interpreter.go` — execute IF
- Modify: `interpreter/interpreter_test.go` — IF tests

In BASIC-80, IF...THEN has two forms:
- `IF expr THEN linenum` — conditional GOTO
- `IF expr THEN statement` — conditional execution
- `IF expr THEN statement ELSE statement` — conditional with else branch

For the MVP, we support: `IF expr THEN statement` and `IF expr THEN statement ELSE statement`. The `THEN linenum` form is syntactic sugar for `IF expr THEN GOTO linenum` which works naturally once THEN accepts any statement.

- [ ] **Step 1: Add IfStatement to AST**

Append to `parser/ast.go`:
```go
// IfStatement: IF condition THEN consequent [ELSE alternative]
type IfStatement struct {
	Condition   Expression
	Consequent  Statement
	Alternative Statement // nil if no ELSE
}

func (s *IfStatement) nodeType() string  { return "If" }
func (s *IfStatement) statementNode()    {}
```

- [ ] **Step 2: Update parser.y**

Add IF, THEN, ELSE to `%token` line:
```yacc
%token PRINT GOTO LET IF THEN ELSE NEWLINE ILLEGAL
```

Add to `TokenTypes` map:
```go
"IF":   IF,
"THEN": THEN,
"ELSE": ELSE,
```

Add to `statement` rules:
```yacc
| IF expression THEN statement
{
    $$ = &IfStatement{Condition: $2, Consequent: $4}
}
| IF expression THEN statement ELSE statement
{
    $$ = &IfStatement{Condition: $2, Consequent: $4, Alternative: $6}
}
```

**Note:** The `IF expr THEN GOTO linenum` case works automatically since GOTO is already a valid statement.

- [ ] **Step 3: Write IF tests**

Add to `interpreter/interpreter_test.go`:
```go
func TestIfThen(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		// True condition
		{"10 IF 1 THEN PRINT \"yes\"\n", "yes\n"},
		// False condition (0 is false)
		{"10 IF 0 THEN PRINT \"yes\"\n", ""},
		// Comparison
		{"10 LET X = 5\n20 IF X > 3 THEN PRINT \"big\"\n", "big\n"},
		// IF...THEN...ELSE
		{"10 IF 0 THEN PRINT \"yes\" ELSE PRINT \"no\"\n", "no\n"},
		{"10 IF 1 THEN PRINT \"yes\" ELSE PRINT \"no\"\n", "yes\n"},
		// IF with GOTO
		{"10 IF 1 THEN GOTO 30\n20 PRINT \"skip\"\n30 PRINT \"here\"\n", "here\n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}
```

- [ ] **Step 4: Add IF execution to interpreter**

Add case to `execStatement`:
```go
case *parser.IfStatement:
    cond, err := interp.evalExpression(s.Condition)
    if err != nil {
        return false, fmt.Errorf("line %d: %w", lineNum, err)
    }
    if cond.IsTruthy() {
        return interp.execStatement(s.Consequent, lineNum)
    } else if s.Alternative != nil {
        return interp.execStatement(s.Alternative, lineNum)
    }
    return false, nil
```

- [ ] **Step 5: Generate, test**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
git add parser/ast.go parser/parser.y interpreter/interpreter.go interpreter/interpreter_test.go
git commit -m "feat: add IF...THEN...ELSE conditional statement"
```

---

## Chunk 4: INPUT Statement

### Task 5: INPUT Statement

**Files:**
- Modify: `parser/ast.go` — add InputStatement
- Modify: `parser/parser.y` — add INPUT token and grammar
- Modify: `interpreter/interpreter.go` — add input reader, execute INPUT
- Modify: `interpreter/interpreter_test.go` — INPUT tests

BASIC-80 INPUT syntax: `INPUT "prompt"; variable` or `INPUT variable`

- [ ] **Step 1: Add InputStatement to AST**

Append to `parser/ast.go`:
```go
// InputStatement: INPUT ["prompt";] variable
type InputStatement struct {
	Prompt   string // optional prompt string, empty if none
	Variable string
}

func (s *InputStatement) nodeType() string  { return "Input" }
func (s *InputStatement) statementNode()    {}
```

- [ ] **Step 2: Update parser.y**

Add INPUT to `%token` line:
```yacc
%token PRINT GOTO LET IF THEN ELSE INPUT NEWLINE ILLEGAL
```

Add to `TokenTypes` map:
```go
"INPUT": INPUT,
```

Add to `statement` rules:
```yacc
| INPUT IDENT
{
    $$ = &InputStatement{Variable: $2}
}
| INPUT STRING ';' IDENT
{
    $$ = &InputStatement{Prompt: $2, Variable: $4}
}
```

- [ ] **Step 3: Write INPUT tests**

Add to `interpreter/interpreter_test.go`:
```go
func TestInput(t *testing.T) {
	source := "10 INPUT X\n20 PRINT X\n"
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	var outBuf bytes.Buffer
	inBuf := strings.NewReader("42\n")

	interp := New(program)
	interp.SetOutput(&outBuf)
	interp.SetInput(inBuf)
	err := interp.RunWithLimit(100)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	// INPUT prints "? " prompt, then PRINT prints the value
	if got := outBuf.String(); got != "? 42\n" {
		t.Errorf("got %q, want %q", got, "? 42\n")
	}
}

func TestInputWithPrompt(t *testing.T) {
	source := `10 INPUT "Enter name"; N$` + "\n" + `20 PRINT N$` + "\n"
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	var outBuf bytes.Buffer
	inBuf := strings.NewReader("Alice\n")

	interp := New(program)
	interp.SetOutput(&outBuf)
	interp.SetInput(inBuf)
	err := interp.RunWithLimit(100)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := outBuf.String(); got != "Enter name? Alice\n" {
		t.Errorf("got %q, want %q", got, "Enter name? Alice\n")
	}
}
```

- [ ] **Step 4: Add input reader to interpreter**

Add `input` field and `SetInput` method to `Interpreter`:

```go
// In struct:
input   io.Reader

// In New():
input:  os.Stdin,

// New method:
func (interp *Interpreter) SetInput(r io.Reader) {
	interp.input = r
}
```

Add a `bufio.Scanner` field (or create one in Run) for line-based input reading. Add `scanner *bufio.Scanner` field, initialize in `RunWithLimit` before the loop:
```go
interp.scanner = bufio.NewScanner(interp.input)
```

Add to imports: `"bufio"`

- [ ] **Step 5: Add INPUT execution**

Add case to `execStatement`:
```go
case *parser.InputStatement:
    // Print prompt
    if s.Prompt != "" {
        fmt.Fprint(interp.output, s.Prompt)
    }
    fmt.Fprint(interp.output, "? ")

    // Read line
    if !interp.scanner.Scan() {
        return false, fmt.Errorf("line %d: INPUT: unexpected end of input", lineNum)
    }
    text := interp.scanner.Text()

    // If variable name ends with $, store as string; otherwise try number
    if strings.HasSuffix(s.Variable, "$") {
        interp.vars[s.Variable] = StrValue(text)
    } else {
        val, err := strconv.ParseFloat(text, 64)
        if err != nil {
            return false, fmt.Errorf("line %d: INPUT: invalid number: %s", lineNum, text)
        }
        interp.vars[s.Variable] = NumValue(val)
    }
    return false, nil
```

Add `"strconv"` and `"strings"` to interpreter imports.

- [ ] **Step 6: Generate, test**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 7: Commit**

```bash
git add parser/ast.go parser/parser.y interpreter/interpreter.go interpreter/interpreter_test.go
git commit -m "feat: add INPUT statement with optional prompt"
```

---

## Chunk 5: FOR...NEXT Loops

### Task 6: FOR...NEXT

**Files:**
- Modify: `parser/ast.go` — add ForStatement, NextStatement
- Modify: `parser/parser.y` — add FOR, TO, STEP, NEXT tokens and grammar
- Modify: `interpreter/interpreter.go` — for-loop stack
- Modify: `interpreter/interpreter_test.go` — FOR tests

BASIC-80 syntax: `FOR var = start TO end [STEP step]` ... `NEXT [var]`

FOR and NEXT are separate statements on separate lines. The interpreter maintains a stack of active FOR loops. When NEXT is encountered, it increments the loop variable and checks the condition, jumping back to the line after the FOR if the loop continues.

- [ ] **Step 1: Add AST nodes**

Append to `parser/ast.go`:
```go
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
```

- [ ] **Step 2: Update parser.y**

Add tokens:
```yacc
%token PRINT GOTO LET IF THEN ELSE INPUT FOR TO STEP NEXT NEWLINE ILLEGAL
```

Add to `TokenTypes`:
```go
"FOR":  FOR,
"TO":   TO,
"STEP": STEP,
"NEXT": NEXT,
```

Add grammar rules:
```yacc
| FOR IDENT '=' expression TO expression
{
    $$ = &ForStatement{Variable: $2, Start: $4, End: $6}
}
| FOR IDENT '=' expression TO expression STEP expression
{
    $$ = &ForStatement{Variable: $2, Start: $4, End: $6, Step: $8}
}
| NEXT
{
    $$ = &NextStatement{}
}
| NEXT IDENT
{
    $$ = &NextStatement{Variable: $2}
}
```

- [ ] **Step 3: Write FOR...NEXT tests**

Add to `interpreter/interpreter_test.go`:
```go
func TestForNext(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			"simple count",
			"10 FOR I = 1 TO 3\n20 PRINT I\n30 NEXT I\n",
			"1\n2\n3\n",
		},
		{
			"step 2",
			"10 FOR I = 0 TO 6 STEP 2\n20 PRINT I\n30 NEXT I\n",
			"0\n2\n4\n6\n",
		},
		{
			"countdown",
			"10 FOR I = 3 TO 1 STEP -1\n20 PRINT I\n30 NEXT I\n",
			"3\n2\n1\n",
		},
		{
			"nested",
			"10 FOR I = 1 TO 2\n20 FOR J = 1 TO 2\n30 PRINT I * 10 + J\n40 NEXT J\n50 NEXT I\n",
			"11\n12\n21\n22\n",
		},
		{
			"next without var",
			"10 FOR I = 1 TO 3\n20 PRINT I\n30 NEXT\n",
			"1\n2\n3\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := runProgram(t, tt.source, 1000)
			if out != tt.want {
				t.Errorf("got %q, want %q", out, tt.want)
			}
		})
	}
}
```

- [ ] **Step 4: Add for-loop stack to interpreter**

Add a `forStack` to the Interpreter struct:

```go
type forFrame struct {
	variable string
	end      float64
	step     float64
	loopPC   int // pc index of the line AFTER the FOR statement
}

// In Interpreter struct:
forStack []forFrame
```

Add `ForStatement` case to `execStatement`:
```go
case *parser.ForStatement:
    start, err := interp.evalExpression(s.Start)
    if err != nil {
        return false, fmt.Errorf("line %d: %w", lineNum, err)
    }
    endVal, err := interp.evalExpression(s.End)
    if err != nil {
        return false, fmt.Errorf("line %d: %w", lineNum, err)
    }
    stepVal := 1.0
    if s.Step != nil {
        sv, err := interp.evalExpression(s.Step)
        if err != nil {
            return false, fmt.Errorf("line %d: %w", lineNum, err)
        }
        stepVal = sv.NumVal
    }
    startNum, _ := start.AsNumber()
    endNum, _ := endVal.AsNumber()
    interp.vars[s.Variable] = NumValue(startNum)
    interp.forStack = append(interp.forStack, forFrame{
        variable: s.Variable,
        end:      endNum,
        step:     stepVal,
        loopPC:   interp.pc + 1,
    })
    return false, nil
```

Add `NextStatement` case:
```go
case *parser.NextStatement:
    if len(interp.forStack) == 0 {
        return false, fmt.Errorf("line %d: NEXT without FOR", lineNum)
    }
    // Find matching FOR frame
    idx := len(interp.forStack) - 1
    if s.Variable != "" {
        found := false
        for i := len(interp.forStack) - 1; i >= 0; i-- {
            if interp.forStack[i].variable == s.Variable {
                idx = i
                found = true
                break
            }
        }
        if !found {
            return false, fmt.Errorf("line %d: NEXT %s without matching FOR", lineNum, s.Variable)
        }
    }
    frame := &interp.forStack[idx]

    // Increment loop variable
    current := interp.vars[frame.variable].NumVal
    current += frame.step
    interp.vars[frame.variable] = NumValue(current)

    // Check loop condition
    done := false
    if frame.step > 0 {
        done = current > frame.end
    } else {
        done = current < frame.end
    }

    if done {
        // Pop this frame (and any inner frames)
        interp.forStack = interp.forStack[:idx]
        return false, nil
    }
    // Jump back to line after FOR
    interp.pc = frame.loopPC
    return true, nil
```

- [ ] **Step 5: Generate, test**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
git add parser/ast.go parser/parser.y interpreter/interpreter.go interpreter/interpreter_test.go
git commit -m "feat: add FOR...NEXT loops with STEP support"
```

---

## Chunk 6: GOSUB...RETURN and END

### Task 7: GOSUB...RETURN + END

**Files:**
- Modify: `parser/ast.go` — add GosubStatement, ReturnStatement, EndStatement
- Modify: `parser/parser.y` — add GOSUB, RETURN, END tokens and grammar
- Modify: `interpreter/interpreter.go` — call stack
- Modify: `interpreter/interpreter_test.go` — GOSUB tests

- [ ] **Step 1: Add AST nodes**

Append to `parser/ast.go`:
```go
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
```

- [ ] **Step 2: Update parser.y**

Add tokens:
```yacc
%token PRINT GOTO LET IF THEN ELSE INPUT FOR TO STEP NEXT GOSUB RETURN END NEWLINE ILLEGAL
```

Add to `TokenTypes`:
```go
"GOSUB":  GOSUB,
"RETURN": RETURN,
"END":    END,
```

Add grammar rules:
```yacc
| GOSUB NUMBER
{
    $$ = &GosubStatement{Target: int($2)}
}
| RETURN
{
    $$ = &ReturnStatement{}
}
| END
{
    $$ = &EndStatement{}
}
```

- [ ] **Step 3: Write GOSUB tests**

Add to `interpreter/interpreter_test.go`:
```go
func TestGosubReturn(t *testing.T) {
	source := `10 PRINT "start"
20 GOSUB 100
30 PRINT "back"
40 END
100 PRINT "sub"
110 RETURN
`
	out := runProgram(t, source, 1000)
	if out != "start\nsub\nback\n" {
		t.Errorf("got %q, want %q", out, "start\nsub\nback\n")
	}
}

func TestNestedGosub(t *testing.T) {
	source := `10 GOSUB 100
20 PRINT "done"
30 END
100 PRINT "A"
110 GOSUB 200
120 PRINT "A2"
130 RETURN
200 PRINT "B"
210 RETURN
`
	out := runProgram(t, source, 1000)
	if out != "A\nB\nA2\ndone\n" {
		t.Errorf("got %q, want %q", out, "A\nB\nA2\ndone\n")
	}
}

func TestEnd(t *testing.T) {
	source := "10 PRINT \"hello\"\n20 END\n30 PRINT \"unreachable\"\n"
	out := runProgram(t, source, 100)
	if out != "hello\n" {
		t.Errorf("got %q, want %q", out, "hello\n")
	}
}
```

- [ ] **Step 4: Add call stack and execution**

Add `callStack` to Interpreter struct:
```go
callStack []int // stores pc return addresses
```

Add statement cases:
```go
case *parser.GosubStatement:
    idx := interp.findLineIndex(s.Target)
    if idx < 0 {
        return false, fmt.Errorf("line %d: GOSUB target %d not found", lineNum, s.Target)
    }
    interp.callStack = append(interp.callStack, interp.pc+1) // save return address
    interp.pc = idx
    return true, nil

case *parser.ReturnStatement:
    if len(interp.callStack) == 0 {
        return false, fmt.Errorf("line %d: RETURN without GOSUB", lineNum)
    }
    returnPC := interp.callStack[len(interp.callStack)-1]
    interp.callStack = interp.callStack[:len(interp.callStack)-1]
    interp.pc = returnPC
    return true, nil

case *parser.EndStatement:
    interp.pc = len(interp.order) // jump past end
    return true, nil
```

- [ ] **Step 5: Generate, test**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
git add parser/ast.go parser/parser.y interpreter/interpreter.go interpreter/interpreter_test.go
git commit -m "feat: add GOSUB...RETURN subroutines and END statement"
```

---

## Chunk 7: Integration Test

### Task 8: End-to-End Integration Test

**Files:**
- Create: `testdata/fizzbuzz.bas` — a real BASIC program using all features
- Modify: `interpreter/interpreter_test.go` — integration test

- [ ] **Step 1: Create fizzbuzz.bas**

Create `testdata/fizzbuzz.bas`:
```basic
10 FOR I = 1 TO 20
20 IF I / 3 = INT(I / 3) THEN GOTO 100
30 IF I / 5 = INT(I / 5) THEN GOTO 110
40 PRINT I
50 GOTO 120
100 PRINT "Fizz"
105 GOTO 120
110 PRINT "Buzz"
120 NEXT I
```

Note: This requires INT() function which is not in scope. Use a simpler integration test instead:

Create `testdata/countdown.bas`:
```basic
10 LET N = 5
20 IF N = 0 THEN GOTO 60
30 PRINT N
40 LET N = N - 1
50 GOTO 20
60 PRINT "Liftoff!"
```

- [ ] **Step 2: Write integration test**

Add to `interpreter/interpreter_test.go`:
```go
func TestIntegrationCountdown(t *testing.T) {
	source := `10 LET N = 5
20 IF N = 0 THEN GOTO 60
30 PRINT N
40 LET N = N - 1
50 GOTO 20
60 PRINT "Liftoff!"
`
	out := runProgram(t, source, 1000)
	want := "5\n4\n3\n2\n1\nLiftoff!\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestIntegrationForWithGosub(t *testing.T) {
	source := `10 FOR I = 1 TO 3
20 GOSUB 100
30 NEXT I
40 END
100 PRINT I * I
110 RETURN
`
	out := runProgram(t, source, 1000)
	want := "1\n4\n9\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
```

- [ ] **Step 3: Run all tests**

Run: `make generate && go test ./... -v`
Expected: all PASS

- [ ] **Step 4: Manual CLI test**

```bash
echo '10 LET N = 5
20 IF N = 0 THEN GOTO 60
30 PRINT N
40 LET N = N - 1
50 GOTO 20
60 PRINT "Liftoff!"' | go run ./cmd/gobasic/
```

Expected output:
```
5
4
3
2
1
Liftoff!
```

- [ ] **Step 5: Final commit**

```bash
git add testdata/ interpreter/interpreter_test.go
git commit -m "test: add integration tests for countdown and FOR+GOSUB"
```
