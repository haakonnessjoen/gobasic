package codegen

// runtime_arm64.go — ARM64 runtime subroutine emitters.
// These are appended to the code segment after the user's compiled BASIC code.
// Each subroutine is called via BL and returns via RET.

// emitWriteStringToFd emits a write(fd, ptr, len) for a rodata string.
func (g *basicARM64Gen) emitWriteStringToFd(fd int, s string) {
	ref := g.strings[s]
	emitMovImm(&g.code, 0, X0, uint64(fd))
	if ref.offset == 0 {
		g.emit(encMovReg(1, X1, X19))
	} else if ref.offset <= 0xFFF {
		g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
	} else {
		emitMovImm(&g.code, 1, X1, uint64(ref.offset))
		g.emit(encAddReg(1, X1, X19, X1))
	}
	emitMovImm(&g.code, 0, X2, uint64(ref.length))
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
}

// emitWriteStringRegs emits write(1, X9, X10) for a string in registers.
func (g *basicARM64Gen) emitWriteStringRegs() {
	g.emit(encMovz(0, X0, 1, 0))    // stdout
	g.emit(encMovReg(1, X1, X9))     // buf ptr
	g.emit(encMovReg(1, X2, X10))    // len
	g.emit(encMovz(0, X16, 4, 0))    // write
	g.emit(encSvc(0x80))
}

func (g *basicARM64Gen) emitWriteString(s string) {
	ref := g.strings[s]
	g.emit(encMovz(0, X0, 1, 0)) // stdout
	if ref.offset == 0 {
		g.emit(encMovReg(1, X1, X19))
	} else if ref.offset <= 0xFFF {
		g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
	} else {
		emitMovImm(&g.code, 1, X1, uint64(ref.offset))
		g.emit(encAddReg(1, X1, X19, X1))
	}
	emitMovImm(&g.code, 0, X2, uint64(ref.length))
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
}

// --- Printnum subroutine ---
// Called via BL. Input: D0 = value to print. Clobbers X0-X15, D0-D4.
// Prints the float64 value to stdout as a decimal string.

