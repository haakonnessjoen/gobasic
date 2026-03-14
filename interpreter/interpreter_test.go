package interpreter

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"gobasic/parser"
)

func runProgram(t *testing.T, source string, maxSteps int) string {
	t.Helper()
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	if program == nil {
		t.Fatal("no program produced")
	}

	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(maxSteps)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	return buf.String()
}

func TestPrintString(t *testing.T) {
	out := runProgram(t, "10 PRINT \"Hello world\"\n", 100)
	if out != "Hello world\n" {
		t.Errorf("got %q, want %q", out, "Hello world\n")
	}
}

func TestPrintNumber(t *testing.T) {
	out := runProgram(t, "10 PRINT 42\n", 100)
	if out != " 42 \n" {
		t.Errorf("got %q, want %q", out, " 42 \\n")
	}
}

func TestPrintDecimal(t *testing.T) {
	out := runProgram(t, "10 PRINT 3.14\n", 100)
	if out != " 3.14 \n" {
		t.Errorf("got %q, want %q", out, " 3.14 \\n")
	}
}

func TestGotoLoop(t *testing.T) {
	out := runProgram(t, "10 PRINT \"Hello\"\n20 GOTO 10\n", 5)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	// With maxSteps=5, we get 3 prints (print, goto, print, goto, print = 5 steps, 3 prints)
	// Actually: step1=print, step2=goto, step3=print, step4=goto, step5=print → 3 "Hello"
	for _, line := range lines {
		if line != "Hello" {
			t.Errorf("unexpected output line: %q", line)
		}
	}
	if len(lines) < 2 {
		t.Errorf("expected at least 2 lines of output from GOTO loop, got %d", len(lines))
	}
}

func TestLineOrder(t *testing.T) {
	// Lines should execute in numeric order regardless of source order
	out := runProgram(t, "20 PRINT \"second\"\n10 PRINT \"first\"\n", 100)
	if out != "first\nsecond\n" {
		t.Errorf("got %q, want %q", out, "first\nsecond\n")
	}
}

func TestArithmetic(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"10 PRINT 2 + 3\n", " 5 \n"},
		{"10 PRINT 10 - 4\n", " 6 \n"},
		{"10 PRINT 3 * 7\n", " 21 \n"},
		{"10 PRINT 15 / 3\n", " 5 \n"},
		{"10 PRINT 2 + 3 * 4\n", " 14 \n"},
		{"10 PRINT (2 + 3) * 4\n", " 20 \n"},
		{"10 PRINT -5 + 10\n", " 5 \n"},
		{"10 PRINT 10 / 3\n", " 3.3333333333333335 \n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}

func TestStringConcat(t *testing.T) {
	out := runProgram(t, "10 PRINT \"Hello\" + \" \" + \"world\"\n", 100)
	if out != "Hello world\n" {
		t.Errorf("got %q, want %q", out, "Hello world\n")
	}
}

func TestLetAndPrint(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"10 LET X = 42\n20 PRINT X\n", " 42 \n"},
		{"10 LET X = 10\n20 LET X = X + 5\n30 PRINT X\n", " 15 \n"},
		{"10 X = 7\n20 PRINT X\n", " 7 \n"}, // implicit LET
		{"10 LET A = 3\n20 LET B = 4\n30 PRINT A + B\n", " 7 \n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}

func TestStringVariables(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`10 LET A$ = "Hello"` + "\n" + `20 PRINT A$` + "\n", "Hello\n"},
		{`10 A$ = "Hello"` + "\n" + `20 B$ = " world"` + "\n" + `30 PRINT A$ + B$` + "\n", "Hello world\n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}

func TestIfThen(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"10 IF 1 THEN PRINT \"yes\"\n", "yes\n"},
		{"10 IF 0 THEN PRINT \"yes\"\n", ""},
		{"10 LET X = 5\n20 IF X > 3 THEN PRINT \"big\"\n", "big\n"},
		{"10 IF 0 THEN PRINT \"yes\" ELSE PRINT \"no\"\n", "no\n"},
		{"10 IF 1 THEN PRINT \"yes\" ELSE PRINT \"no\"\n", "yes\n"},
		{"10 IF 1 THEN GOTO 30\n20 PRINT \"skip\"\n30 PRINT \"here\"\n", "here\n"},
	}
	for _, tt := range tests {
		out := runProgram(t, tt.source, 100)
		if out != tt.want {
			t.Errorf("source %q: got %q, want %q", tt.source, out, tt.want)
		}
	}
}

func TestInput(t *testing.T) {
	source := "10 INPUT X\n20 PRINT X\n"
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	var outBuf bytes.Buffer
	inBuf := strings.NewReader("42\n")

	interp := New(program)
	interp.SetOutput(&outBuf)
	interp.SetInput(inBuf)
	err := interp.RunWithLimit(100)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := outBuf.String(); got != "?  42 \n" {
		t.Errorf("got %q, want %q", got, "?  42 \\n")
	}
}

func TestInputWithPrompt(t *testing.T) {
	source := `10 INPUT "Enter name"; N$` + "\n" + `20 PRINT N$` + "\n"
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	var outBuf bytes.Buffer
	inBuf := strings.NewReader("Alice\n")

	interp := New(program)
	interp.SetOutput(&outBuf)
	interp.SetInput(inBuf)
	err := interp.RunWithLimit(100)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := outBuf.String(); got != "Enter name? Alice\n" {
		t.Errorf("got %q, want %q", got, "Enter name? Alice\n")
	}
}

func TestForNext(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			"simple count",
			"10 FOR I = 1 TO 3\n20 PRINT I\n30 NEXT I\n",
			" 1 \n 2 \n 3 \n",
		},
		{
			"step 2",
			"10 FOR I = 0 TO 6 STEP 2\n20 PRINT I\n30 NEXT I\n",
			" 0 \n 2 \n 4 \n 6 \n",
		},
		{
			"countdown",
			"10 FOR I = 3 TO 1 STEP -1\n20 PRINT I\n30 NEXT I\n",
			" 3 \n 2 \n 1 \n",
		},
		{
			"nested",
			"10 FOR I = 1 TO 2\n20 FOR J = 1 TO 2\n30 PRINT I * 10 + J\n40 NEXT J\n50 NEXT I\n",
			" 11 \n 12 \n 21 \n 22 \n",
		},
		{
			"next without var",
			"10 FOR I = 1 TO 3\n20 PRINT I\n30 NEXT\n",
			" 1 \n 2 \n 3 \n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := runProgram(t, tt.source, 1000)
			if out != tt.want {
				t.Errorf("got %q, want %q", out, tt.want)
			}
		})
	}
}

