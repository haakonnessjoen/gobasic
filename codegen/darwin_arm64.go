package codegen

import (
	"fmt"
	"io"
	"os"

	"gobasic/parser"
)

// GenerateDarwinARM64 compiles a BASIC program to a Mach-O ARM64 binary.
// It writes to outpath if non-empty, otherwise to stdout.
func GenerateDarwinARM64(program *parser.Program, outpath string) error {
	g := &basicARM64Gen{
		code:     make([]uint32, 0, 256),
		rodata:   make([]byte, 0, 256),
		lineAddr: make(map[int]int),
	}

	// First pass: collect string data and build line-number-to-instruction-index map.
	// We need two passes because GOTO can reference forward lines.
	g.collectStrings(program)

	// Second pass: generate code.
	// Prologue: ADRP + ADD to load rodata base into X19 (patched later).
	g.emit(0) // placeholder ADRP x19
	g.emit(0) // placeholder ADD x19

	for _, line := range program.Lines {
		g.lineAddr[line.Number] = g.pos()
		g.compileStatement(line.Statement, line.Number)
	}

	// Epilogue: exit(0)
	g.emit(encMovz(0, X0, 0, 0))  // mov w0, #0
	g.emit(encMovz(0, X16, 1, 0)) // mov w16, #1 (exit)
	g.emit(encSvc(0x80))           // svc #0x80

	// Patch forward GOTOs
	for _, patch := range g.patches {
		target, ok := g.lineAddr[patch.targetLine]
		if !ok {
			return fmt.Errorf("line %d: GOTO target line %d not found", patch.sourceLine, patch.targetLine)
		}
		offset := target - patch.instrIdx
		g.code[patch.instrIdx] = encB(offset)
	}

	// Build and write the Mach-O binary
	return g.writeMachO(outpath)
}

type gotoPatch struct {
	instrIdx   int // index in code[] of the B instruction
	targetLine int // BASIC line number to jump to
	sourceLine int // for error messages
}

type stringRef struct {
	offset int // offset into rodata
	length int
}

type basicARM64Gen struct {
	code     []uint32
	rodata   []byte
	strings  map[string]stringRef // dedup string literals
	lineAddr map[int]int          // BASIC line number -> instruction index
	patches  []gotoPatch          // GOTOs to patch after codegen
}

func (g *basicARM64Gen) emit(instr uint32) {
	g.code = append(g.code, instr)
}

func (g *basicARM64Gen) pos() int {
	return len(g.code)
}

// addString adds a string to the rodata section, deduplicating.
func (g *basicARM64Gen) addString(s string) stringRef {
	if ref, ok := g.strings[s]; ok {
		return ref
	}
	ref := stringRef{offset: len(g.rodata), length: len(s)}
	g.rodata = append(g.rodata, []byte(s)...)
	g.strings[s] = ref
	return ref
}

// collectStrings walks the AST to pre-register all string literals.
func (g *basicARM64Gen) collectStrings(program *parser.Program) {
	g.strings = make(map[string]stringRef)
	// Always add a newline string for PRINT
	g.addString("\n")
	for _, line := range program.Lines {
		g.collectStatementStrings(line.Statement)
	}
}

func (g *basicARM64Gen) collectStatementStrings(stmt parser.Statement) {
	switch s := stmt.(type) {
	case *parser.PrintStatement:
		for _, item := range s.Items {
			if sl, ok := item.Expr.(*parser.StringLiteral); ok {
				g.addString(sl.Value)
			}
		}
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.collectStatementStrings(sub)
		}
	}
}

// compileStatement generates ARM64 code for a single BASIC statement.
func (g *basicARM64Gen) compileStatement(stmt parser.Statement, lineNum int) {
	switch s := stmt.(type) {
	case *parser.PrintStatement:
		g.compilePrint(s, lineNum)
	case *parser.GotoStatement:
		g.compileGoto(s, lineNum)
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.compileStatement(sub, lineNum)
		}
	case *parser.EndStatement:
		g.emit(encMovz(0, X0, 0, 0))  // mov w0, #0
		g.emit(encMovz(0, X16, 1, 0)) // mov w16, #1 (exit)
		g.emit(encSvc(0x80))           // svc #0x80
	case *parser.RemStatement:
		// no-op
	case *parser.StopStatement:
		g.emit(encMovz(0, X0, 0, 0))
		g.emit(encMovz(0, X16, 1, 0))
		g.emit(encSvc(0x80))
	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported statement type %T\n", lineNum, stmt)
		os.Exit(1)
	}
}

// compilePrint generates write() syscalls for each PRINT item.
func (g *basicARM64Gen) compilePrint(s *parser.PrintStatement, lineNum int) {
	trailingNewline := true
	for _, item := range s.Items {
		if item.Expr != nil {
			switch e := item.Expr.(type) {
			case *parser.StringLiteral:
				g.emitWriteString(e.Value)
			default:
				fmt.Fprintf(os.Stderr, "codegen: line %d: PRINT of non-string expression not yet supported\n", lineNum)
				os.Exit(1)
			}
		}
		if item.Separator == ";" {
			trailingNewline = false
		} else if item.Separator == "," {
			// Zone separator — for now just emit a tab
			g.emitWriteString("\t")
			trailingNewline = false
		} else {
			// End of list or empty separator
			trailingNewline = true
		}
	}
	if trailingNewline {
		g.emitWriteString("\n")
	}
}

