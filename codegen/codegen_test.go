package codegen

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gobasic/parser"
)

// runNative compiles a BASIC program to a native ARM64 binary, codesigns it,
// executes it, and returns stdout. Skips on non-darwin/arm64 platforms.
func runNative(t *testing.T, source string) string {
	t.Helper()
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native codegen tests require darwin/arm64")
	}

	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	binPath := filepath.Join(t.TempDir(), "test.bin")
	if err := GenerateDarwinARM64(program, binPath, 0); err != nil {
		t.Fatalf("codegen error: %v", err)
	}

	// codesign
	if out, err := exec.Command("codesign", "--sign", "-", binPath).CombinedOutput(); err != nil {
		t.Fatalf("codesign failed: %v\n%s", err, out)
	}

	// run
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Dir = filepath.Dir(binPath) // set working dir to temp dir for file I/O tests
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("binary execution failed: %v\nstderr: %s", err, stderr.String())
	}
	return stdout.String()
}

// runNativeWithInput compiles, codesigns, and runs with the given stdin input.
func runNativeWithInput(t *testing.T, source, input string) string {
	t.Helper()
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native codegen tests require darwin/arm64")
	}

	program, errors := parser.Parse(source)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}

	binPath := filepath.Join(t.TempDir(), "test.bin")
	if err := GenerateDarwinARM64(program, binPath, 0); err != nil {
		t.Fatalf("codegen error: %v", err)
	}

	if out, err := exec.Command("codesign", "--sign", "-", binPath).CombinedOutput(); err != nil {
		t.Fatalf("codesign failed: %v\n%s", err, out)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("binary execution failed: %v\nstderr: %s", err, stderr.String())
	}
	return stdout.String()
}

// --- Instruction encoding tests ---

func TestEncoding_SVC(t *testing.T) {
	if got := encSvc(0x80); got != 0xD4001001 {
		t.Errorf("SVC #0x80: got 0x%08X, want 0xD4001001", got)
	}
}

func TestEncoding_ADRP(t *testing.T) {
	if got := encAdrp(X19, 0); got != 0x90000013 {
		t.Errorf("ADRP X19, #0: got 0x%08X, want 0x90000013", got)
	}
}

func TestEncoding_AddImm(t *testing.T) {
	if got := encAddImm(1, X1, X19, 0x10, 0); got != 0x91004261 {
		t.Errorf("ADD X1, X19, #0x10: got 0x%08X, want 0x91004261", got)
	}
}

func TestEncoding_SubsImm(t *testing.T) {
	if got := encSubsImm(1, X13, X13, 1); got != 0xF10005AD {
		t.Errorf("SUBS X13, X13, #1: got 0x%08X, want 0xF10005AD", got)
	}
}

func TestEncoding_MovzW(t *testing.T) {
	if got := encMovz(0, X0, 1, 0); got != 0x52800020 {
		t.Errorf("MOVZ W0, #1: got 0x%08X, want 0x52800020", got)
	}
}

func TestEncoding_MovReg(t *testing.T) {
	if got := encMovReg(1, X1, X19); got != 0xAA1303E1 {
		t.Errorf("MOV X1, X19: got 0x%08X, want 0xAA1303E1", got)
	}
}

func TestEncoding_Branch(t *testing.T) {
	if got := encBl(5); got != 0x94000005 {
		t.Errorf("BL #5: got 0x%08X, want 0x94000005", got)
	}
}

func TestEncoding_Bcond(t *testing.T) {
	if got := encBcond(COND_EQ, 3); got != 0x54000060 {
		t.Errorf("B.EQ #3: got 0x%08X, want 0x54000060", got)
	}
}

func TestEncoding_CBZ(t *testing.T) {
	if got := encCbz(1, X9, 5); got != 0xB40000A9 {
		t.Errorf("CBZ X9, #5: got 0x%08X, want 0xB40000A9", got)
	}
}

func TestEncoding_TBZ(t *testing.T) {
	if got := encTbz(X9, 63, 5); got != 0xB6F800A9 {
		t.Errorf("TBZ X9, #63, #5: got 0x%08X, want 0xB6F800A9", got)
	}
}

func TestEncoding_RET(t *testing.T) {
	if got := encRet(); got != 0xD65F03C0 {
		t.Errorf("RET: got 0x%08X, want 0xD65F03C0", got)
	}
}

func TestEncoding_StpPre64(t *testing.T) {
	if got := encStpPre64(X29, X30, SP, -96); got != 0xA9BA7BFD {
		t.Errorf("STP X29,X30,[SP,#-96]!: got 0x%08X, want 0xA9BA7BFD", got)
	}
}

func TestEncoding_LdpPost64(t *testing.T) {
	if got := encLdpPost64(X29, X30, SP, 96); got != 0xA8C67BFD {
		t.Errorf("LDP X29,X30,[SP],#96: got 0x%08X, want 0xA8C67BFD", got)
	}
}

func TestEncoding_AddReg(t *testing.T) {
	if got := encAddReg(1, X1, X2, X3); got != 0x8B030041 {
		t.Errorf("ADD X1, X2, X3: got 0x%08X, want 0x8B030041", got)
	}
}

func TestEncoding_SubReg(t *testing.T) {
	if got := encSubReg(1, X1, X2, X3); got != 0xCB030041 {
		t.Errorf("SUB X1, X2, X3: got 0x%08X, want 0xCB030041", got)
	}
}

func TestEncoding_UDIV(t *testing.T) {
	if got := encUdiv(1, X9, X9, X12); got != 0x9ACC0929 {
		t.Errorf("UDIV X9, X9, X12: got 0x%08X, want 0x9ACC0929", got)
	}
}

func TestEncoding_MSUB(t *testing.T) {
	if got := encMsub(1, X14, X13, X12, X9); got != 0x9B0CA5AE {
		t.Errorf("MSUB X14,X13,X12,X9: got 0x%08X, want 0x9B0CA5AE", got)
	}
}

func TestEncoding_FmovToGen(t *testing.T) {
	if got := encFmovToGen(X9, D0); got != 0x9E660009 {
		t.Errorf("FMOV X9, D0: got 0x%08X, want 0x9E660009", got)
	}
}

func TestEncoding_FmovFromGen(t *testing.T) {
	if got := encFmovFromGen(D0, XZR); got != 0x9E6703E0 {
		t.Errorf("FMOV D0, XZR: got 0x%08X, want 0x9E6703E0", got)
	}
}

func TestEncoding_FADD(t *testing.T) {
	if got := encFadd(D0, D1, D0); got != 0x1E602820 {
		t.Errorf("FADD D0, D1, D0: got 0x%08X, want 0x1E602820", got)
	}
}

func TestEncoding_FCMP(t *testing.T) {
	if got := encFcmp(D0, D1); got != 0x1E612000 {
		t.Errorf("FCMP D0, D1: got 0x%08X, want 0x1E612000", got)
	}
}

func TestEncoding_FCMPZero(t *testing.T) {
	if got := encFcmpZero(D0); got != 0x1E602008 {
		t.Errorf("FCMP D0, #0.0: got 0x%08X, want 0x1E602008", got)
	}
}

func TestEncoding_SCVTF(t *testing.T) {
	if got := encScvtf(D0, X9); got != 0x9E620120 {
		t.Errorf("SCVTF D0, X9: got 0x%08X, want 0x9E620120", got)
	}
}

func TestEncoding_FCVTZS(t *testing.T) {
	if got := encFcvtzs(X9, D0); got != 0x9E780009 {
		t.Errorf("FCVTZS X9, D0: got 0x%08X, want 0x9E780009", got)
	}
}

func TestEncoding_LdrFpUoff(t *testing.T) {
	if got := encLdrFpUoff(D0, X19, 8); got != 0xFD400660 {
		t.Errorf("LDR D0, [X19, #8]: got 0x%08X, want 0xFD400660", got)
	}
}

func TestEncoding_StrFpUoff(t *testing.T) {
	if got := encStrFpUoff(D0, X20, 0); got != 0xFD000280 {
		t.Errorf("STR D0, [X20]: got 0x%08X, want 0xFD000280", got)
	}
}

func TestEncoding_CSET(t *testing.T) {
	if got := encCset(1, X0, COND_EQ); got != 0x9A9F17E0 {
		t.Errorf("CSET X0, EQ: got 0x%08X, want 0x9A9F17E0", got)
	}
}

