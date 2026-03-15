package codegen

// runtime_arm64.go — ARM64 runtime subroutine emitters.
// These are appended to the code segment after the user's compiled BASIC code.
// Each subroutine is called via BL and returns via RET.

// --- Error dispatch subroutine ---
// Called via BL from ERROR statements.
// Input: X0 = error code, X1 = line number, X2 = resume addr, X3 = resume-next addr.
// Stores error state in heap, then either branches to the error handler
// or prints an error message and exits.

func (g *basicARM64Gen) emitErrorDispatchSubroutine() {
	// Note: this is called via BL, but we do NOT return via RET.
	// Instead we either BR to the error handler or exit.
	// We need to pop the return address that BL pushed to X30.
	// Actually, BL doesn't push to stack — it just stores return addr in X30.
	// We don't need X30 since we won't RET.

	// Store error state in heap
	g.emit(encStrUoff64(X0, X20, uint32(g.errCode)))        // ERR = error code
	g.emit(encStrUoff64(X1, X20, uint32(g.errLine)))        // ERL = line number
	g.emit(encStrUoff64(X2, X20, uint32(g.resumeAddr)))     // resume address
	g.emit(encStrUoff64(X3, X20, uint32(g.resumeNextAddr))) // resume-next address

	// Load error handler address
	g.emit(encLdrUoff64(X9, X20, uint32(g.errorTarget)))
	// If zero (no handler), print error and exit
	noHandlerBranch := g.pos()
	g.emit(0) // CBZ X9, .no_handler

	// Handler exists: branch to it
	g.emit(encBr(X9))

	// .no_handler: print "?Unhandled error\n" to stderr and exit(1)
	noHandlerAddr := g.pos()
	g.code[noHandlerBranch] = encCbz(1, X9, noHandlerAddr-noHandlerBranch)
	g.emitWriteStringToFd(2, "?Unhandled error\n")
	g.emit(encMovz(0, X0, 1, 0))  // exit code 1
	g.emit(encMovz(0, X16, 1, 0)) // exit syscall
	g.emit(encSvc(0x80))
}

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

	// .non_integer: compute base^exp via exp(exp * log(base))
	nonIntAddr := g.pos()
	g.code[nonIntBranch] = encBcond(COND_NE, nonIntAddr-nonIntBranch)
	// Load base from stack → D0
	g.emit(encLdrFpUoff(D0, SP, 16)) // D0 = base
	// BL log → D0 = log(base)
	g.logCalls = append(g.logCalls, g.pos())
	g.emit(0) // placeholder BL log
	// Load exponent from stack → D1
	g.emit(encLdrFpUoff(D1, SP, 24)) // D1 = exponent
	// D0 = exponent * log(base)
	g.emit(encFmul(D0, D0, D1))
	// BL exp → D0 = exp(exponent * log(base))
	g.expCalls = append(g.expCalls, g.pos())
	g.emit(0) // placeholder BL exp

	// .ret: epilogue
	retAddr := g.pos()
	g.code[retBranch1] = encB(retAddr - retBranch1)
	g.code[retBranch2] = encB(retAddr - retBranch2)
	g.emit(encLdpPost64(X29, X30, SP, 48))
	g.emit(encRet())
}

// --- EXP subroutine ---
// Input: D0 = x. Output: D0 = e^x.
// Uses range reduction: e^x = 2^n * e^r where n = round(x/ln2), r = x - n*ln2.
// e^r is computed via 7-term Taylor polynomial.
// Clobbers D0-D5, X9-X10.

