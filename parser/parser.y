%{
package parser

import (
	"gobasic/lexer"
	"strconv"
)

var result *Program
%}

%union {
	num         float64
	str         string
	line        *Line
	lines       []*Line
	stmt        Statement
	expr        Expression
	program     *Program
	printitems  []PrintItem
	printitem   PrintItem
	idents      []string
	exprs       []Expression
	arraydecls  []ArrayDecl
	arraydecl   ArrayDecl
	nums        []int
	readtargets []ReadTarget
	readtarget  ReadTarget
	fielditems  []FieldItem
	fielditem   FieldItem
}

%token <num> NUMBER
%token <str> STRING IDENT
%token PRINT GOTO LET NEWLINE ILLEGAL IF THEN ELSE INPUT FOR TO STEP NEXT GOSUB RETURN END REM READ DATA RESTORE DIM ON WHILE WEND DEF RANDOMIZE STOP SWAP LINE CLS ERROR RESUME USING CHAIN COMMON CLEAR SYSTEM DEFINT DEFSNG DEFDBL DEFSTR WRITE OPEN CLOSE AS APPEND OUTPUT LPRINT TRON TROFF ERASE OPTION BASE FIELD LSET RSET PUT GET POKE WIDTH NULL RANDOM
%token LTEQ GTEQ NOTEQ
%token AND OR NOT XOR EQV IMP
%token MOD

%left IMP
%left EQV
%left XOR
%left OR
%left AND
%right NOT
%left '=' '<' '>' LTEQ GTEQ NOTEQ
%left '+' '-'
%left MOD
%left '\\'
%left '*' '/'
%right '^'
%right UMINUS

%type <program> program
%type <lines>   lines
%type <line>    line
%type <stmt>    statement statement_list
%type <expr>    expression
%type <printitems> print_list
%type <printitem>  print_item
%type <idents> ident_list
%type <exprs>  expr_list
%type <arraydecls> dim_list
%type <arraydecl>  dim_item
%type <readtargets> read_list
%type <readtarget>  read_target
%type <nums> number_list
%type <fielditems> field_list
%type <fielditem> field_item
%type <exprs> close_list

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
	| NUMBER statement_list NEWLINE
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	| NUMBER statement_list
	{
		$$ = &Line{Number: int($1), Statement: $2}
	}
	;

statement_list:
	statement
	{
		$$ = $1
	}
	| statement_list ':' statement
	{
		// Build or extend a CompoundStatement
		if cs, ok := $1.(*CompoundStatement); ok {
			cs.Statements = append(cs.Statements, $3)
			$$ = cs
		} else {
			$$ = &CompoundStatement{Statements: []Statement{$1, $3}}
		}
	}
	| statement_list ':'
	{
		// Trailing colon — no additional statement
		$$ = $1
	}
	| statement_list ';'
	{
		// Trailing semicolon — tolerated as statement terminator
		$$ = $1
	}
	;

