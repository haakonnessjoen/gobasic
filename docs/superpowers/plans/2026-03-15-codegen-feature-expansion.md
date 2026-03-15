# Codegen Feature Expansion Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add arrays, control flow, math/string functions, error handling, and file I/O to the ARM64 codegen that compiles BASIC-80 programs to native Mach-O binaries.

**Architecture:** Bottom-up in 3 phases — operators/functions first, then statement types, then subsystems (arrays, errors, files). Runtime subroutines extracted to `runtime_arm64.go`. All changes in `codegen/` package.

**Tech Stack:** Go, ARM64 assembly (machine code emitted as `uint32`), Mach-O binary format, Darwin syscalls.

**Spec:** `docs/superpowers/specs/2026-03-15-codegen-feature-expansion-design.md`

**Testing pattern:** Every test uses `runNative(t, source)` — compiles BASIC to binary, codesigns, executes, checks stdout. See `codegen/codegen_test.go` for examples.

**Key conventions:**
- Numeric expressions → result in D0 (float64)
- String expressions → result in X9 (ptr), X10 (len)
- Variables stored in heap at offsets from X20
- Rodata (constants) addressed relative to X19
- String bump allocator in X21
- New subroutines: emit in `runtime_arm64.go`, call via BL placeholder + patch list

---

## Chunk 1: Foundation — Encoders, Runtime Extraction, Bug Fixes

### Task 1: New ARM64 Instruction Encoders

**Files:**
- Modify: `codegen/arm64enc.go`
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write encoding tests for all new instructions**

Add to `codegen_test.go`. Verify each encoder against known-good encodings (use `llvm-objdump` or ARM reference manual to get expected values).

```go
func TestEncoding_FSQRT(t *testing.T) {
	// FSQRT D0, D0 → 0x1E61C000
	if got := encFsqrt(D0, D0); got != 0x1E61C000 {
		t.Errorf("FSQRT D0, D0: got 0x%08X, want 0x1E61C000", got)
	}
}

func TestEncoding_FRINTM(t *testing.T) {
	// FRINTM D0, D0 → 0x1E654000
	if got := encFrintm(D0, D0); got != 0x1E654000 {
		t.Errorf("FRINTM D0, D0: got 0x%08X, want 0x1E654000", got)
	}
}

func TestEncoding_FABS(t *testing.T) {
	// FABS D0, D0 → 0x1E60C000
	if got := encFabs(D0, D0); got != 0x1E60C000 {
		t.Errorf("FABS D0, D0: got 0x%08X, want 0x1E60C000", got)
	}
}

func TestEncoding_EOR(t *testing.T) {
	// EOR X9, X9, X10 → 0xCA0A0129
	if got := encEor(1, X9, X9, X10); got != 0xCA0A0129 {
		t.Errorf("EOR X9, X9, X10: got 0x%08X, want 0xCA0A0129", got)
	}
}

func TestEncoding_OrrReg(t *testing.T) {
	// ORR X9, X9, X10 → 0xAA0A0129
	if got := encOrrReg(1, X9, X9, X10); got != 0xAA0A0129 {
		t.Errorf("ORR X9, X9, X10: got 0x%08X, want 0xAA0A0129", got)
	}
}

func TestEncoding_ORN(t *testing.T) {
	// ORN X9, XZR, X9 (MVN X9, X9) → 0xAA2903E9
	if got := encOrn(1, X9, XZR, X9); got != 0xAA2903E9 {
		t.Errorf("ORN X9, XZR, X9: got 0x%08X, want 0xAA2903E9", got)
	}
}

func TestEncoding_SDIV(t *testing.T) {
	// SDIV X9, X9, X10 → 0x9ACA0D29
	if got := encSdiv(1, X9, X9, X10); got != 0x9ACA0D29 {
		t.Errorf("SDIV X9, X9, X10: got 0x%08X, want 0x9ACA0D29", got)
	}
}

func TestEncoding_MADD(t *testing.T) {
	// MADD X9, X10, X11, X12 → 0x9B0B3149
	if got := encMadd(1, X9, X10, X11, X12); got != 0x9B0B3149 {
		t.Errorf("MADD X9, X10, X11, X12: got 0x%08X, want 0x9B0B3149", got)
	}
}

func TestEncoding_ANDReg(t *testing.T) {
	// AND X9, X9, X10 → 0x8A0A0129
	if got := encAndReg(1, X9, X9, X10); got != 0x8A0A0129 {
		t.Errorf("AND X9, X9, X10: got 0x%08X, want 0x8A0A0129", got)
	}
}

func TestEncoding_LSL(t *testing.T) {
	// LSL X9, X9, #13 (UBFM X9, X9, #51, #50) → 0xD373C929
	if got := encLsl(1, X9, X9, 13); got != 0xD373C929 {
		t.Errorf("LSL X9, X9, #13: got 0x%08X, want 0xD373C929", got)
	}
}

func TestEncoding_LSR(t *testing.T) {
	// LSR X9, X9, #7 (UBFM X9, X9, #7, #63) → 0xD347FD29
	if got := encLsr(1, X9, X9, 7); got != 0xD347FD29 {
		t.Errorf("LSR X9, X9, #7: got 0x%08X, want 0xD347FD29", got)
	}
}

func TestEncoding_TBNZ(t *testing.T) {
	// TBNZ X9, #63, #5 → 0xB7F800A9
	if got := encTbnz(X9, 63, 5); got != 0xB7F800A9 {
		t.Errorf("TBNZ X9, #63, #5: got 0x%08X, want 0xB7F800A9", got)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run TestEncoding_ -v`
Expected: compilation failures (functions not defined)

- [ ] **Step 3: Implement all new encoders**

Add to `codegen/arm64enc.go`:

```go
// FSQRT Dd, Dn (double square root)
func encFsqrt(dd, dn int) uint32 {
	return 0x1E61C000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FRINTM Dd, Dn (double round toward -infinity / floor)
func encFrintm(dd, dn int) uint32 {
	return 0x1E654000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FABS Dd, Dn (double absolute value)
func encFabs(dd, dn int) uint32 {
	return 0x1E60C000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// EOR Xd, Xn, Xm (bitwise exclusive or)
func encEor(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b1001010000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// ORR Xd, Xn, Xm (bitwise or, register)
func encOrrReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0101010000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// ORN Xd, Xn, Xm (bitwise or-not)
func encOrn(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0101010001<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// TBNZ Xn, #bit, #offset (test bit and branch if nonzero)
func encTbnz(rn int, bit int, offsetInstr int) uint32 {
	b5 := uint32((bit >> 5) & 1)
	b40 := uint32(bit & 0x1F)
	return b5<<31 | 0b0110111<<24 | b40<<19 | (uint32(offsetInstr)&0x3FFF)<<5 | uint32(rn&0x1F)
}

// SDIV Xd, Xn, Xm (signed divide)
func encSdiv(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b00011010110<<21 | uint32(rm&0x1F)<<16 |
		0b000011<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// MADD Xd, Xn, Xm, Xa (Xd = Xa + Xn*Xm)
func encMadd(sf, rd, rn, rm, ra int) uint32 {
	return uint32(sf)<<31 | 0b00011011000<<21 | uint32(rm&0x1F)<<16 |
		0<<15 | uint32(ra&0x1F)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// AND Xd, Xn, Xm (bitwise and, register)
func encAndReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0001010000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// LSL Xd, Xn, #shift (alias for UBFM Xd, Xn, #(-shift MOD width), #(width-1-shift))
func encLsl(sf, rd, rn, shift int) uint32 {
	width := 64
	if sf == 0 {
		width = 32
	}
	immr := (-shift) % width
	if immr < 0 {
		immr += width
	}
	imms := width - 1 - shift
	return uint32(sf)<<31 | 0b10<<29 | 0b100110<<23 | 1<<22 |
		(uint32(immr)&0x3F)<<16 | (uint32(imms)&0x3F)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// LSR Xd, Xn, #shift (alias for UBFM Xd, Xn, #shift, #63)
func encLsr(sf, rd, rn, shift int) uint32 {
	width := 64
	if sf == 0 {
		width = 32
	}
	return uint32(sf)<<31 | 0b10<<29 | 0b100110<<23 | 1<<22 |
		(uint32(shift)&0x3F)<<16 | uint32(width-1)<<10 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run TestEncoding_ -v`
