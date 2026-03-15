package interpreter

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"syscall"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"gobasic/parser"
)

type BasicArray struct {
	Dims []int
	Data []Value
	Base int // OPTION BASE (0 or 1)
}

type forFrame struct {
	variable string
	end      float64
	step     float64
	loopPC   int // pc index of the line AFTER the FOR statement
}

type whileFrame struct {
	loopPC int // pc index of the WHILE line itself (to re-check condition)
}

type execStep struct {
	lineNum int
	stmt    any // parser.Statement or internal jump types
}

// Internal step types for flattened IF statements (not part of parser AST)
type condFalseJump struct {
	cond   parser.Expression
	target int // step index to jump to if cond is falsy
}

type uncondJump struct {
	target int // step index to jump to
}

// stopError is a sentinel for STOP statements (not caught by ON ERROR GOTO)
type stopError struct {
	lineNum int
}

func (e *stopError) Error() string {
	return fmt.Sprintf("Break in line %d", e.lineNum)
}

// BASIC-80 error codes
const (
	errNextWithoutFor    = 1
	errSyntax            = 2
	errReturnWithoutGosub = 3
	errOutOfData         = 4
	errIllegalFuncCall   = 5
	errOverflow          = 6
	errOutOfMemory       = 7
	errUndefinedLine     = 8
	errSubscriptRange    = 9
	errRedimArray        = 10
	errDivisionByZero    = 11
	errTypeMismatch      = 13
	errUndefinedFunction = 18
	errResumeWithoutError = 20
	errWhileWithoutWend  = 29
	errWendWithoutWhile  = 30
	errFieldOverflow     = 50
	errBadFileNumber     = 52
	errFileNotFound      = 53
	errBadFileMode       = 54
	errFileAlreadyOpen   = 55
	errInputPastEnd      = 62
	errBadRecordNumber   = 63
)

var errorMessages = map[int]string{
	errNextWithoutFor:    "NEXT without FOR",
	errSyntax:            "Syntax error",
	errReturnWithoutGosub: "RETURN without GOSUB",
	errOutOfData:         "Out of DATA",
	errIllegalFuncCall:   "Illegal function call",
	errOverflow:          "Overflow",
	errOutOfMemory:       "Out of memory",
	errUndefinedLine:     "Undefined line number",
	errSubscriptRange:    "Subscript out of range",
	errRedimArray:        "Redimensioned array",
	errDivisionByZero:    "Division by zero",
	errTypeMismatch:      "Type mismatch",
	errUndefinedFunction: "Undefined user function",
	errResumeWithoutError: "RESUME without error",
	errWhileWithoutWend:  "WHILE without WEND",
	errWendWithoutWhile:  "WEND without WHILE",
	errFieldOverflow:     "FIELD overflow",
	errBadFileNumber:     "Bad file number",
	errFileNotFound:      "File not found",
	errBadFileMode:       "Bad file mode",
	errFileAlreadyOpen:   "File already open",
	errInputPastEnd:      "Input past end",
	errBadRecordNumber:   "Bad record number",
}

type basicError struct {
	code    int
	lineNum int
}

func (e *basicError) Error() string {
	if msg, ok := errorMessages[e.code]; ok {
		return fmt.Sprintf("%s in %d", msg, e.lineNum)
	}
	return fmt.Sprintf("Unprintable error in %d", e.lineNum)
}

type openFile struct {
	file        *os.File
	mode        string // "INPUT", "OUTPUT", "APPEND", "RANDOM"
	scanner     *bufio.Scanner
	recLen      int               // record length for RANDOM mode
	recNum      int               // current record number (1-based)
	buffer      []byte            // record buffer for FIELD/GET/PUT
	fields      []fieldAlloc      // FIELD allocations
	pendingLine string            // line buffered by EOF() lookahead
	hasPending  bool              // true if pendingLine is valid
}

type fieldAlloc struct {
	width    int
	variable string
}

// ChainSignal is returned when a CHAIN statement executes.
// The caller should load the new program and transfer common variables.
type ChainSignal struct {
	Filename   string
	LineNum    int               // 0 = start from beginning
	CommonVars map[string]Value  // variables declared COMMON
}

func (e *ChainSignal) Error() string {
	return "CHAIN " + e.Filename
}

type Interpreter struct {
	program  *parser.Program
	steps    []execStep
	lineMap  map[int]int // line number → first step index
	pc       int
	output   io.Writer
	input    io.Reader
	scanner  *bufio.Scanner
	vars      map[string]Value
	arrays    map[string]*BasicArray
	fns       map[string]*parser.DefFnStatement
	rng       *rand.Rand
	lastRnd   float64
	forStack   []forFrame
	whileStack []whileFrame
	callStack  []int
	col       int
	dataList  []Value
	dataPtr   int
	errorHandler   int  // step index of ON ERROR GOTO target (-1 = none)
	errorPC        int  // pc where error occurred (for RESUME)
	inErrorHandler bool // true while executing error handler (until RESUME)
	commonVars   map[string]bool // variables declared COMMON (survive CHAIN)
	files        map[int]*openFile // file handles for OPEN/CLOSE/WRITE#
	optionBase   int  // 0 or 1 (set by OPTION BASE)
	traceOn      bool // TRON/TROFF trace mode
	lprinter     io.Writer // output for LPRINT (defaults to stderr)
	dataLineMap  map[int]int // DATA line number → index into dataList where its values start
}

func New(program *parser.Program) *Interpreter {
	interp := &Interpreter{
		program:      program,
		lineMap:      make(map[int]int),
		output:       os.Stdout,
		input:        os.Stdin,
		lprinter:     os.Stderr,
		vars:         make(map[string]Value),
		arrays:       make(map[string]*BasicArray),
		fns:          make(map[string]*parser.DefFnStatement),
		rng:          rand.New(rand.NewSource(0)),
		errorHandler: -1,
		commonVars:   make(map[string]bool),
		files:        make(map[int]*openFile),
		dataLineMap:  make(map[int]int),
	}

	// Sort lines by number, then flatten compounds into individual steps
	lineNums := make([]int, 0, len(program.Lines))
	linesByNum := make(map[int]*parser.Line)
	for _, line := range program.Lines {
		linesByNum[line.Number] = line
		lineNums = append(lineNums, line.Number)
	}
	sort.Ints(lineNums)

	for _, num := range lineNums {
		interp.lineMap[num] = len(interp.steps)
		interp.flattenStmt(num, linesByNum[num].Statement)
	}

	return interp
}

func (interp *Interpreter) SetOutput(w io.Writer) {
	interp.output = w
}

// syncCol updates the interpreter's column tracker from the output writer
// if it implements column tracking (e.g., terminal.CPMWriter).
func (interp *Interpreter) syncCol() {
	if cw, ok := interp.output.(interface{ Col() int }); ok {
		interp.col = cw.Col()
	}
}

func (interp *Interpreter) SetInput(r io.Reader) {
	interp.input = r
}

// SetVars pre-loads variables (used to transfer COMMON vars across CHAIN).
func (interp *Interpreter) SetVars(vars map[string]Value) {
	for k, v := range vars {
		interp.vars[k] = v
	}
}

// SetStartLine sets the PC to start at a specific line number.
func (interp *Interpreter) SetStartLine(lineNum int) bool {
	if idx, ok := interp.lineMap[lineNum]; ok {
		interp.pc = idx
		return true
	}
	return false
}

