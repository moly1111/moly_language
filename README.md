# Moly 编程语言

Moly 是一门解释型脚本语言，语法风格类似 Python，**使用 Go 实现**。小 Moly 的专属语言。

- **作者**：Pluto  
- **版本**：0.1.1  

---

## 实现方式与架构

Moly 是一个**手写解释器**，没有独立的“编译器前端 + 字节码/IR”，而是**边解析边求值**：

1. **词法**（`lexer.go`）  
   正则匹配关键字、字面量、运算符，并做 Python 风格缩进：每行产出 `NEWLINE`，缩进变化产出 `INDENT` / `DEDENT`，从而把源码切成 Token 流。

2. **求值**（`evaluator.go`）  
   - **递归下降解析**：从 Token 流直接做表达式/语句的解析，没有单独建 AST。  
   - **统一值表示**：所有运行时值用 `Value` 表示（数字、字符串、布尔、None、列表、字典、函数），列表/字典用 Go 的 `[]Value`、`map[string]Value` 实现。  
   - **环境**：变量与函数存在 `env map[string]Value` 中；函数定义时复制当前 env 形成闭包，调用时在子环境中绑定参数后执行函数体 Token 序列。  
   - **控制流**：`if`/`for`/`try` 等通过收集对应体的 Token 子序列，在子求值器中执行；`return`/`break` 通过共享的 `returnResult`/`breakTo` 与主循环配合实现。

3. **入口与构建**（`cli.go`）  
   命令行解析、`run`（读 .moly 文件 → tokenize → Run）、`build`（生成含脚本的 `embedded_script.go` 后 `go build` 成单可执行文件）均在此完成。

整体是**单进程、单线程**解释执行，适合小脚本与学习；若将来要性能，可在不改变“用 Go 写、边解析边求值”的前提下再考虑字节码或 JIT。

---

## 基于 Go 的原因与好处

- **单二进制**：`go build` 得到一份可执行文件，无运行时安装依赖，便于分发和 `moly build` 产出独立 exe。  
- **标准库**：字符串、IO、正则等直接用 Go 的实现，开发效率高。  
- **类型与内存**：用 `Value` 和 `map`/`slice` 统一表达 Moly 的值，类型清晰，无 C 系手写内存之虞。  
- **错误与 panic**：解释器内部用 `panic` 上报语法/运行时错误，由 `main` 中 `recover` 统一转成带行号的错误输出，逻辑简单。  
- **扩展空间**：后续若要加并发、FFI、模块加载等，可继续在 Go 侧扩展，而不必重写解释器核心。

---

## 设计理念

- **易读易写**：语法贴近 Python（缩进块、`def`/`return`、`try`/`except`、`in`/`not in`），降低学习与书写成本。  
- **小而完整**：不追求大而全的标准库，而是覆盖变量、类型、控制流、列表/字典、函数、异常与多返回值解包、默认参数等常用特性，够写小工具与脚本。  
- **明确取舍**：例如列表/字典用“方法 + 下标”而非大量内建函数；多返回值用列表 + 解包而非单独元组类型，保持实现与语义简单。  
- **学习与个人使用**：适合作为“手写解释器”的学习项目，或作为个人/小团队的脚本语言，暂不面向生产级生态。

---

## 快速开始

### 构建

```bash
go build -o moly .
# Windows 得到 moly.exe，可直接 moly run xxx.moly
```

### 运行

```bash
moly run main.moly
moly run examples/overview.moly
```

### 常用命令

| 命令 | 说明 |
|------|------|
| `moly run <文件.moly>` | 运行 Moly 脚本 |
| `moly build <文件.moly> [输出名]` | 将脚本编译为静态可执行文件 |
| `moly version` / `moly -v` | 显示版本 |
| `moly fastrun put <内容>` | 快速打印字符串 |
| `moly fastrun calc <表达式>` | 快速计算表达式 |
| `moly abayo` | 输出 Abayo 彩蛋 |

命令别名：`r` → run，`b` → build，`fr` → fastrun，`v` → version。

### 编译为可执行文件

在 **Moly 项目根目录**（含 `go.mod` 的目录）下执行：

```bash
moly build examples/hello.moly
# 生成 hello.exe（Windows）或 hello（Linux/macOS），可直接运行
./hello
```

- 脚本会通过自动生成的 `embedded_script.go`（内含 `init()` 注入脚本内容）参与编译，生成的是**静态链接**的独立可执行文件，无需附带 .moly 文件即可分发运行。
- 可选第三参数指定输出名：`moly build main.moly myapp`。

## 项目结构

```
Moly_language/
├── README.md           # 本说明
├── docs/
│   └── LANGUAGE.md     # 语言语法与内置说明
├── examples/           # 示例脚本
│   ├── hello.moly      # 最简示例
│   ├── overview.moly   # 特性概览
│   ├── control_flow.moly # 条件与循环
│   └── new_features.moly # None/解包/默认参数/try-except
├── moly-vscode/        # VSCode/Cursor 语法高亮扩展
├── main.moly           # 默认示例
├── go.mod
├── cli.go              # 命令行入口（含 build/run/fastrun）
├── token.go            # 词法类型
├── lexer.go            # 词法分析 + 缩进
├── evaluator.go        # 求值、类型、控制流
└── moly_interpreter.go # 解释器入口（如被引用）
```

## 语言特性概览

- **类型**：数字、字符串、布尔（`True`/`False`）、`None`、列表 `[]`、字典 `{}`
- **控制流**：`if` / `elif` / `else`，`for` 计数/条件循环，`break 循环名`，`try` / `except` 异常捕获
- **复合类型**：列表 `.add` / `.find` / `.del`、下标与切片；字典 `.add` / `.del`、`dic[key]`
- **运算符**：`in` / `not in`，`and` / `or`，比较与算术
- **内置**：`put`、`get()`（同 Python `input()`）、`int`/`str`/`float`/`type`/`len`
- **自定义函数**：`def 函数名(参数, 可选=默认值):`，`return` 单值或多值；多值解包 `a, b = f()`

详细语法与 API 见 [docs/LANGUAGE.md](docs/LANGUAGE.md)。  
与 Python 的差异：无模块/import、无类、循环为 `for 名(…)` 且支持 `break 名`、多返回值用列表 + 解包等，见文档说明。

## 编辑器支持

安装 `moly-vscode` 可为 `.moly` 文件提供语法高亮与缩进：

1. 命令面板 → **Developer: Install Extension from Location...**
2. 选择本仓库中的 `moly-vscode` 文件夹
3. 重载窗口

## 许可证

本项目仅供学习与个人使用。