statement:
	PRINT
	{
		$$ = &PrintStatement{}
	}
	| PRINT print_list
	{
		$$ = &PrintStatement{Items: $2}
	}
	| PRINT USING expression ';' expr_list
	{
		$$ = &PrintUsingStatement{Format: $3, Items: $5}
	}
	| PRINT USING expression ';' expr_list ';'
	{
		$$ = &PrintUsingStatement{Format: $3, Items: $5, TrailingSemicolon: true}
	}
	| GOTO NUMBER
	{
		$$ = &GotoStatement{Target: int($2)}
	}
	| LET IDENT '=' expression
	{
		$$ = &LetStatement{Variable: $2, Value: $4}
	}
	| IDENT '=' expression
	{
		$$ = &LetStatement{Variable: $1, Value: $3}
	}
	| IDENT '(' IDENT ',' expression ',' expression ')' '=' expression
	{
		if $1 == "MID$" {
			$$ = &MidAssignStatement{Variable: $3, Start: $5, Length: $7, Value: $10}
		} else {
			// Array assignment: A(X,Y,Z) = expr — first index is a variable
			indices := []Expression{&VariableExpression{Name: $3}, $5, $7}
			$$ = &ArrayAssignStatement{Name: $1, Indices: indices, Value: $10}
		}
	}
	| IDENT '(' IDENT ',' expression ')' '=' expression
	{
		if $1 == "MID$" {
			$$ = &MidAssignStatement{Variable: $3, Start: $5, Value: $8}
		} else {
			// Array assignment: A(X,Y) = expr — first index is a variable
			indices := []Expression{&VariableExpression{Name: $3}, $5}
			$$ = &ArrayAssignStatement{Name: $1, Indices: indices, Value: $8}
		}
	}
	| IF expression THEN statement_list ELSE statement_list
	{
		$$ = &IfStatement{Condition: $2, Consequent: $4, Alternative: $6}
	}
	| IF expression THEN statement_list
	{
		$$ = &IfStatement{Condition: $2, Consequent: $4}
	}
	| IF expression THEN NUMBER
	{
		$$ = &IfStatement{Condition: $2, Consequent: &GotoStatement{Target: int($4)}}
	}
	| IF expression THEN NUMBER ELSE NUMBER
	{
		$$ = &IfStatement{Condition: $2, Consequent: &GotoStatement{Target: int($4)}, Alternative: &GotoStatement{Target: int($6)}}
	}
	| IF expression THEN NUMBER ELSE statement_list
	{
		$$ = &IfStatement{Condition: $2, Consequent: &GotoStatement{Target: int($4)}, Alternative: $6}
	}
	| IF expression THEN statement_list ELSE NUMBER
	{
		$$ = &IfStatement{Condition: $2, Consequent: $4, Alternative: &GotoStatement{Target: int($6)}}
	}
	| IF expression GOTO NUMBER
	{
		$$ = &IfStatement{Condition: $2, Consequent: &GotoStatement{Target: int($4)}}
	}
	| IF expression GOSUB NUMBER
	{
		$$ = &IfStatement{Condition: $2, Consequent: &GosubStatement{Target: int($4)}}
	}
	| INPUT ident_list
	{
		$$ = &InputStatement{Variables: $2}
	}
	| INPUT STRING ';' ident_list
	{
		$$ = &InputStatement{Prompt: $2, Variables: $4}
	}
	| INPUT STRING ',' ident_list
	{
		$$ = &InputStatement{Prompt: $2, Variables: $4}
	}
	| FOR IDENT '=' expression TO expression
	{
		$$ = &ForStatement{Variable: $2, Start: $4, End: $6}
	}
	| FOR IDENT '=' expression TO expression STEP expression
	{
		$$ = &ForStatement{Variable: $2, Start: $4, End: $6, Step: $8}
	}
	| NEXT
	{
		$$ = &NextStatement{}
	}
	| NEXT IDENT
	{
		$$ = &NextStatement{Variable: $2}
	}
	| NEXT IDENT ',' ident_list
	{
		// NEXT I, J, K → CompoundStatement{NEXT I, NEXT J, NEXT K}
		stmts := []Statement{&NextStatement{Variable: $2}}
		for _, v := range $4 {
			stmts = append(stmts, &NextStatement{Variable: v})
		}
		$$ = &CompoundStatement{Statements: stmts}
	}
	| GOSUB NUMBER
	{
		$$ = &GosubStatement{Target: int($2)}
	}
	| RETURN
	{
		$$ = &ReturnStatement{}
	}
	| END
	{
		$$ = &EndStatement{}
	}
	| SYSTEM
	{
		$$ = &EndStatement{}
	}
	| REM
	{
		$$ = &RemStatement{}
	}
	| DEFINT IDENT '-' IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFINT IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFSNG IDENT '-' IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFSNG IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFDBL IDENT '-' IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFDBL IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFSTR IDENT '-' IDENT
	{
		$$ = &RemStatement{}
	}
	| DEFSTR IDENT
	{
		$$ = &RemStatement{}
	}
	| READ read_list
	{
		$$ = &ReadStatement{Targets: $2}
	}
	| DATA expr_list
	{
		$$ = &DataStatement{Values: $2}
	}
	| RESTORE
	{
		$$ = &RestoreStatement{}
	}
	| RESTORE NUMBER
	{
		$$ = &RestoreStatement{Target: int($2)}
	}
	| DIM dim_list
	{
		$$ = &DimStatement{Arrays: $2}
	}
	| LET IDENT '(' expr_list ')' '=' expression
	{
		$$ = &ArrayAssignStatement{Name: $2, Indices: $4, Value: $7}
	}
	| IDENT '(' expr_list ')' '=' expression
	{
		$$ = &ArrayAssignStatement{Name: $1, Indices: $3, Value: $6}
	}
	| ON expression GOTO number_list
	{
		$$ = &OnGotoStatement{Expr: $2, Targets: $4}
	}
	| ON expression GOSUB number_list
	{
		$$ = &OnGosubStatement{Expr: $2, Targets: $4}
	}
	| WHILE expression
	{
		$$ = &WhileStatement{Condition: $2}
	}
	| WEND
	{
		$$ = &WendStatement{}
	}
	| DEF IDENT '(' ident_list ')' '=' expression
	{
		$$ = &DefFnStatement{Name: $2, Params: $4, Body: $7}
	}
	| DEF IDENT '=' expression
	{
		$$ = &DefFnStatement{Name: $2, Body: $4}
	}
	| RANDOMIZE expression
	{
		$$ = &RandomizeStatement{Seed: $2}
	}
	| RANDOMIZE
	{
		$$ = &RandomizeStatement{}
	}
	| STOP
	{
		$$ = &StopStatement{}
	}
	| SWAP IDENT ',' IDENT
	{
		$$ = &SwapStatement{Var1: $2, Var2: $4}
	}
	| LINE INPUT IDENT
	{
		$$ = &LineInputStatement{Variable: $3}
	}
	| LINE INPUT STRING ';' IDENT
	{
		$$ = &LineInputStatement{Prompt: $3, Variable: $5}
	}
	| CLS
	{
		$$ = &ClsStatement{}
	}
	| ERROR expression
	{
		$$ = &ErrorStatement{Code: $2}
	}
	| ON ERROR GOTO NUMBER
	{
		$$ = &OnErrorGotoStatement{Target: int($4)}
	}
	| RESUME
	{
		$$ = &ResumeStatement{}
	}
	| RESUME NEXT
	{
		$$ = &ResumeStatement{Next: true}
	}
	| RESUME NUMBER
	{
		$$ = &ResumeStatement{Target: int($2)}
	}
	| WRITE
	{
		$$ = &WriteStatement{}
	}
	| WRITE expr_list
	{
		$$ = &WriteStatement{Items: $2}
	}
	| WRITE '#' expression ',' expr_list
	{
		$$ = &WriteFileStatement{FileNum: $3, Items: $5}
	}
	| OPEN expression FOR INPUT AS '#' expression
	{
		$$ = &OpenStatement{Filename: $2, Mode: "INPUT", FileNum: $7}
	}
	| OPEN expression FOR OUTPUT AS '#' expression
	{
		$$ = &OpenStatement{Filename: $2, Mode: "OUTPUT", FileNum: $7}
	}
	| OPEN expression FOR APPEND AS '#' expression
	{
		$$ = &OpenStatement{Filename: $2, Mode: "APPEND", FileNum: $7}
	}
	| CLOSE '#' expression
	{
		$$ = &CloseStatement{FileNums: []Expression{$3}}
	}
	| CLOSE
	{
		$$ = &CloseStatement{}
	}
	| CHAIN expression
	{
		$$ = &ChainStatement{Filename: $2}
	}
	| CHAIN expression ',' expression
	{
		$$ = &ChainStatement{Filename: $2, LineNum: $4}
	}
	| COMMON ident_list
	{
		$$ = &CommonStatement{Variables: $2}
	}
	| CLEAR
	{
		$$ = &ClearStatement{}
	}
	| CLEAR expression
	{
		$$ = &ClearStatement{}
	}
	| CLEAR expression ',' expression
	{
		$$ = &ClearStatement{}
	}
	| PRINT '#' expression ',' print_list
	{
		$$ = &PrintFileStatement{FileNum: $3, Items: $5}
	}
	| PRINT '#' expression ','
	{
		$$ = &PrintFileStatement{FileNum: $3}
	}
	| INPUT '#' expression ',' ident_list
	{
		$$ = &InputFileStatement{FileNum: $3, Variables: $5}
	}
	| LINE INPUT '#' expression ',' IDENT
	{
		$$ = &LineInputFileStatement{FileNum: $4, Variable: $6}
	}
	| OPTION BASE NUMBER
	{
		$$ = &OptionBaseStatement{Base: int($3)}
	}
	| ERASE ident_list
	{
		$$ = &EraseStatement{Arrays: $2}
	}
	| LPRINT
	{
		$$ = &LprintStatement{}
	}
	| LPRINT print_list
	{
		$$ = &LprintStatement{Items: $2}
	}
	| LPRINT USING expression ';' expr_list
	{
		$$ = &LprintUsingStatement{Format: $3, Items: $5}
	}
	| LPRINT USING expression ';' expr_list ';'
	{
		$$ = &LprintUsingStatement{Format: $3, Items: $5, TrailingSemicolon: true}
	}
	| TRON
	{
		$$ = &TronStatement{}
	}
	| TROFF
	{
		$$ = &TroffStatement{}
	}
	| OPEN expression FOR RANDOM AS '#' expression
	{
		$$ = &OpenStatement{Filename: $2, Mode: "RANDOM", FileNum: $7}
	}
	| OPEN expression FOR RANDOM AS '#' expression IDENT '=' expression
	{
		// OPEN ... LEN = reclen (IDENT must be "LEN")
		$$ = &OpenStatement{Filename: $2, Mode: "RANDOM", FileNum: $7, RecLen: $10}
	}
	| OPEN expression ',' '#' expression ',' expression
	{
		// Old-style: OPEN "mode", #n, "file"
		$$ = &OpenStatement{Filename: $7, ModeExpr: $2, FileNum: $5}
	}
	| OPEN expression ',' '#' expression ',' expression ',' expression
	{
		// Old-style: OPEN "mode", #n, "file", reclen
		$$ = &OpenStatement{Filename: $7, ModeExpr: $2, FileNum: $5, RecLen: $9}
	}
	| OPEN expression ',' expression ',' expression
	{
		// Old-style without #: OPEN "mode", n, "file"
		$$ = &OpenStatement{Filename: $6, ModeExpr: $2, FileNum: $4}
	}
	| OPEN expression ',' expression ',' expression ',' expression
	{
		// Old-style without #: OPEN "mode", n, "file", reclen
		$$ = &OpenStatement{Filename: $6, ModeExpr: $2, FileNum: $4, RecLen: $8}
	}
	| CLOSE '#' expression ',' close_list
	{
		$$ = &CloseStatement{FileNums: append([]Expression{$3}, $5...)}
	}
	| FIELD '#' expression ',' field_list
	{
		$$ = &FieldStatement{FileNum: $3, Fields: $5}
	}
	| LSET IDENT '=' expression
	{
		$$ = &LsetStatement{Variable: $2, Value: $4}
	}
	| RSET IDENT '=' expression
	{
		$$ = &RsetStatement{Variable: $2, Value: $4}
	}
	| PUT '#' expression
	{
		$$ = &PutStatement{FileNum: $3}
	}
	| PUT '#' expression ',' expression
	{
		$$ = &PutStatement{FileNum: $3, Record: $5}
	}
	| GET '#' expression
	{
		$$ = &GetStatement{FileNum: $3}
	}
	| GET '#' expression ',' expression
	{
		$$ = &GetStatement{FileNum: $3, Record: $5}
	}
	| POKE expression ',' expression
	{
		$$ = &PokeStatement{}
	}
	| WIDTH expression
	{
		$$ = &WidthStatement{}
	}
	| WIDTH expression ',' expression
	{
		$$ = &WidthStatement{}
	}
	| NULL expression
	{
		$$ = &NullStatement{}
	}
	;

