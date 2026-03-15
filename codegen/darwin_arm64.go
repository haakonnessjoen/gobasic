package codegen

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"gobasic/parser"
)

const defaultHeapSize = 8192 // 8KB, era-appropriate

// GenerateDarwinARM64 compiles a BASIC program to a Mach-O ARM64 binary.
func GenerateDarwinARM64(program *parser.Program, outpath string, heapSize int) error {
	if heapSize <= 0 {
		heapSize = defaultHeapSize
	}
	g := &basicARM64Gen{
		code:     make([]uint32, 0, 512),
		rodata:   make([]byte, 0, 256),
		lineAddr: make(map[int]int),
		vars:     make(map[string]int),
		forTemps: make(map[string][2]int),
		heapSize: heapSize,
		defFns:   make(map[string]defFnInfo),
		arrays:   make(map[string]arrayInfo),
	}

	// First pass: collect string/float constants and variable names.
	g.collectConstants(program)

	// Second pass: generate code.
	// Prologue: ADRP+ADD for rodata (X19), ADRP+ADD for heap (X20), ADD for string area (X21)
	g.emit(0) // [0] placeholder ADRP X19
	g.emit(0) // [1] placeholder ADD  X19
	g.emit(0) // [2] placeholder ADRP X20
	g.emit(0) // [3] placeholder ADD  X20
	g.emit(0) // [4] placeholder ADD  X21, X20, #nextVar (string alloc bump pointer)

	// Initialize file table: fd=-1, mode=0, peek=-1 for each of 3 slots
	// We need to wait until X20 is loaded, which happens at runtime when ADRP/ADD are patched.
	// But since BSS is zero-initialized, fd=0 and peek=0 by default.
	// We need to set fd=-1 and peek=-1 for each slot.
	// Use X9 = -1 (0xFFFFFFFFFFFFFFFF)
	g.emit(encOrn(1, X9, XZR, XZR)) // MVN X9, XZR → X9 = -1
	for i := 0; i < 3; i++ {
		slotOff := g.fileTable + i*24
		g.emit(encStrUoff64(X9, X20, uint32(slotOff)))    // fd = -1
		// mode is at slotOff+8, leave as 0 (closed)
		g.emit(encStrUoff64(X9, X20, uint32(slotOff+16))) // peek = -1
	}

	// Emit default array initializations (undimensioned arrays get DIM(10) per dimension)
	for _, name := range g.defaultArrayInits {
		info := g.arrays[name]
		dimSize := 11 // indices 0..10 = 11 elements (OPTION BASE 0)
		if g.optionBase == 1 {
			dimSize = 10 // indices 1..10 = 10 elements (OPTION BASE 1)
		}
		g.emitDefaultArrayInit(info, dimSize)
	}

	// Initialize string high-water mark to current X21 (start of free string space)
	g.emit(encStrUoff64(X21, X20, uint32(g.strMark)))

	for _, line := range program.Lines {
		// Reset string allocator to high-water mark (reclaim temporaries from previous line)
		g.emit(encLdrUoff64(X21, X20, uint32(g.strMark)))
		g.lineAddr[line.Number] = g.pos()
		g.compileStatement(line.Statement, line.Number)
	}

	// Epilogue: exit(0)
	g.emit(encMovz(0, X0, 0, 0))  // mov w0, #0
	g.emit(encMovz(0, X16, 1, 0)) // mov w16, #1 (exit)
	g.emit(encSvc(0x80))           // svc #0x80

	// Emit the printnum subroutine (used by PRINT of numeric expressions)
	g.printnumAddr = g.pos()
	g.emitPrintnumSubroutine()

	// Emit heap overflow handler: write error to stderr, exit(1)
	g.oomAddr = g.pos()
	g.emitWriteStringToFd(2, "?Out of string space\n")
	g.emit(encMovz(0, X0, 1, 0))  // exit code 1
	g.emit(encMovz(0, X16, 1, 0)) // exit syscall
	g.emit(encSvc(0x80))

	// Emit readline subroutine
	g.readlineAddr = g.pos()
	g.emitReadlineSubroutine()

	// Emit atof subroutine
	g.atofAddr = g.pos()
	g.emitAtofSubroutine()

	// Emit pow subroutine
	g.powAddr = g.pos()
	g.emitPowSubroutine()

	// Emit math subroutines
	g.expAddr = g.pos()
	g.emitExpSubroutine()
	g.logAddr = g.pos()
	g.emitLogSubroutine()
	g.sinAddr = g.pos()
	g.emitSinSubroutine()
	g.cosAddr = g.pos()
	g.emitCosSubroutine()
	g.tanAddr = g.pos()
	g.emitTanSubroutine()
	g.atnAddr = g.pos()
	g.emitAtnSubroutine()
	g.rndAddr = g.pos()
	g.emitRndSubroutine()
	g.instrAddr = g.pos()
	g.emitInstrSubroutine()
	g.sprintnumAddr = g.pos()
	g.emitSprintnumSubroutine()
	g.printusingAddr = g.pos()
	g.emitPrintusingSubroutine()

	// Emit error dispatch subroutine
	g.errorDispatchAddr = g.pos()
	g.emitErrorDispatchSubroutine()

	// Emit readlineFile subroutine (reads a line from an arbitrary fd)
	g.readlineFileAddr = g.pos()
	g.emitReadlineFileSubroutine()

	// Emit printnumFile subroutine (prints a number to an arbitrary fd)
	g.printnumFileAddr = g.pos()
	g.emitPrintnumFileSubroutine()

	// Patch forward GOTOs
	for _, patch := range g.patches {
		target, ok := g.lineAddr[patch.targetLine]
		if !ok {
			return fmt.Errorf("line %d: GOTO target line %d not found", patch.sourceLine, patch.targetLine)
		}
		offset := target - patch.instrIdx
		g.code[patch.instrIdx] = encB(offset)
	}

	// Patch ON ERROR GOTO forward references
	for _, patch := range g.onErrorPatches {
		target, ok := g.lineAddr[patch.targetLine]
		if !ok {
			return fmt.Errorf("line %d: ON ERROR GOTO target line %d not found", patch.sourceLine, patch.targetLine)
		}
		byteOff := (target - patch.adrIdx) * 4
		g.code[patch.adrIdx] = encAdr(X9, byteOff)
	}

	return g.writeMachO(outpath)
}

type gotoPatch struct {
	instrIdx   int
	targetLine int
	sourceLine int
}

type onErrorPatch struct {
	adrIdx     int // instruction index of ADR placeholder
	targetLine int // target BASIC line number
	sourceLine int // source BASIC line number for error reporting
}

type stringRef struct {
	offset int
	length int
}

type dataEntry struct {
	isString bool
	strRef   stringRef // for strings
	numOff   int       // for numbers: rodata offset
	lineNum  int       // source line
}

type defFnInfo struct {
	params []string
	body   parser.Expression
}

type arrayInfo struct {
	heapOffset int  // offset of descriptor start in heap
	ndims      int  // number of dimensions
	isString   bool
	elemSize   int  // 8 for numeric, 16 for string
}

type basicARM64Gen struct {
	code     []uint32
	rodata   []byte
	strings  map[string]stringRef // dedup string literals
	floats   map[uint64]int       // float64 bit pattern → rodata offset
	lineAddr map[int]int          // BASIC line number → instruction index
	patches  []gotoPatch
	vars     map[string]int // variable name → byte offset in heap
	nextVar  int            // next available byte offset for variables
	heapSize int            // total heap size in bytes

	printnumAddr    int   // instruction index of printnum subroutine
	printCalls      []int // instruction indices of BL printnum placeholders
	readlineAddr    int   // instruction index of readline subroutine
	readlineCalls   []int
	atofAddr        int   // instruction index of atof subroutine
	atofCalls       []int
	powAddr         int   // instruction index of pow subroutine
	powCalls        []int
	sinAddr         int
	sinCalls        []int
	cosAddr         int
	cosCalls        []int
	tanAddr         int
	tanCalls        []int
	atnAddr         int
	atnCalls        []int
	expAddr         int
	expCalls        []int
	logAddr         int
	logCalls        []int
	oomAddr         int   // instruction index of out-of-memory handler
	oomPatches      []int // instruction indices of B.GT overflow placeholders
	rndAddr         int   // instruction index of rnd subroutine
	rndCalls        []int
	rndState        int   // heap offset of RND state (8 bytes)
	rndLastVal      int   // heap offset of RND last value (8 bytes)
	instrAddr       int   // instruction index of instr subroutine
	instrCalls      []int
	sprintnumAddr   int   // instruction index of sprintnum subroutine
	sprintnumCalls  []int

	strMark int // heap offset: string high-water mark for GC reset (8 bytes)

	forStack []forInfo // active FOR loops awaiting NEXT
	forTemps   map[string][2]int  // variable name → [endOff, stepOff] in heap
	whileStack []whileInfo        // active WHILE loops awaiting WEND

	// READ/DATA/RESTORE
	dataValues   []dataEntry // collected DATA values
	dataTableOff int         // rodata offset of data table
	dataPtr      int         // heap offset for READ index (8 bytes)

	// DEF FN
	defFns map[string]defFnInfo

	// PRINT USING
	printusingAddr  int
	printusingCalls []int

	// Error handling (ON ERROR GOTO, RESUME, ERROR, ERR/ERL)
	errorTarget    int // heap offset: instruction address of error handler (0=disabled)
	errCode        int // heap offset: ERR variable (error code)
	errLine        int // heap offset: ERL variable (error line number)
	resumeAddr     int // heap offset: address for RESUME (retry)
	resumeNextAddr int // heap offset: address for RESUME NEXT

	errorDispatchAddr  int   // instruction index of error dispatch subroutine
	errorDispatchCalls []int // instruction indices of BL error_dispatch placeholders

	onErrorPatches []onErrorPatch // forward-reference patches for ON ERROR GOTO

	// File I/O (OPEN, CLOSE, PRINT#, INPUT#, LINE INPUT#, EOF)
	fileTable          int   // heap offset: 3 slots * 24 bytes
	readlineFileAddr   int   // instruction index of readlineFile subroutine
	readlineFileCalls  []int // instruction indices of BL readlineFile placeholders
	printnumFileAddr   int   // instruction index of printnumFile subroutine
	printnumFileCalls  []int // instruction indices of BL printnumFile placeholders

	// DIM arrays
	arrays     map[string]arrayInfo
	optionBase int // 0 or 1

	// default array init code: emitted after prologue
	defaultArrayInits []string // array names that need default DIM init
}

type forInfo struct {
	variable  string
	varOff    int // heap offset of loop variable
	endOff    int // heap offset of end value
	stepOff   int // heap offset of step value
	checkAddr int // instruction index of loop condition check
	exitPatch int // instruction index of B.GT exit placeholder
}

type whileInfo struct {
	checkAddr int // instruction index of WHILE condition check
	exitPatch int // instruction index of B.EQ exit placeholder
}

func (g *basicARM64Gen) emit(instr uint32) {
	g.code = append(g.code, instr)
}

func (g *basicARM64Gen) pos() int {
	return len(g.code)
}

// --- Constant collection ---

func (g *basicARM64Gen) addString(s string) stringRef {
	if ref, ok := g.strings[s]; ok {
		return ref
	}
	ref := stringRef{offset: len(g.rodata), length: len(s)}
	g.rodata = append(g.rodata, []byte(s)...)
	g.strings[s] = ref
	return ref
}

// addFloat64 stores a float64 constant in rodata (8-byte aligned) and returns its offset.
func (g *basicARM64Gen) addFloat64(val float64) int {
	bits := math.Float64bits(val)
	if off, ok := g.floats[bits]; ok {
		return off
	}
	// Align to 8 bytes
	for len(g.rodata)%8 != 0 {
		g.rodata = append(g.rodata, 0)
	}
	off := len(g.rodata)
	b := make([]byte, 8)
	b[0] = byte(bits)
	b[1] = byte(bits >> 8)
	b[2] = byte(bits >> 16)
	b[3] = byte(bits >> 24)
	b[4] = byte(bits >> 32)
	b[5] = byte(bits >> 40)
	b[6] = byte(bits >> 48)
	b[7] = byte(bits >> 56)
	g.rodata = append(g.rodata, b...)
	g.floats[bits] = off
	return off
}

func (g *basicARM64Gen) allocVar(name string) int {
	if off, ok := g.vars[name]; ok {
		return off
	}
	off := g.nextVar
	g.vars[name] = off
	if isStringVar(name) {
		g.nextVar += 16 // ptr (8) + len (8)
	} else {
		g.nextVar += 8 // float64
	}
	return off
}

func isStringVar(name string) bool {
	return strings.HasSuffix(name, "$")
}

// isStringExpr returns true if the expression produces a string value at compile time.
func isStringExpr(expr parser.Expression) bool {
	switch e := expr.(type) {
	case *parser.StringLiteral:
		return true
	case *parser.VariableExpression:
		return isStringVar(e.Name)
	case *parser.BinaryExpression:
		if e.Operator == "+" {
			return isStringExpr(e.Left) || isStringExpr(e.Right)
		}
		return false
	case *parser.ArrayAccessExpression:
		return isStringVar(e.Name) || e.Name == "SPC" || e.Name == "TAB"
	default:
		return false
	}
}

// stringBuiltins that return strings
var stringBuiltins = map[string]bool{
	"MID$": true, "LEFT$": true, "RIGHT$": true,
	"CHR$": true, "STR$": true, "SPACE$": true, "STRING$": true,
}

// numericBuiltins that return numbers
var numericBuiltins = map[string]bool{
	"LEN": true, "ASC": true, "VAL": true, "INSTR": true,
	"SQR": true, "INT": true, "ABS": true, "SGN": true,
	"SIN": true, "COS": true, "TAN": true, "ATN": true,
	"EXP": true, "LOG": true, "RND": true, "EOF": true,
}

func (g *basicARM64Gen) collectConstants(program *parser.Program) {
	g.strings = make(map[string]stringRef)
	g.floats = make(map[uint64]int)
	g.addString("\n")
	g.addString("\t")
	g.addString("?Out of string space\n")
	g.addString("? ")
	g.addString("?Redo from start\n")
	g.addString("?? ")
	g.addString("?Unhandled error\n")
	g.addString("\033[2J\033[H")
	// Allocate heap space for string GC mark
	g.strMark = g.nextVar
	g.nextVar += 8
	// Allocate heap space for RND state
	g.rndState = g.nextVar
	g.nextVar += 8
	g.rndLastVal = g.nextVar
	g.nextVar += 8
	// Allocate heap space for DATA read pointer
	g.dataPtr = g.nextVar
	g.nextVar += 8
	// Allocate heap space for error handling
	g.errorTarget = g.nextVar
	g.nextVar += 8
	g.errCode = g.nextVar
	g.nextVar += 8
	g.errLine = g.nextVar
	g.nextVar += 8
	g.resumeAddr = g.nextVar
	g.nextVar += 8
	g.resumeNextAddr = g.nextVar
	g.nextVar += 8
	// Allocate heap space for file I/O table (3 slots * 24 bytes)
	// Per slot: fd(8) + mode(8) + peek_byte(8)
	g.fileTable = g.nextVar
	g.nextVar += 3 * 24

	for _, line := range program.Lines {
		g.collectFromStatement(line.Statement)
	}

	// Pass 1b: collect DATA values from all lines (DATA can appear anywhere)
	for _, line := range program.Lines {
		g.collectDataFromStatement(line.Statement, line.Number)
	}

	// Build DATA table in rodata: 16 bytes per entry
	// Byte 0-7: type tag (0=number as float64 bits, 1=string as float64 bits)
	// Byte 8-15: payload (float64 bits for numbers, packed offset<<32|length for strings)
	if len(g.dataValues) > 0 {
		// Align to 8 bytes
		for len(g.rodata)%8 != 0 {
			g.rodata = append(g.rodata, 0)
		}
		g.dataTableOff = len(g.rodata)
		for _, entry := range g.dataValues {
			var tag uint64
			var payload uint64
			if entry.isString {
				tag = 1
				payload = uint64(entry.strRef.offset)<<32 | uint64(entry.strRef.length)
			} else {
				tag = 0
				// Load the float64 bits from rodata at entry.numOff
				if entry.numOff+8 <= len(g.rodata) {
					payload = uint64(g.rodata[entry.numOff]) |
						uint64(g.rodata[entry.numOff+1])<<8 |
						uint64(g.rodata[entry.numOff+2])<<16 |
						uint64(g.rodata[entry.numOff+3])<<24 |
						uint64(g.rodata[entry.numOff+4])<<32 |
						uint64(g.rodata[entry.numOff+5])<<40 |
						uint64(g.rodata[entry.numOff+6])<<48 |
						uint64(g.rodata[entry.numOff+7])<<56
				}
			}
			// Write tag (8 bytes LE)
			for i := 0; i < 8; i++ {
				g.rodata = append(g.rodata, byte(tag>>(i*8)))
			}
			// Write payload (8 bytes LE)
			for i := 0; i < 8; i++ {
				g.rodata = append(g.rodata, byte(payload>>(i*8)))
			}
		}
	}
}

