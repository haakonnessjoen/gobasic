package interpreter

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"

	"gobasic/parser"
)

type Interpreter struct {
	program *parser.Program
	lines   map[int]*parser.Line
	order   []int
	pc      int
	output  io.Writer
}

func New(program *parser.Program) *Interpreter {
	interp := &Interpreter{
		program: program,
		lines:   make(map[int]*parser.Line),
		output:  os.Stdout,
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

func (interp *Interpreter) Run() error {
	return interp.RunWithLimit(0)
}

// RunWithLimit executes the program. If maxSteps > 0, it stops after that many steps.
func (interp *Interpreter) RunWithLimit(maxSteps int) error {
	if len(interp.order) == 0 {
		return nil
	}

	interp.pc = 0
	steps := 0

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
		val, err := interp.evalExpression(s.Value)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		fmt.Fprintln(interp.output, val)
		return false, nil

	case *parser.GotoStatement:
		idx := interp.findLineIndex(s.Target)
		if idx < 0 {
			return false, fmt.Errorf("line %d: GOTO target %d not found", lineNum, s.Target)
		}
		interp.pc = idx
		return true, nil

	default:
		return false, fmt.Errorf("line %d: unknown statement type", lineNum)
	}
}

func (interp *Interpreter) evalExpression(expr parser.Expression) (string, error) {
	switch e := expr.(type) {
	case *parser.StringLiteral:
		return e.Value, nil
	case *parser.NumberLiteral:
		if e.Value == float64(int(e.Value)) {
			return strconv.Itoa(int(e.Value)), nil
		}
		return strconv.FormatFloat(e.Value, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("unknown expression type")
	}
}

func (interp *Interpreter) findLineIndex(lineNum int) int {
	for i, n := range interp.order {
		if n == lineNum {
			return i
		}
	}
	return -1
}