Expected: all new encoding tests PASS

- [ ] **Step 5: Commit**

```bash
git add codegen/arm64enc.go codegen/codegen_test.go
git commit -m "codegen: add ARM64 encoders for math, bitwise, shift, and signed divide"
```

### Task 2: Fix `\` and MOD Sign Bug (UDIV → SDIV)

**Files:**
- Modify: `codegen/darwin_arm64.go:734-765`
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests for negative integer division and modulo**

```go
func TestNative_IntDivNegative(t *testing.T) {
	got := runNative(t, "10 PRINT -7 \\ 2\n")
	if got != "-3\n" {
		t.Errorf("-7 \\ 2: got %q, want %q", got, "-3\n")
	}
}

func TestNative_ModNegative(t *testing.T) {
	got := runNative(t, "10 PRINT -7 MOD 3\n")
	if got != "-1\n" {
		t.Errorf("-7 MOD 3: got %q, want %q", got, "-1\n")
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_IntDivNeg|TestNative_ModNeg" -v`
Expected: FAIL (wrong output due to unsigned division)

- [ ] **Step 3: Fix the `\` operator**

In `codegen/darwin_arm64.go`, in the `compileBinaryExpr` case `"\\"`, change `encUdiv` to `encSdiv`:

Replace line ~745:
```go
g.emit(encUdiv(1, X9, X9, X10))
```
With:
```go
g.emit(encSdiv(1, X9, X9, X10))
```

- [ ] **Step 4: Fix the MOD operator**

In the same function, case `"MOD"`, change `encUdiv` to `encSdiv`:

Replace line ~761:
```go
g.emit(encUdiv(1, X11, X9, X10))
```
With:
```go
g.emit(encSdiv(1, X11, X9, X10))
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_IntDiv|TestNative_Mod" -v`
Expected: all PASS (including existing tests for positive values)

- [ ] **Step 6: Commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: fix sign bug in integer division and MOD (UDIV → SDIV)"
```

### Task 3: Extract Runtime Subroutines to runtime_arm64.go

**Files:**
- Create: `codegen/runtime_arm64.go`
- Modify: `codegen/darwin_arm64.go`

This is a pure refactor — move `emitPrintnumSubroutine`, `emitReadlineSubroutine`, `emitAtofSubroutine`, `emitWriteStringToFd`, and `emitWriteStringRegs` methods from `darwin_arm64.go` to `runtime_arm64.go`. They stay as methods on `*basicARM64Gen`. No logic changes.

- [ ] **Step 1: Create `runtime_arm64.go` with package header**

```go
package codegen

// runtime_arm64.go — ARM64 runtime subroutine emitters.
// These are appended to the code segment after the user's compiled BASIC code.
// Each subroutine is called via BL and returns via RET.
```

- [ ] **Step 2: Move `emitPrintnumSubroutine` from darwin_arm64.go to runtime_arm64.go**

Cut `func (g *basicARM64Gen) emitPrintnumSubroutine()` (lines ~1452-1643) from `darwin_arm64.go` and paste into `runtime_arm64.go`. The function stays as-is — same receiver, same body.

- [ ] **Step 3: Move `emitReadlineSubroutine` to runtime_arm64.go**

Cut `func (g *basicARM64Gen) emitReadlineSubroutine()` (lines ~1651-1701) from `darwin_arm64.go` to `runtime_arm64.go`.

- [ ] **Step 4: Move `emitAtofSubroutine` to runtime_arm64.go**

Cut `func (g *basicARM64Gen) emitAtofSubroutine()` (lines ~1710-1842) from `darwin_arm64.go` to `runtime_arm64.go`.

- [ ] **Step 5: Move `emitWriteStringToFd`, `emitWriteStringRegs`, and `emitWriteString` to runtime_arm64.go**

These are I/O helper methods also used by runtime subroutines. Cut from `darwin_arm64.go` and paste into `runtime_arm64.go`. No logic changes.

- [ ] **Step 6: Run all tests to verify refactor is clean**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -v`
Expected: all existing tests PASS, no compilation errors

- [ ] **Step 7: Commit**

```bash
git add codegen/runtime_arm64.go codegen/darwin_arm64.go
git commit -m "codegen: extract runtime subroutines to runtime_arm64.go"
```

---

## Chunk 2: Phase 1c–1d — Power Operator, Bitwise Operators, Hardware Math

### Task 4: XOR / EQV / IMP Operators

**Files:**
- Modify: `codegen/darwin_arm64.go` (in `compileBinaryExpr`)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_XOR(t *testing.T) {
	got := runNative(t, "10 PRINT -1 XOR -1\n")
	if got != " 0\n" {
		t.Errorf("XOR: got %q, want %q", got, " 0\n")
	}
}

func TestNative_XOR_Values(t *testing.T) {
	got := runNative(t, "10 PRINT 5 XOR 3\n")
	if got != " 6\n" {
		t.Errorf("5 XOR 3: got %q, want %q", got, " 6\n")
	}
}

func TestNative_EQV(t *testing.T) {
	got := runNative(t, "10 PRINT 5 EQV 3\n")
	if got != "-7\n" {
		t.Errorf("5 EQV 3: got %q, want %q", got, "-7\n")
	}
}