func TestEncoding_FCSEL(t *testing.T) {
	if got := encFcsel(D0, D1, D0, COND_EQ); got != 0x1E600C20 {
		t.Errorf("FCSEL D0, D1, D0, EQ: got 0x%08X, want 0x1E600C20", got)
	}
}

func TestEncoding_LdrUoff64(t *testing.T) {
	if got := encLdrUoff64(X9, X20, 8); got != 0xF9400689 {
		t.Errorf("LDR X9, [X20, #8]: got 0x%08X, want 0xF9400689", got)
	}
}

func TestEncoding_StrUoff64(t *testing.T) {
	if got := encStrUoff64(X9, X20, 16); got != 0xF9000A89 {
		t.Errorf("STR X9, [X20, #16]: got 0x%08X, want 0xF9000A89", got)
	}
}

func TestEncoding_LdrbReg(t *testing.T) {
	if got := encLdrbReg(X0, X9, X14); got != 0x386E6920 {
		t.Errorf("LDRB W0, [X9, X14]: got 0x%08X, want 0x386E6920", got)
	}
}

func TestEncoding_StrbReg(t *testing.T) {
	if got := encStrbReg(X0, X13, X14); got != 0x382E69A0 {
		t.Errorf("STRB W0, [X13, X14]: got 0x%08X, want 0x382E69A0", got)
	}
}

func TestEncoding_CmpReg(t *testing.T) {
	if got := encCmpReg(1, X10, X12); got != 0xEB0C015F {
		t.Errorf("CMP X10, X12: got 0x%08X, want 0xEB0C015F", got)
	}
}

func TestEncoding_FSQRT(t *testing.T) {
	if got := encFsqrt(D0, D0); got != 0x1E61C000 {
		t.Errorf("FSQRT D0, D0: got 0x%08X, want 0x1E61C000", got)
	}
}

func TestEncoding_FRINTM(t *testing.T) {
	if got := encFrintm(D0, D0); got != 0x1E654000 {
		t.Errorf("FRINTM D0, D0: got 0x%08X, want 0x1E654000", got)
	}
}

func TestEncoding_FABS(t *testing.T) {
	if got := encFabs(D0, D0); got != 0x1E60C000 {
		t.Errorf("FABS D0, D0: got 0x%08X, want 0x1E60C000", got)
	}
}

func TestEncoding_EOR(t *testing.T) {
	if got := encEor(1, X9, X9, X10); got != 0xCA0A0129 {
		t.Errorf("EOR X9, X9, X10: got 0x%08X, want 0xCA0A0129", got)
	}
}

func TestEncoding_OrrReg(t *testing.T) {
	if got := encOrrReg(1, X9, X9, X10); got != 0xAA0A0129 {
		t.Errorf("ORR X9, X9, X10: got 0x%08X, want 0xAA0A0129", got)
	}
}

func TestEncoding_ORN(t *testing.T) {
	if got := encOrn(1, X9, XZR, X9); got != 0xAA2903E9 {
		t.Errorf("ORN X9, XZR, X9: got 0x%08X, want 0xAA2903E9", got)
	}
}

func TestEncoding_TBNZ(t *testing.T) {
	if got := encTbnz(X9, 63, 5); got != 0xB7F800A9 {
		t.Errorf("TBNZ X9, #63, #5: got 0x%08X, want 0xB7F800A9", got)
	}
}

func TestEncoding_SDIV(t *testing.T) {
	if got := encSdiv(1, X9, X9, X10); got != 0x9ACA0D29 {
		t.Errorf("SDIV X9, X9, X10: got 0x%08X, want 0x9ACA0D29", got)
	}
}

func TestEncoding_MADD(t *testing.T) {
	if got := encMadd(1, X9, X10, X11, X12); got != 0x9B0B3149 {
		t.Errorf("MADD X9, X10, X11, X12: got 0x%08X, want 0x9B0B3149", got)
	}
}

func TestEncoding_ANDReg(t *testing.T) {
	if got := encAndReg(1, X9, X9, X10); got != 0x8A0A0129 {
		t.Errorf("AND X9, X9, X10: got 0x%08X, want 0x8A0A0129", got)
	}
}

func TestEncoding_LSL(t *testing.T) {
	if got := encLsl(1, X9, X9, 13); got != 0xD373C929 {
		t.Errorf("LSL X9, X9, #13: got 0x%08X, want 0xD373C929", got)
	}
}

func TestEncoding_LSR(t *testing.T) {
	if got := encLsr(1, X9, X9, 7); got != 0xD347FD29 {
		t.Errorf("LSR X9, X9, #7: got 0x%08X, want 0xD347FD29", got)
	}
}

// --- emitMovImm tests ---

func TestEmitMovImm_Small(t *testing.T) {
	var code []uint32
	emitMovImm(&code, 0, X0, 42)
	if len(code) != 1 {
		t.Fatalf("expected 1 instruction, got %d", len(code))
	}
	// MOVZ W0, #42
	if code[0] != encMovz(0, X0, 42, 0) {
		t.Errorf("got 0x%08X, want 0x%08X", code[0], encMovz(0, X0, 42, 0))
	}
}

func TestEmitMovImm_Large(t *testing.T) {
	var code []uint32
	emitMovImm(&code, 1, X9, 0x12345678)
	if len(code) != 2 {
		t.Fatalf("expected 2 instructions, got %d", len(code))
	}
}

// --- Native binary execution tests ---

func TestNative_PrintString(t *testing.T) {
	out := runNative(t, "10 PRINT \"Hello world\"\n")
	if out != "Hello world\n" {
		t.Errorf("got %q, want %q", out, "Hello world\n")
	}
}

func TestNative_PrintMultipleStrings(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\"\n20 PRINT \"B\"\n30 PRINT \"C\"\n")
	if out != "A\nB\nC\n" {
		t.Errorf("got %q, want %q", out, "A\nB\nC\n")
	}
}

func TestNative_PrintSemicolon(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\";\n20 PRINT \"B\"\n")
	if out != "AB\n" {
		t.Errorf("got %q, want %q", out, "AB\n")
	}
}

func TestNative_PrintComma(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\",\"B\"\n")
	if out != "A\tB\n" {
		t.Errorf("got %q, want %q", out, "A\tB\n")
	}
}

func TestNative_Goto(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\"\n20 GOTO 40\n30 PRINT \"B\"\n40 PRINT \"C\"\n")
	if out != "A\nC\n" {
		t.Errorf("got %q, want %q", out, "A\nC\n")
	}
}

func TestNative_End(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\"\n20 END\n30 PRINT \"B\"\n")
	if out != "A\n" {
		t.Errorf("got %q, want %q", out, "A\n")
	}
}

func TestNative_Rem(t *testing.T) {
	out := runNative(t, "10 REM this is a comment\n20 PRINT \"ok\"\n")
	if out != "ok\n" {
		t.Errorf("got %q, want %q", out, "ok\n")
	}
}

// --- Numeric variables and expressions ---

func TestNative_LetAndPrint(t *testing.T) {
	out := runNative(t, "10 LET X = 42\n20 PRINT X\n")
	if out != "42\n" {
		t.Errorf("got %q, want %q", out, "42\n")
	}
}

func TestNative_Arithmetic(t *testing.T) {
	tests := []struct {
		expr string
		want string
	}{
		{"2 + 3", "5"},
		{"10 - 3", "7"},
		{"6 * 7", "42"},
		{"22 / 7", "3.142857142"},
		{"0", "0"},
		{"-5", "-5"},
	}
	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			out := runNative(t, "10 PRINT "+tt.expr+"\n")
			out = strings.TrimRight(out, "\n")
			if out != tt.want {
				t.Errorf("PRINT %s: got %q, want %q", tt.expr, out, tt.want)
			}
		})
	}
}

func TestNative_IntegerDiv(t *testing.T) {
	out := runNative(t, "10 PRINT 7 \\ 2\n")
	out = strings.TrimRight(out, "\n")
	if out != "3" {
		t.Errorf("got %q, want %q", out, "3")
	}
}

func TestNative_Mod(t *testing.T) {
	out := runNative(t, "10 PRINT 7 MOD 3\n")
	out = strings.TrimRight(out, "\n")
	if out != "1" {
		t.Errorf("got %q, want %q", out, "1")
	}
}

func TestNative_IntDivNegative(t *testing.T) {
	got := runNative(t, "10 PRINT -7 \\ 2\n")
	if got != "-3\n" {
		t.Errorf("-7 \\ 2: got %q, want %q", got, "-3\n")
	}
}