print_list:
	print_item
	{
		$$ = []PrintItem{$1}
	}
	| ',' print_item
	{
		$$ = []PrintItem{{Separator: ","}, $2}
	}
	| ';' print_item
	{
		$$ = []PrintItem{{Separator: ";"}, $2}
	}
	| print_list ';' print_item
	{
		$1[len($1)-1].Separator = ";"
		$$ = append($1, $3)
	}
	| print_list ',' print_item
	{
		$1[len($1)-1].Separator = ","
		$$ = append($1, $3)
	}
	| print_list print_item
	{
		$$ = append($1, $2)
	}
	| print_list ';'
	{
		$1[len($1)-1].Separator = ";"
		$$ = $1
	}
	| print_list ','
	{
		$1[len($1)-1].Separator = ","
		$$ = $1
	}
	;

print_item:
	expression
	{
		$$ = PrintItem{Expr: $1}
	}
	;

ident_list:
	IDENT
	{
		$$ = []string{$1}
	}
	| ident_list ',' IDENT
	{
		$$ = append($1, $3)
	}
	;

expr_list:
	expression
	{
		$$ = []Expression{$1}
	}
	| expr_list ',' expression
	{
		$$ = append($1, $3)
	}
	;

dim_list:
	dim_item
	{
		$$ = []ArrayDecl{$1}
	}
	| dim_list ',' dim_item
	{
		$$ = append($1, $3)
	}
	;