func TestGosubReturn(t *testing.T) {
	source := `10 PRINT "start"
20 GOSUB 100
30 PRINT "back"
40 END
100 PRINT "sub"
110 RETURN
`
	out := runProgram(t, source, 1000)
	if out != "start\nsub\nback\n" {
		t.Errorf("got %q, want %q", out, "start\nsub\nback\n")
	}
}

func TestNestedGosub(t *testing.T) {
	source := `10 GOSUB 100
20 PRINT "done"
30 END
100 PRINT "A"
110 GOSUB 200
120 PRINT "A2"
130 RETURN
200 PRINT "B"
210 RETURN
`
	out := runProgram(t, source, 1000)
	if out != "A\nB\nA2\ndone\n" {
		t.Errorf("got %q, want %q", out, "A\nB\nA2\ndone\n")
	}
}

func TestEnd(t *testing.T) {
	source := "10 PRINT \"hello\"\n20 END\n30 PRINT \"unreachable\"\n"
	out := runProgram(t, source, 100)
	if out != "hello\n" {
		t.Errorf("got %q, want %q", out, "hello\n")
	}
}

func TestIntegrationCountdown(t *testing.T) {
	source := `10 LET N = 5
20 IF N = 0 THEN GOTO 60
30 PRINT N
40 LET N = N - 1
50 GOTO 20
60 PRINT "Liftoff!"
`
	out := runProgram(t, source, 1000)
	want := " 5 \n 4 \n 3 \n 2 \n 1 \nLiftoff!\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestIntegrationForWithGosub(t *testing.T) {
	source := `10 FOR I = 1 TO 3
20 GOSUB 100
30 NEXT I
40 END
100 PRINT I * I
110 RETURN
`
	out := runProgram(t, source, 1000)
	want := " 1 \n 4 \n 9 \n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestPrintSemicolon(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\";\"B\";\"C\"\n", 100)
	if out != "ABC\n" {
		t.Errorf("got %q, want %q", out, "ABC\n")
	}
}

func TestPrintTrailingSemicolon(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\";\n20 PRINT \"B\"\n", 100)
	if out != "AB\n" {
		t.Errorf("got %q, want %q", out, "AB\n")
	}
}