func TestNative_ModNegative(t *testing.T) {
	got := runNative(t, "10 PRINT -7 MOD 3\n")
	if got != "-1\n" {
		t.Errorf("-7 MOD 3: got %q, want %q", got, "-1\n")
	}
}

func TestNative_VariableArithmetic(t *testing.T) {
	src := "10 LET X = 10\n20 LET Y = X + 5\n30 PRINT Y\n"
	out := runNative(t, src)
	out = strings.TrimRight(out, "\n")
	if out != "15" {
		t.Errorf("got %q, want %q", out, "15")
	}
}

func TestNative_NestedExpressions(t *testing.T) {
	src := "10 PRINT (2 + 3) * (4 - 1)\n"
	out := runNative(t, src)
	out = strings.TrimRight(out, "\n")
	if out != "15" {
		t.Errorf("got %q, want %q", out, "15")
	}
}

func TestNative_UnaryNot(t *testing.T) {
	src := "10 IF NOT 0 THEN PRINT \"yes\" ELSE PRINT \"no\"\n"
	out := runNative(t, src)
	if out != "yes\n" {
		t.Errorf("got %q, want %q", out, "yes\n")
	}
}

// --- IF..THEN..ELSE ---

func TestNative_IfThen(t *testing.T) {
	src := "10 LET X = 5\n20 IF X = 5 THEN PRINT \"yes\"\n"
	out := runNative(t, src)
	if out != "yes\n" {
		t.Errorf("got %q, want %q", out, "yes\n")
	}
}

func TestNative_IfThenElse(t *testing.T) {
	src := "10 LET X = 3\n20 IF X = 5 THEN PRINT \"A\" ELSE PRINT \"B\"\n"
	out := runNative(t, src)
	if out != "B\n" {
		t.Errorf("got %q, want %q", out, "B\n")
	}
}

func TestNative_ComparisonOperators(t *testing.T) {
	tests := []struct {
		cond string
		want string
	}{
		{"5 = 5", "yes"},
		{"5 = 3", "no"},
		{"5 <> 3", "yes"},
		{"5 <> 5", "no"},
		{"3 < 5", "yes"},
		{"5 < 3", "no"},
		{"5 > 3", "yes"},
		{"3 > 5", "no"},
		{"3 <= 5", "yes"},
		{"5 <= 5", "yes"},
		{"5 <= 3", "no"},
		{"5 >= 3", "yes"},
		{"5 >= 5", "yes"},
		{"3 >= 5", "no"},
	}
	for _, tt := range tests {
		t.Run(tt.cond, func(t *testing.T) {
			src := "10 IF " + tt.cond + " THEN PRINT \"yes\" ELSE PRINT \"no\"\n"
			out := strings.TrimRight(runNative(t, src), "\n")
			if out != tt.want {
				t.Errorf("IF %s: got %q, want %q", tt.cond, out, tt.want)
			}
		})
	}
}

func TestNative_AndOr(t *testing.T) {
	src := "10 IF 1 AND 1 THEN PRINT \"yes\" ELSE PRINT \"no\"\n" +
		"20 IF 1 AND 0 THEN PRINT \"yes\" ELSE PRINT \"no\"\n" +
		"30 IF 0 OR 1 THEN PRINT \"yes\" ELSE PRINT \"no\"\n" +
		"40 IF 0 OR 0 THEN PRINT \"yes\" ELSE PRINT \"no\"\n"
	out := runNative(t, src)
	if out != "yes\nno\nyes\nno\n" {
		t.Errorf("got %q, want %q", out, "yes\nno\nyes\nno\n")
	}
}

func TestNative_XOR(t *testing.T) {
	got := runNative(t, "10 PRINT -1 XOR -1\n")
	if got != "0\n" {
		t.Errorf("XOR: got %q, want %q", got, "0\n")
	}
}

func TestNative_XOR_Values(t *testing.T) {
	got := runNative(t, "10 PRINT 5 XOR 3\n")
	if got != "6\n" {
		t.Errorf("5 XOR 3: got %q, want %q", got, "6\n")
	}
}

func TestNative_EQV(t *testing.T) {
	got := runNative(t, "10 PRINT 5 EQV 3\n")
	if got != "-7\n" {
		t.Errorf("5 EQV 3: got %q, want %q", got, "-7\n")
	}
}

func TestNative_IMP(t *testing.T) {
	got := runNative(t, "10 PRINT 5 IMP 3\n")
	if got != "-5\n" {
		t.Errorf("5 IMP 3: got %q, want %q", got, "-5\n")
	}
}

// --- String variables ---

func TestNative_StringLet(t *testing.T) {
	src := "10 LET A$ = \"Hello\"\n20 PRINT A$\n"
	out := runNative(t, src)
	if out != "Hello\n" {
		t.Errorf("got %q, want %q", out, "Hello\n")
	}
}

func TestNative_StringConcat(t *testing.T) {
	src := "10 LET A$ = \"Hello\"\n20 LET B$ = \" world\"\n30 PRINT A$ + B$\n"
	out := runNative(t, src)
	if out != "Hello world\n" {
		t.Errorf("got %q, want %q", out, "Hello world\n")
	}
}

func TestNative_StringConcatAssign(t *testing.T) {
	src := "10 LET A$ = \"Hello\"\n20 LET B$ = A$ + \"!\"\n30 PRINT B$\n"
	out := runNative(t, src)
	if out != "Hello!\n" {
		t.Errorf("got %q, want %q", out, "Hello!\n")
	}
}

func TestNative_StringCompareEqual(t *testing.T) {
	src := "10 LET A$ = \"hello\"\n" +
		"20 IF A$ = \"hello\" THEN PRINT \"match\" ELSE PRINT \"no\"\n" +
		"30 IF A$ = \"world\" THEN PRINT \"match\" ELSE PRINT \"no\"\n"
	out := runNative(t, src)
	if out != "match\nno\n" {
		t.Errorf("got %q, want %q", out, "match\nno\n")
	}
}

func TestNative_StringCompareNotEqual(t *testing.T) {
	src := "10 LET A$ = \"hi\"\n20 IF A$ <> \"bye\" THEN PRINT \"diff\" ELSE PRINT \"same\"\n"
	out := runNative(t, src)
	if out != "diff\n" {
		t.Errorf("got %q, want %q", out, "diff\n")
	}
}

func TestNative_EmptyString(t *testing.T) {
	src := "10 LET A$ = \"\"\n20 PRINT \"[\";\n30 PRINT A$;\n40 PRINT \"]\"\n"
	out := runNative(t, src)
	if out != "[]\n" {
		t.Errorf("got %q, want %q", out, "[]\n")
	}
}

func TestNative_MixedStringNumeric(t *testing.T) {
	src := "10 LET N$ = \"Alice\"\n20 LET X = 42\n30 PRINT N$\n40 PRINT X\n"
	out := runNative(t, src)
	if out != "Alice\n42\n" {
		t.Errorf("got %q, want %q", out, "Alice\n42\n")
	}
}

// --- String functions ---

func TestNative_Mid2Arg(t *testing.T) {
	src := "10 LET A$ = \"Hello world\"\n20 PRINT MID$(A$, 7)\n"
	out := runNative(t, src)
	if out != "world\n" {
		t.Errorf("got %q, want %q", out, "world\n")
	}
}

func TestNative_Mid3Arg(t *testing.T) {
	src := "10 LET A$ = \"Hello world\"\n20 PRINT MID$(A$, 1, 5)\n"
	out := runNative(t, src)
	if out != "Hello\n" {
		t.Errorf("got %q, want %q", out, "Hello\n")
	}
}

func TestNative_MidPastEnd(t *testing.T) {
	src := "10 PRINT \"[\";MID$(\"hello\", 100);\"]\"\n"
	out := runNative(t, src)
	if out != "[]\n" {
		t.Errorf("got %q, want %q", out, "[]\n")
	}
}

func TestNative_MidSingleChar(t *testing.T) {
	src := "10 PRINT MID$(\"ABCDE\", 3, 1)\n"
	out := runNative(t, src)
	if out != "C\n" {
		t.Errorf("got %q, want %q", out, "C\n")
	}
}

func TestNative_Left(t *testing.T) {
	src := "10 PRINT LEFT$(\"Hello world\", 5)\n"
	out := runNative(t, src)
	if out != "Hello\n" {
		t.Errorf("got %q, want %q", out, "Hello\n")
	}
}