dim_item:
	IDENT '(' expr_list ')'
	{
		$$ = ArrayDecl{Name: $1, Dimensions: $3}
	}
	;

read_list:
	read_target
	{
		$$ = []ReadTarget{$1}
	}
	| read_list ',' read_target
	{
		$$ = append($1, $3)
	}
	;

read_target:
	IDENT
	{
		$$ = ReadTarget{Name: $1}
	}
	| IDENT '(' expr_list ')'
	{
		$$ = ReadTarget{Name: $1, Indices: $3}
	}
	;

number_list:
	NUMBER
	{
		$$ = []int{int($1)}
	}
	| number_list ',' NUMBER
	{
		$$ = append($1, int($3))
	}
	;

close_list:
	'#' expression
	{
		$$ = []Expression{$2}
	}
	| close_list ',' '#' expression
	{
		$$ = append($1, $4)
	}
	;

field_list:
	field_item
	{
		$$ = []FieldItem{$1}
	}
	| field_list ',' field_item
	{
		$$ = append($1, $3)
	}
	;

field_item:
	expression AS IDENT
	{
		$$ = FieldItem{Width: $1, Variable: $3}
	}
	;

expression:
	expression '+' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "+", Right: $3}
	}
	| expression '-' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "-", Right: $3}
	}
	| expression '*' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "*", Right: $3}
	}
	| expression '/' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "/", Right: $3}
	}
	| expression '^' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "^", Right: $3}
	}
	| expression '\\' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "\\", Right: $3}
	}
	| expression MOD expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "MOD", Right: $3}
	}
	| expression '=' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "=", Right: $3}
	}
	| expression '<' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<", Right: $3}
	}
	| expression '>' expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: ">", Right: $3}
	}
	| expression LTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<=", Right: $3}
	}
	| expression GTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: ">=", Right: $3}
	}
	| expression NOTEQ expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "<>", Right: $3}
	}
	| expression AND expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "AND", Right: $3}
	}
	| expression OR expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "OR", Right: $3}
	}
	| expression XOR expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "XOR", Right: $3}
	}
	| expression EQV expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "EQV", Right: $3}
	}
	| expression IMP expression
	{
		$$ = &BinaryExpression{Left: $1, Operator: "IMP", Right: $3}
	}
	| NOT expression
	{
		$$ = &UnaryExpression{Operator: "NOT", Operand: $2}
	}
	| '-' expression %prec UMINUS
	{
		$$ = &UnaryExpression{Operator: "-", Operand: $2}
	}
	| '+' expression %prec UMINUS
	{
		$$ = $2
	}
	| '(' expression ')'
	{
		$$ = $2
	}
	| NUMBER
	{
		$$ = &NumberLiteral{Value: $1}
	}
	| STRING
	{
		$$ = &StringLiteral{Value: $1}
	}
	| IDENT
	{
		$$ = &VariableExpression{Name: $1}
	}
	| IDENT '(' expr_list ')'
	{
		$$ = &ArrayAccessExpression{Name: $1, Indices: $3}
	}
	;

