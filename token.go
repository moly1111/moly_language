package main

// 词法单元类型定义
type TokenType string

const (
	// 关键字
	TokenFor        TokenType = "FOR"
	TokenBreak      TokenType = "BREAK"
	TokenIf         TokenType = "IF"
	TokenElif       TokenType = "ELIF"
	TokenElse       TokenType = "ELSE"
	TokenPut        TokenType = "PUT"
	TokenAbayo      TokenType = "ABAYO"
	TokenLParen     TokenType = "LPAREN"
	TokenRParen     TokenType = "RPAREN"
	TokenLBrack     TokenType = "LBRACK" // [
	TokenRBrack     TokenType = "RBRACK" // ]
	TokenLBrace     TokenType = "LBRACE" // {
	TokenRBrace     TokenType = "RBRACE" // }
	TokenDot        TokenType = "DOT"   // .
	TokenString     TokenType = "STRING"
	TokenNumber     TokenType = "NUMBER"
	TokenIdentifier TokenType = "IDENT"

	// 运算符
	TokenPlus     TokenType = "PLUS"
	TokenMinus    TokenType = "MINUS"
	TokenMultiply TokenType = "MULTIPLY"
	TokenDivide   TokenType = "DIVIDE"

	TokenAssign TokenType = "ASSIGN" // =
	TokenComma  TokenType = "COMMA"  // ,
	TokenColon  TokenType = "COLON"  // :

	// 比较运算符
	TokenLT TokenType = "LT" // <
	TokenGT TokenType = "GT" // >
	TokenLE TokenType = "LE" // <=
	TokenGE TokenType = "GE" // >=
	TokenEQ TokenType = "EQ" // ==
	TokenNE TokenType = "NE" // !=

	// 逻辑运算符
	TokenAnd   TokenType = "AND"
	TokenOr    TokenType = "OR"
	TokenIn    TokenType = "IN"    // in
	TokenNotIn TokenType = "NOTIN" // not in

	// 布尔字面量
	TokenTrue  TokenType = "TRUE"
	TokenFalse TokenType = "FALSE"

	// 函数定义与返回
	TokenDef    TokenType = "DEF"
	TokenReturn TokenType = "RETURN"

	// 字面量与异常
	TokenNone   TokenType = "NONE"
	TokenTry    TokenType = "TRY"
	TokenExcept TokenType = "EXCEPT"

	// 结构化换行/缩进（Python 风格块结构）
	TokenNewline TokenType = "NEWLINE"
	TokenIndent  TokenType = "INDENT"
	TokenDedent  TokenType = "DEDENT"

	// 空白/注释等可忽略内容
	TokenSkip  TokenType = "SKIP"
	TokenError TokenType = "ERROR"
	TokenEOF   TokenType = "EOF"
)

// Token 表示词法分析后的最小单元
type Token struct {
	Type   TokenType
	Value  string
	Line   int // 行号，从 1 开始，用于报错
	Column int // 列号，从 1 开始
}

// 内置关键字，用于校验循环名/变量名不得与之冲突
var Keywords = map[string]bool{
	"for": true, "break": true, "if": true, "elif": true, "else": true,
	"put": true, "abayo": true, "and": true, "or": true,
	"in": true, "not": true, "True": true, "False": true,
	"def": true, "return": true,
	"None": true, "try": true, "except": true,
}
