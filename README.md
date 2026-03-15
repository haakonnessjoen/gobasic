# gobasic

A BASIC-80 (MBASIC 5.2) interpreter and native compiler written in Go by [Claude Code](https://claude.ai/claude-code).

gobasic aims to support as much as possible of the BASIC-80/MBASIC language as documented in the [BASIC-80 Reference Manual](https://archive.org/details/BASIC-80_MBASIC_Reference_Manual). The interpreter currently covers approximately 92% of the language. There is also a native compiler that generates standalone macOS ARM64 executables, currently covering approximately 77% of the language (37 of 56 statement types, all arithmetic/logical operators, and 25+ built-in functions).

## Building

Requires Go 1.25+ and `goyacc` (for parser generation).

```
make build
```

This runs `goyacc` to generate the parser from `parser/parser.y`, then builds the `gobasic` binary.

## Usage

### Interpreter

```
./gobasic program.bas
```

Read from stdin:

```
cat program.bas | ./gobasic
```

### CP/M Terminal Emulation

For programs that use H19/Z19 escape sequences (common in CP/M-era BASIC programs):

```
./gobasic -t program.bas
```

### Native Compiler (macOS ARM64)

Compile a BASIC program to a standalone executable:

```
./gobasic -g darwin-arm64 -o program program.bas
codesign -s - program
./program
```

The `-heap` flag sets the string heap size in bytes (default 8KB):

```
./gobasic -g darwin-arm64 -heap 16384 -o program program.bas
```

## Example

```basic
10 INPUT "ENTER A NUMBER"; X,Y
20 IF X > 10 THEN PRINT "X GREATER THAN 10" ELSE PRINT "X 10 OR LESS"
30 IF Y > 10 THEN PRINT "Y GREATER THAN 10" ELSE PRINT "Y 10 OR LESS"
40 END
```

## Interpreter Features

### Statements

`PRINT`, `PRINT USING`, `PRINT #`, `INPUT`, `INPUT #`, `LINE INPUT`, `LINE INPUT #`, `GOTO`, `GOSUB`/`RETURN`, `IF`/`THEN`/`ELSE`, `LET`, `FOR`/`NEXT`/`STEP`, `WHILE`/`WEND`, `ON...GOTO`, `ON...GOSUB`, `ON ERROR GOTO`, `RESUME`, `ERROR`, `READ`/`DATA`/`RESTORE`, `DIM`, `OPTION BASE`, `ERASE`, `DEF FN`, `REM`, `END`, `STOP`, `SYSTEM`, `SWAP`, `CLS`, `RANDOMIZE`, `CHAIN`, `COMMON`, `CLEAR`, `WRITE`, `WRITE #`, `LPRINT`, `TRON`/`TROFF`, `MID$` assignment, `DEFINT`/`DEFSNG`/`DEFDBL`/`DEFSTR`

### File I/O

`OPEN` (old-style and new-style), `CLOSE`, `FIELD`, `LSET`/`RSET`, `PUT`, `GET`

### Operators

Arithmetic (`+`, `-`, `*`, `/`, `^`, `\`, `MOD`), comparison (`=`, `<>`, `<`, `>`, `<=`, `>=`), logical (`AND`, `OR`, `NOT`, `XOR`, `EQV`, `IMP`), string concatenation (`+`), unary minus/plus

### Functions

**Math:** `INT`, `FIX`, `ABS`, `SGN`, `SQR`, `RND`, `SIN`, `COS`, `TAN`, `ATN`, `LOG`, `EXP`, `CINT`, `CSNG`, `CDBL`

**String:** `LEN`, `LEFT$`, `RIGHT$`, `MID$`, `CHR$`, `ASC`, `STR$`, `VAL`, `INSTR`, `SPACE$`, `STRING$`, `INPUT$`, `OCT$`, `HEX$`

**File I/O:** `EOF`, `LOC`, `LOF`, `CVI`, `CVS`, `CVD`, `MKI$`, `MKS$`, `MKD$`

**Print:** `TAB`, `SPC`

### Other

- `%INCLUDE "filename"` preprocessor directive
- Hex (`&HFF`) and octal (`&O77`) literals
- Scientific notation (`1.5E-3`)
- Number type suffixes (`!`, `#`, `%`)
- Long variable names
- Keyword splitting (`FORI` -> `FOR I`)
- CP/M EOF marker handling
- BASIC-80 number formatting (leading space for positive numbers)

## Native Compiler Features (darwin-arm64)

The compiler generates standalone Mach-O ARM64 binaries with no runtime dependencies. All runtime support (number formatting, string operations, math functions, PRNG, file I/O) is emitted as inline ARM64 machine code — no libc or dylib linkage.

### Statements

`PRINT`, `PRINT USING`, `PRINT #`, `INPUT`, `INPUT #`, `LINE INPUT`, `LINE INPUT #`, `GOTO`, `GOSUB`/`RETURN`, `IF`/`THEN`/`ELSE`, `LET`, `FOR`/`NEXT`/`STEP`, `WHILE`/`WEND`, `ON...GOTO`, `ON...GOSUB`, `ON ERROR GOTO`, `RESUME`, `ERROR`, `READ`/`DATA`/`RESTORE`, `DIM`, `OPTION BASE`, `DEF FN`, `REM`, `END`, `STOP`, `CLS`, `SWAP`, `RANDOMIZE`, `OPEN`/`CLOSE` (sequential I/O)

### Operators

Arithmetic (`+`, `-`, `*`, `/`, `^`, `\`, `MOD`), comparison (`=`, `<>`, `<`, `>`, `<=`, `>=`), logical (`AND`, `OR`, `NOT`, `XOR`, `EQV`, `IMP`), string concatenation (`+`), unary minus

### Functions

**Math:** `INT`, `ABS`, `SGN`, `SQR`, `RND`, `SIN`, `COS`, `TAN`, `ATN`, `LOG`, `EXP`

**String:** `LEN`, `LEFT$`, `RIGHT$`, `MID$`, `CHR$`, `ASC`, `STR$`, `VAL`, `INSTR`, `SPACE$`, `STRING$`, `INKEY$`

**File I/O:** `EOF`

**Print:** `TAB`, `SPC`

### Not Yet Supported

`CHAIN`/`COMMON`, `ERASE`, `LPRINT`, `WRITE`/`WRITE #`, `MID$` assignment, random-access file I/O (`FIELD`, `LSET`/`RSET`, `PUT`, `GET`), `TRON`/`TROFF`, `FIX`, `CINT`/`CSNG`/`CDBL`, `INPUT$`, `OCT$`/`HEX$`, `LOC`/`LOF`, `PEEK`/`POKE`

## Project Structure

```
cmd/gobasic/     Main entry point
lexer/           Tokenizer
parser/          Yacc-based parser and AST definitions
interpreter/     Tree-walking interpreter
codegen/         ARM64 native code generator and Mach-O writer
terminal/        CP/M terminal emulation (H19/Z19 -> ANSI)
examples/        Example BASIC programs
docs/            Reference documentation
```

## Testing

```
make test
```
