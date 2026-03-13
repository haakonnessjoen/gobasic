package interpreter

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"

	"gobasic/parser"
)

type BasicArray struct {
	Dims []int
	Data []Value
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

type Interpreter struct {
	program  *parser.Program
	lines    map[int]*parser.Line
	order    []int
	pc       int
	output   io.Writer
	input    io.Reader
	scanner  *bufio.Scanner
	vars      map[string]Value
	arrays    map[string]*BasicArray
	fns       map[string]*parser.DefFnStatement
	rng       *rand.Rand
	forStack   []forFrame
	whileStack []whileFrame
	callStack  []int
	col       int
	dataList  []Value
	dataPtr   int
}

func New(program *parser.Program) *Interpreter {
	interp := &Interpreter{
		program: program,
		lines:   make(map[int]*parser.Line),
		output:  os.Stdout,
		input:   os.Stdin,
		vars:    make(map[string]Value),
		arrays:  make(map[string]*BasicArray),
		fns:     make(map[string]*parser.DefFnStatement),
		rng:     rand.New(rand.NewSource(0)),
	}

	for _, line := range program.Lines {
		interp.lines[line.Number] = line
		interp.order = append(interp.order, line.Number)
	}
	sort.Ints(interp.order)

	return interp
}

func (interp *Interpreter) SetOutput(w io.Writer) {
	interp.output = w
}

func (interp *Interpreter) SetInput(r io.Reader) {
	interp.input = r
}

func (interp *Interpreter) Run() error {
	return interp.RunWithLimit(0)
}

// RunWithLimit executes the program. If maxSteps > 0, it stops after that many steps.
func (interp *Interpreter) RunWithLimit(maxSteps int) error {
	if len(interp.order) == 0 {
		return nil
	}

	interp.scanner = bufio.NewScanner(interp.input)
	interp.pc = 0
	steps := 0

	// Pre-execution: collect all DATA values
	interp.dataList = nil
	interp.dataPtr = 0
	for _, lineNum := range interp.order {
		line := interp.lines[lineNum]
		if ds, ok := line.Statement.(*parser.DataStatement); ok {
			for _, expr := range ds.Values {
				val, err := interp.evalExpression(expr)
				if err != nil {
					return fmt.Errorf("line %d: DATA: %w", lineNum, err)
				}
				interp.dataList = append(interp.dataList, val)
			}
		}
	}

	for interp.pc < len(interp.order) {
		if maxSteps > 0 {
			steps++
			if steps > maxSteps {
				return nil
			}
		}

		lineNum := interp.order[interp.pc]
		line := interp.lines[lineNum]

		jumped, err := interp.execStatement(line.Statement, lineNum)
		if err != nil {
			return err
		}

		if !jumped {
			interp.pc++
		}
	}

	return nil
}

func (interp *Interpreter) execStatement(stmt parser.Statement, lineNum int) (jumped bool, err error) {
	switch s := stmt.(type) {
	case *parser.PrintStatement:
		if len(s.Items) == 0 {
			fmt.Fprintln(interp.output)
			interp.col = 0
			return false, nil
		}
		for _, item := range s.Items {
			if item.Expr != nil {
				val, err := interp.evalExpression(item.Expr)
				if err != nil {
					return false, fmt.Errorf("line %d: %w", lineNum, err)
				}
				str := val.String()
				fmt.Fprint(interp.output, str)
				interp.col += len(str)
			}
			switch item.Separator {
			case ",":
				spaces := 14 - (interp.col % 14)
				fmt.Fprint(interp.output, strings.Repeat(" ", spaces))
				interp.col += spaces
			case ";":
				// No spacing
			}
		}
		last := s.Items[len(s.Items)-1]
		if last.Separator == "" {
			fmt.Fprintln(interp.output)
			interp.col = 0
		}
		return false, nil

	case *parser.GotoStatement:
		idx := interp.findLineIndex(s.Target)
		if idx < 0 {
			return false, fmt.Errorf("line %d: GOTO target %d not found", lineNum, s.Target)
		}
		interp.pc = idx
		return true, nil

	case *parser.IfStatement:
		cond, err := interp.evalExpression(s.Condition)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		if cond.IsTruthy() {
			return interp.execStatement(s.Consequent, lineNum)
		} else if s.Alternative != nil {
			return interp.execStatement(s.Alternative, lineNum)
		}
		return false, nil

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
			return false, fmt.Errorf("line %d: NEXT without FOR", lineNum)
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
				return false, fmt.Errorf("line %d: NEXT %s without matching FOR", lineNum, s.Variable)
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

		// Read line
		if !interp.scanner.Scan() {
			return false, fmt.Errorf("line %d: INPUT: unexpected end of input", lineNum)
		}
		text := interp.scanner.Text()

		// If variable name ends with $, store as string; otherwise try number
		if strings.HasSuffix(s.Variable, "$") {
			interp.vars[s.Variable] = StrValue(text)
		} else {
			val, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return false, fmt.Errorf("line %d: INPUT: invalid number: %s", lineNum, text)
			}
			interp.vars[s.Variable] = NumValue(val)
		}
		return false, nil

	case *parser.GosubStatement:
		idx := interp.findLineIndex(s.Target)
		if idx < 0 {
			return false, fmt.Errorf("line %d: GOSUB target %d not found", lineNum, s.Target)
		}
		interp.callStack = append(interp.callStack, interp.pc+1)
		interp.pc = idx
		return true, nil

	case *parser.ReturnStatement:
		if len(interp.callStack) == 0 {
			return false, fmt.Errorf("line %d: RETURN without GOSUB", lineNum)
		}
		returnPC := interp.callStack[len(interp.callStack)-1]
		interp.callStack = interp.callStack[:len(interp.callStack)-1]
		interp.pc = returnPC
		return true, nil

	case *parser.EndStatement:
		interp.pc = len(interp.order) // jump past end
		return true, nil

	case *parser.RemStatement:
		return false, nil

	case *parser.ReadStatement:
		for _, varName := range s.Variables {
			if interp.dataPtr >= len(interp.dataList) {
				return false, fmt.Errorf("line %d: READ: out of data", lineNum)
			}
			interp.vars[varName] = interp.dataList[interp.dataPtr]
			interp.dataPtr++
		}
		return false, nil

	case *parser.DataStatement:
		// No-op at runtime — data already collected
		return false, nil

	case *parser.RestoreStatement:
		interp.dataPtr = 0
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
				return false, fmt.Errorf("line %d: ON...GOTO target %d not found", lineNum, target)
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
				return false, fmt.Errorf("line %d: ON...GOSUB target %d not found", lineNum, target)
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
		for i := interp.pc + 1; i < len(interp.order); i++ {
			stmt := interp.lines[interp.order[i]].Statement
			if _, ok := stmt.(*parser.WhileStatement); ok {
				depth++
			}
			if _, ok := stmt.(*parser.WendStatement); ok {
				depth--
				if depth == 0 {
					interp.pc = i + 1
					return true, nil
				}
			}
		}
		return false, fmt.Errorf("line %d: WHILE without WEND", lineNum)

	case *parser.DefFnStatement:
		if !strings.HasPrefix(s.Name, "FN") {
			return false, fmt.Errorf("line %d: DEF function name must start with FN", lineNum)
		}
		interp.fns[s.Name] = s
		return false, nil

	case *parser.WendStatement:
		if len(interp.whileStack) == 0 {
			return false, fmt.Errorf("line %d: WEND without WHILE", lineNum)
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
			interp.rng = rand.New(rand.NewSource(0))
		}
		return false, nil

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
		if val, ok := interp.vars[e.Name]; ok {
			return val, nil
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
			return Value{}, fmt.Errorf("division by zero")
		}
		return NumValue(l / r), nil
	case "^":
		return NumValue(math.Pow(l, r)), nil
	case "\\":
		ri := int64(math.Round(r))
		if ri == 0 {
			return Value{}, fmt.Errorf("division by zero")
		}
		return NumValue(float64(int64(math.Round(l)) / ri)), nil
	case "MOD":
		ri := int64(math.Round(r))
		if ri == 0 {
			return Value{}, fmt.Errorf("division by zero")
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
		size *= (d + 1)
	}
	arr := &BasicArray{Dims: dims, Data: make([]Value, size)}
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
		if indices[i] < 0 || indices[i] > arr.Dims[i] {
			return 0, fmt.Errorf("subscript out of range: %d (max %d)", indices[i], arr.Dims[i])
		}
		idx += indices[i] * multiplier
		multiplier *= (arr.Dims[i] + 1)
	}
	return idx, nil
}

func (interp *Interpreter) findLineIndex(lineNum int) int {
	for i, n := range interp.order {
		if n == lineNum {
			return i
		}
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

var builtinFuncs = map[string]bool{
	"INT": true, "FIX": true, "ABS": true, "SGN": true,
	"SQR": true, "SIN": true, "COS": true, "TAN": true,
	"ATN": true, "LOG": true, "EXP": true, "RND": true,
}

func (interp *Interpreter) callBuiltinFunc(name string, args []parser.Expression) (Value, error, bool) {
	if !builtinFuncs[name] {
		return Value{}, nil, false
	}
	if len(args) != 1 {
		return Value{}, fmt.Errorf("%s: expected 1 argument, got %d", name, len(args)), true
	}
	val, err := interp.evalExpression(args[0])
	if err != nil {
		return Value{}, err, true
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
		result = math.Log(x)
	case "EXP":
		result = math.Exp(x)
	case "RND":
		result = interp.rng.Float64()
	}
	return NumValue(result), nil, true
}
