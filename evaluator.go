package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ValueKind 表示运行时值的类型
type ValueKind int

const (
	ValueNumber ValueKind = iota
	ValueString
	ValueBool
	ValueList
	ValueDict
	ValueFunc
	ValueNone
)

// Value 是 Moly 语言运行时的统一值表示
type Value struct {
	Kind ValueKind
	Num  float64
	Str  string
	Bool bool
	List []Value            // 列表，仅当 Kind==ValueList 时有效
	Dict map[string]Value   // 字典（哈希表），仅当 Kind==ValueDict 时有效；键为 dictKeyString(Value)
	Func *FuncData          // 用户函数，仅当 Kind==ValueFunc 时有效
}

// ParamItem 单个参数，可选默认值
type ParamItem struct {
	Name    string
	Default *Value // nil 表示必选
}

// FuncData 存储用户定义的函数：参数（含默认值）、函数体 token、定义时的闭包环境
type FuncData struct {
	Params []ParamItem
	Body   []Token
	Env    map[string]Value
}

func NumberValue(n float64) Value {
	return Value{Kind: ValueNumber, Num: n}
}

func StringValue(s string) Value {
	return Value{Kind: ValueString, Str: s}
}

func BoolValue(b bool) Value {
	return Value{Kind: ValueBool, Bool: b}
}

func ListValue(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{Kind: ValueList, List: items}
}

func DictValue(m map[string]Value) Value {
	if m == nil {
		m = make(map[string]Value)
	}
	return Value{Kind: ValueDict, Dict: m}
}

func FuncValue(params []ParamItem, body []Token, env map[string]Value) Value {
	return Value{Kind: ValueFunc, Func: &FuncData{Params: params, Body: body, Env: env}}
}

func NoneValue() Value {
	return Value{Kind: ValueNone}
}

// dictKeyString 将 Value 编码为字典键（仅支持 number/string/bool，用于哈希表）
func dictKeyString(v Value) string {
	switch v.Kind {
	case ValueNumber:
		return "n:" + strconv.FormatFloat(v.Num, 'g', -1, 64)
	case ValueString:
		return "s:" + v.Str
	case ValueBool:
		if v.Bool {
			return "b:true"
		}
		return "b:false"
	default:
		return ""
	}
}

// dictKeyDisplay 将内部键字符串转为可读显示（用于 put/formatValue）
func dictKeyDisplay(k string) string {
	if len(k) >= 2 && k[0] == 'n' && k[1] == ':' {
		return k[2:]
	}
	if len(k) >= 2 && k[0] == 's' && k[1] == ':' {
		return `"` + escapeForDisplay(k[2:]) + `"`
	}
	if len(k) >= 2 && k[0] == 'b' && k[1] == ':' {
		return k[2:]
	}
	return k
}

func escapeForDisplay(s string) string {
	out := ""
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			out += `\`
		case '"':
			out += `\"`
		default:
			out += string(s[i])
		}
	}
	return out
}

// Evaluator 负责基于 Token 序列进行表达式求值与语句执行。
// 当前阶段能力：
//   - 变量与赋值：name = 表达式
//   - 数字/字符串/布尔值
//   - 四则运算（仅同为数字时）
//   - 比较运算（==/!= 支持同类型比较，大小比较仅数字）
//   - put(表达式) 与 abayo
type Evaluator struct {
	tokens       []Token
	pos          int
	env          map[string]Value
	loopStack    *[]string
	breakTo      *string
	returnResult *Value // 函数体内 return 时写入，供调用方读取；nil 表示非函数体
}

func NewEvaluator(tokens []Token) *Evaluator {
	loopStack := []string{}
	breakTo := ""
	return &Evaluator{
		tokens:       tokens,
		pos:          0,
		env:          make(map[string]Value),
		loopStack:    &loopStack,
		breakTo:      &breakTo,
		returnResult: nil,
	}
}

func NewChildEvaluator(tokens []Token, parent *Evaluator) *Evaluator {
	// child 与 parent 共享 env、循环栈与 break 目标
	return &Evaluator{
		tokens:       tokens,
		pos:          0,
		env:          parent.env,
		loopStack:    parent.loopStack,
		breakTo:      parent.breakTo,
		returnResult: nil,
	}
}

// NewFuncBodyEvaluator 用于执行用户函数体：独立 env、可写 returnResult
func NewFuncBodyEvaluator(tokens []Token, env map[string]Value, returnResult *Value, parent *Evaluator) *Evaluator {
	return &Evaluator{
		tokens:       tokens,
		pos:          0,
		env:          env,
		loopStack:    parent.loopStack,
		breakTo:      parent.breakTo,
		returnResult: returnResult,
	}
}

func (e *Evaluator) currentToken() *Token {
	if e.pos < len(e.tokens) {
		return &e.tokens[e.pos]
	}
	return &Token{Type: TokenEOF}
}

// fail 带当前 token 行号/列号报错并 panic
func (e *Evaluator) fail(format string, args ...interface{}) {
	t := e.currentToken()
	msg := fmt.Sprintf(format, args...)
	if t.Line == 0 {
		panic(msg)
	}
	if t.Column > 0 {
		panic(fmt.Sprintf("第%d行第%d列: %s", t.Line, t.Column, msg))
	}
	panic(fmt.Sprintf("第%d行: %s", t.Line, msg))
}

func (e *Evaluator) consume(expectedType TokenType) *Token {
	for e.currentToken().Type == TokenError {
		e.pos++
	}
	token := e.currentToken()
	if token == nil || token.Type != expectedType {
		e.fail("期望 %s，实际得到 %v (值：%s)", expectedType, token.Type, token.Value)
	}
	e.pos++
	return token
}

// peek 返回当前之后的第 n 个 token（0 表示当前，1 表示下一个）
func (e *Evaluator) peek(offset int) *Token {
	index := e.pos + offset
	if index >= 0 && index < len(e.tokens) {
		return &e.tokens[index]
	}
	return &Token{Type: TokenEOF}
}

// parseExpression 解析完整表达式（含逻辑 and/or、比较、算术）
func (e *Evaluator) parseExpression() Value {
	return e.parseLogicOr()
}

// parseLogicOr 解析 or（优先级最低）
func (e *Evaluator) parseLogicOr() Value {
	left := e.parseLogicAnd()
	for e.currentToken().Type == TokenOr {
		e.consume(TokenOr)
		right := e.parseLogicAnd()
		left = logicOr(left, right, e)
	}
	return left
}

// parseLogicAnd 解析 and
func (e *Evaluator) parseLogicAnd() Value {
	left := e.parseEquality()
	for e.currentToken().Type == TokenAnd {
		e.consume(TokenAnd)
		right := e.parseEquality()
		left = logicAnd(left, right, e)
	}
	return left
}