// collectDataFromStatement walks a statement tree and collects DATA values.
func (g *basicARM64Gen) collectDataFromStatement(stmt parser.Statement, lineNum int) {
	switch s := stmt.(type) {
	case *parser.DataStatement:
		for _, val := range s.Values {
			switch v := val.(type) {
			case *parser.StringLiteral:
				ref := g.addString(v.Value)
				g.dataValues = append(g.dataValues, dataEntry{isString: true, strRef: ref, lineNum: lineNum})
			case *parser.NumberLiteral:
				off := g.addFloat64(v.Value)
				g.dataValues = append(g.dataValues, dataEntry{isString: false, numOff: off, lineNum: lineNum})
			default:
				fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported DATA value type %T\n", lineNum, val)
				os.Exit(1)
			}
		}
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.collectDataFromStatement(sub, lineNum)
		}
	}
}

func (g *basicARM64Gen) collectFromStatement(stmt parser.Statement) {
	switch s := stmt.(type) {
	case *parser.PrintStatement:
		for _, item := range s.Items {
			if item.Expr != nil {
				g.collectFromExpr(item.Expr)
			}
		}
	case *parser.LetStatement:
		g.allocVar(s.Variable)
		g.collectFromExpr(s.Value)
	case *parser.IfStatement:
		g.collectFromExpr(s.Condition)
		g.collectFromStatement(s.Consequent)
		if s.Alternative != nil {
			g.collectFromStatement(s.Alternative)
		}
	case *parser.ForStatement:
		g.allocVar(s.Variable)
		endOff := g.nextVar
		g.nextVar += 8
		stepOff := g.nextVar
		g.nextVar += 8
		g.forTemps[s.Variable] = [2]int{endOff, stepOff}
		g.collectFromExpr(s.Start)
		g.collectFromExpr(s.End)
		if s.Step != nil {
			g.collectFromExpr(s.Step)
		} else {
			g.addFloat64(1.0)
		}
	case *parser.NextStatement:
		// nothing to collect
	case *parser.InputStatement:
		if s.Prompt != "" {
			g.addString(s.Prompt)
		}
		for _, v := range s.Variables {
			g.allocVar(v)
		}
	case *parser.LineInputStatement:
		if s.Prompt != "" {
			g.addString(s.Prompt)
		}
		g.allocVar(s.Variable)
	case *parser.RandomizeStatement:
		if s.Seed != nil {
			g.collectFromExpr(s.Seed)
		}
	case *parser.WhileStatement:
		g.collectFromExpr(s.Condition)
	case *parser.WendStatement:
		// nothing to collect
	case *parser.OnGotoStatement:
		g.collectFromExpr(s.Expr)
	case *parser.OnGosubStatement:
		g.collectFromExpr(s.Expr)
	case *parser.ReadStatement:
		for _, target := range s.Targets {
			if target.Indices != nil {
				g.ensureArray(target.Name, len(target.Indices))
			} else {
				g.allocVar(target.Name)
			}
			for _, idx := range target.Indices {
				g.collectFromExpr(idx)
			}
		}
	case *parser.DataStatement:
		// DATA values are collected separately in collectDataFromStatement
	case *parser.RestoreStatement:
		// nothing to collect
	case *parser.DefFnStatement:
		g.defFns[s.Name] = defFnInfo{params: s.Params, body: s.Body}
		for _, param := range s.Params {
			g.allocVar(param)
		}
		g.collectFromExpr(s.Body)
	case *parser.PrintUsingStatement:
		g.collectFromExpr(s.Format)
		for _, item := range s.Items {
			g.collectFromExpr(item)
		}
	case *parser.DimStatement:
		for _, arr := range s.Arrays {
			ndims := len(arr.Dimensions)
			isStr := isStringVar(arr.Name)
			elemSz := 8
			if isStr {
				elemSz = 16
			}
			heapOff := g.nextVar
			g.nextVar += 8 * (ndims + 1) // dim sizes + element base pointer
			g.arrays[arr.Name] = arrayInfo{heapOffset: heapOff, ndims: ndims, isString: isStr, elemSize: elemSz}
			for _, dim := range arr.Dimensions {
				g.collectFromExpr(dim)
			}
		}
	case *parser.ArrayAssignStatement:
		g.ensureArray(s.Name, len(s.Indices))
		for _, idx := range s.Indices {
			g.collectFromExpr(idx)
		}
		g.collectFromExpr(s.Value)
	case *parser.OptionBaseStatement:
		g.optionBase = s.Base
	case *parser.OnErrorGotoStatement:
		// nothing to collect
	case *parser.ErrorStatement:
		g.collectFromExpr(s.Code)
	case *parser.ResumeStatement:
		// nothing to collect
	case *parser.OpenStatement:
		g.collectFromExpr(s.Filename)
		g.collectFromExpr(s.FileNum)
	case *parser.CloseStatement:
		for _, fn := range s.FileNums {
			g.collectFromExpr(fn)
		}
	case *parser.PrintFileStatement:
		g.collectFromExpr(s.FileNum)
		for _, item := range s.Items {
			if item.Expr != nil {
				g.collectFromExpr(item.Expr)
			}
		}
	case *parser.InputFileStatement:
		g.collectFromExpr(s.FileNum)
		for _, v := range s.Variables {
			g.allocVar(v)
		}
	case *parser.LineInputFileStatement:
		g.collectFromExpr(s.FileNum)
		g.allocVar(s.Variable)
	case *parser.SwapStatement:
		g.allocVar(s.Var1)
		g.allocVar(s.Var2)
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.collectFromStatement(sub)
		}
	}
}

// ensureArray registers a default array (indices 0..10) if not already known.
func (g *basicARM64Gen) ensureArray(name string, ndims int) {
	if _, ok := g.arrays[name]; ok {
		return
	}
	isStr := isStringVar(name)
	elemSz := 8
	if isStr {
		elemSz = 16
	}
	heapOff := g.nextVar
	g.nextVar += 8 * (ndims + 1)
	g.arrays[name] = arrayInfo{heapOffset: heapOff, ndims: ndims, isString: isStr, elemSize: elemSz}
	g.defaultArrayInits = append(g.defaultArrayInits, name)
}

func (g *basicARM64Gen) collectFromExpr(expr parser.Expression) {
	switch e := expr.(type) {
	case *parser.NumberLiteral:
		g.addFloat64(e.Value)
	case *parser.StringLiteral:
		g.addString(e.Value)
	case *parser.VariableExpression:
		if e.Name != "ERR" && e.Name != "ERL" {
			g.allocVar(e.Name)
		}
	case *parser.BinaryExpression:
		g.collectFromExpr(e.Left)
		g.collectFromExpr(e.Right)
	case *parser.UnaryExpression:
		g.collectFromExpr(e.Operand)
	case *parser.ArrayAccessExpression:
		// If not a builtin or DEF FN, treat as array access
		if !stringBuiltins[e.Name] && !numericBuiltins[e.Name] &&
			!strings.HasPrefix(e.Name, "FN") &&
			e.Name != "SPC" && e.Name != "TAB" {
			g.ensureArray(e.Name, len(e.Indices))
		}
		for _, idx := range e.Indices {
			g.collectFromExpr(idx)
		}
	}
}

// --- Statement compilation ---

func (g *basicARM64Gen) compileStatement(stmt parser.Statement, lineNum int) {
	switch s := stmt.(type) {
	case *parser.PrintStatement:
		g.compilePrint(s, lineNum)
	case *parser.GotoStatement:
		g.compileGoto(s, lineNum)
	case *parser.LetStatement:
		g.compileLet(s, lineNum)
	case *parser.IfStatement:
		g.compileIf(s, lineNum)
	case *parser.ForStatement:
		g.compileFor(s, lineNum)
	case *parser.NextStatement:
		g.compileNext(s, lineNum)
	case *parser.InputStatement:
		g.compileInput(s, lineNum)
	case *parser.LineInputStatement:
		g.compileLineInput(s, lineNum)
	case *parser.GosubStatement:
		g.compileGosub(s, lineNum)
	case *parser.ReturnStatement:
		g.compileReturn(lineNum)
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.compileStatement(sub, lineNum)
		}
	case *parser.EndStatement:
		g.emit(encMovz(0, X0, 0, 0))
		g.emit(encMovz(0, X16, 1, 0))
		g.emit(encSvc(0x80))
	case *parser.RemStatement:
		// no-op
	case *parser.ClsStatement:
		g.emitWriteString("\033[2J\033[H")
	case *parser.StopStatement:
		g.emit(encMovz(0, X0, 0, 0))
		g.emit(encMovz(0, X16, 1, 0))
		g.emit(encSvc(0x80))
	case *parser.RandomizeStatement:
		if s.Seed != nil {
			g.compileExpr(s.Seed, lineNum)
			g.emit(encFcvtzs(X9, D0))
		} else {
			emitMovImm(&g.code, 1, X9, 4357) // default seed
		}
		g.emit(encStrUoff64(X9, X20, uint32(g.rndState)))
	case *parser.WhileStatement:
		checkAddr := g.pos()
		g.compileExpr(s.Condition, lineNum)
		g.emit(encFcmpZero(D0))
		exitPatch := g.pos()
		g.emit(0) // B.EQ placeholder — exit loop when condition is false (zero)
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
	case *parser.OnGotoStatement:
		g.compileOnGoto(s, lineNum)
	case *parser.OnGosubStatement:
		g.compileOnGosub(s, lineNum)
	case *parser.DataStatement:
		// no-op — DATA is collected in pass 1
	case *parser.ReadStatement:
		g.compileRead(s, lineNum)
	case *parser.RestoreStatement:
		g.compileRestore(s, lineNum)
	case *parser.DefFnStatement:
		// no-op — DEF FN is recorded in pass 1
	case *parser.PrintUsingStatement:
		g.compilePrintUsing(s, lineNum)
	case *parser.DimStatement:
		g.compileDim(s, lineNum)
	case *parser.ArrayAssignStatement:
		g.compileArrayAssign(s, lineNum)
	case *parser.OptionBaseStatement:
		// no-op — processed in pass 1
	case *parser.OnErrorGotoStatement:
		g.compileOnErrorGoto(s, lineNum)
	case *parser.ErrorStatement:
		g.compileError(s, lineNum)
	case *parser.ResumeStatement:
		g.compileResume(s, lineNum)
	case *parser.OpenStatement:
		g.compileOpen(s, lineNum)
	case *parser.CloseStatement:
		g.compileClose(s, lineNum)
	case *parser.PrintFileStatement:
		g.compilePrintFile(s, lineNum)
	case *parser.LineInputFileStatement:
		g.compileLineInputFile(s, lineNum)
	case *parser.InputFileStatement:
		g.compileInputFile(s, lineNum)
	case *parser.SwapStatement:
		g.compileSwap(s, lineNum)
	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported statement type %T\n", lineNum, stmt)
		os.Exit(1)
	}
}

// --- LET ---

func (g *basicARM64Gen) compileLet(s *parser.LetStatement, lineNum int) {
	off := g.vars[s.Variable]
	if isStringVar(s.Variable) {
		g.compileStringExpr(s.Value, lineNum) // result in X9=ptr, X10=len
		g.emit(encStrUoff64(X9, X20, uint32(off)))
		g.emit(encStrUoff64(X10, X20, uint32(off+8)))
		g.emitUpdateStrMark()
	} else {
		g.compileExpr(s.Value, lineNum) // result in D0
		g.emit(encStrFpUoff(D0, X20, uint32(off)))
	}
}

// emitUpdateStrMark saves X21 (current string allocator position) to strMark
// so it won't be reclaimed by the per-line GC reset.
func (g *basicARM64Gen) emitUpdateStrMark() {
	g.emit(encStrUoff64(X21, X20, uint32(g.strMark)))
}

// --- SWAP ---

func (g *basicARM64Gen) compileSwap(s *parser.SwapStatement, lineNum int) {
	off1 := g.vars[s.Var1]
	off2 := g.vars[s.Var2]
	if isStringVar(s.Var1) {
		// Load var1 ptr+len into X9, X10
		g.emit(encLdrUoff64(X9, X20, uint32(off1)))
		g.emit(encLdrUoff64(X10, X20, uint32(off1+8)))
		// Load var2 ptr+len into X11, X12
		g.emit(encLdrUoff64(X11, X20, uint32(off2)))
		g.emit(encLdrUoff64(X12, X20, uint32(off2+8)))
		// Store var2 values into var1
		g.emit(encStrUoff64(X11, X20, uint32(off1)))
		g.emit(encStrUoff64(X12, X20, uint32(off1+8)))
		// Store var1 values into var2
		g.emit(encStrUoff64(X9, X20, uint32(off2)))
		g.emit(encStrUoff64(X10, X20, uint32(off2+8)))
	} else {
		// Load var1 into D0, var2 into D1
		g.emit(encLdrFpUoff(D0, X20, uint32(off1)))
		g.emit(encLdrFpUoff(D1, X20, uint32(off2)))
		// Store swapped
		g.emit(encStrFpUoff(D1, X20, uint32(off1)))
		g.emit(encStrFpUoff(D0, X20, uint32(off2)))
	}
}

// --- DIM ---

// emitDefaultArrayInit emits code to initialize a default (undimensioned) array.
// It stores a fixed dimension size and allocates element storage.
func (g *basicARM64Gen) emitDefaultArrayInit(info arrayInfo, dimSize int) {
	descOff := info.heapOffset

	// Store dimension sizes (all same fixed value)
	emitMovImm(&g.code, 1, X9, uint64(dimSize))
	for i := 0; i < info.ndims; i++ {
		g.emit(encStrUoff64(X9, X20, uint32(descOff+8*i)))
	}

	// Compute total elements: dimSize^ndims
	totalElems := 1
	for i := 0; i < info.ndims; i++ {
		totalElems *= dimSize
	}
	totalBytes := totalElems * info.elemSize

	// Heap check
	emitMovImm(&g.code, 1, X9, uint64(totalBytes))
	g.emitHeapCheck(X9)

	// Store element base pointer = X21
	g.emit(encStrUoff64(X21, X20, uint32(descOff+8*info.ndims)))

	// Bump X21 by total bytes
	emitMovImm(&g.code, 1, X9, uint64(totalBytes))
	g.emit(encAddReg(1, X21, X21, X9))

	// Update string GC mark so default array allocations aren't reclaimed
	g.emitUpdateStrMark()

	// Zero-initialize: we rely on BSS being zero-initialized by the OS
	// Actually, BSS is zero, but bump-allocated space might not be.
	// For default arrays at startup, X21 points into BSS which IS zero.
	// So no explicit zeroing needed for default arrays emitted at startup.
}

