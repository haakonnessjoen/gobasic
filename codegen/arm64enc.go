package codegen

// ARM64 register constants
const (
	X0  = 0
	X1  = 1
	X2  = 2
	X9  = 9
	X10 = 10
	X11 = 11
	X16 = 16
	X19 = 19
	X20 = 20
	X29 = 29
	X30 = 30
	XZR = 31
	SP  = 31
)

// encSvc: SVC #imm16 — supervisor call (syscall)
func encSvc(imm16 uint32) uint32 {
	return 0xD4000001 | (imm16&0xFFFF)<<5
}

// encAdrp: ADRP Xd, #imm21 — load PC-relative page address
func encAdrp(rd int, imm21 int) uint32 {
	immlo := uint32(imm21) & 0x3
	immhi := (uint32(imm21) >> 2) & 0x7FFFF
	return 1<<31 | immlo<<29 | 0x10<<24 | immhi<<5 | uint32(rd&0x1F)
}

// encAddImm: ADD Rd, Rn, #imm12
func encAddImm(sf, rd, rn int, imm uint32, shift int) uint32 {
	return uint32(sf)<<31 | 0b00100010<<23 | uint32(shift)<<22 |
		(imm&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// encSubImm: SUB Rd, Rn, #imm12
func encSubImm(sf, rd, rn int, imm uint32, shift int) uint32 {
	return uint32(sf)<<31 | 0b10100010<<23 | uint32(shift)<<22 |
		(imm&0xFFF)<<10 | uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

// encMovz: MOVZ Rd, #imm16, LSL #(hw*16)
func encMovz(sf, rd int, imm16 uint32, hw int) uint32 {
	return uint32(sf)<<31 | 0b10100101<<23 | uint32(hw)<<21 |
		(imm16&0xFFFF)<<5 | uint32(rd&0x1F)
}

// encMovk: MOVK Rd, #imm16, LSL #(hw*16)
func encMovk(sf, rd int, imm16 uint32, hw int) uint32 {
	return uint32(sf)<<31 | 0b11100101<<23 | uint32(hw)<<21 |
		(imm16&0xFFFF)<<5 | uint32(rd&0x1F)
}

// encMovReg: MOV Rd, Rn — alias for ORR Rd, XZR, Rn
func encMovReg(sf, rd, rm int) uint32 {
	return uint32(sf)<<31 | 0b01010100<<23 | 0<<22 | 0<<21 | uint32(rm&0x1F)<<16 |
		0<<10 | uint32(XZR&0x1F)<<5 | uint32(rd&0x1F)
}

// encB: B #offset (unconditional branch, offset in instructions)
func encB(offsetInstr int) uint32 {
	return 0b000101<<26 | (uint32(offsetInstr) & 0x3FFFFFF)
}

// emitMovImm appends instructions to load an immediate into a register.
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
