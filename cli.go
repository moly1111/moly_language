package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// 版本信息
const (
	MolyVersion = "0.1.1"
	MolyAuthor  = "Pluto"
)

// EmbeddedScript 由 moly build 通过 -ldflags 注入；非空时直接执行该脚本后退出
var EmbeddedScript string

func printVersion() {
	fmt.Printf(`Moly v%s`, MolyVersion)
}

// 命令别名
var cmdAliases = map[string]string{
	"fr":  "fastrun", // fr 是 fastrun 的别名
	"r":   "run",     // r 是 run 的别名
	"v":   "version", // v 是 version 的别名
	"ver": "version", // ver 也是 version 的别名
	"b":   "build",   // b 是 build 的别名
}

// main 为命令行入口，保留原有用法与行为
func main() {
	defer func() {
		if err := recover(); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
	}()
	// 若为 build 出的可执行文件（嵌入了脚本），直接执行脚本后退出
	if EmbeddedScript != "" {
		tokens := tokenize(EmbeddedScript)
		checkLoopNames(tokens)
		evaluator := NewEvaluator(tokens)
		evaluator.Run()
		os.Exit(0)
	}
	// 处理版本参数
	if len(os.Args) >= 2 {
		if os.Args[1] == "--version" || os.Args[1] == "-v" {
			printVersion()
			os.Exit(0)
		}
	}

	// 解析命令并替换别名
	var mainCmd string
	if len(os.Args) >= 2 {
		if aliasTo, ok := cmdAliases[os.Args[1]]; ok {
			mainCmd = aliasTo
		} else {
			mainCmd = os.Args[1]
		}
	} else {
		fmt.Println("Moly 编程语言 - 小Moly的专属语言 ❤️")
		fmt.Println("作者：Pluto")
		fmt.Println("用法:")
		fmt.Println("  moly --version/-v          显示版本信息")
		fmt.Println("  moly version               显示版本信息")
		fmt.Println("  moly run <文件.moly>       运行Moly文件")
		fmt.Println("  moly fastrun put <内容>    单行打印字符串（示例：moly fastrun put 你好，Moly！）")
		fmt.Println("  moly fastrun calc <表达式> 单行计算（示例：moly fastrun calc 1+2*3）")
		fmt.Println("  moly build <文件.moly>     将脚本编译为静态可执行文件")
		fmt.Println("  moly abayo")
		os.Exit(1)
	}

	switch mainCmd {
	case "version":
		printVersion()
	case "run":
		if len(os.Args) < 3 {
			fmt.Println("用法: moly run main.moly")
			os.Exit(1)
		}
		filename := os.Args[2]
		if !strings.HasSuffix(filename, ".moly") {
			fmt.Printf("错误: %s 不是 .moly 文件\n", filename)
			os.Exit(1)
		}
		content, err := os.ReadFile(filename)
		if err != nil {
			fmt.Printf("错误: 读取文件失败 - %v\n", err)
			os.Exit(1)
		}
		tokens := tokenize(string(content))
		checkLoopNames(tokens)
		evaluator := NewEvaluator(tokens)
		evaluator.Run()
	case "fastrun":
		if len(os.Args) < 3 {
			fmt.Println("用法:")
			fmt.Println("  moly fastrun put <内容>    打印字符串（示例：moly fastrun put 你好，Moly！）")
			fmt.Println("  moly fastrun calc <表达式> 计算（示例：moly fastrun calc 1+2*3）")
			fmt.Println("  moly fastrun abayo         输出(≧▽≦)y")
			os.Exit(1)
		}

		cmd := os.Args[2]
		switch cmd {
		case "put":
			if len(os.Args) < 4 {
				fmt.Println("用法: moly fastrun put 你好，Moly！")
				os.Exit(1)
			}
			content := strings.Join(os.Args[3:], " ")
			fastCode := fmt.Sprintf(`put("%s")`, content)
			tokens := tokenize(fastCode)
			checkLoopNames(tokens)
			evaluator := NewEvaluator(tokens)
			evaluator.Run()
		case "calc":
			if len(os.Args) < 4 {
				fmt.Println("用法: moly fastrun calc 1+2*3")
				os.Exit(1)
			}
			expr := strings.Join(os.Args[3:], "") // 拼接表达式（无空格）
			fastCode := fmt.Sprintf(`put(%s)`, expr)
			tokens := tokenize(fastCode)
			checkLoopNames(tokens)
			evaluator := NewEvaluator(tokens)
			evaluator.Run()
		case "abayo":
			fastCode := "abayo"
			tokens := tokenize(fastCode)
			checkLoopNames(tokens)
			evaluator := NewEvaluator(tokens)
			evaluator.Run()
		default:
			fmt.Println("未知fastrun命令，支持：put、calc、abayo")
			os.Exit(1)
		}
	case "build":
		executeBuild()
	case "abayo":
		fmt.Printf("\n Abayo!<(￣︶￣)> \n")
	default:
		fmt.Printf("未知命令: %s\n", os.Args[1])
		fmt.Println("可用命令: version, run, fastrun, build")
		os.Exit(1)
	}
}

// executeBuild 将 .moly 脚本编译为静态可执行文件（通过生成 embedded_script.go 嵌入脚本）
func executeBuild() {
	if len(os.Args) < 3 {
		fmt.Println("用法: moly build <文件.moly> [输出名]")
		fmt.Println("  将脚本编译为独立可执行文件，需在 Moly 项目根目录（含 go.mod）下执行。")
		os.Exit(1)
	}
	scriptPath := os.Args[2]
	if !strings.HasSuffix(scriptPath, ".moly") {
		fmt.Fprintf(os.Stderr, "错误: %s 不是 .moly 文件\n", scriptPath)
		os.Exit(1)
	}
	content, err := os.ReadFile(scriptPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: 读取文件失败 - %v\n", err)
		os.Exit(1)
	}
	// 输出名：默认与脚本同名（去掉 .moly）；可选第三参数覆盖
	outName := strings.TrimSuffix(filepath.Base(scriptPath), ".moly")
	if len(os.Args) >= 4 {
		outName = os.Args[3]
	}
	if outName == "" {
		outName = "moly_out"
	}
	if filepath.Ext(outName) == "" && runtime.GOOS == "windows" {
		outName = outName + ".exe"
	}
	root := findProjectRoot()
	embedPath := filepath.Join(root, "embedded_script.go")
	// 反引号字符串中只需转义反引号；用 init 注入，避免重复声明
	scriptEscaped := strings.ReplaceAll(string(content), "`", "` + \"`\" + `")
	embedContent := fmt.Sprintf("// 由 moly build 自动生成，请勿手改\npackage main\n\nfunc init() { EmbeddedScript = `%s` }\n", scriptEscaped)
	if err := os.WriteFile(embedPath, []byte(embedContent), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "错误: 写入 embedded_script.go 失败 - %v\n", err)
		os.Exit(1)
	}
	defer os.Remove(embedPath)
	cmd := exec.Command("go", "build", "-o", outName, ".")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = root
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "错误: 编译失败 - %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("已生成: %s\n", outName)
}

// findProjectRoot 返回包含 go.mod 的目录（当前目录或可执行文件所在目录）
func findProjectRoot() string {
	// 先尝试当前目录
	if _, err := os.Stat("go.mod"); err == nil {
		dir, _ := filepath.Abs(".")
		return dir
	}
	// 再尝试可执行文件所在目录
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return dir
	}
	return "."
}