func (g *basicARM64Gen) compileDim(s *parser.DimStatement, lineNum int) {
	for _, arr := range s.Arrays {
		info := g.arrays[arr.Name]
		descOff := info.heapOffset

		// Evaluate each dimension and store in descriptor
		for i, dimExpr := range arr.Dimensions {
			g.compileExpr(dimExpr, lineNum) // -> D0
			g.emit(encFcvtzs(X9, D0))
			// dim_size = evaluated_value + 1 (DIM A(5) means indices 0..5 = 6 elements)
			g.emit(encAddImm(1, X9, X9, 1, 0))
			if g.optionBase == 1 {
				// With BASE 1: DIM A(N) means indices 1..N = N elements, undo the +1
				g.emit(encSubImm(1, X9, X9, 1, 0))
			}
			g.emit(encStrUoff64(X9, X20, uint32(descOff+8*i)))
		}

		// Compute total elements: product of all dimension sizes
		g.emit(encLdrUoff64(X9, X20, uint32(descOff))) // X9 = dim1_size
		for i := 1; i < info.ndims; i++ {
			g.emit(encLdrUoff64(X10, X20, uint32(descOff+8*i)))
			// MUL via MADD: X9 = X9 * X10 + XZR
			g.emit(encMadd(1, X9, X9, X10, XZR))
		}

		// Total bytes = total_elements * elem_size
		if info.elemSize == 16 {
			g.emit(encLsl(1, X9, X9, 4)) // * 16
		} else {
			g.emit(encLsl(1, X9, X9, 3)) // * 8
		}

		// Heap check
		g.emitHeapCheck(X9)

		// Store element base pointer = X21
		g.emit(encStrUoff64(X21, X20, uint32(descOff+8*info.ndims)))

		// Save total bytes to stack so we can use it for zeroing
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrUoff64(X9, SP, 0))

		// Bump X21 by total bytes
		g.emit(encAddReg(1, X21, X21, X9))

		// Update string GC mark so DIM allocations aren't reclaimed
		g.emitUpdateStrMark()

		// Zero-initialize: store 0 for all bytes
		// Use X10 as counter, X11 as base
		g.emit(encLdrUoff64(X11, X20, uint32(descOff+8*info.ndims))) // element base
		g.emit(encLdrUoff64(X9, SP, 0))                              // restore total bytes
		g.emit(encAddImm(1, SP, SP, 16, 0))                          // pop stack
		g.emit(encMovz(1, X10, 0, 0))                                // counter = 0
		zeroLoop := g.pos()
		g.emit(encCmpReg(1, X10, X9))
		zeroDone := g.pos()
		g.emit(0) // B.GE done placeholder
		g.emit(encStrbReg(XZR, X11, X10))
		g.emit(encAddImm(1, X10, X10, 1, 0))
		g.emit(encB(zeroLoop - g.pos()))
		g.code[zeroDone] = encBcond(COND_GE, g.pos()-zeroDone)
	}
}

// --- Array Access ---

// compileArrayElementAddr computes the address of an array element into X11.
// Uses Horner's method for multi-dimensional indexing.
// Clobbers: X9, X10, X11, D0, and uses stack for saves.
func (g *basicARM64Gen) compileArrayElementAddr(name string, indices []parser.Expression, info arrayInfo, lineNum int) {
	descOff := info.heapOffset

	// Evaluate first index
	g.compileExpr(indices[0], lineNum)
	g.emit(encFcvtzs(X9, D0)) // X9 = index[0]
	if g.optionBase == 1 {
		g.emit(encSubImm(1, X9, X9, 1, 0)) // adjust for base 1
	}

	// Horner's method for remaining dimensions
	for i := 1; i < info.ndims; i++ {
		// Save current accumulated offset to stack
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrUoff64(X9, SP, 0))

		// Evaluate next index
		g.compileExpr(indices[i], lineNum)
		g.emit(encFcvtzs(X10, D0)) // X10 = index[i]
		if g.optionBase == 1 {
			g.emit(encSubImm(1, X10, X10, 1, 0))
		}

		// Restore accumulated offset
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encAddImm(1, SP, SP, 16, 0))

		// X9 = X9 * dim_size[i] + X10
		g.emit(encLdrUoff64(X11, X20, uint32(descOff+8*i))) // dim_size[i]
		g.emit(encMadd(1, X9, X9, X11, X10))                // X9 = X9*X11 + X10
	}

	// X9 = linear index. Multiply by element size.
	if info.elemSize == 16 {
		g.emit(encLsl(1, X9, X9, 4))
	} else {
		g.emit(encLsl(1, X9, X9, 3))
	}

	// Load element base pointer
	g.emit(encLdrUoff64(X11, X20, uint32(descOff+8*info.ndims)))

	// X11 = element address
	g.emit(encAddReg(1, X11, X11, X9))
}

// compileArrayAccess loads a numeric array element into D0.
func (g *basicARM64Gen) compileArrayAccess(e *parser.ArrayAccessExpression, info arrayInfo, lineNum int) {
	g.compileArrayElementAddr(e.Name, e.Indices, info, lineNum)
	// Load value from [X11]
	g.emit(encLdrFpUoff(D0, X11, 0))
}

// compileArrayAccessString loads a string array element into X9=ptr, X10=len.
func (g *basicARM64Gen) compileArrayAccessString(e *parser.ArrayAccessExpression, info arrayInfo, lineNum int) {
	g.compileArrayElementAddr(e.Name, e.Indices, info, lineNum)
	// Load ptr/len from [X11]
	g.emit(encLdrUoff64(X9, X11, 0))  // ptr
	g.emit(encLdrUoff64(X10, X11, 8)) // len
}

// --- Array Assignment ---

func (g *basicARM64Gen) compileArrayAssign(s *parser.ArrayAssignStatement, lineNum int) {
	info, ok := g.arrays[s.Name]
	if !ok {
		fmt.Fprintf(os.Stderr, "codegen: line %d: unknown array %s\n", lineNum, s.Name)
		os.Exit(1)
	}

	if info.isString {
		// For string arrays: evaluate value first, save to stack, compute address, store
		g.compileStringExpr(s.Value, lineNum) // X9=ptr, X10=len
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrUoff64(X9, SP, 0))
		g.emit(encStrUoff64(X10, SP, 8))

		g.compileArrayElementAddr(s.Name, s.Indices, info, lineNum)

		// Pop string value
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encLdrUoff64(X10, SP, 8))
		g.emit(encAddImm(1, SP, SP, 16, 0))

		// Store to element
		g.emit(encStrUoff64(X9, X11, 0))
		g.emit(encStrUoff64(X10, X11, 8))
		g.emitUpdateStrMark()
	} else {
		// For numeric arrays: evaluate value first, save to stack, compute address, store
		g.compileExpr(s.Value, lineNum) // D0
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrFpUoff(D0, SP, 0))

		g.compileArrayElementAddr(s.Name, s.Indices, info, lineNum)

		// Pop value
		g.emit(encLdrFpUoff(D0, SP, 0))
		g.emit(encAddImm(1, SP, SP, 16, 0))

		// Store to element
		g.emit(encStrFpUoff(D0, X11, 0))
	}
}

// --- IF..THEN..ELSE ---

func (g *basicARM64Gen) compileIf(s *parser.IfStatement, lineNum int) {
	g.compileExpr(s.Condition, lineNum)
	// D0 holds condition result (0.0 = false, nonzero = true)
	g.emit(encFcmpZero(D0))

	if s.Alternative != nil {
		// B.EQ else_block
		elseJump := g.pos()
		g.emit(0) // placeholder
		g.compileStatement(s.Consequent, lineNum)
		// B end (skip else)
		endJump := g.pos()
		g.emit(0) // placeholder
		// else_block:
		elseAddr := g.pos()
		g.code[elseJump] = encBcond(COND_EQ, elseAddr-elseJump)
		g.compileStatement(s.Alternative, lineNum)
		// end:
		endAddr := g.pos()
		g.code[endJump] = encB(endAddr - endJump)
	} else {
		// B.EQ end
		endJump := g.pos()
		g.emit(0) // placeholder
		g.compileStatement(s.Consequent, lineNum)
		endAddr := g.pos()
		g.code[endJump] = encBcond(COND_EQ, endAddr-endJump)
	}
}

// --- FOR..NEXT ---

func (g *basicARM64Gen) compileFor(s *parser.ForStatement, lineNum int) {
	varOff := g.vars[s.Variable]
	temps := g.forTemps[s.Variable]
	endOff, stepOff := temps[0], temps[1]

	// Initialize loop variable
	g.compileExpr(s.Start, lineNum)
	g.emit(encStrFpUoff(D0, X20, uint32(varOff)))

	// Store end value
	g.compileExpr(s.End, lineNum)
	g.emit(encStrFpUoff(D0, X20, uint32(endOff)))

	// Store step value (default 1.0)
	if s.Step != nil {
		g.compileExpr(s.Step, lineNum)
	} else {
		oneOff := g.floats[math.Float64bits(1.0)]
		g.emit(encLdrFpUoff(D0, X19, uint32(oneOff)))
	}
	g.emit(encStrFpUoff(D0, X20, uint32(stepOff)))

	// Loop condition check: exit when (var - end) * step > 0
	checkAddr := g.pos()
	g.emit(encLdrFpUoff(D0, X20, uint32(varOff)))
	g.emit(encLdrFpUoff(D1, X20, uint32(endOff)))
	g.emit(encLdrFpUoff(D2, X20, uint32(stepOff)))
	g.emit(encFsub(D3, D0, D1))  // D3 = var - end
	g.emit(encFmul(D3, D3, D2))  // D3 = (var - end) * step
	g.emit(encFcmpZero(D3))       // compare with 0
	exitPatch := g.pos()
	g.emit(0) // placeholder B.GT exit

	g.forStack = append(g.forStack, forInfo{
		variable:  s.Variable,
		varOff:    varOff,
		endOff:    endOff,
		stepOff:   stepOff,
		checkAddr: checkAddr,
		exitPatch: exitPatch,
	})
}

func (g *basicARM64Gen) compileNext(s *parser.NextStatement, lineNum int) {
	if len(g.forStack) == 0 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: NEXT without FOR\n", lineNum)
		os.Exit(1)
	}

	info := g.forStack[len(g.forStack)-1]
	if s.Variable != "" && info.variable != s.Variable {
		fmt.Fprintf(os.Stderr, "codegen: line %d: NEXT %s doesn't match FOR %s\n", lineNum, s.Variable, info.variable)
		os.Exit(1)
	}
	g.forStack = g.forStack[:len(g.forStack)-1]

	// Increment: var += step
	g.emit(encLdrFpUoff(D0, X20, uint32(info.varOff)))
	g.emit(encLdrFpUoff(D2, X20, uint32(info.stepOff)))
	g.emit(encFadd(D0, D0, D2))
	g.emit(encStrFpUoff(D0, X20, uint32(info.varOff)))

	// Branch back to loop condition check
	g.emit(encB(info.checkAddr - g.pos()))

	// Patch FOR's exit branch to here
	g.code[info.exitPatch] = encBcond(COND_GT, g.pos()-info.exitPatch)
}

// --- PRINT ---

func (g *basicARM64Gen) compilePrint(s *parser.PrintStatement, lineNum int) {
	trailingNewline := true
	for _, item := range s.Items {
		if item.Expr != nil {
			if sl, ok := item.Expr.(*parser.StringLiteral); ok {
				// Fast path: string literal directly from rodata
				g.emitWriteString(sl.Value)
			} else if isStringExpr(item.Expr) {
				// String expression: evaluate to (X9, X10), write syscall
				g.compileStringExpr(item.Expr, lineNum)
				g.emitWriteStringRegs()
			} else {
				// Numeric expression: evaluate to D0, call printnum subroutine
				g.compileExpr(item.Expr, lineNum)
				g.emit(0) // BL printnum placeholder
				g.printCalls = append(g.printCalls, g.pos()-1)
			}
		}
		if item.Separator == ";" {
			trailingNewline = false
		} else if item.Separator == "," {
			g.emitWriteString("\t")
			trailingNewline = false
		} else {
			trailingNewline = true
		}
	}
	if trailingNewline {
		g.emitWriteString("\n")
	}
}

// emitHeapCheck checks that X21 + sizeReg would not exceed the heap.
// Must be called BEFORE bumping X21. Uses X0, X1 as scratch (caller-saved).
func (g *basicARM64Gen) emitHeapCheck(sizeReg int) {
	g.emit(encAddReg(1, X0, X21, sizeReg))             // X0 = X21 + needed
	g.emit(encSubReg(1, X0, X0, X20))                  // X0 = offset from heap base
	emitMovImm(&g.code, 1, X1, uint64(g.heapSize))     // X1 = heap limit
	g.emit(encCmpReg(1, X0, X1))                        // compare
	g.oomPatches = append(g.oomPatches, g.pos())
	g.emit(0) // placeholder B.GT oom_handler
}

// --- GOTO ---

func (g *basicARM64Gen) compileGoto(s *parser.GotoStatement, lineNum int) {
	if target, ok := g.lineAddr[s.Target]; ok {
		g.emit(encB(target - g.pos()))
		return
	}
	g.patches = append(g.patches, gotoPatch{g.pos(), s.Target, lineNum})
	g.emit(0)
}

// --- GOSUB / RETURN ---
// Uses the hardware stack to push/pop return addresses.
// GOSUB: ADR X0, .returnPoint; push X0; B target
// RETURN: pop X0; BR X0

func (g *basicARM64Gen) compileGosub(s *parser.GosubStatement, lineNum int) {
	// ADR X0, <return point> — the instruction after the B
	// ADR offset = 3 instructions ahead (ADR, SUB SP, STR, B) → but we need
	// the actual byte offset at runtime. We'll patch the ADR after emitting the B.
	adrIdx := g.pos()
	g.emit(0) // placeholder ADR X0, <return point>
	g.emit(encSubImm(1, SP, SP, 16, 0))  // push frame
	g.emit(encStrUoff64(X0, SP, 0))       // store return address

	// Branch to target (same as GOTO — may be forward)
	if target, ok := g.lineAddr[s.Target]; ok {
		g.emit(encB(target - g.pos()))
	} else {
		g.patches = append(g.patches, gotoPatch{g.pos(), s.Target, lineNum})
		g.emit(0)
	}

	// .returnPoint: this is where RETURN jumps back to.
	// Patch the ADR to point here. ADR uses byte offset from its own PC.
	returnPoint := g.pos()
	adrByteOff := (returnPoint - adrIdx) * 4 // convert instruction offset to bytes
	g.code[adrIdx] = encAdr(X0, adrByteOff)
}

func (g *basicARM64Gen) compileReturn(lineNum int) {
	g.emit(encLdrUoff64(X0, SP, 0))      // pop return address
	g.emit(encAddImm(1, SP, SP, 16, 0))  // restore stack
	g.emit(encBr(X0))                      // branch to return address
}

// --- ON GOTO ---

func (g *basicARM64Gen) compileOnGoto(s *parser.OnGotoStatement, lineNum int) {
	g.compileExpr(s.Expr, lineNum)
	g.emit(encFcvtzs(X9, D0))
	// Save X9 to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))

	for i, target := range s.Targets {
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encCmpImm(1, X9, uint32(i+1)))
		skipIdx := g.pos()
		g.emit(0) // B.NE .skip
		// Unconditional B to target line
		if addr, ok := g.lineAddr[target]; ok {
			g.emit(encB(addr - g.pos()))
		} else {
			g.patches = append(g.patches, gotoPatch{g.pos(), target, lineNum})
			g.emit(0)
		}
		g.code[skipIdx] = encBcond(COND_NE, g.pos()-skipIdx)
	}
	// Pop stack (fall-through — index out of range)
	g.emit(encAddImm(1, SP, SP, 16, 0))
}

