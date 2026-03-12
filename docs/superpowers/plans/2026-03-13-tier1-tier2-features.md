# Tier 1 + 2 Feature Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add PRINT formatting, REM, READ/DATA/RESTORE, DIM arrays, ON...GOTO/GOSUB, WHILE...WEND, DEF FN, exponentiation/integer division/MOD operators, and 12 built-in math functions + RANDOMIZE.

**Architecture:** Same 4-layer pattern as MVP: lexer tokens → parser.y grammar → AST nodes → interpreter cases. New concepts: PRINT becomes a list of print items (not single expression). Arrays stored in interpreter as `map[string][]Value`. DATA collected in a pre-execution scan pass. Built-in functions dispatched by name in expression evaluation.

**Tech Stack:** Go 1.25, goyacc, hand-written lexer

**Build command:** `make generate && go test ./...`

**Reference doc:** `docs/basic80-feature-gaps.md`

---

## Task 1: PRINT Formatting

The biggest single change. PRINT must support multiple items separated by `;` or `,`, trailing separators to suppress newlines, bare PRINT for blank lines, and TAB()/SPC() functions.

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `lexer/lexer.go`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### AST Changes

Replace `PrintStatement` with a richer model:

```go
// PrintItem is one element in a PRINT statement's output list.
type PrintItem struct {
	Expr      Expression // the value to print (nil for bare separator)
	Separator string     // "" = end, ";" = compact, "," = zone
}

// PrintStatement: PRINT [item [{;|,} item]...] [{;|,}]
type PrintStatement struct {
	Items []PrintItem
}
```

### Grammar Changes

Add `TAB` and `SPC` as tokens. Add a `print_list` non-terminal:

```yacc
%token TAB SPC

// In %union:
printitems []PrintItem
printitem  PrintItem

%type <printitems> print_list
%type <printitem>  print_item

statement:
    PRINT
    {
        $$ = &PrintStatement{} // bare PRINT = blank line
    }
    | PRINT print_list
    {
        $$ = &PrintStatement{Items: $2}
    }

print_list:
    print_item
    {
        $$ = []PrintItem{$1}
    }
    | print_list ';' print_item
    {
        // Mark previous item's separator as ";"
        $1[len($1)-1].Separator = ";"
        $$ = append($1, $3)
    }
    | print_list ',' print_item
    {
        $1[len($1)-1].Separator = ","
        $$ = append($1, $3)
    }
    | print_list ';'
    {
        // Trailing semicolon — suppress newline
        $1[len($1)-1].Separator = ";"
        $$ = $1
    }
    | print_list ','
    {
        // Trailing comma — suppress newline, advance to zone
        $1[len($1)-1].Separator = ","
        $$ = $1
    }

print_item:
    expression
    {
        $$ = PrintItem{Expr: $1}
    }
```

### Interpreter Changes

Track a `col int` field on the interpreter for cursor column position.

```go
case *parser.PrintStatement:
    if len(s.Items) == 0 {
        // Bare PRINT — just newline
        fmt.Fprintln(interp.output)
        interp.col = 0
        return false, nil
    }
    for _, item := range s.Items {
        if item.Expr != nil {
            val, err := interp.evalExpression(item.Expr)
            if err != nil {
                return false, fmt.Errorf("line %d: %w", lineNum, err)
            }
            str := val.String()
            fmt.Fprint(interp.output, str)
            interp.col += len(str)
        }
        switch item.Separator {
        case ",":
            // Advance to next 14-column zone
            spaces := 14 - (interp.col % 14)
            fmt.Fprint(interp.output, strings.Repeat(" ", spaces))
            interp.col += spaces
        case ";":
            // No spacing — next item prints immediately
        }
    }
    // If last item has no trailing separator, print newline
    last := s.Items[len(s.Items)-1]
    if last.Separator == "" {
        fmt.Fprintln(interp.output)
        interp.col = 0
    }
    return false, nil
```

### Tests