func (g *basicARM64Gen) emitPrintnumSubroutine() {
	// STP X29, X30, [SP, #-96]!
	g.emit(encStpPre64(X29, X30, SP, -96))
	// MOV X29, SP (ADD X29, SP, #0 — can't use ORR for SP)
	g.emit(encAddImm(1, X29, SP, 0, 0))
	// X15 = SP + 16 (output buffer pointer, advances forward)
	g.emit(encAddImm(1, X15, SP, 16, 0))

	// Check for Inf/NaN: finite * 0 = 0, but Inf * 0 = NaN
	g.emit(encFmovFromGen(D1, XZR))  // D1 = 0.0
	g.emit(encFmul(D2, D0, D1))      // D2 = D0 * 0 (NaN if D0 is Inf)
	g.emit(encFcmp(D2, D2))          // NaN != NaN sets VS flag
	notInfBranch := g.pos()
	g.emit(0) // placeholder B.VC .not_inf (VC = ordered = finite)
	// It's Inf: print sign if negative, print "Inf", return
	g.emit(encFmovToGen(X9, D0))
	notNegBranch := g.pos()
	g.emit(0) // placeholder TBZ X9, #63, .notneg
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	notNegAddr := g.pos()
	g.code[notNegBranch] = encTbz(X9, 63, notNegAddr-notNegBranch)
	// Write "Inf"
	g.emit(encMovz(0, X13, 'I', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'n', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'f', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// Write to stdout
	g.emit(encMovz(0, X0, 1, 0))          // fd = 1 (stdout)
	g.emit(encAddImm(1, X1, SP, 16, 0))   // buf = SP+16
	g.emit(encSubReg(1, X2, X15, X1))     // len = X15 - X1
	g.emit(encMovz(0, X16, 4, 0))         // write syscall
	g.emit(encSvc(0x80))
	// Epilogue: LDP X29, X30, [SP], #96; RET
	g.emit(encLdpPost64(X29, X30, SP, 96))
	g.emit(encRet())
	// .not_inf:
	g.code[notInfBranch] = encBcond(COND_VC, g.pos()-notInfBranch)

	// Handle sign: FMOV X9, D0; TBZ X9, #63, .nonneg
	g.emit(encFmovToGen(X9, D0))
	nonnegBranch := g.pos()
	g.emit(0) // placeholder TBZ
	// Negative: negate, write '-'
	g.emit(encFneg(D0, D0))
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// .nonneg:
	g.code[nonnegBranch] = encTbz(X9, 63, g.pos()-nonnegBranch)

	// Split integer and fractional parts
	// FCVTZS X9, D0 — integer part
	g.emit(encFcvtzs(X9, D0))
	// SCVTF D1, X9 — convert back
	g.emit(encScvtf(D1, X9))
	// FSUB D2, D0, D1 — fractional part
	g.emit(encFsub(D2, D0, D1))

	// Format integer part reversed into scratch buffer at [SP+64..SP+83]
	// X10 = SP+64 (scratch), X11 = digit count, X12 = 10
	g.emit(encAddImm(1, X10, SP, 64, 0))
	g.emit(encMovz(1, X11, 0, 0))
	g.emit(encMovz(1, X12, 10, 0))

	// CBZ X9, .zero
	zeroBranch := g.pos()
	g.emit(0) // placeholder

	// .intloop:
	intloopAddr := g.pos()
	// CBZ X9, .copyint
	copyintBranch := g.pos()
	g.emit(0) // placeholder
	// UDIV X13, X9, X12
	g.emit(encUdiv(1, X13, X9, X12))
	// MSUB X14, X13, X12, X9 (remainder)
	g.emit(encMsub(1, X14, X13, X12, X9))
	// ADD W14, W14, #'0'
	g.emit(encAddImm(0, X14, X14, '0', 0))
	// Store digit at [X10+X11]: use X0 as temp address
	g.emit(encAddReg(1, X0, X10, X11))
	g.emit(encStrb(X14, X0, 0))
	// X11++
	g.emit(encAddImm(1, X11, X11, 1, 0))
	// X9 = X13 (quotient)
	g.emit(encMovReg(1, X9, X13))
	// B .intloop
	g.emit(encB(intloopAddr - g.pos()))

	// .zero: store '0', count = 1
	zeroAddr := g.pos()
	g.code[zeroBranch] = encCbz(1, X9, zeroAddr-zeroBranch)
	g.emit(encMovz(0, X14, '0', 0))
	g.emit(encStrb(X14, X10, 0))
	g.emit(encMovz(1, X11, 1, 0))

	// .copyint: reverse digits from scratch [X10..X10+X11-1] into output [X15..]
	copyintAddr := g.pos()
	g.code[copyintBranch] = encCbz(1, X9, copyintAddr-copyintBranch)
	// X13 = X11 - 1 (index from end of reversed digits)
	g.emit(encSubImm(1, X13, X11, 1, 0))
	// .revloop:
	revloopAddr := g.pos()
	// Load digit from [X10+X13]
	g.emit(encAddReg(1, X0, X10, X13))
	g.emit(encLdrb(X14, X0, 0))
	// Store to [X15]
	g.emit(encStrb(X14, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// SUBS X13, X13, #1
	g.emit(encSubsImm(1, X13, X13, 1))
	// B.GE .revloop
	g.emit(encBcond(COND_GE, revloopAddr-g.pos()))

	// Check fractional part: FCMP D2, #0.0; B.EQ .write
	g.emit(encFcmpZero(D2))
	writeBranch := g.pos()
	g.emit(0) // placeholder B.EQ

	// Add decimal point
	g.emit(encMovz(0, X13, '.', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// Save frac start position for trailing zero trimming
	g.emit(encMovReg(1, X3, X15)) // X3 = frac digit start

	// Up to 9 fractional digits
	g.emit(encMovz(1, X11, 9, 0))

	// .fracloop:
	fracloopAddr := g.pos()
	fracExitBranch := g.pos()
	g.emit(0) // placeholder CBZ X11

	// D2 *= 10: MOV X13, #10; SCVTF D3, X13; FMUL D2, D2, D3
	g.emit(encMovz(1, X13, 10, 0))
	g.emit(encScvtf(D3, X13))
	g.emit(encFmul(D2, D2, D3))
	// digit = FCVTZS X13, D2
	g.emit(encFcvtzs(X13, D2))
	// D2 -= digit: SCVTF D4, X13; FSUB D2, D2, D4
	g.emit(encScvtf(D4, X13))
	g.emit(encFsub(D2, D2, D4))
	// Store ASCII digit
	g.emit(encAddImm(0, X13, X13, '0', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// X11--
	g.emit(encSubImm(1, X11, X11, 1, 0))
	// B .fracloop
	g.emit(encB(fracloopAddr - g.pos()))

	// .fracexit:
	fracExitAddr := g.pos()
	g.code[fracExitBranch] = encCbz(1, X11, fracExitAddr-fracExitBranch)

	// Trim trailing zeros: back up X15 while [X15-1] == '0'
	trimloopAddr := g.pos()
	g.emit(encSubImm(1, X15, X15, 1, 0))
	g.emit(encLdrb(X13, X15, 0))
	g.emit(encCmpImm(0, X13, '0'))
	g.emit(encBcond(COND_EQ, trimloopAddr-g.pos()))
	// If we hit '.', also remove it
	g.emit(encCmpImm(0, X13, '.'))
	trimDotBranch := g.pos()
	g.emit(0) // placeholder B.EQ .write
	// Keep the last non-'0' char
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// .write:
	writeAddr := g.pos()
	g.code[writeBranch] = encBcond(COND_EQ, writeAddr-writeBranch)
	g.code[trimDotBranch] = encBcond(COND_EQ, writeAddr-trimDotBranch)

	// write(1, buf, len)
	g.emit(encAddImm(1, X1, SP, 16, 0))     // X1 = buffer start
	g.emit(encSubReg(1, X2, X15, X1))        // X2 = length
	g.emit(encMovz(0, X0, 1, 0))             // stdout
	g.emit(encMovz(0, X16, 4, 0))            // write
	g.emit(encSvc(0x80))

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 96))
	g.emit(encRet())
}

// --- Readline subroutine ---
// Reads a line from stdin into the string heap area.
// Returns: X9 = pointer to line, X10 = length (excluding newline).
// Bumps X21 by the bytes read. Clobbers X0-X3, X9-X15.

func (g *basicARM64Gen) emitReadlineSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -32))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// X13 = start of allocation (X21), X14 = byte count
	g.emit(encMovReg(1, X13, X21))
	g.emit(encMovz(1, X14, 0, 0))

	// .readloop:
	readLoop := g.pos()
	// read(0, X21, 1) — read one byte into current X21 position
	g.emit(encMovz(0, X0, 0, 0))   // stdin
	g.emit(encMovReg(1, X1, X21))   // buffer = current alloc pointer
	g.emit(encMovz(0, X2, 1, 0))   // count = 1
	g.emit(encMovz(0, X16, 3, 0))  // read syscall
	g.emit(encSvc(0x80))

	// Check if read returned 0 (EOF)
	cbzEof := g.pos()
	g.emit(0) // placeholder CBZ X0, .done

	// Check if byte is '\n'
	g.emit(encLdrb(X15, X21, 0))
	g.emit(encCmpImm(0, X15, '\n'))
	newlineBranch := g.pos()
	g.emit(0) // placeholder B.EQ .done

	// Not newline: advance pointer and counter
	g.emit(encAddImm(1, X21, X21, 1, 0))
	g.emit(encAddImm(1, X14, X14, 1, 0))

	// Check heap overflow before next read
	g.emit(encSubReg(1, X0, X21, X20))
	emitMovImm(&g.code, 1, X1, uint64(g.heapSize))
	g.emit(encCmpReg(1, X0, X1))
	g.oomPatches = append(g.oomPatches, g.pos())
	g.emit(0) // B.GT oom

	g.emit(encB(readLoop - g.pos()))

	// .done:
	doneAddr := g.pos()
	g.code[cbzEof] = encCbz(1, X0, doneAddr-cbzEof)
	g.code[newlineBranch] = encBcond(COND_EQ, doneAddr-newlineBranch)

	// Result: X9 = line start, X10 = length
	g.emit(encMovReg(1, X9, X13))
	g.emit(encMovReg(1, X10, X14))

	g.emit(encLdpPost64(X29, X30, SP, 32))
	g.emit(encRet())
}

// --- Atof subroutine ---
// Converts a decimal string to float64.
// Input: X9 = string ptr, X10 = string len. Output: D0.
// Handles optional leading '-', integer part, optional '.' + fractional part.
// Clobbers X0-X3, X9-X15, D0-D4.

func (g *basicARM64Gen) emitAtofSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// D0 = 0.0 (accumulator), X11 = index, X12 = sign, X3 = digit count
	g.emit(encFmovFromGen(D0, XZR))
	g.emit(encMovz(1, X11, 0, 0))
	g.emit(encMovz(1, X12, 0, 0))
	g.emit(encMovz(1, X3, 0, 0)) // digit count = 0

	// Skip leading spaces
	skipSpaceLoop := g.pos()
	g.emit(encCmpReg(1, X11, X10))
	skipSpaceDone := g.pos()
	g.emit(0) // B.GE .done (empty string → 0)
	g.emit(encLdrbReg(X13, X9, X11))
	g.emit(encCmpImm(0, X13, ' '))
	skipSpaceNotSpace := g.pos()
	g.emit(0) // B.NE .check_sign
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encB(skipSpaceLoop - g.pos()))

	// .check_sign:
	checkSignAddr := g.pos()
	g.code[skipSpaceNotSpace] = encBcond(COND_NE, checkSignAddr-skipSpaceNotSpace)

	// Check for '-'
	g.emit(encCmpImm(0, X13, '-'))
	notMinus := g.pos()
	g.emit(0) // B.NE .check_plus
	g.emit(encMovz(1, X12, 1, 0)) // sign = negative
	g.emit(encAddImm(1, X11, X11, 1, 0))
	minusDone := g.pos()
	g.emit(0) // B .int_part

	// .check_plus:
	checkPlusAddr := g.pos()
	g.code[notMinus] = encBcond(COND_NE, checkPlusAddr-notMinus)
	g.emit(encCmpImm(0, X13, '+'))
	notPlus := g.pos()
	g.emit(0) // B.NE .int_part
	g.emit(encAddImm(1, X11, X11, 1, 0))

	// .int_part: parse integer digits, D0 = D0 * 10 + digit
	intPartAddr := g.pos()
	g.code[minusDone] = encB(intPartAddr - minusDone)
	g.code[notPlus] = encBcond(COND_NE, intPartAddr-notPlus)

	intLoop := g.pos()
	g.emit(encCmpReg(1, X11, X10))
	intDone := g.pos()
	g.emit(0) // B.GE .apply_sign
	g.emit(encLdrbReg(X13, X9, X11))
	// Check if digit: X13 - '0' < 10
	g.emit(encSubImm(0, X14, X13, '0', 0)) // X14 = char - '0'
	g.emit(encCmpImm(0, X14, 10))
	notDigit := g.pos()
	g.emit(0) // B.HS .check_dot (unsigned: handles char < '0')
	// D0 = D0 * 10 + digit
	g.emit(encMovz(1, X15, 10, 0))
	g.emit(encScvtf(D1, X15))       // D1 = 10.0
	g.emit(encFmul(D0, D0, D1))     // D0 *= 10
	g.emit(encScvtf(D2, X14))       // D2 = digit
	g.emit(encFadd(D0, D0, D2))     // D0 += digit
	g.emit(encAddImm(1, X3, X3, 1, 0)) // digit count++
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encB(intLoop - g.pos()))

	// .check_dot: is it '.'?
	checkDotAddr := g.pos()
	g.code[notDigit] = encBcond(COND_HS, checkDotAddr-notDigit)
	g.emit(encCmpImm(0, X13, '.'))
	applySignBranch := g.pos()
	g.emit(0) // B.NE .apply_sign (not a digit or dot → done)
	g.emit(encAddImm(1, X11, X11, 1, 0)) // skip '.'

	// .frac_part: D3 = divisor (starts at 10, multiplied by 10 each digit)
	g.emit(encMovz(1, X15, 10, 0))
	g.emit(encScvtf(D3, X15)) // D3 = 10.0

	fracLoop := g.pos()
	g.emit(encCmpReg(1, X11, X10))
	fracDone := g.pos()
	g.emit(0) // B.GE .apply_sign
	g.emit(encLdrbReg(X13, X9, X11))
	g.emit(encSubImm(0, X14, X13, '0', 0))
	g.emit(encCmpImm(0, X14, 10))
	fracNotDigit := g.pos()
	g.emit(0) // B.HS .apply_sign (unsigned: non-digit ends fraction)
	// D0 += digit / D3
	g.emit(encScvtf(D2, X14))       // D2 = digit
	g.emit(encFdiv(D2, D2, D3))     // D2 = digit / divisor
	g.emit(encFadd(D0, D0, D2))     // D0 += fraction
	g.emit(encAddImm(1, X3, X3, 1, 0)) // digit count++
	// D3 *= 10 (increase divisor)
	g.emit(encMovz(1, X15, 10, 0))
	g.emit(encScvtf(D4, X15))
	g.emit(encFmul(D3, D3, D4))
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encB(fracLoop - g.pos()))

	// .apply_sign:
	applySignAddr := g.pos()
	g.code[skipSpaceDone] = encBcond(COND_GE, applySignAddr-skipSpaceDone)
	g.code[intDone] = encBcond(COND_GE, applySignAddr-intDone)
	g.code[applySignBranch] = encBcond(COND_NE, applySignAddr-applySignBranch)
	g.code[fracDone] = encBcond(COND_GE, applySignAddr-fracDone)
	g.code[fracNotDigit] = encBcond(COND_HS, applySignAddr-fracNotDigit)

	// If sign is negative, negate D0
	noBranch := g.pos()
	g.emit(0) // CBZ X12, .check_digits
	g.emit(encFneg(D0, D0))

	// .check_digits: set X0 = (X3 == 0) ? 1 : 0
	checkDigits := g.pos()
	g.code[noBranch] = encCbz(1, X12, checkDigits-noBranch)
	noErrorBranch := g.pos()
	g.emit(0) // CBNZ X3, .success (at least one digit parsed)
	g.emit(encMovz(1, X0, 1, 0)) // X0 = 1 (error: no digits)
	successJump := g.pos()
	g.emit(0) // B .ret

	// .success:
	successAddr := g.pos()
	g.code[noErrorBranch] = encCbnz(1, X3, successAddr-noErrorBranch)
	g.emit(encMovz(1, X0, 0, 0)) // X0 = 0 (success)

	// .ret:
	g.code[successJump] = encB(g.pos() - successJump)
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- Pow subroutine ---
// Input: D1 = base, D0 = exponent. Output: D0 = base^exponent.
// Handles integer exponents via exponentiation by squaring.
// Negative integer exponents compute base^|exp| then invert.
// Non-integer exponents return 0 (placeholder for Task 7).
// Clobbers X9-X10, D0-D4.