// --- ON GOSUB ---

func (g *basicARM64Gen) compileOnGosub(s *parser.OnGosubStatement, lineNum int) {
	g.compileExpr(s.Expr, lineNum)
	g.emit(encFcvtzs(X9, D0))

	// Push GOSUB return frame
	adrIdx := g.pos()
	g.emit(0) // ADR X0, return_point (placeholder)
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X0, SP, 0))

	// Save index above the return frame
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))

	for i, target := range s.Targets {
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encCmpImm(1, X9, uint32(i+1)))
		skipIdx := g.pos()
		g.emit(0) // B.NE .skip
		// Pop index slot before branching — RETURN expects only the return frame
		g.emit(encAddImm(1, SP, SP, 16, 0))
		if addr, ok := g.lineAddr[target]; ok {
			g.emit(encB(addr - g.pos()))
		} else {
			g.patches = append(g.patches, gotoPatch{g.pos(), target, lineNum})
			g.emit(0)
		}
		g.code[skipIdx] = encBcond(COND_NE, g.pos()-skipIdx)
	}

	// Pop index slot (fall-through, no GOSUB taken)
	g.emit(encAddImm(1, SP, SP, 16, 0))
	// Pop return frame (fall-through, no GOSUB taken)
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// return_point: patch ADR
	returnPoint := g.pos()
	adrByteOff := (returnPoint - adrIdx) * 4
	g.code[adrIdx] = encAdr(X0, adrByteOff)
}

// --- READ / RESTORE ---

func (g *basicARM64Gen) compileRead(s *parser.ReadStatement, lineNum int) {
	// Pre-add error strings
	g.addString("?Out of DATA")
	g.addString(" in ")
	g.addString("\r\n")

	for _, target := range s.Targets {
		// Load current data pointer index from heap
		g.emit(encLdrUoff64(X9, X20, uint32(g.dataPtr))) // X9 = current index

		// Bounds check: if index >= len(dataValues), error
		dataCount := len(g.dataValues)
		emitMovImm(&g.code, 1, X10, uint64(dataCount))
		g.emit(encCmpReg(1, X9, X10))
		errorBranch := g.pos()
		g.emit(0) // B.GE .error

		// Compute rodata address: table_base + index * 16
		g.emit(encLsl(1, X11, X9, 4)) // X11 = index * 16
		if g.dataTableOff <= 0xFFF {
			g.emit(encAddImm(1, X12, X19, uint32(g.dataTableOff), 0)) // X12 = table base
		} else {
			emitMovImm(&g.code, 1, X12, uint64(g.dataTableOff))
			g.emit(encAddReg(1, X12, X19, X12))
		}
		g.emit(encAddReg(1, X12, X12, X11)) // X12 = entry address

		// Load type tag and payload
		g.emit(encLdrUoff64(X13, X12, 0)) // X13 = type tag (0=num, 1=str)
		g.emit(encLdrUoff64(X14, X12, 8)) // X14 = payload

		if isStringVar(target.Name) {
			// String: unpack offset (upper 32) and length (lower 32) from payload
			g.emit(encLsr(1, X11, X14, 32))                          // X11 = rodata offset
			g.emit(encMovz(0, X15, 0xFFFF, 0))                       // mask lower 32 bits
			g.emit(encMovk(0, X15, 0xFFFF, 1))                       // X15 = 0xFFFFFFFF
			g.emit(encAndReg(1, X10, X14, X15))                      // X10 = length
			g.emit(encAddReg(1, X9, X19, X11))                       // X9 = ptr (rodata base + offset)
			if target.Indices != nil {
				// Array element: save value, compute address, store
				g.emit(encSubImm(1, SP, SP, 16, 0))
				g.emit(encStrUoff64(X9, SP, 0))
				g.emit(encStrUoff64(X10, SP, 8))
				info := g.arrays[target.Name]
				g.compileArrayElementAddr(target.Name, target.Indices, info, lineNum)
				g.emit(encLdrUoff64(X9, SP, 0))
				g.emit(encLdrUoff64(X10, SP, 8))
				g.emit(encAddImm(1, SP, SP, 16, 0))
				g.emit(encStrUoff64(X9, X11, 0))
				g.emit(encStrUoff64(X10, X11, 8))
			} else {
				// Simple variable
				off := g.vars[target.Name]
				g.emit(encStrUoff64(X9, X20, uint32(off)))
				g.emit(encStrUoff64(X10, X20, uint32(off+8)))
			}
		} else {
			// Numeric: payload is float64 bits, reinterpret
			g.emit(encFmovFromGen(D0, X14)) // D0 = value
			if target.Indices != nil {
				// Array element: save value, compute address, store
				g.emit(encSubImm(1, SP, SP, 16, 0))
				g.emit(encStrFpUoff(D0, SP, 0))
				info := g.arrays[target.Name]
				g.compileArrayElementAddr(target.Name, target.Indices, info, lineNum)
				g.emit(encLdrFpUoff(D0, SP, 0))
				g.emit(encAddImm(1, SP, SP, 16, 0))
				g.emit(encStrFpUoff(D0, X11, 0))
			} else {
				// Simple variable
				off := g.vars[target.Name]
				g.emit(encStrFpUoff(D0, X20, uint32(off)))
			}
		}

		// Increment data pointer and store back
		g.emit(encLdrUoff64(X9, X20, uint32(g.dataPtr)))
		g.emit(encAddImm(1, X9, X9, 1, 0))
		g.emit(encStrUoff64(X9, X20, uint32(g.dataPtr)))

		// Skip past error handler
		skipBranch := g.pos()
		g.emit(0) // B .skip

		// .error: print "?Out of DATA in <linenum>" and exit
		errorAddr := g.pos()
		g.code[errorBranch] = encBcond(COND_GE, errorAddr-errorBranch)
		g.emitWriteStringToFd(2, "?Out of DATA")
		g.emit(encMovz(0, X0, 1, 0))  // exit code 1
		g.emit(encMovz(0, X16, 1, 0)) // exit syscall
		g.emit(encSvc(0x80))

		// .skip:
		g.code[skipBranch] = encB(g.pos() - skipBranch)
	}
}

func (g *basicARM64Gen) compileRestore(s *parser.RestoreStatement, lineNum int) {
	if s.Target == 0 {
		// RESTORE with no argument: reset to beginning
		g.emit(encMovz(1, X9, 0, 0))
		g.emit(encStrUoff64(X9, X20, uint32(g.dataPtr)))
	} else {
		// RESTORE with line number: reset to the first DATA item on or after that line
		idx := 0
		for i, entry := range g.dataValues {
			if entry.lineNum >= s.Target {
				idx = i
				break
			}
		}
		emitMovImm(&g.code, 1, X9, uint64(idx))
		g.emit(encStrUoff64(X9, X20, uint32(g.dataPtr)))
	}
}

// --- Expression compilation ---
// Result is always in D0 (float64).
// Uses D1 as second operand for binary ops.
// Saves intermediate results to the FP stack via STP/LDP.

func (g *basicARM64Gen) compileExpr(expr parser.Expression, lineNum int) {
	switch e := expr.(type) {
	case *parser.NumberLiteral:
		if e.Value == 0.0 {
			// FMOV D0, XZR (zero)
			g.emit(encFmovFromGen(D0, XZR))
		} else {
			off := g.floats[math.Float64bits(e.Value)]
			// LDR D0, [X19, #off]
			g.emit(encLdrFpUoff(D0, X19, uint32(off)))
		}

	case *parser.StringLiteral:
		fmt.Fprintf(os.Stderr, "codegen: line %d: string expression in numeric context\n", lineNum)
		os.Exit(1)

	case *parser.VariableExpression:
		if e.Name == "ERR" {
			g.emit(encLdrUoff64(X9, X20, uint32(g.errCode)))
			g.emit(encScvtf(D0, X9))
			return
		}
		if e.Name == "ERL" {
			g.emit(encLdrUoff64(X9, X20, uint32(g.errLine)))
			g.emit(encScvtf(D0, X9))
			return
		}
		off := g.vars[e.Name]
		// LDR D0, [X20, #off]
		g.emit(encLdrFpUoff(D0, X20, uint32(off)))

	case *parser.UnaryExpression:
		g.compileExpr(e.Operand, lineNum)
		switch e.Operator {
		case "-":
			g.emit(encFneg(D0, D0))
		case "NOT":
			// BASIC NOT: 0 → -1 (true), nonzero → 0 (false)
			g.emit(encFcmpZero(D0))
			g.emit(encFmovFromGen(D0, XZR))                        // D0 = 0.0
			notTrueOff := g.addFloat64(-1.0)
			g.emit(encLdrFpUoff(D1, X19, uint32(notTrueOff)))      // D1 = -1.0
			g.emit(encFcsel(D0, D1, D0, COND_EQ))                  // D0 = was_zero ? -1 : 0
		default:
			fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported unary operator %q\n", lineNum, e.Operator)
			os.Exit(1)
		}

	case *parser.BinaryExpression:
		g.compileBinaryExpr(e, lineNum)

	case *parser.ArrayAccessExpression:
		if info, ok := g.arrays[e.Name]; ok {
			g.compileArrayAccess(e, info, lineNum)
		} else {
			g.compileBuiltinNumeric(e, lineNum)
		}

	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported expression type %T\n", lineNum, expr)
		os.Exit(1)
	}
}

func isComparisonOp(op string) bool {
	return op == "=" || op == "<>" || op == "<" || op == ">" || op == "<=" || op == ">="
}

func (g *basicARM64Gen) compileBinaryExpr(e *parser.BinaryExpression, lineNum int) {
	// String comparison: both sides are string expressions
	if isComparisonOp(e.Operator) && isStringExpr(e.Left) && isStringExpr(e.Right) {
		g.compileStringCompare(e, lineNum)
		return
	}

	// Compile left side → D0, save to stack, compile right → D0, pop left → D1
	g.compileExpr(e.Left, lineNum)

	// For short-circuit AND/OR, handle specially
	switch e.Operator {
	case "AND":
		g.emit(encFcmpZero(D0))
		skipIdx := g.pos()
		g.emit(0) // placeholder B.EQ skip (short-circuit: left is false → result 0)
		g.compileExpr(e.Right, lineNum)
		// Convert right to boolean: nonzero → -1, zero → 0
		g.emit(encFcmpZero(D0))
		g.emit(encFmovFromGen(D0, XZR))
		trueOff := g.addFloat64(-1.0)
		g.emit(encLdrFpUoff(D1, X19, uint32(trueOff)))
		g.emit(encFcsel(D0, D1, D0, COND_NE))
		endIdx := g.pos()
		g.emit(0) // B end
		// skip: D0 = 0.0 (already from left being zero)
		skipAddr := g.pos()
		g.emit(encFmovFromGen(D0, XZR))
		endAddr := g.pos()
		g.code[skipIdx] = encBcond(COND_EQ, skipAddr-skipIdx)
		g.code[endIdx] = encB(endAddr - endIdx)
		return

	case "OR":
		g.emit(encFcmpZero(D0))
		skipIdx := g.pos()
		g.emit(0) // placeholder B.NE skip (short-circuit: left is true → result -1)
		g.compileExpr(e.Right, lineNum)
		// Convert right to boolean
		g.emit(encFcmpZero(D0))
		g.emit(encFmovFromGen(D0, XZR))
		trueOff := g.addFloat64(-1.0)
		g.emit(encLdrFpUoff(D1, X19, uint32(trueOff)))
		g.emit(encFcsel(D0, D1, D0, COND_NE))
		endIdx := g.pos()
		g.emit(0) // B end
		// skip: D0 = -1.0 (true)
		skipAddr := g.pos()
		trueOff2 := g.addFloat64(-1.0)
		g.emit(encLdrFpUoff(D0, X19, uint32(trueOff2)))
		endAddr := g.pos()
		g.code[skipIdx] = encBcond(COND_NE, skipAddr-skipIdx)
		g.code[endIdx] = encB(endAddr - endIdx)
		return
	}

	// Save D0 to stack, evaluate right side
	g.emit(encSubImm(1, SP, SP, 16, 0))     // SUB SP, SP, #16
	g.emit(encStrFpUoff(D0, SP, 0))          // STR D0, [SP]
	g.compileExpr(e.Right, lineNum)
	g.emit(encLdrFpUoff(D1, SP, 0))          // LDR D1, [SP] (left operand)
	g.emit(encAddImm(1, SP, SP, 16, 0))      // ADD SP, SP, #16
	// Now D1 = left, D0 = right

	switch e.Operator {
	case "+":
		g.emit(encFadd(D0, D1, D0))
	case "-":
		g.emit(encFsub(D0, D1, D0))
	case "*":
		g.emit(encFmul(D0, D1, D0))
	case "/":
		g.emit(encFdiv(D0, D1, D0))
	case "\\":
		// Integer division: INT(left) \ INT(right)
		// Division by zero → Inf (matching BASIC-80: "execution continues")
		g.emit(encFcvtzs(X9, D1))  // X9 = INT(left)
		g.emit(encFcvtzs(X10, D0)) // X10 = INT(right)
		okIdx := g.pos()
		g.emit(0) // placeholder CBNZ X10, .ok (skip if non-zero)
		// Divisor is zero: FDIV D1/D0 gives correctly-signed Inf
		g.emit(encFdiv(D0, D1, D0))
		endIdx := g.pos()
		g.emit(0) // B .end
		// .ok: normal integer division
		okAddr := g.pos()
		g.code[okIdx] = encCbnz(1, X10, okAddr-okIdx)
		g.emit(encSdiv(1, X9, X9, X10))
		g.emit(encScvtf(D0, X9))
		endAddr := g.pos()
		g.code[endIdx] = encB(endAddr - endIdx)
	case "MOD":
		// Modulo: left MOD right. Division by zero → 0
		g.emit(encFcvtzs(X9, D1))
		g.emit(encFcvtzs(X10, D0))
		skipIdx := g.pos()
		g.emit(0) // placeholder CBNZ X10, .ok
		// X10 == 0: result is 0
		g.emit(encFmovFromGen(D0, XZR))
		endIdx := g.pos()
		g.emit(0) // B .end
		okAddr := g.pos()
		g.code[skipIdx] = encCbnz(1, X10, okAddr-skipIdx)
		g.emit(encSdiv(1, X11, X9, X10))
		g.emit(encMsub(1, X9, X11, X10, X9)) // X9 = X9 - X11*X10
		g.emit(encScvtf(D0, X9))
		endAddr := g.pos()
		g.code[endIdx] = encB(endAddr - endIdx)
	case "XOR":
		g.emit(encFcvtzs(X9, D1))  // left → int
		g.emit(encFcvtzs(X10, D0)) // right → int
		g.emit(encEor(1, X9, X9, X10))
		g.emit(encScvtf(D0, X9))

	case "EQV":
		g.emit(encFcvtzs(X9, D1))
		g.emit(encFcvtzs(X10, D0))
		g.emit(encEor(1, X9, X9, X10))
		g.emit(encOrn(1, X9, XZR, X9)) // MVN = ORN Xd, XZR, Xm
		g.emit(encScvtf(D0, X9))

	case "IMP":
		g.emit(encFcvtzs(X9, D1))  // left
		g.emit(encFcvtzs(X10, D0)) // right
		g.emit(encOrn(1, X9, X10, X9)) // ORN Xd, Xright, Xleft = NOT left OR right
		g.emit(encScvtf(D0, X9))

	case "^":
		// D1 = left (base), D0 = right (exponent)
		g.emit(0) // BL pow placeholder
		g.powCalls = append(g.powCalls, g.pos()-1)

	// Comparison operators: result is -1.0 (true) or 0.0 (false)
	case "=":
		g.emitCompare(COND_EQ)
	case "<>":
		g.emitCompare(COND_NE)
	case "<":
		g.emitCompare(COND_MI)
	case ">":
		g.emitCompare(COND_GT)
	case "<=":
		g.emitCompare(COND_LS)
	case ">=":
		g.emitCompare(COND_GE)

	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported operator %q\n", lineNum, e.Operator)
		os.Exit(1)
	}
}