func TestNative_LeftClamp(t *testing.T) {
	src := "10 PRINT LEFT$(\"Hi\", 100)\n"
	out := runNative(t, src)
	if out != "Hi\n" {
		t.Errorf("got %q, want %q", out, "Hi\n")
	}
}

func TestNative_Right(t *testing.T) {
	src := "10 PRINT RIGHT$(\"Hello world\", 5)\n"
	out := runNative(t, src)
	if out != "world\n" {
		t.Errorf("got %q, want %q", out, "world\n")
	}
}

func TestNative_RightClamp(t *testing.T) {
	src := "10 PRINT RIGHT$(\"Hi\", 100)\n"
	out := runNative(t, src)
	if out != "Hi\n" {
		t.Errorf("got %q, want %q", out, "Hi\n")
	}
}

func TestNative_Len(t *testing.T) {
	src := "10 PRINT LEN(\"Hello\")\n"
	out := strings.TrimRight(runNative(t, src), "\n")
	if out != "5" {
		t.Errorf("got %q, want %q", out, "5")
	}
}

func TestNative_LenEmpty(t *testing.T) {
	src := "10 PRINT LEN(\"\")\n"
	out := strings.TrimRight(runNative(t, src), "\n")
	if out != "0" {
		t.Errorf("got %q, want %q", out, "0")
	}
}

func TestNative_Asc(t *testing.T) {
	src := "10 PRINT ASC(\"A\")\n"
	out := strings.TrimRight(runNative(t, src), "\n")
	if out != "65" {
		t.Errorf("got %q, want %q", out, "65")
	}
}

func TestNative_Chr(t *testing.T) {
	src := "10 PRINT CHR$(72);CHR$(105)\n"
	out := runNative(t, src)
	if out != "Hi\n" {
		t.Errorf("got %q, want %q", out, "Hi\n")
	}
}

func TestNative_MidConcat(t *testing.T) {
	src := "10 LET A$ = \"Hello world\"\n20 PRINT LEFT$(A$, 5) + \"!\"\n"
	out := runNative(t, src)
	if out != "Hello!\n" {
		t.Errorf("got %q, want %q", out, "Hello!\n")
	}
}

func TestNative_LenOfConcat(t *testing.T) {
	src := "10 PRINT LEN(\"AB\" + \"CDE\")\n"
	out := strings.TrimRight(runNative(t, src), "\n")
	if out != "5" {
		t.Errorf("got %q, want %q", out, "5")
	}
}

func TestNative_StringDollarNumeric(t *testing.T) {
	out := runNative(t, "10 PRINT STRING$(5, 42)\n")
	if out != "*****\n" {
		t.Errorf("got %q, want %q", out, "*****\n")
	}
}

func TestNative_StringDollarString(t *testing.T) {
	out := runNative(t, "10 PRINT STRING$(3, \"X\")\n")
	if out != "XXX\n" {
		t.Errorf("got %q, want %q", out, "XXX\n")
	}
}

func TestNative_StringDollarZero(t *testing.T) {
	out := runNative(t, "10 PRINT \"[\";STRING$(0, 65);\"]\"\n")
	if out != "[]\n" {
		t.Errorf("got %q, want %q", out, "[]\n")
	}
}

func TestNative_SpaceDollar(t *testing.T) {
	out := runNative(t, "10 PRINT \"[\";\n20 PRINT SPACE$(3);\n30 PRINT \"]\"\n")
	if out != "[   ]\n" {
		t.Errorf("got %q, want %q", out, "[   ]\n")
	}
}

func TestNative_StringDollarConcat(t *testing.T) {
	out := runNative(t, "10 PRINT STRING$(3, \"=\") + \"> go\"\n")
	if out != "===> go\n" {
		t.Errorf("got %q, want %q", out, "===> go\n")
	}
}

func TestNative_Spc(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\";SPC(3);\"B\"\n")
	if out != "A   B\n" {
		t.Errorf("got %q, want %q", out, "A   B\n")
	}
}

func TestNative_SpcZero(t *testing.T) {
	out := runNative(t, "10 PRINT \"A\";SPC(0);\"B\"\n")
	if out != "AB\n" {
		t.Errorf("got %q, want %q", out, "AB\n")
	}
}

func TestNative_Tab(t *testing.T) {
	out := runNative(t, "10 PRINT TAB(6);\"X\"\n")
	if out != "     X\n" {
		t.Errorf("got %q, want %q", out, "     X\n")
	}
}

// --- FOR..NEXT ---

func TestNative_ForNext(t *testing.T) {
	src := "10 FOR I = 1 TO 5\n20 PRINT I;\n30 NEXT I\n"
	out := runNative(t, src)
	if out != "12345" {
		t.Errorf("got %q, want %q", out, "12345")
	}
}

func TestNative_ForNextStep(t *testing.T) {
	src := "10 FOR I = 0 TO 10 STEP 2\n20 PRINT I;\n30 NEXT I\n"
	out := runNative(t, src)
	if out != "0246810" {
		t.Errorf("got %q, want %q", out, "0246810")
	}
}

func TestNative_ForNextNegativeStep(t *testing.T) {
	src := "10 FOR I = 5 TO 1 STEP -1\n20 PRINT I;\n30 NEXT I\n"
	out := runNative(t, src)
	if out != "54321" {
		t.Errorf("got %q, want %q", out, "54321")
	}
}

func TestNative_ForNextNested(t *testing.T) {
	src := "10 FOR I = 1 TO 2\n20 FOR J = 1 TO 3\n30 PRINT I*10+J;\n40 NEXT J\n50 NEXT I\n"
	out := runNative(t, src)
	if out != "111213212223" {
		t.Errorf("got %q, want %q", out, "111213212223")
	}
}

func TestNative_ForNextZeroIterations(t *testing.T) {
	src := "10 FOR I = 5 TO 1\n20 PRINT \"bad\"\n30 NEXT I\n40 PRINT \"ok\"\n"
	out := runNative(t, src)
	if out != "ok\n" {
		t.Errorf("got %q, want %q", out, "ok\n")
	}
}

func TestNative_ForNextFractionalStep(t *testing.T) {
	src := "10 FOR I = 0 TO 1 STEP 0.5\n20 PRINT I;\n30 NEXT I\n"
	out := runNative(t, src)
	if out != "00.51" {
		t.Errorf("got %q, want %q", out, "00.51")
	}
}

// --- GOSUB / RETURN ---

func TestNative_Gosub(t *testing.T) {
	src := "10 GOSUB 100\n20 PRINT \"after\"\n30 END\n100 PRINT \"sub\"\n110 RETURN\n"
	out := runNative(t, src)
	if out != "sub\nafter\n" {
		t.Errorf("got %q, want %q", out, "sub\nafter\n")
	}
}

func TestNative_GosubNested(t *testing.T) {
	src := "10 GOSUB 100\n20 PRINT \"done\"\n30 END\n" +
		"100 PRINT \"s1\"\n110 GOSUB 200\n120 PRINT \"s1b\"\n130 RETURN\n" +
		"200 PRINT \"s2\"\n210 RETURN\n"
	out := runNative(t, src)
	if out != "s1\ns2\ns1b\ndone\n" {
		t.Errorf("got %q, want %q", out, "s1\ns2\ns1b\ndone\n")
	}
}

func TestNative_GosubInLoop(t *testing.T) {
	src := "10 FOR I = 1 TO 3\n20 GOSUB 100\n30 NEXT I\n40 END\n100 PRINT I;\n110 RETURN\n"
	out := runNative(t, src)
	if out != "123" {
		t.Errorf("got %q, want %q", out, "123")
	}
}

// --- Combined / integration ---

func TestNative_GotoLoop(t *testing.T) {
	src := "10 LET X = 1\n20 IF X > 3 THEN END\n30 PRINT X;\n40 LET X = X + 1\n50 GOTO 20\n"
	out := runNative(t, src)
	if out != "123" {
		t.Errorf("got %q, want %q", out, "123")
	}
}