func TestNative_IMP(t *testing.T) {
	got := runNative(t, "10 PRINT 5 IMP 3\n")
	if got != "-5\n" {
		t.Errorf("5 IMP 3: got %q, want %q", got, "-5\n")
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_XOR|TestNative_EQV|TestNative_IMP" -v`

- [ ] **Step 3: Implement XOR, EQV, IMP in `compileBinaryExpr`**

In `codegen/darwin_arm64.go`, in `compileBinaryExpr`, after the `case "MOD":` block and before `case "^":`, add cases. These use the standard left/right evaluation pattern (left in D1, right in D0 after stack save/restore — this is already done before the switch):

```go
case "XOR":
	g.emit(encFcvtzs(X9, D1))   // left → int
	g.emit(encFcvtzs(X10, D0))  // right → int
	g.emit(encEor(1, X9, X9, X10))
	g.emit(encScvtf(D0, X9))

case "EQV":
	g.emit(encFcvtzs(X9, D1))
	g.emit(encFcvtzs(X10, D0))
	g.emit(encEor(1, X9, X9, X10))
	g.emit(encOrn(1, X9, XZR, X9)) // MVN = ORN Xd, XZR, Xm
	g.emit(encScvtf(D0, X9))

case "IMP":
	g.emit(encFcvtzs(X9, D1))   // left
	g.emit(encFcvtzs(X10, D0))  // right
	g.emit(encOrn(1, X9, X10, X9)) // ORN Xd, Xright, Xleft = NOT left OR right
	g.emit(encScvtf(D0, X9))
```

- [ ] **Step 4: Run tests**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_XOR|TestNative_EQV|TestNative_IMP" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add XOR, EQV, IMP bitwise operators"
```

### Task 5: Hardware Math Functions (SQR, INT, ABS, SGN)

**Files:**
- Modify: `codegen/darwin_arm64.go` (in `compileBuiltinNumeric`)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_SQR(t *testing.T) {
	got := runNative(t, "10 PRINT SQR(4)\n")
	if got != " 2\n" {
		t.Errorf("SQR(4): got %q, want %q", got, " 2\n")
	}
}

func TestNative_INT(t *testing.T) {
	got := runNative(t, "10 PRINT INT(3.7)\n")
	if got != " 3\n" {
		t.Errorf("INT(3.7): got %q, want %q", got, " 3\n")
	}
}

func TestNative_INT_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT INT(-3.7)\n")
	if got != "-4\n" {
		t.Errorf("INT(-3.7): got %q, want %q", got, "-4\n")
	}
}

func TestNative_ABS(t *testing.T) {
	got := runNative(t, "10 PRINT ABS(-5)\n")
	if got != " 5\n" {
		t.Errorf("ABS(-5): got %q, want %q", got, " 5\n")
	}
}

func TestNative_SGN_Positive(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(42)\n")
	if got != " 1\n" {
		t.Errorf("SGN(42): got %q, want %q", got, " 1\n")
	}
}

func TestNative_SGN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(0)\n")
	if got != " 0\n" {
		t.Errorf("SGN(0): got %q, want %q", got, " 0\n")
	}
}

func TestNative_SGN_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(-3)\n")
	if got != "-1\n" {
		t.Errorf("SGN(-3): got %q, want %q", got, "-1\n")
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_SQR|TestNative_INT|TestNative_ABS|TestNative_SGN" -v`

- [ ] **Step 3: Add SQR, INT, ABS, SGN to `compileBuiltinNumeric`**

In `codegen/darwin_arm64.go`, in the `compileBuiltinNumeric` switch, add cases. Update the `numericBuiltins` map to include them. Each function takes 1 argument in D0:

```go
case "SQR":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: SQR requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(e.Indices[0], lineNum)
	g.emit(encFsqrt(D0, D0))

case "INT":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: INT requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(e.Indices[0], lineNum)
	g.emit(encFrintm(D0, D0))

case "ABS":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: ABS requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(e.Indices[0], lineNum)
	g.emit(encFabs(D0, D0))

case "SGN":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: SGN requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(e.Indices[0], lineNum)
	// SGN: -1 if negative, 0 if zero, 1 if positive
	g.emit(encFcmpZero(D0))
	negOff := g.addFloat64(-1.0)
	posOff := g.addFloat64(1.0)
	g.emit(encLdrFpUoff(D1, X19, uint32(negOff)))  // D1 = -1.0
	g.emit(encLdrFpUoff(D2, X19, uint32(posOff)))  // D2 = 1.0
	g.emit(encFmovFromGen(D0, XZR))                 // D0 = 0.0 (default)
	g.emit(encFcsel(D0, D1, D0, COND_MI))           // if negative, D0 = -1
	g.emit(encFcsel(D0, D2, D0, COND_GT))           // if positive, D0 = 1
```

Also add to the `numericBuiltins` map:

```go
var numericBuiltins = map[string]bool{
	"LEN": true, "ASC": true, "VAL": true, "INSTR": true,
	"SQR": true, "INT": true, "ABS": true, "SGN": true,
}
```

- [ ] **Step 4: Run tests**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_SQR|TestNative_INT|TestNative_ABS|TestNative_SGN" -v`
Expected: PASS

- [ ] **Step 5: Run all existing tests to check for regressions**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add SQR, INT, ABS, SGN hardware math functions"
```

### Task 6: `^` Power Operator

**Files:**
- Modify: `codegen/darwin_arm64.go` (in `compileBinaryExpr`)
- Modify: `codegen/runtime_arm64.go` (add pow subroutine)
- Modify: `codegen/codegen_test.go`

The `^` operator requires the EXP and LOG subroutines for fractional exponents, but for integer exponents it uses exponentiation by squaring (no dependency). Implement the integer-exponent-only path first, then upgrade after EXP/LOG land in Task 7.

- [ ] **Step 1: Write tests (integer exponents only for now)**

```go
func TestNative_Power_IntExp(t *testing.T) {
	got := runNative(t, "10 PRINT 2^10\n")
	if got != " 1024\n" {
		t.Errorf("2^10: got %q, want %q", got, " 1024\n")
	}
}

func TestNative_Power_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT 5^0\n")
	if got != " 1\n" {
		t.Errorf("5^0: got %q, want %q", got, " 1\n")
	}
}

func TestNative_Power_One(t *testing.T) {
	got := runNative(t, "10 PRINT 3^1\n")
	if got != " 3\n" {
		t.Errorf("3^1: got %q, want %q", got, " 3\n")
	}
}

func TestNative_Power_NegBase(t *testing.T) {
	got := runNative(t, "10 PRINT (-2)^3\n")
	if got != "-8\n" {
		t.Errorf("(-2)^3: got %q, want %q", got, "-8\n")
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_Power" -v`

- [ ] **Step 3: Add pow subroutine to runtime_arm64.go**

Add struct fields to `basicARM64Gen`:
```go
powAddr  int
powCalls []int
```

Add `emitPowSubroutine` to `runtime_arm64.go`. Input: D1=base, D0=exponent. Output: D0=result. Algorithm: exponentiation by squaring for integer exponents (check via FCVTZS/SCVTF/FCMP). For now, non-integer exponents produce the result of `exp(exponent * log(base))` — but since EXP/LOG aren't ready yet, emit a fallback that returns 0 and add a TODO comment. This will be upgraded in Task 7.

```go
func (g *basicARM64Gen) emitPowSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -32))
	g.emit(encAddImm(1, X29, SP, 0, 0))
	// Save base (D1) and exponent (D0)
	g.emit(encStrFpUoff(D1, SP, 16)) // base at [SP+16]
	g.emit(encStrFpUoff(D0, SP, 24)) // exp at [SP+24]

	// Special case: x^0 = 1
	g.emit(encFcmpZero(D0))
	zeroExpBranch := g.pos()
	g.emit(0) // B.EQ → return 1.0

	// Check if exponent is non-negative integer
	g.emit(encFcvtzs(X9, D0))    // X9 = int(exp)
	g.emit(encScvtf(D2, X9))     // D2 = double(int(exp))
	g.emit(encFcmp(D0, D2))      // compare exp with int(exp)
	notIntBranch := g.pos()
	g.emit(0) // B.NE → non-integer path

	// Check non-negative: if sign bit set, go to non-integer path
	negExpBranch := g.pos()
	g.emit(0) // placeholder: TBNZ X9, #63, .nonint (test sign bit)

	// Integer exponent: exponentiation by squaring
	// D3 = result = 1.0, D4 = base, X9 = |exponent|
	oneOff := g.addFloat64(1.0)
	g.emit(encLdrFpUoff(D3, X19, uint32(oneOff))) // result = 1.0
	g.emit(encLdrFpUoff(D4, SP, 16))               // base

	// .sqloop:
	sqLoop := g.pos()
	sqDone := g.pos()
	g.emit(0) // CBZ X9, .done
	// if X9 & 1: result *= base
	g.emit(encAndReg(1, X10, X9, X9)) // just need bit 0
	// Use TBZ for bit 0
	skipMul := g.pos()
	g.emit(0) // TBZ X9, #0, .skipmul
	g.emit(encFmul(D3, D3, D4)) // result *= base
	skipMulAddr := g.pos()
	g.code[skipMul] = encTbz(X9, 0, skipMulAddr-skipMul)
	g.emit(encFmul(D4, D4, D4)) // base *= base
	g.emit(encLsr(1, X9, X9, 1)) // exp >>= 1 (use LSR reg-based)
	// Actually we need LSR by register, not immediate for this. Use UBFM approach:
	// Better: just use shift by 1 immediate
	g.emit(encB(sqLoop - g.pos()))

	// .sqdone: result in D3
	g.code[sqDone] = encCbz(1, X9, g.pos()-sqDone)
	g.emit(encFmovFromGen(D0, XZR)) // clear D0
	g.emit(encFadd(D0, D3, D0))     // D0 = result (via add with 0)
	doneBranch := g.pos()
	g.emit(0) // B .ret

	// .zeroexp: return 1.0
	g.code[zeroExpBranch] = encBcond(COND_EQ, g.pos()-zeroExpBranch)
	g.emit(encLdrFpUoff(D0, X19, uint32(oneOff)))
	zeroRetBranch := g.pos()
	g.emit(0) // B .ret

	// .nonint: TODO — upgrade to exp(y*ln(x)) once EXP/LOG subroutines exist
	nonIntAddr := g.pos()
	g.code[notIntBranch] = encBcond(COND_NE, nonIntAddr-notIntBranch)
	g.code[negExpBranch] = encTbnz(X9, 63, nonIntAddr-negExpBranch) // negative int exp → non-integer path
	// For now, handle negative integer exponents: result = 1 / base^|exp|
	// ... (will be expanded after EXP/LOG)
	g.emit(encFmovFromGen(D0, XZR)) // fallback: 0

	// .ret:
	retAddr := g.pos()
	g.code[doneBranch] = encB(retAddr - doneBranch)
	g.code[zeroRetBranch] = encB(retAddr - zeroRetBranch)
	g.emit(encLdpPost64(X29, X30, SP, 32))
	g.emit(encRet())
}
```

Note: The above is a sketch. The implementer should verify the register usage carefully and test edge cases. The negative exponent path will be completed after EXP/LOG subroutines are added (Task 7).

- [ ] **Step 4: Wire up `^` in `compileBinaryExpr`**

Replace the `case "^":` block in `compileBinaryExpr` (which currently calls `os.Exit(1)`) with:

```go
case "^":
	// D1 = left (base), D0 = right (exponent) — already set by standard pattern
	g.emit(0) // BL pow placeholder
	g.powCalls = append(g.powCalls, g.pos()-1)
```

- [ ] **Step 5: Emit pow subroutine and patch calls in `GenerateDarwinARM64`**

After `g.emitAtofSubroutine()`, add:
```go
g.powAddr = g.pos()
g.emitPowSubroutine()
```

In the patching section (after GOTO patches), add:
```go
for _, idx := range g.powCalls {
	g.code[idx] = encBl(g.powAddr - idx)
}
```

- [ ] **Step 6: Run tests**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -run "TestNative_Power" -v`
Expected: PASS for integer exponent tests

- [ ] **Step 7: Run all tests for regressions**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -v`

- [ ] **Step 8: Commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add ^ power operator (integer exponents)"
```

---

## Chunk 3: Phase 1e–1g — Software Math, RND, VAL, INSTR, STR$

### Task 7: Software Math Subroutines (SIN, COS, TAN, ATN, EXP, LOG)

**Files:**
- Modify: `codegen/runtime_arm64.go` (add 6 subroutines)
- Modify: `codegen/darwin_arm64.go` (struct fields, emit calls, patches, builtins)
- Modify: `codegen/codegen_test.go`

This is the largest single task. Each subroutine is a BL-callable function: D0 in, D0 out. Coefficients stored in rodata as float64.

- [ ] **Step 1: Add struct fields for all math subroutine addresses and patch lists**

In `basicARM64Gen`:
```go
sinAddr  int
sinCalls []int
cosAddr  int
cosCalls []int
tanAddr  int
tanCalls []int
atnAddr  int
atnCalls []int
expAddr  int
expCalls []int
logAddr  int
logCalls []int
```

- [ ] **Step 2: Write tests for each function**

```go
func TestNative_SIN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT SIN(0)\n")
	if got != " 0\n" {
		t.Errorf("SIN(0): got %q, want %q", got, " 0\n")
	}
}

func TestNative_COS_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT COS(0)\n")
	if got != " 1\n" {
		t.Errorf("COS(0): got %q, want %q", got, " 1\n")
	}
}

func TestNative_TAN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT TAN(0)\n")
	if got != " 0\n" {
		t.Errorf("TAN(0): got %q, want %q", got, " 0\n")
	}
}

