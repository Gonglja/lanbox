//go:build !windows

package main

import (
	"log"
	"os"
)

// setupServerLog 保持原有行为：日志打到 stdout，没有独立日志文件。
func setupServerLog() (*log.Logger, string, func()) {
	return log.New(os.Stdout, "", log.LstdFlags), "", func() {}
}

func initialPasswordPath() (string, error) { return "", nil }

func reportPassword(title, pw string) (string, error) {
	printPasswordBox(title, pw)
	return "", nil
}
