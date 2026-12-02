//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"lanbox/internal/config"
)

const (
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue   = "lanbox"

	mbOK        = 0x00000000
	mbIconError = 0x00000010
	mbIconInfo  = 0x00000040
	mbTopmost   = 0x00040000
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32.NewProc("MessageBoxW")
)

// alreadyRunning 探测同一配置下是否已有 lanbox 在跑；有则打开浏览器并返回 true。
func alreadyRunning(cfgPath string) bool {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return false
	}
	base := fmt.Sprintf("https://127.0.0.1:%d", cfg.ListenPort())
	if !probeLanbox(base, 700*time.Millisecond) {
		return false
	}
	_ = openBrowser(base)
	return true
}

func openBrowser(rawURL string) error {
	if rawURL == "" {
		return nil
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
}

// openPath 用资源管理器打开目录。
func openPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return exec.Command("explorer.exe", path).Start()
}

// openLog 用记事本打开日志（不依赖 .log 的默认关联）。
func openLog(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return exec.Command("notepad.exe", path).Start()
}

// setAutostart 写入/删除 HKCU 的 Run 项，保留当前启动参数。
func setAutostart(enable bool) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开注册表失败: %w", err)
	}
	defer key.Close()
	if !enable {
		if err := key.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("删除开机自启失败: %w", err)
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	if err := key.SetStringValue(runValue, windowsCommandLine(exe, os.Args[1:])); err != nil {
		return fmt.Errorf("写入开机自启失败: %w", err)
	}
	return nil
}

// autostartEnabled 读注册表判断是否已登记自启。
func autostartEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	v, _, err := key.GetStringValue(runValue)
	return err == nil && v != ""
}

func messageBox(title, text string, flags uint32) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), uintptr(flags))
}

// reportInfo 用消息框展示单次命令结果（GUI 子系统下 stdout 不可见）。
func reportInfo(title, msg string) {
	messageBox(title, msg, mbOK|mbIconInfo|mbTopmost)
}

// reportFatal 弹错误框并附上日志位置。
func reportFatal(msg string) {
	messageBox("lanbox 启动失败", msg+"\n\n日志: %AppData%\\lanbox\\server.log", mbOK|mbIconError|mbTopmost)
}