func TestNative_ATN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT ATN(0)\n")
	if got != " 0\n" {
		t.Errorf("ATN(0): got %q, want %q", got, " 0\n")
	}
}

func TestNative_EXP_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT EXP(0)\n")
	if got != " 1\n" {
		t.Errorf("EXP(0): got %q, want %q", got, " 1\n")
	}
}

func TestNative_LOG_One(t *testing.T) {
	got := runNative(t, "10 PRINT LOG(1)\n")
	if got != " 0\n" {
		t.Errorf("LOG(1): got %q, want %q", got, " 0\n")
	}
}

func TestNative_SIN_PiOver2(t *testing.T) {
	// SIN(pi/2) should be very close to 1. Use ATN(1)*2 for pi/2.
	got := runNative(t, "10 X = ATN(1) * 2\n20 Y = SIN(X)\n30 IF Y > 0.9999 AND Y < 1.0001 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("SIN(pi/2): got %q, want %q", got, "ok\n")
	}
}

func TestNative_EXP_One(t *testing.T) {
	// EXP(1) ≈ 2.71828
	got := runNative(t, "10 E = EXP(1)\n20 IF E > 2.718 AND E < 2.719 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("EXP(1): got %q, want %q", got, "ok\n")
	}
}

func TestNative_LOG_E(t *testing.T) {
	// LOG(EXP(1)) should be very close to 1
	got := runNative(t, "10 X = LOG(EXP(1))\n20 IF X > 0.999 AND X < 1.001 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("LOG(EXP(1)): got %q, want %q", got, "ok\n")
	}
}
```

- [ ] **Step 3: Implement each subroutine in runtime_arm64.go**

Each subroutine follows the same pattern:
1. STP X29, X30, [SP, #-N]! (prologue)
2. Body: load coefficients from rodata, compute Taylor/Chebyshev series
3. LDP X29, X30, [SP], #N; RET (epilogue)

The implementer should:
- Pre-compute all polynomial coefficients in Go (e.g., `1.0/6.0`, `1.0/120.0`, etc.) and store them via `g.addFloat64()`.
- Use Horner's method for polynomial evaluation: `result = c[n]; result = result * x + c[n-1]; ...` — this is both efficient and numerically stable.
- For SIN: range-reduce, then evaluate odd Taylor terms via Horner.
- For COS: range-reduce, then evaluate even Taylor terms via Horner.
- For EXP: range-reduce via n = round(x/ln2), compute 2^n via bit manipulation, multiply by Taylor exp(r).
- For LOG: extract exponent and mantissa, apply minimax polynomial.
- For TAN: BL sin, save D0, BL cos, FDIV.
- For ATN: range-reduce to [-1,1], Chebyshev polynomial.

Refer to the spec (§1.4) for the exact algorithm descriptions and term counts.

- [ ] **Step 4: Add builtin cases in compileBuiltinNumeric**

For each: `case "SIN":`, `case "COS":`, etc. — evaluate 1 argument, emit BL placeholder, append to patch list.

Also add all names to `numericBuiltins` map.

- [ ] **Step 5: Emit subroutines and patch calls in GenerateDarwinARM64**

After pow subroutine emission, emit each math subroutine and patch its call list.

- [ ] **Step 6: Upgrade `^` operator for fractional exponents**

Now that EXP and LOG exist, update `emitPowSubroutine`'s non-integer path: compute `exp(exponent * ln(base))` by calling the log and exp subroutines. Add test:

```go
func TestNative_Power_Fractional(t *testing.T) {
	// 4^0.5 = 2
	got := runNative(t, "10 PRINT 4^0.5\n")
	if got != " 2\n" {
		t.Errorf("4^0.5: got %q, want %q", got, " 2\n")
	}
}
```

- [ ] **Step 7: Run all tests**

Run: `cd /Users/haakon/src/golang/basic && go test ./codegen/ -v`

- [ ] **Step 8: Commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add SIN, COS, TAN, ATN, EXP, LOG math subroutines and upgrade ^ for fractional exponents"
```

