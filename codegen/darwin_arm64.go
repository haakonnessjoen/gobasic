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

	for _, line := range program.Lines {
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

	// Patch forward GOTOs
	for _, patch := range g.patches {
		target, ok := g.lineAddr[patch.targetLine]
		if !ok {
			return fmt.Errorf("line %d: GOTO target line %d not found", patch.sourceLine, patch.targetLine)
		}
		offset := target - patch.instrIdx
		g.code[patch.instrIdx] = encB(offset)
	}

	return g.writeMachO(outpath)
}

type gotoPatch struct {
	instrIdx   int
	targetLine int
	sourceLine int
}

type stringRef struct {
	offset int
	length int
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
	oomAddr         int   // instruction index of out-of-memory handler
	oomPatches      []int // instruction indices of B.GT overflow placeholders

	forStack []forInfo          // active FOR loops awaiting NEXT
	forTemps map[string][2]int  // variable name → [endOff, stepOff] in heap
}

type forInfo struct {
	variable  string
	varOff    int // heap offset of loop variable
	endOff    int // heap offset of end value
	stepOff   int // heap offset of step value
	checkAddr int // instruction index of loop condition check
	exitPatch int // instruction index of B.GT exit placeholder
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
	for _, line := range program.Lines {
		g.collectFromStatement(line.Statement)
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
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			g.collectFromStatement(sub)
		}
	}
}

func (g *basicARM64Gen) collectFromExpr(expr parser.Expression) {
	switch e := expr.(type) {
	case *parser.NumberLiteral:
		g.addFloat64(e.Value)
	case *parser.StringLiteral:
		g.addString(e.Value)
	case *parser.VariableExpression:
		g.allocVar(e.Name)
	case *parser.BinaryExpression:
		g.collectFromExpr(e.Left)
		g.collectFromExpr(e.Right)
	case *parser.UnaryExpression:
		g.collectFromExpr(e.Operand)
	case *parser.ArrayAccessExpression:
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
	case *parser.StopStatement:
		g.emit(encMovz(0, X0, 0, 0))
		g.emit(encMovz(0, X16, 1, 0))
		g.emit(encSvc(0x80))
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
	} else {
		g.compileExpr(s.Value, lineNum) // result in D0
		g.emit(encStrFpUoff(D0, X20, uint32(off)))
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
		g.compileBuiltinNumeric(e, lineNum)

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
		g.emit(encUdiv(1, X9, X9, X10))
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
		g.emit(encUdiv(1, X11, X9, X10))
		g.emit(encMsub(1, X9, X11, X10, X9)) // X9 = X9 - X11*X10
		g.emit(encScvtf(D0, X9))
		endAddr := g.pos()
		g.code[endIdx] = encB(endAddr - endIdx)
	case "^":
		// Power — not trivial in pure ARM64 without libm. Use repeated multiply for integer exponents.
		// For now, unsupported.
		fmt.Fprintf(os.Stderr, "codegen: line %d: ^ operator not yet supported\n", lineNum)
		os.Exit(1)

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
		off := g.vars[e.Name]
		g.emit(encLdrUoff64(X9, X20, uint32(off)))   // ptr
		g.emit(encLdrUoff64(X10, X20, uint32(off+8))) // len

	case *parser.BinaryExpression:
		if e.Operator == "+" {
			g.compileStringConcat(e, lineNum)
		} else {
			fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported string operator %q\n", lineNum, e.Operator)
			os.Exit(1)
		}

	case *parser.ArrayAccessExpression:
		g.compileBuiltinString(e, lineNum)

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
		// VAL requires runtime number parsing — not yet implemented
		fmt.Fprintf(os.Stderr, "codegen: line %d: VAL not yet supported in codegen\n", lineNum)
		os.Exit(1)
	case "INSTR":
		// INSTR requires runtime string search — not yet implemented
		fmt.Fprintf(os.Stderr, "codegen: line %d: INSTR not yet supported in codegen\n", lineNum)
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "codegen: line %d: unsupported numeric function %s\n", lineNum, e.Name)
		os.Exit(1)
	}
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
