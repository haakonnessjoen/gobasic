package codegen

// ARM64 general-purpose register constants
const (
	X0  = 0
	X1  = 1
	X2  = 2
	X3  = 3
	X4  = 4
	X5  = 5
	X9  = 9
	X10 = 10
	X11 = 11
	X12 = 12
	X13 = 13
	X14 = 14
	X15 = 15
	X16 = 16
	X19 = 19
	X20 = 20
	X21 = 21
	X29 = 29
	X30 = 30
	XZR = 31
	SP  = 31
)

// ARM64 FP/SIMD register constants (Dn aliases Vn)
const (
	D0 = 0
	D1 = 1
	D2 = 2
	D3 = 3
	D4 = 4
	D5 = 5
)

// ARM64 condition codes (for B.cond, CSET, etc.)
const (
	COND_EQ = 0x0 // equal (Z=1)
	COND_NE = 0x1 // not equal (Z=0)
	COND_HS = 0x2 // unsigned higher or same (C=1)
	COND_MI = 0x4 // minus/negative (N=1) — FP less than
	COND_VS = 0x6 // overflow set (V=1) — FP unordered
	COND_VC = 0x7 // overflow clear (V=0) — FP ordered
	COND_LS = 0x9 // unsigned lower or same — FP <=
	COND_GE = 0xA // signed greater or equal (N=V) — FP >=
	COND_LT = 0xB // signed less than (N!=V)
	COND_GT = 0xC // signed greater than (Z=0 && N=V) — FP >
	COND_LE = 0xD // signed less or equal (Z=1 || N!=V)
)

// --- Supervisor call ---

func encSvc(imm16 uint32) uint32 {
	return 0xD4000001 | (imm16&0xFFFF)<<5
}

// --- PC-relative addressing ---

// ADR Xd, #offset (PC-relative byte offset, ±1MB range)
func encAdr(rd int, imm21 int) uint32 {
	immlo := uint32(imm21) & 0x3
	immhi := (uint32(imm21) >> 2) & 0x7FFFF
	return 0<<31 | immlo<<29 | 0x10<<24 | immhi<<5 | uint32(rd&0x1F)
}

func encAdrp(rd int, imm21 int) uint32 {
	immlo := uint32(imm21) & 0x3
	immhi := (uint32(imm21) >> 2) & 0x7FFFF
	return 1<<31 | immlo<<29 | 0x10<<24 | immhi<<5 | uint32(rd&0x1F)
}

// --- Integer arithmetic (immediate) ---