```go
func TestPrintSemicolon(t *testing.T) {
    out := runProgram(t, `10 PRINT "A";"B";"C"` + "\n", 100)
    // Semicolons: no spacing between items, newline at end
    assert(out == "ABC\n")
}

func TestPrintTrailingSemicolon(t *testing.T) {
    out := runProgram(t, `10 PRINT "A";` + "\n" + `20 PRINT "B"` + "\n", 100)
    // Trailing ; suppresses newline, so "A" and "B" on same line
    assert(out == "AB\n")
}

func TestPrintComma(t *testing.T) {
    out := runProgram(t, `10 PRINT "A","B"` + "\n", 100)
    // Comma: A at col 0, B at col 14
    assert(out == "A             B\n")
}

func TestPrintBare(t *testing.T) {
    out := runProgram(t, "10 PRINT\n", 100)
    assert(out == "\n")
}

func TestPrintMultipleExpr(t *testing.T) {
    out := runProgram(t, `10 LET X = 5` + "\n" + `20 PRINT "X =";X` + "\n", 100)
    assert(out == "X =5\n")
}
```

- [ ] Update AST (PrintItem struct, update PrintStatement)
- [ ] Update grammar (print_list non-terminal, separators)
- [ ] Update interpreter (multi-item print, col tracking, zone/compact logic)
- [ ] Write tests for: semicolon, trailing semicolon, comma zones, bare PRINT, multiple expressions
- [ ] Run `make generate && go test ./...`
- [ ] Commit

---

## Task 2: REM (Comments)

Simple: the lexer consumes everything after REM until end of line.

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `lexer/lexer.go`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### Lexer Changes

When `scanWord` produces "REM", consume and discard all remaining characters until newline or EOF. Return the REM token (the comment text is discarded).

### AST + Grammar

```go
type RemStatement struct{}
func (s *RemStatement) nodeType() string { return "Rem" }
func (s *RemStatement) statementNode()   {}
```

Grammar: `| REM { $$ = &RemStatement{} }`

### Interpreter

`case *parser.RemStatement: return false, nil` — do nothing.

### Tests

```go
// REM should not affect execution
source := "10 REM This is a comment\n20 PRINT \"hello\"\n"
assert(output == "hello\n")
```

- [ ] Add REM handling to lexer (consume rest of line)
- [ ] Add RemStatement AST + grammar rule
- [ ] Add no-op interpreter case
- [ ] Write test
- [ ] Commit

---

## Task 3: READ / DATA / RESTORE

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### AST

```go
type ReadStatement struct {
    Variables []string // list of variable names to read into
}

type DataStatement struct {
    Values []Expression // list of literal values (numbers and strings)
}

type RestoreStatement struct{}
```

### Grammar

```yacc
%token READ DATA RESTORE

| READ ident_list         { $$ = &ReadStatement{Variables: $2} }
| DATA expr_list          { $$ = &DataStatement{Values: $2} }
| RESTORE                 { $$ = &RestoreStatement{} }

ident_list:
    IDENT                   { $$ = []string{$1} }
    | ident_list ',' IDENT  { $$ = append($1, $3) }

expr_list:
    expression                  { $$ = []Expression{$1} }
    | expr_list ',' expression  { $$ = append($1, $3) }
```

Note: `expr_list` will also be useful for PRINT comma-separated items and DIM.

### Interpreter

Pre-execution pass: before the main loop, scan all lines for `DataStatement` nodes (in line-number order) and collect their values into a flat `dataList []Value` slice. Maintain a `dataPtr int` index.

- `ReadStatement`: for each variable, read `dataList[dataPtr]`, assign to variable, increment `dataPtr`. Error if data exhausted.
- `DataStatement`: no-op at runtime (data already collected).
- `RestoreStatement`: set `dataPtr = 0`.

### Tests

```go
source := "10 READ A, B, C\n20 PRINT A + B + C\n30 DATA 10, 20, 30\n"
assert(output == "60\n")

source := "10 READ A$\n20 READ B\n30 DATA \"hello\", 42\n"
// A$ = "hello", B = 42

source := "10 READ A\n20 RESTORE\n30 READ B\n40 PRINT A; B\n50 DATA 7\n"
// A = 7, B = 7 (reread same data)
```

- [ ] Add AST nodes (ReadStatement, DataStatement, RestoreStatement)
- [ ] Add grammar rules with ident_list and expr_list
- [ ] Add pre-execution DATA scan in interpreter
- [ ] Add READ/RESTORE execution
- [ ] Write tests
- [ ] Commit

---

## Task 4: DIM (Arrays) and Array Access

This is the most complex task — arrays require changes to expression parsing (array subscript looks like a function call).

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### AST

```go
type DimStatement struct {
    Arrays []ArrayDecl
}

type ArrayDecl struct {
    Name       string
    Dimensions []Expression // size of each dimension
}

// ArrayAccessExpression: A(I) or M(I,J)
type ArrayAccessExpression struct {
    Name    string
    Indices []Expression
}
func (e *ArrayAccessExpression) expressionNode() {}

// ArrayAssignStatement: A(I) = expr or LET A(I) = expr
type ArrayAssignStatement struct {
    Name    string
    Indices []Expression
    Value   Expression
}
func (s *ArrayAssignStatement) statementNode() {}
```