// parseEquality 解析 ==、!=、in、not in
func (e *Evaluator) parseEquality() Value {
	left := e.parseRelational()
	for {
		token := e.currentToken()
		switch token.Type {
		case TokenEQ:
			e.consume(TokenEQ)
			right := e.parseRelational()
			return BoolValue(equalValue(left, right, e))
		case TokenNE:
			e.consume(TokenNE)
			right := e.parseRelational()
			return BoolValue(!equalValue(left, right, e))
		case TokenIn:
			e.consume(TokenIn)
			right := e.parseRelational()
			return BoolValue(valueIn(left, right, e))
		case TokenNotIn:
			e.consume(TokenNotIn)
			right := e.parseRelational()
			return BoolValue(!valueIn(left, right, e))
		default:
			return left
		}
	}
}

// parseRelational 解析 < > <= >=
func (e *Evaluator) parseRelational() Value {
	left := e.parseAdditive()
	for {
		token := e.currentToken()
		switch token.Type {
		case TokenLT, TokenGT, TokenLE, TokenGE:
			op := token.Type
			e.consume(token.Type)
			right := e.parseAdditive()
			return BoolValue(compareNumber(op, left, right, e))
		default:
			return left
		}
	}
}

// parseAdditive 解析 + 和 -
func (e *Evaluator) parseAdditive() Value {
	value := e.parseTerm()
	for {
		token := e.currentToken()
		switch token.Type {
		case TokenPlus:
			e.consume(TokenPlus)
			right := e.parseTerm()
			value = addValue(value, right, e)
		case TokenMinus:
			e.consume(TokenMinus)
			right := e.parseTerm()
			value = subValue(value, right, e)
		default:
			return value
		}
	}
}

// parseTerm 解析乘除项
func (e *Evaluator) parseTerm() Value {
	value := e.parseFactor()
	for {
		token := e.currentToken()
		switch token.Type {
		case TokenMultiply:
			e.consume(TokenMultiply)
			right := e.parseFactor()
			value = mulValue(value, right, e)
		case TokenDivide:
			e.consume(TokenDivide)
			right := e.parseFactor()
			value = divValue(value, right, e)
		default:
			return value
		}
	}
}

// parseFactor 解析一元 +/- 及基础因子
func (e *Evaluator) parseFactor() Value {
	token := e.currentToken()
	switch token.Type {
	case TokenPlus:
		e.consume(TokenPlus)
		return e.parseFactor()
	case TokenMinus:
		e.consume(TokenMinus)
		v := e.parseFactor()
		if v.Kind != ValueNumber {
			e.fail("一元负号只支持数字")
		}
		return NumberValue(-v.Num)
	default:
		return e.parsePrimary()
	}
}

// parsePrimary 解析原子表达式：数字、字符串、变量、函数调用、列表字面量、括号表达式；支持后接 [] 与 .method
func (e *Evaluator) parsePrimary() Value {
	var v Value
	token := e.currentToken()
	switch token.Type {
	case TokenNumber:
		numToken := e.consume(TokenNumber)
		num, err := strconv.ParseFloat(numToken.Value, 64)
		if err != nil {
			e.fail("无效数字: %s", numToken.Value)
		}
		v = NumberValue(num)
	case TokenString:
		strToken := e.consume(TokenString)
		v = StringValue(strToken.Value)
	case TokenTrue:
		e.consume(TokenTrue)
		return e.parsePostfixChain(BoolValue(true))
	case TokenFalse:
		e.consume(TokenFalse)
		return e.parsePostfixChain(BoolValue(false))
	case TokenNone:
		e.consume(TokenNone)
		return e.parsePostfixChain(NoneValue())
	case TokenIdentifier:
		if e.peek(1).Type == TokenLParen {
			v = e.parseCall()
		} else {
			name := e.consume(TokenIdentifier).Value
			var ok bool
			v, ok = e.env[name]
			if !ok {
				e.fail("变量未定义: %s", name)
			}
			v = e.parsePostfixChainWithName(v, name)
			return v
		}
	case TokenLBrack:
		v = e.parseListLiteral()
	case TokenLBrace:
		v = e.parseDictLiteral()
	case TokenLParen:
		e.consume(TokenLParen)
		v = e.parseExpression()
		e.consume(TokenRParen)
	default:
		e.fail("期望数字/字符串/变量/列表/字典/括号，实际得到 %v", token.Type)
		return Value{}
	}
	return e.parsePostfixChain(v) // 无变量名，不写回
}

// parseDictLiteral 解析 {} 或 { key : value , ... }
func (e *Evaluator) parseDictLiteral() Value {
	e.consume(TokenLBrace)
	m := make(map[string]Value)
	for e.currentToken().Type != TokenRBrace {
		key := e.parseExpression()
		e.consume(TokenColon)
		val := e.parseExpression()
		k := dictKeyString(key)
		if k == "" {
			e.fail("字典键仅支持数字、字符串、布尔")
		}
		m[k] = val
		if e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
		}
	}
	e.consume(TokenRBrace)
	return DictValue(m)
}

// parsePostfixChainWithName 同 parsePostfixChain，但 .add/.del 会写回 env[name]
func (e *Evaluator) parsePostfixChainWithName(v Value, name string) Value {
	for {
		if e.peek(0).Type == TokenDot {
			e.consume(TokenDot)
			methodTok := e.currentToken()
			if methodTok.Type != TokenIdentifier {
				e.fail("期望方法名，实际得到 %v", methodTok.Type)
			}
			method := e.consume(TokenIdentifier).Value
			e.consume(TokenLParen)
			var args []Value
			for e.currentToken().Type != TokenRParen {
				args = append(args, e.parseExpression())
				if e.currentToken().Type == TokenComma {
					e.consume(TokenComma)
				}
			}
			e.consume(TokenRParen)
			if v.Kind == ValueDict {
				v = e.callDictMethod(v, method, args)
			} else {
				v = e.callListMethod(v, method, args)
			}
			if name != "" && (method == "add" || method == "del") {
				e.env[name] = v
			}
			continue
		}
		if e.peek(0).Type == TokenLBrack {
			v = e.parseSubscriptOrSlice(v)
			continue
		}
		break
	}
	return v
}

func (e *Evaluator) parseSubscriptOrSlice(v Value) Value {
	if v.Kind == ValueDict {
		e.consume(TokenLBrack)
		key := e.parseExpression()
		e.consume(TokenRBrack)
		k := dictKeyString(key)
		if k == "" {
			e.fail("字典键仅支持数字、字符串、布尔")
		}
		val, ok := v.Dict[k]
		if !ok {
			e.fail("字典中不存在键")
		}
		return val
	}
	if v.Kind != ValueList {
		e.fail("只有列表或字典支持下标")
	}
	e.consume(TokenLBrack)
	if e.currentToken().Type == TokenRBrack {
		e.fail("下标或切片不能为空 []")
	}
	if e.currentToken().Type == TokenColon {
		e.consume(TokenColon)
		start := 0
		endIdx := len(v.List)
		if e.currentToken().Type != TokenRBrack {
			end := e.parseExpression()
			if end.Kind == ValueNumber {
				endIdx = listResolveIndex(len(v.List), int(end.Num))
			}
		}
		e.consume(TokenRBrack)
		return listSlice(v, start, endIdx, e)
	}
	first := e.parseExpression()
	if e.currentToken().Type == TokenColon {
		start := listIndexFromValue(first, len(v.List), e)
		e.consume(TokenColon)
		endIdx := len(v.List)
		if e.currentToken().Type != TokenRBrack {
			end := e.parseExpression()
			if end.Kind == ValueNumber {
				endIdx = listResolveIndex(len(v.List), int(end.Num))
			}
		}
		e.consume(TokenRBrack)
		return listSlice(v, start, endIdx, e)
	}
	e.consume(TokenRBrack)
	idx := listIndexFromValue(first, len(v.List), e)
	return v.List[idx]
}

