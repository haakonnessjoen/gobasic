%{
package parser

import (
	"gobasic/lexer"
	"strconv"
)

// result holds the parsed program, set by the parser.
var result *Program
%}

%union {
	num     float64
	str     string
	line    *Line
	lines   []*Line
	stmt    Statement
	expr    Expression
	program *Program
}

%token <num> NUMBER
%token <str> STRING
%token PRINT GOTO NEWLINE ILLEGAL IDENT

%type <program> program
%type <lines>   lines
%type <line>    line
%type <stmt>    statement
%type <expr>    expression

%%

program:
	lines
	{
		result = &Program{Lines: $1}
	}
	;

lines:
	/* empty */
	{
		$$ = nil
	}
	| lines line
	{
		if $2 != nil {
			$$ = append($1, $2)
		} else {
			$$ = $1
		}
	}
	;

line:
	NEWLINE
	{
		$$ = nil
	}
	| NUMBER statement NEWLINE
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	| NUMBER statement
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	;

statement:
	PRINT expression
	{
		$$ = &PrintStatement{Value: $2}
	}
	| GOTO NUMBER
	{
		$$ = &GotoStatement{Target: int($2)}
	}
	;

expression:
	STRING
	{
		$$ = &StringLiteral{Value: $1}
	}
	| NUMBER
	{
		$$ = &NumberLiteral{Value: $1}
	}
	;

%%

// TokenTypes maps token names to goyacc-generated constants.
var TokenTypes = map[string]int{
	"NUMBER":  NUMBER,
	"STRING":  STRING,
	"PRINT":   PRINT,
	"GOTO":    GOTO,
	"NEWLINE": NEWLINE,
	"ILLEGAL": ILLEGAL,
	"IDENT":   IDENT,
}

// basicLex adapts our Lexer to the goyacc yyLexer interface.
type basicLex struct {
	lexer *lexer.Lexer
}

func (b *basicLex) Lex(lval *basicSymType) int {
	tok, lit := b.lexer.NextToken(TokenTypes)

	switch tok {
	case NUMBER:
		val, err := strconv.ParseFloat(lit, 64)
		if err != nil {
			b.lexer.Error("invalid number: " + lit)
			return ILLEGAL
		}
		lval.num = val
	case STRING:
		lval.str = lit
	}

	return tok
}

func (b *basicLex) Error(s string) {
	b.lexer.Error(s)
}

// Parse takes BASIC source code and returns the AST.
func Parse(input string) (*Program, []string) {
	l := lexer.New(input)
	result = nil
	basicParse(&basicLex{lexer: l})
	return result, l.Errors()
}
