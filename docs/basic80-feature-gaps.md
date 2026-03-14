# BASIC-80 Feature Gap Analysis

Reference: BASIC-80 (MBASIC) Reference Manual, Release 5.0+

Estimated coverage: ~96-97% of functional features (excluding IDE/shell and hardware commands).

## Currently Implemented

### Core Language
- `PRINT` with semicolon, comma, multiple expressions, bare PRINT, juxtaposed items (no separator)
- `PRINT USING` — formatted output with all format characters: `!`, `\ \`, `&`, `#`, `.`, `+`, `-`, `**`, `$$`, `**$`, `,`, `^^^^`, `_`
- `PRINT #n, items` — output to file
- `PRINT #n, USING format$; items` — formatted output to file
- `INPUT` (with optional prompt, semicolon or comma delimiter, multiple variables with re-prompting)
- `INPUT #n, var_list` — read from file (comma-separated, strips quotes from WRITE# output)
- `LINE INPUT` — read entire line including commas
- `LINE INPUT #n, var$` — read entire line from file
- `GOTO`, `GOSUB`/`RETURN`
- `IF`/`THEN`/`ELSE` (with compound statements in branches, nested IF)
- `LET` (explicit and implicit assignment)
- `FOR`/`NEXT`/`STEP`/`TO`
- `NEXT var1, var2` — close multiple loops in one statement
- `WHILE`/`WEND`
- `ON...GOTO` / `ON...GOSUB`
- `ON ERROR GOTO` / `RESUME` / `RESUME NEXT` / `RESUME linenum` / `ERROR n` / `ERR` / `ERL`
- `READ` / `DATA` / `RESTORE [line#]` (including unquoted DATA strings, array element targets, targeted restore)
- `DIM` (arrays, multi-dimensional)
- `OPTION BASE 0` / `OPTION BASE 1` — set array lower bound
- `ERASE array1, array2` — remove arrays from memory (allows re-DIM)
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
- `WRITE #n` — write to file handle
- `LPRINT` / `LPRINT USING` — printer output (mapped to stderr)
- `TRON` / `TROFF` — execution trace (prints `[linenum]` as each line executes)
- `POKE addr, val` — accepted as no-op
- `WIDTH` / `NULL` — accepted as no-ops
- `MID$(var$, start [, len]) = expr` — in-place substring assignment
- `DEFINT`/`DEFSNG`/`DEFDBL`/`DEFSTR` — parsed and accepted (no-op, interpreter uses dynamic typing)
- `%INCLUDE "filename"` — preprocessor file inclusion

### File I/O
- `OPEN filename FOR INPUT/OUTPUT/APPEND/RANDOM AS #n [LEN = reclen]` — new-style OPEN
- `OPEN "mode", #n, "filename" [, reclen]` — old-style OPEN (mode letters I/O/R/A)
- `CLOSE [#n1 [, #n2 ...]]` — close one, multiple, or all files
- `FIELD #n, width AS var$, ...` — allocate random-access file buffer fields
- `LSET var$ = expr` / `RSET var$ = expr` — left/right-justify in field buffer
- `PUT #n [, record]` — write random-access record
- `GET #n [, record]` — read random-access record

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

#### File I/O
`EOF(n)`, `LOC(n)`, `LOF(n)`

#### Type Conversion (Random-Access File)
`CVI`, `CVS`, `CVD`, `MKI$`, `MKS$`, `MKD$`

#### Print
`TAB(n)`, `SPC(n)`

#### Stubs (return default values)
`PEEK(addr)` → 0, `FRE(expr)` → 65536, `LPOS(x)` → 0

### Lexer Features
- Line numbers
- Decimal, integer, and scientific notation number literals (1E10, 1.5E-3)
- Leading decimal point (.5)
- Hex literals (`&HFF`, `&hff`)
- Octal literals (`&O77`, `&o77`, `&77`)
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

### Quick Wins
- `KILL "filename"` — delete a file from disk (just `os.Remove()`)
- `NAME "old" AS "new"` — rename a file on disk (just `os.Rename()`)
- `INSTR(I, X$, Y$)` — 3-argument form with start position offset (currently only 2-arg `INSTR(X$, Y$)` supported)
- `D` exponent in number literals — `1.09D-06` as double-precision scientific notation (lexer currently only handles `E`/`e`)

### Small Effort
- `INPUT$(n, #filenum)` — read n characters from an open file (currently only keyboard input supported)
- `CHAIN ... ALL` — pass all variables to chained program without COMMON (currently only COMMON variables are passed)
- `LSET`/`RSET` with non-fielded string variables — left/right-justify a string within its current length (manual documents this use case for formatting output)

### Medium Effort
- `INKEY$` — non-blocking keyboard read (requires terminal raw mode)
- `CONT` — continue execution after STOP (would need to preserve interpreter state)
- `CHAIN MERGE "filename"` — merge-load overlay and chain (requires merging program lines)
- `CHAIN ... DELETE range` — delete line range after chain merge

### Not Applicable / Low Priority
- `PEEK()` / `POKE` — stubbed (POKE is no-op, PEEK returns 0)
- `DEF USR` / `USR()` / `CALL` — assembly language interface (no native code)
- `VARPTR` — variable memory address
- `WAIT` / `OUT` — port I/O
- `AUTO` / `DELETE` / `EDIT` / `LIST` / `LLIST` / `LOAD` / `MERGE` / `NEW` / `RENUM` / `RUN` / `SAVE` — IDE/shell commands (not needed in batch interpreter)
- `CLOAD` / `CSAVE` / `MOTOR` — cassette tape operations
