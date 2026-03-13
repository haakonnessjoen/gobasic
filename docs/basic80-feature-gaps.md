# BASIC-80 Feature Gap Analysis

Reference: BASIC-80 (MBASIC) Reference Manual, Release 5.0+

## Currently Implemented

### Core Language
- `PRINT` with semicolon, comma, multiple expressions, bare PRINT, juxtaposed items (no separator)
- `PRINT USING` — formatted output with format strings, trailing semicolon suppresses newline
- `GOTO`, `GOSUB`/`RETURN`
- `IF`/`THEN`/`ELSE` (with compound statements in branches)
- `LET` (explicit and implicit assignment)
- `INPUT` (with optional prompt, semicolon or comma delimiter, multiple variables with re-prompting)
- `LINE INPUT` — read entire line including commas
- `FOR`/`NEXT`/`STEP`/`TO`
- `WHILE`/`WEND`
- `ON...GOTO` / `ON...GOSUB`
- `ON ERROR GOTO` / `RESUME` / `RESUME NEXT` / `RESUME linenum` / `ERROR n` / `ERR` / `ERL`
- `READ` / `DATA` / `RESTORE` (including unquoted DATA strings, array element targets)
- `DIM` (arrays, multi-dimensional)
- `DEF FN` (user-defined functions, 0+ params)
- `REM` (comments)
- `'` (apostrophe) — comment shorthand, equivalent to REM
- `END`, `STOP`, `SYSTEM`
- `SWAP A, B`
- `CLS` (clear screen via ANSI escape)
- `RANDOMIZE` [seed]
- `:` (colon) — multiple statements per line, trailing colon allowed
- `CHAIN "filename" [, linenum]` — load and run another program
- `COMMON var1, var2` — preserve variables across CHAIN
- `CLEAR` — reset all variables, arrays, and user functions (optional args accepted but ignored)
- `WRITE` — comma-delimited output with quoted strings
- `WRITE#` — write to file handle
- `OPEN filename FOR INPUT/OUTPUT/APPEND AS #n`
- `CLOSE [#n]`
- `DEFINT`/`DEFSNG`/`DEFDBL`/`DEFSTR` — parsed and accepted (no-op, interpreter uses dynamic typing)
- `%INCLUDE "filename"` — preprocessor file inclusion

### Operators
- Arithmetic: `+` `-` `*` `/` `^` `\` `MOD`
- Comparisons: `=` `<>` `<` `>` `<=` `>=` (plus `=>` `=<` alternate forms)
- Logical: `AND` `OR` `NOT` `XOR` `EQV` `IMP`
- String concatenation: `+`
- Unary minus, unary plus

### Built-in Functions

#### Math
`INT`, `FIX`, `ABS`, `SGN`, `SQR`, `RND`, `SIN`, `COS`, `TAN`, `ATN`, `LOG`, `EXP`, `INP`, `POS`, `CINT`, `CSNG`, `CDBL`

#### String
`LEN`, `LEFT$`, `RIGHT$`, `MID$`, `CHR$`, `ASC`, `STR$`, `VAL`, `INSTR`, `SPACE$`, `STRING$`, `INPUT$`, `OCT$`, `HEX$`

#### Print
`TAB(n)`, `SPC(n)`

### Lexer Features
- Line numbers
- Decimal, integer, and scientific notation number literals (1E10, 1.5E-3)
- Leading decimal point (.5)
- Number type suffixes (`!`, `#`, `%`) — consumed and ignored
- Quoted string literals (unterminated strings end at line break)
- String variables (`A$` naming convention)
- Long variable names (EFFORTCOUNT, PRIMECOUNT)
- Keyword splitting (FORI → FOR I, IGOTO → I GOTO)
- CP/M EOF marker (0x1A) treated as whitespace
- BASIC-80 number formatting in PRINT (leading space for positive, trailing space)

### Other
- Parenthesized expressions
- `/dev/tty` input when source piped via stdin
- `-t`/`--terminal` flag for CP/M terminal emulation (H19/Z19 escape sequences → ANSI)

## Remaining Gaps

### Easy to Implement
- `OPTION BASE 1` — set array lower bound to 1 instead of 0
- `LPRINT` / `LPOS` — printer output (could map to stderr or file)
- `LPRINT` / `LPOS` — printer output (could map to stderr or file)

### Medium Effort
- `INKEY$` — non-blocking keyboard read (requires terminal raw mode)
- `MID$` statement (left-hand side assignment: `MID$(A$,2,3) = "xyz"`)
- `LSET` / `RSET` — left/right justify strings in fixed-length fields
- `FIELD` / `GET` / `PUT` — random-access file I/O buffer management

### Significant Effort
- File I/O: `OPEN`, `CLOSE`, `PRINT#`, `INPUT#`, `LINE INPUT#`, `EOF()`, `LOC()`, `LOF()`

### Not Applicable
- `PEEK()` / `POKE` — memory access (no memory model)
- `DEF USR` / `USR()` / `CALL` — assembly language interface (no native code)
- `VARPTR` — variable memory address
- `WAIT` — port I/O wait
