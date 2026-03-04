# Moly Language (VSCode/Cursor)

为 `.moly` 文件提供语法高亮与基础缩进规则（TextMate 语法）。

## 安装（本地文件夹方式）

1. 在 Cursor/VSCode 打开命令面板
2. 执行：`Developer: Install Extension from Location...`
3. 选择本项目里的 `moly-vscode` 文件夹
4. 重载窗口（Reload Window）

安装完成后，`.moly` 会自动启用 `Moly` 语言模式并高亮：
- 关键字：`for` `break` `if` `else` `put` `abayo`
- 内置函数：`int()` `str()`
- 注释：`# ...`
- 字符串：`"..."`（支持简单转义高亮）
- 数字、运算符、括号、`,` `:`

