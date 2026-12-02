//go:build windows

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"lanbox/internal/app"
	"lanbox/internal/trayicon"
	"lanbox/internal/winclip"
)

const (
	addrSlots      = 8
	statusInterval = 5 * time.Second
	updateInterval = time.Second
	checkTimeout   = 60 * time.Second
	applyTimeout   = 30 * time.Minute
)

type serverTray struct {
	app *app.App

	quitCh    chan struct{}
	done      chan struct{}
	ready     chan struct{}
	closeOnce sync.Once

	mu          sync.Mutex
	addrEntries []addrEntry
	addrItems   []*systray.MenuItem

	password string
	hasPass  bool

	lastIcon trayicon.Status

	statusItem *systray.MenuItem
	statsItem  *systray.MenuItem
	logItem    *systray.MenuItem
	updateItem *systray.MenuItem
	rollItem   *systray.MenuItem
}

// startTray 启动托盘并返回退出信号与关闭函数（close 可重复调用）。
func startTray(a *app.App, passwordFile string) (<-chan struct{}, func()) {
	t := &serverTray{
		app:      a,
		quitCh:   make(chan struct{}, 1),
		done:     make(chan struct{}),
		lastIcon: trayicon.Status(-1),
		ready:    make(chan struct{}),
	}
	if passwordFile != "" {
		t.password, t.hasPass = readInitialPassword(passwordFile)
	}
	go systray.Run(t.onReady, func() {})
	// 托盘初始化被拦截（安全软件 / 文件夹保护 / 无桌面会话）时，服务照常跑，
	// 但必须告诉用户，否则双击后看起来什么都没发生。
	go func() {
		select {
		case <-t.ready:
		case <-time.After(5 * time.Second):
			t.reportTrayFailure()
		}
	}()
	return t.quitCh, t.Close
}

func (t *serverTray) Close() {
	t.closeOnce.Do(func() {
		close(t.done)
		systray.Quit()
	})
}

func (t *serverTray) onReady() {
	close(t.ready)
	systray.SetIcon(trayicon.ICO(trayicon.OK))
	systray.SetTooltip("lanbox")

	t.statusItem = systray.AddMenuItem("lanbox", "服务状态")
	t.statusItem.Disable()
	t.statsItem = systray.AddMenuItem("正在读取…", "内容统计")
	t.statsItem.Disable()
	systray.AddSeparator()

	openPage := systray.AddMenuItem("打开网页", "在默认浏览器中打开")
	copyAddr := systray.AddMenuItem("复制访问地址", "点一项复制到剪贴板")
	slots := make([]*systray.MenuItem, addrSlots)
	for i := range slots {
		slots[i] = copyAddr.AddSubMenuItem("地址", "")
		slots[i].Hide()
	}
	t.mu.Lock()
	t.addrItems = slots
	t.mu.Unlock()

	openDir := systray.AddMenuItem("打开数据目录", "")
	t.logItem = systray.AddMenuItem("打开日志", "")
	t.logItem.Hide()
	autostart := systray.AddMenuItemCheckbox("开机自启", "", autostartEnabled())
	copyPw := systray.AddMenuItem("复制初始密码", "首次启动生成的 admin 密码")
	if !t.hasPass {
		copyPw.Hide()
	}
	systray.AddSeparator()
	t.updateItem = systray.AddMenuItem("检查更新", "")
	t.rollItem = systray.AddMenuItem("回滚到上一版本", "")
	t.rollItem.Hide()
	systray.AddSeparator()
	quit := systray.AddMenuItem("退出", "停止服务并退出")

	// 菜单点击统一转成独立 goroutine，避免阻塞 systray 的消息循环。
	for i, item := range slots {
		go func(item *systray.MenuItem, idx int) {
			for range item.ClickedCh {
				t.copyAddress(idx)
			}
		}(item, i)
	}
	go func() {
		for range openPage.ClickedCh {
			t.openPage()
		}
	}()
	go func() {
		for range openDir.ClickedCh {
			t.openDataDir()
		}
	}()
	go func() {
		for range t.logItem.ClickedCh {
			t.openLogFile()
		}
	}()
	go func() {
		for range copyPw.ClickedCh {
			if err := winclip.WriteText(t.password); err != nil {
				messageBox("lanbox", "复制密码失败: "+err.Error(), mbOK|mbIconError|mbTopmost)
			}
		}
	}()
	go func() {
		for range autostart.ClickedCh {
			t.toggleAutostart(autostart)
		}
	}()
	go func() {
		for range t.updateItem.ClickedCh {
			t.updateAction()
		}
	}()
	go func() {
		for range t.rollItem.ClickedCh {
			t.rollbackAction()
		}
	}()
	go func() {
		for range quit.ClickedCh {
			select {
			case t.quitCh <- struct{}{}:
			default:
			}
		}
	}()

	go t.statusLoop()
	go t.updateLoop()
}