func TestPrintCommaZones(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\",\"B\"\n", 100)
	// "A" at col 0, then comma pads to col 14, then "B", then newline
	want := "A             B\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestPrintBare(t *testing.T) {
	out := runProgram(t, "10 PRINT\n", 100)
	if out != "\n" {
		t.Errorf("got %q, want %q", out, "\n")
	}
}

func TestPrintMultipleExpressions(t *testing.T) {
	out := runProgram(t, "10 LET X = 5\n20 PRINT \"X =\";X\n", 100)
	if out != "X = 5 \n" {
		t.Errorf("got %q, want %q", out, "X = 5 \\n")
	}
}

func TestPrintTrailingComma(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\",\n20 PRINT \"B\"\n", 100)
	// "A" then comma pads to col 14, no newline, then "B" then newline
	want := "A             B\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestRem(t *testing.T) {
	source := "10 REM This is a comment\n20 PRINT \"hello\"\n"
	out := runProgram(t, source, 100)
	if out != "hello\n" {
		t.Errorf("got %q, want %q", out, "hello\n")
	}
}

func TestReadData(t *testing.T) {
	source := "10 READ A, B, C\n20 PRINT A + B + C\n30 DATA 10, 20, 30\n"
	out := runProgram(t, source, 100)
	if out != " 60 \n" {
		t.Errorf("got %q, want %q", out, " 60 \\n")
	}
}

func TestReadDataString(t *testing.T) {
	source := "10 READ A$\n20 READ B\n30 PRINT A$;B\n40 DATA \"hello\", 42\n"
	out := runProgram(t, source, 100)
	if out != "hello 42 \n" {
		t.Errorf("got %q, want %q", out, "hello 42 \\n")
	}
}

func TestRestore(t *testing.T) {
	source := "10 READ A\n20 RESTORE\n30 READ B\n40 PRINT A;B\n50 DATA 7\n"
	out := runProgram(t, source, 100)
	if out != " 7  7 \n" {
		t.Errorf("got %q, want %q", out, " 7  7 \\n")
	}
}

func TestReadOutOfData(t *testing.T) {
	source := "10 READ A, B\n20 DATA 1\n"
	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected error for reading past end of data")
	}
}

func TestDimArray(t *testing.T) {
	out := runProgram(t, "10 DIM A(5)\n20 A(3) = 42\n30 PRINT A(3)\n", 100)
	if out != " 42 \n" {
		t.Errorf("got %q, want %q", out, " 42 \\n")
	}
}

func TestArray2D(t *testing.T) {
	out := runProgram(t, "10 DIM M(2,2)\n20 M(1,1) = 99\n30 PRINT M(1,1)\n", 100)
	if out != " 99 \n" {
		t.Errorf("got %q, want %q", out, " 99 \\n")
	}
}

func TestArrayForLoop(t *testing.T) {
	source := "10 DIM A(5)\n20 FOR I=1 TO 5\n30 A(I) = I*I\n40 NEXT I\n50 PRINT A(3)\n"
	out := runProgram(t, source, 1000)
	if out != " 9 \n" {
		t.Errorf("got %q, want %q", out, " 9 \\n")
	}
}

func TestArrayAutoDim(t *testing.T) {
	out := runProgram(t, "10 A(5) = 42\n20 PRINT A(5)\n", 100)
	if out != " 42 \n" {
		t.Errorf("got %q, want %q", out, " 42 \\n")
	}
}

func TestStringArray(t *testing.T) {
	source := "10 DIM N$(3)\n20 N$(1) = \"hello\"\n30 PRINT N$(1)\n"
	out := runProgram(t, source, 100)
	if out != "hello\n" {
		t.Errorf("got %q, want %q", out, "hello\n")
	}
}

func TestOnGoto(t *testing.T) {
	source := "10 X = 2\n20 ON X GOTO 100,200,300\n30 END\n100 PRINT 1\n110 END\n200 PRINT 2\n210 END\n300 PRINT 3\n"
	out := runProgram(t, source, 100)
	if out != " 2 \n" {
		t.Errorf("got %q, want %q", out, " 2 \\n")
	}
}

func TestOnGotoFallthrough(t *testing.T) {
	source := "10 ON 5 GOTO 100,200\n20 PRINT \"fallthrough\"\n30 END\n100 PRINT 1\n200 PRINT 2\n"
	out := runProgram(t, source, 100)
	if out != "fallthrough\n" {
		t.Errorf("got %q, want %q", out, "fallthrough\n")
	}
}