// parseListLiteral 解析 [ expr? , expr? , ... ]
func (e *Evaluator) parseListLiteral() Value {
	e.consume(TokenLBrack)
	var list []Value
	for e.currentToken().Type != TokenRBrack {
		list = append(list, e.parseExpression())
		if e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
		}
	}
	e.consume(TokenRBrack)
	return ListValue(list)
}

// parsePostfixChain 解析 .method(args) 与 [index] / [start:end]，返回最终值
func (e *Evaluator) parsePostfixChain(v Value) Value {
	for {
		if e.peek(0).Type == TokenDot {
			e.consume(TokenDot)
			methodTok := e.currentToken()
			if methodTok.Type != TokenIdentifier {
				e.fail("期望方法名，实际得到 %v", methodTok.Type)
			}
			method := e.consume(TokenIdentifier).Value
			e.consume(TokenLParen)
			var args []Value
			for e.currentToken().Type != TokenRParen {
				args = append(args, e.parseExpression())
				if e.currentToken().Type == TokenComma {
					e.consume(TokenComma)
				}
			}
			e.consume(TokenRParen)
			if v.Kind == ValueDict {
				v = e.callDictMethod(v, method, args)
			} else {
				v = e.callListMethod(v, method, args)
			}
			continue
		}
		if e.peek(0).Type == TokenLBrack {
			v = e.parseSubscriptOrSlice(v)
			continue
		}
		break
	}
	return v
}

func (e *Evaluator) callDictMethod(dictVal Value, method string, args []Value) Value {
	if dictVal.Kind != ValueDict {
		e.fail("只有字典支持 .%s 方法", method)
	}
	// 复制 map 以便写回时不影响原引用
	m := make(map[string]Value)
	for k, v := range dictVal.Dict {
		m[k] = v
	}
	switch method {
	case "add":
		if len(args) != 2 {
			e.fail(".add(key, value) 需要两个参数")
		}
		k := dictKeyString(args[0])
		if k == "" {
			e.fail("字典键仅支持数字、字符串、布尔")
		}
		m[k] = args[1]
		return DictValue(m)
	case "del":
		if len(args) != 1 {
			e.fail(".del(key) 需要恰好一个参数")
		}
		k := dictKeyString(args[0])
		if k == "" {
			e.fail("字典键仅支持数字、字符串、布尔")
		}
		delete(m, k)
		return DictValue(m)
	default:
		e.fail("字典不支持方法 .%s", method)
	}
	return Value{}
}

func (e *Evaluator) callListMethod(listVal Value, method string, args []Value) Value {
	if listVal.Kind != ValueList {
		e.fail("只有列表支持 .%s 方法", method)
	}
	list := listVal.List
	switch method {
	case "add":
		if len(args) < 1 || len(args) > 2 {
			e.fail(".add(a) 或 .add(a, b)：a 为元素，b 为位置（可省略，默认末尾）")
		}
		elem := args[0]
		pos := len(list)
		if len(args) == 2 {
			if args[1].Kind != ValueNumber {
				e.fail(".add 的第二个参数必须为数字（位置）")
			}
			pos = listResolveIndex(len(list), int(args[1].Num))
		}
		// 在 pos 处插入 elem
		list = append(list, Value{})
		copy(list[pos+1:], list[pos:])
		list[pos] = elem
		return ListValue(list)
	case "find":
		if len(args) != 1 {
			e.fail(".find(a) 需要恰好一个参数")
		}
		for i, item := range list {
			if valueEqual(item, args[0]) {
				return NumberValue(float64(i))
			}
		}
		e.fail(".find 未找到元素")
	case "del":
		if len(args) != 1 {
			e.fail(".del(a) 需要恰好一个参数，a 为要删除的位置")
		}
		if args[0].Kind != ValueNumber {
			e.fail(".del 的参数必须为数字（位置）")
		}
		idx := listResolveIndex(len(list), int(args[0].Num))
		list = append(list[:idx], list[idx+1:]...)
		return ListValue(list)
	default:
		e.fail("列表不支持方法 .%s", method)
	}
	return Value{}
}

func valueEqual(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValueNumber:
		return a.Num == b.Num
	case ValueString:
		return a.Str == b.Str
	case ValueBool:
		return a.Bool == b.Bool
	case ValueList:
		if len(a.List) != len(b.List) {
			return false
		}
		for i := range a.List {
			if !valueEqual(a.List[i], b.List[i]) {
				return false
			}
		}
		return true
	case ValueDict:
		if len(a.Dict) != len(b.Dict) {
			return false
		}
		for k, av := range a.Dict {
			bv, ok := b.Dict[k]
			if !ok || !valueEqual(av, bv) {
				return false
			}
		}
		return true
	case ValueNone:
		return true
	case ValueFunc:
		return a.Func == b.Func
	default:
		return false
	}
}

func listResolveIndex(length, index int) int {
	if index < 0 {
		index += length
	}
	if index < 0 {
		index = 0
	}
	if index > length {
		index = length
	}
	return index
}

func listIndexFromValue(v Value, length int, e *Evaluator) int {
	if v.Kind != ValueNumber {
		e.fail("下标必须为数字")
	}
	idx := int(v.Num)
	return listResolveIndex(length, idx)
}

func listSlice(listVal Value, start, end int, e *Evaluator) Value {
	if listVal.Kind != ValueList {
		e.fail("只有列表支持切片")
	}
	list := listVal.List
	if start < 0 {
		start = 0
	}
	if end > len(list) {
		end = len(list)
	}
	if start >= end {
		return ListValue(nil)
	}
	out := make([]Value, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, list[i])
	}
	return ListValue(out)
}

func (e *Evaluator) parsePostfixChainForAssign() (name string, indexValue *Value, listVal *Value, dictVal *Value, dictKey *Value) {
	tok := e.currentToken()
	if tok.Type != TokenIdentifier {
		return "", nil, nil, nil, nil
	}
	name = e.consume(TokenIdentifier).Value
	if e.currentToken().Type != TokenLBrack {
		return name, nil, nil, nil, nil
	}
	v, ok := e.env[name]
	if !ok {
		e.fail("变量未定义: %s", name)
	}
	e.consume(TokenLBrack)
	first := e.parseExpression()
	if e.currentToken().Type == TokenColon {
		// 切片 [start:end] 不能作为赋值左端，让调用方按表达式解析
		return "", nil, nil, nil, nil
	}
	e.consume(TokenRBrack)
	if v.Kind == ValueDict {
		return name, nil, nil, &v, &first
	}
	if v.Kind == ValueList {
		return name, &first, &v, nil, nil
	}
	e.fail("只有列表或字典支持下标赋值")
	return "", nil, nil, nil, nil
}

