# BASIC-80 Feature Gap Analysis

Reference: BASIC-80 (MBASIC) Reference Manual, Release 5.0+

## Currently Implemented

### Core Language
- `PRINT` with semicolon, comma, multiple expressions, bare PRINT
- `PRINT USING` — formatted output with format strings
- `GOTO`, `GOSUB`/`RETURN`
- `IF`/`THEN`/`ELSE` (with compound statements in branches)
- `LET` (explicit and implicit assignment)
- `INPUT` (with optional prompt)
- `LINE INPUT` — read entire line including commas
- `FOR`/`NEXT`/`STEP`/`TO`
- `WHILE`/`WEND`
- `ON...GOTO` / `ON...GOSUB`
- `ON ERROR GOTO` / `RESUME` / `RESUME NEXT` / `RESUME linenum`
- `READ` / `DATA` / `RESTORE`
- `DIM` (arrays, multi-dimensional)
- `DEF FN` (user-defined functions, 0+ params)
- `REM` (comments)
- `END`, `STOP`
- `SWAP A, B`
- `CLS` (clear screen via ANSI escape)
- `RANDOMIZE` [seed]
- `:` (colon) — multiple statements per line
- `CHAIN "filename" [, linenum]` — load and run another program
- `COMMON var1, var2` — preserve variables across CHAIN
- `%INCLUDE "filename"` — preprocessor file inclusion

### Operators
- Arithmetic: `+` `-` `*` `/` `^` `\` `MOD`
- Comparisons: `=` `<>` `<` `>` `<=` `>=`
- Logical: `AND` `OR` `NOT` `XOR` `EQV` `IMP`
- String concatenation: `+`
- Unary minus, unary plus
- `CLEAR` — reset all variables, arrays, and user functions (optional args accepted but ignored)

### Built-in Functions

#### Math
`INT`, `FIX`, `ABS`, `SGN`, `SQR`, `RND`, `SIN`, `COS`, `TAN`, `ATN`, `LOG`, `EXP`

#### String
`LEN`, `LEFT$`, `RIGHT$`, `MID$`, `CHR$`, `ASC`, `STR$`, `VAL`, `INSTR`, `SPACE$`, `STRING$`, `INPUT$`

#### Print
`TAB(n)`, `SPC(n)`

### Other
- Line numbers
- Decimal and integer number literals
- Quoted string literals
- String variables (`A$` naming convention)
- Parenthesized expressions
- `/dev/tty` input when source piped via stdin

## Remaining Gaps

### Easy to Implement
- `OPTION BASE 1` — set array lower bound to 1 instead of 0

### Medium Effort
- `DEFINT`/`DEFSNG`/`DEFDBL`/`DEFSTR` — default variable type declarations (mostly cosmetic since interpreter uses float64 for all numbers)
- `INKEY$` — non-blocking keyboard read (requires terminal raw mode)

### Significant Effort
- File I/O: `OPEN`, `CLOSE`, `PRINT#`, `INPUT#`, `LINE INPUT#`, `EOF()`, `LOC()`, `LOF()`

### Not Applicable
- `PEEK()` / `POKE` — memory access (no memory model)
- `DEF USR` / `USR()` / `CALL` — assembly language interface (no native code)