func TestOnGosub(t *testing.T) {
	source := "10 ON 1 GOSUB 100,200\n20 PRINT \"back\"\n30 END\n100 PRINT \"sub1\"\n110 RETURN\n200 PRINT \"sub2\"\n210 RETURN\n"
	out := runProgram(t, source, 100)
	if out != "sub1\nback\n" {
		t.Errorf("got %q, want %q", out, "sub1\nback\n")
	}
}

func TestWhileWend(t *testing.T) {
	source := "10 X = 1\n20 WHILE X <= 5\n30 PRINT X\n40 X = X + 1\n50 WEND\n"
	out := runProgram(t, source, 1000)
	if out != " 1 \n 2 \n 3 \n 4 \n 5 \n" {
		t.Errorf("got %q, want %q", out, " 1 \\n 2 \\n 3 \\n 4 \\n 5 \\n")
	}
}

func TestWhileFalseSkip(t *testing.T) {
	source := "10 WHILE 0\n20 PRINT \"never\"\n30 WEND\n40 PRINT \"after\"\n"
	out := runProgram(t, source, 100)
	if out != "after\n" {
		t.Errorf("got %q, want %q", out, "after\n")
	}
}

func TestWhileNested(t *testing.T) {
	source := "10 X = 1\n20 WHILE X <= 2\n30 Y = 1\n40 WHILE Y <= 2\n50 PRINT X * 10 + Y\n60 Y = Y + 1\n70 WEND\n80 X = X + 1\n90 WEND\n"
	out := runProgram(t, source, 1000)
	if out != " 11 \n 12 \n 21 \n 22 \n" {
		t.Errorf("got %q, want %q", out, " 11 \\n 12 \\n 21 \\n 22 \\n")
	}
}

func TestDefFnSingleParam(t *testing.T) {
	out := runProgram(t, "10 DEF FNSQ(X) = X * X\n20 PRINT FNSQ(5)\n", 100)
	if out != " 25 \n" {
		t.Errorf("got %q, want %q", out, " 25 \\n")
	}
}

func TestDefFnMultipleParams(t *testing.T) {
	out := runProgram(t, "10 DEF FNADD(A,B) = A + B\n20 PRINT FNADD(3, 4)\n", 100)
	if out != " 7 \n" {
		t.Errorf("got %q, want %q", out, " 7 \\n")
	}
}

func TestDefFnNoParams(t *testing.T) {
	out := runProgram(t, "10 X = 42\n20 DEF FNGETX = X\n30 PRINT FNGETX\n", 100)
	if out != " 42 \n" {
		t.Errorf("got %q, want %q", out, " 42 \\n")
	}
}

func TestDefFnParamIsolation(t *testing.T) {
	out := runProgram(t, "10 X = 99\n20 DEF FNSQ(X) = X * X\n30 PRINT FNSQ(5)\n40 PRINT X\n", 100)
	if out != " 25 \n 99 \n" {
		t.Errorf("got %q, want %q", out, " 25 \\n 99 \\n")
	}
}

func TestExponentiation(t *testing.T) {
	out := runProgram(t, "10 PRINT 2^8\n", 100)
	if out != " 256 \n" {
		t.Errorf("got %q, want %q", out, " 256 \\n")
	}
}

func TestExponentiationRightAssociative(t *testing.T) {
	out := runProgram(t, "10 PRINT 2^3^2\n", 100)
	if out != " 512 \n" {
		t.Errorf("got %q, want %q", out, " 512 \\n")
	}
}

func TestIntegerDivision(t *testing.T) {
	out := runProgram(t, "10 PRINT 7\\2\n", 100)
	if out != " 3 \n" {
		t.Errorf("got %q, want %q", out, " 3 \\n")
	}
}

func TestModOperator(t *testing.T) {
	out := runProgram(t, "10 PRINT 10 MOD 3\n", 100)
	if out != " 1 \n" {
		t.Errorf("got %q, want %q", out, " 1 \\n")
	}
}

func TestIntegerDivisionRounds(t *testing.T) {
	out := runProgram(t, "10 PRINT 7.6\\2\n", 100)
	if out != " 4 \n" {
		t.Errorf("got %q, want %q", out, " 4 \\n")
	}
}

func TestModPrecedence(t *testing.T) {
	// * binds tighter than MOD: 10 * 2 MOD 3 = (10*2) MOD 3 = 20 MOD 3 = 2
	out := runProgram(t, "10 PRINT 10 * 2 MOD 3\n", 100)
	if out != " 2 \n" {
		t.Errorf("got %q, want %q", out, " 2 \\n")
	}
}