// callUserFunc 调用用户函数：用闭包 env + 参数绑定建子求值器，执行函数体，返回 returnResult
func (e *Evaluator) callUserFunc(fd *FuncData, args []Value) Value {
	if len(args) > len(fd.Params) {
		e.fail("函数最多 %d 个参数，实际传入 %d 个", len(fd.Params), len(args))
	}
	// 子环境 = 闭包副本 + 参数绑定（缺的用默认值）
	childEnv := make(map[string]Value)
	for k, v := range fd.Env {
		childEnv[k] = v
	}
	for i, p := range fd.Params {
		if i < len(args) {
			childEnv[p.Name] = args[i]
		} else if p.Default != nil {
			childEnv[p.Name] = *p.Default
		} else {
			e.fail("缺少参数: %s", p.Name)
		}
	}
	ret := NoneValue()
	bodyTokens := append([]Token{}, fd.Body...)
	bodyTokens = append(bodyTokens, Token{Type: TokenEOF})
	child := NewFuncBodyEvaluator(bodyTokens, childEnv, &ret, e)
	child.Run()
	return ret
}

// parseCall 解析函数调用：用户函数 f(a,b) 或内置 int(expr)/str(expr)/...
func (e *Evaluator) parseCall() Value {
	name := e.consume(TokenIdentifier).Value
	e.consume(TokenLParen)
	var args []Value
	for e.currentToken().Type != TokenRParen {
		args = append(args, e.parseExpression())
		if e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
		}
	}
	e.consume(TokenRParen)

	// 用户函数
	if fn, ok := e.env[name]; ok && fn.Kind == ValueFunc {
		return e.callUserFunc(fn.Func, args)
	}

	// get()：0 或 1 个参数（提示字符串），同 Python input()
	if name == "get" {
		if len(args) > 1 {
			e.fail("get() 最多一个参数（提示字符串）")
		}
		if len(args) == 1 && args[0].Kind == ValueString {
			fmt.Print(args[0].Str)
		}
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			return StringValue("")
		}
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		return StringValue(line)
	}

	// 内置函数（单参数）
	if len(args) != 1 {
		e.fail("内置函数 %s 需要恰好一个参数", name)
	}
	arg := args[0]
	switch name {
	case "int":
		switch arg.Kind {
		case ValueNumber:
			return NumberValue(float64(int(arg.Num)))
		case ValueString:
			n, err := strconv.ParseFloat(arg.Str, 64)
			if err != nil {
				e.fail("无法将字符串转换为数字: %s", arg.Str)
			}
			return NumberValue(float64(int(n)))
		default:
			e.fail("int() 仅支持数字或可解析为数字的字符串")
		}
	case "str":
		switch arg.Kind {
		case ValueString:
			return arg
		case ValueNumber:
			if arg.Num == float64(int(arg.Num)) {
				return StringValue(fmt.Sprintf("%d", int(arg.Num)))
			}
			return StringValue(fmt.Sprintf("%g", arg.Num))
		case ValueBool:
			if arg.Bool {
				return StringValue("true")
			}
			return StringValue("false")
		case ValueList:
			return StringValue(formatValue(arg))
		case ValueDict:
			return StringValue(formatValue(arg))
		case ValueFunc:
			return StringValue("<function>")
		case ValueNone:
			return StringValue("none")
		default:
			e.fail("str() 不支持该类型")
		}
	case "float":
		switch arg.Kind {
		case ValueNumber:
			return NumberValue(arg.Num)
		case ValueString:
			n, err := strconv.ParseFloat(arg.Str, 64)
			if err != nil {
				e.fail("无法将字符串转换为浮点数: %s", arg.Str)
			}
			return NumberValue(n)
		case ValueBool:
			if arg.Bool {
				return NumberValue(1)
			}
			return NumberValue(0)
		default:
			e.fail("float() 仅支持数字、可解析为数字的字符串或布尔")
		}
	case "type":
		switch arg.Kind {
		case ValueNumber:
			return StringValue("number")
		case ValueString:
			return StringValue("string")
		case ValueBool:
			return StringValue("bool")
		case ValueList:
			return StringValue("list")
		case ValueDict:
			return StringValue("dict")
		case ValueFunc:
			return StringValue("function")
		case ValueNone:
			return StringValue("none")
		default:
			return StringValue("unknown")
		}
	case "len":
		switch arg.Kind {
		case ValueString:
			return NumberValue(float64(utf8.RuneCountInString(arg.Str)))
		case ValueList:
			return NumberValue(float64(len(arg.List)))
		case ValueDict:
			return NumberValue(float64(len(arg.Dict)))
		default:
			e.fail("len() 仅支持字符串、列表或字典")
		}
	default:
		e.fail("未知函数: %s", name)
	}
	return Value{}
}

// checkLoopNames 预扫描所有 for 的循环名：禁止重复、禁止与关键字相同
func checkLoopNames(tokens []Token) {
	seen := make(map[string]int)
	keywordTypes := []TokenType{TokenPut, TokenAbayo, TokenFor, TokenBreak, TokenIf, TokenElif, TokenElse, TokenAnd, TokenOr, TokenIn, TokenNotIn, TokenTrue, TokenFalse, TokenDef, TokenReturn, TokenNone, TokenTry, TokenExcept}
	for i := 0; i < len(tokens); i++ {
		if tokens[i].Type != TokenFor {
			continue
		}
		i++
		if i >= len(tokens) {
			continue
		}
		next := tokens[i]
		if next.Type != TokenIdentifier {
			for _, kt := range keywordTypes {
				if next.Type == kt {
					panic(fmt.Sprintf("第%d行: 循环名不能与关键字相同: %s", next.Line, next.Value))
				}
			}
			continue
		}
		name := next.Value
		line := next.Line
		if Keywords[name] {
			panic(fmt.Sprintf("第%d行: 循环名不能与关键字相同: %s", line, name))
		}
		if prev, ok := seen[name]; ok {
			panic(fmt.Sprintf("第%d行: 循环名重复定义: %s（首次出现在第%d行）", line, name, prev))
		}
		seen[name] = line
	}
}

// isAssignStatement 判断当前位置是否为赋值语句：id = 或 id , id , ... =
func (e *Evaluator) isAssignStatement() bool {
	if e.currentToken().Type != TokenIdentifier {
		return false
	}
	i := 1
	for {
		t := e.peek(i)
		if t.Type == TokenAssign {
			return true
		}
		if t.Type == TokenComma && e.peek(i+1).Type == TokenIdentifier {
			i += 2
			continue
		}
		return false
	}
}