### Task 8: RND / RANDOMIZE

**Files:**
- Modify: `codegen/darwin_arm64.go` (collectConstants, compileStatement, compileBuiltinNumeric)
- Modify: `codegen/runtime_arm64.go` (rnd subroutine)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Add struct fields**

```go
rndState   int // heap offset for PRNG state (8 bytes)
rndLastVal int // heap offset for last RND value (8 bytes)
rndAddr    int
rndCalls   []int
```

- [ ] **Step 2: Write tests**

```go
func TestNative_RND_Deterministic(t *testing.T) {
	// After RANDOMIZE with same seed, RND sequence is identical
	src := "10 RANDOMIZE 42\n20 PRINT RND(1)\n30 PRINT RND(1)\n"
	got1 := runNative(t, src)
	got2 := runNative(t, src)
	if got1 != got2 {
		t.Errorf("RND not deterministic: run1=%q, run2=%q", got1, got2)
	}
}

func TestNative_RND_Range(t *testing.T) {
	// RND should be in [0, 1)
	got := runNative(t, "10 RANDOMIZE 1\n20 X = RND(1)\n30 IF X >= 0 AND X < 1 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("RND range: got %q, want %q", got, "ok\n")
	}
}

func TestNative_RND_Zero_Repeats(t *testing.T) {
	got := runNative(t, "10 RANDOMIZE 1\n20 X = RND(1)\n30 Y = RND(0)\n40 IF X = Y THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("RND(0) repeat: got %q, want %q", got, "ok\n")
	}
}
```

- [ ] **Step 3: Allocate heap space for RND state in pass 1**

In `collectConstants`, after existing allocations, always allocate:
```go
g.rndState = g.nextVar
g.nextVar += 8
g.rndLastVal = g.nextVar
g.nextVar += 8
```

- [ ] **Step 4: Handle RANDOMIZE statement in compileStatement**

Add case:
```go
case *parser.RandomizeStatement:
	if s.Seed != nil {
		g.compileExpr(s.Seed, lineNum)
		g.emit(encFcvtzs(X9, D0))
	} else {
		emitMovImm(&g.code, 1, X9, 4357) // default seed
	}
	g.emit(encStrUoff64(X9, X20, uint32(g.rndState)))
```

Also add `*parser.RandomizeStatement` to `collectFromStatement` to walk the seed expression.

- [ ] **Step 5: Implement rnd subroutine in runtime_arm64.go**

```go
func (g *basicARM64Gen) emitRndSubroutine() {
	// Input: X9 = argument as int64
	// Output: D0 = random value in [0, 1)
	// Uses heap offsets: rndState, rndLastVal
	// ...
}
```

The subroutine checks X9 < 0 (reseed), X9 = 0 (return last), X9 > 0 (advance xorshift64). See spec §1.5.

- [ ] **Step 6: Add RND to compileBuiltinNumeric**

```go
case "RND":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: RND requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(e.Indices[0], lineNum)
	g.emit(encFcvtzs(X9, D0))
	g.rndCalls = append(g.rndCalls, g.pos())
	g.emit(0) // BL rnd placeholder
```

- [ ] **Step 7: Emit and patch in GenerateDarwinARM64**

- [ ] **Step 8: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add RND function and RANDOMIZE statement"
```

### Task 9: VAL Function

**Files:**
- Modify: `codegen/darwin_arm64.go` (in `compileBuiltinNumeric`)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_VAL_Valid(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"42\")\n")
	if got != " 42\n" {
		t.Errorf("VAL(\"42\"): got %q, want %q", got, " 42\n")
	}
}

func TestNative_VAL_Invalid(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"abc\")\n")
	if got != " 0\n" {
		t.Errorf("VAL(\"abc\"): got %q, want %q", got, " 0\n")
	}
}

func TestNative_VAL_Float(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"3.14\")\n")
	if got != " 3.14\n" {
		t.Errorf("VAL(\"3.14\"): got %q, want %q", got, " 3.14\n")
	}
}
```

- [ ] **Step 2: Implement VAL in compileBuiltinNumeric**

Replace the existing `case "VAL":` that calls `os.Exit(1)`:

```go
case "VAL":
	if len(e.Indices) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: VAL requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileStringExpr(e.Indices[0], lineNum) // X9=ptr, X10=len
	g.atofCalls = append(g.atofCalls, g.pos())
	g.emit(0) // BL atof → D0, X0=error flag
	// On error, return 0
	noErr := g.pos()
	g.emit(0) // CBZ X0, .ok
	g.emit(encFmovFromGen(D0, XZR)) // D0 = 0.0
	g.code[noErr] = encCbz(1, X0, g.pos()-noErr)
```

- [ ] **Step 3: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: implement VAL function"
```

### Task 10: INSTR Function

**Files:**
- Modify: `codegen/runtime_arm64.go` (instr subroutine)
- Modify: `codegen/darwin_arm64.go` (compileBuiltinNumeric, struct fields)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_INSTR_Found(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(\"HELLO WORLD\", \"WORLD\")\n")
	if got != " 7\n" {
		t.Errorf("INSTR found: got %q, want %q", got, " 7\n")
	}
}

func TestNative_INSTR_NotFound(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(\"HELLO\", \"XYZ\")\n")
	if got != " 0\n" {
		t.Errorf("INSTR not found: got %q, want %q", got, " 0\n")
	}
}

func TestNative_INSTR_WithStart(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(2, \"ABCABC\", \"ABC\")\n")
	if got != " 4\n" {
		t.Errorf("INSTR with start: got %q, want %q", got, " 4\n")
	}
}
```

- [ ] **Step 2: Implement instr subroutine in runtime_arm64.go**

Brute-force scan. Inputs: X0=start (0-based), X1=haystack_ptr, X2=haystack_len, X3=needle_ptr, X4=needle_len. Returns result in D0 (1-based position, 0 if not found).

- [ ] **Step 3: Implement INSTR in compileBuiltinNumeric**

Replace the existing `case "INSTR":` that calls `os.Exit(1)`. Handle 2-arg (start=1) and 3-arg forms by checking `len(e.Indices)`. Evaluate args, set up registers, BL instr.