// emitWriteString emits a write(1, ptr, len) syscall for a string in rodata.
// X19 holds the base address of rodata.
func (g *basicARM64Gen) emitWriteString(s string) {
	ref := g.strings[s]
	g.emit(encMovz(0, X0, 1, 0)) // mov w0, #1 (stdout)
	// X1 = X19 + ref.offset
	if ref.offset == 0 {
		g.emit(encMovReg(1, X1, X19))
	} else if ref.offset <= 0xFFF {
		g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
	} else {
		// Load offset into X1, then add X19
		emitMovImm(&g.code, 1, X1, uint64(ref.offset))
		g.emit(encAddReg(1, X1, X19, X1))
	}
	emitMovImm(&g.code, 0, X2, uint64(ref.length)) // mov w2, #len
	g.emit(encMovz(0, X16, 4, 0))                   // mov w16, #4 (write)
	g.emit(encSvc(0x80))                             // svc #0x80
}

// encAddReg: ADD Rd, Rn, Rm (64-bit)
func encAddReg(sf, rd, rn, rm int) uint32 {
	return uint32(sf)<<31 | 0b0001011000<<21 | uint32(rm&0x1F)<<16 |
		uint32(rn&0x1F)<<5 | uint32(rd&0x1F)
}

func (g *basicARM64Gen) compileGoto(s *parser.GotoStatement, lineNum int) {
	// If target is already compiled (backward jump), emit directly.
	if target, ok := g.lineAddr[s.Target]; ok {
		offset := target - g.pos()
		g.emit(encB(offset))
		return
	}
	// Forward jump — emit placeholder and patch later.
	g.patches = append(g.patches, gotoPatch{
		instrIdx:   g.pos(),
		targetLine: s.Target,
		sourceLine: lineNum,
	})
	g.emit(0) // placeholder
}

