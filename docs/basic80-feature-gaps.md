# BASIC-80 Feature Gap Analysis

Reference: BASIC-80 (MBASIC) Reference Manual, Release 5.0+

## Currently Implemented

- `PRINT` (single expression + newline)
- `GOTO`, `GOSUB`/`RETURN`
- `IF`/`THEN`/`ELSE`
- `LET` (explicit and implicit assignment)
- `INPUT` (with optional prompt)
- `FOR`/`NEXT`/`STEP`/`TO`
- `END`
- Arithmetic: `+` `-` `*` `/`
- Comparisons: `=` `<>` `<` `>` `<=` `>=`
- Logical: `AND` `OR` `NOT`
- String concatenation: `+`
- String variables: `A$` naming convention
- Parenthesized expressions
- Unary minus
- Line numbers
- Decimal and integer number literals
- Quoted string literals

## Tier 1: Core Language Gaps

Features needed to write real BASIC programs.

### PRINT Formatting

Current PRINT only supports a single expression followed by a newline. BASIC-80 PRINT is much richer:

- **Semicolon (`;`)**: Suppresses spacing. Next item prints immediately after the previous one. A trailing `;` suppresses the newline at end of statement.
- **Comma (`,`)**: Advances to the next 14-column print zone. A trailing `,` suppresses the newline.
- **Multiple expressions**: `PRINT "X ="; X; "Y ="; Y`
- **Bare PRINT**: `PRINT` with no arguments outputs a blank line (just newline).
- **`TAB(n)`**: Moves cursor to column n within a PRINT statement.
- **`SPC(n)`**: Outputs n spaces within a PRINT statement.

Examples:
```basic
10 PRINT "Hello"; " "; "World"   ' no extra spacing: Hello World
20 PRINT "A",                     ' prints A, moves to col 14, no newline
30 PRINT "B"                      ' prints B on same line at col 14
40 PRINT                          ' blank line
50 PRINT TAB(20); "Centered"      ' prints at column 20
60 PRINT "X ="; X; TAB(20); "Y ="; Y
```

### REM (Comments)

Syntax: `REM any text until end of line`

The REM statement and everything after it on the line is ignored. Essential for writing readable programs.

```basic
10 REM This is a comment
20 PRINT "Hello"
```

### READ / DATA / RESTORE

Inline data storage — one of the most common BASIC patterns.

- `DATA` stores comma-separated constants in program lines
- `READ` assigns the next DATA value to a variable
- `RESTORE` resets the DATA pointer back to the first DATA item

Syntax:
```basic
10 READ A, B, C
20 DATA 10, 20, 30
30 RESTORE
40 READ X       ' X = 10 again
```

DATA statements can appear anywhere in the program. The interpreter scans all DATA statements in line-number order before execution to build a sequential data list.

### DIM (Arrays)

Syntax: `DIM varname(size)` or `DIM varname(rows, cols)`

- Declares arrays with specified dimensions
- Default subscript base is 0 (so `DIM A(10)` creates 11 elements: 0..10)
- Arrays not explicitly DIMmed default to max subscript 10
- String arrays: `DIM A$(20)`
- Multi-dimensional: `DIM M(3,4)`
- Array element access: `A(I)` or `M(I,J)` — these look like function calls syntactically

```basic
10 DIM A(100)
20 FOR I = 0 TO 100
30 A(I) = I * I
40 NEXT I
50 PRINT A(50)    ' prints 2500
```

### ON...GOTO / ON...GOSUB

Computed branching — selects a target based on expression value.

Syntax:
```basic
ON expression GOTO line1, line2, line3, ...
ON expression GOSUB line1, line2, line3, ...
```

If expression = 1, branches to line1. If 2, to line2. Etc. If out of range, falls through to next line.

```basic
10 INPUT "Choice (1-3)"; C
20 ON C GOTO 100, 200, 300
30 PRINT "Invalid"
40 END
100 PRINT "One": END
200 PRINT "Two": END
300 PRINT "Three": END
```

### WHILE...WEND

Pre-test loop — an alternative to FOR/NEXT for non-counted loops.

Syntax:
```basic
WHILE expression
  ' loop body
WEND
```

Loops while expression is truthy. WEND jumps back to the corresponding WHILE.