- [ ] **Step 4: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: implement INSTR substring search function"
```

### Task 11: STR$ Completion

**Files:**
- Modify: `codegen/runtime_arm64.go` (sprintnum subroutine)
- Modify: `codegen/darwin_arm64.go` (compileBuiltinString, struct fields)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_STR_Positive(t *testing.T) {
	got := runNative(t, "10 PRINT STR$(42)\n")
	if got != " 42\n" {
		t.Errorf("STR$(42): got %q, want %q", got, " 42\n")
	}
}

func TestNative_STR_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT STR$(-3.14)\n")
	if got != "-3.14\n" {
		t.Errorf("STR$(-3.14): got %q, want %q", got, "-3.14\n")
	}
}

func TestNative_STR_Concat(t *testing.T) {
	got := runNative(t, "10 A$ = \"Value:\" + STR$(100)\n20 PRINT A$\n")
	if got != "Value: 100\n" {
		t.Errorf("STR$ concat: got %q, want %q", got, "Value: 100\n")
	}
}
```

- [ ] **Step 2: Implement sprintnum subroutine**

Clone the printnum logic but write to a heap buffer instead of stdout. Input: D0. Output: X9=ptr, X10=len. Bump X21 by bytes written.

- [ ] **Step 3: Wire up STR$ in compileBuiltinString**

The existing STR$ case (if any) or add a new one. Evaluate numeric arg → D0, allocate buffer space, BL sprintnum.

- [ ] **Step 4: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: complete STR$ with sprintnum subroutine"
```

---

## Chunk 4: Phase 2a–2b — WHILE/WEND, ON GOTO/ON GOSUB

### Task 12: WHILE / WEND

**Files:**
- Modify: `codegen/darwin_arm64.go` (compileStatement, collectFromStatement, struct)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_WhileWend(t *testing.T) {
	src := "10 X = 1\n20 WHILE X <= 3\n30 PRINT X;\n40 X = X + 1\n50 WEND\n60 PRINT\n"
	got := runNative(t, src)
	if got != " 1 2 3\n" {
		t.Errorf("WHILE/WEND: got %q, want %q", got, " 1 2 3\n")
	}
}

func TestNative_WhileWend_ZeroIterations(t *testing.T) {
	src := "10 X = 10\n20 WHILE X < 5\n30 PRINT \"BAD\"\n40 X = X + 1\n50 WEND\n60 PRINT \"ok\"\n"
	got := runNative(t, src)
	if got != "ok\n" {
		t.Errorf("WHILE zero iter: got %q, want %q", got, "ok\n")
	}
}

func TestNative_WhileWend_Nested(t *testing.T) {
	src := "10 I = 1\n20 WHILE I <= 2\n30 J = 1\n40 WHILE J <= 2\n50 PRINT I*10+J;\n60 J = J+1\n70 WEND\n80 I = I+1\n90 WEND\n100 PRINT\n"
	got := runNative(t, src)
	if got != " 11 12 21 22\n" {
		t.Errorf("nested WHILE: got %q, want %q", got, " 11 12 21 22\n")
	}
}
```

- [ ] **Step 2: Add whileStack to struct and whileInfo type**

```go
type whileInfo struct {
	checkAddr int
	exitPatch int
}
```

Add `whileStack []whileInfo` to `basicARM64Gen`.

- [ ] **Step 3: Handle WhileStatement and WendStatement in collectFromStatement**

Walk the condition expression of WhileStatement.

- [ ] **Step 4: Implement compileWhile and compileWend**

```go
case *parser.WhileStatement:
	checkAddr := g.pos()
	g.compileExpr(s.Condition, lineNum)
	g.emit(encFcmpZero(D0))
	exitPatch := g.pos()
	g.emit(0) // B.EQ placeholder
	g.whileStack = append(g.whileStack, whileInfo{checkAddr, exitPatch})

case *parser.WendStatement:
	if len(g.whileStack) == 0 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: WEND without WHILE\n", lineNum)
		os.Exit(1)
	}
	info := g.whileStack[len(g.whileStack)-1]
	g.whileStack = g.whileStack[:len(g.whileStack)-1]
	g.emit(encB(info.checkAddr - g.pos()))
	g.code[info.exitPatch] = encBcond(COND_EQ, g.pos()-info.exitPatch)
```

- [ ] **Step 5: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add WHILE/WEND loop support"
```

### Task 13: ON GOTO / ON GOSUB

**Files:**
- Modify: `codegen/darwin_arm64.go` (compileStatement)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_OnGoto(t *testing.T) {
	src := "10 X = 2\n20 ON X GOTO 40, 50, 60\n30 PRINT \"fall\"\n35 GOTO 70\n40 PRINT \"one\"\n45 GOTO 70\n50 PRINT \"two\"\n55 GOTO 70\n60 PRINT \"three\"\n70 END\n"
	got := runNative(t, src)
	if got != "two\n" {
		t.Errorf("ON GOTO: got %q, want %q", got, "two\n")
	}
}

func TestNative_OnGoto_OutOfRange(t *testing.T) {
	src := "10 X = 5\n20 ON X GOTO 40, 50\n30 PRINT \"fall\"\n35 GOTO 60\n40 PRINT \"one\"\n45 GOTO 60\n50 PRINT \"two\"\n60 END\n"
	got := runNative(t, src)
	if got != "fall\n" {
		t.Errorf("ON GOTO out of range: got %q, want %q", got, "fall\n")
	}
}

func TestNative_OnGosub(t *testing.T) {
	src := "10 X = 1\n20 ON X GOSUB 50, 60\n30 PRINT \"back\"\n40 END\n50 PRINT \"sub1\"\n55 RETURN\n60 PRINT \"sub2\"\n65 RETURN\n"
	got := runNative(t, src)
	if got != "sub1\nback\n" {
		t.Errorf("ON GOSUB: got %q, want %q", got, "sub1\nback\n")
	}
}
```

- [ ] **Step 2: Implement compileOnGoto**

Follow spec §2.2: evaluate expr → FCVTZS → X9, save to stack. For each target i: LDR X9, CMP #i, B.NE skip, unconditional B target (using gotoPatch for forward refs), skip label. Pop stack at end.

- [ ] **Step 3: Implement compileOnGosub**

Same dispatch chain but wrapped in GOSUB frame per spec §2.2: push return address first, dispatch chain, fall-through pops frame.

- [ ] **Step 4: Add cases to compileStatement and collectFromStatement**

Walk the expression in OnGotoStatement/OnGosubStatement.

- [ ] **Step 5: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add ON GOTO and ON GOSUB computed branches"
```

---

## Chunk 5: Phase 2c–2e — READ/DATA, DEF FN, PRINT USING

### Task 14: READ / DATA / RESTORE

**Files:**
- Modify: `codegen/darwin_arm64.go` (two-pass DATA collection, compile READ/RESTORE)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_ReadData_Numeric(t *testing.T) {
	src := "10 READ X, Y\n20 PRINT X; Y\n30 DATA 10, 20\n"
	got := runNative(t, src)
	if got != " 10 20\n" {
		t.Errorf("READ/DATA numeric: got %q, want %q", got, " 10 20\n")
	}
}

func TestNative_ReadData_String(t *testing.T) {
	src := "10 READ A$\n20 PRINT A$\n30 DATA \"hello\"\n"
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("READ/DATA string: got %q, want %q", got, "hello\n")
	}
}

func TestNative_ReadData_MultiLine(t *testing.T) {
	src := "10 READ X\n20 READ Y\n30 PRINT X+Y\n40 DATA 3\n50 DATA 7\n"
	got := runNative(t, src)
	if got != " 10\n" {
		t.Errorf("READ multiline DATA: got %q, want %q", got, " 10\n")
	}
}

func TestNative_Restore(t *testing.T) {
	src := "10 READ X\n20 RESTORE\n30 READ Y\n40 PRINT X; Y\n50 DATA 42\n"
	got := runNative(t, src)
	if got != " 42 42\n" {
		t.Errorf("RESTORE: got %q, want %q", got, " 42 42\n")
	}
}
```

