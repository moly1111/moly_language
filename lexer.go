package main

import (
	"fmt"
	"regexp"
	"strings"
)

// tokenize 将源码切分为 Token 序列，并生成 Python 风格的块结构 Token：
//   - TokenNewline: 逻辑行结束
//   - TokenIndent / TokenDedent: 缩进块开始/结束
//
// 其他规则：
//   - # 单行注释：从 # 到行尾忽略（字符串内部的 # 不受影响）
//   - 空行/纯注释行只产出 NEWLINE，不触发 INDENT/DEDENT 变化
func tokenize(code string) []Token {
	var tokens []Token

	tokenPatterns := []struct {
		Type    TokenType
		Pattern *regexp.Regexp
	}{
		{TokenSkip, regexp.MustCompile(`^[ \t]+`)},

		// 关键字（必须在标识符之前）
		{TokenFor, regexp.MustCompile(`^for\b`)},
		{TokenBreak, regexp.MustCompile(`^break\b`)},
		{TokenIf, regexp.MustCompile(`^if\b`)},
		{TokenElif, regexp.MustCompile(`^elif\b`)},
		{TokenElse, regexp.MustCompile(`^else\b`)},
		{TokenAnd, regexp.MustCompile(`^and\b`)},
		{TokenOr, regexp.MustCompile(`^or\b`)},
		{TokenNotIn, regexp.MustCompile(`^not\s+in\b`)},
		{TokenIn, regexp.MustCompile(`^in\b`)},
		{TokenTrue, regexp.MustCompile(`^True\b`)},
		{TokenFalse, regexp.MustCompile(`^False\b`)},
		{TokenDef, regexp.MustCompile(`^def\b`)},
		{TokenReturn, regexp.MustCompile(`^return\b`)},
		{TokenTry, regexp.MustCompile(`^try\b`)},
		{TokenExcept, regexp.MustCompile(`^except\b`)},
		{TokenNone, regexp.MustCompile(`^None\b`)},
		{TokenPut, regexp.MustCompile(`^put\b`)},
		{TokenAbayo, regexp.MustCompile(`^abayo\b`)},

		// 括号与分隔符
		{TokenLParen, regexp.MustCompile(`^\(`)},
		{TokenRParen, regexp.MustCompile(`^\)`)},
		{TokenLBrack, regexp.MustCompile(`^\[`)},
		{TokenRBrack, regexp.MustCompile(`^\]`)},
		{TokenLBrace, regexp.MustCompile(`^\{`)},
		{TokenRBrace, regexp.MustCompile(`^\}`)},
		{TokenDot, regexp.MustCompile(`^\.`)},
		{TokenComma, regexp.MustCompile(`^,`)},
		{TokenColon, regexp.MustCompile(`^:`)},

		// 比较运算符（长的在前）
		{TokenLE, regexp.MustCompile(`^<=`)},
		{TokenGE, regexp.MustCompile(`^>=`)},
		{TokenEQ, regexp.MustCompile(`^==`)},
		{TokenNE, regexp.MustCompile(`^!=`)},
		{TokenLT, regexp.MustCompile(`^<`)},
		{TokenGT, regexp.MustCompile(`^>`)},

		// 赋值
		{TokenAssign, regexp.MustCompile(`^=`)},

		// 字面量（字符串内支持 \", \\, \n, \t, \r）
		{TokenString, regexp.MustCompile(`^"((?:[^"\\]|\\.)*)"`)},
		{TokenNumber, regexp.MustCompile(`^\d+(\.\d+)?`)},

		// 标识符（变量名、未来的循环名等）
		{TokenIdentifier, regexp.MustCompile(`^[_A-Za-z][_A-Za-z0-9]*`)},

		// 算术运算符
		{TokenPlus, regexp.MustCompile(`^\+`)},
		{TokenMinus, regexp.MustCompile(`^-`)},
		{TokenMultiply, regexp.MustCompile(`^\*`)},
		{TokenDivide, regexp.MustCompile(`^/`)},

		{TokenError, regexp.MustCompile(`^.`)},
	}

	normalized := strings.ReplaceAll(code, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	indentStack := []int{0}

	for lineIndex, rawLine := range lines {
		line := rawLine
		lineNum := lineIndex + 1

		indentWidth, contentStart := measureIndent(line)
		content := line[contentStart:]

		trimmed := strings.TrimSpace(content)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			tokens = append(tokens, Token{Type: TokenNewline, Value: "\n", Line: lineNum, Column: 1})
			continue
		}

		// 缩进变化（只在非空行/非纯注释行生效）
		top := indentStack[len(indentStack)-1]
		switch {
		case indentWidth > top:
			indentStack = append(indentStack, indentWidth)
			tokens = append(tokens, Token{Type: TokenIndent, Line: lineNum, Column: 1})
		case indentWidth < top:
			for indentWidth < top {
				indentStack = indentStack[:len(indentStack)-1]
				tokens = append(tokens, Token{Type: TokenDedent, Line: lineNum, Column: 1})
				top = indentStack[len(indentStack)-1]
			}
			if indentWidth != top {
				panic(fmt.Sprintf("第%d行: 缩进错误，无法匹配到已有缩进级别（当前=%d）", lineNum, indentWidth))
			}
		}

		// 扫描本行 token
		pos := 0
		for pos < len(content) {
			if content[pos] == '#' {
				break
			}

			col := contentStart + pos + 1
			var matched bool
			for _, tp := range tokenPatterns {
				match := tp.Pattern.FindStringSubmatch(content[pos:])
				if match != nil {
					matched = true
					if tp.Type != TokenSkip {
						token := Token{Type: tp.Type, Line: lineNum, Column: col}
						switch tp.Type {
						case TokenString:
							unescaped, err := unescapeString(match[1])
							if err != nil {
								panic(fmt.Sprintf("第%d行第%d列: %v", lineNum, col, err))
							}
							token.Value = unescaped
						default:
							token.Value = match[0]
						}
						tokens = append(tokens, token)
					}
					pos += len(match[0])
					break
				}
			}

			if !matched {
				panic(fmt.Sprintf("第%d行第%d列: 无效字符: %s", lineNum, col, string(content[pos])))
			}
		}

		tokens = append(tokens, Token{Type: TokenNewline, Value: "\n", Line: lineNum, Column: len(line) + 1})
	}

	// 文件结束，补齐 dedent
	lastLine := len(lines)
	if lastLine == 0 {
		lastLine = 1
	}
	for len(indentStack) > 1 {
		indentStack = indentStack[:len(indentStack)-1]
		tokens = append(tokens, Token{Type: TokenDedent, Line: lastLine, Column: 1})
	}

	tokens = append(tokens, Token{Type: TokenEOF, Line: lastLine, Column: 1})
	return tokens
}

// unescapeString 将字符串字面量中的转义序列转为实际字符：\", \\, \n, \t, \r
func unescapeString(s string) (string, error) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", fmt.Errorf("字符串转义序列在行尾不完整")
		}
		switch s[i] {
		case '"':
			out.WriteByte('"')
		case '\\':
			out.WriteByte('\\')
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		default:
			return "", fmt.Errorf("不支持的转义序列: \\%c", s[i])
		}
	}
	return out.String(), nil
}

func measureIndent(line string) (indentWidth int, contentStart int) {
	width := 0
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ':
			width++
			i++
		case '\t':
			// 约定：tab 按 4 空格展开
			width += 4
			i++
		default:
			return width, i
		}
	}
	return width, i
}