func (g *basicARM64Gen) emitPowSubroutine() {
	oneOff := g.addFloat64(1.0)

	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -48))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Save base and exponent to stack
	g.emit(encStrFpUoff(D1, SP, 16)) // [SP+16] = base
	g.emit(encStrFpUoff(D0, SP, 24)) // [SP+24] = exponent

	// Special case: x^0 = 1
	g.emit(encFcmpZero(D0))
	returnOneBranch := g.pos()
	g.emit(0) // placeholder B.EQ .return_one

	// Check if exponent is integer
	g.emit(encFcvtzs(X9, D0)) // X9 = int(exp)
	g.emit(encScvtf(D2, X9))  // D2 = double(int(exp))
	g.emit(encFcmp(D0, D2))
	nonIntBranch := g.pos()
	g.emit(0) // placeholder B.NE .non_integer

	// Check sign of exponent; X10 = negative flag
	g.emit(encMovz(1, X10, 0, 0)) // X10 = 0 (positive)
	negExpBranch := g.pos()
	g.emit(0) // placeholder TBNZ X9, #63, .neg_exp
	startSqBranch := g.pos()
	g.emit(0) // placeholder B .start_sqloop

	// .neg_exp: negate exponent, set flag
	negExpAddr := g.pos()
	g.code[negExpBranch] = encTbnz(X9, 63, negExpAddr-negExpBranch)
	g.emit(encMovz(1, X10, 1, 0))     // mark negative
	g.emit(encSubReg(1, X9, XZR, X9)) // X9 = |exponent|

	// .start_sqloop: save neg flag, init loop
	startSqAddr := g.pos()
	g.code[startSqBranch] = encB(startSqAddr - startSqBranch)
	g.emit(encStrUoff64(X10, SP, 32))              // [SP+32] = neg flag
	g.emit(encLdrFpUoff(D3, X19, uint32(oneOff)))  // D3 = result = 1.0
	g.emit(encLdrFpUoff(D4, SP, 16))               // D4 = base

	// .sqloop: exponentiation by squaring
	sqloopAddr := g.pos()
	sqDoneBranch := g.pos()
	g.emit(0) // placeholder CBZ X9, .sq_done
	skipMulBranch := g.pos()
	g.emit(0) // placeholder TBZ X9, #0, .skip_mul
	g.emit(encFmul(D3, D3, D4)) // result *= base
	// .skip_mul:
	skipMulAddr := g.pos()
	g.code[skipMulBranch] = encTbz(X9, 0, skipMulAddr-skipMulBranch)
	g.emit(encFmul(D4, D4, D4))        // base *= base
	g.emit(encLsr(1, X9, X9, 1))       // exp >>= 1
	g.emit(encB(sqloopAddr - g.pos())) // B .sqloop

	// .sq_done: check if we need to invert
	sqDoneAddr := g.pos()
	g.code[sqDoneBranch] = encCbz(1, X9, sqDoneAddr-sqDoneBranch)
	g.emit(encLdrUoff64(X10, SP, 32))
	returnResultBranch := g.pos()
	g.emit(0) // placeholder CBZ X10, .return_result
	// Invert: result = 1.0 / result
	g.emit(encLdrFpUoff(D0, X19, uint32(oneOff))) // D0 = 1.0
	g.emit(encFdiv(D3, D0, D3))                   // D3 = 1.0 / D3

	// .return_result: move D3 → D0
	returnResultAddr := g.pos()
	g.code[returnResultBranch] = encCbz(1, X10, returnResultAddr-returnResultBranch)
	// FMOV D0, D3 (double-precision register move)
	g.emit(0x1E604000 | uint32(D0) | (uint32(D3) << 5))
	retBranch1 := g.pos()
	g.emit(0) // placeholder B .ret

	// .return_one: x^0 = 1
	returnOneAddr := g.pos()
	g.code[returnOneBranch] = encBcond(COND_EQ, returnOneAddr-returnOneBranch)
	g.emit(encLdrFpUoff(D0, X19, uint32(oneOff)))
	retBranch2 := g.pos()
	g.emit(0) // placeholder B .ret

	// .non_integer: placeholder for Task 7 (exp/log path)
	nonIntAddr := g.pos()
	g.code[nonIntBranch] = encBcond(COND_NE, nonIntAddr-nonIntBranch)
	g.emit(encFmovFromGen(D0, XZR)) // D0 = 0.0

	// .ret: epilogue
	retAddr := g.pos()
	g.code[retBranch1] = encB(retAddr - retBranch1)
	g.code[retBranch2] = encB(retAddr - retBranch2)
	g.emit(encLdpPost64(X29, X30, SP, 48))
	g.emit(encRet())
}