func TestGotoUndefinedLine(t *testing.T) {
	program, errors := parser.Parse("10 GOTO 99\n")
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected error for GOTO to undefined line")
	}
	if !strings.Contains(err.Error(), "Undefined line") {
		t.Errorf("error should mention undefined line: %v", err)
	}
}

func TestDivisionByZeroContinues(t *testing.T) {
	// BASIC-80: division by zero supplies infinity and execution continues
	out := runProgram(t, "10 PRINT 1/0\n20 PRINT \"ok\"\n", 100)
	if !strings.Contains(out, "ok") {
		t.Errorf("execution should continue after division by zero, got %q", out)
	}
}

func TestIntFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT INT(3.7)\n", 100)
	if out != " 3 \n" {
		t.Errorf("got %q, want %q", out, " 3 \\n")
	}
}

func TestIntFunctionNegative(t *testing.T) {
	out := runProgram(t, "10 PRINT INT(-3.2)\n", 100)
	if out != "-4 \n" {
		t.Errorf("got %q, want %q", out, "-4 \\n")
	}
}

func TestAbsFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT ABS(-5)\n", 100)
	if out != " 5 \n" {
		t.Errorf("got %q, want %q", out, " 5 \\n")
	}
}

func TestSqrFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT SQR(16)\n", 100)
	if out != " 4 \n" {
		t.Errorf("got %q, want %q", out, " 4 \\n")
	}
}

func TestSgnFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT SGN(-5)\n20 PRINT SGN(0)\n30 PRINT SGN(5)\n", 100)
	if out != "-1 \n 0 \n 1 \n" {
		t.Errorf("got %q, want %q", out, "-1 \\n 0 \\n 1 \\n")
	}
}

func TestRndWithRandomize(t *testing.T) {
	// Verify determinism: same seed produces same value twice
	out1 := runProgram(t, "10 RANDOMIZE 42\n20 PRINT RND(1)\n", 100)
	out2 := runProgram(t, "10 RANDOMIZE 42\n20 PRINT RND(1)\n", 100)
	if out1 != out2 {
		t.Errorf("same seed produced different values: %q vs %q", out1, out2)
	}
	// Verify range (0, 1)
	out := runProgram(t, "10 RANDOMIZE 42\n20 X = RND(1)\n30 IF X > 0 AND X < 1 THEN PRINT \"ok\"\n", 100)
	if out != "ok\n" {
		t.Errorf("got %q, want %q", out, "ok\n")
	}
}

func TestRndZeroRepeats(t *testing.T) {
	// RND(0) should return the last generated value
	out := runProgram(t, "10 RANDOMIZE 42\n20 X = RND(1)\n30 Y = RND(0)\n40 IF X = Y THEN PRINT \"ok\"\n", 100)
	if out != "ok\n" {
		t.Errorf("got %q, want %q", out, "ok\n")
	}
}

func TestColonMultiStatement(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\": PRINT \"B\": PRINT \"C\"\n", 100)
	if out != "A\nB\nC\n" {
		t.Errorf("got %q, want %q", out, "A\nB\nC\n")
	}
}

func TestRndWithoutParens(t *testing.T) {
	// RND without parens should work like RND(1), producing values in (0,1)
	out := runProgram(t, "10 RANDOMIZE 42\n20 X = INT(RND * 6 + 1)\n30 IF X >= 1 AND X <= 6 THEN PRINT \"ok\"\n", 100)
	if out != "ok\n" {
		t.Errorf("got %q, want %q", out, "ok\n")
	}
}

func TestColonInIfThen(t *testing.T) {
	// Colons after THEN should be part of the THEN branch, not top-level
	out := runProgram(t, "10 X = 1\n20 IF X = 1 THEN PRINT \"A\": PRINT \"B\"\n30 PRINT \"C\"\n", 100)
	if out != "A\nB\nC\n" {
		t.Errorf("got %q, want %q", out, "A\nB\nC\n")
	}
}

func TestColonInIfThenFalse(t *testing.T) {
	// When condition is false, ALL colon-separated statements in THEN are skipped
	out := runProgram(t, "10 X = 0\n20 IF X = 1 THEN PRINT \"A\": PRINT \"B\"\n30 PRINT \"C\"\n", 100)
	if out != "C\n" {
		t.Errorf("got %q, want %q", out, "C\n")
	}
}

func TestColonInIfThenElse(t *testing.T) {
	out := runProgram(t, "10 X = 0\n20 IF X = 1 THEN PRINT \"A\": PRINT \"B\" ELSE PRINT \"C\": PRINT \"D\"\n", 100)
	if out != "C\nD\n" {
		t.Errorf("got %q, want %q", out, "C\nD\n")
	}
}