func (t *serverTray) statusLoop() {
	t.refreshStatus()
	tick := time.NewTicker(statusInterval)
	defer tick.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-tick.C:
			t.refreshStatus()
		}
	}
}

func (t *serverTray) updateLoop() {
	t.refreshUpdate()
	tick := time.NewTicker(updateInterval)
	defer tick.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-tick.C:
			t.refreshUpdate()
		}
	}
}

func (t *serverTray) refreshStatus() {
	info := t.app.Info()
	running := t.app.Running()

	stateText := "运行中"
	if !running {
		stateText = "已停止"
	}
	// 菜单文案尽量短：Windows 托盘菜单宽度由最长一项决定。
	title := "lanbox · " + stateText
	stats := fmt.Sprintf("%d 条 · %d 未取走", info.Stats.Items, info.Stats.Todo)

	tip := fmt.Sprintf("lanbox %s · %s", versionLabel(info.Version), stateText)
	if !info.StartedAt.IsZero() && running {
		tip += " · 已运行 " + humanUptime(time.Since(info.StartedAt))
	}
	if info.Listen != "" {
		tip += "\n监听 " + info.Listen
	}

	// 图标只在状态变化时重设，避免 systray 反复写临时 ICO 文件。
	status := trayicon.OK
	if !running {
		status = trayicon.Error
	}
	if st, ok := t.app.UpdateState(); ok && st.Updating {
		status = trayicon.Busy
	}
	if status != t.lastIcon {
		systray.SetIcon(trayicon.ICO(status))
		t.lastIcon = status
	}

	t.statusItem.SetTitle(title)
	t.statsItem.SetTitle(stats)
	systray.SetTooltip(tip)

	entries := collectAddresses(info)
	t.mu.Lock()
	t.addrEntries = entries
	items := t.addrItems
	t.mu.Unlock()
	for i, item := range items {
		if i < len(entries) {
			item.SetTitle(entries[i].label)
			item.Show()
		} else {
			item.Hide()
		}
	}
	if info.LogPath != "" {
		t.logItem.Show()
	} else {
		t.logItem.Hide()
	}
}

func (t *serverTray) refreshUpdate() {
	st, ok := t.app.UpdateState()
	if !ok {
		t.updateItem.Hide()
		t.rollItem.Hide()
		return
	}
	t.updateItem.Show()
	switch {
	case st.Updating:
		t.updateItem.SetTitle(fmt.Sprintf("正在升级 %d%%", st.Progress))
		t.updateItem.Disable()
	case st.Available:
		t.updateItem.SetTitle("升级到 v" + strings.TrimPrefix(st.Latest, "v"))
		t.updateItem.Enable()
	default:
		t.updateItem.SetTitle("检查更新")
		t.updateItem.Enable()
	}
	if st.CanRollback && !st.Updating {
		t.rollItem.Show()
	} else {
		t.rollItem.Hide()
	}
}

func (t *serverTray) copyAddress(i int) {
	t.mu.Lock()
	v := ""
	if i < len(t.addrEntries) {
		v = t.addrEntries[i].value
	}
	t.mu.Unlock()
	if v == "" {
		return
	}
	if err := winclip.WriteText(v); err != nil {
		messageBox("lanbox", "复制失败: "+err.Error(), mbOK|mbIconError|mbTopmost)
	}
}