- [ ] **Step 2: Implement DATA collection in pass 1**

Walk all lines, collect DataStatement values into `g.dataValues`. Build DATA table in rodata (16 bytes per entry: 8-byte type tag + 8-byte payload). Allocate `dataPtr` in heap.

- [ ] **Step 3: Implement READ compilation**

For each target: load dataPtr, bounds check, load entry from rodata, type check, assign to variable, increment dataPtr.

- [ ] **Step 4: Add DataStatement as no-op in compileStatement**

DATA statements generate no runtime code — their values are collected at compile time. Add `case *parser.DataStatement: // no-op` to `compileStatement` to prevent the default `os.Exit(1)`.

- [ ] **Step 5: Implement RESTORE compilation**

Store 0 (or computed index for RESTORE \<line\>) to dataPtr.

- [ ] **Step 5: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add READ/DATA/RESTORE statements"
```

### Task 15: DEF FN

**Files:**
- Modify: `codegen/darwin_arm64.go` (pass 1 collection, call compilation)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_DefFn_Simple(t *testing.T) {
	src := "10 DEF FN DOUBLE(X) = X * 2\n20 PRINT FN DOUBLE(5)\n"
	got := runNative(t, src)
	if got != " 10\n" {
		t.Errorf("DEF FN: got %q, want %q", got, " 10\n")
	}
}

func TestNative_DefFn_MultiParam(t *testing.T) {
	src := "10 DEF FN ADD(X, Y) = X + Y\n20 PRINT FN ADD(3, 7)\n"
	got := runNative(t, src)
	if got != " 10\n" {
		t.Errorf("DEF FN multi: got %q, want %q", got, " 10\n")
	}
}

func TestNative_DefFn_Shadow(t *testing.T) {
	src := "10 X = 100\n20 DEF FN F(X) = X + 1\n30 PRINT FN F(5)\n40 PRINT X\n"
	got := runNative(t, src)
	if got != " 6\n 100\n" {
		t.Errorf("DEF FN shadow: got %q, want %q", got, " 6\n 100\n")
	}
}
```

- [ ] **Step 2: Add defFnInfo type and map to struct**

- [ ] **Step 3: Collect DEF FN in pass 1**

In `collectFromStatement`, handle `*parser.DefFnStatement`: record in `g.defFns`, `allocVar` for each param, `collectFromExpr(body)`.

- [ ] **Step 4: Compile DefFnStatement as no-op, compile FN calls**

Add `case *parser.DefFnStatement: // no-op` to `compileStatement` (the definition generates no runtime code — the body is compiled inline at call sites).

FN calls are detected in `compileBuiltinNumeric` by "FN" prefix on ArrayAccessExpression name: save globals to stack, eval args to param heap offsets, compile body expression, restore globals from stack.

- [ ] **Step 5: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add DEF FN single-expression user functions"
```

### Task 16: PRINT USING

**Files:**
- Modify: `codegen/runtime_arm64.go` (printusing subroutine)
- Modify: `codegen/darwin_arm64.go` (compile PrintUsingStatement)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_PrintUsing_Numeric(t *testing.T) {
	src := "10 PRINT USING \"###.##\"; 3.14\n"
	got := runNative(t, src)
	if got != "  3.14\n" {
		t.Errorf("PRINT USING numeric: got %q, want %q", got, "  3.14\n")
	}
}

func TestNative_PrintUsing_String(t *testing.T) {
	src := "10 PRINT USING \"!\"; \"Hello\"\n"
	got := runNative(t, src)
	if got != "H\n" {
		t.Errorf("PRINT USING string: got %q, want %q", got, "H\n")
	}
}

func TestNative_PrintUsing_Dollar(t *testing.T) {
	src := "10 PRINT USING \"$$###.##\"; 1.5\n"
	got := runNative(t, src)
	if got != "  $1.50\n" {
		t.Errorf("PRINT USING dollar: got %q, want %q", got, "  $1.50\n")
	}
}
```

- [ ] **Step 2: Implement printusing subroutine in runtime_arm64.go**

This is the most complex single subroutine (~300-400 instructions). See spec §2.5 for format character handling. Input: X0=type, D0=numeric value or X11/X12=string, X9/X10=format string. Output: X9/X10=updated format position.

- [ ] **Step 3: Compile PrintUsingStatement**

Handle in `compileStatement`. Evaluate format → save to stack. For each item: evaluate, set up registers per spec (MOV X11,X9/MOV X12,X10 for strings), reload format from stack, BL printusing, save updated format.

- [ ] **Step 4: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add PRINT USING formatted output"
```

---

## Chunk 6: Phase 3a — Arrays (DIM)

### Task 17: DIM / Array Access / Array Assignment

**Files:**
- Modify: `codegen/darwin_arm64.go` (struct, pass 1, compile DIM, array access, array assign)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_DIM_1D(t *testing.T) {
	src := "10 DIM A(5)\n20 A(3) = 42\n30 PRINT A(3)\n"
	got := runNative(t, src)
	if got != " 42\n" {
		t.Errorf("DIM 1D: got %q, want %q", got, " 42\n")
	}
}

func TestNative_DIM_2D(t *testing.T) {
	src := "10 DIM M(2,3)\n20 M(1,2) = 99\n30 PRINT M(1,2)\n"
	got := runNative(t, src)
	if got != " 99\n" {
		t.Errorf("DIM 2D: got %q, want %q", got, " 99\n")
	}
}

func TestNative_DIM_String(t *testing.T) {
	src := "10 DIM A$(3)\n20 A$(1) = \"hello\"\n30 PRINT A$(1)\n"
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("DIM string: got %q, want %q", got, "hello\n")
	}
}

func TestNative_DIM_ZeroInit(t *testing.T) {
	src := "10 DIM A(5)\n20 PRINT A(3)\n"
	got := runNative(t, src)
	if got != " 0\n" {
		t.Errorf("DIM zero init: got %q, want %q", got, " 0\n")
	}
}

func TestNative_DIM_Loop(t *testing.T) {
	src := "10 DIM A(5)\n20 FOR I = 0 TO 5\n30 A(I) = I * I\n40 NEXT\n50 PRINT A(3)\n"
	got := runNative(t, src)
	if got != " 9\n" {
		t.Errorf("DIM loop: got %q, want %q", got, " 9\n")
	}
}
```

- [ ] **Step 2: Add arrayInfo type and arrays map**

```go
type arrayInfo struct {
	heapOffset int // offset of descriptor in heap
	ndims      int // number of dimensions
	isString   bool
}
```

- [ ] **Step 3: Handle DIM in pass 1 (collectFromStatement)**

For each ArrayDecl: record in `g.arrays`. Allocate descriptor header in heap (8 + 8*ndims bytes). Walk dimension expressions. Note: actual element storage is allocated at runtime (DIM is compiled as code).

- [ ] **Step 4: Compile DimStatement**