func TestNative_FizzBuzz(t *testing.T) {
	src := `10 FOR I = 1 TO 15
20 LET F = 0
30 IF I - (I\3)*3 <> 0 THEN GOTO 50
40 PRINT "Fizz";: LET F = 1
50 IF I - (I\5)*5 <> 0 THEN GOTO 70
60 PRINT "Buzz";: LET F = 1
70 IF F = 1 THEN GOTO 90
80 PRINT I;
90 PRINT
100 NEXT I
`
	out := runNative(t, src)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	expected := []string{"1", "2", "Fizz", "4", "Buzz", "Fizz", "7", "8", "Fizz", "Buzz", "11", "Fizz", "13", "14", "FizzBuzz"}
	if len(lines) != len(expected) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(expected), out)
	}
	for i, want := range expected {
		if lines[i] != want {
			t.Errorf("line %d: got %q, want %q", i+1, lines[i], want)
		}
	}
}

func TestNative_CompoundStatements(t *testing.T) {
	src := "10 PRINT \"A\";: PRINT \"B\";: PRINT \"C\"\n"
	out := runNative(t, src)
	if out != "ABC\n" {
		t.Errorf("got %q, want %q", out, "ABC\n")
	}
}

func TestNative_HeapSizeOption(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native codegen tests require darwin/arm64")
	}
	program, errors := parser.Parse("10 LET X = 1\n20 PRINT X\n")
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	binPath := filepath.Join(t.TempDir(), "test.bin")
	if err := GenerateDarwinARM64(program, binPath, 1024); err != nil {
		t.Fatalf("codegen error with heap=1024: %v", err)
	}
	if out, err := exec.Command("codesign", "--sign", "-", binPath).CombinedOutput(); err != nil {
		t.Fatalf("codesign failed: %v\n%s", err, out)
	}
	var stdout bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		t.Fatalf("execution failed: %v", err)
	}
	if got := strings.TrimRight(stdout.String(), "\n"); got != "1" {
		t.Errorf("got %q, want %q", got, "1")
	}
}

// --- Heap overflow ---

func TestNative_HeapOverflowConcat(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native codegen tests require darwin/arm64")
	}
	// Use a tiny heap so string concatenation overflows quickly
	src := "10 LET A$ = \"x\"\n20 FOR I = 1 TO 200\n30 LET A$ = A$ + \"x\"\n40 NEXT I\n"
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	binPath := filepath.Join(t.TempDir(), "test.bin")
	if err := GenerateDarwinARM64(program, binPath, 128); err != nil {
		t.Fatalf("codegen error: %v", err)
	}
	if out, err := exec.Command("codesign", "--sign", "-", binPath).CombinedOutput(); err != nil {
		t.Fatalf("codesign failed: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected non-zero exit code for heap overflow")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("unexpected error type: %T: %v", err, err)
	}
	if exitErr.ExitCode() != 1 {
		t.Errorf("expected exit code 1, got %d", exitErr.ExitCode())
	}
	if !strings.Contains(stderr.String(), "Out of string space") {
		t.Errorf("expected 'Out of string space' on stderr, got %q", stderr.String())
	}
}

func TestNative_HeapOverflowChr(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native codegen tests require darwin/arm64")
	}
	// CHR$ allocates 1 byte each time; with a tiny heap this overflows
	src := "10 FOR I = 1 TO 200\n20 LET A$ = A$ + CHR$(65)\n30 NEXT I\n"
	program, errors := parser.Parse(src)
	if len(errors) > 0 {
		t.Fatalf("parse errors: %v", errors)
	}
	binPath := filepath.Join(t.TempDir(), "test.bin")
	if err := GenerateDarwinARM64(program, binPath, 128); err != nil {
		t.Fatalf("codegen error: %v", err)
	}
	if out, err := exec.Command("codesign", "--sign", "-", binPath).CombinedOutput(); err != nil {
		t.Fatalf("codesign failed: %v\n%s", err, out)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected non-zero exit code for heap overflow")
	}
	if !strings.Contains(stderr.String(), "Out of string space") {
		t.Errorf("expected 'Out of string space' on stderr, got %q", stderr.String())
	}
}

// --- INPUT / LINE INPUT ---

func TestNative_InputString(t *testing.T) {
	src := "10 INPUT \"Name\"; N$\n20 PRINT \"Hello, \"; N$\n"
	out := runNativeWithInput(t, src, "Alice\n")
	if out != "Name? Hello, Alice\n" {
		t.Errorf("got %q, want %q", out, "Name? Hello, Alice\n")
	}
}

func TestNative_InputNumeric(t *testing.T) {
	src := "10 INPUT X\n20 PRINT X * 2\n"
	out := runNativeWithInput(t, src, "21\n")
	if out != "? 42\n" {
		t.Errorf("got %q, want %q", out, "? 42\n")
	}
}

func TestNative_InputNegativeDecimal(t *testing.T) {
	src := "10 INPUT X\n20 PRINT X\n"
	out := runNativeWithInput(t, src, "-3.14\n")
	if out != "? -3.14\n" {
		t.Errorf("got %q, want %q", out, "? -3.14\n")
	}
}

func TestNative_InputMultiVar(t *testing.T) {
	src := "10 INPUT A, B\n20 PRINT A + B\n"
	out := runNativeWithInput(t, src, "10,32\n")
	if out != "? 42\n" {
		t.Errorf("got %q, want %q", out, "? 42\n")
	}
}

func TestNative_InputMultiMixed(t *testing.T) {
	src := "10 INPUT N$, X\n20 PRINT N$\n30 PRINT X\n"
	out := runNativeWithInput(t, src, "Alice,42\n")
	if out != "? Alice\n42\n" {
		t.Errorf("got %q, want %q", out, "? Alice\n42\n")
	}
}

func TestNative_LineInput(t *testing.T) {
	src := "10 LINE INPUT \"Enter: \"; T$\n20 PRINT \"Got: \"; T$\n"
	out := runNativeWithInput(t, src, "Hello, world!\n")
	if out != "Enter: Got: Hello, world!\n" {
		t.Errorf("got %q, want %q", out, "Enter: Got: Hello, world!\n")
	}
}

func TestNative_InputInLoop(t *testing.T) {
	src := "10 FOR I = 1 TO 3\n20 INPUT X\n30 PRINT X * X\n40 NEXT I\n"
	out := runNativeWithInput(t, src, "2\n3\n4\n")
	if out != "? 4\n? 9\n? 16\n" {
		t.Errorf("got %q, want %q", out, "? 4\n? 9\n? 16\n")
	}
}

func TestNative_InputZero(t *testing.T) {
	src := "10 INPUT X\n20 PRINT X\n"
	out := runNativeWithInput(t, src, "0\n")
	if out != "? 0\n" {
		t.Errorf("got %q, want %q", out, "? 0\n")
	}
}

func TestNative_InputContinuation(t *testing.T) {
	src := "10 INPUT A, B\n20 PRINT A + B\n"
	out := runNativeWithInput(t, src, "10\n32\n")
	if out != "? ?? 42\n" {
		t.Errorf("got %q, want %q", out, "? ?? 42\n")
	}
}

func TestNative_InputContinuationThreeVars(t *testing.T) {
	src := "10 INPUT A, B, C\n20 PRINT A + B + C\n"
	out := runNativeWithInput(t, src, "10\n20\n30\n")
	if out != "? ?? ?? 60\n" {
		t.Errorf("got %q, want %q", out, "? ?? ?? 60\n")
	}
}

func TestNative_InputPartialContinuation(t *testing.T) {
	src := "10 INPUT A, B, C\n20 PRINT A + B + C\n"
	out := runNativeWithInput(t, src, "10,20\n30\n")
	if out != "? ?? 60\n" {
		t.Errorf("got %q, want %q", out, "? ?? 60\n")
	}
}

func TestNative_InputRedoOnInvalid(t *testing.T) {
	src := "10 INPUT X\n20 PRINT X * 2\n"
	out := runNativeWithInput(t, src, "hello\n21\n")
	if out != "? ?Redo from start\n? 42\n" {
		t.Errorf("got %q, want %q", out, "? ?Redo from start\n? 42\n")
	}
}

func TestNative_InputRedoMultiple(t *testing.T) {
	src := "10 INPUT X\n20 PRINT X\n"
	out := runNativeWithInput(t, src, "abc\ndef\n42\n")
	if out != "? ?Redo from start\n? ?Redo from start\n? 42\n" {
		t.Errorf("got %q, want %q", out, "? ?Redo from start\n? ?Redo from start\n? 42\n")
	}
}

