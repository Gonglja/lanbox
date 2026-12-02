package main

import "strings"

// windowsCommandLine 拼出 CreateProcess / 注册表 Run 项需要的命令行。
// 所有参数一律加双引号：lanbox 的参数都是路径或短开关，不含需要复杂转义的内容。
func windowsCommandLine(exe string, args []string) string {
	quote := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quote(exe))
	for _, a := range args {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ")
}