Emit code per spec §3.1: evaluate each dimension, store dim sizes in descriptor, compute total elements, heap check, bump X21, zero-initialize.

- [ ] **Step 5: Compile array access in compileExpr and compileStringExpr**

In `compileExpr`, when `ArrayAccessExpression` name is in `g.arrays`: load dim sizes from descriptor, evaluate indices, bounds check, Horner's method for linear offset, load value.

Same for `compileStringExpr` for string arrays.

- [ ] **Step 6: Compile ArrayAssignStatement**

Same index computation, then store value instead of load.

- [ ] **Step 7: Handle OPTION BASE**

In `collectFromStatement`, add `case *parser.OptionBaseStatement:` → set `g.optionBase = s.Base`. In `compileStatement`, add `case *parser.OptionBaseStatement:` as a no-op (declaration already processed in pass 1). The `optionBase` value affects DIM element count (step 4) and index adjustment (step 5).

- [ ] **Step 8: Handle default (undimensioned) arrays**

In pass 1, if ArrayAccessExpression references a name not in `g.arrays` and not a builtin, auto-create with DIM(10) per dimension.

- [ ] **Step 9: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/codegen_test.go
git commit -m "codegen: add DIM arrays with arbitrary dimensions and OPTION BASE"
```

---

## Chunk 7: Phase 3b–3c — Error Handling, File I/O

### Task 18: Error Handling (ON ERROR GOTO, RESUME, ERROR, ERR/ERL)

**Files:**
- Modify: `codegen/darwin_arm64.go` (struct, pass 1, compile statements, ERR/ERL in expressions)
- Modify: `codegen/runtime_arm64.go` (error_dispatch subroutine)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_OnErrorGoto(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ERROR 11\n30 PRINT \"resumed\"\n40 END\n50 PRINT \"caught\"\n60 RESUME NEXT\n"
	got := runNative(t, src)
	if got != "caught\nresumed\n" {
		t.Errorf("ON ERROR GOTO: got %q, want %q", got, "caught\nresumed\n")
	}
}

func TestNative_ERR_ERL(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ERROR 99\n30 END\n50 PRINT ERR; ERL\n60 RESUME NEXT\n"
	got := runNative(t, src)
	if got != " 99 20\n" {
		t.Errorf("ERR/ERL: got %q, want %q", got, " 99 20\n")
	}
}

func TestNative_OnErrorGoto_Disable(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ON ERROR GOTO 0\n30 PRINT \"ok\"\n40 END\n50 PRINT \"handler\"\n"
	got := runNative(t, src)
	if got != "ok\n" {
		t.Errorf("ON ERROR GOTO 0: got %q, want %q", got, "ok\n")
	}
}
```

- [ ] **Step 2: Allocate error handling heap state in pass 1**

40 bytes: errorTarget, errCode, errLine, resumeAddr, resumeNextAddr.

- [ ] **Step 3: Build line address table in rodata**

After pass 2, when all line addresses are known, build a table of `{lineNum, instrOffset}` pairs.

- [ ] **Step 4: Implement error_dispatch subroutine**

Per spec §3.2. Stores ERR/ERL/resume addresses, checks errorTarget, branches to handler or prints error and exits.

- [ ] **Step 5: Compile ON ERROR GOTO, RESUME, ERROR statements**

- [ ] **Step 6: Handle ERR/ERL in compileExpr**

Detect "ERR" and "ERL" variable names, load from fixed heap offsets.

- [ ] **Step 7: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add error handling (ON ERROR GOTO, RESUME, ERROR, ERR/ERL)"
```

### Task 19: File I/O (OPEN, CLOSE, PRINT#, INPUT#, LINE INPUT#, EOF)

**Files:**
- Modify: `codegen/darwin_arm64.go` (struct, pass 1, compile statements)
- Modify: `codegen/runtime_arm64.go` (readlineFile subroutine)
- Modify: `codegen/codegen_test.go`

- [ ] **Step 1: Write tests**

```go
func TestNative_FileIO_WriteRead(t *testing.T) {
	src := `10 OPEN "test.tmp" FOR OUTPUT AS #1
20 PRINT #1, "hello"
30 CLOSE #1
40 OPEN "test.tmp" FOR INPUT AS #1
50 LINE INPUT #1, A$
60 CLOSE #1
70 PRINT A$
`
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("File I/O write/read: got %q, want %q", got, "hello\n")
	}
}

func TestNative_EOF(t *testing.T) {
	src := `10 OPEN "eof.tmp" FOR OUTPUT AS #1
20 PRINT #1, "line1"
30 CLOSE #1
40 OPEN "eof.tmp" FOR INPUT AS #1
50 LINE INPUT #1, A$
60 IF EOF(1) THEN PRINT "eof"
70 CLOSE #1
`
	got := runNative(t, src)
	if got != "eof\n" {
		t.Errorf("EOF: got %q, want %q", got, "eof\n")
	}
}
```

Note: File tests need temp file cleanup. The `runNative` helper uses `t.TempDir()` for the binary — file I/O tests should either use absolute paths in the temp dir or arrange cleanup.

- [ ] **Step 2: Allocate file descriptor table in heap (pass 1)**

96 bytes (3 slots × 32 bytes). Initialize fd fields to -1 in prologue.

- [ ] **Step 3: Implement readlineFile subroutine in runtime_arm64.go**

Same as readline but takes fd in X0 instead of hardcoded stdin.

- [ ] **Step 4: Compile OPEN statement**

Evaluate file number, bounds check, evaluate filename, null-terminate, syscall open, store fd/mode in slot.

- [ ] **Step 5: Compile CLOSE statement**

Load fd, syscall close, reset slot.

- [ ] **Step 6: Compile PRINT# statement**

Factor out shared print logic with parameterized fd. Load fd from file table before printing.

- [ ] **Step 7: Compile INPUT# and LINE INPUT# statements**

Load fd, BL readlineFile, parse/assign variables.

- [ ] **Step 8: Implement EOF function in compileBuiltinNumeric**

Peek-read from fd, buffer the byte in slot, return true/false.

- [ ] **Step 9: Run tests and commit**

```bash
git add codegen/darwin_arm64.go codegen/runtime_arm64.go codegen/codegen_test.go
git commit -m "codegen: add sequential file I/O (OPEN, CLOSE, PRINT#, INPUT#, LINE INPUT#, EOF)"
```

---

## Final Validation

### Task 20: Integration Test and Full Regression

- [ ] **Step 1: Run the complete test suite**

```bash
cd /Users/haakon/src/golang/basic && go test ./... -v
```

- [ ] **Step 2: Test with a non-trivial BASIC program**

Create a test that exercises multiple features together:

```go
func TestNative_Integration(t *testing.T) {
	src := `10 DIM A(10)
20 FOR I = 1 TO 10
30 A(I) = I * I
40 NEXT
50 DEF FN SUM(N) = N * (N + 1) * (2*N + 1) / 6
60 PRINT "Sum of squares:"; FN SUM(10)
70 S = 0
80 I = 1
90 WHILE I <= 10
100 S = S + A(I)
110 I = I + 1
120 WEND
130 PRINT "Array sum:"; S
`
	got := runNative(t, src)
	expected := "Sum of squares: 385\nArray sum: 385\n"
	if got != expected {
		t.Errorf("integration: got %q, want %q", got, expected)
	}
}
```

- [ ] **Step 3: Commit final integration test**

```bash
git add codegen/codegen_test.go
git commit -m "codegen: add integration test exercising multiple new features"
```