func TestColonWithGoto(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\": GOTO 30\n20 PRINT \"B\"\n30 PRINT \"C\"\n", 100)
	if out != "A\nC\n" {
		t.Errorf("got %q, want %q", out, "A\nC\n")
	}
}

func TestChrFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT CHR$(65)\n", 100)
	if out != "A\n" {
		t.Errorf("got %q, want %q", out, "A\n")
	}
}

func TestLenFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT LEN(\"HELLO\")\n", 100)
	if out != " 5 \n" {
		t.Errorf("got %q, want %q", out, " 5 \\n")
	}
}

func TestLeftFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT LEFT$(\"HELLO\",3)\n", 100)
	if out != "HEL\n" {
		t.Errorf("got %q, want %q", out, "HEL\n")
	}
}

func TestLeftFunctionOverflow(t *testing.T) {
	out := runProgram(t, "10 PRINT LEFT$(\"HI\",10)\n", 100)
	if out != "HI\n" {
		t.Errorf("got %q, want %q", out, "HI\n")
	}
}

func TestAscFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT ASC(\"A\")\n", 100)
	if out != " 65 \n" {
		t.Errorf("got %q, want %q", out, " 65 \\n")
	}
}

func TestStrFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT STR$(42)\n", 100)
	if out != " 42\n" {
		t.Errorf("got %q, want %q", out, " 42\n")
	}
}

func TestValFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT VAL(\"3.14\")\n", 100)
	if out != " 3.14 \n" {
		t.Errorf("got %q, want %q", out, " 3.14 \\n")
	}
}

func TestValFunctionNonNumeric(t *testing.T) {
	out := runProgram(t, "10 PRINT VAL(\"ABC\")\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q", out, " 0 \\n")
	}
}

func TestInstrFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT INSTR(\"HELLO\",\"LL\")\n", 100)
	if out != " 3 \n" {
		t.Errorf("got %q, want %q", out, " 3 \\n")
	}
}

func TestInstrNotFound(t *testing.T) {
	out := runProgram(t, "10 PRINT INSTR(\"HELLO\",\"XY\")\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q", out, " 0 \\n")
	}
}

func TestSpaceFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT \"[\"; SPACE$(5); \"]\"\n", 100)
	if out != "[     ]\n" {
		t.Errorf("got %q, want %q", out, "[     ]\n")
	}
}

func TestStringFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT STRING$(5, \"*\")\n", 100)
	if out != "*****\n" {
		t.Errorf("got %q, want %q", out, "*****\n")
	}
}

func TestStringFunctionAscii(t *testing.T) {
	out := runProgram(t, "10 PRINT STRING$(3, 65)\n", 100)
	if out != "AAA\n" {
		t.Errorf("got %q, want %q", out, "AAA\n")
	}
}

func TestMidFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT MID$(\"HELLO\",2,3)\n", 100)
	if out != "ELL\n" {
		t.Errorf("got %q, want %q", out, "ELL\n")
	}
}

func TestRightFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT RIGHT$(\"HELLO\",3)\n", 100)
	if out != "LLO\n" {
		t.Errorf("got %q, want %q", out, "LLO\n")
	}
}

func TestStopStatement(t *testing.T) {
	program, errors := parser.Parse("10 PRINT \"before\"\n20 STOP\n30 PRINT \"after\"\n")
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected error from STOP")
	}
	if !strings.Contains(err.Error(), "Break in line 20") {
		t.Errorf("expected 'Break in line 20', got %q", err.Error())
	}
	if buf.String() != "before\n" {
		t.Errorf("output: got %q, want %q", buf.String(), "before\n")
	}
}

func TestSwapStatement(t *testing.T) {
	out := runProgram(t, "10 A = 1\n20 B = 2\n30 SWAP A, B\n40 PRINT A; B\n", 100)
	if out != " 2  1 \n" {
		t.Errorf("got %q, want %q", out, " 2  1 \\n")
	}
}

func TestTabFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\"; TAB(10); \"B\"\n", 100)
	if out != "A        B\n" {
		t.Errorf("got %q, want %q", out, "A        B\n")
	}
}

func TestSpcFunction(t *testing.T) {
	out := runProgram(t, "10 PRINT \"A\"; SPC(5); \"B\"\n", 100)
	if out != "A     B\n" {
		t.Errorf("got %q, want %q", out, "A     B\n")
	}
}

