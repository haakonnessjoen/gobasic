# Codegen Feature Expansion: ARM64 Binary Generation

**Date**: 2026-03-15
**Scope**: Add arrays, control flow, string/math functions, error handling, and file I/O to the codegen system that generates ARM64 Mach-O binaries from BASIC-80/MBASIC programs.

## Current State

The codegen (`codegen/darwin_arm64.go`, 1844 lines) is a two-pass compiler producing self-contained Mach-O ARM64 binaries with no external dependencies. It supports ~15 of 59 AST statement types: PRINT, LET, IF/THEN/ELSE, FOR/NEXT, GOTO, GOSUB/RETURN, INPUT, LINE INPUT, END, STOP, REM, and compound statements. Arithmetic (+, -, \*, /, \\, MOD), comparison, logical (AND, OR, NOT), and string operations (MID$, LEFT$, RIGHT$, CHR$, STRING$, SPACE$, LEN, ASC, concatenation) are implemented.

Runtime support is inline: subroutines for printnum, readline, and atof are emitted directly into the binary. Memory uses a bump allocator (X21) off a heap base (X20), with rodata addressed via X19.

## Decisions

- **Bottom-up implementation order**: operators/functions first, then statements, then subsystems.
- **File structure**: Extract runtime subroutines into `runtime_arm64.go`. Statement/expression compilation stays in `darwin_arm64.go`.
- **Arrays**: Arbitrary dimensions, compile-time unrolled index calculation (Horner's method).
- **DEF FN**: Single-expression only (MBASIC-compatible).
- **File I/O**: Sequential only (OPEN INPUT/OUTPUT/APPEND, PRINT#, INPUT#, LINE INPUT#, CLOSE, EOF).
- **Error handling**: Full — ON ERROR GOTO, RESUME, RESUME NEXT, RESUME \<line\>, ERROR statement, ERR/ERL variables.
- **RND**: MBASIC-compatible argument semantics (positive=next, zero=repeat, negative=reseed), plus RANDOMIZE statement. Note: the PRNG algorithm (xorshift64) differs from MBASIC's internal LCG, so identical seeds will produce different sequences. Semantic compatibility only, not sequence compatibility.

## Architecture

### File Structure

```
codegen/
  darwin_arm64.go    -- orchestrator, passes, statement/expression compilation
  runtime_arm64.go   -- NEW: runtime subroutine emitters (pow, sin, cos, exp, log,
                        rnd, val, instr, sprintnum, printusing, error_dispatch,
                        readlineFile, plus existing printnum, readline, atof, oom)
  arm64enc.go        -- ARM64 instruction encoders (extended with ~15 new encoders)
  macho.go           -- Mach-O binary writer (unchanged)
  codegen_test.go    -- tests (extended per phase)
```

### Compiler Struct Extensions

```go
type basicARM64Gen struct {
    // ... existing fields ...

    // Arrays
    arrays     map[string]arrayInfo  // name -> descriptor
    optionBase int                   // 0 or 1

    // WHILE/WEND
    whileStack []whileInfo           // {checkAddr, exitPatch}

    // READ/DATA
    dataValues []dataEntry           // collected from all DATA statements
    dataPtr    int                   // heap offset for current READ index

    // DEF FN
    defFns map[string]defFnInfo      // name -> {params, body}

    // Error handling
    errorTarget    int               // heap offset for ON ERROR GOTO target
    errCode        int               // heap offset for ERR variable
    errLine        int               // heap offset for ERL variable
    resumeAddr     int               // heap offset for retry address
    resumeNextAddr int               // heap offset for next-line address
    lineTable      []lineTableEntry  // for runtime line lookup

    // File I/O
    fileTable int                    // heap offset for fd table (3 slots x 32 bytes)

    // RND
    rndState    int                  // heap offset for PRNG state (8 bytes)
    rndLastVal  int                  // heap offset for last RND value (8 bytes)

    // New subroutine addresses + patch lists
    powAddr, powCalls           int, []int
    sinAddr, sinCalls           int, []int
    cosAddr, cosCalls           int, []int
    expAddr, expCalls           int, []int
    logAddr, logCalls           int, []int
    rndAddr, rndCalls           int, []int
    valAddr, valCalls           int, []int
    instrAddr, instrCalls       int, []int
    sprintnumAddr, sprintnumCalls int, []int
    printusingAddr, printusingCalls int, []int
    errorDispatchAddr, errorDispatchCalls int, []int
    readlineFileAddr, readlineFileCalls   int, []int
}
```

### Register Conventions (unchanged)

- **X19**: rodata base (callee-saved, set in prologue)
- **X20**: heap base (callee-saved, set in prologue)
- **X21**: string bump allocator (callee-saved, set in prologue)
- **D0**: numeric expression result / first FP argument
- **D1**: second FP operand
- **X9/X10**: string result (ptr/len)
- **X0-X3, X9-X15**: scratch (caller-saved)
- **SP**: hardware stack for temporaries and GOSUB return addresses

---

## Phase 1: Operators & Math Functions

Expression-level additions. No new statement types.

### 1.1 — `^` Operator (Power)

Runtime subroutine: `pow(D1=base, D0=exponent) -> D0`.

Algorithm:
1. Check if exponent is non-negative integer: FCVTZS to int, SCVTF back, FCMP with original. If equal, use exponentiation by squaring (iterative loop).
2. Otherwise: compute `exp(exponent * log(base))` using the EXP and LOG subroutines.
3. Special cases: `x^0 = 1`, `0^y = 0` (y>0), `0^0 = 1`, negative base with non-integer exponent produces error.

Called from `compileBinaryExpr` case `"^"`, replacing the current `os.Exit(1)`.

### 1.2 — XOR / EQV / IMP

Bitwise logical operators. No short-circuit evaluation.

Pattern (same for all three):
1. Evaluate left → D0, save to stack.
2. Evaluate right → D0, pop left → D1.
3. FCVTZS both to int64 (X9, X10).
4. Apply bitwise op:
   - **XOR**: `EOR X9, X9, X10`
   - **EQV**: `EOR X9, X9, X10; MVN X9, X9` (XNOR)
   - **IMP**: `MVN X9, X9; ORR X9, X9, X10` (NOT A OR B)
5. SCVTF result back to D0.

New ARM64 encoders: `encEor(sf, rd, rn, rm)`, `encOrn(sf, rd, rn, rm)`, `encOrrReg(sf, rd, rn, rm)`.

### 1.3 — Math Functions (Hardware)

Single ARM64 instruction each. Added as cases in `compileBuiltinNumeric`:

| Function | Instruction | Encoder |
|----------|------------|---------|
| `SQR(x)` | FSQRT D0, D0 | `encFsqrt(dd, dn)` |
| `INT(x)` | FRINTM D0, D0 | `encFrintm(dd, dn)` (round toward -inf, matches BASIC-80 floor) |
| `ABS(x)` | FABS D0, D0 | `encFabs(dd, dn)` |
| `SGN(x)` | FCMP D0,#0 + conditional selects | Produces -1.0, 0.0, or 1.0 |

### 1.4 — Math Functions (Software Subroutines)

Each is a BL-callable subroutine emitted in `runtime_arm64.go`. Argument in D0, result in D0. Uses D1-D5 as scratch, saves/restores callee-saved state via STP/LDP on entry/exit.

**SIN(x) / COS(x)**:
- Range-reduce x to [-pi, pi] by subtracting `round(x / (2*pi)) * 2*pi`. This naive reduction loses precision for |x| > ~2^26 due to floating-point cancellation, matching MBASIC's own precision limits. Acceptable for practical BASIC programs.
- COS implemented as a separate subroutine with its own range reduction (not via SIN(x+pi/2), to avoid double reduction issues). Uses the same Taylor structure but with even-power terms: `1 - x^2/2! + x^4/4! - x^6/6! + x^8/8! - x^10/10! + x^12/12!`.
- SIN: 7-term Taylor series: `x - x^3/3! + x^5/5! - x^7/7! + x^9/9! - x^11/11! + x^13/13!`
- Coefficients pre-stored in rodata as float64.
- Precision: ~15 digits for |x| < 2^26 (~6.7e7). Degrades for larger inputs.

**TAN(x)**: Call SIN, save result, call COS, FDIV.

**ATN(x)**:
- Range-reduce to [-1, 1] using identity: if |x|>1, ATN(x) = pi/2 - ATN(1/x).
- 9-term Chebyshev polynomial approximation on [-1, 1].
- Coefficients in rodata.

**EXP(x)**:
- Range-reduce: x = n*ln(2) + r, where n = round(x/ln2), |r| < ln(2)/2.
- Compute 2^n via bit manipulation: start with 1.0 (biased exponent 1023), FMOV to int64, add n (signed) to the exponent field bits (ADD X9, X9, X10 LSL #52 where X10 = n as signed int64), FMOV back to double. Works for both positive and negative n since adding a negative n decreases the biased exponent correctly (e.g., 1023 + (-5) = 1018, giving 2^-5). Clamp n to [-1022, 1023] to avoid denormals/infinity.
- Compute exp(r) via 7-term Taylor: `1 + r + r^2/2! + r^3/3! + r^4/4! + r^5/5! + r^6/6!`
- Result = 2^n * exp(r).

**LOG(x)**:
- Extract exponent e and mantissa m (FMOV to int, shift/mask exponent bits).
- log(x) = e*ln(2) + log(m) where m in [1, 2).
- Minimax polynomial on m: 6-term approximation of log(m) for m in [1, 2).
- Coefficients in rodata.

### 1.5 — RND / RANDOMIZE

**Heap allocation** (pass 1): 16 bytes — 8 for PRNG state, 8 for last generated value.

**RANDOMIZE statement compilation**:
- If seed expression present: `compileExpr(seed)` → D0, FCVTZS → X9, store to rndState.
- If no seed: store a fixed default seed (e.g., 4357) to rndState.

**RND(n) compilation** (in `compileBuiltinNumeric`):
- Evaluate argument → D0, FCVTZS → X9.
- BL rnd subroutine.

**rnd subroutine** (in `runtime_arm64.go`):
- X9 = argument as integer.
- If X9 < 0: take ABS, store as new seed in rndState, advance once, store to rndLastVal, return.
- If X9 = 0: load rndLastVal, return in D0.
- If X9 > 0: load rndState, apply xorshift64 (`x ^= x<<13; x ^= x>>7; x ^= x<<17`), store back, convert to [0,1) double (mask to 52-bit mantissa, OR with 1.0 exponent, subtract 1.0), store to rndLastVal, return in D0.

### 1.6 — VAL / INSTR

**VAL(str$)**:
- Compile string argument → (X9, X10).
- BL atof subroutine (already exists).
- If parse error (X0=1), set D0 = 0.0 (MBASIC returns 0 for unparseable strings).
- Result in D0.

**INSTR([start,] haystack$, needle$)**:
- Detect 2-arg vs 3-arg form at compile time from `len(args)`.
- 3-arg: evaluate start → int, save; evaluate haystack → (X9, X10), save; evaluate needle → (X9, X10).
- 2-arg: start = 1; evaluate haystack, save; evaluate needle.
- BL instr subroutine.

**instr subroutine** (in `runtime_arm64.go`):
- Inputs: X0=start (0-based), X1=haystack_ptr, X2=haystack_len, X3=needle_ptr, X4=needle_len.
- Brute-force scan: for each position i from start to haystack_len-needle_len, compare needle_len bytes.
- Return 1-based position in X0 (0 if not found), then SCVTF to D0.

### 1.7 — STR$ (completion)

Add `sprintnum` subroutine variant: same logic as printnum but writes to buffer at X9 instead of stdout syscall. Returns length in X10.

- Compile argument → D0.
- Allocate buffer space (bump X21 by max 24 bytes — enough for any formatted float).
- BL sprintnum.
- Result: X9 = buffer start, X10 = written length.

### 1.8 — New ARM64 Encoders

Add to `arm64enc.go`:

```
encFsqrt(dd, dn)      — FSQRT Dd, Dn
encFrintm(dd, dn)     — FRINTM Dd, Dn (floor)
encFabs(dd, dn)        — FABS Dd, Dn
encEor(sf, rd, rn, rm) — EOR Xd, Xn, Xm
encOrrReg(sf, rd, rn, rm) — ORR Xd, Xn, Xm
encOrn(sf, rd, rn, rm) — ORN Xd, Xn, Xm (NOT Xm OR Xn)
encMvn(sf, rd, rm)     — MVN Xd, Xm (alias for ORN Xd, XZR, Xm)
encLsl(sf, rd, rn, shift) — LSL via UBFM
encLsr(sf, rd, rn, shift) — LSR via UBFM
encAsr(sf, rd, rn, shift) — ASR via SBFM
encSdiv(sf, rd, rn, rm)   — SDIV (signed divide, for IMP/EQV on negative values;
                             also fix existing `\` and `MOD` to use SDIV instead of UDIV)
encMadd(sf, rd, rn, rm, ra) — MADD (for array index calculation)
encAndReg(sf, rd, rn, rm) — AND Xd, Xn, Xm (for bit manipulation in EXP/LOG)
encAndi(sf, rd, rn, immr, imms) — AND immediate (for exponent extraction)
```

---

## Phase 2: New Statement Types

### 2.1 — WHILE / WEND

```go
type whileInfo struct {
    checkAddr int  // instruction index of condition check
    exitPatch int  // instruction index of B.EQ placeholder
}
```

**WHILE compilation**:
1. Record checkAddr = current position.
2. `compileExpr(condition)` → D0.
3. FCMP D0, #0.0.
4. Emit B.EQ placeholder (exitPatch).
5. Push whileInfo onto whileStack.

**WEND compilation**:
1. Pop whileInfo. Error if stack empty.
2. Emit B back to checkAddr.
3. Patch exitPatch to current position.

**collectConstants**: Walk condition expression of WhileStatement.

### 2.2 — ON GOTO / ON GOSUB

**ON GOTO compilation**:
1. `compileExpr(expr)` → D0.
2. FCVTZS → X9 (1-based index).
3. Save X9 to stack (SUB SP, SP, #16; STR X9, [SP]).
4. For each target i (1..N):
   - Load X9 from stack (LDR X9, [SP]).
   - `CMP X9, #i`
   - `B.NE .skip_i` (forward branch, patched immediately — known offset)
   - Emit unconditional `B target_i`. If target already seen, emit `encB(offset)`. If forward, use existing `gotoPatch` mechanism (which patches unconditional `B`).
   - `.skip_i:` (patch B.NE to here)
5. Pop stack (ADD SP, SP, #16). Fall-through if out of range (MBASIC behavior).

This avoids needing conditional-branch patches to line targets — the conditional branch is always a short skip (known offset), and the actual line jump is always an unconditional `B` compatible with the existing `gotoPatch`.

**ON GOSUB compilation**:
Same index dispatch structure, but wraps in a single GOSUB frame:
1. Before the dispatch chain: ADR X0, return_point (placeholder, patched later); SUB SP, SP, #16; STR X0, [SP]. This pushes the shared return address once.
2. Save the index X9 to a second stack slot (SUB SP, SP, #16; STR X9, [SP]).
3. For each target i (1..N): same CMP/B.NE/B pattern as ON GOTO above, but targeting GOSUB subroutine lines. The unconditional `B target_i` uses `gotoPatch` for forward references.
4. Pop index stack slot (ADD SP, SP, #16).
5. Fall-through (out of range): pop the return address frame (ADD SP, SP, #16) and continue. This undoes the GOSUB push since no branch was taken.
6. After all branches + fall-through: emit the shared return_point label. Patch the ADR from step 1 to point here (same pattern as existing compileGosub).

RETURN from any of the targets pops the single return-address frame pushed in step 1.

### 2.3 — READ / DATA / RESTORE

**Pass 1 — DATA collection**:
```go
type dataEntry struct {
    isString bool
    strRef   stringRef  // for strings: rodata offset/length
    numOff   int        // for numbers: rodata offset of float64
    lineNum  int        // source line (for RESTORE line#)
}
```

Walk all program lines. For each DataStatement, evaluate values:
- StringLiteral → addString, record as string entry.
- NumberLiteral → addFloat64, record as numeric entry.

Build a DATA table in rodata: 16 bytes per entry.
- Byte 0-7: type tag (0=number, 1=string).
- Byte 8-15: for number: float64 bits. For string: packed (offset << 32 | length).

Allocate `dataPtr` (8 bytes) in heap, initialized to 0.

**READ compilation**:
For each target in ReadStatement.Targets:
1. Load dataPtr from heap → X9.
2. Bounds check against table size (immediate). If past end → error_dispatch with "Out of DATA" (error code 4).
3. Compute table entry address: rodata_base + table_offset + dataPtr * 16.
4. Load type tag. Type-check against target variable type. Mismatch → error_dispatch "Syntax error" (error code 2).
5. Load payload. For numeric: LDR D0, store to variable. For string: unpack offset/length, compute pointer, store ptr/len to string variable.
6. Increment dataPtr, store back.

Array element targets (ReadTarget with Indices): compute array element address first, then store there instead of a simple variable offset.

**RESTORE compilation**:
- No argument: store 0 to dataPtr.
- With line number: compute the DATA index for that line at compile time (scan dataValues for first entry with lineNum >= target), emit as immediate.

### 2.4 — DEF FN

**Pass 1**: Record in `g.defFns` and allocate parameter variables:
```go
type defFnInfo struct {
    params []string     // parameter names
    body   parser.Expression
}
```

During `collectFromStatement` for DefFnStatement:
1. Record `defFnInfo{params, body}` in `g.defFns`.
2. Call `g.allocVar(paramName)` for each parameter — this ensures parameter names have heap offsets in `g.vars`. If the parameter name matches an existing global variable, it reuses the same offset (which is correct — the save/restore at call time handles shadowing).
3. Call `g.collectFromExpr(body)` to collect any constants in the body expression.

The DefFnStatement itself compiles to no code (it's a declaration).

**FN call compilation** (in `compileBuiltinNumeric`, detected by "FN" prefix on ArrayAccessExpression name):
1. Look up defFnInfo by name. Error if not defined.
2. Check argument count matches parameter count.
3. For each parameter: save current value of that variable name to stack (if it exists as a global), evaluate argument → D0, store to parameter's heap offset.
4. `compileExpr(body)` → D0.
5. Restore saved global variable values from stack.

This means DEF FN parameters shadow globals for the duration of the body expression, then restore them. Clean and matches MBASIC semantics.

### 2.5 — PRINT USING

**Compilation**:
1. Evaluate format expression → (X9, X10). Save to stack as current format position.
2. For each item:
   a. Evaluate item. If numeric → D0 (leave in D0), set X0=0 (type tag). If string → (X9, X10), move to X11/X12 (`MOV X11, X9; MOV X12, X10`), set X0=1.
   b. Load format ptr/len from stack → X9/X10. (Safe: string result already moved to X11/X12 in step a; numeric result is in D0.)
   c. BL printusing subroutine.
   d. Subroutine returns updated format position in X9/X10 (for wrap-around).
   e. Save updated format position (X9/X10) back to stack.
3. If no trailing semicolon, emit newline.

**printusing subroutine** (in `runtime_arm64.go`):

Inputs:
- X0 = type (0=numeric, 1=string)
- D0 = numeric value (if type=0)
- X11/X12 = string ptr/len (if type=1)
- X9/X10 = format string ptr/len

Output:
- Formatted text written to stdout
- X9/X10 = updated format position (past consumed format characters)

Format character handling:

**Numeric format characters**:
- `#` — digit position. Count total `#` before and after `.` to determine field width and decimal places.
- `.` — decimal point position.
- `,` — insert comma every 3 digits (only before decimal point).
- `+` (leading) — always show sign. `+` (trailing) — show sign after number.
- `-` (trailing) — show minus for negative, space for positive.
- `$$` — floating dollar sign.
- `**` — asterisk-fill leading spaces.
- `**$` — asterisk-fill plus dollar sign.
- `^^^^` — scientific notation (4 carets = E+nn format).

Algorithm: scan format string to determine field spec, format number into buffer, pad/align, write to stdout.

**String format characters**:
- `!` — print first character only.
- `\...\` — print in field of width = number of characters between backslashes + 2, left-justified, space-padded.
- `&` — print entire string as-is.

**Wrap**: if items exceed format fields, reset format pointer to beginning and repeat.

---

## Phase 3: Arrays, Error Handling, File I/O

### 3.1 — Arrays (DIM)

**Descriptor layout** (in heap, fixed size known at compile time):

```
Offset 0:              ndims (8 bytes)
Offset 8:              dim1_size (8 bytes, upper bound + 1 - optionBase)
Offset 16:             dim2_size (8 bytes)
...
Offset 8+8*ndims:      [element storage follows immediately]
```

No element base pointer is stored. Element base is computed at access time as `descriptor_addr + 8 + 8*ndims`, which is a compile-time constant since ndims is known from the DIM statement.

Element size: 8 bytes (numeric) or 16 bytes (string).

Element storage is allocated contiguously after the descriptor by bumping X21 past `descriptor_header_size + total_elements * elem_size`.

**DIM compilation**:
1. For each ArrayDecl in DimStatement:
   a. Allocate descriptor in heap (`g.arrays[name]` records heap offset and dimension count).
   b. Store ndims as immediate.
   c. For each dimension: `compileExpr(dim)` → D0 → FCVTZS → X9, add 1 (for 0-based), subtract optionBase adjustment, store as dim_size.
   d. Compute total elements: chain of MUL instructions (X9 = dim1 * dim2 * ... * dimN).
   e. Multiply by element size (8 or 16).
   f. Heap check for total bytes.
   g. Bump X21 by total bytes (element storage starts at the current X21 position, immediately after the descriptor — no pointer stored).
   h. Zero-initialize element storage (loop: store 0 for total bytes).

**Array access compilation** (in `compileExpr` and `compileStringExpr`):

When ArrayAccessExpression name is in `g.arrays`:
1. Load descriptor from heap.
2. For each index: `compileExpr(index)` → D0 → FCVTZS → int. Subtract optionBase. Bounds check against dim_size (error if < 0 or >= dim_size).
3. Compute linear offset via Horner's method (unrolled, since ndims is known at compile time):
   ```
   offset = index[0]
   for i = 1 to ndims-1:
       offset = offset * dim_size[i] + index[i]
   offset = offset * elem_size
   ```
4. Compute element base as `descriptor_heap_offset + 8 + 8*ndims` (compile-time constant, since ndims is known), add runtime offset.
5. Load value (LDR D0 for numeric, LDR X9 + LDR X10 for string).

**Array assignment** (ArrayAssignStatement): same index calculation, then store instead of load.

**Default arrays**: During pass 1, if an ArrayAccessExpression references a name not in `g.arrays` and not a known builtin, auto-create with DIM(10) per index dimension. The dimension count is inferred from the number of indices in the access expression.

**OPTION BASE**: Stored as `g.optionBase`. Affects DIM element count and index adjustment.

### 3.2 — Error Handling

**Heap allocation** (always, pass 1): 40 bytes total:
- `errorTarget` (8 bytes) — target line number, 0 = disabled
- `errCode` (8 bytes) — ERR value
- `errLine` (8 bytes) — ERL value
- `resumeAddr` (8 bytes) — PC for RESUME (retry current line)
- `resumeNextAddr` (8 bytes) — PC for RESUME NEXT

**Line address table** (rodata): Array of `{lineNum uint32, instrOffset uint32}` pairs, 8 bytes each, one per program line. Built after pass 2 when all line addresses are known. Sorted by line number for binary search in the RESUME \<line\> case.

**Error dispatch calling convention**:

Every error site passes three values:
- X0 = error code (MBASIC error number)
- X1 = BASIC line number (known at compile time per statement)
- X2 = resume address (PC to retry on RESUME — points to start of the current statement's generated code)

The resume address is passed explicitly in X2 rather than relying on X30 (link register), because inline error checks (OOM via B.GT, array bounds via B.GE) branch to shared handler stubs rather than calling with BL, so X30 would be stale. Each error site computes its resume point via ADR before branching/calling.

For inline error branches (e.g., OOM, bounds check): the calling code sets X0/X1/X2 before the conditional branch to a shared stub that calls error_dispatch. This adds ~3 instructions per error site but makes all error paths uniform.

**Error dispatch subroutine** (`emitErrorDispatch` in `runtime_arm64.go`):

```
error_dispatch:
    STR X0, [X20, #errCode_offset]
    STR X1, [X20, #errLine_offset]
    STR X2, [X20, #resumeAddr_offset]
    ; Compute resumeNextAddr: scan line table for next line > X1
    ; ... (linear scan or binary search of line table)
    STR X9, [X20, #resumeNextAddr_offset]  ; found next line addr
    LDR X3, [X20, #errorTarget_offset]
    CBZ X3, .no_handler
    ; Look up target line in line table, branch to it
    ; ... (scan for matching line number)
    BR X9
.no_handler:
    ; Print "?<error_name> in <line>" and exit(1)
    ; Use error code to index an error message table in rodata
    ; Print message, print " in ", print line number, newline
    ; exit(1)
```

**Error message table** (rodata): Array of string references indexed by error code. MBASIC error codes: 1=NEXT without FOR, 2=Syntax error, 3=RETURN without GOSUB, 4=Out of DATA, 5=Illegal function call, 6=Overflow, 9=Subscript out of range, 11=Division by zero, 14=Out of string space, 52=Bad file number, 53=File not found, 55=File already open, 57=Device I/O error, 62=Input past end of file.

**ON ERROR GOTO compilation**:
- Evaluate target (compile-time constant from AST).
- Store target line number to errorTarget heap slot.
- `ON ERROR GOTO 0`: store 0 (disables handler).

**RESUME compilation**:
- `RESUME`: load resumeAddr from heap, BR.
- `RESUME NEXT`: load resumeNextAddr from heap, BR.
- `RESUME <line>`: look up line in lineAddr map (compile-time), emit branch to that address.

**ERROR n compilation**:
- `compileExpr(code)` → D0 → FCVTZS → X0.
- Load current line number as immediate → X1.
- BL error_dispatch.

**ERR / ERL as expressions**: In `compileExpr`, when VariableExpression name is "ERR" or "ERL", load from the fixed heap offsets instead of normal variable lookup.

**Updating existing runtime errors**: Replace existing hard-coded error exits (OOM handler, division by zero, etc.) to go through error_dispatch instead, so they can be caught by ON ERROR GOTO.

### 3.3 — File I/O (Sequential)

**File descriptor table** (heap, allocated in pass 1): 3 slots x 32 bytes = 96 bytes.

Per slot:
```
Offset 0:  fd (8 bytes, int64, -1 = unused)
Offset 8:  mode (8 bytes: 0=closed, 1=input, 2=output, 3=append)
Offset 16: bufPtr (8 bytes, pointer to read-ahead buffer)
Offset 24: bufLen (8 bytes, bytes in buffer)
```

Initialize all fd fields to -1 during program startup (emitted in prologue).

**Darwin syscalls**:
- `open(path, flags, mode)` — syscall 5. Flags: O_RDONLY=0x0000 (INPUT), O_WRONLY|O_CREAT|O_TRUNC=0x0601 (OUTPUT), O_WRONLY|O_CREAT|O_APPEND=0x0209 (APPEND). Mode: 0644.
- `close(fd)` — syscall 6.
- `read(fd, buf, len)` — syscall 3.
- `write(fd, buf, len)` — syscall 4.

**OPEN compilation**:
1. Evaluate file number → int (X9). Bounds check 1-3. Compute slot address: fileTable + (fileNum-1)*32.
2. Check slot's fd != -1. If already open → error_dispatch "File already open" (55).
3. Evaluate filename → (X9, X10). Copy to heap temp, append null byte (Darwin requires C strings).
4. Determine flags from AST Mode field (compile-time constant).
5. Emit: MOV X0, path_ptr; MOV X1, flags; MOV X2, 0644; MOV X16, 5; SVC #0x80.
6. Check result: if X0 < 0 → error_dispatch "File not found" (53).
7. Store fd and mode in slot.

**CLOSE compilation**:
For each file number:
1. Load fd from slot. If -1, skip (MBASIC silently ignores closing an unopened file).
2. MOV X0, fd; MOV X16, 6; SVC #0x80.
3. Reset slot: store -1 to fd, 0 to mode.

**PRINT# compilation**:
1. Evaluate file number → int, compute slot address, load fd.
2. Check mode is output or append. If not → error_dispatch.
3. Compile print items identically to regular PRINT, but replace stdout (fd=1) with the file's fd. Factor out common print logic with fd as parameter.

**INPUT# compilation**:
1. Evaluate file number, load fd from slot. Check mode is input.
2. BL readlineFile subroutine (fd in X0). Returns line in (X9, X10).
3. Parse and assign variables using the same token-splitting logic as regular INPUT, but without the "?Redo from start" retry (file INPUT errors are fatal: error_dispatch "Input past end" if EOF).

**LINE INPUT# compilation**:
Same as INPUT# but stores the entire line without token splitting.

**readlineFile subroutine** (in `runtime_arm64.go`):
- Input: X0 = fd.
- Read byte-by-byte from fd until newline (0x0A) or EOF (read returns 0).
- Store bytes in string area (bump X21). Heap overflow check.
- Return (X9=ptr, X10=len). If EOF with no bytes read, set a flag (X0=1) so caller can detect.

**EOF(n) function** (in `compileBuiltinNumeric`):
1. Evaluate file number, load fd from slot.
2. Attempt read(fd, temp_buf, 1). If returns 0 → EOF, D0 = -1.0 (true).
3. If returns 1 → not EOF, store the byte in slot's bufPtr/bufLen for next read, D0 = 0.0 (false).
4. readlineFile checks bufLen first before reading from fd, consuming buffered bytes.

---

## Testing Strategy

Each phase adds tests in `codegen_test.go` following the existing pattern: compile BASIC source → Mach-O → codesign → execute → verify stdout.

**Phase 1 tests** (~40 tests):
- `^` operator: integer exponents, fractional, negative base, zero cases
- XOR/EQV/IMP: truth tables, compound expressions
- Each math function: known values (SIN(0)=0, SQR(4)=2, INT(3.7)=3, INT(-3.7)=-4, etc.)
- RND: deterministic sequence after RANDOMIZE, RND(0) repeats, RND(-N) reseeds
- VAL: valid numbers, invalid strings (returns 0), empty string
- INSTR: found, not found, start position, empty needle
- STR$: positive, negative, integer, fractional

**Phase 2 tests** (~30 tests):
- WHILE/WEND: basic loop, nested, zero iterations, compound condition
- ON GOTO: in-range, out-of-range (fall-through), boundary values
- ON GOSUB: same + verify RETURN works
- READ/DATA: numeric, string, mixed, multiple DATA lines, RESTORE, RESTORE to line
- DEF FN: single param, multiple params, nested FN calls, parameter shadowing
- PRINT USING: numeric formats (#, ., +, -, $$, **, ^^^^), string formats (!, \\..\\, &), wrap-around

**Phase 3 tests** (~35 tests):
- DIM: 1D, 2D, 3D, string arrays, OPTION BASE 0/1, bounds checking
- Array assignment and access: nested indices, expressions as indices
- Default (undimensioned) arrays
- ON ERROR GOTO: trap and handle, ERR/ERL values, RESUME, RESUME NEXT, RESUME line
- ERROR statement: raise and catch
- ON ERROR GOTO 0: disable handler
- File I/O: OPEN/CLOSE, PRINT#/INPUT#, LINE INPUT#, EOF, write then read back
- File errors: file not found, file already open, input past end

---

## Implementation Order Summary

1. **Phase 1a**: New ARM64 encoders in `arm64enc.go` + fix `\`/`MOD` to use SDIV instead of UDIV (sign bug)
2. **Phase 1b**: Extract existing runtime to `runtime_arm64.go`
3. **Phase 1c**: `^` operator + XOR/EQV/IMP
4. **Phase 1d**: Hardware math functions (SQR, INT, ABS, SGN)
5. **Phase 1e**: Software math subroutines (SIN, COS, TAN, ATN, EXP, LOG)
6. **Phase 1f**: RND/RANDOMIZE
7. **Phase 1g**: VAL, INSTR, STR$ completion
8. **Phase 2a**: WHILE/WEND
9. **Phase 2b**: ON GOTO/ON GOSUB
10. **Phase 2c**: READ/DATA/RESTORE
11. **Phase 2d**: DEF FN
12. **Phase 2e**: PRINT USING
13. **Phase 3a**: DIM/arrays + OPTION BASE
14. **Phase 3b**: Error handling (ON ERROR GOTO, RESUME, ERROR, ERR/ERL)
15. **Phase 3c**: File I/O (OPEN, CLOSE, PRINT#, INPUT#, LINE INPUT#, EOF)