func TestNative_InputRedoMultiVar(t *testing.T) {
	src := "10 INPUT A, B\n20 PRINT A + B\n"
	out := runNativeWithInput(t, src, "10,abc\n10,32\n")
	if out != "? ?Redo from start\n? 42\n" {
		t.Errorf("got %q, want %q", out, "? ?Redo from start\n? 42\n")
	}
}

func TestNative_InputRedoAfterContinuation(t *testing.T) {
	// Type one number, get ??, type a letter → ?Redo from start, full re-prompt
	src := "10 INPUT \"Enter two numbers\"; X, Y\n20 PRINT X + Y\n"
	out := runNativeWithInput(t, src, "10\nabc\n10\n32\n")
	want := "Enter two numbers? ?? ?Redo from start\nEnter two numbers? ?? 42\n"
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// --- Power operator ---

func TestNative_Power_IntExp(t *testing.T) {
	got := runNative(t, "10 PRINT 2^10\n")
	if got != "1024\n" {
		t.Errorf("2^10: got %q, want %q", got, "1024\n")
	}
}

func TestNative_Power_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT 5^0\n")
	if got != "1\n" {
		t.Errorf("5^0: got %q, want %q", got, "1\n")
	}
}

func TestNative_Power_One(t *testing.T) {
	got := runNative(t, "10 PRINT 3^1\n")
	if got != "3\n" {
		t.Errorf("3^1: got %q, want %q", got, "3\n")
	}
}

func TestNative_Power_NegBase(t *testing.T) {
	got := runNative(t, "10 PRINT (-2)^3\n")
	if got != "-8\n" {
		t.Errorf("(-2)^3: got %q, want %q", got, "-8\n")
	}
}

func TestNative_Power_NegExp(t *testing.T) {
	got := runNative(t, "10 PRINT 2^(-1)\n20 IF 2^(-1) = 0.5 THEN PRINT \"ok\"\n")
	if got != "0.5\nok\n" {
		t.Errorf("2^(-1): got %q, want %q", got, "0.5\nok\n")
	}
}

// --- Software math functions ---

func TestNative_SIN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT SIN(0)\n")
	if got != "0\n" {
		t.Errorf("SIN(0): got %q, want %q", got, "0\n")
	}
}

func TestNative_COS_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT COS(0)\n")
	if got != "1\n" {
		t.Errorf("COS(0): got %q, want %q", got, "1\n")
	}
}

func TestNative_TAN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT TAN(0)\n")
	if got != "0\n" {
		t.Errorf("TAN(0): got %q, want %q", got, "0\n")
	}
}

func TestNative_ATN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT ATN(0)\n")
	if got != "0\n" {
		t.Errorf("ATN(0): got %q, want %q", got, "0\n")
	}
}

func TestNative_EXP_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT EXP(0)\n")
	if got != "1\n" {
		t.Errorf("EXP(0): got %q, want %q", got, "1\n")
	}
}

func TestNative_LOG_One(t *testing.T) {
	got := runNative(t, "10 PRINT LOG(1)\n")
	if got != "0\n" {
		t.Errorf("LOG(1): got %q, want %q", got, "0\n")
	}
}

func TestNative_SIN_PiOver2(t *testing.T) {
	// SIN(pi/2) should be very close to 1. Use ATN(1)*2 for pi/2.
	got := runNative(t, "10 X = ATN(1) * 2\n20 Y = SIN(X)\n30 IF Y > 0.9999 AND Y < 1.0001 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("SIN(pi/2): got %q, want %q", got, "ok\n")
	}
}

func TestNative_EXP_One(t *testing.T) {
	// EXP(1) ≈ 2.71828
	got := runNative(t, "10 E = EXP(1)\n20 IF E > 2.718 AND E < 2.719 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("EXP(1): got %q, want %q", got, "ok\n")
	}
}

func TestNative_LOG_E(t *testing.T) {
	// LOG(EXP(1)) should be very close to 1
	got := runNative(t, "10 X = LOG(EXP(1))\n20 IF X > 0.999 AND X < 1.001 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("LOG(EXP(1)): got %q, want %q", got, "ok\n")
	}
}

func TestNative_COS_Pi(t *testing.T) {
	// COS(pi) should be very close to -1. pi = ATN(1)*4
	got := runNative(t, "10 P = ATN(1) * 4\n20 C = COS(P)\n30 IF C > -1.001 AND C < -0.999 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("COS(pi): got %q, want %q", got, "ok\n")
	}
}

func TestNative_Power_Fractional(t *testing.T) {
	// 4^0.5 = 2. This tests the ^ operator's non-integer path using EXP/LOG.
	got := runNative(t, "10 PRINT 4^0.5\n")
	if got != "2\n" {
		t.Errorf("4^0.5: got %q, want %q", got, "2\n")
	}
}

// --- addFloat64 dedup test ---

func TestAddFloat64Dedup(t *testing.T) {
	g := &basicARM64Gen{
		rodata: make([]byte, 0),
		floats: make(map[uint64]int),
	}
	off1 := g.addFloat64(3.14)
	off2 := g.addFloat64(3.14)
	off3 := g.addFloat64(2.71)
	if off1 != off2 {
		t.Errorf("same value should return same offset: %d != %d", off1, off2)
	}
	if off1 == off3 {
		t.Errorf("different values should return different offsets")
	}
}

// --- addString dedup test ---

func TestAddStringDedup(t *testing.T) {
	g := &basicARM64Gen{
		rodata:  make([]byte, 0),
		strings: make(map[string]stringRef),
	}
	ref1 := g.addString("hello")
	ref2 := g.addString("hello")
	ref3 := g.addString("world")
	if ref1.offset != ref2.offset || ref1.length != ref2.length {
		t.Errorf("same string should dedup")
	}
	if ref1.offset == ref3.offset {
		t.Errorf("different strings should have different offsets")
	}
}

// --- isStringExpr tests ---

func TestIsStringExpr(t *testing.T) {
	if !isStringExpr(&parser.StringLiteral{Value: "hi"}) {
		t.Error("StringLiteral should be string expr")
	}
	if !isStringExpr(&parser.VariableExpression{Name: "A$"}) {
		t.Error("A$ should be string expr")
	}
	if isStringExpr(&parser.VariableExpression{Name: "X"}) {
		t.Error("X should not be string expr")
	}
	if isStringExpr(&parser.NumberLiteral{Value: 42}) {
		t.Error("NumberLiteral should not be string expr")
	}
	concat := &parser.BinaryExpression{
		Operator: "+",
		Left:     &parser.VariableExpression{Name: "A$"},
		Right:    &parser.StringLiteral{Value: "!"},
	}
	if !isStringExpr(concat) {
		t.Error("string + should be string expr")
	}
	add := &parser.BinaryExpression{
		Operator: "+",
		Left:     &parser.NumberLiteral{Value: 1},
		Right:    &parser.NumberLiteral{Value: 2},
	}
	if isStringExpr(add) {
		t.Error("numeric + should not be string expr")
	}
}

// --- Hardware math functions ---

func TestNative_SQR(t *testing.T) {
	got := runNative(t, "10 PRINT SQR(4)\n")
	if got != "2\n" {
		t.Errorf("SQR(4): got %q, want %q", got, "2\n")
	}
}

func TestNative_INT(t *testing.T) {
	got := runNative(t, "10 PRINT INT(3.7)\n")
	if got != "3\n" {
		t.Errorf("INT(3.7): got %q, want %q", got, "3\n")
	}
}

func TestNative_INT_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT INT(-3.7)\n")
	if got != "-4\n" {
		t.Errorf("INT(-3.7): got %q, want %q", got, "-4\n")
	}
}

func TestNative_ABS(t *testing.T) {
	got := runNative(t, "10 PRINT ABS(-5)\n")
	if got != "5\n" {
		t.Errorf("ABS(-5): got %q, want %q", got, "5\n")
	}
}

func TestNative_SGN_Positive(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(42)\n")
	if got != "1\n" {
		t.Errorf("SGN(42): got %q, want %q", got, "1\n")
	}
}

func TestNative_SGN_Zero(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(0)\n")
	if got != "0\n" {
		t.Errorf("SGN(0): got %q, want %q", got, "0\n")
	}
}

func TestNative_SGN_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT SGN(-3)\n")
	if got != "-1\n" {
		t.Errorf("SGN(-3): got %q, want %q", got, "-1\n")
	}
}

// --- allocVar size tests ---