### Grammar

```yacc
%token DIM

| DIM dim_list { $$ = &DimStatement{Arrays: $2} }

dim_list:
    dim_item                { $$ = []ArrayDecl{$1} }
    | dim_list ',' dim_item { $$ = append($1, $3) }

dim_item:
    IDENT '(' expr_list ')' { $$ = ArrayDecl{Name: $1, Dimensions: $3} }

// Array access as expression:
expression:
    ...existing rules...
    | IDENT '(' expr_list ')' { $$ = &ArrayAccessExpression{Name: $1, Indices: $3} }

// Array assignment:
statement:
    | LET IDENT '(' expr_list ')' '=' expression
    { $$ = &ArrayAssignStatement{Name: $2, Indices: $4, Value: $7} }
    | IDENT '(' expr_list ')' '=' expression
    { $$ = &ArrayAssignStatement{Name: $1, Indices: $3, Value: $6} }
```

**Note:** `IDENT '(' expr_list ')'` in expression position creates ambiguity with function calls (Task 9). For now, the interpreter checks: if the name matches a built-in function, call it; otherwise, treat as array access. This is exactly how BASIC-80 works.

### Interpreter

Store arrays as `map[string]*BasicArray`:

```go
type BasicArray struct {
    Dims []int   // size of each dimension
    Data []Value // flat storage
}
```

Index calculation for multi-dimensional: row-major order.

DIM creates the array. Array access computes flat index and returns value. Array assign computes flat index and sets value. Accessing an un-DIMmed array auto-creates it with max subscript 10 per dimension.

### Tests

```go
// 1D array
"10 DIM A(5)\n20 A(3) = 42\n30 PRINT A(3)\n" → "42\n"

// 2D array
"10 DIM M(2,2)\n20 M(1,1) = 99\n30 PRINT M(1,1)\n" → "99\n"

// FOR loop with array
"10 DIM A(5)\n20 FOR I=1 TO 5\n30 A(I) = I*I\n40 NEXT I\n50 PRINT A(3)\n" → "9\n"

// Auto-DIM (no explicit DIM, default max 10)
"10 A(5) = 42\n20 PRINT A(5)\n" → "42\n"

// String array
"10 DIM N$(3)\n20 N$(1) = \"hello\"\n30 PRINT N$(1)\n" → "hello\n"
```

- [ ] Add AST nodes (DimStatement, ArrayDecl, ArrayAccessExpression, ArrayAssignStatement)
- [ ] Add grammar rules (dim_list, array access in expression, array assignment)
- [ ] Add BasicArray storage to interpreter
- [ ] Add DIM, array access, and array assign execution
- [ ] Write tests (1D, 2D, loop, auto-DIM, string array)
- [ ] Commit

---

## Task 5: ON...GOTO / ON...GOSUB

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### AST

```go
type OnGotoStatement struct {
    Expr    Expression
    Targets []int
}

type OnGosubStatement struct {
    Expr    Expression
    Targets []int
}
```

### Grammar

```yacc
%token ON

| ON expression GOTO number_list  { $$ = &OnGotoStatement{Expr: $2, Targets: $4} }
| ON expression GOSUB number_list { $$ = &OnGosubStatement{Expr: $2, Targets: $4} }

number_list:
    NUMBER                    { $$ = []int{int($1)} }
    | number_list ',' NUMBER  { $$ = append($1, int($3)) }
```

### Interpreter

Evaluate expression, convert to int. If value is 1..len(targets), branch to targets[value-1]. Otherwise fall through.

For ON...GOSUB, also push return address like regular GOSUB.

### Tests

```go
"10 X = 2\n20 ON X GOTO 100,200,300\n100 PRINT 1\n110 END\n200 PRINT 2\n210 END\n300 PRINT 3\n" → "2\n"

// Out of range falls through
"10 ON 5 GOTO 100,200\n20 PRINT \"fallthrough\"\n30 END\n100 PRINT 1\n200 PRINT 2\n" → "fallthrough\n"
```

- [ ] Add AST nodes
- [ ] Add grammar with number_list
- [ ] Add interpreter execution
- [ ] Write tests
- [ ] Commit

---