// emitCompare emits FCMP D1, D0 then produces -1.0 (true) or 0.0 (false) in D0.
func (g *basicARM64Gen) emitCompare(cond int) {
	g.emit(encFcmp(D1, D0))
	trueOff := g.addFloat64(-1.0)
	g.emit(encFmovFromGen(D0, XZR))                   // D0 = 0.0 (false)
	g.emit(encLdrFpUoff(D1, X19, uint32(trueOff)))    // D1 = -1.0 (true)
	g.emit(encFcsel(D0, D1, D0, cond))                // D0 = cond ? -1.0 : 0.0
}

// --- String expression compilation ---
// Result is always in X9 (pointer) and X10 (length).

func (g *basicARM64Gen) compileStringExpr(expr parser.Expression, lineNum int) {
	switch e := expr.(type) {
	case *parser.StringLiteral:
		ref := g.strings[e.Value]
		// X9 = X19 + ref.offset (pointer into rodata)
		if ref.offset == 0 {
			g.emit(encMovReg(1, X9, X19))
		} else if ref.offset <= 0xFFF {
			g.emit(encAddImm(1, X9, X19, uint32(ref.offset), 0))
		} else {
			emitMovImm(&g.code, 1, X9, uint64(ref.offset))
			g.emit(encAddReg(1, X9, X19, X9))
		}
		emitMovImm(&g.code, 1, X10, uint64(ref.length))

	case *parser.VariableExpression:
		if e.Name == "INKEY$" {
			// INKEY$: non-blocking single-char read from stdin.
			// In the native binary, we do a simple blocking 1-byte read
			// (without raw mode, so Enter is needed). For proper non-blocking
			// behavior, the terminal must be configured externally.
			// Allocate 1 byte on heap, read into it.
			g.emit(encMovz(1, X14, 1, 0))
			g.emitHeapCheck(X14)
			g.emit(encMovz(0, X0, 0, 0))   // stdin
			g.emit(encMovReg(1, X1, X21))   // buf = current alloc ptr
			g.emit(encMovz(0, X2, 1, 0))   // count = 1
			g.emit(encMovz(0, X16, 3, 0))  // read syscall
			g.emit(encSvc(0x80))
			// If read returned 0 (EOF), return empty string
			noInput := g.pos()
			g.emit(0) // CBZ X0, .empty
			// Got a byte: X9 = ptr, X10 = 1
			g.emit(encMovReg(1, X9, X21))
			emitMovImm(&g.code, 1, X10, 1)
			g.emit(encAddImm(1, X21, X21, 1, 0))
			doneBranch := g.pos()
			g.emit(0) // B .done
			// .empty: X9 = 0, X10 = 0
			g.code[noInput] = encCbz(1, X0, g.pos()-noInput)
			g.emit(encMovz(1, X9, 0, 0))
			g.emit(encMovz(1, X10, 0, 0))
			// .done:
			g.code[doneBranch] = encB(g.pos() - doneBranch)
		} else {
			off := g.vars[e.Name]
			g.emit(encLdrUoff64(X9, X20, uint32(off)))   // ptr
			g.emit(encLdrUoff64(X10, X20, uint32(off+8))) // len
		}

	case *parser.BinaryExpression:
		if e.Operator == "+" {
			g.compileStringConcat(e, lineNum)
		} else {
			fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported string operator %q\n", lineNum, e.Operator)
			os.Exit(1)
		}

	case *parser.ArrayAccessExpression:
		if info, ok := g.arrays[e.Name]; ok {
			g.compileArrayAccessString(e, info, lineNum)
		} else {
			g.compileBuiltinString(e, lineNum)
		}

	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported string expression type %T\n", lineNum, expr)
		os.Exit(1)
	}
}

// compileStringConcat: A$ + B$ — allocates in string area, copies both.
func (g *basicARM64Gen) compileStringConcat(e *parser.BinaryExpression, lineNum int) {
	// Evaluate left → (X9, X10)
	g.compileStringExpr(e.Left, lineNum)
	// Save left to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))
	// Evaluate right → (X9, X10)
	g.compileStringExpr(e.Right, lineNum)
	// Pop left → (X11, X12)
	g.emit(encLdrUoff64(X11, SP, 0))
	g.emit(encLdrUoff64(X12, SP, 8))
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// Save right to (X3, X2) so X9/X10 are free for result
	g.emit(encMovReg(1, X3, X9))
	g.emit(encMovReg(1, X2, X10))

	// Allocate total_len bytes from string area
	// X14 = total length, X13 = allocation base
	g.emit(encAddReg(1, X14, X12, X2)) // X14 = left_len + right_len
	g.emitHeapCheck(X14)                // check BEFORE allocating
	g.emit(encMovReg(1, X13, X21))     // X13 = current alloc pointer
	g.emit(encAddReg(1, X21, X21, X14)) // bump allocator

	// Copy left: X12 bytes from X11 to X13
	g.emit(encMovz(1, X15, 0, 0)) // X15 = index
	copy1Loop := g.pos()
	g.emit(encCmpReg(1, X15, X12))
	copy1Done := g.pos()
	g.emit(0) // placeholder B.GE
	g.emit(encLdrbReg(X0, X11, X15))
	g.emit(encStrbReg(X0, X13, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(copy1Loop - g.pos()))
	g.code[copy1Done] = encBcond(COND_GE, g.pos()-copy1Done)

	// Copy right: X2 bytes from X3 to X13+X12
	g.emit(encAddReg(1, X1, X13, X12)) // X1 = dest for right part
	g.emit(encMovz(1, X15, 0, 0))
	copy2Loop := g.pos()
	g.emit(encCmpReg(1, X15, X2))
	copy2Done := g.pos()
	g.emit(0) // placeholder B.GE
	g.emit(encLdrbReg(X0, X3, X15))
	g.emit(encStrbReg(X0, X1, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(copy2Loop - g.pos()))
	g.code[copy2Done] = encBcond(COND_GE, g.pos()-copy2Done)

	// Result: X9 = alloc base, X10 = total length
	g.emit(encMovReg(1, X9, X13))
	g.emit(encMovReg(1, X10, X14))
}

// compileStringCompare: string = or <> comparison, result in D0 (-1.0 or 0.0).
func (g *basicARM64Gen) compileStringCompare(e *parser.BinaryExpression, lineNum int) {
	// Evaluate left string → (X9, X10)
	g.compileStringExpr(e.Left, lineNum)
	// Save to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))
	// Evaluate right string → (X9, X10)
	g.compileStringExpr(e.Right, lineNum)
	// Pop left → (X11, X12)
	g.emit(encLdrUoff64(X11, SP, 0))
	g.emit(encLdrUoff64(X12, SP, 8))
	g.emit(encAddImm(1, SP, SP, 16, 0))
	// Now X11=left_ptr, X12=left_len, X9=right_ptr, X10=right_len

	trueOff := g.addFloat64(-1.0)

	switch e.Operator {
	case "=":
		// Compare lengths first
		g.emit(encCmpReg(1, X12, X10))
		notEqualBranch := g.pos()
		g.emit(0) // B.NE .not_equal

		// Compare bytes
		g.emit(encMovz(1, X14, 0, 0)) // index
		cmpLoop := g.pos()
		g.emit(encCmpReg(1, X14, X10))
		equalBranch := g.pos()
		g.emit(0) // B.GE .equal (all bytes matched)
		g.emit(encLdrbReg(X15, X11, X14))
		g.emit(encLdrbReg(X13, X9, X14))
		g.emit(encCmpReg(0, X15, X13))
		byteMismatch := g.pos()
		g.emit(0) // B.NE .not_equal
		g.emit(encAddImm(1, X14, X14, 1, 0))
		g.emit(encB(cmpLoop - g.pos()))

		// .equal: D0 = -1.0
		equalAddr := g.pos()
		g.code[equalBranch] = encBcond(COND_GE, equalAddr-equalBranch)
		g.emit(encLdrFpUoff(D0, X19, uint32(trueOff)))
		endBranch := g.pos()
		g.emit(0) // B .end

		// .not_equal: D0 = 0.0
		notEqualAddr := g.pos()
		g.code[notEqualBranch] = encBcond(COND_NE, notEqualAddr-notEqualBranch)
		g.code[byteMismatch] = encBcond(COND_NE, notEqualAddr-byteMismatch)
		g.emit(encFmovFromGen(D0, XZR))

		// .end:
		g.code[endBranch] = encB(g.pos() - endBranch)

	case "<>":
		// Same as "=" but inverted result
		g.emit(encCmpReg(1, X12, X10))
		notEqualBranch := g.pos()
		g.emit(0)

		g.emit(encMovz(1, X14, 0, 0))
		cmpLoop := g.pos()
		g.emit(encCmpReg(1, X14, X10))
		equalBranch := g.pos()
		g.emit(0)
		g.emit(encLdrbReg(X15, X11, X14))
		g.emit(encLdrbReg(X13, X9, X14))
		g.emit(encCmpReg(0, X15, X13))
		byteMismatch := g.pos()
		g.emit(0)
		g.emit(encAddImm(1, X14, X14, 1, 0))
		g.emit(encB(cmpLoop - g.pos()))

		// .equal: D0 = 0.0 (strings are equal, so <> is false)
		equalAddr := g.pos()
		g.code[equalBranch] = encBcond(COND_GE, equalAddr-equalBranch)
		g.emit(encFmovFromGen(D0, XZR))
		endBranch := g.pos()
		g.emit(0)

		// .not_equal: D0 = -1.0 (strings differ, so <> is true)
		notEqualAddr := g.pos()
		g.code[notEqualBranch] = encBcond(COND_NE, notEqualAddr-notEqualBranch)
		g.code[byteMismatch] = encBcond(COND_NE, notEqualAddr-byteMismatch)
		g.emit(encLdrFpUoff(D0, X19, uint32(trueOff)))

		g.code[endBranch] = encB(g.pos() - endBranch)

	default:
		// <, >, <=, >= — lexicographic comparison (not yet implemented)
		fmt.Fprintf(os.Stderr, "codegen: line %d: string comparison %q not yet supported (only = and <>)\n", lineNum, e.Operator)
		os.Exit(1)
	}
}

// --- INPUT / LINE INPUT ---

func (g *basicARM64Gen) compileLineInput(s *parser.LineInputStatement, lineNum int) {
	// Print prompt
	if s.Prompt != "" {
		g.emitWriteString(s.Prompt)
	}
	// BL readline → (X9=ptr, X10=len)
	g.readlineCalls = append(g.readlineCalls, g.pos())
	g.emit(0) // placeholder BL readline
	// Store to string variable
	off := g.vars[s.Variable]
	g.emit(encStrUoff64(X9, X20, uint32(off)))
	g.emit(encStrUoff64(X10, X20, uint32(off+8)))
	g.emitUpdateStrMark()
}

func (g *basicARM64Gen) compileInput(s *parser.InputStatement, lineNum int) {
	// Save X21 so we can reset the string allocator on retry
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X21, SP, 0))

	// .retry: restore X21 to pre-input state (no-op first time, resets on retry)
	retryAddr := g.pos()
	g.emit(encLdrUoff64(X21, SP, 0))

	// Print prompt + "? "
	if s.Prompt != "" {
		g.emitWriteString(s.Prompt)
	}
	g.emitWriteString("? ")

	// BL readline → full line in (X9=ptr, X10=len)
	g.readlineCalls = append(g.readlineCalls, g.pos())
	g.emit(0) // placeholder BL readline

	// redoTarget is where we jump on "?Redo from start" for any numeric parse failure
	var redoPatches []int

	// Save line buffer ptr/len on stack: [SP+16]=ptr, [SP+24]=len
	// (SP+0 already holds saved X21)
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))  // current ptr
	g.emit(encStrUoff64(X10, SP, 8)) // current len

	for i, varName := range s.Variables {
		// Load current buffer position
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encLdrUoff64(X10, SP, 8))

		// If buffer is empty and more input needed, prompt "?? " and read another line
		needMoreBranch := g.pos()
		g.emit(0) // CBNZ X10, .have_data (buffer not empty)
		g.emitWriteString("?? ")
		g.readlineCalls = append(g.readlineCalls, g.pos())
		g.emit(0) // BL readline → (X9, X10)
		g.emit(encStrUoff64(X9, SP, 0))
		g.emit(encStrUoff64(X10, SP, 8))
		// .have_data:
		haveDataAddr := g.pos()
		g.code[needMoreBranch] = encCbnz(1, X10, haveDataAddr-needMoreBranch)

		if i < len(s.Variables)-1 {
			// Not the last variable: extract token up to next comma
			g.emit(encMovz(1, X11, 0, 0)) // scan index
			scanLoop := g.pos()
			g.emit(encCmpReg(1, X11, X10))
			scanDone := g.pos()
			g.emit(0) // B.GE (no comma, use rest)
			g.emit(encLdrbReg(X12, X9, X11))
			g.emit(encCmpImm(0, X12, ','))
			commaFound := g.pos()
			g.emit(0) // B.EQ
			g.emit(encAddImm(1, X11, X11, 1, 0))
			g.emit(encB(scanLoop - g.pos()))

			// .commaFound: token = [X9, X11), advance past comma
			commaAddr := g.pos()
			g.code[commaFound] = encBcond(COND_EQ, commaAddr-commaFound)
			g.emit(encMovReg(1, X10, X11)) // token len = X11
			g.emit(encAddImm(1, X13, X11, 1, 0))   // X13 = past comma
			g.emit(encAddReg(1, X14, X9, X13))      // new ptr
			g.emit(encLdrUoff64(X15, SP, 8))         // old remaining len
			g.emit(encSubReg(1, X15, X15, X13))      // new remaining len
			g.emit(encStrUoff64(X14, SP, 0))
			g.emit(encStrUoff64(X15, SP, 8))
			assignJump := g.pos()
			g.emit(0) // B .assign

			// .scanDone: no comma found, use entire rest as token, buffer becomes empty
			scanDoneAddr := g.pos()
			g.code[scanDone] = encBcond(COND_GE, scanDoneAddr-scanDone)
			// X10 already = full remaining length (token)
			// Mark buffer as empty
			g.emit(encAddReg(1, X14, X9, X10))
			g.emit(encStrUoff64(X14, SP, 0))
			g.emit(encMovz(1, X15, 0, 0))
			g.emit(encStrUoff64(X15, SP, 8))

			g.code[assignJump] = encB(g.pos() - assignJump)
		}
		// X9 = token ptr, X10 = token len
		g.compileInputAssignVar(varName, &redoPatches)
	}
	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop buffer frame

	// Success: jump past the redo block
	successJump := g.pos()
	g.emit(0) // B .done

	// .redo: print "?Redo from start", jump to .retry
	redoAddr := g.pos()
	for _, idx := range redoPatches {
		g.code[idx] = encCbnz(1, X0, redoAddr-idx)
	}
	g.emitWriteString("?Redo from start\n")
	g.emit(encB(retryAddr - g.pos()))

	// .done:
	g.code[successJump] = encB(g.pos() - successJump)
	g.emit(encAddImm(1, SP, SP, 16, 0)) // clean up saved X21
}