func TestXorOperator(t *testing.T) {
	out := runProgram(t, "10 PRINT 5 XOR 3\n", 100)
	if out != " 6 \n" {
		t.Errorf("got %q, want %q", out, " 6 \\n")
	}
}

func TestXorBoolean(t *testing.T) {
	// TRUE=-1, FALSE=0; -1 XOR -1 = 0 (FALSE)
	out := runProgram(t, "10 PRINT (1=1) XOR (2=2)\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q", out, " 0 \\n")
	}
}

func TestEqvOperator(t *testing.T) {
	// EQV = NOT XOR; 5 XOR 3 = 6, NOT 6 = -7
	out := runProgram(t, "10 PRINT 5 EQV 3\n", 100)
	if out != "-7 \n" {
		t.Errorf("got %q, want %q", out, "-7 \\n")
	}
}

func TestImpOperator(t *testing.T) {
	// IMP = (NOT A) OR B; NOT 5 = -6; -6 OR 3 = -5
	out := runProgram(t, "10 PRINT 5 IMP 3\n", 100)
	if out != "-5 \n" {
		t.Errorf("got %q, want %q", out, "-5 \\n")
	}
}

func TestOnErrorGoto(t *testing.T) {
	src := `10 ON ERROR GOTO 100
20 ERROR 42
30 PRINT "after"
40 END
100 PRINT "caught error on line "; ERL
110 RESUME NEXT
`
	out := runProgram(t, src, 200)
	if out != "caught error on line  20 \nafter\n" {
		t.Errorf("got %q, want %q", out, "caught error on line  20 \\nafter\\n")
	}
}

func TestOnErrorGotoDisable(t *testing.T) {
	src := `10 ON ERROR GOTO 100
20 ON ERROR GOTO 0
30 ERROR 42
40 END
100 PRINT "caught"
`
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected error (handler disabled)")
	}
}

func TestOnErrorResume(t *testing.T) {
	// RESUME retries the failing statement. Use a counter to avoid infinite loop.
	src := `10 ON ERROR GOTO 100
20 X = X + 1
30 IF X < 3 THEN ERROR 42
40 PRINT "done "; X
50 END
100 RESUME NEXT
`
	out := runProgram(t, src, 500)
	if !strings.Contains(out, "done") {
		t.Errorf("expected 'done' in output, got %q", out)
	}
}

func TestOnErrorResumeTarget(t *testing.T) {
	src := `10 ON ERROR GOTO 100
20 ERROR 42
30 END
100 PRINT "handler"
110 RESUME 30
`
	out := runProgram(t, src, 200)
	if out != "handler\n" {
		t.Errorf("got %q, want %q", out, "handler\n")
	}
}

func TestStopNotCaughtByErrorHandler(t *testing.T) {
	src := `10 ON ERROR GOTO 100
20 STOP
30 END
100 PRINT "caught"
`
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected STOP error")
	}
	if !strings.Contains(err.Error(), "Break") {
		t.Errorf("expected Break error, got %q", err.Error())
	}
	if strings.Contains(buf.String(), "caught") {
		t.Error("STOP should not be caught by ON ERROR GOTO")
	}
}

func TestPrintUsing(t *testing.T) {
	out := runProgram(t, "10 PRINT USING \"###.##\"; 3.14\n", 100)
	if strings.TrimSpace(out) != "3.14" {
		t.Errorf("got %q, want \"  3.14\"", out)
	}
}

func TestPrintUsingString(t *testing.T) {
	out := runProgram(t, "10 PRINT USING \"&\"; \"HELLO\"\n", 100)
	if out != "HELLO\n" {
		t.Errorf("got %q, want %q", out, "HELLO\n")
	}
}

func TestPrintUsingDollar(t *testing.T) {
	out := runProgram(t, "10 PRINT USING \"$$###.##\"; 45.67\n", 100)
	got := strings.TrimSpace(out)
	if !strings.Contains(got, "$") || !strings.Contains(got, "45.67") {
		t.Errorf("got %q, expected dollar and 45.67", out)
	}
}

func TestPrintUsingMultiple(t *testing.T) {
	out := runProgram(t, "10 PRINT USING \"## ##\"; 1, 2\n", 100)
	if strings.TrimSpace(out) != "1  2" {
		t.Errorf("got %q", out)
	}
}

