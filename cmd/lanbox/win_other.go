//go:build !windows

package main

import (
	"fmt"
	"os"
)

func alreadyRunning(string) bool { return false }

func openBrowser(string) error { return nil }

func reportInfo(title, msg string) { fmt.Println(msg) }

func reportFatal(msg string) {
	fmt.Fprintf(os.Stderr, "lanbox 启动失败: %s\n", msg)
}
