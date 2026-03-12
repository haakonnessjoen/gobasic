package lexer

// Token type constants are defined by goyacc in parser/parser.go.
// The lexer references them via the parser package.
// Here we define the Token struct used for error reporting and debugging.

type Token struct {
	Type    int
	Literal string
	Line    int
	Col     int
}