// Run 负责解释执行顶层语句流（调用方应在 Run 前对完整源码调用 checkLoopNames）
func (e *Evaluator) Run() {
	for e.currentToken().Type != TokenEOF {
		token := e.currentToken()
		switch token.Type {
		case TokenNewline:
			e.consume(TokenNewline)
		case TokenIndent, TokenDedent:
			e.fail("意外的缩进/反缩进：请检查代码块结构")
		case TokenDef:
			e.executeDef()
		case TokenPut:
			e.executePut()
		case TokenAbayo:
			e.executeAbayo()
		case TokenIf:
			e.executeIf()
		case TokenElif:
			e.fail("elif 必须紧跟在 if 或 elif 之后")
		case TokenFor:
			e.executeFor()
		case TokenBreak:
			e.executeBreak()
		case TokenReturn:
			e.executeReturn()
			return
		case TokenTry:
			e.executeTry()
		case TokenIdentifier:
			// 赋值 name = expr、多值解包 a,b = expr、或 li[i] = expr；否则为表达式语句
			if e.isAssignStatement() {
				e.executeAssign()
			} else if e.peek(1).Type == TokenLBrack {
				save := e.pos
				name, idxVal, listVal, dictVal, dictKey := e.parsePostfixChainForAssign()
				if e.currentToken().Type == TokenAssign {
					if idxVal != nil && listVal != nil {
						e.executeListIndexAssign(name, *idxVal, *listVal)
					} else if dictVal != nil && dictKey != nil {
						e.executeDictIndexAssign(name, *dictKey, *dictVal)
					} else {
						e.pos = save
						_ = e.parseExpression()
					}
				} else {
					e.pos = save
					_ = e.parseExpression()
				}
			} else {
				_ = e.parseExpression()
			}
		default:
			e.pos++
		}
	}
}

func (e *Evaluator) executeIf() {
	e.consume(TokenIf)

	condTokens := e.collectUntilColon()
	e.consume(TokenColon)
	if e.currentToken().Type != TokenNewline {
		e.fail("if 语句 ':' 后必须换行")
	}
	e.consume(TokenNewline)
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenIndent {
		e.fail("if 语句体必须缩进")
	}
	e.consume(TokenIndent)

	thenStart := e.pos
	thenEnd := e.findMatchingDedent(thenStart)
	thenTokens := append([]Token{}, e.tokens[thenStart:thenEnd]...)
	e.pos = thenEnd
	e.consume(TokenDedent)

	cond := evalExpressionTokens(condTokens, e.env, e)
	if cond.Kind != ValueBool {
		e.fail("if 条件表达式必须返回布尔值")
	}

	if cond.Bool {
		childTokens := append(thenTokens, Token{Type: TokenEOF})
		child := NewChildEvaluator(childTokens, e)
		child.Run()
		e.skipElifElseChain()
		return
	}

	// 条件为 false：依次尝试 elif 或 else
	for {
		for e.currentToken().Type == TokenNewline {
			e.consume(TokenNewline)
		}
		switch e.currentToken().Type {
		case TokenElif:
			e.consume(TokenElif)
			elifCond := e.collectUntilColon()
			e.consume(TokenColon)
			if e.currentToken().Type != TokenNewline {
				e.fail("elif 语句 ':' 后必须换行")
			}
			e.consume(TokenNewline)
			for e.currentToken().Type == TokenNewline {
				e.consume(TokenNewline)
			}
			if e.currentToken().Type != TokenIndent {
				e.fail("elif 语句体必须缩进")
			}
			e.consume(TokenIndent)
			elifStart := e.pos
			elifEnd := e.findMatchingDedent(elifStart)
			elifTokens := append([]Token{}, e.tokens[elifStart:elifEnd]...)
			e.pos = elifEnd
			e.consume(TokenDedent)

			c := evalExpressionTokens(elifCond, e.env, e)
			if c.Kind != ValueBool {
				e.fail("elif 条件表达式必须返回布尔值")
			}
			if c.Bool {
				childTokens := append(elifTokens, Token{Type: TokenEOF})
				child := NewChildEvaluator(childTokens, e)
				child.Run()
				e.skipElifElseChain()
				return
			}
			continue
		case TokenElse:
			e.consume(TokenElse)
			e.consume(TokenColon)
			if e.currentToken().Type != TokenNewline {
				e.fail("else 语句 ':' 后必须换行")
			}
			e.consume(TokenNewline)
			for e.currentToken().Type == TokenNewline {
				e.consume(TokenNewline)
			}
			if e.currentToken().Type != TokenIndent {
				e.fail("else 语句体必须缩进")
			}
			e.consume(TokenIndent)
			elseStart := e.pos
			elseEnd := e.findMatchingDedent(elseStart)
			elseTokens := append([]Token{}, e.tokens[elseStart:elseEnd]...)
			e.pos = elseEnd
			e.consume(TokenDedent)
			childTokens := append(elseTokens, Token{Type: TokenEOF})
			child := NewChildEvaluator(childTokens, e)
			child.Run()
			return
		default:
			return
		}
	}
}

// skipElifElseChain 跳过剩余的 elif 与 else 块（当 if/elif 已命中并执行后调用）
func (e *Evaluator) skipElifElseChain() {
	for {
		for e.currentToken().Type == TokenNewline {
			e.consume(TokenNewline)
		}
		switch e.currentToken().Type {
		case TokenElif:
			e.consume(TokenElif)
			e.collectUntilColon()
			e.consume(TokenColon)
			for e.currentToken().Type == TokenNewline {
				e.consume(TokenNewline)
			}
			if e.currentToken().Type == TokenIndent {
				e.consume(TokenIndent)
				end := e.findMatchingDedent(e.pos)
				e.pos = end
				e.consume(TokenDedent)
			}
		case TokenElse:
			e.consume(TokenElse)
			e.consume(TokenColon)
			for e.currentToken().Type == TokenNewline {
				e.consume(TokenNewline)
			}
			if e.currentToken().Type == TokenIndent {
				e.consume(TokenIndent)
				end := e.findMatchingDedent(e.pos)
				e.pos = end
				e.consume(TokenDedent)
			}
			return
		default:
			return
		}
	}
}

// collectUntilColon 收集从当前位置开始直到遇到 TokenColon（不包含 TokenColon）的 token
// 支持括号嵌套：只有在括号深度为 0 时的 ':' 才视为结束
func (e *Evaluator) collectUntilColon() []Token {
	collected := []Token{}
	depth := 0
	for {
		tok := e.currentToken()
		if tok.Type == TokenEOF {
			e.fail("缺少 ':'")
		}
		if tok.Type == TokenColon && depth == 0 {
			return collected
		}
		if tok.Type == TokenLParen {
			depth++
		} else if tok.Type == TokenRParen {
			if depth > 0 {
				depth--
			}
		}
		collected = append(collected, *tok)
		e.pos++
	}
}

