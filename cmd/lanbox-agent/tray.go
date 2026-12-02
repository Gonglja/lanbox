//go:build windows

package main

import (
	"fmt"
	"sync"

	"fyne.io/systray"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"lanbox/internal/trayicon"
)

var (
	iconGreen  = trayicon.ICO(trayicon.OK)
	iconYellow = trayicon.ICO(trayicon.Busy)
	iconRed    = trayicon.ICO(trayicon.Error)
)

// tray 是托盘图标与菜单。
type tray struct {
	app *App

	openCh   chan struct{}
	pauseCh  chan struct{}
	uploadCh chan struct{}
	updateCh chan struct{}
	rollCh   chan struct{}
	quitCh   chan struct{}

	mu           sync.Mutex
	pauseItem    *systray.MenuItem
	updateItem   *systray.MenuItem
	rollbackItem *systray.MenuItem
}

// startTray 启动托盘（Windows 上 systray.Run 会阻塞，放到独立 goroutine）。
func startTray(app *App) *tray {
	t := &tray{
		app:      app,
		openCh:   make(chan struct{}, 1),
		pauseCh:  make(chan struct{}, 1),
		uploadCh: make(chan struct{}, 1),
		updateCh: make(chan struct{}, 1),
		rollCh:   make(chan struct{}, 1),
		quitCh:   make(chan struct{}, 1),
	}
	go systray.Run(t.onReady, func() {})
	go t.loop()
	return t
}

func (t *tray) onReady() {
	systray.SetIcon(iconRed)
	systray.SetTooltip("lanbox：未登录")

	open := systray.AddMenuItem("打开窗口", "显示主窗口")
	t.mu.Lock()
	t.pauseItem = systray.AddMenuItem("暂停自动上传", "暂停/恢复剪贴板自动上传")
	t.mu.Unlock()
	upload := systray.AddMenuItem("立即上传剪贴板", "把当前剪贴板内容上传到服务器")
	t.mu.Lock()
	t.updateItem = systray.AddMenuItem("检查更新", "检查 lanbox-agent 是否有新版本")
	t.rollbackItem = systray.AddMenuItem("回滚到上一版本", "把上一次升级前的程序换回来并重启")
	t.mu.Unlock()
	systray.AddSeparator()
	quit := systray.AddMenuItem("退出", "退出 lanbox 客户端")

	forward := func(m *systray.MenuItem, ch chan struct{}) {
		go func() {
			for range m.ClickedCh {
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}()
	}
	forward(open, t.openCh)
	t.mu.Lock()
	pauseItem := t.pauseItem
	t.mu.Unlock()
	forward(pauseItem, t.pauseCh)
	forward(upload, t.uploadCh)
	t.mu.Lock()
	updateItem, rollbackItem := t.updateItem, t.rollbackItem
	t.mu.Unlock()
	forward(updateItem, t.updateCh)
	forward(rollbackItem, t.rollCh)
	rollbackItem.Hide()
	forward(quit, t.quitCh)
}

func (t *tray) loop() {
	for {
		select {
		case <-t.openCh:
			t.app.showWindow()
		case <-t.pauseCh:
			st := t.app.GetState()
			t.app.Pause(!st.Paused)
		case <-t.uploadCh:
			if err := t.app.UploadClipboardNow(); err != nil {
				t.app.setLastErr(err.Error())
			}
		case <-t.updateCh:
			t.app.trayUpdate()
		case <-t.rollCh:
			t.app.trayRollback()
		case <-t.quitCh:
			t.app.quit()
			return
		}
	}
}

// update 刷新图标、提示与暂停菜单文案。
func (t *tray) update(st UIState) {
	icon := iconGreen
	tip := "lanbox · 监听中"
	switch {
	case st.ReconnectStopped:
		icon = iconRed
		tip = "lanbox：连接已中断"
	case st.Reconnecting:
		icon = iconYellow
		tip = "lanbox · 正在重连"
	case !st.LoggedIn:
		icon = iconRed
		tip = "lanbox：未登录"
	case st.Paused:
		icon = iconYellow
		tip = "lanbox · 已暂停"
	case !st.Enabled:
		icon = iconYellow
		tip = "lanbox · 监听已关闭"
	case st.Active > 0:
		tip = "lanbox · 正在上传"
	}
	if st.LastErr != "" {
		tip += "\n" + st.LastErr
	}
	systray.SetIcon(icon)
	systray.SetTooltip(tip)

	t.mu.Lock()
	item := t.pauseItem
	updateItem := t.updateItem
	rollbackItem := t.rollbackItem
	t.mu.Unlock()
	if item != nil {
		if st.Paused {
			item.SetTitle("恢复自动上传")
		} else {
			item.SetTitle("暂停自动上传")
		}
	}
	if updateItem != nil {
		switch {
		case st.UpdateBusy:
			updateItem.SetTitle(fmt.Sprintf("正在升级 %d%%", st.UpdateProgress))
			updateItem.Disable()
		case st.UpdateAvailable:
			updateItem.SetTitle("升级到 v" + st.UpdateLatest)
			updateItem.Enable()
		default:
			updateItem.SetTitle("检查更新")
			updateItem.Enable()
		}
	}
	if rollbackItem != nil {
		if st.CanRollback && !st.UpdateBusy {
			rollbackItem.Show()
		} else {
			rollbackItem.Hide()
		}
	}
}

// showWindow 从托盘恢复窗口。
func (a *App) showWindow() {
	if a.ctx == nil {
		return
	}
	wailsruntime.WindowShow(a.ctx)
	wailsruntime.WindowUnminimise(a.ctx)
	wailsruntime.WindowSetAlwaysOnTop(a.ctx, true)
	wailsruntime.WindowSetAlwaysOnTop(a.ctx, false)
}

// quit 真正退出：停止监听与上传，然后关闭窗口。
func (a *App) quit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	systray.Quit()
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}