## Task 6: WHILE...WEND

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### AST + Grammar

```go
type WhileStatement struct {
    Condition Expression
}

type WendStatement struct{}
```

WHILE and WEND are separate statements on separate lines (like FOR/NEXT).

### Interpreter

Use a `whileStack` similar to `forStack`:

```go
type whileFrame struct {
    loopPC int // pc index of the WHILE line (to re-check condition)
}
```

- WHILE: evaluate condition. If truthy, push frame, continue. If falsy, scan forward for matching WEND, jump past it.
- WEND: pop frame, jump back to the WHILE line (which re-evaluates the condition).

Finding the matching WEND for a false WHILE: scan `order` from current pc forward, counting nested WHILE/WEND pairs.

### Tests

```go
"10 X = 1\n20 WHILE X <= 5\n30 PRINT X\n40 X = X + 1\n50 WEND\n" → "1\n2\n3\n4\n5\n"

// Condition false from start — skip body
"10 WHILE 0\n20 PRINT \"never\"\n30 WEND\n" → ""

// Nested WHILE
"10 X = 1\n20 WHILE X <= 2\n30 Y = 1\n40 WHILE Y <= 2\n50 PRINT X * 10 + Y\n60 Y = Y + 1\n70 WEND\n80 X = X + 1\n90 WEND\n" → "11\n12\n21\n22\n"
```

- [ ] Add AST nodes and grammar
- [ ] Add whileStack to interpreter
- [ ] Add WHILE (with forward-scan for false condition) and WEND execution
- [ ] Write tests
- [ ] Commit

---

## Task 7: DEF FN (User-Defined Functions)

**Files:**
- Modify: `parser/ast.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### Lexer Changes

`DEF` and `FN` are separate tokens. When the lexer scans `FN` followed by a letter word (like `FNSQUARE`), it should return the whole thing as a single IDENT. Actually, simpler: `DEF` is a keyword, and `FNSQUARE` is just a regular IDENT (since `scanWord` already scans full alphanumeric words).

### AST

```go
type DefFnStatement struct {
    Name   string       // e.g., "FNSQUARE"
    Params []string     // parameter names
    Body   Expression   // single expression
}
```

Function calls already look like `IDENT '(' expr_list ')'` (same as array access from Task 4). The interpreter distinguishes: if name starts with "FN", look up user function; if it's a built-in function name, call built-in; otherwise array access.

### Interpreter

Store user functions in `fns map[string]*DefFnStatement`.

When calling: create a temporary scope (save old param values, set params, evaluate body, restore old values).

### Tests

```go
"10 DEF FNSQ(X) = X * X\n20 PRINT FNSQ(5)\n" → "25\n"
"10 DEF FNADD(A,B) = A + B\n20 PRINT FNADD(3, 4)\n" → "7\n"
```

- [ ] Add DEF token, DefFnStatement AST
- [ ] Add grammar rule for DEF FN
- [ ] Add function storage and call evaluation in interpreter
- [ ] Write tests
- [ ] Commit

---

## Task 8: Exponentiation (^), Integer Division (\), MOD

**Files:**
- Modify: `lexer/lexer.go`
- Modify: `parser/parser.y`
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### Lexer

Add `^` and `\` as single-char operators (return ASCII value). `MOD` is a keyword.

### Grammar

Add precedence (BASIC-80 order):

```yacc
%token MOD
%left MOD
%left '\\'
%right '^'
```

Full precedence order (low to high): OR, AND, NOT, comparisons, +/-, MOD, */\, ^, UMINUS

Add expression rules:
```yacc
| expression '^' expression   { $$ = &BinaryExpression{Left: $1, Operator: "^", Right: $3} }
| expression '\\' expression  { $$ = &BinaryExpression{Left: $1, Operator: "\\", Right: $3} }
| expression MOD expression   { $$ = &BinaryExpression{Left: $1, Operator: "MOD", Right: $3} }
```

### Interpreter

In `evalBinary`:
```go
case "^":
    return NumValue(math.Pow(l, r)), nil
case "\\":
    if int(r) == 0 { return Value{}, fmt.Errorf("division by zero") }
    return NumValue(float64(int(l) / int(r))), nil
case "MOD":
    if int(r) == 0 { return Value{}, fmt.Errorf("division by zero") }
    return NumValue(float64(int(l) % int(r))), nil