// executeAssign 处理变量赋值：name = 表达式 或 多值解包 a, b = 表达式（表达式须为等长列表）
func (e *Evaluator) executeAssign() {
	var names []string
	names = append(names, e.consume(TokenIdentifier).Value)
	for e.currentToken().Type == TokenComma {
		e.consume(TokenComma)
		if e.currentToken().Type != TokenIdentifier {
			e.fail("多值解包左侧必须均为标识符")
		}
		names = append(names, e.consume(TokenIdentifier).Value)
	}
	e.consume(TokenAssign)
	value := e.parseExpression()
	if len(names) == 1 {
		e.env[names[0]] = value
	} else {
		if value.Kind != ValueList {
			e.fail("多值解包右侧须为列表")
		}
		if len(value.List) != len(names) {
			e.fail("解包列表长度 %d 与左侧变量数 %d 不匹配", len(value.List), len(names))
		}
		for i, n := range names {
			e.env[n] = value.List[i]
		}
	}
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

// executeListIndexAssign 处理 li[i] = 表达式（由 Run 在已解析出 name, indexValue, listVal 后调用）
func (e *Evaluator) executeListIndexAssign(name string, indexValue Value, listVal Value) {
	e.consume(TokenAssign)
	value := e.parseExpression()
	idx := listIndexFromValue(indexValue, len(listVal.List), e)
	if idx < 0 || idx >= len(listVal.List) {
		e.fail("列表下标越界: %d", idx)
	}
	listVal.List[idx] = value
	e.env[name] = listVal
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

// executeDictIndexAssign 处理 dic[key] = 表达式（由 Run 在已解析出 name, dictKey, dictVal 后调用）
func (e *Evaluator) executeDictIndexAssign(name string, keyValue Value, dictVal Value) {
	e.consume(TokenAssign)
	value := e.parseExpression()
	k := dictKeyString(keyValue)
	if k == "" {
		e.fail("字典键仅支持数字、字符串、布尔")
	}
	if dictVal.Dict == nil {
		dictVal.Dict = make(map[string]Value)
	}
	dictVal.Dict[k] = value
	e.env[name] = dictVal
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

// executeDef 解析 def name(a, b, ...): 及缩进体，将函数存入 env
func (e *Evaluator) executeDef() {
	e.consume(TokenDef)
	nameTok := e.currentToken()
	if nameTok.Type != TokenIdentifier {
		e.fail("def 后必须跟函数名")
	}
	name := e.consume(TokenIdentifier).Value
	e.consume(TokenLParen)
	var params []ParamItem
	for e.currentToken().Type != TokenRParen {
		if e.currentToken().Type != TokenIdentifier {
			e.fail("参数必须为标识符")
		}
		pName := e.consume(TokenIdentifier).Value
		var defaultVal *Value
		if e.currentToken().Type == TokenAssign {
			e.consume(TokenAssign)
			v := e.parseExpression()
			defaultVal = &v
		}
		params = append(params, ParamItem{Name: pName, Default: defaultVal})
		if e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
		}
	}
	e.consume(TokenRParen)
	e.consume(TokenColon)
	if e.currentToken().Type != TokenNewline {
		e.fail("def 语句 ':' 后必须换行")
	}
	e.consume(TokenNewline)
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenIndent {
		e.fail("函数体必须缩进")
	}
	e.consume(TokenIndent)
	bodyStart := e.pos
	bodyEnd := e.findMatchingDedent(bodyStart)
	bodyTokens := append([]Token{}, e.tokens[bodyStart:bodyEnd]...)
	e.pos = bodyEnd
	e.consume(TokenDedent)
	// 闭包：复制当前 env（定义时的环境）
	closure := make(map[string]Value)
	for k, v := range e.env {
		closure[k] = v
	}
	e.env[name] = FuncValue(params, bodyTokens, closure)
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

// executeReturn 解析 return expr1, expr2, ... 并写入 e.returnResult，供调用方读取
func (e *Evaluator) executeReturn() {
	if e.returnResult == nil {
		e.fail("return 只能在函数体内使用")
	}
	e.consume(TokenReturn)
	var values []Value
	if e.currentToken().Type != TokenNewline && e.currentToken().Type != TokenDedent && e.currentToken().Type != TokenEOF {
		values = append(values, e.parseExpression())
		for e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
			values = append(values, e.parseExpression())
		}
	}
	if len(values) == 0 {
		*e.returnResult = NoneValue()
	} else if len(values) == 1 {
		*e.returnResult = values[0]
	} else {
		*e.returnResult = ListValue(values)
	}
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

// executeTry 解析 try: 体 except [变量]: 体，执行 try 体时若 panic 则执行 except 体并可选绑定错误信息
func (e *Evaluator) executeTry() {
	e.consume(TokenTry)
	e.consume(TokenColon)
	if e.currentToken().Type != TokenNewline {
		e.fail("try 语句 ':' 后必须换行")
	}
	e.consume(TokenNewline)
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenIndent {
		e.fail("try 体必须缩进")
	}
	e.consume(TokenIndent)
	tryStart := e.pos
	tryEnd := e.findMatchingDedent(tryStart)
	tryTokens := append([]Token{}, e.tokens[tryStart:tryEnd]...)
	e.pos = tryEnd
	e.consume(TokenDedent)
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenExcept {
		e.fail("try 后必须有 except")
	}
	e.consume(TokenExcept)
	var exceptVar string
	if e.currentToken().Type == TokenIdentifier {
		exceptVar = e.consume(TokenIdentifier).Value
	}
	e.consume(TokenColon)
	if e.currentToken().Type != TokenNewline {
		e.fail("except 语句 ':' 后必须换行")
	}
	e.consume(TokenNewline)
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenIndent {
		e.fail("except 体必须缩进")
	}
	e.consume(TokenIndent)
	exceptStart := e.pos
	exceptEnd := e.findMatchingDedent(exceptStart)
	exceptTokens := append([]Token{}, e.tokens[exceptStart:exceptEnd]...)
	e.pos = exceptEnd
	e.consume(TokenDedent)
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	var caught interface{}
	func() {
		defer func() { caught = recover() }()
		childTokens := append(tryTokens, Token{Type: TokenEOF})
		child := NewChildEvaluator(childTokens, e)
		child.Run()
	}()
	if caught != nil {
		errStr := fmt.Sprint(caught)
		if exceptVar != "" {
			e.env[exceptVar] = StringValue(errStr)
		}
		childTokens := append(exceptTokens, Token{Type: TokenEOF})
		child := NewChildEvaluator(childTokens, e)
		child.Run()
	}
}

func (e *Evaluator) executePut() {
	e.consume(TokenPut)
	e.consume(TokenLParen)

	// put 支持多个参数：put(a, b, c)
	args := []Value{}
	if e.currentToken().Type != TokenRParen {
		args = append(args, e.parseExpression())
		for e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
			args = append(args, e.parseExpression())
		}
	}
	e.consume(TokenRParen)
	printArgs(args)
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

func (e *Evaluator) executeAbayo() {
	e.consume(TokenAbayo)
	fmt.Println("(≧▽≦)y")
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

func (e *Evaluator) executeBreak() {
	e.consume(TokenBreak)
	if len(*e.loopStack) == 0 {
		e.fail("break 只能在循环体内使用")
	}
	nameTok := e.currentToken()
	if nameTok.Type != TokenIdentifier {
		e.fail("break 后必须跟循环名")
	}
	name := e.consume(TokenIdentifier).Value

	found := false
	for i := len(*e.loopStack) - 1; i >= 0; i-- {
		if (*e.loopStack)[i] == name {
			found = true
			break
		}
	}
	if !found {
		e.fail("未找到循环名：%s", name)
	}

	*e.breakTo = name
	if e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
}

func (e *Evaluator) executeFor() {
	e.consume(TokenFor)

	loopNameTok := e.currentToken()
	if loopNameTok.Type != TokenIdentifier {
		e.fail("for 后必须跟循环名")
	}
	loopName := e.consume(TokenIdentifier).Value

	// 循环名作为特殊变量可引用
	e.env[loopName] = StringValue(loopName)

	e.consume(TokenLParen)

	// 判断是计数循环还是条件循环：
	// 计数循环： (var, start, end[, step])
	// 条件循环： (表达式)
	isCount := e.currentToken().Type == TokenIdentifier && e.peek(1).Type == TokenComma

	var (
		countVar   string
		startVal   Value
		endVal     Value
		stepVal    Value
		condTokens []Token
	)

	if isCount {
		countVar = e.consume(TokenIdentifier).Value
		if countVar == loopName {
			e.fail("循环名禁止与循环变量重名")
		}
		e.consume(TokenComma)
		startVal = e.parseExpression()
		e.consume(TokenComma)
		endVal = e.parseExpression()
		stepVal = NumberValue(1)
		if e.currentToken().Type == TokenComma {
			e.consume(TokenComma)
			stepVal = e.parseExpression()
		}
		e.consume(TokenRParen)

		if startVal.Kind != ValueNumber || endVal.Kind != ValueNumber || stepVal.Kind != ValueNumber {
			e.fail("计数循环的起始/结束/步长必须为数字")
		}
		if stepVal.Num == 0 {
			e.fail("计数循环步长不能为0")
		}
	} else {
		condTokens = e.collectUntilRParen()
		e.consume(TokenRParen)
	}

	e.consume(TokenColon)
	if e.currentToken().Type != TokenNewline {
		e.fail("for 语句 ':' 后必须换行")
	}
	e.consume(TokenNewline)
	// 允许 for 与循环体之间有空行，跳过连续 NEWLINE
	for e.currentToken().Type == TokenNewline {
		e.consume(TokenNewline)
	}
	if e.currentToken().Type != TokenIndent {
		e.fail("for 循环体必须缩进")
	}
	e.consume(TokenIndent)

	bodyStart := e.pos
	bodyEnd := e.findMatchingDedent(bodyStart)
	bodyTokens := append([]Token{}, e.tokens[bodyStart:bodyEnd]...)

	// 跳过循环体（不管执行多少次，主游标都移动到块结束之后）
	e.pos = bodyEnd
	e.consume(TokenDedent)
	// 循环体之后可能有 NEWLINE，留给 Run() 处理

	// 进入循环
	*e.loopStack = append(*e.loopStack, loopName)
	defer func() {
		// 弹栈
		if len(*e.loopStack) > 0 && (*e.loopStack)[len(*e.loopStack)-1] == loopName {
			*e.loopStack = (*e.loopStack)[:len(*e.loopStack)-1]
		}
	}()

	if isCount {
		e.env[countVar] = NumberValue(startVal.Num)

		for {
			cur := e.env[countVar]
			if stepVal.Num > 0 {
				if cur.Num >= endVal.Num {
					break
				}
			} else {
				if cur.Num <= endVal.Num {
					break
				}
			}

			childTokens := append(bodyTokens, Token{Type: TokenEOF})
			child := NewChildEvaluator(childTokens, e)
			child.Run()

			if *e.breakTo != "" {
				if *e.breakTo == loopName {
					*e.breakTo = ""
				}
				break
			}

			// 自动更新循环变量
			e.env[countVar] = NumberValue(cur.Num + stepVal.Num)
		}
	} else {
		for {
			cond := evalExpressionTokens(condTokens, e.env, e)
			if cond.Kind != ValueBool {
				e.fail("条件循环的条件表达式必须返回布尔值")
			}
			if !cond.Bool {
				break
			}

			childTokens := append(bodyTokens, Token{Type: TokenEOF})
			child := NewChildEvaluator(childTokens, e)
			child.Run()

			if *e.breakTo != "" {
				if *e.breakTo == loopName {
					*e.breakTo = ""
				}
				break
			}
		}
	}
}

func (e *Evaluator) findMatchingDedent(start int) int {
	depth := 1
	for i := start; i < len(e.tokens); i++ {
		switch e.tokens[i].Type {
		case TokenIndent:
			depth++
		case TokenDedent:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	e.fail("循环体缺少对应的缩进结束（DEDENT）")
	return 0
}

// collectUntilRParen 从当前 token 开始收集，直到遇到与当前 for 参数 ')' 匹配的 TokenRParen（不包含该 TokenRParen）
func (e *Evaluator) collectUntilRParen() []Token {
	collected := []Token{}
	depth := 0
	for {
		tok := e.currentToken()
		if tok.Type == TokenEOF {
			e.fail("for 参数缺少 ')'")
		}
		if tok.Type == TokenRParen && depth == 0 {
			return collected
		}
		if tok.Type == TokenLParen {
			depth++
		} else if tok.Type == TokenRParen {
			depth--
		}
		collected = append(collected, *tok)
		e.pos++
	}
}

func evalExpressionTokens(tokens []Token, env map[string]Value, parent *Evaluator) Value {
	exprTokens := append([]Token{}, tokens...)
	exprTokens = append(exprTokens, Token{Type: TokenEOF})
	ev := NewEvaluator(exprTokens)
	ev.env = env
	if parent != nil {
		ev.loopStack = parent.loopStack
		ev.breakTo = parent.breakTo
	}
	return ev.parseExpression()
}

func formatValue(v Value) string {
	switch v.Kind {
	case ValueNumber:
		if v.Num == float64(int(v.Num)) {
			return fmt.Sprintf("%d", int(v.Num))
		}
		return fmt.Sprintf("%g", v.Num)
	case ValueString:
		return v.Str
	case ValueBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValueList:
		parts := make([]string, 0, len(v.List))
		for _, item := range v.List {
			parts = append(parts, formatValue(item))
		}
		return "[" + stringsJoin(parts, ", ") + "]"
	case ValueDict:
		parts := make([]string, 0, len(v.Dict))
		for k, val := range v.Dict {
			parts = append(parts, dictKeyDisplay(k)+": "+formatValue(val))
		}
		return "{" + stringsJoin(parts, ", ") + "}"
	case ValueFunc:
		return "<function>"
	case ValueNone:
		return "none"
	default:
		return "<unsupported>"
	}
}

func printArgs(args []Value) {
	if len(args) == 0 {
		fmt.Println()
		return
	}
	parts := make([]string, 0, len(args))
	for _, a := range args {
		parts = append(parts, formatValue(a))
	}
	fmt.Println(stringsJoin(parts, " "))
}

// stringsJoin 避免在核心执行路径引入额外 import
func stringsJoin(parts []string, sep string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out += sep
		out += parts[i]
	}
	return out
}

// logicOr / logicAnd：要求两边均为布尔，用于 and/or 短路求值
func logicOr(a, b Value, e *Evaluator) Value {
	if a.Kind != ValueBool || b.Kind != ValueBool {
		if e != nil {
			e.fail("逻辑运算 or 仅支持布尔类型")
		} else {
			panic("逻辑运算 or 仅支持布尔类型")
		}
	}
	return BoolValue(a.Bool || b.Bool)
}

func logicAnd(a, b Value, e *Evaluator) Value {
	if a.Kind != ValueBool || b.Kind != ValueBool {
		if e != nil {
			e.fail("逻辑运算 and 仅支持布尔类型")
		} else {
			panic("逻辑运算 and 仅支持布尔类型")
		}
	}
	return BoolValue(a.Bool && b.Bool)
}

// valueIn 判断 elem 是否在 container 中：列表按元素相等，字典按键存在
func valueIn(elem, container Value, e *Evaluator) bool {
	switch container.Kind {
	case ValueList:
		for _, item := range container.List {
			if valueEqual(elem, item) {
				return true
			}
		}
		return false
	case ValueDict:
		k := dictKeyString(elem)
		if k == "" {
			e.fail("字典的键仅支持数字、字符串、布尔，in 右侧为字典时左侧须为可哈希类型")
		}
		_, ok := container.Dict[k]
		return ok
	default:
		e.fail("in / not in 的右侧仅支持列表或字典")
	}
	return false
}

// equalValue 比较两个值是否相等（要求类型一致）
func equalValue(a, b Value, e *Evaluator) bool {
	if a.Kind != b.Kind {
		if e != nil {
			e.fail("不同类型之间不允许比较")
		} else {
			panic("不同类型之间不允许比较")
		}
	}
	switch a.Kind {
	case ValueNumber:
		return a.Num == b.Num
	case ValueString:
		return a.Str == b.Str
	case ValueBool:
		return a.Bool == b.Bool
	case ValueList:
		if len(a.List) != len(b.List) {
			return false
		}
		for i := range a.List {
			if !equalValue(a.List[i], b.List[i], e) {
				return false
			}
		}
		return true
	case ValueDict:
		if len(a.Dict) != len(b.Dict) {
			return false
		}
		for k, av := range a.Dict {
			bv, ok := b.Dict[k]
			if !ok || !equalValue(av, bv, e) {
				return false
			}
		}
		return true
	case ValueNone:
		return true
	case ValueFunc:
		return a.Func == b.Func
	default:
		if e != nil {
			e.fail("不支持的类型比较")
		} else {
			panic("不支持的类型比较")
		}
	}
	return false
}

// compareNumber 执行数字大小比较，要求两边都是数字
func compareNumber(op TokenType, a, b Value, e *Evaluator) bool {
	if a.Kind != ValueNumber || b.Kind != ValueNumber {
		if e != nil {
			e.fail("大小比较仅支持数字类型")
		} else {
			panic("大小比较仅支持数字类型")
		}
	}
	switch op {
	case TokenLT:
		return a.Num < b.Num
	case TokenGT:
		return a.Num > b.Num
	case TokenLE:
		return a.Num <= b.Num
	case TokenGE:
		return a.Num >= b.Num
	default:
		if e != nil {
			e.fail("未知比较运算符")
		} else {
			panic("未知比较运算符")
		}
	}
	return false
}

// 加法：支持 数字+数字、字符串+字符串
func addValue(a, b Value, e *Evaluator) Value {
	if a.Kind != b.Kind {
		if e != nil {
			e.fail("不同类型之间不允许相加")
		} else {
			panic("不同类型之间不允许相加")
		}
	}
	switch a.Kind {
	case ValueNumber:
		return NumberValue(a.Num + b.Num)
	case ValueString:
		return StringValue(a.Str + b.Str)
	default:
		if e != nil {
			e.fail("当前仅支持数字或字符串加法")
		} else {
			panic("当前仅支持数字或字符串加法")
		}
	}
	return Value{}
}

func subValue(a, b Value, e *Evaluator) Value {
	if a.Kind != b.Kind {
		if e != nil {
			e.fail("不同类型之间不允许相减")
		} else {
			panic("不同类型之间不允许相减")
		}
	}
	if a.Kind != ValueNumber {
		if e != nil {
			e.fail("当前仅支持数字减法")
		} else {
			panic("当前仅支持数字减法")
		}
	}
	return NumberValue(a.Num - b.Num)
}

func mulValue(a, b Value, e *Evaluator) Value {
	if a.Kind != b.Kind {
		if e != nil {
			e.fail("不同类型之间不允许相乘")
		} else {
			panic("不同类型之间不允许相乘")
		}
	}
	if a.Kind != ValueNumber {
		if e != nil {
			e.fail("当前仅支持数字乘法")
		} else {
			panic("当前仅支持数字乘法")
		}
	}
	return NumberValue(a.Num * b.Num)
}

func divValue(a, b Value, e *Evaluator) Value {
	if a.Kind != b.Kind {
		if e != nil {
			e.fail("不同类型之间不允许相除")
		} else {
			panic("不同类型之间不允许相除")
		}
	}
	if a.Kind != ValueNumber {
		if e != nil {
			e.fail("当前仅支持数字除法")
		} else {
			panic("当前仅支持数字除法")
		}
	}
	if b.Num == 0 {
		if e != nil {
			e.fail("除数不能为0")
		} else {
			panic("除数不能为0")
		}
	}
	return NumberValue(a.Num / b.Num)
}

// printValue 根据类型输出值
func printValue(v Value) {
	switch v.Kind {
	case ValueNumber:
		if v.Num == float64(int(v.Num)) {
			fmt.Println(int(v.Num))
		} else {
			fmt.Println(v.Num)
		}
	case ValueString:
		fmt.Println(v.Str)
	case ValueBool:
		if v.Bool {
			fmt.Println("true")
		} else {
			fmt.Println("false")
		}
	case ValueList:
		fmt.Println(formatValue(v))
	case ValueDict:
		fmt.Println(formatValue(v))
	case ValueFunc:
		fmt.Println("<function>")
	case ValueNone:
		fmt.Println("none")
	default:
		fmt.Println("<unsupported>")
	}
}