// compileInputAssignVar assigns (X9, X10) to a variable.
// For numeric vars, calls atof and appends a redo patch if parsing fails.
func (g *basicARM64Gen) compileInputAssignVar(varName string, redoPatches *[]int) {
	off := g.vars[varName]
	if isStringVar(varName) {
		g.emit(encStrUoff64(X9, X20, uint32(off)))
		g.emit(encStrUoff64(X10, X20, uint32(off+8)))
		g.emitUpdateStrMark()
	} else {
		// BL atof: (X9, X10) → D0, X0 = 0 success / 1 error
		g.atofCalls = append(g.atofCalls, g.pos())
		g.emit(0) // placeholder BL atof
		// Check for parse error
		*redoPatches = append(*redoPatches, g.pos())
		g.emit(0) // placeholder CBNZ X0, .redo (patched via B.NE after CMP)
		g.emit(encStrFpUoff(D0, X20, uint32(off)))
	}
}

// --- Builtin string functions (result in X9=ptr, X10=len) ---

func (g *basicARM64Gen) compileBuiltinString(e *parser.ArrayAccessExpression, lineNum int) {
	switch e.Name {
	case "MID$":
		g.compileMid(e.Indices, lineNum)
	case "LEFT$":
		g.compileLeft(e.Indices, lineNum)
	case "RIGHT$":
		g.compileRight(e.Indices, lineNum)
	case "CHR$":
		g.compileChr(e.Indices, lineNum)
	case "STRING$":
		g.compileStringDollar(e.Indices, lineNum)
	case "SPACE$", "SPC":
		g.compileSpaceDollar(e.Indices, lineNum)
	case "TAB":
		g.compileTab(e.Indices, lineNum)
	case "STR$":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: STR$ requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum) // numeric arg → D0
		g.sprintnumCalls = append(g.sprintnumCalls, g.pos())
		g.emit(0) // BL sprintnum → X9=ptr, X10=len
	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported string function %s\n", lineNum, e.Name)
		os.Exit(1)
	}
}

// compileMid: MID$(str$, pos [, len])
// Result: substring pointer in X9, length in X10.
// pos is 1-based. No allocation needed — just pointer arithmetic.
func (g *basicARM64Gen) compileMid(args []parser.Expression, lineNum int) {
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: MID$ requires 2 or 3 arguments\n", lineNum)
		os.Exit(1)
	}

	// Evaluate string argument → (X9, X10)
	g.compileStringExpr(args[0], lineNum)
	// Save string ptr/len to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))

	// Evaluate pos → D0, convert to int → X11
	g.compileExpr(args[1], lineNum)
	g.emit(encFcvtzs(X11, D0))
	// Convert from 1-based to 0-based: X11 = max(pos - 1, 0)
	g.emit(encSubsImm(1, X11, X11, 1))
	// If negative (borrow), clamp to 0
	g.emit(encMovz(1, X12, 0, 0))
	g.emit(encCsel(1, X11, X11, X12, COND_GE)) // X11 = pos >= 0 ? pos : 0

	// Restore string ptr/len
	g.emit(encLdrUoff64(X9, SP, 0))
	g.emit(encLdrUoff64(X10, SP, 8))
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// Clamp pos to string length: if pos > len, pos = len
	g.emit(encCmpReg(1, X11, X10))
	g.emit(encCsel(1, X11, X11, X10, COND_LE)) // X11 = min(pos, len)

	// Remaining length: X10 = len - pos
	g.emit(encSubReg(1, X10, X10, X11))

	if len(args) == 3 {
		// Save adjusted ptr/len and pos
		g.emit(encSubImm(1, SP, SP, 32, 0))
		g.emit(encStrUoff64(X9, SP, 0))
		g.emit(encStrUoff64(X10, SP, 8))
		g.emit(encStrUoff64(X11, SP, 16))

		// Evaluate requested length → D0 → X12
		g.compileExpr(args[2], lineNum)
		g.emit(encFcvtzs(X12, D0))

		// Restore
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encLdrUoff64(X10, SP, 8))
		g.emit(encLdrUoff64(X11, SP, 16))
		g.emit(encAddImm(1, SP, SP, 32, 0))

		// Clamp requested length: X10 = min(requested, remaining)
		g.emit(encCmpReg(1, X12, X10))
		g.emit(encCsel(1, X10, X12, X10, COND_LE)) // X10 = min(X12, X10)
	}

	// Advance pointer: X9 = X9 + pos
	g.emit(encAddReg(1, X9, X9, X11))
	// X10 already holds the result length
}

// compileLeft: LEFT$(str$, n) — first n characters
func (g *basicARM64Gen) compileLeft(args []parser.Expression, lineNum int) {
	if len(args) != 2 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: LEFT$ requires 2 arguments\n", lineNum)
		os.Exit(1)
	}

	// Evaluate string → (X9, X10)
	g.compileStringExpr(args[0], lineNum)
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))

	// Evaluate n → X11
	g.compileExpr(args[1], lineNum)
	g.emit(encFcvtzs(X11, D0))

	g.emit(encLdrUoff64(X9, SP, 0))
	g.emit(encLdrUoff64(X10, SP, 8))
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// X10 = min(n, len)
	g.emit(encCmpReg(1, X11, X10))
	g.emit(encCsel(1, X10, X11, X10, COND_LE))
	// X9 stays unchanged (pointer to start)
}

// compileRight: RIGHT$(str$, n) — last n characters
func (g *basicARM64Gen) compileRight(args []parser.Expression, lineNum int) {
	if len(args) != 2 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: RIGHT$ requires 2 arguments\n", lineNum)
		os.Exit(1)
	}

	g.compileStringExpr(args[0], lineNum)
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))

	g.compileExpr(args[1], lineNum)
	g.emit(encFcvtzs(X11, D0))

	g.emit(encLdrUoff64(X9, SP, 0))
	g.emit(encLdrUoff64(X10, SP, 8))
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// Clamp n: X11 = min(n, len)
	g.emit(encCmpReg(1, X11, X10))
	g.emit(encCsel(1, X11, X11, X10, COND_LE))

	// Advance pointer: X9 = X9 + (len - n)
	g.emit(encSubReg(1, X12, X10, X11))
	g.emit(encAddReg(1, X9, X9, X12))
	// Result length: X10 = n
	g.emit(encMovReg(1, X10, X11))
}

// compileChr: CHR$(n) — single character from ASCII code
// Stores the byte on the stack and returns pointer to it.
func (g *basicARM64Gen) compileChr(args []parser.Expression, lineNum int) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: CHR$ requires 1 argument\n", lineNum)
		os.Exit(1)
	}
	g.compileExpr(args[0], lineNum)
	g.emit(encFcvtzs(X11, D0))
	// Allocate 1 byte from string area, store the character
	// Check heap space for 1 byte
	g.emit(encMovz(1, X14, 1, 0))
	g.emitHeapCheck(X14)
	// Allocate and store
	g.emit(encStrb(X11, X21, 0))
	g.emit(encMovReg(1, X9, X21))
	g.emit(encAddImm(1, X21, X21, 1, 0))
	emitMovImm(&g.code, 1, X10, 1) // length = 1
}

// compileStringDollar: STRING$(n, code) or STRING$(n, str$)
// Allocates n bytes in the string area, fills with the character.
func (g *basicARM64Gen) compileStringDollar(args []parser.Expression, lineNum int) {
	if len(args) != 2 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: STRING$ requires 2 arguments\n", lineNum)
		os.Exit(1)
	}

	// Evaluate n → D0 → X13
	g.compileExpr(args[0], lineNum)
	g.emit(encFcvtzs(X13, D0)) // X13 = count

	// Evaluate char: could be numeric (ASCII code) or string (first char)
	if isStringExpr(args[1]) {
		// Save count
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrUoff64(X13, SP, 0))
		g.compileStringExpr(args[1], lineNum) // X9=ptr, X10=len
		g.emit(encLdrb(X14, X9, 0))           // X14 = first char
		g.emit(encLdrUoff64(X13, SP, 0))
		g.emit(encAddImm(1, SP, SP, 16, 0))
	} else {
		// Save count
		g.emit(encSubImm(1, SP, SP, 16, 0))
		g.emit(encStrUoff64(X13, SP, 0))
		g.compileExpr(args[1], lineNum)
		g.emit(encFcvtzs(X14, D0)) // X14 = ASCII code
		g.emit(encLdrUoff64(X13, SP, 0))
		g.emit(encAddImm(1, SP, SP, 16, 0))
	}

	// Now X13 = count, X14 = char byte
	// Check heap space
	g.emitHeapCheck(X13)

	// Allocate: X9 = X21 (result ptr), bump X21 by X13
	g.emit(encMovReg(1, X9, X21))
	g.emit(encAddReg(1, X21, X21, X13))

	// Fill loop: store X14 at [X9+X15] for X15 = 0..X13-1
	g.emit(encMovz(1, X15, 0, 0))
	fillLoop := g.pos()
	g.emit(encCmpReg(1, X15, X13))
	fillDone := g.pos()
	g.emit(0) // B.GE done
	g.emit(encStrbReg(X14, X9, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(fillLoop - g.pos()))
	g.code[fillDone] = encBcond(COND_GE, g.pos()-fillDone)

	// Result: X9 = ptr (already set), X10 = count
	g.emit(encMovReg(1, X10, X13))
}

// compileSpaceDollar: SPACE$(n) — n space characters. Sugar for STRING$(n, 32).
func (g *basicARM64Gen) compileSpaceDollar(args []parser.Expression, lineNum int) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: SPACE$ requires 1 argument\n", lineNum)
		os.Exit(1)
	}

	g.compileExpr(args[0], lineNum)
	g.emit(encFcvtzs(X13, D0))       // X13 = count
	g.emit(encMovz(0, X14, ' ', 0))  // X14 = space

	g.emitHeapCheck(X13)
	g.emit(encMovReg(1, X9, X21))
	g.emit(encAddReg(1, X21, X21, X13))

	g.emit(encMovz(1, X15, 0, 0))
	fillLoop := g.pos()
	g.emit(encCmpReg(1, X15, X13))
	fillDone := g.pos()
	g.emit(0)
	g.emit(encStrbReg(X14, X9, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(fillLoop - g.pos()))
	g.code[fillDone] = encBcond(COND_GE, g.pos()-fillDone)

	g.emit(encMovReg(1, X10, X13))
}

// compileTab: TAB(n) — emit spaces to reach column n (1-based).
// Without runtime column tracking, emits n-1 spaces as an approximation.
func (g *basicARM64Gen) compileTab(args []parser.Expression, lineNum int) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "codegen: line %d: TAB requires 1 argument\n", lineNum)
		os.Exit(1)
	}

	g.compileExpr(args[0], lineNum)
	g.emit(encFcvtzs(X13, D0))
	// n-1 spaces (1-based column)
	g.emit(encSubsImm(1, X13, X13, 1))
	// Clamp to 0 if negative
	g.emit(encMovz(1, X14, 0, 0))
	g.emit(encCsel(1, X13, X13, X14, COND_GE))
	g.emit(encMovz(0, X14, ' ', 0))

	g.emitHeapCheck(X13)
	g.emit(encMovReg(1, X9, X21))
	g.emit(encAddReg(1, X21, X21, X13))

	g.emit(encMovz(1, X15, 0, 0))
	fillLoop := g.pos()
	g.emit(encCmpReg(1, X15, X13))
	fillDone := g.pos()
	g.emit(0)
	g.emit(encStrbReg(X14, X9, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(fillLoop - g.pos()))
	g.code[fillDone] = encBcond(COND_GE, g.pos()-fillDone)

	g.emit(encMovReg(1, X10, X13))
}

// --- Builtin numeric functions (result in D0) ---

func (g *basicARM64Gen) compileBuiltinNumeric(e *parser.ArrayAccessExpression, lineNum int) {
	// Check for DEF FN user function calls (name starts with "FN")
	if strings.HasPrefix(e.Name, "FN") {
		g.compileDefFnCall(e, lineNum)
		return
	}

	switch e.Name {
	case "LEN":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: LEN requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileStringExpr(e.Indices[0], lineNum) // X9=ptr, X10=len
		g.emit(encScvtf(D0, X10))                  // D0 = (double)len
	case "ASC":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: ASC requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileStringExpr(e.Indices[0], lineNum)
		// Load first byte: LDRB W11, [X9, #0]
		g.emit(encLdrb(X11, X9, 0))
		g.emit(encScvtf(D0, X11))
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
	case "INSTR":
		if len(e.Indices) < 2 || len(e.Indices) > 3 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: INSTR requires 2 or 3 arguments\n", lineNum)
			os.Exit(1)
		}
		if len(e.Indices) == 2 {
			// INSTR(haystack$, needle$): start=0 (0-based internally)
			// Evaluate haystack → (X9, X10)
			g.compileStringExpr(e.Indices[0], lineNum)
			g.emit(encSubImm(1, SP, SP, 16, 0))
			g.emit(encStrUoff64(X9, SP, 0))
			g.emit(encStrUoff64(X10, SP, 8))
			// Evaluate needle → (X9, X10)
			g.compileStringExpr(e.Indices[1], lineNum)
			g.emit(encMovReg(1, X3, X9))  // X3 = needle ptr
			g.emit(encMovReg(1, X4, X10)) // X4 = needle len
			// Restore haystack
			g.emit(encLdrUoff64(X1, SP, 0))  // X1 = haystack ptr
			g.emit(encLdrUoff64(X2, SP, 8))  // X2 = haystack len
			g.emit(encAddImm(1, SP, SP, 16, 0))
			g.emit(encMovz(1, X0, 0, 0)) // X0 = start = 0 (0-based)
		} else {
			// INSTR(start, haystack$, needle$): start is 1-based
			// Evaluate start → D0
			g.compileExpr(e.Indices[0], lineNum)
			g.emit(encFcvtzs(X0, D0)) // X0 = start (1-based)
			// Save start
			g.emit(encSubImm(1, SP, SP, 32, 0))
			g.emit(encStrUoff64(X0, SP, 16))
			// Evaluate haystack → (X9, X10)
			g.compileStringExpr(e.Indices[1], lineNum)
			g.emit(encStrUoff64(X9, SP, 0))
			g.emit(encStrUoff64(X10, SP, 8))
			// Evaluate needle → (X9, X10)
			g.compileStringExpr(e.Indices[2], lineNum)
			g.emit(encMovReg(1, X3, X9))  // X3 = needle ptr
			g.emit(encMovReg(1, X4, X10)) // X4 = needle len
			// Restore haystack and start
			g.emit(encLdrUoff64(X1, SP, 0))  // X1 = haystack ptr
			g.emit(encLdrUoff64(X2, SP, 8))  // X2 = haystack len
			g.emit(encLdrUoff64(X0, SP, 16)) // X0 = start (1-based)
			g.emit(encAddImm(1, SP, SP, 32, 0))
			// Convert from 1-based to 0-based
			g.emit(encSubsImm(1, X0, X0, 1))
			// Clamp to 0 if negative
			g.emit(encMovz(1, X9, 0, 0))
			g.emit(encCsel(1, X0, X0, X9, COND_GE))
		}
		// X0=start(0-based), X1=haystack_ptr, X2=haystack_len, X3=needle_ptr, X4=needle_len
		g.instrCalls = append(g.instrCalls, g.pos())
		g.emit(0) // BL instr → D0 = 1-based position (0 if not found)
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
		g.emit(encLdrFpUoff(D1, X19, uint32(negOff))) // D1 = -1.0
		g.emit(encLdrFpUoff(D2, X19, uint32(posOff))) // D2 = 1.0
		g.emit(encFmovFromGen(D0, XZR))                // D0 = 0.0 (default)
		g.emit(encFcsel(D0, D1, D0, COND_MI))          // if negative, D0 = -1
		g.emit(encFcsel(D0, D2, D0, COND_GT))          // if positive, D0 = 1
	case "SIN":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: SIN requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.sinCalls = append(g.sinCalls, g.pos())
		g.emit(0) // BL sin placeholder
	case "COS":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: COS requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.cosCalls = append(g.cosCalls, g.pos())
		g.emit(0) // BL cos placeholder
	case "TAN":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: TAN requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.tanCalls = append(g.tanCalls, g.pos())
		g.emit(0) // BL tan placeholder
	case "ATN":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: ATN requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.atnCalls = append(g.atnCalls, g.pos())
		g.emit(0) // BL atn placeholder
	case "EXP":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: EXP requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.expCalls = append(g.expCalls, g.pos())
		g.emit(0) // BL exp placeholder
	case "LOG":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: LOG requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.logCalls = append(g.logCalls, g.pos())
		g.emit(0) // BL log placeholder
	case "RND":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: RND requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.emit(encFcvtzs(X9, D0)) // argument as int
		g.rndCalls = append(g.rndCalls, g.pos())
		g.emit(0) // BL rnd placeholder
	case "EOF":
		if len(e.Indices) != 1 {
			fmt.Fprintf(os.Stderr, "codegen: line %d: EOF requires 1 argument\n", lineNum)
			os.Exit(1)
		}
		g.compileExpr(e.Indices[0], lineNum)
		g.emit(encFcvtzs(X9, D0)) // X9 = file number (1-based)
		g.compileEof(lineNum)
	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported numeric function %s\n", lineNum, e.Name)
		os.Exit(1)
	}
}