```

### Tests

```go
"10 PRINT 2^8\n" → "256\n"
"10 PRINT 2^3^2\n" → "512\n"  // right-associative: 2^(3^2) = 2^9
"10 PRINT 7\\2\n" → "3\n"
"10 PRINT 10 MOD 3\n" → "1\n"
```

- [ ] Add `^`, `\` to lexer, MOD as keyword
- [ ] Add precedence and expression rules to grammar
- [ ] Add interpreter evaluation
- [ ] Write tests
- [ ] Commit

---

## Task 9: Built-in Math Functions + RANDOMIZE

**Files:**
- Modify: `parser/parser.y` (RANDOMIZE token)
- Modify: `parser/ast.go` (RandomizeStatement)
- Modify: `interpreter/interpreter.go`
- Modify: `interpreter/interpreter_test.go`

### Function Call Dispatch

Array access and function calls share the same syntax: `IDENT '(' expr_list ')'`. The `ArrayAccessExpression` AST node (from Task 4) is used for both. In the interpreter, when evaluating `ArrayAccessExpression`:

```go
case *parser.ArrayAccessExpression:
    // Check built-in functions first
    if result, ok := interp.callBuiltinFunc(e.Name, e.Indices); ok {
        return result, nil
    }
    // Check user-defined functions (FN prefix, from Task 7)
    if strings.HasPrefix(e.Name, "FN") {
        return interp.callUserFunc(e.Name, e.Indices)
    }
    // Otherwise it's an array access
    return interp.getArrayElement(e.Name, e.Indices)
```

### Built-in Functions

```go
var builtinFuncs = map[string]func(args []Value) (Value, error){
    "INT": func(args []Value) (Value, error) {
        return NumValue(math.Floor(args[0].NumVal)), nil
    },
    "FIX": ...,  // math.Trunc
    "ABS": ...,  // math.Abs
    "SGN": ...,  // -1, 0, or 1
    "SQR": ...,  // math.Sqrt
    "SIN": ...,  // math.Sin
    "COS": ...,  // math.Cos
    "TAN": ...,  // math.Tan
    "ATN": ...,  // math.Atan
    "LOG": ...,  // math.Log
    "EXP": ...,  // math.Exp
    "RND": ...,  // rand.Float64 (ignore argument for now)
}
```

### RANDOMIZE

```go
type RandomizeStatement struct {
    Seed Expression // nil = use fixed seed or prompt
}
```

Grammar: `| RANDOMIZE expression { ... }` and `| RANDOMIZE { ... }`

Interpreter: seed the RNG with the given value, or with a fixed default.

### Tests

```go
"10 PRINT INT(3.7)\n" → "3\n"
"10 PRINT INT(-3.2)\n" → "-4\n"
"10 PRINT ABS(-5)\n" → "5\n"
"10 PRINT SQR(16)\n" → "4\n"
"10 PRINT SGN(-5)\n" → "-1\n"
"10 PRINT SGN(0)\n" → "0\n"
"10 PRINT SGN(5)\n" → "1\n"

// RND produces value between 0 and 1
"10 RANDOMIZE 42\n20 X = RND(1)\n30 IF X > 0 AND X < 1 THEN PRINT \"ok\"\n" → "ok\n"
```

- [ ] Add built-in function dispatch table
- [ ] Implement all 12 math functions
- [ ] Add RANDOMIZE statement
- [ ] Write tests for each function
- [ ] Commit

---

## Verification

After all tasks:

1. `make generate && go test ./... -v` — all tests pass
2. Run a real program that exercises most features:

```basic
10 REM Multiplication table
20 DIM T(10,10)
30 FOR I = 1 TO 10
40 FOR J = 1 TO 10
50 T(I,J) = I * J
60 NEXT J
70 NEXT I
80 REM Print header
90 PRINT "  ";
100 FOR J = 1 TO 10
110 PRINT TAB(J*4); J;
120 NEXT J
130 PRINT
140 REM Print rows
150 FOR I = 1 TO 10
160 PRINT I;
170 FOR J = 1 TO 10
180 PRINT TAB(J*4); T(I,J);
190 NEXT J
200 PRINT
210 NEXT I
```

3. Run a program using READ/DATA:

```basic
10 REM Calculate average
20 READ N
30 DIM A(N)
40 FOR I = 1 TO N
50 READ A(I)
60 NEXT I
70 S = 0
80 FOR I = 1 TO N
90 S = S + A(I)
100 NEXT I
110 PRINT "Average ="; S / N
120 DATA 5
130 DATA 10, 20, 30, 40, 50
```

Expected output: `Average = 30`