func (g *basicARM64Gen) writeMachO(outpath string) error {
	codeBytes := len(g.code) * 4
	rodataBytes := len(g.rodata)

	// Layout constants
	const headerSize = 32
	const numCmds = 8
	// PAGEZERO=72, TEXT=152(seg+1sect), DATA_CONST=152(seg+1sect), DATA=72, LINKEDIT=72, MAIN=24, DYLINKER=32, SYMTAB=24, DYSYMTAB=80
	// Simplified: PAGEZERO=72, TEXT(+__text)=152, TEXT(+__rodata) — let's put rodata in __TEXT segment
	// Actually let's keep it simple: __TEXT segment with two sections: __text and __cstring
	// Segments: PAGEZERO(72) + TEXT(72+80+80=232) + LINKEDIT(72) = 3 segments
	// + MAIN(24) + DYLINKER(32) + SYMTAB(24) + DYSYMTAB(80)
	// Total load commands: 6
	const numCmdsActual = 7
	const cmdsSize = 72 + 232 + 72 + 24 + 32 + 24 + 80 // 536
	const codesignSlack = 32

	textSectionOff := headerSize + cmdsSize + codesignSlack // offset in file where __text starts

	// Align rodata to 8 bytes after code
	rodataSectionOff := textSectionOff + codeBytes
	rodataPad := 0
	if rodataSectionOff%8 != 0 {
		rodataPad = 8 - (rodataSectionOff % 8)
		rodataSectionOff += rodataPad
	}

	textFileSize := uint64(rodataSectionOff + rodataBytes)
	textVMSize := alignUp(textFileSize, machoPageSize)
	textFileTotal := textVMSize

	linkeditVMAddr := uint64(0x100000000) + textVMSize

	// Patch ADRP + ADD for rodata base pointer (X19)
	rodataVMAddr := uint64(0x100000000) + uint64(rodataSectionOff)
	adrpPC := uint64(0x100000000) + uint64(textSectionOff) // PC of first instruction
	pageOff := int(rodataVMAddr>>12) - int(adrpPC>>12)
	lowOff := uint32(rodataVMAddr & 0xFFF)
	g.code[0] = encAdrp(X19, pageOff)
	g.code[1] = encAddImm(1, X19, X19, lowOff, 0)

	// Build binary
	w := &machoWriter{buf: make([]byte, 0, int(textFileTotal)+machoPageSize)}

	// mach_header_64
	w.u32(MH_MAGIC_64)
	w.u32(CPU_TYPE_ARM64)
	w.u32(CPU_SUBTYPE_ALL)
	w.u32(MH_EXECUTE)
	w.u32(numCmdsActual)
	w.u32(cmdsSize)
	w.u32(MH_PIE | MH_DYLDLINK)
	w.u32(0) // reserved

	// LC_SEGMENT_64 __PAGEZERO
	w.u32(LC_SEGMENT_64)
	w.u32(72)
	w.strpad("__PAGEZERO", 16)
	w.u64(0)           // vmaddr
	w.u64(0x100000000) // vmsize
	w.u64(0)           // fileoff
	w.u64(0)           // filesize
	w.u32(0)           // maxprot
	w.u32(0)           // initprot
	w.u32(0)           // nsects
	w.u32(0)           // flags

	// LC_SEGMENT_64 __TEXT + 2 sections (__text, __cstring)
	w.u32(LC_SEGMENT_64)
	w.u32(232) // 72 + 80*2
	w.strpad("__TEXT", 16)
	w.u64(0x100000000) // vmaddr
	w.u64(textVMSize)  // vmsize
	w.u64(0)           // fileoff
	w.u64(textFileTotal)
	w.u32(VM_PROT_READ | VM_PROT_EXECUTE)
	w.u32(VM_PROT_READ | VM_PROT_EXECUTE)
	w.u32(2) // nsects
	w.u32(0) // flags

	// Section: __text
	w.strpad("__text", 16)
	w.strpad("__TEXT", 16)
	w.u64(0x100000000 + uint64(textSectionOff)) // addr
	w.u64(uint64(codeBytes))                    // size
	w.u32(uint32(textSectionOff))               // offset
	w.u32(2)                                    // align (2^2 = 4)
	w.u32(0)                                    // reloff
	w.u32(0)                                    // nreloc
	w.u32(S_REGULAR | S_ATTR_PURE_INSTRUCTIONS | S_ATTR_SOME_INSTRUCTIONS)
	w.u32(0) // reserved1
	w.u32(0) // reserved2
	w.u32(0) // reserved3

	// Section: __cstring (rodata)
	w.strpad("__cstring", 16)
	w.strpad("__TEXT", 16)
	w.u64(rodataVMAddr)                   // addr
	w.u64(uint64(rodataBytes))            // size
	w.u32(uint32(rodataSectionOff))       // offset
	w.u32(0)                              // align
	w.u32(0)                              // reloff
	w.u32(0)                              // nreloc
	w.u32(S_REGULAR)                      // flags (cstring)
	w.u32(0)                              // reserved1
	w.u32(0)                              // reserved2
	w.u32(0)                              // reserved3

	// LC_SEGMENT_64 __LINKEDIT
	w.u32(LC_SEGMENT_64)
	w.u32(72)
	w.strpad("__LINKEDIT", 16)
	w.u64(linkeditVMAddr)
	w.u64(uint64(machoPageSize))
	w.u64(textFileTotal)
	w.u64(0)
	w.u32(VM_PROT_READ)
	w.u32(VM_PROT_READ)
	w.u32(0)
	w.u32(0)

	// LC_MAIN
	w.u32(LC_MAIN)
	w.u32(24)
	w.u64(uint64(textSectionOff)) // entryoff
	w.u64(0)                      // stacksize

	// LC_LOAD_DYLINKER
	dylinkerPath := "/usr/lib/dyld"
	dylinkerCmdSize := uint32(alignUp(uint64(12+len(dylinkerPath)+1), 8))
	w.u32(LC_LOAD_DYLINKER)
	w.u32(dylinkerCmdSize)
	w.u32(12)
	w.strpad(dylinkerPath, int(dylinkerCmdSize)-12)

	// LC_SYMTAB
	w.u32(LC_SYMTAB)
	w.u32(24)
	w.u32(0) // symoff
	w.u32(0) // nsyms
	w.u32(0) // stroff
	w.u32(0) // strsize

	// LC_DYSYMTAB
	w.u32(LC_DYSYMTAB)
	w.u32(80)
	w.pad(80 - 8)

	// Pad to textSectionOff
	if pad := textSectionOff - w.pos(); pad > 0 {
		w.pad(pad)
	}
	if w.pos() != textSectionOff {
		return fmt.Errorf("header layout error: got %d bytes, expected %d", w.pos(), textSectionOff)
	}

	// Write code
	for _, instr := range g.code {
		w.u32(instr)
	}

	// Pad between code and rodata
	if rodataPad > 0 {
		w.pad(rodataPad)
	}

	// Write rodata
	w.bytes(g.rodata)

	// Pad to page boundary
	if padLen := int(textFileTotal) - w.pos(); padLen > 0 {
		w.pad(padLen)
	}

	// Write output
	var out io.Writer
	if outpath == "" || outpath == "-" {
		out = os.Stdout
	} else {
		f, err := os.OpenFile(outpath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
		if err != nil {
			return fmt.Errorf("creating output file: %w", err)
		}
		defer f.Close()
		out = f
	}

	if _, err := out.Write(w.buf); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}

	if outpath != "" && outpath != "-" {
		fmt.Fprintf(os.Stderr, "Wrote %d bytes to %s (%d ARM64 instructions, %d bytes rodata)\n",
			len(w.buf), outpath, len(g.code), len(g.rodata))
		fmt.Fprintf(os.Stderr, "Run: codesign --sign - %s && ./%s\n", outpath, outpath)
	}
	return nil
}