func (g *basicARM64Gen) emitExpSubroutine() {
	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Constants
	ln2Off := g.addFloat64(0.6931471805599453)      // ln(2)
	invLn2Off := g.addFloat64(1.4426950408889634)    // 1/ln(2)
	c2Off := g.addFloat64(0.5)                        // 1/2!
	c3Off := g.addFloat64(1.0 / 6.0)                  // 1/3!
	c4Off := g.addFloat64(1.0 / 24.0)                 // 1/4!
	c5Off := g.addFloat64(1.0 / 120.0)                // 1/5!
	c6Off := g.addFloat64(1.0 / 720.0)                // 1/6!
	oneOff := g.addFloat64(1.0)
	biasBitsOff := g.addFloat64(0.0) // we'll use 0x3FF0000000000000 loaded as int
	_ = biasBitsOff

	// Range reduction: n = round(x / ln2)
	g.emit(encLdrFpUoff(D1, X19, uint32(invLn2Off))) // D1 = 1/ln2
	g.emit(encFmul(D1, D0, D1))                        // D1 = x / ln2
	g.emit(encFrintn(D1, D1))                           // D1 = round(x/ln2) = n (as double)

	// r = x - n * ln2
	g.emit(encLdrFpUoff(D2, X19, uint32(ln2Off))) // D2 = ln2
	g.emit(encFmul(D3, D1, D2))                    // D3 = n * ln2
	g.emit(encFsub(D0, D0, D3))                    // D0 = r = x - n*ln2

	// Save n (D1) for later; convert to integer for 2^n
	g.emit(encFcvtzs(X9, D1)) // X9 = n (integer)

	// Clamp n to avoid overflow
	// if n > 1023: return +Inf
	// if n < -1022: return 0.0
	g.emit(encMovz(1, X10, 1023, 0))
	g.emit(encCmpReg(1, X9, X10))
	overflowBranch := g.pos()
	g.emit(0) // B.GT .overflow

	// Check underflow: use MOVN for -1022 (which is ~1021 = 0xFFFFFFFFFFFFFC01)
	// Actually, let's just load -1022 via subtraction
	g.emit(encMovz(1, X10, 1022, 0))
	g.emit(encSubReg(1, X10, XZR, X10)) // X10 = -1022
	g.emit(encCmpReg(1, X9, X10))
	underflowBranch := g.pos()
	g.emit(0) // B.LT .underflow

	// Compute e^r via Horner's method (7-term Taylor):
	// e^r ≈ 1 + r*(1 + r*(1/2 + r*(1/6 + r*(1/24 + r*(1/120 + r/720)))))
	// D0 = r at this point
	// Working from inside out:
	// D4 = 1/720
	g.emit(encLdrFpUoff(D4, X19, uint32(c6Off)))
	// D4 = r * (1/720) = r/720
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1/120 + r/720
	g.emit(encLdrFpUoff(D5, X19, uint32(c5Off)))
	g.emit(encFadd(D4, D5, D4))
	// D4 = r * (1/120 + r/720)
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1/24 + r*(1/120 + r/720)
	g.emit(encLdrFpUoff(D5, X19, uint32(c4Off)))
	g.emit(encFadd(D4, D5, D4))
	// D4 = r * (1/24 + ...)
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1/6 + r*(...)
	g.emit(encLdrFpUoff(D5, X19, uint32(c3Off)))
	g.emit(encFadd(D4, D5, D4))
	// D4 = r * (1/6 + ...)
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1/2 + r*(...)
	g.emit(encLdrFpUoff(D5, X19, uint32(c2Off)))
	g.emit(encFadd(D4, D5, D4))
	// D4 = r * (1/2 + ...)
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1 + r*(...)
	g.emit(encLdrFpUoff(D5, X19, uint32(oneOff)))
	g.emit(encFadd(D4, D5, D4))
	// D4 = r * (1 + ...)
	g.emit(encFmul(D4, D0, D4))
	// D4 = 1 + r*(1 + ...)  = e^r
	g.emit(encLdrFpUoff(D5, X19, uint32(oneOff)))
	g.emit(encFadd(D4, D5, D4))

	// Compute 2^n via bit manipulation:
	// float64(1.0) has bits 0x3FF0000000000000. The exponent field is bits[62:52].
	// 2^n = reinterpret((1023+n) << 52) as double.
	// X9 = n (integer), add bias 1023
	g.emit(encAddImm(1, X9, X9, 0x3FF, 0)) // X9 = n + 1023 (0x3FF = 1023)
	g.emit(encLsl(1, X9, X9, 52))            // X9 = (n+1023) << 52
	g.emit(encFmovFromGen(D0, X9))            // D0 = 2^n (as double)

	// Result = 2^n * e^r
	g.emit(encFmul(D0, D0, D4))

	retBranch1 := g.pos()
	g.emit(0) // B .ret

	// .overflow: return +Inf (0x7FF0000000000000)
	overflowAddr := g.pos()
	g.code[overflowBranch] = encBcond(COND_GT, overflowAddr-overflowBranch)
	emitMovImm(&g.code, 1, X9, 0x7FF0000000000000)
	g.emit(encFmovFromGen(D0, X9))
	retBranch2 := g.pos()
	g.emit(0) // B .ret

	// .underflow: return 0.0
	underflowAddr := g.pos()
	g.code[underflowBranch] = encBcond(COND_LT, underflowAddr-underflowBranch)
	g.emit(encFmovFromGen(D0, XZR))

	// .ret: epilogue
	retAddr := g.pos()
	g.code[retBranch1] = encB(retAddr - retBranch1)
	g.code[retBranch2] = encB(retAddr - retBranch2)
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- LOG subroutine ---
// Input: D0 = x. Output: D0 = ln(x).
// Uses bit manipulation to extract exponent and mantissa.
// log(x) = e*ln(2) + log(m) where m is in [1.0, 2.0).
// log(m) is computed via polynomial approximation of log(1+t) where t = m-1, t in [0,1).
// Uses 9-term Taylor series: t - t^2/2 + t^3/3 - t^4/4 + ... + t^9/9
// Clobbers D0-D5, X9-X10.

func (g *basicARM64Gen) emitLogSubroutine() {
	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Constants
	ln2Off := g.addFloat64(0.6931471805599453)
	oneOff := g.addFloat64(1.0)
	halfOff := g.addFloat64(0.5)
	c3Off := g.addFloat64(1.0 / 3.0)
	c4Off := g.addFloat64(0.25)
	c5Off := g.addFloat64(0.2)
	c6Off := g.addFloat64(1.0 / 6.0)
	c7Off := g.addFloat64(1.0 / 7.0)
	c8Off := g.addFloat64(0.125)
	c9Off := g.addFloat64(1.0 / 9.0)
	c10Off := g.addFloat64(0.1)
	c11Off := g.addFloat64(1.0 / 11.0)

	// Extract exponent and mantissa via bit manipulation
	// FMOV X9, D0
	g.emit(encFmovToGen(X9, D0))

	// Extract exponent field: bits[62:52]
	// X10 = (X9 >> 52) & 0x7FF
	g.emit(encLsr(1, X10, X9, 52))
	// AND with 0x7FF (11 bits)
	g.emit(encMovz(1, X11, 0x7FF, 0))
	g.emit(encAndReg(1, X10, X10, X11))

	// Subtract bias: X10 = X10 - 1023 = unbiased exponent
	g.emit(encSubImm(1, X10, X10, 0x3FF, 0)) // 0x3FF = 1023

	// Construct mantissa in [1.0, 2.0):
	// Clear exponent bits (set to 1023 = 0x3FF for exponent of 0):
	// X9 = (X9 & 0x000FFFFFFFFFFFFF) | 0x3FF0000000000000
	// Mask: keep lower 52 bits
	emitMovImm(&g.code, 1, X11, 0x000FFFFFFFFFFFFF)
	g.emit(encAndReg(1, X9, X9, X11))
	// OR with 1.0 exponent bits
	emitMovImm(&g.code, 1, X11, 0x3FF0000000000000)
	g.emit(encOrrReg(1, X9, X9, X11))
	// FMOV D0, X9 → D0 = m in [1.0, 2.0)
	g.emit(encFmovFromGen(D0, X9))

	// t = m - 1.0
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff)))
	g.emit(encFsub(D0, D0, D1)) // D0 = t = m - 1

	// Compute log(1+t) via Horner form of alternating series:
	// log(1+t) = t*(1 - t*(1/2 - t*(1/3 - t*(1/4 - t*(1/5 - t*(1/6 - t*(1/7 - t*(1/8 - t*(1/9 - t*(1/10 - t/11))))))))))
	// Working from inside:
	// D2 = t (save for later)
	g.emit(0x1E604000 | uint32(D2) | (uint32(D0) << 5)) // FMOV D2, D0

	// Start with innermost: 1/11
	g.emit(encLdrFpUoff(D3, X19, uint32(c11Off)))
	// D3 = t * (1/11)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/10 - t/11
	g.emit(encLdrFpUoff(D4, X19, uint32(c10Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/10 - t/11)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/9 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c9Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/9 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/8 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c8Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/8 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/7 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c7Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/7 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/6 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c6Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/6 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/5 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c5Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/5 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/4 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c4Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/4 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/3 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(c3Off)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/3 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1/2 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(halfOff)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1/2 - ...)
	g.emit(encFmul(D3, D2, D3))
	// D3 = 1 - t*(...)
	g.emit(encLdrFpUoff(D4, X19, uint32(oneOff)))
	g.emit(encFsub(D3, D4, D3))
	// D3 = t * (1 - ...) = log(1+t) = log(m)
	g.emit(encFmul(D3, D2, D3))

	// Result: log(x) = e * ln(2) + log(m)
	// X10 = e (integer exponent)
	g.emit(encScvtf(D0, X10))                          // D0 = e (as double)
	g.emit(encLdrFpUoff(D1, X19, uint32(ln2Off)))      // D1 = ln(2)
	g.emit(encFmul(D0, D0, D1))                         // D0 = e * ln(2)
	g.emit(encFadd(D0, D0, D3))                         // D0 = e * ln(2) + log(m)

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- SIN subroutine ---
// Input: D0 = x (radians). Output: D0 = sin(x).
// Range reduces to [-pi, pi] then uses 7-term odd Taylor polynomial.
// Clobbers D0-D5, X9.

func (g *basicARM64Gen) emitSinSubroutine() {
	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Constants for range reduction
	twoPiOff := g.addFloat64(6.283185307179586)      // 2*pi
	invTwoPiOff := g.addFloat64(0.15915494309189535)  // 1/(2*pi)
	// Taylor coefficients for sin: x*(1 + x^2*(-1/6 + x^2*(1/120 + x^2*(-1/5040 + ...))))
	sc1Off := g.addFloat64(-1.0 / 6.0)                // -1/3!
	sc2Off := g.addFloat64(1.0 / 120.0)               // 1/5!
	sc3Off := g.addFloat64(-1.0 / 5040.0)             // -1/7!
	sc4Off := g.addFloat64(1.0 / 362880.0)            // 1/9!
	sc5Off := g.addFloat64(-1.0 / 39916800.0)         // -1/11!
	sc6Off := g.addFloat64(1.0 / 6227020800.0)        // 1/13!
	oneOff := g.addFloat64(1.0)

	// Range reduction: n = round(x / (2*pi)), r = x - n * 2*pi
	g.emit(encLdrFpUoff(D1, X19, uint32(invTwoPiOff)))
	g.emit(encFmul(D1, D0, D1))      // D1 = x / (2*pi)
	g.emit(encFrintn(D1, D1))         // D1 = round(x/(2*pi))
	g.emit(encLdrFpUoff(D2, X19, uint32(twoPiOff)))
	g.emit(encFmul(D3, D1, D2))       // D3 = n * 2*pi
	g.emit(encFsub(D0, D0, D3))       // D0 = r = x - n*2*pi

	// Compute sin(r) using Horner's method on r^2
	// sin(r) = r * (1 + r^2*(c1 + r^2*(c2 + r^2*(c3 + r^2*(c4 + r^2*(c5 + r^2*c6))))))
	// D1 = r^2
	g.emit(encFmul(D1, D0, D0))

	// Start from inside: c6
	g.emit(encLdrFpUoff(D2, X19, uint32(sc6Off)))
	// D2 = r^2 * c6
	g.emit(encFmul(D2, D1, D2))
	// D2 = c5 + r^2*c6
	g.emit(encLdrFpUoff(D3, X19, uint32(sc5Off)))
	g.emit(encFadd(D2, D3, D2))
	// D2 = r^2 * (c5 + ...)
	g.emit(encFmul(D2, D1, D2))
	// D2 = c4 + r^2*(...)
	g.emit(encLdrFpUoff(D3, X19, uint32(sc4Off)))
	g.emit(encFadd(D2, D3, D2))
	// D2 = r^2 * (c4 + ...)
	g.emit(encFmul(D2, D1, D2))
	// D2 = c3 + ...
	g.emit(encLdrFpUoff(D3, X19, uint32(sc3Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	// D2 = c2 + ...
	g.emit(encLdrFpUoff(D3, X19, uint32(sc2Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	// D2 = c1 + ...
	g.emit(encLdrFpUoff(D3, X19, uint32(sc1Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	// D2 = 1 + r^2*(c1 + ...)
	g.emit(encLdrFpUoff(D3, X19, uint32(oneOff)))
	g.emit(encFadd(D2, D3, D2))
	// result = r * (1 + ...)
	g.emit(encFmul(D0, D0, D2))

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- COS subroutine ---
// Input: D0 = x (radians). Output: D0 = cos(x).
// Range reduces to [-pi, pi] then uses 7-term even Taylor polynomial.
// Clobbers D0-D5, X9.

func (g *basicARM64Gen) emitCosSubroutine() {
	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Constants
	twoPiOff := g.addFloat64(6.283185307179586)
	invTwoPiOff := g.addFloat64(0.15915494309189535)
	// Taylor coefficients for cos: 1 + x^2*(-1/2 + x^2*(1/24 + x^2*(-1/720 + ...)))
	cc1Off := g.addFloat64(-0.5)                       // -1/2!
	cc2Off := g.addFloat64(1.0 / 24.0)                 // 1/4!
	cc3Off := g.addFloat64(-1.0 / 720.0)               // -1/6!
	cc4Off := g.addFloat64(1.0 / 40320.0)              // 1/8!
	cc5Off := g.addFloat64(-1.0 / 3628800.0)           // -1/10!
	cc6Off := g.addFloat64(1.0 / 479001600.0)          // 1/12!
	oneOff := g.addFloat64(1.0)

	// Range reduction
	g.emit(encLdrFpUoff(D1, X19, uint32(invTwoPiOff)))
	g.emit(encFmul(D1, D0, D1))
	g.emit(encFrintn(D1, D1))
	g.emit(encLdrFpUoff(D2, X19, uint32(twoPiOff)))
	g.emit(encFmul(D3, D1, D2))
	g.emit(encFsub(D0, D0, D3)) // D0 = r

	// cos(r) = 1 + r^2*(cc1 + r^2*(cc2 + r^2*(cc3 + r^2*(cc4 + r^2*(cc5 + r^2*cc6)))))
	// D1 = r^2
	g.emit(encFmul(D1, D0, D0))

	// Horner from inside
	g.emit(encLdrFpUoff(D2, X19, uint32(cc6Off)))
	g.emit(encFmul(D2, D1, D2))
	g.emit(encLdrFpUoff(D3, X19, uint32(cc5Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	g.emit(encLdrFpUoff(D3, X19, uint32(cc4Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	g.emit(encLdrFpUoff(D3, X19, uint32(cc3Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	g.emit(encLdrFpUoff(D3, X19, uint32(cc2Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	g.emit(encLdrFpUoff(D3, X19, uint32(cc1Off)))
	g.emit(encFadd(D2, D3, D2))
	g.emit(encFmul(D2, D1, D2))
	// D2 = 1 + r^2*(...)
	g.emit(encLdrFpUoff(D3, X19, uint32(oneOff)))
	g.emit(encFadd(D0, D3, D2))

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- TAN subroutine ---
// Input: D0 = x. Output: D0 = tan(x) = sin(x)/cos(x).
// Saves original argument, calls SIN, saves result, reloads argument, calls COS, divides.
// Clobbers D0-D5, X9.

func (g *basicARM64Gen) emitTanSubroutine() {
	// Prologue: allocate stack space to save argument and sin result
	g.emit(encStpPre64(X29, X30, SP, -32))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Save original argument
	g.emit(encStrFpUoff(D0, SP, 16)) // [SP+16] = x

	// Call SIN(x): D0 already has x
	g.sinCalls = append(g.sinCalls, g.pos())
	g.emit(0) // placeholder BL sin

	// Save sin result
	g.emit(encStrFpUoff(D0, SP, 24)) // [SP+24] = sin(x)

	// Reload original argument
	g.emit(encLdrFpUoff(D0, SP, 16)) // D0 = x

	// Call COS(x)
	g.cosCalls = append(g.cosCalls, g.pos())
	g.emit(0) // placeholder BL cos

	// D0 = cos(x), load sin(x) from stack
	g.emit(encLdrFpUoff(D1, SP, 24)) // D1 = sin(x)

	// D0 = sin(x) / cos(x)
	g.emit(encFdiv(D0, D1, D0))

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 32))
	g.emit(encRet())
}

// --- ATN subroutine ---
// Input: D0 = x. Output: D0 = atan(x).
// Uses 3-range argument reduction:
//   1. |x| > 1:      atan(x) = sign(x) * (pi/2 - atan(1/|x|))
//   2. |x| > 0.4142: atan(x) = sign(x) * (pi/4 + atan((|x|-1)/(|x|+1)))
//   3. |x| <= 0.4142: direct polynomial
// The polynomial (11-term Taylor) converges well on [0, 0.4142].
// Clobbers D0-D5, X9.

func (g *basicARM64Gen) emitAtnSubroutine() {
	// Prologue
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Constants
	oneOff := g.addFloat64(1.0)
	piOver2Off := g.addFloat64(1.5707963267948966) // pi/2
	piOver4Off := g.addFloat64(0.7853981633974483) // pi/4
	threshOff := g.addFloat64(0.4142135623730950)  // tan(pi/8) = sqrt(2)-1
	c3Off := g.addFloat64(1.0 / 3.0)
	c5Off := g.addFloat64(1.0 / 5.0)
	c7Off := g.addFloat64(1.0 / 7.0)
	c9Off := g.addFloat64(1.0 / 9.0)
	c11Off := g.addFloat64(1.0 / 11.0)
	c13Off := g.addFloat64(1.0 / 13.0)
	c15Off := g.addFloat64(1.0 / 15.0)
	c17Off := g.addFloat64(1.0 / 17.0)
	c19Off := g.addFloat64(1.0 / 19.0)
	c21Off := g.addFloat64(1.0 / 21.0)

	// D5 = original x (save sign)
	g.emit(0x1E604000 | uint32(D5) | (uint32(D0) << 5)) // FMOV D5, D0
	g.emit(encFabs(D0, D0))                              // D0 = |x|

	// Check |x| > 1
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff)))
	g.emit(encFcmp(D0, D1))
	notLargeBranch := g.pos()
	g.emit(0) // B.LE .not_large

	// Range 1: |x| > 1 → compute atan(1/|x|), result = pi/2 - poly
	g.emit(encFdiv(D0, D1, D0)) // D0 = 1/|x|, now in (0,1)
	// Further reduce: if D0 > thresh, apply (x-1)/(x+1) transform
	g.emit(encLdrFpUoff(D1, X19, uint32(threshOff)))
	g.emit(encFcmp(D0, D1))
	largeDirectBranch := g.pos()
	g.emit(0) // B.LE .large_direct (1/|x| <= thresh, use polynomial directly)

	// 1/|x| > thresh: transform t = (1/|x| - 1)/(1/|x| + 1)
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff)))
	g.emit(encFsub(D2, D0, D1)) // D2 = 1/|x| - 1
	g.emit(encFadd(D3, D0, D1)) // D3 = 1/|x| + 1
	g.emit(encFdiv(D0, D2, D3)) // D0 = (1/|x|-1)/(1/|x|+1), in [0, ~0.4142]

	// poly(D0) → D0 = atan of transformed arg
	g.emitAtnPoly(c3Off, c5Off, c7Off, c9Off, c11Off, c13Off, c15Off, c17Off, c19Off, c21Off, oneOff)

	// result = pi/4 + poly = atan(1/|x|)
	g.emit(encLdrFpUoff(D1, X19, uint32(piOver4Off)))
	g.emit(encFadd(D0, D1, D0))
	// result = pi/2 - atan(1/|x|)
	g.emit(encLdrFpUoff(D1, X19, uint32(piOver2Off)))
	g.emit(encFsub(D0, D1, D0))
	applySign1 := g.pos()
	g.emit(0) // B .apply_sign

	// .large_direct: 1/|x| <= thresh → polynomial directly, then pi/2 - poly
	largeDirectAddr := g.pos()
	g.code[largeDirectBranch] = encBcond(COND_LS, largeDirectAddr-largeDirectBranch)

	g.emitAtnPoly(c3Off, c5Off, c7Off, c9Off, c11Off, c13Off, c15Off, c17Off, c19Off, c21Off, oneOff)

	g.emit(encLdrFpUoff(D1, X19, uint32(piOver2Off)))
	g.emit(encFsub(D0, D1, D0))
	applySign2 := g.pos()
	g.emit(0) // B .apply_sign

	// .not_large: |x| <= 1
	notLargeAddr := g.pos()
	g.code[notLargeBranch] = encBcond(COND_LS, notLargeAddr-notLargeBranch)

	// Check |x| > thresh
	g.emit(encLdrFpUoff(D1, X19, uint32(threshOff)))
	g.emit(encFcmp(D0, D1))
	smallDirectBranch := g.pos()
	g.emit(0) // B.LE .small_direct

	// Range 2: thresh < |x| <= 1 → transform t = (|x|-1)/(|x|+1)
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff)))
	g.emit(encFsub(D2, D0, D1)) // D2 = |x| - 1
	g.emit(encFadd(D3, D0, D1)) // D3 = |x| + 1
	g.emit(encFdiv(D0, D2, D3)) // D0 = (|x|-1)/(|x|+1)

	g.emitAtnPoly(c3Off, c5Off, c7Off, c9Off, c11Off, c13Off, c15Off, c17Off, c19Off, c21Off, oneOff)

	// result = pi/4 + poly
	g.emit(encLdrFpUoff(D1, X19, uint32(piOver4Off)))
	g.emit(encFadd(D0, D1, D0))
	applySign3 := g.pos()
	g.emit(0) // B .apply_sign

	// .small_direct: |x| <= thresh → direct polynomial
	smallDirectAddr := g.pos()
	g.code[smallDirectBranch] = encBcond(COND_LS, smallDirectAddr-smallDirectBranch)

	g.emitAtnPoly(c3Off, c5Off, c7Off, c9Off, c11Off, c13Off, c15Off, c17Off, c19Off, c21Off, oneOff)

	// .apply_sign: negate result if original x was negative
	applySignAddr := g.pos()
	g.code[applySign1] = encB(applySignAddr - applySign1)
	g.code[applySign2] = encB(applySignAddr - applySign2)
	g.code[applySign3] = encB(applySignAddr - applySign3)

	g.emit(encFcmpZero(D5))
	retBranch := g.pos()
	g.emit(0) // B.GE .ret
	g.emit(encFneg(D0, D0))

	// .ret: epilogue
	retAddr := g.pos()
	g.code[retBranch] = encBcond(COND_GE, retAddr-retBranch)
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// emitAtnPoly emits a 11-term polynomial evaluation for atan.
// Input: D0 = t (reduced argument, |t| <= ~0.4142). Output: D0 = atan(t).
// Uses Horner form: t*(1 - t^2*(1/3 - t^2*(1/5 - ... - t^2/21)))
// Clobbers D1-D4.
func (g *basicARM64Gen) emitAtnPoly(c3, c5, c7, c9, c11, c13, c15, c17, c19, c21, one int) {
	// D2 = t, D3 = t^2
	g.emit(0x1E604000 | uint32(D2) | (uint32(D0) << 5)) // FMOV D2, D0
	g.emit(encFmul(D3, D0, D0))                          // D3 = t^2

	// Horner from inside out: start with c21 = 1/21
	g.emit(encLdrFpUoff(D4, X19, uint32(c21)))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c19)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c17)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c15)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c13)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c11)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c9)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c7)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c5)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(c3)))
	g.emit(encFsub(D4, D1, D4))
	g.emit(encFmul(D4, D3, D4))
	g.emit(encLdrFpUoff(D1, X19, uint32(one)))
	g.emit(encFsub(D4, D1, D4))
	// D0 = t * (1 - t^2*(...)) = atan(t)
	g.emit(encFmul(D0, D2, D4))
}

// --- RND subroutine ---
// Input: X9 = argument as int64. Output: D0 = random float in [0,1).
// If X9 < 0: negate, store as new seed, advance once, store to lastVal, return.
// If X9 = 0: load lastVal, return in D0.
// If X9 > 0: load rndState, apply xorshift64, store back, convert to [0,1), store to lastVal, return.
// Clobbers X9-X12, D0.

func (g *basicARM64Gen) emitRndSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Check X9 == 0 → return lastVal
	returnLastBranch := g.pos()
	g.emit(0) // CBZ X9, .return_last

	// Check X9 < 0 → negative seed
	negSeedBranch := g.pos()
	g.emit(0) // TBNZ X9, #63, .neg_seed

	// X9 > 0: load state, xorshift, store, convert
	advanceAddr := g.pos()
	g.emit(encLdrUoff64(X9, X20, uint32(g.rndState))) // X9 = state

	// Handle zero state (uninitialized): use default seed
	stateNonzeroBranch := g.pos()
	g.emit(0) // CBNZ X9, .state_ok
	emitMovImm(&g.code, 1, X9, 4357)
	stateOkAddr := g.pos()
	g.code[stateNonzeroBranch] = encCbnz(1, X9, stateOkAddr-stateNonzeroBranch)

	// xorshift64: x ^= x<<13; x ^= x>>7; x ^= x<<17
	g.emit(encLsl(1, X10, X9, 13))
	g.emit(encEor(1, X9, X9, X10))
	g.emit(encLsr(1, X10, X9, 7))
	g.emit(encEor(1, X9, X9, X10))
	g.emit(encLsl(1, X10, X9, 17))
	g.emit(encEor(1, X9, X9, X10))

	// Store new state
	g.emit(encStrUoff64(X9, X20, uint32(g.rndState)))

	// Convert to [0,1) double:
	// Mask mantissa bits (lower 52): AND with 0x000FFFFFFFFFFFFF
	// OR with 0x3FF0000000000000 to get [1.0, 2.0)
	// Then subtract 1.0
	emitMovImm(&g.code, 1, X10, 0x000FFFFFFFFFFFFF)
	g.emit(encAndReg(1, X9, X9, X10))
	emitMovImm(&g.code, 1, X10, 0x3FF0000000000000)
	g.emit(encOrrReg(1, X9, X9, X10))
	g.emit(encFmovFromGen(D0, X9)) // D0 in [1.0, 2.0)

	oneOff := g.addFloat64(1.0)
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff)))
	g.emit(encFsub(D0, D0, D1)) // D0 in [0.0, 1.0)

	// Store lastVal
	g.emit(encFmovToGen(X9, D0))
	g.emit(encStrUoff64(X9, X20, uint32(g.rndLastVal)))

	// Return
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())

	// .return_last: X9 == 0, load lastVal
	returnLastAddr := g.pos()
	g.code[returnLastBranch] = encCbz(1, X9, returnLastAddr-returnLastBranch)
	g.emit(encLdrUoff64(X9, X20, uint32(g.rndLastVal)))
	g.emit(encFmovFromGen(D0, X9))
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())

	// .neg_seed: negate X9, store as seed, then advance
	negSeedAddr := g.pos()
	g.code[negSeedBranch] = encTbnz(X9, 63, negSeedAddr-negSeedBranch)
	g.emit(encSubReg(1, X9, XZR, X9)) // X9 = -X9
	g.emit(encStrUoff64(X9, X20, uint32(g.rndState)))
	g.emit(encB(advanceAddr - g.pos())) // jump to advance
}

