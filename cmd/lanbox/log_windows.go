//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"lanbox/internal/logfile"
	"lanbox/internal/session"
)

const serverLogMaxBytes = 2 << 20 // 2MB × 2 轮转

// setupServerLog 把日志写到 %AppData%\lanbox\server.log，返回 logger、路径与关闭函数。
func setupServerLog() (*log.Logger, string, func()) {
	dir, err := session.Dir()
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "warn: 日志目录不可用: %v\n", err)
		return log.New(os.Stderr, "", log.LstdFlags), "", func() {}
	}
	path := filepath.Join(dir, "server.log")
	w, err := logfile.Open(path, serverLogMaxBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warn: 日志文件不可用: %v\n", err)
		return log.New(os.Stderr, "", log.LstdFlags), "", func() {}
	}
	return log.New(w, "", log.LstdFlags), path, func() { _ = w.Close() }
}

// initialPasswordPath 返回首次密码文件路径（文件可能不存在）。
func initialPasswordPath() (string, error) {
	dir, err := session.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "initial-admin-password.txt"), nil
}

// reportPassword 写密码文件并提醒用户，返回文件路径（写文件失败时为空）。
// 写文件失败也不能把密码吞掉，否则用户会彻底登录不了。
func reportPassword(title, pw string) (string, error) {
	path, err := initialPasswordPath()
	if err != nil {
		path = ""
	}
	var writeErr error
	if path != "" {
		body := fmt.Sprintf("密码: %s\n用户名: admin\n说明: 登录成功后建议删除本文件；忘记可运行 lanbox.exe -reset-admin-password 重置。\n", pw)
		writeErr = os.WriteFile(path, []byte(body), 0o600)
	}
	if writeErr == nil {
		if hasConsole() {
			printPasswordBox(title, pw)
		} else {
			messageBox(title, fmt.Sprintf("用户名: admin\n密  码: %s\n\n已保存到:\n%s", pw, path), mbOK|mbIconInfo|mbTopmost)
		}
		return path, nil
	}
	if hasConsole() {
		printPasswordBox(title+"（密码文件写入失败: "+writeErr.Error()+"，请立即保存）", pw)
	} else {
		messageBox(title, fmt.Sprintf("用户名: admin\n密  码: %s\n\n警告: 密码文件写入失败（%v），请立即保存。", pw, writeErr), mbOK|mbIconError|mbTopmost)
	}
	return "", nil
}