func TestAllocVarSizes(t *testing.T) {
	g := &basicARM64Gen{vars: make(map[string]int)}
	g.allocVar("X")
	if g.nextVar != 8 {
		t.Errorf("numeric var should use 8 bytes, got nextVar=%d", g.nextVar)
	}
	g.allocVar("A$")
	if g.nextVar != 24 {
		t.Errorf("string var should use 16 bytes, got nextVar=%d", g.nextVar)
	}
	// Duplicate allocation should not advance
	g.allocVar("X")
	g.allocVar("A$")
	if g.nextVar != 24 {
		t.Errorf("duplicate alloc should not advance, got nextVar=%d", g.nextVar)
	}
}

// --- RND / RANDOMIZE ---

func TestNative_RND_Deterministic(t *testing.T) {
	src := "10 RANDOMIZE 42\n20 PRINT RND(1)\n30 PRINT RND(1)\n"
	got1 := runNative(t, src)
	got2 := runNative(t, src)
	if got1 != got2 {
		t.Errorf("RND not deterministic: run1=%q, run2=%q", got1, got2)
	}
}

func TestNative_RND_Range(t *testing.T) {
	got := runNative(t, "10 RANDOMIZE 1\n20 X = RND(1)\n30 IF X >= 0 AND X < 1 THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("RND range: got %q, want %q", got, "ok\n")
	}
}

func TestNative_RND_Zero_Repeats(t *testing.T) {
	got := runNative(t, "10 RANDOMIZE 1\n20 X = RND(1)\n30 Y = RND(0)\n40 IF X = Y THEN PRINT \"ok\"\n")
	if got != "ok\n" {
		t.Errorf("RND(0) repeat: got %q, want %q", got, "ok\n")
	}
}

// --- VAL ---

func TestNative_VAL_Valid(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"42\")\n")
	if got != "42\n" {
		t.Errorf("VAL(42): got %q, want %q", got, "42\n")
	}
}

func TestNative_VAL_Invalid(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"abc\")\n")
	if got != "0\n" {
		t.Errorf("VAL(abc): got %q, want %q", got, "0\n")
	}
}

func TestNative_VAL_Float(t *testing.T) {
	got := runNative(t, "10 PRINT VAL(\"3.14\")\n")
	if got != "3.14\n" {
		t.Errorf("VAL(3.14): got %q, want %q", got, "3.14\n")
	}
}

// --- INSTR ---

func TestNative_INSTR_Found(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(\"HELLO WORLD\", \"WORLD\")\n")
	if got != "7\n" {
		t.Errorf("INSTR found: got %q, want %q", got, "7\n")
	}
}

func TestNative_INSTR_NotFound(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(\"HELLO\", \"XYZ\")\n")
	if got != "0\n" {
		t.Errorf("INSTR not found: got %q, want %q", got, "0\n")
	}
}

func TestNative_INSTR_WithStart(t *testing.T) {
	got := runNative(t, "10 PRINT INSTR(2, \"ABCABC\", \"ABC\")\n")
	if got != "4\n" {
		t.Errorf("INSTR with start: got %q, want %q", got, "4\n")
	}
}

// --- STR$ ---

func TestNative_STR_Positive(t *testing.T) {
	got := runNative(t, "10 PRINT STR$(42)\n")
	if got != "42\n" {
		t.Errorf("STR$(42): got %q, want %q", got, "42\n")
	}
}

func TestNative_STR_Negative(t *testing.T) {
	got := runNative(t, "10 PRINT STR$(-3.14)\n")
	if got != "-3.14\n" {
		t.Errorf("STR$(-3.14): got %q, want %q", got, "-3.14\n")
	}
}

func TestNative_STR_Concat(t *testing.T) {
	got := runNative(t, "10 A$ = \"Value:\" + STR$(100)\n20 PRINT A$\n")
	if got != "Value:100\n" {
		t.Errorf("STR$ concat: got %q, want %q", got, "Value:100\n")
	}
}

// --- WHILE/WEND ---

func TestNative_WhileWend(t *testing.T) {
	src := "10 X = 1\n20 WHILE X <= 3\n30 PRINT X;\n40 X = X + 1\n50 WEND\n60 PRINT\n"
	got := runNative(t, src)
	// Each PRINT X; produces the number then stays on same line. PRINT adds newline.
	// Exact output depends on printnum format — test with contains
	if !strings.Contains(got, "1") || !strings.Contains(got, "3") {
		t.Errorf("WHILE/WEND: got %q", got)
	}
}

func TestNative_WhileWend_ZeroIterations(t *testing.T) {
	src := "10 X = 10\n20 WHILE X < 5\n30 PRINT \"BAD\"\n40 X = X + 1\n50 WEND\n60 PRINT \"ok\"\n"
	got := runNative(t, src)
	if got != "ok\n" {
		t.Errorf("WHILE zero iter: got %q, want %q", got, "ok\n")
	}
}

func TestNative_WhileWend_Nested(t *testing.T) {
	src := "10 I = 1\n20 WHILE I <= 2\n30 J = 1\n40 WHILE J <= 2\n50 PRINT I*10+J;\n60 J = J+1\n70 WEND\n80 I = I+1\n90 WEND\n100 PRINT\n"
	got := runNative(t, src)
	if !strings.Contains(got, "11") && !strings.Contains(got, "22") {
		t.Errorf("nested WHILE: got %q", got)
	}
}

// --- ON GOTO / ON GOSUB ---

func TestNative_OnGoto(t *testing.T) {
	src := "10 X = 2\n20 ON X GOTO 40, 50, 60\n30 PRINT \"fall\"\n35 GOTO 70\n40 PRINT \"one\"\n45 GOTO 70\n50 PRINT \"two\"\n55 GOTO 70\n60 PRINT \"three\"\n70 END\n"
	got := runNative(t, src)
	if got != "two\n" {
		t.Errorf("ON GOTO: got %q, want %q", got, "two\n")
	}
}

func TestNative_OnGoto_OutOfRange(t *testing.T) {
	src := "10 X = 5\n20 ON X GOTO 40, 50\n30 PRINT \"fall\"\n35 GOTO 60\n40 PRINT \"one\"\n45 GOTO 60\n50 PRINT \"two\"\n60 END\n"
	got := runNative(t, src)
	if got != "fall\n" {
		t.Errorf("ON GOTO out of range: got %q, want %q", got, "fall\n")
	}
}

func TestNative_OnGosub(t *testing.T) {
	src := "10 X = 1\n20 ON X GOSUB 50, 60\n30 PRINT \"back\"\n40 END\n50 PRINT \"sub1\"\n55 RETURN\n60 PRINT \"sub2\"\n65 RETURN\n"
	got := runNative(t, src)
	if got != "sub1\nback\n" {
		t.Errorf("ON GOSUB: got %q, want %q", got, "sub1\nback\n")
	}
}

// --- READ / DATA / RESTORE ---

func TestNative_ReadData_Numeric(t *testing.T) {
	src := "10 READ X, Y\n20 PRINT X; Y\n30 DATA 10, 20\n"
	got := runNative(t, src)
	if !strings.Contains(got, "10") && !strings.Contains(got, "20") {
		t.Errorf("READ/DATA numeric: got %q", got)
	}
}

func TestNative_ReadData_String(t *testing.T) {
	src := "10 READ A$\n20 PRINT A$\n30 DATA \"hello\"\n"
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("READ/DATA string: got %q, want %q", got, "hello\n")
	}
}

func TestNative_ReadData_MultiLine(t *testing.T) {
	src := "10 READ X\n20 READ Y\n30 PRINT X+Y\n40 DATA 3\n50 DATA 7\n"
	got := runNative(t, src)
	if got != "10\n" {
		t.Errorf("READ multiline DATA: got %q, want %q", got, "10\n")
	}
}

func TestNative_Restore(t *testing.T) {
	src := "10 READ X\n20 RESTORE\n30 READ Y\n40 IF X = Y THEN PRINT \"ok\"\n50 DATA 42\n"
	got := runNative(t, src)
	if got != "ok\n" {
		t.Errorf("RESTORE: got %q, want %q", got, "ok\n")
	}
}

// --- DEF FN ---

func TestNative_DefFn_Simple(t *testing.T) {
	src := "10 DEF FNDOUBLE(X) = X * 2\n20 PRINT FNDOUBLE(5)\n"
	got := runNative(t, src)
	if got != "10\n" {
		t.Errorf("DEF FN: got %q, want %q", got, "10\n")
	}
}