// --- INSTR subroutine ---
// Input: X0=start (0-based), X1=haystack_ptr, X2=haystack_len, X3=needle_ptr, X4=needle_len
// Output: D0 = 1-based position (0 if not found)
// Brute-force scan: for each position i from start to haystack_len-needle_len, compare needle_len bytes
// Clobbers X0-X4, X9-X15, D0.

func (g *basicARM64Gen) emitInstrSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -16))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// If needle_len == 0, return start+1 (match at current position)
	emptyNeedleBranch := g.pos()
	g.emit(0) // CBZ X4, .empty_needle

	// If needle_len > haystack_len, return 0 (can't match)
	g.emit(encCmpReg(1, X4, X2))
	notFoundBranch1 := g.pos()
	g.emit(0) // B.GT .not_found

	// X9 = i (outer loop index, starts at X0)
	g.emit(encMovReg(1, X9, X0))
	// X10 = haystack_len - needle_len + 1 (upper bound, exclusive)
	g.emit(encSubReg(1, X10, X2, X4))
	g.emit(encAddImm(1, X10, X10, 1, 0))

	// .outer_loop:
	outerLoop := g.pos()
	// If i >= upper bound, not found
	g.emit(encCmpReg(1, X9, X10))
	notFoundBranch2 := g.pos()
	g.emit(0) // B.GE .not_found

	// Compare needle_len bytes at haystack[i..] with needle[0..]
	// X11 = j (inner loop index)
	g.emit(encMovz(1, X11, 0, 0))

	// .inner_loop:
	innerLoop := g.pos()
	// If j >= needle_len, we have a match
	g.emit(encCmpReg(1, X11, X4))
	matchBranch := g.pos()
	g.emit(0) // B.GE .match

	// Load haystack[i+j] and needle[j]
	g.emit(encAddReg(1, X12, X9, X11))   // X12 = i + j
	g.emit(encLdrbReg(X13, X1, X12))     // X13 = haystack[i+j]
	g.emit(encLdrbReg(X14, X3, X11))     // X14 = needle[j]
	g.emit(encCmpReg(0, X13, X14))       // compare bytes
	mismatchBranch := g.pos()
	g.emit(0) // B.NE .mismatch

	// Bytes match, advance j
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encB(innerLoop - g.pos()))

	// .mismatch: advance i, try next position
	mismatchAddr := g.pos()
	g.code[mismatchBranch] = encBcond(COND_NE, mismatchAddr-mismatchBranch)
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encB(outerLoop - g.pos()))

	// .match: found at position i (0-based), return i+1 (1-based)
	matchAddr := g.pos()
	g.code[matchBranch] = encBcond(COND_GE, matchAddr-matchBranch)
	g.emit(encAddImm(1, X9, X9, 1, 0)) // 1-based
	g.emit(encScvtf(D0, X9))
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())

	// .not_found: return 0
	notFoundAddr := g.pos()
	g.code[notFoundBranch1] = encBcond(COND_GT, notFoundAddr-notFoundBranch1)
	g.code[notFoundBranch2] = encBcond(COND_GE, notFoundAddr-notFoundBranch2)
	g.emit(encFmovFromGen(D0, XZR)) // D0 = 0.0
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())

	// .empty_needle: needle is empty, return start+1
	emptyNeedleAddr := g.pos()
	g.code[emptyNeedleBranch] = encCbz(1, X4, emptyNeedleAddr-emptyNeedleBranch)
	g.emit(encAddImm(1, X0, X0, 1, 0)) // 1-based
	g.emit(encScvtf(D0, X0))
	g.emit(encLdpPost64(X29, X30, SP, 16))
	g.emit(encRet())
}

