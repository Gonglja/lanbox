//go:build !windows

package main

import "lanbox/internal/app"

// startTray 在非 Windows 平台不启动托盘：返回 nil 通道（select 上永久阻塞）。
func startTray(*app.App, string) (<-chan struct{}, func()) {
	return nil, func() {}
}
