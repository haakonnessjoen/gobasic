package lexer

import (
	"testing"
)

// Mock token types for testing (mirrors what goyacc generates)
var testTokenTypes = map[string]int{
	"NUMBER":  1,
	"STRING":  2,
	"PRINT":   3,
	"GOTO":    4,
	"NEWLINE": 5,
	"ILLEGAL": 6,
	"IDENT":   7,
}

func TestLexHelloWorld(t *testing.T) {
	l := New(`10 PRINT "Hello world"`)

	tests := []struct {
		wantType int
		wantLit  string
	}{
		{1, "10"},
		{3, "PRINT"},
		{2, "Hello world"},
	}

	for i, tt := range tests {
		tok, lit := l.NextToken(testTokenTypes)
		if tok != tt.wantType {
			t.Errorf("token %d: type = %d, want %d", i, tok, tt.wantType)
		}
		if lit != tt.wantLit {
			t.Errorf("token %d: literal = %q, want %q", i, lit, tt.wantLit)
		}
	}

	// Should be EOF
	tok, _ := l.NextToken(testTokenTypes)
	if tok != 0 {
		t.Errorf("expected EOF, got token type %d", tok)
	}
}

func TestLexGotoLoop(t *testing.T) {
	l := New("10 PRINT \"Hi\"\n20 GOTO 10\n")

	expected := []struct {
		wantType int
		wantLit  string
	}{
		{1, "10"},
		{3, "PRINT"},
		{2, "Hi"},
		{5, "\n"},
		{1, "20"},
		{4, "GOTO"},
		{1, "10"},
		{5, "\n"},
	}

	for i, tt := range expected {
		tok, lit := l.NextToken(testTokenTypes)
		if tok != tt.wantType || lit != tt.wantLit {
			t.Errorf("token %d: got (%d, %q), want (%d, %q)", i, tok, lit, tt.wantType, tt.wantLit)
		}
	}
}

func TestLexDecimalNumber(t *testing.T) {
	l := New("3.14")
	tok, lit := l.NextToken(testTokenTypes)
	if tok != 1 || lit != "3.14" {
		t.Errorf("got (%d, %q), want (1, \"3.14\")", tok, lit)
	}
}

func TestLexCaseInsensitive(t *testing.T) {
	l := New("print")
	tok, lit := l.NextToken(testTokenTypes)
	if tok != 3 || lit != "PRINT" {
		t.Errorf("got (%d, %q), want (3, \"PRINT\")", tok, lit)
	}
}