func encAddImm(sf, rd, rn int, imm uint32, shift int) uint32 {
	return uint32(sf)<<31 | 0b00100010<<23 | uint32(shift)<<22 |
		(imm&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

func encSubImm(sf, rd, rn int, imm uint32, shift int) uint32 {
	return uint32(sf)<<31 | 0b10100010<<23 | uint32(shift)<<22 |
		(imm&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// SUBS Rd, Rn, #imm12 (subtract and set flags)
func encSubsImm(sf, rd, rn int, imm uint32) uint32 {
	return uint32(sf)<<31 | 0b11100010<<23 | 0<<22 |
		(imm&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// CMP Xn, #imm12 (alias for SUBS XZR, Xn, #imm)
func encCmpImm(sf, rn int, imm uint32) uint32 {
	return encSubsImm(sf, XZR, rn, imm)
}

// --- Integer arithmetic (register) ---

// ADD Rd, Rn, Rm
func encAddReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0001011000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// SUB Rd, Rn, Rm
func encSubReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b1001011000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// UDIV Rd, Rn, Rm (unsigned divide)
func encUdiv(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b00011010110<<21 | uint32(rm&0x1F)<<16 |
		0b000010<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// MSUB Rd, Rn, Rm, Ra (Rd = Ra - Rn*Rm)
func encMsub(sf, rd, rn, rm, ra int) uint32 {
	return uint32(sf)<<31 | 0b00011011000<<21 | uint32(rm&0x1F)<<16 |
		1<<15 | uint32(ra&0x1F)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// --- Move immediate ---

func encMovz(sf, rd int, imm16 uint32, hw int) uint32 {
	return uint32(sf)<<31 | 0b10100101<<23 | uint32(hw)<<21 |
		(imm16&0xFFFF)<<5 | uint32(rd&0x1F)
}

func encMovk(sf, rd int, imm16 uint32, hw int) uint32 {
	return uint32(sf)<<31 | 0b11100101<<23 | uint32(hw)<<21 |
		(imm16&0xFFFF)<<5 | uint32(rd&0x1F)
}

// MOV Rd, Rn (alias for ORR Rd, XZR, Rn)
func encMovReg(sf, rd, rm int) uint32 {
	return uint32(sf)<<31 | 0b01010100<<23 | uint32(rm&0x1F)<<16 |
		uint32(XZR&0x1F)<<5 | uint32(rd&0x1F)
}

// emitMovImm appends instructions to load an arbitrary immediate into a register.
func emitMovImm(code *[]uint32, sf, rd int, value uint64) {
	*code = append(*code, encMovz(sf, rd, uint32(value&0xFFFF), 0))
	if value > 0xFFFF {
		*code = append(*code, encMovk(sf, rd, uint32((value>>16)&0xFFFF), 1))
	}
	if value > 0xFFFFFFFF {
		*code = append(*code, encMovk(sf, rd, uint32((value>>32)&0xFFFF), 2))
	}
	if value > 0xFFFFFFFFFFFF {
		*code = append(*code, encMovk(sf, rd, uint32((value>>48)&0xFFFF), 3))
	}
}

// --- Branch ---

// B #offset (unconditional, offset in instructions)
func encB(offsetInstr int) uint32 {
	return 0b000101<<26 | (uint32(offsetInstr) & 0x3FFFFFF)
}

// BL #offset (branch with link, offset in instructions)
func encBl(offsetInstr int) uint32 {
	return 0b100101<<26 | (uint32(offsetInstr) & 0x3FFFFFF)
}

// B.cond #offset (conditional branch, offset in instructions)
func encBcond(cond int, offsetInstr int) uint32 {
	return 0x54000000 | (uint32(offsetInstr)&0x7FFFF)<<5 | uint32(cond&0xF)
}

// CBZ Xn, #offset
func encCbz(sf, rn int, offsetInstr int) uint32 {
	return uint32(sf)<<31 | 0b0110100<<24 | (uint32(offsetInstr)&0x7FFFF)<<5 | uint32(rn&0x1F)
}

// CBNZ Xn, #offset
func encCbnz(sf, rn int, offsetInstr int) uint32 {
	return uint32(sf)<<31 | 0b0110101<<24 | (uint32(offsetInstr)&0x7FFFF)<<5 | uint32(rn&0x1F)
}

// TBZ Xn, #bit, #offset (test bit and branch if zero)
func encTbz(rn int, bit int, offsetInstr int) uint32 {
	b5 := uint32((bit >> 5) & 1)
	b40 := uint32(bit & 0x1F)
	return b5<<31 | 0b0110110<<24 | b40<<19 | (uint32(offsetInstr)&0x3FFF)<<5 | uint32(rn&0x1F)
}

// RET (return via X30)
func encRet() uint32 {
	return 0xD65F03C0
}

// BR Xn (branch to register)
func encBr(rn int) uint32 {
	return 0xD61F0000 | uint32(rn&0x1F)<<5
}

// --- Load/store pair ---

// STP Xt1, Xt2, [Xn, #imm]! (pre-index, 64-bit)
func encStpPre64(rt1, rt2, rn int, imm int) uint32 {
	simm7 := uint32((imm / 8) & 0x7F)
	return 0xA9800000 | simm7<<15 | uint32(rt2&0x1F)<<10 | uint32(rn&0x1F)<<5 | uint32(rt1&0x1F)
}

// LDP Xt1, Xt2, [Xn], #imm (post-index, 64-bit)
func encLdpPost64(rt1, rt2, rn int, imm int) uint32 {
	simm7 := uint32((imm / 8) & 0x7F)
	return 0xA8C00000 | simm7<<15 | uint32(rt2&0x1F)<<10 | uint32(rn&0x1F)<<5 | uint32(rt1&0x1F)
}

// --- Byte load/store (unsigned offset) ---

// STRB Wt, [Xn, #uoff]
func encStrb(wt, xn int, uoff uint32) uint32 {
	return 0x39000000 | (uoff&0xFFF)<<10 | uint32(xn&0x1F)<<5 | uint32(wt&0x1F)
}

// LDRB Wt, [Xn, #uoff]
func encLdrb(wt, xn int, uoff uint32) uint32 {
	return 0x39400000 | (uoff&0xFFF)<<10 | uint32(xn&0x1F)<<5 | uint32(wt&0x1F)
}

// --- Floating-point instructions ---

// FMOV Dd, Xn (general register to FP double)
func encFmovFromGen(dd, xn int) uint32 {
	return 0x9E670000 | uint32(xn&0x1F)<<5 | uint32(dd&0x1F)
}

// FMOV Xd, Dn (FP double to general register)
func encFmovToGen(xd, dn int) uint32 {
	return 0x9E660000 | uint32(dn&0x1F)<<5 | uint32(xd&0x1F)
}

// FNEG Dd, Dn (double negate)
func encFneg(dd, dn int) uint32 {
	return 0x1E614000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FADD Dd, Dn, Dm (double add)
func encFadd(dd, dn, dm int) uint32 {
	return 0x1E602800 | uint32(dm&0x1F)<<16 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FSUB Dd, Dn, Dm (double subtract)
func encFsub(dd, dn, dm int) uint32 {
	return 0x1E603800 | uint32(dm&0x1F)<<16 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FMUL Dd, Dn, Dm (double multiply)
func encFmul(dd, dn, dm int) uint32 {
	return 0x1E600800 | uint32(dm&0x1F)<<16 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FDIV Dd, Dn, Dm (double divide)
func encFdiv(dd, dn, dm int) uint32 {
	return 0x1E601800 | uint32(dm&0x1F)<<16 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FCMP Dn, Dm (double compare, sets NZCV)
func encFcmp(dn, dm int) uint32 {
	return 0x1E602000 | uint32(dm&0x1F)<<16 | uint32(dn&0x1F)<<5
}

// FCMP Dn, #0.0 (double compare with zero)
func encFcmpZero(dn int) uint32 {
	return 0x1E602008 | uint32(dn&0x1F)<<5
}

// SCVTF Dd, Xn (signed int64 to double)
func encScvtf(dd, xn int) uint32 {
	return 0x9E620000 | uint32(xn&0x1F)<<5 | uint32(dd&0x1F)
}

// FCVTZS Xd, Dn (double to signed int64, round toward zero)
func encFcvtzs(xd, dn int) uint32 {
	return 0x9E780000 | uint32(dn&0x1F)<<5 | uint32(xd&0x1F)
}

// --- FP load/store (unsigned offset, double) ---

// LDR Dt, [Xn, #uoff] (load double, uoff must be 8-byte aligned)
func encLdrFpUoff(dt, xn int, uoff uint32) uint32 {
	return 0xFD400000 | (uoff/8&0xFFF)<<10 | uint32(xn&0x1F)<<5 | uint32(dt&0x1F)
}

// STR Dt, [Xn, #uoff] (store double, uoff must be 8-byte aligned)
func encStrFpUoff(dt, xn int, uoff uint32) uint32 {
	return 0xFD000000 | (uoff/8&0xFFF)<<10 | uint32(xn&0x1F)<<5 | uint32(dt&0x1F)
}

// --- Conditional set ---

// CSET Xd, cond (alias for CSINC Xd, XZR, XZR, invert(cond))
func encCset(sf, xd, cond int) uint32 {
	invCond := cond ^ 1
	return uint32(sf)<<31 | 0b0011010100<<21 | uint32(XZR&0x1F)<<16 |
		uint32(invCond&0xF)<<12 | 0b01<<10 | uint32(XZR&0x1F)<<5 | uint32(xd&0x1F)
}

// FCSEL Dd, Dn, Dm, cond (FP conditional select, double)
func encFcsel(dd, dn, dm, cond int) uint32 {
	return 0x1E600C00 | uint32(dm&0x1F)<<16 | uint32(cond&0xF)<<12 |
		uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// CSEL Xd, Xn, Xm, cond (integer conditional select)
func encCsel(sf, xd, xn, xm, cond int) uint32 {
	return uint32(sf)<<31 | 0b0011010100<<21 | uint32(xm&0x1F)<<16 |
		uint32(cond&0xF)<<12 | uint32(xn&0x1F)<<5 | uint32(xd&0x1F)
}

// --- 64-bit integer load/store (unsigned offset) ---

// LDR Xt, [Xn, #uoff] (64-bit load, uoff must be 8-byte aligned)
func encLdrUoff64(rt, rn int, uoff uint32) uint32 {
	return 0xF9400000 | (uoff/8&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rt&0x1F)
}

// STR Xt, [Xn, #uoff] (64-bit store, uoff must be 8-byte aligned)
func encStrUoff64(rt, rn int, uoff uint32) uint32 {
	return 0xF9000000 | (uoff/8&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rt&0x1F)
}

// --- Byte load/store (register offset) ---

// LDRB Wt, [Xn, Xm] (byte load, register offset, no shift)
func encLdrbReg(wt, xn, xm int) uint32 {
	return 0x38606800 | uint32(xm&0x1F)<<16 | uint32(xn&0x1F)<<5 | uint32(wt&0x1F)
}

// STRB Wt, [Xn, Xm] (byte store, register offset, no shift)
func encStrbReg(wt, xn, xm int) uint32 {
	return 0x38206800 | uint32(xm&0x1F)<<16 | uint32(xn&0x1F)<<5 | uint32(wt&0x1F)
}

// --- Integer compare (register) ---

// CMP Xn, Xm (alias for SUBS XZR, Xn, Xm)
func encCmpReg(sf, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b1101011000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(XZR&0x1F)
}

// --- Floating-point unary ---

// FSQRT Dd, Dn (double square root)
func encFsqrt(dd, dn int) uint32 {
	return 0x1E61C000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FRINTM Dd, Dn (double round toward -infinity / floor)
func encFrintm(dd, dn int) uint32 {
	return 0x1E654000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FRINTN Dd, Dn (double round to nearest, ties to even)
func encFrintn(dd, dn int) uint32 {
	return 0x1E644000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// FABS Dd, Dn (double absolute value)
func encFabs(dd, dn int) uint32 {
	return 0x1E60C000 | uint32(dn&0x1F)<<5 | uint32(dd&0x1F)
}

// --- Bitwise logic (register) ---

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

// AND Xd, Xn, Xm (bitwise and, register)
func encAndReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0001010000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// --- Branch (test bit) ---

// TBNZ Xn, #bit, #offset (test bit and branch if nonzero)
func encTbnz(rn int, bit int, offsetInstr int) uint32 {
	b5 := uint32((bit >> 5) & 1)
	b40 := uint32(bit & 0x1F)
	return b5<<31 | 0b0110111<<24 | b40<<19 | (uint32(offsetInstr)&0x3FFF)<<5 | uint32(rn&0x1F)
}

// --- Integer multiply/divide ---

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

// --- Shifts (immediate) ---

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