func TestCompoundGosubReturn(t *testing.T) {
	// This was the rock.bas bug: GOSUB inside IF compound should not
	// fall through to the next line's GOSUB after returning.
	src := `10 GOSUB 100
20 END
100 X = 1
110 IF X = 1 THEN GOSUB 200: RETURN
120 GOSUB 300: RETURN
200 PRINT "correct"
210 RETURN
300 PRINT "wrong"
310 RETURN
`
	out := runProgram(t, src, 200)
	if out != "correct\n" {
		t.Errorf("got %q, want %q", out, "correct\n")
	}
}

func TestClearStatement(t *testing.T) {
	out := runProgram(t, "10 X = 42\n20 CLEAR\n30 PRINT X\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q (variable should be reset)", out, " 0 \\n")
	}
}

func TestClearWithArgs(t *testing.T) {
	// CLEAR 1000 should parse and run (args ignored)
	out := runProgram(t, "10 X = 42\n20 CLEAR 1000\n30 PRINT X\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q", out, " 0 \\n")
	}
}

func TestClearWithTwoArgs(t *testing.T) {
	out := runProgram(t, "10 X = 42\n20 CLEAR 1000, 2000\n30 PRINT X\n", 100)
	if out != " 0 \n" {
		t.Errorf("got %q, want %q", out, " 0 \\n")
	}
}

func TestCommonStatement(t *testing.T) {
	// COMMON just registers variables; verify it doesn't error
	out := runProgram(t, "10 COMMON X, Y$\n20 X = 42\n30 PRINT X\n", 100)
	if out != " 42 \n" {
		t.Errorf("got %q, want %q", out, " 42 \\n")
	}
}

func TestChainSignal(t *testing.T) {
	src := `10 COMMON X
20 X = 99
30 CHAIN "other.bas"
`
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	if err == nil {
		t.Fatal("expected ChainSignal error")
	}
	chain, ok := err.(*ChainSignal)
	if !ok {
		t.Fatalf("expected *ChainSignal, got %T: %v", err, err)
	}
	if chain.Filename != "other.bas" {
		t.Errorf("filename: got %q, want %q", chain.Filename, "other.bas")
	}
	if chain.CommonVars["X"].NumVal != 99 {
		t.Errorf("common X: got %v, want 99", chain.CommonVars["X"])
	}
}

func TestChainWithLineNum(t *testing.T) {
	src := `10 CHAIN "other.bas", 100
`
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	err := interp.RunWithLimit(100)
	chain, ok := err.(*ChainSignal)
	if !ok {
		t.Fatalf("expected *ChainSignal, got %T: %v", err, err)
	}
	if chain.LineNum != 100 {
		t.Errorf("linenum: got %d, want 100", chain.LineNum)
	}
}

func TestSetVarsAndStartLine(t *testing.T) {
	src := `10 PRINT "skip"
20 PRINT "X="; X
30 END
`
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	var buf bytes.Buffer
	interp := New(program)
	interp.SetOutput(&buf)
	interp.SetVars(map[string]Value{"X": NumValue(42)})
	interp.SetStartLine(20)
	err := interp.RunWithLimit(100)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if buf.String() != "X= 42 \n" {
		t.Errorf("got %q, want %q", buf.String(), "X= 42 \\n")
	}
}

func TestPreprocess(t *testing.T) {
	// Create a temp file to include
	dir := t.TempDir()
	subFile := dir + "/sub.bas"
	os.WriteFile(subFile, []byte("20 PRINT \"from include\"\n"), 0644)

	source := "10 PRINT \"main\"\n%INCLUDE \"" + subFile + "\"\n30 END\n"
	result, err := parser.Preprocess(source, dir)
	if err != nil {
		t.Fatalf("preprocess error: %v", err)
	}
	if !strings.Contains(result, "from include") {
		t.Errorf("expected included content in result, got %q", result)
	}

	// Verify the preprocessed source parses and runs
	out := runProgram(t, result, 100)
	if out != "main\nfrom include\n" {
		t.Errorf("got %q, want %q", out, "main\nfrom include\n")
	}
}

func TestPreprocessCircularInclude(t *testing.T) {
	dir := t.TempDir()
	fileA := dir + "/a.bas"
	fileB := dir + "/b.bas"
	os.WriteFile(fileA, []byte("%INCLUDE \""+fileB+"\"\n"), 0644)
	os.WriteFile(fileB, []byte("%INCLUDE \""+fileA+"\"\n"), 0644)

	source, err := os.ReadFile(fileA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = parser.Preprocess(string(source), dir)
	if err == nil {
		t.Fatal("expected circular include error")
	}
	if !strings.Contains(err.Error(), "circular") {
		t.Errorf("expected 'circular' in error, got %q", err.Error())
	}
}