```basic
10 X = 1
20 WHILE X <= 100
30 PRINT X
40 X = X * 2
50 WEND
```

### DEF FN (User-Defined Functions)

Single-line function definitions.

Syntax: `DEF FNname(param) = expression`

- Function name must start with `FN`
- Single expression body (no multi-line)
- Can have 0 or more parameters

```basic
10 DEF FNSQUARE(X) = X * X
20 DEF FNHYP(A,B) = SQR(FNSQUARE(A) + FNSQUARE(B))
30 PRINT FNSQUARE(5)     ' 25
40 PRINT FNHYP(3, 4)     ' 5
```

## Tier 2: Operators and Math Functions

### Missing Operators

- **`^`** (exponentiation): `2^8` = 256. Right-associative: `2^3^2` = `2^(3^2)` = 512.
- **`\`** (integer division): Operands rounded to integers, result truncated. `7\2` = 3.
- **`MOD`** (modulus): Integer remainder. `7 MOD 2` = 1. Operands rounded to integers.

### Math Functions (Built-in)

| Function | Description | Example |
|----------|-------------|---------|
| `INT(x)` | Floor — largest integer <= x | `INT(3.7)` = 3, `INT(-3.2)` = -4 |
| `FIX(x)` | Truncate toward zero | `FIX(3.7)` = 3, `FIX(-3.2)` = -3 |
| `ABS(x)` | Absolute value | `ABS(-5)` = 5 |
| `SGN(x)` | Sign: -1, 0, or 1 | `SGN(-5)` = -1 |
| `SQR(x)` | Square root | `SQR(16)` = 4 |
| `RND(x)` | Random number 0..1 | `RND(1)` returns next random |
| `SIN(x)` | Sine (radians) | |
| `COS(x)` | Cosine (radians) | |
| `TAN(x)` | Tangent (radians) | |
| `ATN(x)` | Arctangent (radians) | |
| `LOG(x)` | Natural logarithm | `LOG(1)` = 0 |
| `EXP(x)` | e raised to x | `EXP(1)` = 2.71828... |

`RANDOMIZE` statement seeds the RNG. `RANDOMIZE` with no argument prompts for seed. `RANDOMIZE n` uses n as seed.

## Tier 3: String Functions

| Function | Description | Example |
|----------|-------------|---------|
| `LEN(s$)` | String length | `LEN("ABC")` = 3 |
| `LEFT$(s$,n)` | First n characters | `LEFT$("HELLO",3)` = "HEL" |
| `RIGHT$(s$,n)` | Last n characters | `RIGHT$("HELLO",3)` = "LLO" |
| `MID$(s$,p,n)` | Substring from position p, length n | `MID$("HELLO",2,3)` = "ELL" |
| `CHR$(n)` | Character from ASCII code | `CHR$(65)` = "A" |
| `ASC(s$)` | ASCII code of first character | `ASC("A")` = 65 |
| `STR$(n)` | Convert number to string | `STR$(42)` = " 42" |
| `VAL(s$)` | Convert string to number | `VAL("42")` = 42 |
| `INSTR(s$,t$)` | Find substring position | `INSTR("HELLO","LL")` = 3 |
| `SPACE$(n)` | String of n spaces | |
| `STRING$(n,c)` | String of n copies of character c | |

## Tier 4: Advanced Features

- `PRINT USING` — formatted output with format strings
- `STOP` — halt execution (like END but prints "Break in line N")
- `SWAP A, B` — swap two variables
- `ON ERROR GOTO` / `RESUME` — error handling
- `CLEAR` — reset all variables
- `OPTION BASE 1` — set array base to 1
- File I/O: `OPEN`, `CLOSE`, `PRINT#`, `INPUT#`, `LINE INPUT#`, `EOF()`, `LOC()`, `LOF()`
- `XOR`, `EQV`, `IMP` — bitwise logical operators
- `PEEK()` / `POKE` — memory access
- `DEF USR` / `USR()` / `CALL` — assembly language interface
- `DEFINT`/`DEFSNG`/`DEFDBL`/`DEFSTR` — default variable types
- `COMMON` / `CHAIN` — program chaining
- `:` (colon) — multiple statements per line
- `LINE INPUT` — read entire line including commas
- `INKEY$` — non-blocking keyboard read