// --- DEF FN call ---

func (g *basicARM64Gen) compileDefFnCall(e *parser.ArrayAccessExpression, lineNum int) {
	info, ok := g.defFns[e.Name]
	if !ok {
		fmt.Fprintf(os.Stderr, "codegen: line %d: undefined function %s\n", lineNum, e.Name)
		os.Exit(1)
	}
	if len(e.Indices) != len(info.params) {
		fmt.Fprintf(os.Stderr, "codegen: line %d: %s expects %d args, got %d\n", lineNum, e.Name, len(info.params), len(e.Indices))
		os.Exit(1)
	}

	// Save current values of parameter variables to stack
	frameSize := len(info.params) * 16
	if frameSize > 0 {
		g.emit(encSubImm(1, SP, SP, uint32(frameSize), 0))
	}
	for i, param := range info.params {
		off := g.vars[param]
		g.emit(encLdrFpUoff(D1, X20, uint32(off)))
		g.emit(encStrFpUoff(D1, SP, uint32(i*16)))
	}

	// Evaluate arguments and store to parameter heap offsets
	for i, arg := range e.Indices {
		g.compileExpr(arg, lineNum)
		off := g.vars[info.params[i]]
		g.emit(encStrFpUoff(D0, X20, uint32(off)))
	}

	// Compile body expression — result in D0
	g.compileExpr(info.body, lineNum)

	// Save result to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrFpUoff(D0, SP, 0))

	// Restore original parameter values from saved frame
	for i, param := range info.params {
		off := g.vars[param]
		g.emit(encLdrFpUoff(D1, SP, uint32(16+i*16)))
		g.emit(encStrFpUoff(D1, X20, uint32(off)))
	}

	// Restore result
	g.emit(encLdrFpUoff(D0, SP, 0))
	g.emit(encAddImm(1, SP, SP, uint32(16+frameSize), 0))
}

// --- File I/O (OPEN, CLOSE, PRINT#, LINE INPUT#, INPUT#, EOF) ---

// fileSlotOff returns the heap offset for file slot (1-based file number).
// Each slot is 24 bytes: fd(8) + mode(8) + peek(8).
func (g *basicARM64Gen) fileSlotOff(slotIdx int) int {
	return g.fileTable + (slotIdx-1)*24
}

// emitLoadFileSlotAddr loads the heap address of a file slot into X11.
// Input: X9 = file number (1-based). Clobbers X9, X10, X11.
func (g *basicARM64Gen) emitLoadFileSlotAddr() {
	// slot offset = fileTable + (X9-1)*24
	g.emit(encSubImm(1, X9, X9, 1, 0))       // X9 = file_num - 1
	g.emit(encMovz(1, X10, 24, 0))            // X10 = 24
	g.emit(encMadd(1, X9, X9, X10, XZR))      // X9 = (file_num-1) * 24
	emitMovImm(&g.code, 1, X10, uint64(g.fileTable))
	g.emit(encAddReg(1, X9, X9, X10))          // X9 = fileTable + offset
	g.emit(encAddReg(1, X11, X20, X9))         // X11 = heap_base + slot_offset
}

func (g *basicARM64Gen) compileOpen(s *parser.OpenStatement, lineNum int) {
	// Evaluate filename string → (X9=ptr, X10=len)
	g.compileStringExpr(s.Filename, lineNum)
	// Save filename ptr/len to stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))
	g.emit(encStrUoff64(X10, SP, 8))

	// Evaluate file number → X9
	g.compileExpr(s.FileNum, lineNum)
	g.emit(encFcvtzs(X9, D0)) // X9 = file number (1-based)

	// Save file number
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X9, SP, 0))

	// Restore filename ptr/len → X11=ptr, X12=len
	g.emit(encLdrUoff64(X11, SP, 16))
	g.emit(encLdrUoff64(X12, SP, 24))

	// Copy filename to heap as null-terminated C string
	// Alloc len+1 bytes from string area (X21)
	g.emit(encAddImm(1, X13, X12, 1, 0)) // X13 = len+1
	g.emit(encMovReg(1, X14, X21))         // X14 = dest ptr (alloc start)

	// Copy bytes
	g.emit(encMovz(1, X15, 0, 0)) // index
	copyLoop := g.pos()
	g.emit(encCmpReg(1, X15, X12))
	copyDone := g.pos()
	g.emit(0) // B.GE .done
	g.emit(encLdrbReg(X0, X11, X15))
	g.emit(encStrbReg(X0, X14, X15))
	g.emit(encAddImm(1, X15, X15, 1, 0))
	g.emit(encB(copyLoop - g.pos()))
	g.code[copyDone] = encBcond(COND_GE, g.pos()-copyDone)

	// Null terminate
	g.emit(encStrbReg(XZR, X14, X12))
	// Bump allocator
	g.emit(encAddReg(1, X21, X21, X13))

	// X14 = filename C string address
	// Now call open syscall
	// Determine flags based on mode
	var flags uint64
	switch s.Mode {
	case "INPUT":
		flags = 0 // O_RDONLY
	case "OUTPUT":
		flags = 0x601 // O_WRONLY | O_CREAT | O_TRUNC
	case "APPEND":
		flags = 0x209 // O_WRONLY | O_CREAT | O_APPEND
	default:
		flags = 0 // default to read
	}

	// syscall open: X0=path, X1=flags, X2=mode, X16=5
	g.emit(encMovReg(1, X0, X14))                  // path
	emitMovImm(&g.code, 1, X1, flags)              // flags
	emitMovImm(&g.code, 1, X2, 0x1A4)              // mode = 0644
	g.emit(encMovz(0, X16, 5, 0))                  // open syscall
	g.emit(encSvc(0x80))
	// X0 = fd (or negative on error)

	// Restore file number
	g.emit(encLdrUoff64(X9, SP, 0))
	g.emit(encAddImm(1, SP, SP, 32, 0)) // pop both frames

	// Compute slot address: X11 = heap + fileTable + (filenum-1)*24
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X0, SP, 0)) // save fd
	g.emitLoadFileSlotAddr()         // X11 = slot addr
	g.emit(encLdrUoff64(X0, SP, 0)) // restore fd
	g.emit(encAddImm(1, SP, SP, 16, 0))

	// Store fd in slot
	g.emit(encStrUoff64(X0, X11, 0))

	// Store mode: 1=INPUT, 2=OUTPUT, 3=APPEND
	var modeVal uint64
	switch s.Mode {
	case "INPUT":
		modeVal = 1
	case "OUTPUT":
		modeVal = 2
	case "APPEND":
		modeVal = 3
	default:
		modeVal = 1
	}
	emitMovImm(&g.code, 1, X9, modeVal)
	g.emit(encStrUoff64(X9, X11, 8))

	// Store peek = -1 (no peek)
	g.emit(encOrn(1, X9, XZR, XZR)) // X9 = -1
	g.emit(encStrUoff64(X9, X11, 16))
}

func (g *basicARM64Gen) compileClose(s *parser.CloseStatement, lineNum int) {
	for _, fnExpr := range s.FileNums {
		g.compileExpr(fnExpr, lineNum)
		g.emit(encFcvtzs(X9, D0)) // X9 = file number

		// Load slot address
		g.emitLoadFileSlotAddr() // X11 = slot addr

		// Load fd
		g.emit(encLdrUoff64(X0, X11, 0)) // X0 = fd
		// syscall close
		g.emit(encMovz(0, X16, 6, 0))
		g.emit(encSvc(0x80))

		// Reload slot (X11 was clobbered by syscall? No — syscall only clobbers X0, X16, flags)
		// Actually, syscall preserves X1-X15, X19-X28. X11 should be fine.
		// Mark slot as closed: fd=-1, mode=0, peek=-1
		g.emit(encOrn(1, X9, XZR, XZR)) // X9 = -1
		g.emit(encStrUoff64(X9, X11, 0))    // fd = -1
		g.emit(encStrUoff64(XZR, X11, 8))   // mode = 0
		g.emit(encStrUoff64(X9, X11, 16))   // peek = -1
	}
}

func (g *basicARM64Gen) compilePrintFile(s *parser.PrintFileStatement, lineNum int) {
	// Evaluate file number, load fd, save to stack
	g.compileExpr(s.FileNum, lineNum)
	g.emit(encFcvtzs(X9, D0))

	g.emitLoadFileSlotAddr() // X11 = slot addr
	g.emit(encLdrUoff64(X0, X11, 0)) // X0 = fd

	// Save fd on stack
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X0, SP, 0))

	trailingNewline := true
	for _, item := range s.Items {
		if item.Expr != nil {
			if sl, ok := item.Expr.(*parser.StringLiteral); ok {
				// Write string literal to fd
				g.emit(encLdrUoff64(X0, SP, 0)) // fd
				ref := g.strings[sl.Value]
				if ref.offset == 0 {
					g.emit(encMovReg(1, X1, X19))
				} else if ref.offset <= 0xFFF {
					g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
				} else {
					emitMovImm(&g.code, 1, X1, uint64(ref.offset))
					g.emit(encAddReg(1, X1, X19, X1))
				}
				emitMovImm(&g.code, 1, X2, uint64(ref.length))
				g.emit(encMovz(0, X16, 4, 0))
				g.emit(encSvc(0x80))
			} else if isStringExpr(item.Expr) {
				g.compileStringExpr(item.Expr, lineNum)
				// Write (X9, X10) to fd
				g.emit(encLdrUoff64(X0, SP, 0)) // fd
				g.emit(encMovReg(1, X1, X9))
				g.emit(encMovReg(1, X2, X10))
				g.emit(encMovz(0, X16, 4, 0))
				g.emit(encSvc(0x80))
			} else {
				// Numeric expression: evaluate to D0, call printnumFile with fd
				g.compileExpr(item.Expr, lineNum)
				g.emit(encLdrUoff64(X9, SP, 0)) // X9 = fd (passed to subroutine)
				g.printnumFileCalls = append(g.printnumFileCalls, g.pos())
				g.emit(0) // BL printnumFile placeholder
			}
		}
		if item.Separator == ";" {
			trailingNewline = false
		} else if item.Separator == "," {
			// Write tab to fd
			g.emit(encLdrUoff64(X0, SP, 0)) // fd
			ref := g.strings["\t"]
			if ref.offset <= 0xFFF {
				g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
			} else {
				emitMovImm(&g.code, 1, X1, uint64(ref.offset))
				g.emit(encAddReg(1, X1, X19, X1))
			}
			g.emit(encMovz(0, X2, 1, 0))
			g.emit(encMovz(0, X16, 4, 0))
			g.emit(encSvc(0x80))
			trailingNewline = false
		} else {
			trailingNewline = true
		}
	}
	if trailingNewline {
		// Write newline to fd
		g.emit(encLdrUoff64(X0, SP, 0)) // fd
		ref := g.strings["\n"]
		if ref.offset <= 0xFFF {
			g.emit(encAddImm(1, X1, X19, uint32(ref.offset), 0))
		} else {
			emitMovImm(&g.code, 1, X1, uint64(ref.offset))
			g.emit(encAddReg(1, X1, X19, X1))
		}
		g.emit(encMovz(0, X2, 1, 0))
		g.emit(encMovz(0, X16, 4, 0))
		g.emit(encSvc(0x80))
	}

	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop fd frame
}

func (g *basicARM64Gen) compileLineInputFile(s *parser.LineInputFileStatement, lineNum int) {
	// Evaluate file number, get fd
	g.compileExpr(s.FileNum, lineNum)
	g.emit(encFcvtzs(X9, D0))

	g.emitLoadFileSlotAddr() // X11 = slot addr
	g.emit(encLdrUoff64(X0, X11, 0)) // X0 = fd

	// Save slot addr on stack for peek byte handling
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X11, SP, 0)) // save slot addr

	// Call readlineFile(X0=fd) → (X9=ptr, X10=len)
	g.readlineFileCalls = append(g.readlineFileCalls, g.pos())
	g.emit(0) // BL readlineFile placeholder

	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop slot frame

	// Store to string variable
	off := g.vars[s.Variable]
	g.emit(encStrUoff64(X9, X20, uint32(off)))
	g.emit(encStrUoff64(X10, X20, uint32(off+8)))
	g.emitUpdateStrMark()
}

func (g *basicARM64Gen) compileInputFile(s *parser.InputFileStatement, lineNum int) {
	// Evaluate file number, get fd
	g.compileExpr(s.FileNum, lineNum)
	g.emit(encFcvtzs(X9, D0))

	g.emitLoadFileSlotAddr() // X11 = slot addr
	g.emit(encLdrUoff64(X0, X11, 0)) // X0 = fd

	// Save fd and slot addr
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X0, SP, 0))  // fd
	g.emit(encStrUoff64(X11, SP, 8)) // slot addr

	for _, varName := range s.Variables {
		// Call readlineFile(fd) → (X9=ptr, X10=len)
		g.emit(encLdrUoff64(X0, SP, 0)) // fd
		g.readlineFileCalls = append(g.readlineFileCalls, g.pos())
		g.emit(0) // BL readlineFile placeholder

		off := g.vars[varName]
		if isStringVar(varName) {
			g.emit(encStrUoff64(X9, X20, uint32(off)))
			g.emit(encStrUoff64(X10, X20, uint32(off+8)))
		} else {
			// Parse number from string
			g.atofCalls = append(g.atofCalls, g.pos())
			g.emit(0) // BL atof → D0
			g.emit(encStrFpUoff(D0, X20, uint32(off)))
		}
	}

	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop frame
}