func (interp *Interpreter) flattenStmt(lineNum int, stmt parser.Statement) {
	switch s := stmt.(type) {
	case *parser.CompoundStatement:
		for _, sub := range s.Statements {
			interp.flattenStmt(lineNum, sub)
		}
	case *parser.IfStatement:
		// Emit conditional jump: if condition is falsy, skip THEN branch
		jumpIdx := len(interp.steps)
		interp.steps = append(interp.steps, execStep{lineNum: lineNum, stmt: &condFalseJump{cond: s.Condition}})

		// Flatten THEN branch
		interp.flattenStmt(lineNum, s.Consequent)

		if s.Alternative != nil {
			// Emit unconditional jump to skip ELSE branch
			elseJumpIdx := len(interp.steps)
			interp.steps = append(interp.steps, execStep{lineNum: lineNum, stmt: &uncondJump{}})

			// Fix up the conditional jump target to ELSE start
			interp.steps[jumpIdx].stmt.(*condFalseJump).target = len(interp.steps)

			// Flatten ELSE branch
			interp.flattenStmt(lineNum, s.Alternative)

			// Fix up the unconditional jump target to after ELSE
			interp.steps[elseJumpIdx].stmt.(*uncondJump).target = len(interp.steps)
		} else {
			// Fix up the conditional jump target to after THEN
			interp.steps[jumpIdx].stmt.(*condFalseJump).target = len(interp.steps)
		}
	default:
		interp.steps = append(interp.steps, execStep{lineNum: lineNum, stmt: stmt})
	}
}

func (interp *Interpreter) Run() error {
	return interp.RunWithLimit(0)
}

// RunWithLimit executes the program. If maxSteps > 0, it stops after that many steps.
func (interp *Interpreter) RunWithLimit(maxSteps int) error {
	if len(interp.steps) == 0 {
		return nil
	}

	interp.scanner = bufio.NewScanner(interp.input)
	steps := 0

	// Pre-execution: collect all DATA values (track line → dataList offset)
	interp.dataList = nil
	interp.dataPtr = 0
	for _, step := range interp.steps {
		if ds, ok := step.stmt.(*parser.DataStatement); ok {
			if _, exists := interp.dataLineMap[step.lineNum]; !exists {
				interp.dataLineMap[step.lineNum] = len(interp.dataList)
			}
			for _, expr := range ds.Values {
				val, _ := interp.evalExpression(expr)
				interp.dataList = append(interp.dataList, val)
			}
		}
	}

	for interp.pc < len(interp.steps) {
		if maxSteps > 0 {
			steps++
			if steps > maxSteps {
				return nil
			}
		}

		step := interp.steps[interp.pc]

		if interp.traceOn {
			fmt.Fprintf(interp.output, "[%d]", step.lineNum)
		}

		jumped, err := interp.execStatement(step.stmt, step.lineNum)
		if err != nil {
			if _, ok := err.(*stopError); !ok && interp.errorHandler >= 0 && !interp.inErrorHandler {
				interp.vars["ERL"] = NumValue(float64(step.lineNum))
				if be, ok := err.(*basicError); ok {
					interp.vars["ERR"] = NumValue(float64(be.code))
				} else {
					interp.vars["ERR"] = NumValue(0)
				}
				interp.errorPC = interp.pc
				interp.pc = interp.errorHandler
				interp.inErrorHandler = true
				continue
			}
			return err
		}

		if !jumped {
			interp.pc++
		}
	}

	return nil
}