func (t *serverTray) openPage() {
	_ = openBrowser(loopbackURL(t.app.Info()))
}

// reportTrayFailure 提醒用户托盘不可用，但不要停服务。
func (t *serverTray) reportTrayFailure() {
	msg := fmt.Sprintf("托盘图标初始化失败（可能被安全软件或文件夹保护拦截）。\n服务仍在运行，可手动在浏览器打开：\n%s", loopbackURL(t.app.Info()))
	if hasConsole() {
		fmt.Fprintln(os.Stderr, msg)
		return
	}
	messageBox("lanbox 托盘不可用", msg, mbOK|mbIconError|mbTopmost)
}

func (t *serverTray) openDataDir() {
	dir := t.app.Info().DataDir
	if dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if err := openPath(dir); err != nil {
		messageBox("lanbox", "打开数据目录失败: "+err.Error(), mbOK|mbIconError|mbTopmost)
	}
}

func (t *serverTray) openLogFile() {
	path := t.app.Info().LogPath
	if path == "" {
		return
	}
	if err := openLog(path); err != nil {
		messageBox("lanbox", "打开日志失败: "+err.Error(), mbOK|mbIconError|mbTopmost)
	}
}

func (t *serverTray) toggleAutostart(item *systray.MenuItem) {
	want := !item.Checked()
	if err := setAutostart(want); err != nil {
		messageBox("lanbox", err.Error(), mbOK|mbIconError|mbTopmost)
		return
	}
	if want {
		item.Check()
	} else {
		item.Uncheck()
	}
}

func (t *serverTray) updateAction() {
	st, ok := t.app.UpdateState()
	if !ok || st.Updating {
		return
	}
	if st.Available && st.Latest != "" {
		ctx, cancel := context.WithTimeout(context.Background(), applyTimeout)
		defer cancel()
		if _, err := t.app.ApplyUpdate(ctx, st.Latest); err != nil {
			messageBox("lanbox 更新失败", err.Error(), mbOK|mbIconError|mbTopmost)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	if _, err := t.app.CheckUpdate(ctx); err != nil {
		messageBox("lanbox 检查更新失败", err.Error(), mbOK|mbIconError|mbTopmost)
	}
}

func (t *serverTray) rollbackAction() {
	if _, err := t.app.RollbackUpdate(); err != nil {
		messageBox("lanbox 回滚失败", err.Error(), mbOK|mbIconError|mbTopmost)
	}
}

// addrEntry 是地址菜单项：显示短标签，复制完整 URL。
type addrEntry struct {
	label string
	value string
}

// collectAddresses 组装「复制访问地址」子菜单：HTTPS、明文 HTTP、mDNS。
func collectAddresses(info app.Info) []addrEntry {
	out := make([]addrEntry, 0, len(info.Addrs)+len(info.HTTPAddrs)+1)
	for _, u := range info.Addrs {
		out = append(out, addrEntry{label: displayAddr(u), value: u})
	}
	for _, u := range info.HTTPAddrs {
		out = append(out, addrEntry{label: displayAddr(u) + "（明文）", value: u})
	}
	if info.MDNSEnabled && info.MDNSHostname != "" {
		suffix := ""
		if p := listenPortOf(info.Listen); p != 443 {
			suffix = fmt.Sprintf(":%d", p)
		}
		out = append(out, addrEntry{
			label: info.MDNSHostname + ".local",
			value: "https://" + info.MDNSHostname + ".local" + suffix,
		})
	}
	return out
}

// displayAddr 去掉协议前缀，菜单里只留 host:port。
func displayAddr(rawURL string) string {
	s := strings.TrimSuffix(rawURL, "/")
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	return s
}

func listenPortOf(listen string) int {
	if _, p, err := net.SplitHostPort(listen); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			return n
		}
	}
	return 10725
}

func versionLabel(v string) string {
	if v == "" {
		return "dev"
	}
	return v
}

func humanUptime(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时 %d 分", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%d 天 %d 小时", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// readInitialPassword 从密码文件里取出 `密码: xxx` 那一行。
func readInitialPassword(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "密码: "); ok && v != "" {
			return v, true
		}
	}
	return "", false
}