// compileEof: X9 = file number (1-based), result in D0 (-1 if EOF, 0 if not)
func (g *basicARM64Gen) compileEof(lineNum int) {
	// Compute slot address
	g.emitLoadFileSlotAddr() // X11 = slot addr

	// Check peek byte first — if >= 0, not EOF
	g.emit(encLdrUoff64(X12, X11, 16)) // X12 = peek byte

	// Save X11 (slot addr)
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encStrUoff64(X11, SP, 0))

	// If peek >= 0, not EOF
	// Check sign bit: TBZ X12, #63, .not_eof (bit 63 = 0 means positive, meaning we have a peek byte)
	notEofBranch := g.pos()
	g.emit(0) // TBZ X12, #63, .not_eof

	// No peek byte — try reading one byte from fd
	g.emit(encLdrUoff64(X0, X11, 0)) // X0 = fd
	// read(fd, buf, 1) — use a byte on the stack as buffer
	g.emit(encSubImm(1, SP, SP, 16, 0))
	g.emit(encMovReg(1, X1, SP)) // buffer = SP
	g.emit(encMovz(0, X2, 1, 0))  // count = 1
	g.emit(encMovz(0, X16, 3, 0)) // read syscall
	g.emit(encSvc(0x80))

	// X0 = bytes read (0 = EOF, 1 = got a byte)
	eofBranch := g.pos()
	g.emit(0) // CBZ X0, .eof

	// Got a byte — store as peek byte in slot
	g.emit(encLdrb(X12, SP, 0)) // X12 = the byte
	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop read buffer
	g.emit(encLdrUoff64(X11, SP, 0)) // restore slot addr
	g.emit(encStrUoff64(X12, X11, 16)) // store peek byte

	// Not EOF: D0 = 0
	notEofAddr := g.pos()
	g.code[notEofBranch] = encTbz(X12, 63, notEofAddr-notEofBranch)
	g.emit(encFmovFromGen(D0, XZR))
	endBranch := g.pos()
	g.emit(0) // B .end

	// .eof: D0 = -1
	eofAddr := g.pos()
	g.code[eofBranch] = encCbz(1, X0, eofAddr-eofBranch)
	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop read buffer
	trueOff := g.addFloat64(-1.0)
	g.emit(encLdrFpUoff(D0, X19, uint32(trueOff)))

	// .end:
	endAddr := g.pos()
	g.code[endBranch] = encB(endAddr - endBranch)
	g.emit(encAddImm(1, SP, SP, 16, 0)) // pop saved X11
}

// --- ON ERROR GOTO / ERROR / RESUME ---

func (g *basicARM64Gen) compileOnErrorGoto(s *parser.OnErrorGotoStatement, lineNum int) {
	if s.Target == 0 {
		// ON ERROR GOTO 0: disable error handler — store 0
		g.emit(encStrUoff64(XZR, X20, uint32(g.errorTarget)))
	} else {
		// Store the instruction address of the target line into errorTarget.
		// Use ADR X9, <target> to compute the absolute address at runtime.
		if addr, ok := g.lineAddr[s.Target]; ok {
			adrIdx := g.pos()
			g.emit(0) // placeholder ADR X9, target
			byteOff := (addr - adrIdx) * 4
			g.code[adrIdx] = encAdr(X9, byteOff)
		} else {
			// Forward reference — patch after all lines are compiled
			adrIdx := g.pos()
			g.emit(0) // placeholder ADR X9
			g.onErrorPatches = append(g.onErrorPatches, onErrorPatch{adrIdx, s.Target, lineNum})
		}
		g.emit(encStrUoff64(X9, X20, uint32(g.errorTarget)))
	}
}

func (g *basicARM64Gen) compileError(s *parser.ErrorStatement, lineNum int) {
	// Evaluate error code → D0 → X0
	g.compileExpr(s.Code, lineNum)
	g.emit(encFcvtzs(X0, D0)) // X0 = error code

	// X1 = line number (compile-time constant)
	emitMovImm(&g.code, 1, X1, uint64(lineNum))

	// ADR X2, <this line start> — for RESUME (retry from start of this line)
	lineStart := g.lineAddr[lineNum]
	adrResumeIdx := g.pos()
	g.emit(0) // placeholder ADR X2
	byteOff := (lineStart - adrResumeIdx) * 4
	g.code[adrResumeIdx] = encAdr(X2, byteOff)

	// ADR X3, <after BL> — for RESUME NEXT
	adrNextIdx := g.pos()
	g.emit(0) // placeholder ADR X3

	// BL error_dispatch
	g.errorDispatchCalls = append(g.errorDispatchCalls, g.pos())
	g.emit(0) // placeholder BL error_dispatch

	// Patch ADR X3 to point here (after the BL)
	afterBL := g.pos()
	g.code[adrNextIdx] = encAdr(X3, (afterBL-adrNextIdx)*4)
}

func (g *basicARM64Gen) compileResume(s *parser.ResumeStatement, lineNum int) {
	if s.Next {
		// RESUME NEXT: load resumeNextAddr, BR
		g.emit(encLdrUoff64(X9, X20, uint32(g.resumeNextAddr)))
		g.emit(encBr(X9))
	} else if s.Target > 0 {
		// RESUME <line>: compile-time jump to specific line
		if addr, ok := g.lineAddr[s.Target]; ok {
			g.emit(encB(addr - g.pos()))
		} else {
			g.patches = append(g.patches, gotoPatch{g.pos(), s.Target, lineNum})
			g.emit(0)
		}
	} else {
		// RESUME (retry): load resumeAddr, BR
		g.emit(encLdrUoff64(X9, X20, uint32(g.resumeAddr)))
		g.emit(encBr(X9))
	}
}

// --- PRINT USING ---

func (g *basicARM64Gen) compilePrintUsing(s *parser.PrintUsingStatement, lineNum int) {
	// Evaluate format string → (X9, X10)
	g.compileStringExpr(s.Format, lineNum)
	// Save original format and current position to stack:
	// [SP+0]  = fmt_ptr (original)
	// [SP+8]  = fmt_len (original)
	// [SP+16] = cur_ptr (advances through format)
	// [SP+24] = cur_len (remaining format length)
	g.emit(encSubImm(1, SP, SP, 32, 0))
	g.emit(encStrUoff64(X9, SP, 0))   // original ptr
	g.emit(encStrUoff64(X10, SP, 8))  // original len
	g.emit(encStrUoff64(X9, SP, 16))  // current ptr
	g.emit(encStrUoff64(X10, SP, 24)) // current len

	for _, item := range s.Items {
		if isStringExpr(item) {
			// String item: evaluate to (X9, X10), move to X11/X12, set X0=1
			g.compileStringExpr(item, lineNum)
			g.emit(encMovReg(1, X11, X9))  // X11 = string ptr
			g.emit(encMovReg(1, X12, X10)) // X12 = string len
			g.emit(encMovz(1, X0, 1, 0))  // X0 = 1 (string)
		} else {
			// Numeric item: evaluate to D0, set X0=0
			g.compileExpr(item, lineNum)
			g.emit(encMovz(1, X0, 0, 0)) // X0 = 0 (numeric)
		}
		// Load current format position from stack
		g.emit(encLdrUoff64(X9, SP, 16))
		g.emit(encLdrUoff64(X10, SP, 24))

		// If format exhausted, wrap around to beginning
		wrapBranch := g.pos()
		g.emit(0) // CBNZ X10, .have_format
		g.emit(encLdrUoff64(X9, SP, 0))
		g.emit(encLdrUoff64(X10, SP, 8))
		wrapAddr := g.pos()
		g.code[wrapBranch] = encCbnz(1, X10, wrapAddr-wrapBranch)

		// BL printusing
		g.printusingCalls = append(g.printusingCalls, g.pos())
		g.emit(0) // placeholder

		// Save updated format position back
		g.emit(encStrUoff64(X9, SP, 16))
		g.emit(encStrUoff64(X10, SP, 24))
	}

	g.emit(encAddImm(1, SP, SP, 32, 0)) // pop format frame

	if !s.TrailingSemicolon {
		g.emitWriteString("\n")
	}
}

// --- Mach-O output ---

func (g *basicARM64Gen) writeMachO(outpath string) error {
	codeBytes := len(g.code) * 4
	rodataBytes := len(g.rodata)

	// 8 load commands: PAGEZERO(72) + TEXT+2sect(232) + DATA+1sect(152) + LINKEDIT(72) + MAIN(24) + DYLINKER(32) + SYMTAB(24) + DYSYMTAB(80)
	const headerSize = 32
	const numCmdsActual = 8
	const cmdsSize = 72 + 232 + 152 + 72 + 24 + 32 + 24 + 80 // 688
	const codesignSlack = 32

	textSectionOff := headerSize + cmdsSize + codesignSlack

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

	// __DATA segment: BSS (heap) — no file data, just virtual memory
	dataVMAddr := uint64(0x100000000) + textVMSize
	bssSize := uint64(g.heapSize)
	dataVMSize := alignUp(bssSize, machoPageSize)

	linkeditVMAddr := dataVMAddr + dataVMSize

	// Patch ADRP + ADD for rodata base (X19)
	rodataVMAddr := uint64(0x100000000) + uint64(rodataSectionOff)
	adrpPC := uint64(0x100000000) + uint64(textSectionOff)
	pageOff := int(rodataVMAddr>>12) - int(adrpPC>>12)
	lowOff := uint32(rodataVMAddr & 0xFFF)
	g.code[0] = encAdrp(X19, pageOff)
	g.code[1] = encAddImm(1, X19, X19, lowOff, 0)

	// Patch ADRP + ADD for heap base (X20)
	heapPC := uint64(0x100000000) + uint64(textSectionOff) + 8 // 3rd instruction = offset 8
	heapPageOff := int(dataVMAddr>>12) - int(heapPC>>12)
	heapLowOff := uint32(dataVMAddr & 0xFFF)
	g.code[2] = encAdrp(X20, heapPageOff)
	g.code[3] = encAddImm(1, X20, X20, heapLowOff, 0)

	// Patch X21 = X20 + nextVar (string area bump allocator start)
	g.code[4] = encAddImm(1, X21, X20, uint32(g.nextVar), 0)

	// Patch BL printnum calls
	for _, idx := range g.printCalls {
		g.code[idx] = encBl(g.printnumAddr - idx)
	}

	// Patch heap overflow branches
	for _, idx := range g.oomPatches {
		g.code[idx] = encBcond(COND_GT, g.oomAddr-idx)
	}

	// Patch BL readline calls
	for _, idx := range g.readlineCalls {
		g.code[idx] = encBl(g.readlineAddr - idx)
	}

	// Patch BL atof calls
	for _, idx := range g.atofCalls {
		g.code[idx] = encBl(g.atofAddr - idx)
	}

	// Patch BL pow calls
	for _, idx := range g.powCalls {
		g.code[idx] = encBl(g.powAddr - idx)
	}

	// Patch BL sin calls
	for _, idx := range g.sinCalls {
		g.code[idx] = encBl(g.sinAddr - idx)
	}

	// Patch BL cos calls
	for _, idx := range g.cosCalls {
		g.code[idx] = encBl(g.cosAddr - idx)
	}

	// Patch BL tan calls
	for _, idx := range g.tanCalls {
		g.code[idx] = encBl(g.tanAddr - idx)
	}

	// Patch BL atn calls
	for _, idx := range g.atnCalls {
		g.code[idx] = encBl(g.atnAddr - idx)
	}

	// Patch BL exp calls
	for _, idx := range g.expCalls {
		g.code[idx] = encBl(g.expAddr - idx)
	}

	// Patch BL log calls
	for _, idx := range g.logCalls {
		g.code[idx] = encBl(g.logAddr - idx)
	}

	// Patch BL rnd calls
	for _, idx := range g.rndCalls {
		g.code[idx] = encBl(g.rndAddr - idx)
	}

	// Patch BL instr calls
	for _, idx := range g.instrCalls {
		g.code[idx] = encBl(g.instrAddr - idx)
	}

	// Patch BL sprintnum calls
	for _, idx := range g.sprintnumCalls {
		g.code[idx] = encBl(g.sprintnumAddr - idx)
	}

	// Patch BL printusing calls
	for _, idx := range g.printusingCalls {
		g.code[idx] = encBl(g.printusingAddr - idx)
	}

	// Patch BL error_dispatch calls
	for _, idx := range g.errorDispatchCalls {
		g.code[idx] = encBl(g.errorDispatchAddr - idx)
	}

	// Patch BL readlineFile calls
	for _, idx := range g.readlineFileCalls {
		g.code[idx] = encBl(g.readlineFileAddr - idx)
	}

	// Patch BL printnumFile calls
	for _, idx := range g.printnumFileCalls {
		g.code[idx] = encBl(g.printnumFileAddr - idx)
	}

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
	w.u32(0)

	// LC_SEGMENT_64 __PAGEZERO
	w.u32(LC_SEGMENT_64)
	w.u32(72)
	w.strpad("__PAGEZERO", 16)
	w.u64(0)
	w.u64(0x100000000)
	w.u64(0)
	w.u64(0)
	w.u32(0)
	w.u32(0)
	w.u32(0)
	w.u32(0)

	// LC_SEGMENT_64 __TEXT + 2 sections
	w.u32(LC_SEGMENT_64)
	w.u32(232) // 72 + 80*2
	w.strpad("__TEXT", 16)
	w.u64(0x100000000)
	w.u64(textVMSize)
	w.u64(0)
	w.u64(textFileTotal)
	w.u32(VM_PROT_READ | VM_PROT_EXECUTE)
	w.u32(VM_PROT_READ | VM_PROT_EXECUTE)
	w.u32(2)
	w.u32(0)

	// Section: __text
	w.strpad("__text", 16)
	w.strpad("__TEXT", 16)
	w.u64(0x100000000 + uint64(textSectionOff))
	w.u64(uint64(codeBytes))
	w.u32(uint32(textSectionOff))
	w.u32(2) // align 2^2 = 4
	w.u32(0)
	w.u32(0)
	w.u32(S_REGULAR | S_ATTR_PURE_INSTRUCTIONS | S_ATTR_SOME_INSTRUCTIONS)
	w.u32(0)
	w.u32(0)
	w.u32(0)

	// Section: __cstring (rodata)
	w.strpad("__cstring", 16)
	w.strpad("__TEXT", 16)
	w.u64(rodataVMAddr)
	w.u64(uint64(rodataBytes))
	w.u32(uint32(rodataSectionOff))
	w.u32(3) // align 2^3 = 8 (for float64 constants)
	w.u32(0)
	w.u32(0)
	w.u32(S_REGULAR)
	w.u32(0)
	w.u32(0)
	w.u32(0)

	// LC_SEGMENT_64 __DATA + 1 section (__bss)
	w.u32(LC_SEGMENT_64)
	w.u32(152) // 72 + 80
	w.strpad("__DATA", 16)
	w.u64(dataVMAddr)
	w.u64(dataVMSize)
	w.u64(0) // fileoff (no file backing)
	w.u64(0) // filesize
	w.u32(VM_PROT_READ | VM_PROT_WRITE)
	w.u32(VM_PROT_READ | VM_PROT_WRITE)
	w.u32(1)
	w.u32(0)

	// Section: __bss
	w.strpad("__bss", 16)
	w.strpad("__DATA", 16)
	w.u64(dataVMAddr)
	w.u64(bssSize)
	w.u32(0) // offset (no file data)
	w.u32(3) // align 2^3 = 8
	w.u32(0)
	w.u32(0)
	w.u32(S_ZEROFILL)
	w.u32(0)
	w.u32(0)
	w.u32(0)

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
	w.u64(uint64(textSectionOff))
	w.u64(0)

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
	w.u32(0)
	w.u32(0)
	w.u32(0)
	w.u32(0)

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
		fmt.Fprintf(os.Stderr, "Wrote %d bytes to %s (%d instructions, %d bytes rodata, %d variables, %d byte heap)\n",
			len(w.buf), outpath, len(g.code), len(g.rodata), len(g.vars), g.heapSize)
		fmt.Fprintf(os.Stderr, "Run: codesign --sign - %s && ./%s\n", outpath, outpath)
	}
	return nil
}