func (interp *Interpreter) execStatement(stmt any, lineNum int) (jumped bool, err error) {
	switch s := stmt.(type) {
	case *condFalseJump:
		cond, err := interp.evalExpression(s.cond)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		if !cond.IsTruthy() {
			interp.pc = s.target
			return true, nil
		}
		return false, nil

	case *uncondJump:
		interp.pc = s.target
		return true, nil

	case *parser.PrintStatement:
		if len(s.Items) == 0 {
			fmt.Fprintln(interp.output)
			interp.col = 0
			interp.syncCol()
			return false, nil
		}
		for _, item := range s.Items {
			if item.Expr != nil {
				val, err := interp.evalExpression(item.Expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				str := val.PrintString()
				fmt.Fprint(interp.output, str)
				interp.col += len(str)
				interp.syncCol()
			}
			switch item.Separator {
			case ",":
				spaces := 14 - (interp.col % 14)
				fmt.Fprint(interp.output, strings.Repeat(" ", spaces))
				interp.col += spaces
				interp.syncCol()
			case ";":
				// No spacing
			}
		}
		last := s.Items[len(s.Items)-1]
		if last.Separator == "" {
			fmt.Fprintln(interp.output)
			interp.col = 0
			interp.syncCol()
		}
		return false, nil

	case *parser.GotoStatement:
		idx := interp.findLineIndex(s.Target)
		if idx < 0 {
			return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
		}
		interp.pc = idx
		return true, nil

	case *parser.LetStatement:
		val, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		interp.vars[s.Variable] = val
		return false, nil

	case *parser.ForStatement:
		start, err := interp.evalExpression(s.Start)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		endVal, err := interp.evalExpression(s.End)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		stepVal := 1.0
		if s.Step != nil {
			sv, err := interp.evalExpression(s.Step)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			stepVal = sv.NumVal
		}
		startNum, _ := start.AsNumber()
		endNum, _ := endVal.AsNumber()
		interp.vars[s.Variable] = NumValue(startNum)
		interp.forStack = append(interp.forStack, forFrame{
			variable: s.Variable,
			end:      endNum,
			step:     stepVal,
			loopPC:   interp.pc + 1,
		})
		return false, nil

	case *parser.NextStatement:
		if len(interp.forStack) == 0 {
			return false, &basicError{code: errNextWithoutFor, lineNum: lineNum}
		}
		idx := len(interp.forStack) - 1
		if s.Variable != "" {
			found := false
			for i := len(interp.forStack) - 1; i >= 0; i-- {
				if interp.forStack[i].variable == s.Variable {
					idx = i
					found = true
					break
				}
			}
			if !found {
				return false, &basicError{code: errNextWithoutFor, lineNum: lineNum}
			}
		}
		frame := &interp.forStack[idx]
		current := interp.vars[frame.variable].NumVal
		current += frame.step
		interp.vars[frame.variable] = NumValue(current)
		done := false
		if frame.step > 0 {
			done = current > frame.end
		} else {
			done = current < frame.end
		}
		if done {
			interp.forStack = interp.forStack[:idx]
			return false, nil
		}
		interp.pc = frame.loopPC
		return true, nil

	case *parser.InputStatement:
		// Print prompt
		if s.Prompt != "" {
			fmt.Fprint(interp.output, s.Prompt)
		}
		fmt.Fprint(interp.output, "? ")

	inputRetry:
		// Collect all comma-separated values, re-prompting with "?? " if needed
		var parts []string
		for len(parts) < len(s.Variables) {
			if !interp.scanner.Scan() {
				return false, fmt.Errorf("line %d: INPUT: unexpected end of input", lineNum)
			}
			text := interp.scanner.Text()
			for _, p := range strings.Split(text, ",") {
				parts = append(parts, strings.TrimSpace(p))
			}
			if len(parts) < len(s.Variables) {
				fmt.Fprint(interp.output, "?? ")
			}
		}

		for i, varName := range s.Variables {
			part := parts[i]
			if strings.HasSuffix(varName, "$") {
				interp.vars[varName] = StrValue(part)
			} else {
				val, err := strconv.ParseFloat(part, 64)
				if err != nil {
					// If ON ERROR GOTO is active, let the error handler deal with it
					if interp.errorHandler >= 0 {
						return false, &basicError{code: 2, lineNum: lineNum}
					}
					fmt.Fprintln(interp.output, "?Redo from start")
					fmt.Fprint(interp.output, "? ")
					parts = nil
					goto inputRetry
				}
				interp.vars[varName] = NumValue(val)
			}
		}
		return false, nil

	case *parser.GosubStatement:
		idx := interp.findLineIndex(s.Target)
		if idx < 0 {
			return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
		}
		interp.callStack = append(interp.callStack, interp.pc+1)
		interp.pc = idx
		return true, nil

	case *parser.ReturnStatement:
		if len(interp.callStack) == 0 {
			return false, &basicError{code: errReturnWithoutGosub, lineNum: lineNum}
		}
		returnPC := interp.callStack[len(interp.callStack)-1]
		interp.callStack = interp.callStack[:len(interp.callStack)-1]
		interp.pc = returnPC
		return true, nil

	case *parser.EndStatement:
		interp.pc = len(interp.steps) // jump past end
		return true, nil

	case *parser.RemStatement:
		return false, nil

	case *parser.ReadStatement:
		for _, target := range s.Targets {
			if interp.dataPtr >= len(interp.dataList) {
				return false, &basicError{code: errOutOfData, lineNum: lineNum}
			}
			val := interp.dataList[interp.dataPtr]
			interp.dataPtr++
			if target.Indices == nil {
				interp.vars[target.Name] = val
			} else {
				indices := make([]int, len(target.Indices))
				for i, expr := range target.Indices {
					v, err := interp.evalExpression(expr)
					if err != nil {
						return false, fmt.Errorf("line %d: %w", lineNum, err)
					}
					indices[i] = int(v.NumVal)
				}
				if err := interp.setArray(target.Name, indices, val); err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
			}
		}
		return false, nil

	case *parser.DataStatement:
		// No-op at runtime — data already collected
		return false, nil

	case *parser.RestoreStatement:
		if s.Target > 0 {
			if idx, ok := interp.dataLineMap[s.Target]; ok {
				interp.dataPtr = idx
			} else {
				// Find next DATA line at or after target
				bestLine := -1
				for ln := range interp.dataLineMap {
					if ln >= s.Target && (bestLine < 0 || ln < bestLine) {
						bestLine = ln
					}
				}
				if bestLine >= 0 {
					interp.dataPtr = interp.dataLineMap[bestLine]
				} else {
					interp.dataPtr = len(interp.dataList) // past end
				}
			}
		} else {
			interp.dataPtr = 0
		}
		return false, nil

	case *parser.DimStatement:
		for _, decl := range s.Arrays {
			dims := make([]int, len(decl.Dimensions))
			for i, expr := range decl.Dimensions {
				val, err := interp.evalExpression(expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				dims[i] = int(val.NumVal)
			}
			interp.dimArray(decl.Name, dims)
		}
		return false, nil

	case *parser.OnGotoStatement:
		val, err := interp.evalExpression(s.Expr)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		idx := int(val.NumVal)
		if idx >= 1 && idx <= len(s.Targets) {
			target := s.Targets[idx-1]
			lineIdx := interp.findLineIndex(target)
			if lineIdx < 0 {
				return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
			}
			interp.pc = lineIdx
			return true, nil
		}
		return false, nil // out of range: fall through

	case *parser.OnGosubStatement:
		val, err := interp.evalExpression(s.Expr)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		idx := int(val.NumVal)
		if idx >= 1 && idx <= len(s.Targets) {
			target := s.Targets[idx-1]
			lineIdx := interp.findLineIndex(target)
			if lineIdx < 0 {
				return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
			}
			interp.callStack = append(interp.callStack, interp.pc+1)
			interp.pc = lineIdx
			return true, nil
		}
		return false, nil

	case *parser.ArrayAssignStatement:
		indices := make([]int, len(s.Indices))
		for i, expr := range s.Indices {
			val, err := interp.evalExpression(expr)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			indices[i] = int(val.NumVal)
		}
		val, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		if err := interp.setArray(s.Name, indices, val); err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		return false, nil

	case *parser.WhileStatement:
		cond, err := interp.evalExpression(s.Condition)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		if cond.IsTruthy() {
			interp.whileStack = append(interp.whileStack, whileFrame{loopPC: interp.pc})
			return false, nil
		}
		// Condition false: skip to matching WEND
		depth := 1
		for i := interp.pc + 1; i < len(interp.steps); i++ {
			s := interp.steps[i].stmt
			if _, ok := s.(*parser.WhileStatement); ok {
				depth++
			}
			if _, ok := s.(*parser.WendStatement); ok {
				depth--
				if depth == 0 {
					interp.pc = i + 1
					return true, nil
				}
			}
		}
		return false, &basicError{code: errWhileWithoutWend, lineNum: lineNum}

	case *parser.DefFnStatement:
		if !strings.HasPrefix(s.Name, "FN") {
			return false, &basicError{code: errSyntax, lineNum: lineNum}
		}
		interp.fns[s.Name] = s
		return false, nil

	case *parser.WendStatement:
		if len(interp.whileStack) == 0 {
			return false, &basicError{code: errWendWithoutWhile, lineNum: lineNum}
		}
		frame := interp.whileStack[len(interp.whileStack)-1]
		interp.whileStack = interp.whileStack[:len(interp.whileStack)-1]
		interp.pc = frame.loopPC // jump back to WHILE (it will re-push if truthy)
		return true, nil

	case *parser.RandomizeStatement:
		if s.Seed != nil {
			val, err := interp.evalExpression(s.Seed)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			interp.rng = rand.New(rand.NewSource(int64(val.NumVal)))
		} else {
			interp.rng = rand.New(rand.NewSource(time.Now().UnixNano()))
		}
		return false, nil

	case *parser.ClsStatement:
		fmt.Fprint(interp.output, "\033[2J\033[H")
		interp.col = 0
		return false, nil

	case *parser.ClearStatement:
		interp.vars = make(map[string]Value)
		interp.arrays = make(map[string]*BasicArray)
		interp.fns = make(map[string]*parser.DefFnStatement)
		return false, nil

	case *parser.StopStatement:
		return false, &stopError{lineNum: lineNum}

	case *parser.ErrorStatement:
		val, err := interp.evalExpression(s.Code)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		return false, &basicError{code: int(val.NumVal), lineNum: lineNum}

	case *parser.MidAssignStatement:
		startVal, err := interp.evalExpression(s.Start)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		newVal, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		start := int(startVal.NumVal) - 1 // BASIC is 1-based
		if start < 0 {
			return false, &basicError{code: errIllegalFuncCall, lineNum: lineNum}
		}
		orig := interp.vars[s.Variable].StrVal
		repl := newVal.StrVal
		// Determine replacement length
		maxLen := len(repl)
		if s.Length != nil {
			lenVal, err := interp.evalExpression(s.Length)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			maxLen = int(lenVal.NumVal)
			if maxLen > len(repl) {
				maxLen = len(repl)
			}
		}
		// Build result: keep chars before start, replace up to maxLen, keep rest
		result := []byte(orig)
		for i := 0; i < maxLen && start+i < len(result); i++ {
			result[start+i] = repl[i]
		}
		interp.vars[s.Variable] = StrValue(string(result))
		return false, nil

	case *parser.SwapStatement:
		v1 := interp.vars[s.Var1]
		v2 := interp.vars[s.Var2]
		interp.vars[s.Var1] = v2
		interp.vars[s.Var2] = v1
		return false, nil

	case *parser.LineInputStatement:
		if s.Prompt != "" {
			fmt.Fprint(interp.output, s.Prompt)
		}
		if !interp.scanner.Scan() {
			return false, fmt.Errorf("line %d: LINE INPUT: unexpected end of input", lineNum)
		}
		interp.vars[s.Variable] = StrValue(interp.scanner.Text())
		return false, nil

	case *parser.OnErrorGotoStatement:
		if s.Target == 0 {
			interp.errorHandler = -1
		} else {
			idx := interp.findLineIndex(s.Target)
			if idx < 0 {
				return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
			}
			interp.errorHandler = idx
		}
		return false, nil

	case *parser.ResumeStatement:
		if !interp.inErrorHandler {
			return false, &basicError{code: errResumeWithoutError, lineNum: lineNum}
		}
		interp.inErrorHandler = false
		if s.Next {
			interp.pc = interp.errorPC + 1
			return true, nil
		}
		if s.Target > 0 {
			idx := interp.findLineIndex(s.Target)
			if idx < 0 {
				return false, &basicError{code: errUndefinedLine, lineNum: lineNum}
			}
			interp.pc = idx
			return true, nil
		}
		interp.pc = interp.errorPC
		return true, nil

	case *parser.PrintUsingStatement:
		return interp.execPrintUsing(s, lineNum)

	case *parser.CommonStatement:
		for _, v := range s.Variables {
			interp.commonVars[v] = true
		}
		return false, nil

	case *parser.ChainStatement:
		fnVal, err := interp.evalExpression(s.Filename)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		lineTarget := 0
		if s.LineNum != nil {
			lv, err := interp.evalExpression(s.LineNum)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			lineTarget = int(lv.NumVal)
		}
		// Collect COMMON variables to transfer
		commonVals := make(map[string]Value)
		for name := range interp.commonVars {
			if val, ok := interp.vars[name]; ok {
				commonVals[name] = val
			}
		}
		return false, &ChainSignal{
			Filename:   fnVal.StrVal,
			LineNum:    lineTarget,
			CommonVars: commonVals,
		}

	case *parser.WriteStatement:
		return interp.execWrite(s, lineNum, interp.output)

	case *parser.WriteFileStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		return interp.execWrite(&parser.WriteStatement{Items: s.Items}, lineNum, f.file)

	case *parser.OpenStatement:
		fnVal, err := interp.evalExpression(s.Filename)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		numVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(numVal.NumVal)
		if _, exists := interp.files[fnum]; exists {
			return false, &basicError{code: errFileAlreadyOpen, lineNum: lineNum}
		}
		// Resolve mode — for old-style OPEN, mode comes from ModeExpr
		mode := s.Mode
		if mode == "" && s.ModeExpr != nil {
			mv, err := interp.evalExpression(s.ModeExpr)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			switch strings.ToUpper(mv.StrVal) {
			case "I":
				mode = "INPUT"
			case "O":
				mode = "OUTPUT"
			case "A":
				mode = "APPEND"
			case "R":
				mode = "RANDOM"
			default:
				return false, &basicError{code: errBadFileMode, lineNum: lineNum}
			}
		}
		var flag int
		switch mode {
		case "INPUT":
			flag = os.O_RDONLY
		case "OUTPUT":
			flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		case "APPEND":
			flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		case "RANDOM":
			flag = os.O_RDWR | os.O_CREATE
		}
		file, err := os.OpenFile(fnVal.StrVal, flag, 0644)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		of := &openFile{file: file, mode: mode}
		if mode == "INPUT" {
			of.scanner = bufio.NewScanner(file)
		}
		if mode == "RANDOM" {
			of.recLen = 128 // default record length
			if s.RecLen != nil {
				rlVal, err := interp.evalExpression(s.RecLen)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				of.recLen = int(rlVal.NumVal)
			}
			of.buffer = make([]byte, of.recLen)
			of.recNum = 1
		}
		interp.files[fnum] = of
		return false, nil

	case *parser.CloseStatement:
		if len(s.FileNums) == 0 {
			// CLOSE with no args — close all files
			for k, f := range interp.files {
				f.file.Close()
				delete(interp.files, k)
			}
		} else {
			for _, expr := range s.FileNums {
				numVal, err := interp.evalExpression(expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				fnum := int(numVal.NumVal)
				if f, ok := interp.files[fnum]; ok {
					f.file.Close()
					delete(interp.files, fnum)
				}
			}
		}
		return false, nil

	case *parser.PrintFileStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if len(s.Items) == 0 {
			fmt.Fprintln(f.file)
			return false, nil
		}
		for _, item := range s.Items {
			if item.Expr != nil {
				val, err := interp.evalExpression(item.Expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				fmt.Fprint(f.file, val.PrintString())
			}
			switch item.Separator {
			case ",":
				fmt.Fprint(f.file, strings.Repeat(" ", 14))
			case ";":
				// No spacing
			}
		}
		last := s.Items[len(s.Items)-1]
		if last.Separator == "" {
			fmt.Fprintln(f.file)
		}
		return false, nil

	case *parser.InputFileStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if f.scanner == nil {
			return false, &basicError{code: errBadFileMode, lineNum: lineNum}
		}
		// Read comma-separated values from file, across lines if needed
		var parts []string
		for len(parts) < len(s.Variables) {
			var text string
			if f.hasPending {
				text = f.pendingLine
				f.hasPending = false
			} else if !f.scanner.Scan() {
				return false, &basicError{code: errInputPastEnd, lineNum: lineNum}
			} else {
				text = f.scanner.Text()
			}
			for _, p := range strings.Split(text, ",") {
				parts = append(parts, strings.TrimSpace(p))
			}
		}
		for i, varName := range s.Variables {
			part := parts[i]
			// Strip surrounding quotes if present (WRITE# outputs quoted strings)
			if len(part) >= 2 && part[0] == '"' && part[len(part)-1] == '"' {
				part = part[1 : len(part)-1]
			}
			if strings.HasSuffix(varName, "$") {
				interp.vars[varName] = StrValue(part)
			} else {
				val, err := strconv.ParseFloat(part, 64)
				if err != nil {
					return false, &basicError{code: errTypeMismatch, lineNum: lineNum}
				}
				interp.vars[varName] = NumValue(val)
			}
		}
		return false, nil

	case *parser.LineInputFileStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if f.scanner == nil {
			return false, &basicError{code: errBadFileMode, lineNum: lineNum}
		}
		var text string
		if f.hasPending {
			text = f.pendingLine
			f.hasPending = false
		} else if !f.scanner.Scan() {
			return false, &basicError{code: errInputPastEnd, lineNum: lineNum}
		} else {
			text = f.scanner.Text()
		}
		interp.vars[s.Variable] = StrValue(text)
		return false, nil

	case *parser.OptionBaseStatement:
		interp.optionBase = s.Base
		return false, nil

	case *parser.EraseStatement:
		for _, name := range s.Arrays {
			delete(interp.arrays, name)
		}
		return false, nil

	case *parser.LprintStatement:
		if len(s.Items) == 0 {
			fmt.Fprintln(interp.lprinter)
			return false, nil
		}
		for _, item := range s.Items {
			if item.Expr != nil {
				val, err := interp.evalExpression(item.Expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				fmt.Fprint(interp.lprinter, val.PrintString())
			}
			if item.Separator == "," {
				fmt.Fprint(interp.lprinter, strings.Repeat(" ", 14))
			}
		}
		last := s.Items[len(s.Items)-1]
		if last.Separator == "" {
			fmt.Fprintln(interp.lprinter)
		}
		return false, nil

	case *parser.LprintUsingStatement:
		// Reuse PRINT USING logic but write to lprinter
		ps := &parser.PrintUsingStatement{Format: s.Format, Items: s.Items, TrailingSemicolon: s.TrailingSemicolon}
		savedOutput := interp.output
		interp.output = interp.lprinter
		result, err := interp.execPrintUsing(ps, lineNum)
		interp.output = savedOutput
		return result, err

	case *parser.TronStatement:
		interp.traceOn = true
		return false, nil

	case *parser.TroffStatement:
		interp.traceOn = false
		return false, nil

	case *parser.FieldStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if f.mode != "RANDOM" {
			return false, &basicError{code: errBadFileMode, lineNum: lineNum}
		}
		f.fields = nil
		totalWidth := 0
		for _, fi := range s.Fields {
			wVal, err := interp.evalExpression(fi.Width)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			w := int(wVal.NumVal)
			totalWidth += w
			if totalWidth > f.recLen {
				return false, &basicError{code: errFieldOverflow, lineNum: lineNum}
			}
			f.fields = append(f.fields, fieldAlloc{width: w, variable: fi.Variable})
		}
		return false, nil

	case *parser.LsetStatement:
		val, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		// Get current field width from variable's current value
		old := interp.vars[s.Variable].StrVal
		width := len(old)
		if width == 0 {
			width = len(val.StrVal)
		}
		src := val.StrVal
		if len(src) >= width {
			interp.vars[s.Variable] = StrValue(src[:width])
		} else {
			interp.vars[s.Variable] = StrValue(src + strings.Repeat(" ", width-len(src)))
		}
		return false, nil

	case *parser.RsetStatement:
		val, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		old := interp.vars[s.Variable].StrVal
		width := len(old)
		if width == 0 {
			width = len(val.StrVal)
		}
		src := val.StrVal
		if len(src) >= width {
			interp.vars[s.Variable] = StrValue(src[:width])
		} else {
			interp.vars[s.Variable] = StrValue(strings.Repeat(" ", width-len(src)) + src)
		}
		return false, nil

	case *parser.PutStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if f.mode != "RANDOM" {
			return false, &basicError{code: errBadFileMode, lineNum: lineNum}
		}
		recNum := f.recNum
		if s.Record != nil {
			rv, err := interp.evalExpression(s.Record)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			recNum = int(rv.NumVal)
		}
		// Pack field variables into buffer
		for i := range f.buffer {
			f.buffer[i] = ' '
		}
		offset := 0
		for _, fa := range f.fields {
			src := interp.vars[fa.variable].StrVal
			for j := 0; j < fa.width && offset+j < len(f.buffer); j++ {
				if j < len(src) {
					f.buffer[offset+j] = src[j]
				}
			}
			offset += fa.width
		}
		// Write to file at record position
		fileOffset := int64(recNum-1) * int64(f.recLen)
		_, err = f.file.WriteAt(f.buffer, fileOffset)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		f.recNum = recNum + 1
		return false, nil

	case *parser.GetStatement:
		fnVal, err := interp.evalExpression(s.FileNum)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fnum := int(fnVal.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return false, &basicError{code: errBadFileNumber, lineNum: lineNum}
		}
		if f.mode != "RANDOM" {
			return false, &basicError{code: errBadFileMode, lineNum: lineNum}
		}
		recNum := f.recNum
		if s.Record != nil {
			rv, err := interp.evalExpression(s.Record)
			if err != nil {
				return false, fmt.Errorf("line %d: %w", lineNum, err)
			}
			recNum = int(rv.NumVal)
		}
		// Read from file at record position
		fileOffset := int64(recNum-1) * int64(f.recLen)
		for i := range f.buffer {
			f.buffer[i] = ' '
		}
		f.file.ReadAt(f.buffer, fileOffset)
		// Unpack buffer into field variables
		offset := 0
		for _, fa := range f.fields {
			end := offset + fa.width
			if end > len(f.buffer) {
				end = len(f.buffer)
			}
			interp.vars[fa.variable] = StrValue(string(f.buffer[offset:end]))
			offset += fa.width
		}
		f.recNum = recNum + 1
		return false, nil

	case *parser.PokeStatement:
		return false, nil // stub

	case *parser.WidthStatement:
		return false, nil // stub

	case *parser.NullStatement:
		return false, nil // stub

	default:
		return false, fmt.Errorf("line %d: unknown statement type", lineNum)
	}
}

func (interp *Interpreter) evalExpression(expr parser.Expression) (Value, error) {
	switch e := expr.(type) {
	case *parser.StringLiteral:
		return StrValue(e.Value), nil
	case *parser.NumberLiteral:
		return NumValue(e.Value), nil
	case *parser.VariableExpression:
		if strings.HasPrefix(e.Name, "FN") {
			if fn, ok := interp.fns[e.Name]; ok {
				return interp.callUserFunc(fn, nil)
			}
			return Value{}, fmt.Errorf("undefined function: %s", e.Name)
		}
		// Allow no-arg builtin calls (e.g., RND without parens)
		if builtinFuncs[e.Name] {
			return interp.callBuiltinNoArgs(e.Name)
		}
		if val, ok := interp.vars[e.Name]; ok {
			return val, nil
		}
		// String variables (ending with $) default to ""
		if strings.HasSuffix(e.Name, "$") {
			return StrValue(""), nil
		}
		return NumValue(0), nil
	case *parser.BinaryExpression:
		return interp.evalBinary(e)
	case *parser.UnaryExpression:
		return interp.evalUnary(e)
	case *parser.ArrayAccessExpression:
		// Check built-in functions first
		if result, err, ok := interp.callBuiltinFunc(e.Name, e.Indices); ok {
			return result, err
		}
		// Check user-defined functions (FN prefix)
		if strings.HasPrefix(e.Name, "FN") {
			if fn, ok := interp.fns[e.Name]; ok {
				return interp.callUserFunc(fn, e.Indices)
			}
			return Value{}, fmt.Errorf("undefined function: %s", e.Name)
		}
		// Otherwise array access
		indices := make([]int, len(e.Indices))
		for i, expr := range e.Indices {
			val, err := interp.evalExpression(expr)
			if err != nil {
				return Value{}, err
			}
			indices[i] = int(val.NumVal)
		}
		return interp.getArray(e.Name, indices)
	default:
		return Value{}, fmt.Errorf("unknown expression type")
	}
}

func (interp *Interpreter) evalBinary(e *parser.BinaryExpression) (Value, error) {
	left, err := interp.evalExpression(e.Left)
	if err != nil {
		return Value{}, err
	}
	right, err := interp.evalExpression(e.Right)
	if err != nil {
		return Value{}, err
	}

	// String operations
	if left.IsStr && right.IsStr {
		switch e.Operator {
		case "+":
			return StrValue(left.StrVal + right.StrVal), nil
		case "=":
			return boolVal(left.StrVal == right.StrVal), nil
		case "<>":
			return boolVal(left.StrVal != right.StrVal), nil
		case "<":
			return boolVal(left.StrVal < right.StrVal), nil
		case ">":
			return boolVal(left.StrVal > right.StrVal), nil
		case "<=":
			return boolVal(left.StrVal <= right.StrVal), nil
		case ">=":
			return boolVal(left.StrVal >= right.StrVal), nil
		default:
			return Value{}, fmt.Errorf("operator %s not supported for strings", e.Operator)
		}
	}

	// Logical operators use truthiness, not numeric coercion
	switch e.Operator {
	case "AND":
		return boolVal(left.IsTruthy() && right.IsTruthy()), nil
	case "OR":
		return boolVal(left.IsTruthy() || right.IsTruthy()), nil
	}

	// Numeric operations
	l, err := left.AsNumber()
	if err != nil {
		return Value{}, err
	}
	r, err := right.AsNumber()
	if err != nil {
		return Value{}, err
	}

	switch e.Operator {
	case "+":
		return NumValue(l + r), nil
	case "-":
		return NumValue(l - r), nil
	case "*":
		return NumValue(l * r), nil
	case "/":
		if r == 0 {
			// BASIC-80: "machine infinity with the sign of the numerator is
			// supplied as the result, and execution continues"
			if l >= 0 {
				return NumValue(math.Inf(1)), nil
			}
			return NumValue(math.Inf(-1)), nil
		}
		return NumValue(l / r), nil
	case "^":
		return NumValue(math.Pow(l, r)), nil
	case "\\":
		ri := int64(math.Round(r))
		if ri == 0 {
			if l >= 0 {
				return NumValue(math.Inf(1)), nil
			}
			return NumValue(math.Inf(-1)), nil
		}
		return NumValue(float64(int64(math.Round(l)) / ri)), nil
	case "MOD":
		ri := int64(math.Round(r))
		if ri == 0 {
			return NumValue(0), nil
		}
		return NumValue(float64(int64(math.Round(l)) % ri)), nil
	case "=":
		return boolVal(l == r), nil
	case "<>":
		return boolVal(l != r), nil
	case "<":
		return boolVal(l < r), nil
	case ">":
		return boolVal(l > r), nil
	case "<=":
		return boolVal(l <= r), nil
	case ">=":
		return boolVal(l >= r), nil
	case "XOR":
		return NumValue(float64(int64(math.Round(l)) ^ int64(math.Round(r)))), nil
	case "EQV":
		return NumValue(float64(^(int64(math.Round(l)) ^ int64(math.Round(r))))), nil
	case "IMP":
		return NumValue(float64(^int64(math.Round(l)) | int64(math.Round(r)))), nil
	default:
		return Value{}, fmt.Errorf("unknown operator: %s", e.Operator)
	}
}

func (interp *Interpreter) evalUnary(e *parser.UnaryExpression) (Value, error) {
	operand, err := interp.evalExpression(e.Operand)
	if err != nil {
		return Value{}, err
	}

	switch e.Operator {
	case "-":
		n, err := operand.AsNumber()
		if err != nil {
			return Value{}, err
		}
		return NumValue(-n), nil
	case "NOT":
		if operand.IsTruthy() {
			return NumValue(0), nil
		}
		return NumValue(-1), nil
	default:
		return Value{}, fmt.Errorf("unknown unary operator: %s", e.Operator)
	}
}

// boolVal returns BASIC-80 boolean: -1 for TRUE, 0 for FALSE
func boolVal(b bool) Value {
	if b {
		return NumValue(-1)
	}
	return NumValue(0)
}

func (interp *Interpreter) dimArray(name string, dims []int) *BasicArray {
	size := 1
	for _, d := range dims {
		size *= (d + 1 - interp.optionBase)
	}
	arr := &BasicArray{Dims: dims, Data: make([]Value, size), Base: interp.optionBase}
	interp.arrays[name] = arr
	return arr
}

func (interp *Interpreter) getArray(name string, indices []int) (Value, error) {
	arr, ok := interp.arrays[name]
	if !ok {
		dims := make([]int, len(indices))
		for i := range dims {
			dims[i] = 10
		}
		arr = interp.dimArray(name, dims)
	}
	idx, err := flatIndex(arr, indices)
	if err != nil {
		return Value{}, err
	}
	return arr.Data[idx], nil
}

func (interp *Interpreter) setArray(name string, indices []int, val Value) error {
	arr, ok := interp.arrays[name]
	if !ok {
		dims := make([]int, len(indices))
		for i := range dims {
			dims[i] = 10
		}
		arr = interp.dimArray(name, dims)
	}
	idx, err := flatIndex(arr, indices)
	if err != nil {
		return err
	}
	arr.Data[idx] = val
	return nil
}

func flatIndex(arr *BasicArray, indices []int) (int, error) {
	if len(indices) != len(arr.Dims) {
		return 0, fmt.Errorf("wrong number of dimensions: got %d, want %d", len(indices), len(arr.Dims))
	}
	idx := 0
	multiplier := 1
	for i := len(indices) - 1; i >= 0; i-- {
		if indices[i] < arr.Base || indices[i] > arr.Dims[i] {
			return 0, fmt.Errorf("Subscript out of range")
		}
		idx += (indices[i] - arr.Base) * multiplier
		multiplier *= (arr.Dims[i] + 1 - arr.Base)
	}
	return idx, nil
}

func (interp *Interpreter) findLineIndex(lineNum int) int {
	if idx, ok := interp.lineMap[lineNum]; ok {
		return idx
	}
	return -1
}

func (interp *Interpreter) callUserFunc(fn *parser.DefFnStatement, args []parser.Expression) (Value, error) {
	if len(args) != len(fn.Params) {
		return Value{}, fmt.Errorf("%s: expected %d args, got %d", fn.Name, len(fn.Params), len(args))
	}
	// Evaluate arguments
	argVals := make([]Value, len(args))
	for i, arg := range args {
		val, err := interp.evalExpression(arg)
		if err != nil {
			return Value{}, err
		}
		argVals[i] = val
	}
	// Save old param values, set params
	saved := make(map[string]Value)
	for i, param := range fn.Params {
		if old, ok := interp.vars[param]; ok {
			saved[param] = old
		}
		interp.vars[param] = argVals[i]
	}
	// Evaluate body
	result, err := interp.evalExpression(fn.Body)
	// Restore old values
	for _, param := range fn.Params {
		if old, ok := saved[param]; ok {
			interp.vars[param] = old
		} else {
			delete(interp.vars, param)
		}
	}
	return result, err
}

func (interp *Interpreter) callBuiltinNoArgs(name string) (Value, error) {
	switch name {
	case "RND":
		// RND without parens is equivalent to RND(1)
		interp.lastRnd = interp.rng.Float64()
		return NumValue(interp.lastRnd), nil
	case "INKEY$":
		return interp.evalInkey()
	default:
		return Value{}, fmt.Errorf("%s: missing argument", name)
	}
}

func (interp *Interpreter) evalInkey() (Value, error) {
	f, ok := interp.input.(*os.File)
	if !ok {
		return StrValue(""), nil
	}
	fd := int(f.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return StrValue(""), nil
	}
	defer term.Restore(fd, oldState)

	// Set non-blocking via syscall
	if err := syscall.SetNonblock(fd, true); err != nil {
		return StrValue(""), nil
	}
	defer syscall.SetNonblock(fd, false)

	buf := make([]byte, 1)
	n, _ := f.Read(buf)
	if n == 0 {
		return StrValue(""), nil
	}
	if buf[0] == 0x03 { // Ctrl+C
		return Value{}, fmt.Errorf("interrupted")
	}
	return StrValue(string(buf[:1])), nil
}

var builtinFuncs = map[string]bool{
	"INT": true, "FIX": true, "ABS": true, "SGN": true,
	"SQR": true, "SIN": true, "COS": true, "TAN": true,
	"ATN": true, "LOG": true, "EXP": true, "RND": true,
	"CHR$": true, "ASC": true, "LEN": true, "LEFT$": true, "RIGHT$": true, "MID$": true,
	"STR$": true, "VAL": true, "INSTR": true, "SPACE$": true, "STRING$": true,
	"TAB": true, "SPC": true,
	"INPUT$": true, "INP": true, "POS": true,
	"OCT$": true, "HEX$": true,
	"CINT": true, "CSNG": true, "CDBL": true,
	"EOF": true, "FRE": true, "PEEK": true, "INKEY$": true,
	"LOC": true, "LOF": true, "LPOS": true,
	"CVI": true, "CVS": true, "CVD": true,
	"MKI$": true, "MKS$": true, "MKD$": true,
}

func (interp *Interpreter) callBuiltinFunc(name string, args []parser.Expression) (Value, error, bool) {
	if !builtinFuncs[name] {
		return Value{}, nil, false
	}

	// Multi-arg builtins
	switch name {
	case "LEFT$":
		if len(args) != 2 {
			return Value{}, fmt.Errorf("LEFT$: expected 2 arguments, got %d", len(args)), true
		}
		sVal, err := interp.evalExpression(args[0])
		if err != nil {
			return Value{}, err, true
		}
		nVal, err := interp.evalExpression(args[1])
		if err != nil {
			return Value{}, err, true
		}
		s := sVal.StrVal
		n := int(nVal.NumVal)
		if n < 0 {
			return Value{}, fmt.Errorf("LEFT$: illegal function call (negative length)"), true
		}
		if n > len(s) {
			n = len(s)
		}
		return StrValue(s[:n]), nil, true
	case "RIGHT$":
		if len(args) != 2 {
			return Value{}, fmt.Errorf("RIGHT$: expected 2 arguments, got %d", len(args)), true
		}
		sVal, err := interp.evalExpression(args[0])
		if err != nil {
			return Value{}, err, true
		}
		nVal, err := interp.evalExpression(args[1])
		if err != nil {
			return Value{}, err, true
		}
		s := sVal.StrVal
		n := int(nVal.NumVal)
		if n < 0 {
			return Value{}, fmt.Errorf("RIGHT$: illegal function call (negative length)"), true
		}
		if n > len(s) {
			n = len(s)
		}
		return StrValue(s[len(s)-n:]), nil, true
	case "MID$":
		if len(args) < 2 || len(args) > 3 {
			return Value{}, fmt.Errorf("MID$: expected 2-3 arguments, got %d", len(args)), true
		}
		sVal, err := interp.evalExpression(args[0])
		if err != nil {
			return Value{}, err, true
		}
		pVal, err := interp.evalExpression(args[1])
		if err != nil {
			return Value{}, err, true
		}
		s := sVal.StrVal
		pos := int(pVal.NumVal) - 1 // BASIC-80 MID$ is 1-based
		if pos < 0 {
			pos = 0
		}
		if pos >= len(s) {
			return StrValue(""), nil, true
		}
		n := len(s) - pos // default: rest of string
		if len(args) == 3 {
			nVal, err := interp.evalExpression(args[2])
			if err != nil {
				return Value{}, err, true
			}
			n = int(nVal.NumVal)
		}
		if pos+n > len(s) {
			n = len(s) - pos
		}
		return StrValue(s[pos : pos+n]), nil, true
	case "INSTR":
		if len(args) != 2 {
			return Value{}, fmt.Errorf("INSTR: expected 2 arguments, got %d", len(args)), true
		}
		sVal, err := interp.evalExpression(args[0])
		if err != nil {
			return Value{}, err, true
		}
		tVal, err := interp.evalExpression(args[1])
		if err != nil {
			return Value{}, err, true
		}
		idx := strings.Index(sVal.StrVal, tVal.StrVal)
		if idx < 0 {
			return NumValue(0), nil, true
		}
		return NumValue(float64(idx + 1)), nil, true // 1-based
	case "STRING$":
		if len(args) != 2 {
			return Value{}, fmt.Errorf("STRING$: expected 2 arguments, got %d", len(args)), true
		}
		nVal, err := interp.evalExpression(args[0])
		if err != nil {
			return Value{}, err, true
		}
		cVal, err := interp.evalExpression(args[1])
		if err != nil {
			return Value{}, err, true
		}
		n := int(nVal.NumVal)
		var ch string
		if cVal.IsStr {
			if len(cVal.StrVal) == 0 {
				return StrValue(""), nil, true
			}
			ch = string(cVal.StrVal[0])
		} else {
			ch = string(rune(int(cVal.NumVal)))
		}
		return StrValue(strings.Repeat(ch, n)), nil, true
	}

	// Single-arg builtins
	if len(args) != 1 {
		return Value{}, fmt.Errorf("%s: expected 1 argument, got %d", name, len(args)), true
	}
	val, err := interp.evalExpression(args[0])
	if err != nil {
		return Value{}, err, true
	}

	// String-returning and string-accepting builtins
	switch name {
	case "INPUT$":
		n := int(val.NumVal)
		if n <= 0 {
			return StrValue(""), nil, true
		}
		// Try to put terminal in raw mode (no echo, no line buffering)
		if f, ok := interp.input.(*os.File); ok {
			fd := int(f.Fd())
			if oldState, err := term.MakeRaw(fd); err == nil {
				defer term.Restore(fd, oldState)
			}
		}
		buf := make([]byte, n)
		total := 0
		for total < n {
			nn, err := interp.input.Read(buf[total:])
			for i := 0; i < nn; i++ {
				if buf[total+i] == 0x03 { // Ctrl+C
					return Value{}, fmt.Errorf("interrupted"), true
				}
			}
			total += nn
			if err != nil {
				break
			}
		}
		return StrValue(string(buf[:total])), nil, true
	case "INP":
		// INP(port) — I/O port read, not applicable; return 0
		return NumValue(0), nil, true
	case "POS":
		// POS(x) — current cursor column (argument ignored)
		return NumValue(float64(interp.col)), nil, true
	case "OCT$":
		return StrValue(strconv.FormatInt(int64(int(val.NumVal)), 8)), nil, true
	case "HEX$":
		return StrValue(strings.ToUpper(strconv.FormatInt(int64(int(val.NumVal)), 16))), nil, true
	case "CINT":
		return NumValue(float64(int(math.Round(val.NumVal)))), nil, true
	case "CSNG", "CDBL":
		return NumValue(val.NumVal), nil, true
	case "EOF":
		fnum := int(val.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return Value{}, fmt.Errorf("Bad file number"), true
		}
		if f.scanner == nil {
			return NumValue(0), nil, true
		}
		// Peek: try to scan; if fails, we're at EOF
		atEOF := !f.scanner.Scan()
		if atEOF {
			return NumValue(-1), nil, true // TRUE
		}
		// We consumed a line — we need to "un-scan" it.
		// Buffer the scanned text for the next INPUT# to use.
		f.pendingLine = f.scanner.Text()
		f.hasPending = true
		return NumValue(0), nil, true // FALSE
	case "FRE":
		return NumValue(65536), nil, true // stub: return large value
	case "PEEK":
		return NumValue(0), nil, true // stub
	case "LPOS":
		return NumValue(0), nil, true // stub: printer position
	case "LOC":
		fnum := int(val.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return Value{}, fmt.Errorf("Bad file number"), true
		}
		if f.mode == "RANDOM" {
			return NumValue(float64(f.recNum - 1)), nil, true
		}
		pos, _ := f.file.Seek(0, io.SeekCurrent)
		return NumValue(float64(pos / 128)), nil, true
	case "LOF":
		fnum := int(val.NumVal)
		f, ok := interp.files[fnum]
		if !ok {
			return Value{}, fmt.Errorf("Bad file number"), true
		}
		info, err := f.file.Stat()
		if err != nil {
			return NumValue(0), nil, true
		}
		return NumValue(float64(info.Size())), nil, true
	case "CVI":
		// Convert 2-byte string to integer
		s := val.StrVal
		if len(s) < 2 {
			s = s + strings.Repeat("\x00", 2-len(s))
		}
		v := int16(s[0]) | int16(s[1])<<8
		return NumValue(float64(v)), nil, true
	case "CVS":
		// Convert 4-byte string to single-precision float
		s := val.StrVal
		if len(s) < 4 {
			s = s + strings.Repeat("\x00", 4-len(s))
		}
		bits := uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24
		return NumValue(float64(math.Float32frombits(bits))), nil, true
	case "CVD":
		// Convert 8-byte string to double-precision float
		s := val.StrVal
		if len(s) < 8 {
			s = s + strings.Repeat("\x00", 8-len(s))
		}
		bits := uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
			uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
		return NumValue(math.Float64frombits(bits)), nil, true
	case "MKI$":
		// Convert integer to 2-byte string
		v := int16(val.NumVal)
		return StrValue(string([]byte{byte(v), byte(v >> 8)})), nil, true
	case "MKS$":
		// Convert single-precision to 4-byte string
		bits := math.Float32bits(float32(val.NumVal))
		return StrValue(string([]byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)})), nil, true
	case "MKD$":
		// Convert double-precision to 8-byte string
		bits := math.Float64bits(val.NumVal)
		return StrValue(string([]byte{
			byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24),
			byte(bits >> 32), byte(bits >> 40), byte(bits >> 48), byte(bits >> 56),
		})), nil, true
	case "CHR$":
		return StrValue(string(rune(int(val.NumVal)))), nil, true
	case "ASC":
		if !val.IsStr || len(val.StrVal) == 0 {
			return Value{}, fmt.Errorf("ASC: illegal function call (empty string)"), true
		}
		return NumValue(float64(val.StrVal[0])), nil, true
	case "LEN":
		return NumValue(float64(len(val.StrVal))), nil, true
	case "STR$":
		n := val.NumVal
		s := strconv.FormatFloat(n, 'f', -1, 64)
		if n >= 0 {
			s = " " + s // BASIC-80: leading space for positive numbers
		}
		return StrValue(s), nil, true
	case "VAL":
		s := strings.TrimSpace(val.StrVal)
		if s == "" {
			return NumValue(0), nil, true
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return NumValue(0), nil, true // VAL returns 0 for non-numeric strings
		}
		return NumValue(n), nil, true
	case "SPACE$":
		return StrValue(strings.Repeat(" ", int(val.NumVal))), nil, true
	case "SPC":
		n := int(val.NumVal)
		if n < 0 {
			n = 0
		}
		return StrValue(strings.Repeat(" ", n)), nil, true
	case "TAB":
		n := int(val.NumVal) - 1 // TAB is 1-based
		if n < 0 {
			n = 0
		}
		spaces := 0
		if n > interp.col {
			spaces = n - interp.col
		}
		return StrValue(strings.Repeat(" ", spaces)), nil, true
	}

	x := val.NumVal
	var result float64
	switch name {
	case "INT":
		result = math.Floor(x)
	case "FIX":
		result = math.Trunc(x)
	case "ABS":
		result = math.Abs(x)
	case "SGN":
		if x < 0 {
			result = -1
		} else if x > 0 {
			result = 1
		} else {
			result = 0
		}
	case "SQR":
		if x < 0 {
			return Value{}, fmt.Errorf("SQR: illegal function call (negative argument)"), true
		}
		result = math.Sqrt(x)
	case "SIN":
		result = math.Sin(x)
	case "COS":
		result = math.Cos(x)
	case "TAN":
		result = math.Tan(x)
	case "ATN":
		result = math.Atan(x)
	case "LOG":
		if x <= 0 {
			return Value{}, fmt.Errorf("LOG: illegal function call (non-positive argument)"), true
		}
		result = math.Log(x)
	case "EXP":
		result = math.Exp(x)
	case "RND":
		if x < 0 {
			// Negative: reseed with argument, return first value
			interp.rng = rand.New(rand.NewSource(int64(x)))
			interp.lastRnd = interp.rng.Float64()
		} else if x == 0 {
			// Zero: return last generated value
			// (lastRnd is 0 if RND hasn't been called yet)
		} else {
			// Positive: return next random number
			interp.lastRnd = interp.rng.Float64()
		}
		result = interp.lastRnd
	}
	return NumValue(result), nil, true
}

// execWrite implements WRITE — outputs comma-delimited values, strings in quotes
func (interp *Interpreter) execWrite(s *parser.WriteStatement, lineNum int, w io.Writer) (bool, error) {
	for i, item := range s.Items {
		if i > 0 {
			fmt.Fprint(w, ",")
		}
		val, err := interp.evalExpression(item)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		if val.IsStr {
			fmt.Fprintf(w, "%q", val.StrVal)
		} else {
			fmt.Fprint(w, val.String())
		}
	}
	fmt.Fprintln(w)
	if w == interp.output {
		interp.col = 0
		interp.syncCol()
	}
	return false, nil
}

// execPrintUsing implements PRINT USING format$; expr1; expr2; ...
// Format characters:
//   # = digit position, . = decimal point, , = thousands separator
//   + = leading/trailing sign, - = trailing negative sign
//   ** = leading asterisks, $$ = leading dollar, **$ = both
//   ^^^^ = scientific notation
//   ! = first char of string, \ \ = fixed-width string, & = full string
func (interp *Interpreter) execPrintUsing(s *parser.PrintUsingStatement, lineNum int) (bool, error) {
	fmtVal, err := interp.evalExpression(s.Format)
	if err != nil {
		return false, fmt.Errorf("line %d: %w", lineNum, err)
	}
	format := fmtVal.StrVal

	vals := make([]Value, len(s.Items))
	for i, item := range s.Items {
		v, err := interp.evalExpression(item)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		vals[i] = v
	}

	vi := 0 // index into vals, cycles if more format fields than values
	result := &strings.Builder{}
	i := 0
	for i < len(format) {
		ch := format[i]

		// String format: !
		if ch == '!' {
			if vi < len(vals) {
				s := vals[vi].StrVal
				if len(s) > 0 {
					result.WriteByte(s[0])
				} else {
					result.WriteByte(' ')
				}
				vi++
			}
			i++
			continue
		}

		// String format: & (full string)
		if ch == '&' {
			if vi < len(vals) {
				result.WriteString(vals[vi].StrVal)
				vi++
			}
			i++
			continue
		}

		// String format: \ spaces \ (fixed width)
		if ch == '\\' {
			width := 2 // minimum width (the two backslashes)
			j := i + 1
			for j < len(format) && format[j] == ' ' {
				j++
				width++
			}
			if j < len(format) && format[j] == '\\' {
				j++
				if vi < len(vals) {
					s := vals[vi].StrVal
					if len(s) >= width {
						result.WriteString(s[:width])
					} else {
						result.WriteString(s)
						result.WriteString(strings.Repeat(" ", width-len(s)))
					}
					vi++
				}
				i = j
				continue
			}
		}

		// Numeric format: starts with #, +, -, ., or *
		if ch == '#' || ch == '+' || ch == '-' || ch == '*' || ch == '$' {
			field := interp.parseNumericField(format, i)
			if field.width > 0 {
				if vi < len(vals) {
					result.WriteString(interp.formatNumber(vals[vi], field))
					vi++
				}
				i = field.endPos
				continue
			}
		}

		// Check for lone . starting a numeric format like .###
		if ch == '.' && i+1 < len(format) && format[i+1] == '#' {
			field := interp.parseNumericField(format, i)
			if field.width > 0 {
				if vi < len(vals) {
					result.WriteString(interp.formatNumber(vals[vi], field))
					vi++
				}
				i = field.endPos
				continue
			}
		}

		// Literal character
		if ch == '_' && i+1 < len(format) {
			// _ = literal next character
			result.WriteByte(format[i+1])
			i += 2
			continue
		}
		result.WriteByte(ch)
		i++
	}

	fmt.Fprint(interp.output, result.String())
	if s.TrailingSemicolon {
		interp.col += len(result.String())
		interp.syncCol()
	} else {
		fmt.Fprintln(interp.output)
		interp.col = 0
	}
	return false, nil
}

type numField struct {
	width      int  // total field width
	decimals   int  // digits after decimal point (-1 = no decimal)
	leadPlus   bool // + at start
	trailPlus  bool // + at end
	trailMinus bool // - at end
	comma      bool // thousands separator
	dollar     bool // leading $
	asterisk   bool // fill with *
	scientific bool // ^^^^ exponent
	endPos     int  // position after this field in format string
}

func (interp *Interpreter) parseNumericField(format string, start int) numField {
	f := numField{decimals: -1}
	i := start

	// Leading + or -
	if i < len(format) && format[i] == '+' {
		f.leadPlus = true
		i++
	}

	// ** or **$ or $$
	if i+1 < len(format) && format[i] == '*' && format[i+1] == '*' {
		f.asterisk = true
		f.width += 2
		i += 2
		if i < len(format) && format[i] == '$' {
			f.dollar = true
			f.width++
			i++
		}
	} else if i+1 < len(format) && format[i] == '$' && format[i+1] == '$' {
		f.dollar = true
		f.width += 2
		i += 2
	}

	// # digits before decimal, with optional commas
	for i < len(format) {
		if format[i] == '#' {
			f.width++
			i++
		} else if format[i] == ',' {
			f.comma = true
			f.width++
			i++
		} else {
			break
		}
	}

	// Decimal point and decimals
	if i < len(format) && format[i] == '.' {
		f.decimals = 0
		f.width++ // the dot itself
		i++
		for i < len(format) && format[i] == '#' {
			f.decimals++
			f.width++
			i++
		}
	}

	// ^^^^ for scientific notation
	if i+3 < len(format) && format[i:i+4] == "^^^^" {
		f.scientific = true
		f.width += 4
		i += 4
	}

	// Trailing sign
	if i < len(format) && format[i] == '+' {
		f.trailPlus = true
		f.width++
		i++
	} else if i < len(format) && format[i] == '-' {
		f.trailMinus = true
		f.width++
		i++
	}

	f.endPos = i
	if f.leadPlus {
		f.width++
	}
	return f
}

func (interp *Interpreter) formatNumber(val Value, f numField) string {
	n := val.NumVal
	negative := n < 0
	if negative {
		n = -n
	}

	if f.scientific {
		prec := f.decimals
		if prec < 0 {
			prec = 2
		}
		s := strconv.FormatFloat(val.NumVal, 'E', prec, 64)
		totalWidth := f.width
		if len(s) < totalWidth {
			s = strings.Repeat(" ", totalWidth-len(s)) + s
		}
		return s
	}

	prec := f.decimals
	if prec < 0 {
		prec = 0
	}
	numStr := strconv.FormatFloat(n, 'f', prec, 64)

	// Add commas if requested
	if f.comma {
		parts := strings.SplitN(numStr, ".", 2)
		intPart := parts[0]
		// Insert commas from right
		var commaStr strings.Builder
		for j, ch := range intPart {
			pos := len(intPart) - j
			if pos != len(intPart) && pos%3 == 0 {
				commaStr.WriteByte(',')
			}
			commaStr.WriteRune(ch)
		}
		numStr = commaStr.String()
		if len(parts) > 1 {
			numStr += "." + parts[1]
		}
	}

	// Build prefix/suffix for sign
	prefix := ""
	suffix := ""
	if f.leadPlus {
		if negative {
			prefix = "-"
		} else {
			prefix = "+"
		}
	} else if f.trailPlus {
		if negative {
			suffix = "-"
		} else {
			suffix = "+"
		}
	} else if f.trailMinus {
		if negative {
			suffix = "-"
		} else {
			suffix = " "
		}
	} else if negative {
		prefix = "-"
	}

	if f.dollar {
		prefix = "$" + prefix
	}

	body := prefix + numStr + suffix
	totalWidth := f.width

	if len(body) < totalWidth {
		if f.asterisk {
			body = strings.Repeat("*", totalWidth-len(body)) + body
		} else {
			body = strings.Repeat(" ", totalWidth-len(body)) + body
		}
	}

	return body
}