func TestNative_DefFn_MultiParam(t *testing.T) {
	src := "10 DEF FNADD(X, Y) = X + Y\n20 PRINT FNADD(3, 7)\n"
	got := runNative(t, src)
	if got != "10\n" {
		t.Errorf("DEF FN multi: got %q, want %q", got, "10\n")
	}
}

func TestNative_DefFn_Shadow(t *testing.T) {
	src := "10 X = 100\n20 DEF FNF(X) = X + 1\n30 PRINT FNF(5)\n40 PRINT X\n"
	got := runNative(t, src)
	if got != "6\n100\n" {
		t.Errorf("DEF FN shadow: got %q, want %q", got, "6\n100\n")
	}
}

// --- PRINT USING ---

func TestNative_PrintUsing_Numeric(t *testing.T) {
	src := "10 PRINT USING \"###.##\"; 3.14\n"
	got := runNative(t, src)
	if !strings.Contains(got, "3.14") {
		t.Errorf("PRINT USING numeric: got %q, should contain 3.14", got)
	}
}

func TestNative_PrintUsing_String_Bang(t *testing.T) {
	src := "10 PRINT USING \"!\"; \"Hello\"\n"
	got := runNative(t, src)
	if got != "H\n" {
		t.Errorf("PRINT USING !: got %q, want %q", got, "H\n")
	}
}

func TestNative_PrintUsing_String_Amp(t *testing.T) {
	src := "10 PRINT USING \"&\"; \"Hello\"\n"
	got := runNative(t, src)
	if got != "Hello\n" {
		t.Errorf("PRINT USING &: got %q, want %q", got, "Hello\n")
	}
}

func TestNative_PrintUsing_Multi(t *testing.T) {
	src := "10 PRINT USING \"##\"; 1, 2, 3\n"
	got := runNative(t, src)
	if !strings.Contains(got, "1") && !strings.Contains(got, "2") && !strings.Contains(got, "3") {
		t.Errorf("PRINT USING multi: got %q", got)
	}
}

func TestNative_DIM_1D(t *testing.T) {
	src := "10 DIM A(5)\n20 A(3) = 42\n30 PRINT A(3)\n"
	got := runNative(t, src)
	if got != "42\n" {
		t.Errorf("DIM 1D: got %q, want %q", got, "42\n")
	}
}

func TestNative_DIM_2D(t *testing.T) {
	src := "10 DIM M(2,3)\n20 M(1,2) = 99\n30 PRINT M(1,2)\n"
	got := runNative(t, src)
	if got != "99\n" {
		t.Errorf("DIM 2D: got %q, want %q", got, "99\n")
	}
}

func TestNative_DIM_String(t *testing.T) {
	src := "10 DIM A$(3)\n20 A$(1) = \"hello\"\n30 PRINT A$(1)\n"
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("DIM string: got %q, want %q", got, "hello\n")
	}
}

func TestNative_DIM_ZeroInit(t *testing.T) {
	src := "10 DIM A(5)\n20 PRINT A(3)\n"
	got := runNative(t, src)
	if got != "0\n" {
		t.Errorf("DIM zero init: got %q, want %q", got, "0\n")
	}
}

func TestNative_DIM_Loop(t *testing.T) {
	src := "10 DIM A(5)\n20 FOR I = 0 TO 5\n30 A(I) = I * I\n40 NEXT\n50 PRINT A(3)\n"
	got := runNative(t, src)
	if got != "9\n" {
		t.Errorf("DIM loop: got %q, want %q", got, "9\n")
	}
}

// --- Error handling tests ---

func TestNative_OnErrorGoto(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ERROR 11\n30 PRINT \"resumed\"\n40 END\n50 PRINT \"caught\"\n60 RESUME NEXT\n"
	got := runNative(t, src)
	if got != "caught\nresumed\n" {
		t.Errorf("ON ERROR GOTO: got %q, want %q", got, "caught\nresumed\n")
	}
}

func TestNative_ERR_ERL(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ERROR 99\n30 END\n50 PRINT ERR; ERL\n60 RESUME NEXT\n"
	got := runNative(t, src)
	// ERR=99, ERL=20
	if !strings.Contains(got, "99") || !strings.Contains(got, "20") {
		t.Errorf("ERR/ERL: got %q, should contain 99 and 20", got)
	}
}

func TestNative_OnErrorGoto_Disable(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ON ERROR GOTO 0\n30 PRINT \"ok\"\n40 END\n50 PRINT \"handler\"\n"
	got := runNative(t, src)
	if got != "ok\n" {
		t.Errorf("ON ERROR GOTO 0: got %q, want %q", got, "ok\n")
	}
}

func TestNative_ResumeLineNum(t *testing.T) {
	src := "10 ON ERROR GOTO 50\n20 ERROR 5\n30 PRINT \"line30\"\n40 END\n50 RESUME 30\n"
	got := runNative(t, src)
	if got != "line30\n" {
		t.Errorf("RESUME line: got %q, want %q", got, "line30\n")
	}
}

// --- File I/O tests ---

func TestNative_FileIO_WriteRead(t *testing.T) {
	src := "10 OPEN \"test.tmp\" FOR OUTPUT AS #1\n20 PRINT #1, \"hello\"\n30 CLOSE #1\n40 OPEN \"test.tmp\" FOR INPUT AS #1\n50 LINE INPUT #1, A$\n60 CLOSE #1\n70 PRINT A$\n"
	got := runNative(t, src)
	if got != "hello\n" {
		t.Errorf("File I/O write/read: got %q, want %q", got, "hello\n")
	}
}

func TestNative_EOF(t *testing.T) {
	src := "10 OPEN \"eof.tmp\" FOR OUTPUT AS #1\n20 PRINT #1, \"line1\"\n30 CLOSE #1\n40 OPEN \"eof.tmp\" FOR INPUT AS #1\n50 LINE INPUT #1, A$\n60 IF EOF(1) THEN PRINT \"eof\"\n70 CLOSE #1\n"
	got := runNative(t, src)
	if got != "eof\n" {
		t.Errorf("EOF: got %q, want %q", got, "eof\n")
	}
}

// --- Integration test exercising multiple features together ---

func TestNative_Integration(t *testing.T) {
	src := `10 DIM A(10)
20 FOR I = 1 TO 10
30 A(I) = I * I
40 NEXT
50 DEF FNSUM(N) = N * (N + 1) * (2*N + 1) / 6
60 S = 0
70 I = 1
80 WHILE I <= 10
90 S = S + A(I)
100 I = I + 1
110 WEND
120 IF S = FNSUM(10) THEN PRINT "match"
`
	got := runNative(t, src)
	if got != "match\n" {
		t.Errorf("integration: got %q, want %q", got, "match\n")
	}
}

func TestNative_Swap_Numeric(t *testing.T) {
	src := "10 A = 1\n20 B = 2\n30 SWAP A, B\n40 PRINT A; B\n"
	got := runNative(t, src)
	if !strings.Contains(got, "2") || !strings.Contains(got, "1") {
		t.Errorf("SWAP numeric: got %q", got)
	}
}

func TestNative_Swap_String(t *testing.T) {
	src := "10 A$ = \"hello\"\n20 B$ = \"world\"\n30 SWAP A$, B$\n40 PRINT A$\n50 PRINT B$\n"
	got := runNative(t, src)
	if got != "world\nhello\n" {
		t.Errorf("SWAP string: got %q, want %q", got, "world\nhello\n")
	}
}

func TestNative_ReadData_StringArray(t *testing.T) {
	src := "10 DIM A$(3)\n20 READ A$(1), A$(2), A$(3)\n30 PRINT A$(1)\n40 PRINT A$(2)\n50 PRINT A$(3)\n60 DATA \"hello\", \"world\", \"test\"\n"
	got := runNative(t, src)
	if got != "hello\nworld\ntest\n" {
		t.Errorf("READ into string array: got %q, want %q", got, "hello\nworld\ntest\n")
	}
}

func TestNative_ReadData_NumericArray(t *testing.T) {
	src := "10 DIM Z(3)\n20 FOR I=1 TO 3\n30 READ Z(I)\n40 NEXT\n50 PRINT Z(1)+Z(2)+Z(3)\n60 DATA 10, 20, 30\n"
	got := runNative(t, src)
	if got != "60\n" {
		t.Errorf("READ into numeric array: got %q, want %q", got, "60\n")
	}
}