%%

var TokenTypes = map[string]int{
	"NUMBER":  NUMBER,
	"STRING":  STRING,
	"PRINT":   PRINT,
	"GOTO":    GOTO,
	"NEWLINE": NEWLINE,
	"ILLEGAL": ILLEGAL,
	"IDENT":   IDENT,
	"LET":    LET,
	"LTEQ":   LTEQ,
	"GTEQ":   GTEQ,
	"NOTEQ":  NOTEQ,
	"AND":    AND,
	"OR":     OR,
	"NOT":    NOT,
	"IF":     IF,
	"THEN":   THEN,
	"ELSE":   ELSE,
	"INPUT":  INPUT,
	"FOR":  FOR,
	"TO":   TO,
	"STEP": STEP,
	"NEXT":   NEXT,
	"GOSUB":  GOSUB,
	"RETURN": RETURN,
	"END":     END,
	"SYSTEM":  SYSTEM,
	"DEFINT":  DEFINT,
	"DEFSNG":  DEFSNG,
	"DEFDBL":  DEFDBL,
	"DEFSTR":  DEFSTR,
	"WRITE":   WRITE,
	"OPEN":    OPEN,
	"CLOSE":   CLOSE,
	"AS":      AS,
	"APPEND":  APPEND,
	"OUTPUT":  OUTPUT,
	"REM":     REM,
	"READ":    READ,
	"DATA":    DATA,
	"RESTORE": RESTORE,
	"DIM":     DIM,
	"ON":      ON,
	"WHILE": WHILE,
	"WEND":  WEND,
	"DEF":       DEF,
	"MOD":       MOD,
	"RANDOMIZE": RANDOMIZE,
	"STOP":      STOP,
	"SWAP":      SWAP,
	"LINE":      LINE,
	"CLS":       CLS,
	"XOR":       XOR,
	"EQV":       EQV,
	"IMP":       IMP,
	"ERROR":     ERROR,
	"RESUME":    RESUME,
	"USING":     USING,
	"CHAIN":     CHAIN,
	"COMMON":    COMMON,
	"CLEAR":     CLEAR,
	"LPRINT":    LPRINT,
	"TRON":      TRON,
	"TROFF":     TROFF,
	"ERASE":     ERASE,
	"OPTION":    OPTION,
	"BASE":      BASE,
	"FIELD":     FIELD,
	"LSET":      LSET,
	"RSET":      RSET,
	"PUT":       PUT,
	"GET":       GET,
	"POKE":      POKE,
	"WIDTH":     WIDTH,
	"NULL":      NULL,
	"RANDOM":    RANDOM,
}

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
	case IDENT:
		lval.str = lit
	}

	return tok
}

func (b *basicLex) Error(s string) {
	b.lexer.Error(s)
}

func Parse(input string) (*Program, []string) {
	l := lexer.New(input)
	result = nil
	basicParse(&basicLex{lexer: l})
	return result, l.Errors()
}