// --- Sprintnum subroutine ---
// Input: D0 = value to format. Output: X9 = pointer, X10 = length.
// Allocates from the heap bump allocator (X21).
// Same formatting logic as printnum but writes to heap instead of stdout.
// Clobbers X0-X3, X9-X15, D0-D4.

func (g *basicARM64Gen) emitSprintnumSubroutine() {
	// STP X29, X30, [SP, #-96]!
	g.emit(encStpPre64(X29, X30, SP, -96))
	g.emit(encAddImm(1, X29, SP, 0, 0))
	// X15 = SP + 16 (output buffer pointer, advances forward)
	g.emit(encAddImm(1, X15, SP, 16, 0))

	// Check for Inf/NaN: finite * 0 = 0, but Inf * 0 = NaN
	g.emit(encFmovFromGen(D1, XZR))  // D1 = 0.0
	g.emit(encFmul(D2, D0, D1))      // D2 = D0 * 0
	g.emit(encFcmp(D2, D2))          // NaN != NaN
	notInfBranch := g.pos()
	g.emit(0) // placeholder B.VC .not_inf
	// It's Inf: write sign if negative, write "Inf"
	g.emit(encFmovToGen(X9, D0))
	notNegBranch := g.pos()
	g.emit(0) // placeholder TBZ X9, #63, .notneg
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	notNegAddr := g.pos()
	g.code[notNegBranch] = encTbz(X9, 63, notNegAddr-notNegBranch)
	g.emit(encMovz(0, X13, 'I', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'n', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'f', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// Copy from stack buffer to heap
	infCopyBranch := g.pos()
	g.emit(0) // B .copy_to_heap
	// .not_inf:
	g.code[notInfBranch] = encBcond(COND_VC, g.pos()-notInfBranch)

	// Handle sign
	g.emit(encFmovToGen(X9, D0))
	nonnegBranch := g.pos()
	g.emit(0) // placeholder TBZ
	g.emit(encFneg(D0, D0))
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.code[nonnegBranch] = encTbz(X9, 63, g.pos()-nonnegBranch)

	// Split integer and fractional parts
	g.emit(encFcvtzs(X9, D0))
	g.emit(encScvtf(D1, X9))
	g.emit(encFsub(D2, D0, D1))

	// Format integer part reversed into scratch at [SP+64..SP+83]
	g.emit(encAddImm(1, X10, SP, 64, 0))
	g.emit(encMovz(1, X11, 0, 0))
	g.emit(encMovz(1, X12, 10, 0))

	zeroBranch := g.pos()
	g.emit(0) // CBZ X9, .zero

	intloopAddr := g.pos()
	copyintBranch := g.pos()
	g.emit(0) // CBZ X9, .copyint
	g.emit(encUdiv(1, X13, X9, X12))
	g.emit(encMsub(1, X14, X13, X12, X9))
	g.emit(encAddImm(0, X14, X14, '0', 0))
	g.emit(encAddReg(1, X0, X10, X11))
	g.emit(encStrb(X14, X0, 0))
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encMovReg(1, X9, X13))
	g.emit(encB(intloopAddr - g.pos()))

	zeroAddr := g.pos()
	g.code[zeroBranch] = encCbz(1, X9, zeroAddr-zeroBranch)
	g.emit(encMovz(0, X14, '0', 0))
	g.emit(encStrb(X14, X10, 0))
	g.emit(encMovz(1, X11, 1, 0))

	copyintAddr := g.pos()
	g.code[copyintBranch] = encCbz(1, X9, copyintAddr-copyintBranch)
	g.emit(encSubImm(1, X13, X11, 1, 0))

	revloopAddr := g.pos()
	g.emit(encAddReg(1, X0, X10, X13))
	g.emit(encLdrb(X14, X0, 0))
	g.emit(encStrb(X14, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubsImm(1, X13, X13, 1))
	g.emit(encBcond(COND_GE, revloopAddr-g.pos()))

	// Check fractional part
	g.emit(encFcmpZero(D2))
	copyHeapBranch := g.pos()
	g.emit(0) // B.EQ .copy_to_heap

	// Add decimal point
	g.emit(encMovz(0, X13, '.', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// Save frac start
	g.emit(encMovReg(1, X3, X15))

	// Up to 9 fractional digits
	g.emit(encMovz(1, X11, 9, 0))

	fracloopAddr := g.pos()
	fracExitBranch := g.pos()
	g.emit(0) // CBZ X11

	g.emit(encMovz(1, X13, 10, 0))
	g.emit(encScvtf(D3, X13))
	g.emit(encFmul(D2, D2, D3))
	g.emit(encFcvtzs(X13, D2))
	g.emit(encScvtf(D4, X13))
	g.emit(encFsub(D2, D2, D4))
	g.emit(encAddImm(0, X13, X13, '0', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubImm(1, X11, X11, 1, 0))
	g.emit(encB(fracloopAddr - g.pos()))

	fracExitAddr := g.pos()
	g.code[fracExitBranch] = encCbz(1, X11, fracExitAddr-fracExitBranch)

	// Trim trailing zeros
	trimloopAddr := g.pos()
	g.emit(encSubImm(1, X15, X15, 1, 0))
	g.emit(encLdrb(X13, X15, 0))
	g.emit(encCmpImm(0, X13, '0'))
	g.emit(encBcond(COND_EQ, trimloopAddr-g.pos()))
	g.emit(encCmpImm(0, X13, '.'))
	trimDotBranch := g.pos()
	g.emit(0) // B.EQ .copy_to_heap
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// .copy_to_heap: copy formatted number from stack buffer to heap
	copyHeapAddr := g.pos()
	g.code[copyHeapBranch] = encBcond(COND_EQ, copyHeapAddr-copyHeapBranch)
	g.code[trimDotBranch] = encBcond(COND_EQ, copyHeapAddr-trimDotBranch)
	g.code[infCopyBranch] = encB(copyHeapAddr - infCopyBranch)

	// X1 = buffer start (SP+16), X2 = length = X15 - X1
	g.emit(encAddImm(1, X1, SP, 16, 0))
	g.emit(encSubReg(1, X2, X15, X1)) // X2 = length

	// Save X2 (length) to stack scratch area [SP+88] before heap check clobbers X0/X1
	g.emit(encStrUoff64(X2, SP, 88))

	// Check heap space (clobbers X0, X1)
	g.emitHeapCheck(X2)

	// Restore length and recompute buffer start (heap check clobbered X1)
	g.emit(encLdrUoff64(X2, SP, 88))
	g.emit(encAddImm(1, X1, SP, 16, 0))

	// Copy X2 bytes from X1 to X21 (heap)
	g.emit(encMovReg(1, X9, X21)) // X9 = result ptr (before bump)
	g.emit(encMovz(1, X13, 0, 0)) // X13 = copy index

	copyLoop := g.pos()
	g.emit(encCmpReg(1, X13, X2))
	copyDone := g.pos()
	g.emit(0) // B.GE .copy_done
	g.emit(encLdrbReg(X14, X1, X13))
	g.emit(encStrbReg(X14, X21, X13))
	g.emit(encAddImm(1, X13, X13, 1, 0))
	g.emit(encB(copyLoop - g.pos()))

	g.code[copyDone] = encBcond(COND_GE, g.pos()-copyDone)

	// Bump allocator
	g.emit(encAddReg(1, X21, X21, X2))
	// Result: X9 = ptr, X10 = len
	g.emit(encMovReg(1, X10, X2))

	// Epilogue
	g.emit(encLdpPost64(X29, X30, SP, 96))
	g.emit(encRet())
}

// --- Printusing subroutine ---
// Input: X0 = type (0=numeric, 1=string)
//        D0 = numeric value (if X0=0)
//        X11 = string ptr, X12 = string len (if X0=1)
//        X9 = format ptr, X10 = format remaining len
// Output: X9 = updated format ptr, X10 = updated format len (past consumed chars)
// Writes formatted output to stdout.
// Clobbers X0-X5, X9-X15, D0-D4.
//
// Format scanning logic:
//   - '#' starts a numeric field: count consecutive '#' and optional '.###'
//   - '!' = first char of string
//   - '&' = entire string
//   - Other chars are printed as literal prefixes before the field
//
// Stack frame: STP X29,X30,[SP,#-128]! — 128 bytes for formatting buffer + saved regs.

func (g *basicARM64Gen) emitPrintusingSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -128))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Save inputs to known stack slots:
	// [SP+16] = X0 (type)
	// [SP+24] = X11 (string ptr)
	// [SP+32] = X12 (string len)
	// D0 stays in D0 (or we save it)
	g.emit(encStrUoff64(X0, SP, 16))
	g.emit(encStrUoff64(X11, SP, 24))
	g.emit(encStrUoff64(X12, SP, 32))
	g.emit(encStrFpUoff(D0, SP, 40)) // save numeric value

	// Scan format string for literal prefix (non-format chars) and the format field
	// X9 = current format ptr, X10 = remaining length
	// First, skip/print any literal characters before the format field

	// .scan_loop: look at current char in format
	scanLoop := g.pos()
	emptyBranch := g.pos()
	g.emit(0) // CBZ X10, .format_exhausted

	g.emit(encLdrb(X13, X9, 0)) // X13 = current format char

	// Check if it's a format character
	g.emit(encCmpImm(0, X13, '#'))
	isHashBranch := g.pos()
	g.emit(0) // B.EQ .found_numeric_field

	g.emit(encCmpImm(0, X13, '!'))
	isBangBranch := g.pos()
	g.emit(0) // B.EQ .found_string_bang

	g.emit(encCmpImm(0, X13, '&'))
	isAmpBranch := g.pos()
	g.emit(0) // B.EQ .found_string_amp

	// Not a format char — print it as literal
	// write(1, X9, 1)
	g.emit(encMovz(0, X0, 1, 0))    // stdout
	g.emit(encMovReg(1, X1, X9))     // ptr
	g.emit(encMovz(0, X2, 1, 0))    // len = 1
	g.emit(encMovz(0, X16, 4, 0))   // write syscall
	g.emit(encSvc(0x80))
	// Advance format
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))
	g.emit(encB(scanLoop - g.pos()))

	// .format_exhausted: nothing consumed, just return
	formatExhaustedAddr := g.pos()
	g.code[emptyBranch] = encCbz(1, X10, formatExhaustedAddr-emptyBranch)
	g.emit(encLdpPost64(X29, X30, SP, 128))
	g.emit(encRet())

	// .found_string_bang: '!' — print first char of string
	foundBangAddr := g.pos()
	g.code[isBangBranch] = encBcond(COND_EQ, foundBangAddr-isBangBranch)
	// Advance format past '!'
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))
	// Load string ptr/len
	g.emit(encLdrUoff64(X11, SP, 24))
	g.emit(encLdrUoff64(X12, SP, 32))
	// If string empty, print space
	bangNotEmptyBranch := g.pos()
	g.emit(0) // CBNZ X12, .bang_has_char
	// Print space
	g.emit(encMovz(0, X13, ' ', 0))
	g.emit(encStrb(X13, SP, 48))
	g.emit(encMovz(0, X0, 1, 0))
	g.emit(encAddImm(1, X1, SP, 48, 0))
	g.emit(encMovz(0, X2, 1, 0))
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
	bangDoneBranch := g.pos()
	g.emit(0) // B .bang_done
	// .bang_has_char: print first byte of string
	bangHasCharAddr := g.pos()
	g.code[bangNotEmptyBranch] = encCbnz(1, X12, bangHasCharAddr-bangNotEmptyBranch)
	g.emit(encMovz(0, X0, 1, 0))
	g.emit(encMovReg(1, X1, X11))
	g.emit(encMovz(0, X2, 1, 0))
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
	// .bang_done:
	bangDoneAddr := g.pos()
	g.code[bangDoneBranch] = encB(bangDoneAddr - bangDoneBranch)
	// Return updated format
	g.emit(encLdpPost64(X29, X30, SP, 128))
	g.emit(encRet())

	// .found_string_amp: '&' — print entire string
	foundAmpAddr := g.pos()
	g.code[isAmpBranch] = encBcond(COND_EQ, foundAmpAddr-isAmpBranch)
	// Advance format past '&'
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))
	// Load string ptr/len
	g.emit(encLdrUoff64(X11, SP, 24))
	g.emit(encLdrUoff64(X12, SP, 32))
	// write(1, X11, X12)
	g.emit(encMovz(0, X0, 1, 0))
	g.emit(encMovReg(1, X1, X11))
	g.emit(encMovReg(1, X2, X12))
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
	g.emit(encLdpPost64(X29, X30, SP, 128))
	g.emit(encRet())

	// .found_numeric_field: '#' — count '#' characters and optional '.' + more '#'
	foundNumericAddr := g.pos()
	g.code[isHashBranch] = encBcond(COND_EQ, foundNumericAddr-isHashBranch)

	// X3 = digits before decimal, X4 = digits after decimal, X5 = has_decimal flag
	g.emit(encMovz(1, X3, 0, 0))  // digits before
	g.emit(encMovz(1, X4, 0, 0))  // digits after
	g.emit(encMovz(1, X5, 0, 0))  // has_decimal = false

	// Count leading '#'s
	countHashLoop := g.pos()
	countHashEmptyBranch := g.pos()
	g.emit(0) // CBZ X10, .count_done
	g.emit(encLdrb(X13, X9, 0))
	g.emit(encCmpImm(0, X13, '#'))
	countHashNotHash := g.pos()
	g.emit(0) // B.NE .check_dot
	g.emit(encAddImm(1, X3, X3, 1, 0))
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))
	g.emit(encB(countHashLoop - g.pos()))

	// .check_dot: is it '.'?
	checkDotAddr := g.pos()
	g.code[countHashNotHash] = encBcond(COND_NE, checkDotAddr-countHashNotHash)
	g.emit(encCmpImm(0, X13, '.'))
	notDotBranch := g.pos()
	g.emit(0) // B.NE .count_done
	// It's '.': set flag, advance, count trailing '#'s
	g.emit(encMovz(1, X5, 1, 0))
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))

	countDecHashLoop := g.pos()
	countDecEmptyBranch := g.pos()
	g.emit(0) // CBZ X10, .count_done
	g.emit(encLdrb(X13, X9, 0))
	g.emit(encCmpImm(0, X13, '#'))
	countDecNotHash := g.pos()
	g.emit(0) // B.NE .count_done
	g.emit(encAddImm(1, X4, X4, 1, 0))
	g.emit(encAddImm(1, X9, X9, 1, 0))
	g.emit(encSubImm(1, X10, X10, 1, 0))
	g.emit(encB(countDecHashLoop - g.pos()))

	// .count_done: X3=digits before, X4=digits after, X5=has_decimal
	// Format: total field width = X3 + (X5 ? 1 + X4 : 0)
	countDoneAddr := g.pos()
	g.code[countHashEmptyBranch] = encCbz(1, X10, countDoneAddr-countHashEmptyBranch)
	g.code[notDotBranch] = encBcond(COND_NE, countDoneAddr-notDotBranch)
	g.code[countDecEmptyBranch] = encCbz(1, X10, countDoneAddr-countDecEmptyBranch)
	g.code[countDecNotHash] = encBcond(COND_NE, countDoneAddr-countDecNotHash)

	// Save X9, X10 (updated format position) to stack
	g.emit(encStrUoff64(X9, SP, 56))
	g.emit(encStrUoff64(X10, SP, 64))

	// Now format the number: D0 = value, X3 = int_digits, X4 = dec_digits, X5 = has_decimal
	// Load the numeric value
	g.emit(encLdrFpUoff(D0, SP, 40))

	// Strategy: use a stack buffer at [SP+72] to build the formatted string
	// X15 = output buffer pointer
	g.emit(encAddImm(1, X15, SP, 72, 0))

	// Handle sign: if negative, negate and mark
	g.emit(encFmovToGen(X13, D0))
	notNegBranch := g.pos()
	g.emit(0) // TBZ X13, #63, .not_neg
	g.emit(encFneg(D0, D0))
	notNegAddr := g.pos()
	g.code[notNegBranch] = encTbz(X13, 63, notNegAddr-notNegBranch)

	// Round D0 to X4 decimal places: multiply by 10^X4, round, divide
	// Build multiplier: 10^X4
	// Save X3, X4, X5 to stack
	g.emit(encStrUoff64(X3, SP, 48)) // reuse slot
	// Build 10^X4 in D1
	oneOff := g.addFloat64(1.0)
	tenOff := g.addFloat64(10.0)
	g.emit(encLdrFpUoff(D1, X19, uint32(oneOff))) // D1 = 1.0
	g.emit(encLdrFpUoff(D2, X19, uint32(tenOff))) // D2 = 10.0
	g.emit(encMovReg(1, X13, X4)) // X13 = dec_digits counter
	mulLoop := g.pos()
	mulDoneBranch := g.pos()
	g.emit(0) // CBZ X13, .mul_done
	g.emit(encFmul(D1, D1, D2)) // D1 *= 10
	g.emit(encSubImm(1, X13, X13, 1, 0))
	g.emit(encB(mulLoop - g.pos()))
	mulDoneAddr := g.pos()
	g.code[mulDoneBranch] = encCbz(1, X13, mulDoneAddr-mulDoneBranch)

	// D0 = round(D0 * D1) / D1
	g.emit(encFmul(D0, D0, D1))    // D0 = val * 10^dec
	g.emit(encFrintn(D0, D0))       // D0 = round(val * 10^dec)
	// Now we need integer part and fractional part
	// D3 = D0 / D1 = rounded value
	g.emit(encFdiv(D3, D0, D1))     // D3 = rounded value
	// Integer part: FCVTZS X13, D3
	g.emit(encFcvtzs(X13, D3))      // X13 = integer part (can be negative if was neg — but we negated)

	// Fractional part: D0 = D0 - int(D0/D1)*D1 = D0 - X13*D1
	g.emit(encScvtf(D4, X13))
	g.emit(encFmul(D4, D4, D1))
	g.emit(encFsub(D0, D0, D4))     // D0 = fractional_scaled (integer)
	g.emit(encFcvtzs(X14, D0))      // X14 = fractional digits as integer
	// Make sure X14 is positive (rounding edge case)
	g.emit(encFmovToGen(X0, D0))
	absNotNegBranch := g.pos()
	g.emit(0) // TBZ X0, #63, .abs_ok
	g.emit(encSubReg(1, X14, XZR, X14))
	absOkAddr := g.pos()
	g.code[absNotNegBranch] = encTbz(X0, 63, absOkAddr-absNotNegBranch)

	// Now X13 = integer part (positive), X14 = fractional digits as int
	// Format integer part into buffer (right-justified in X3 positions)
	// Also need sign handling: check if original was negative
	g.emit(encLdrFpUoff(D0, SP, 40)) // reload original value
	g.emit(encFmovToGen(X0, D0))
	g.emit(encLdrUoff64(X3, SP, 48)) // restore X3

	// Build integer digits reversed into [SP+108..SP+127] (scratch)
	g.emit(encAddImm(1, X1, SP, 108, 0)) // scratch buffer
	g.emit(encMovz(1, X2, 0, 0))          // digit count
	g.emit(encMovz(1, X15, 10, 0))        // divisor

	intDigitLoop := g.pos()
	intDigitDoneBranch := g.pos()
	g.emit(0) // CBZ X13, .int_zero
	g.emit(encUdiv(1, X11, X13, X15))          // X11 = quotient
	g.emit(encMsub(1, X12, X11, X15, X13))     // X12 = remainder
	g.emit(encAddImm(0, X12, X12, '0', 0))     // ASCII digit
	g.emit(encAddReg(1, X0, X1, X2))           // scratch[count]
	g.emit(encStrb(X12, X0, 0))
	g.emit(encAddImm(1, X2, X2, 1, 0))
	g.emit(encMovReg(1, X13, X11))
	g.emit(encB(intDigitLoop - g.pos()))

	intZeroAddr := g.pos()
	g.code[intDigitDoneBranch] = encCbz(1, X13, intZeroAddr-intDigitDoneBranch)
	// If count == 0, write one '0'
	noDigitsBranch := g.pos()
	g.emit(0) // CBNZ X2, .has_digits
	g.emit(encMovz(0, X12, '0', 0))
	g.emit(encStrb(X12, X1, 0))
	g.emit(encMovz(1, X2, 1, 0))
	hasDigitsAddr := g.pos()
	g.code[noDigitsBranch] = encCbnz(1, X2, hasDigitsAddr-noDigitsBranch)

	// Now X2 = digit count of integer part
	// Check if sign needed: reload saved original D0 sign bit
	g.emit(encLdrFpUoff(D0, SP, 40))
	g.emit(encFmovToGen(X0, D0))

	// Write to output buffer [SP+72]: spaces to fill, then sign, then reversed digits
	g.emit(encAddImm(1, X15, SP, 72, 0)) // output buffer

	// Total int field = X3 positions. We need (X3 - X2 - signNeeded) spaces
	// signNeeded = 1 if bit 63 of X0 set, else 0
	g.emit(encLsr(1, X11, X0, 63))  // X11 = 0 or 1
	g.emit(encFcmpZero(D0))
	// If D0 == 0.0, force sign to 0 (no sign for zero)
	zeroSignBranch := g.pos()
	g.emit(0) // B.NE .keep_sign
	g.emit(encMovz(1, X11, 0, 0))
	keepSignAddr := g.pos()
	g.code[zeroSignBranch] = encBcond(COND_NE, keepSignAddr-zeroSignBranch)

	// X12 = X3 - X2 - X11 = number of spaces
	g.emit(encSubReg(1, X12, X3, X2))
	g.emit(encSubReg(1, X12, X12, X11))
	// Clamp to 0 if negative
	g.emit(encMovz(1, X13, 0, 0))
	g.emit(encCmpReg(1, X12, X13))
	g.emit(encCsel(1, X12, X12, X13, COND_GE))

	// Write X12 spaces
	spaceLoop := g.pos()
	spacesDoneBranch := g.pos()
	g.emit(0) // CBZ X12, .spaces_done
	g.emit(encMovz(0, X13, ' ', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubImm(1, X12, X12, 1, 0))
	g.emit(encB(spaceLoop - g.pos()))
	spacesDoneAddr := g.pos()
	g.code[spacesDoneBranch] = encCbz(1, X12, spacesDoneAddr-spacesDoneBranch)

	// Write sign if needed
	noSignBranch := g.pos()
	g.emit(0) // CBZ X11, .no_sign
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	noSignAddr := g.pos()
	g.code[noSignBranch] = encCbz(1, X11, noSignAddr-noSignBranch)

	// Write reversed integer digits forward: X2 digits from [X1+X2-1] down to [X1+0]
	g.emit(encSubImm(1, X13, X2, 1, 0)) // X13 = index from end
	revLoop := g.pos()
	revCheckBranch := g.pos()
	g.emit(0) // TBNZ X13, #63, .rev_done (negative means done)
	g.emit(encAddImm(1, X1, SP, 108, 0))
	g.emit(encAddReg(1, X0, X1, X13))
	g.emit(encLdrb(X12, X0, 0))
	g.emit(encStrb(X12, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubsImm(1, X13, X13, 1))
	g.emit(encB(revLoop - g.pos()))
	revDoneAddr := g.pos()
	g.code[revCheckBranch] = encTbnz(X13, 63, revDoneAddr-revCheckBranch)

	// If has_decimal (X5), write '.' and fractional digits
	noDecBranch := g.pos()
	g.emit(0) // CBZ X5, .no_decimal
	g.emit(encMovz(0, X13, '.', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// Write X4 fractional digits from X14
	// X14 = fractional as integer, X4 = number of digits
	// We need to write X4 digits, left-padded with zeros
	// Build digits reversed, then reverse
	g.emit(encAddImm(1, X1, SP, 100, 0)) // scratch2 for frac digits
	g.emit(encMovz(1, X2, 0, 0))          // count
	g.emit(encMovz(1, X11, 10, 0))        // divisor
	fracDigitLoop := g.pos()
	fracDigitDone := g.pos()
	g.emit(0) // CBZ X14, .frac_pad
	g.emit(encUdiv(1, X12, X14, X11))
	g.emit(encMsub(1, X13, X12, X11, X14))
	g.emit(encAddImm(0, X13, X13, '0', 0))
	g.emit(encAddReg(1, X0, X1, X2))
	g.emit(encStrb(X13, X0, 0))
	g.emit(encAddImm(1, X2, X2, 1, 0))
	g.emit(encMovReg(1, X14, X12))
	g.emit(encB(fracDigitLoop - g.pos()))
	fracPadAddr := g.pos()
	g.code[fracDigitDone] = encCbz(1, X14, fracPadAddr-fracDigitDone)

	// Pad with leading zeros: write (X4 - X2) zeros, then X2 digits reversed
	g.emit(encSubReg(1, X13, X4, X2)) // zeros needed
	zeroPadLoop := g.pos()
	zeroPadDone := g.pos()
	g.emit(0) // CBZ X13, .zeros_done
	g.emit(encMovz(0, X12, '0', 0))
	g.emit(encStrb(X12, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubImm(1, X13, X13, 1, 0))
	g.emit(encB(zeroPadLoop - g.pos()))
	zerosDoneAddr := g.pos()
	g.code[zeroPadDone] = encCbz(1, X13, zerosDoneAddr-zeroPadDone)

	// Write frac digits reversed
	g.emit(encSubImm(1, X13, X2, 1, 0))
	fracRevLoop := g.pos()
	fracRevDone := g.pos()
	g.emit(0) // TBNZ X13, #63, .frac_rev_done
	g.emit(encAddImm(1, X1, SP, 100, 0))
	g.emit(encAddReg(1, X0, X1, X13))
	g.emit(encLdrb(X12, X0, 0))
	g.emit(encStrb(X12, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubsImm(1, X13, X13, 1))
	g.emit(encB(fracRevLoop - g.pos()))
	fracRevDoneAddr := g.pos()
	g.code[fracRevDone] = encTbnz(X13, 63, fracRevDoneAddr-fracRevDone)

	// .no_decimal:
	noDecAddr := g.pos()
	g.code[noDecBranch] = encCbz(1, X5, noDecAddr-noDecBranch)

	// Write the buffer to stdout: write(1, SP+72, X15 - (SP+72))
	g.emit(encAddImm(1, X1, SP, 72, 0))
	g.emit(encSubReg(1, X2, X15, X1)) // length
	g.emit(encMovz(0, X0, 1, 0))      // stdout
	g.emit(encMovz(0, X16, 4, 0))     // write syscall
	g.emit(encSvc(0x80))

	// Restore format position
	g.emit(encLdrUoff64(X9, SP, 56))
	g.emit(encLdrUoff64(X10, SP, 64))
	g.emit(encLdpPost64(X29, X30, SP, 128))
	g.emit(encRet())
}

// --- ReadlineFile subroutine ---
// Reads a line from file descriptor.
// Input: X0 = fd. Output: X9 = pointer to line, X10 = length (excluding newline).
// Bumps X21 by the bytes read. Clobbers X0-X3, X9-X15.

func (g *basicARM64Gen) emitReadlineFileSubroutine() {
	g.emit(encStpPre64(X29, X30, SP, -32))
	g.emit(encAddImm(1, X29, SP, 0, 0))

	// Save fd to stack
	g.emit(encStrUoff64(X0, SP, 16))

	// X13 = start of allocation (X21), X14 = byte count
	g.emit(encMovReg(1, X13, X21))
	g.emit(encMovz(1, X14, 0, 0))

	// .readloop:
	readLoop := g.pos()
	// read(fd, X21, 1) — read one byte into current X21 position
	g.emit(encLdrUoff64(X0, SP, 16)) // fd
	g.emit(encMovReg(1, X1, X21))    // buffer = current alloc pointer
	g.emit(encMovz(0, X2, 1, 0))    // count = 1
	g.emit(encMovz(0, X16, 3, 0))   // read syscall
	g.emit(encSvc(0x80))

	// Check if read returned 0 (EOF)
	cbzEof := g.pos()
	g.emit(0) // placeholder CBZ X0, .done

	// Check if byte is '\n'
	g.emit(encLdrb(X15, X21, 0))
	g.emit(encCmpImm(0, X15, '\n'))
	newlineBranch := g.pos()
	g.emit(0) // placeholder B.EQ .done

	// Check if byte is '\r' — skip it
	g.emit(encCmpImm(0, X15, '\r'))
	crBranch := g.pos()
	g.emit(0) // B.EQ .readloop (skip \r, don't count it)

	// Not newline or CR: advance pointer and counter
	g.emit(encAddImm(1, X21, X21, 1, 0))
	g.emit(encAddImm(1, X14, X14, 1, 0))

	g.emit(encB(readLoop - g.pos()))

	// .skip_cr: go back to read loop without advancing
	crAddr := g.pos()
	g.code[crBranch] = encBcond(COND_EQ, crAddr-crBranch)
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

// --- PrintnumFile subroutine ---
// Like printnum but writes to an arbitrary fd.
// Input: D0 = value to print, X9 = fd. Clobbers X0-X15, D0-D4.

func (g *basicARM64Gen) emitPrintnumFileSubroutine() {
	// STP X29, X30, [SP, #-96]!
	g.emit(encStpPre64(X29, X30, SP, -96))
	g.emit(encAddImm(1, X29, SP, 0, 0))
	// Save fd at [SP+8]
	g.emit(encStrUoff64(X9, SP, 8))
	// X15 = SP + 16 (output buffer pointer)
	g.emit(encAddImm(1, X15, SP, 16, 0))

	// Check for Inf/NaN
	g.emit(encFmovFromGen(D1, XZR))
	g.emit(encFmul(D2, D0, D1))
	g.emit(encFcmp(D2, D2))
	notInfBranch := g.pos()
	g.emit(0) // B.VC .not_inf
	// Inf: print sign if negative, print "Inf", return
	g.emit(encFmovToGen(X9, D0))
	notNegBranch := g.pos()
	g.emit(0) // TBZ X9, #63, .notneg
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	notNegAddr := g.pos()
	g.code[notNegBranch] = encTbz(X9, 63, notNegAddr-notNegBranch)
	g.emit(encMovz(0, X13, 'I', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'n', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encMovz(0, X13, 'f', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	// Write to fd
	g.emit(encLdrUoff64(X0, SP, 8))          // fd
	g.emit(encAddImm(1, X1, SP, 16, 0))      // buf
	g.emit(encSubReg(1, X2, X15, X1))        // len
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))
	g.emit(encLdpPost64(X29, X30, SP, 96))
	g.emit(encRet())
	g.code[notInfBranch] = encBcond(COND_VC, g.pos()-notInfBranch)

	// Handle sign
	g.emit(encFmovToGen(X9, D0))
	nonnegBranch := g.pos()
	g.emit(0) // TBZ X9, #63
	g.emit(encFneg(D0, D0))
	g.emit(encMovz(0, X13, '-', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.code[nonnegBranch] = encTbz(X9, 63, g.pos()-nonnegBranch)

	// Split integer and fractional parts
	g.emit(encFcvtzs(X9, D0))
	g.emit(encScvtf(D1, X9))
	g.emit(encFsub(D2, D0, D1))

	// Format integer part reversed into scratch [SP+64..SP+83]
	g.emit(encAddImm(1, X10, SP, 64, 0))
	g.emit(encMovz(1, X11, 0, 0))
	g.emit(encMovz(1, X12, 10, 0))

	zeroBranch := g.pos()
	g.emit(0) // CBZ X9, .zero

	intloopAddr := g.pos()
	copyintBranch := g.pos()
	g.emit(0) // CBZ X9, .copyint
	g.emit(encUdiv(1, X13, X9, X12))
	g.emit(encMsub(1, X14, X13, X12, X9))
	g.emit(encAddImm(0, X14, X14, '0', 0))
	g.emit(encAddReg(1, X0, X10, X11))
	g.emit(encStrb(X14, X0, 0))
	g.emit(encAddImm(1, X11, X11, 1, 0))
	g.emit(encMovReg(1, X9, X13))
	g.emit(encB(intloopAddr - g.pos()))

	zeroAddr := g.pos()
	g.code[zeroBranch] = encCbz(1, X9, zeroAddr-zeroBranch)
	g.emit(encMovz(0, X14, '0', 0))
	g.emit(encStrb(X14, X10, 0))
	g.emit(encMovz(1, X11, 1, 0))

	copyintAddr := g.pos()
	g.code[copyintBranch] = encCbz(1, X9, copyintAddr-copyintBranch)
	g.emit(encSubImm(1, X13, X11, 1, 0))
	revloopAddr := g.pos()
	g.emit(encAddReg(1, X0, X10, X13))
	g.emit(encLdrb(X14, X0, 0))
	g.emit(encStrb(X14, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubsImm(1, X13, X13, 1))
	g.emit(encBcond(COND_GE, revloopAddr-g.pos()))

	// Fractional part
	g.emit(encFcmpZero(D2))
	writeBranch := g.pos()
	g.emit(0) // B.EQ .write

	g.emit(encMovz(0, X13, '.', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))

	g.emit(encMovReg(1, X3, X15)) // frac start

	g.emit(encMovz(1, X11, 9, 0))

	fracloopAddr := g.pos()
	fracExitBranch := g.pos()
	g.emit(0) // CBZ X11

	g.emit(encMovz(1, X13, 10, 0))
	g.emit(encScvtf(D3, X13))
	g.emit(encFmul(D2, D2, D3))
	g.emit(encFcvtzs(X13, D2))
	g.emit(encScvtf(D4, X13))
	g.emit(encFsub(D2, D2, D4))
	g.emit(encAddImm(0, X13, X13, '0', 0))
	g.emit(encStrb(X13, X15, 0))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encSubImm(1, X11, X11, 1, 0))
	g.emit(encB(fracloopAddr - g.pos()))

	fracExitAddr := g.pos()
	g.code[fracExitBranch] = encCbz(1, X11, fracExitAddr-fracExitBranch)

	// Trim trailing zeros
	trimloopAddr := g.pos()
	g.emit(encSubImm(1, X15, X15, 1, 0))
	g.emit(encLdrb(X13, X15, 0))
	g.emit(encCmpImm(0, X13, '0'))
	g.emit(encBcond(COND_EQ, trimloopAddr-g.pos()))
	g.emit(encCmpImm(0, X13, '.'))
	trimDotBranch := g.pos()
	g.emit(0) // B.EQ .write
	g.emit(encAddImm(1, X15, X15, 1, 0))

	// .write:
	writeAddr := g.pos()
	g.code[writeBranch] = encBcond(COND_EQ, writeAddr-writeBranch)
	g.code[trimDotBranch] = encBcond(COND_EQ, writeAddr-trimDotBranch)

	// write(fd, buf, len)
	g.emit(encAddImm(1, X1, SP, 16, 0))
	g.emit(encSubReg(1, X2, X15, X1))
	g.emit(encLdrUoff64(X0, SP, 8)) // fd
	g.emit(encMovz(0, X16, 4, 0))
	g.emit(encSvc(0x80))

	g.emit(encLdpPost64(X29, X30, SP, 96))
	g.emit(encRet())
}
