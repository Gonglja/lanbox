# Windows 服务端托盘图标 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 Windows 服务端 `lanbox.exe` 以无控制台 + 托盘图标的方式常驻，菜单可打开网页、复制地址、看状态、开机自启、升级/回滚、退出。

**Architecture:** 三个可单测的纯 Go 包（`internal/trayicon` 图标与 ICO、`internal/logfile` 轮转日志、`internal/winclip.WriteText`）承载平台无关逻辑；`cmd/lanbox` 下用 `_windows.go` / `_other.go` 分文件实现托盘、单实例探测、消息框与注册表自启，`main.go` 只通过平台函数接线；Windows 服务端链接参数加 `-H windowsgui`。

**Tech Stack:** Go 1.25、`fyne.io/systray`（已在 go.mod）、`golang.org/x/sys/windows`（已在 go.mod）、Win32 系统调用（`syscall`）、纯标准库图标编码。

**Spec:** `docs/superpowers/specs/2026-12-02-windows-server-tray-design.md`

---

### Task 1: `internal/trayicon` 品牌图标、状态角标与 ICO

**Files:**
- Create: `internal/trayicon/icon.go`
- Create: `internal/trayicon/icon_test.go`
- Modify: `tools/buildfpk/main.go`（删除本地 `renderIcon` / `insideRounded` / `blend`，改为调用新包）

- [ ] **Step 1: 写失败测试**

`internal/trayicon/icon_test.go`：

```go
package trayicon

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

func TestICOLayoutAndSizes(t *testing.T) {
	data := ICO(OK)
	if len(data) < 6+16*4 {
		t.Fatalf("ICO 太短: %d 字节", len(data))
	}
	if got := binary.LittleEndian.Uint16(data[2:]); got != 1 {
		t.Fatalf("ICO type = %d, want 1", got)
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count != 4 {
		t.Fatalf("ICO 目录项 = %d, want 4", count)
	}
	wantSizes := []int{16, 20, 24, 32}
	var lastOffset uint32
	for i := 0; i < count; i++ {
		entry := data[6+i*16:]
		w := int(entry[0])
		if w == 0 {
			w = 256
		}
		h := int(entry[1])
		if h == 0 {
			h = 256
		}
		if w != wantSizes[i] || h != wantSizes[i] {
			t.Fatalf("第 %d 项尺寸 = %dx%d, want %d", i, w, h, wantSizes[i])
		}
		size := binary.LittleEndian.Uint32(entry[8:])
		offset := binary.LittleEndian.Uint32(entry[12:])
		if offset < 6+16*4 {
			t.Fatalf("第 %d 项偏移 %d 落在目录区内", i, offset)
		}
		if int(offset)+int(size) > len(data) {
			t.Fatalf("第 %d 项越界: offset=%d size=%d total=%d", i, offset, size, len(data))
		}
		if lastOffset != 0 && offset <= lastOffset {
			t.Fatalf("第 %d 项偏移未递增: %d <= %d", i, offset, lastOffset)
		}
		lastOffset = offset
		// DIB 头里的宽高与目录项一致。
		if got := int(int32(binary.LittleEndian.Uint32(data[offset:]))) ; got != 40 {
			t.Fatalf("第 %d 项不是 BITMAPINFOHEADER: %d", i, got)
		}
		if got := int(int32(binary.LittleEndian.Uint32(data[offset+4:]))); got != wantSizes[i] {
			t.Fatalf("第 %d 项 DIB 宽 = %d, want %d", i, got, wantSizes[i])
		}
		if got := int(int32(binary.LittleEndian.Uint32(data[offset+8:]))); got != wantSizes[i]*2 {
			t.Fatalf("第 %d 项 DIB 高 = %d, want %d", i, got, wantSizes[i]*2)
		}
	}
}

// hasBadge 在右下角四分之一区域找「明显偏绿」的像素。
func hasBadge(img image.Image) bool {
	b := img.Bounds()
	for y := b.Dy() / 2; y < b.Dy(); y++ {
		for x := b.Dx() / 2; x < b.Dx(); x++ {
			r, g, bb, a := img.At(x, y).RGBA()
			if a > 0 && g > r+2000 && g > bb+2000 {
				return true
			}
		}
	}
	return false
}

func TestRenderBadgeOnlyWhenStatusSet(t *testing.T) {
	withBadge := Render(32, OK)
	plain := Render(32, None)
	if !hasBadge(withBadge) {
		t.Fatal("OK 图标右下角应存在绿色角标")
	}
	if hasBadge(plain) {
		t.Fatal("None 图标不应有彩色角标")
	}
}

func TestStatusColorsDiffer(t *testing.T) {
	if StatusColor(OK) == StatusColor(Busy) || StatusColor(Busy) == StatusColor(Error) || StatusColor(OK) == StatusColor(Error) {
		t.Fatal("三种状态色应互不相同")
	}
	if StatusColor(None).A != 0 {
		t.Fatal("None 应为透明色")
	}
}

func TestRenderSizes(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 64} {
		img := Render(size, Busy)
		if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("Render(%d) 尺寸 = %v", size, img.Bounds())
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/trayicon/ -run . -count=1`
Expected: FAIL，`undefined: ICO` / `undefined: Render`。

- [ ] **Step 3: 实现 `internal/trayicon/icon.go`**

```go
// Package trayicon 渲染 lanbox 的品牌图标（近黑圆角方块 + 两条白线），
// 并可叠加状态角标、编码成 Windows 托盘使用的 ICO。
package trayicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

// Status 是图标上的状态角标。
type Status int

const (
	// None 不画角标（包图标等场景）。
	None Status = iota
	// OK 绿：监听中。
	OK
	// Busy 黄：升级 / 重启 / 暂停。
	Busy
	// Error 红：未登录 / 断开 / 服务未运行。
	Error
)

var (
	colOK    = color.RGBA{R: 0x22, G: 0xc5, B: 0x5e, A: 0xff}
	colBusy  = color.RGBA{R: 0xea, G: 0xb3, B: 0x08, A: 0xff}
	colError = color.RGBA{R: 0xef, G: 0x44, B: 0x44, A: 0xff}
)

// StatusColor 返回角标颜色；None 返回零值（全透明）。
func StatusColor(s Status) color.RGBA {
	switch s {
	case OK:
		return colOK
	case Busy:
		return colBusy
	case Error:
		return colError
	default:
		return color.RGBA{}
	}
}

// DefaultSizes 是托盘 ICO 默认包含的尺寸（100% / 125% / 150% / 200% DPI）。
func DefaultSizes() []int { return []int{16, 20, 24, 32} }

// Render 返回指定边长的图标；status 非 None 时在右下角叠加状态点。
func Render(size int, status Status) image.Image {
	if size <= 0 {
		size = 16
	}
	const ss = 4
	n := size * ss
	buf := image.NewRGBA(image.Rect(0, 0, n, n))
	drawBase(buf, n)
	if status != None {
		drawBadge(buf, n, status)
	}
	return downsample(buf, size, ss)
}

// ICO 把若干个尺寸渲染并打包成一个 ICO；sizes 为空时用 DefaultSizes。
func ICO(status Status, sizes ...int) []byte {
	if len(sizes) == 0 {
		sizes = DefaultSizes()
	}
	imgs := make([]*image.RGBA, len(sizes))
	for i, s := range sizes {
		imgs[i] = toRGBA(Render(s, status))
	}
	dibs := make([][]byte, len(imgs))
	for i, img := range imgs {
		dibs[i] = encodeDIB(img)
	}

	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	binary.Write(&buf, binary.LittleEndian, uint16(1)) // type: icon
	binary.Write(&buf, binary.LittleEndian, uint16(len(imgs)))

	offset := 6 + 16*len(imgs)
	for i, img := range imgs {
		b := img.Bounds()
		buf.WriteByte(byte(b.Dx() % 256)) // 256 记作 0
		buf.WriteByte(byte(b.Dy() % 256))
		buf.WriteByte(0) // color count
		buf.WriteByte(0) // reserved
		binary.Write(&buf, binary.LittleEndian, uint16(1))  // planes
		binary.Write(&buf, binary.LittleEndian, uint16(32)) // bpp
		binary.Write(&buf, binary.LittleEndian, uint32(len(dibs[i])))
		binary.Write(&buf, binary.LittleEndian, uint32(offset))
		offset += len(dibs[i])
	}
	for _, dib := range dibs {
		buf.Write(dib)
	}
	return buf.Bytes()
}

// drawBase 画近黑圆角方块 + 两条白线。与 web/favicon.svg 的比例一致。
func drawBase(buf *image.RGBA, n int) {
	inset := float64(n) * 0.04
	radius := float64(n) * 0.23
	x0, y0, x1, y1 := inset, inset, float64(n)-inset, float64(n)-inset
	top := color.RGBA{R: 0x22, G: 0x22, B: 0x22, A: 0xff}
	bottom := color.RGBA{R: 0x0c, G: 0x0c, B: 0x0c, A: 0xff}
	fg := color.RGBA{R: 0xf7, G: 0xf7, B: 0xf7, A: 0xff}

	bars := [][4]float64{
		{0.281, 0.352, 0.719, 0.427},
		{0.281, 0.573, 0.562, 0.648},
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			if !insideRounded(fx, fy, x0, y0, x1, y1, radius) {
				continue
			}
			c := blend(top, bottom, float64(y)/float64(n-1))
			for _, b := range bars {
				if insideRounded(fx, fy, b[0]*float64(n), b[1]*float64(n), b[2]*float64(n), b[3]*float64(n), (b[3]-b[1])*float64(n)/2) {
					c = fg
					break
				}
			}
			buf.SetRGBA(x, y, c)
		}
	}
}

// drawBadge 在右下角画「深色外环 + 浅色内环 + 状态色圆点」，任何任务栏底色下都可辨认。
func drawBadge(buf *image.RGBA, n int, status Status) {
	r := float64(n) * 0.25
	ring := math.Max(1, float64(n)*0.06)
	cx := float64(n) - r - float64(n)*0.04
	cy := cx
	dark := color.RGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}
	light := color.RGBA{R: 0xf7, G: 0xf7, B: 0xf7, A: 0xff}
	dot := StatusColor(status)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			switch {
			case d <= r:
				buf.SetRGBA(x, y, dot)
			case d <= r+ring:
				buf.SetRGBA(x, y, light)
			case d <= r+2*ring:
				buf.SetRGBA(x, y, dark)
			}
		}
	}
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// encodeDIB 生成 ICO 内嵌的 32bpp 位图（BITMAPINFOHEADER + 自底向上 BGRA + AND 蒙版）。
func encodeDIB(img *image.RGBA) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	xorSize := w * h * 4
	andSize := ((w + 31) / 32) * 4 * h

	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint32(40))
	binary.Write(&buf, binary.LittleEndian, int32(w))
	binary.Write(&buf, binary.LittleEndian, int32(h*2)) // XOR + AND
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(32))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(xorSize))
	binary.Write(&buf, binary.LittleEndian, int32(0))
	binary.Write(&buf, binary.LittleEndian, int32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(b.Min.X+x, b.Min.Y+y)
			buf.WriteByte(c.B)
			buf.WriteByte(c.G)
			buf.WriteByte(c.R)
			buf.WriteByte(c.A)
		}
	}
	buf.Write(make([]byte, andSize)) // 全 0：按 alpha 显示
	return buf.Bytes()
}

// downsample 做 ss×ss 盒式降采样。
func downsample(src *image.RGBA, size, ss int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					c := src.RGBAAt(x*ss+dx, y*ss+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			total := uint32(ss * ss)
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / total), G: uint8(g / total), B: uint8(b / total), A: uint8(a / total)})
		}
	}
	return dst
}

func insideRounded(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	cx := math.Min(math.Max(x, x0+r), x1-r)
	cy := math.Min(math.Max(y, y0+r), y1-r)
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= r*r
}

func blend(a, b color.RGBA, t float64) color.RGBA {
	lerp := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{R: lerp(a.R, b.R), G: lerp(a.G, b.G), B: lerp(a.B, b.B), A: 0xff}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/trayicon/ -count=1`
Expected: PASS（4 个测试）。

- [ ] **Step 5: `tools/buildfpk` 改为复用新包**

在 `tools/buildfpk/main.go` 中：

1. 删除 `renderIcon`、`insideRounded`、`blend` 三个函数（第 593–700 行附近，以实际位置为准）。
2. `generateIcons` 里 `img := renderIcon(p.size)` 改为：

```go
		img := trayicon.Render(p.size, trayicon.None)
```

3. import 里加 `"lanbox/internal/trayicon"`，删除只被上述函数使用的 `"image/color"` 与 `"math"`（`"image"` 仍被 `writePNG` 使用，保留）。

- [ ] **Step 6: 验证图标生成结果不变**

Run: `go test ./tools/buildfpk/ -count=1 && go run ./tools/buildfpk -icons deploy/fpk && git status --short deploy/fpk`
Expected: 测试 PASS；`git status` 无改动（PNG 字节完全一致）。

- [ ] **Step 7: 提交**

```bash
git add internal/trayicon tools/buildfpk/main.go
git commit -m "feat(trayicon): 品牌图标渲染、状态角标与 ICO 编码"
```

---

### Task 2: `internal/logfile` 轮转日志，客户端改用该包

**Files:**
- Create: `internal/logfile/logfile.go`
- Create: `internal/logfile/logfile_test.go`
- Modify: `cmd/lanbox-agent/win_windows.go`（删除 `rotateWriter`，`setupLog` 改用新包）

- [ ] **Step 1: 写失败测试**

`internal/logfile/logfile_test.go`：

```go
package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	w, err := Open(path, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	w.Close()

	w2, err := Open(path, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w2.Write([]byte("world\n")); err != nil {
		t.Fatal(err)
	}
	w2.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "hello\nworld\n" {
		t.Fatalf("内容 = %q", raw)
	}
}

func TestRotateKeepsOneBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	w, err := Open(path, 15)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, s := range []string{"aaaaaaaaaa", "bbbbbbbbbb", "cccccccccc"} {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	cur, _ := os.ReadFile(path)
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("应生成 %s.1: %v", path, err)
	}
	if string(cur) != "cccccccccc" {
		t.Fatalf("当前文件 = %q", cur)
	}
	if string(old) != "bbbbbbbbbb" {
		t.Fatalf(".1 = %q", old)
	}
}

func TestWriteLargerThanMaxDoesNotLoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	w, err := Open(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	big := strings.Repeat("x", 100)
	if _, err := w.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != big {
		t.Fatalf("大块写入应原样落盘，得到 %d 字节", len(raw))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/logfile/ -count=1`
Expected: FAIL，`undefined: Open`。

- [ ] **Step 3: 实现 `internal/logfile/logfile.go`**

```go
// Package logfile 提供按大小轮转的日志写入器（单文件 + 一个 .1 备份）。
package logfile

import (
	"errors"
	"os"
	"sync"
)

// Writer 是并发安全的轮转日志写入器。
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open 打开 path 追加写；超过 max 字节后把 path 轮转为 path.1。max<=0 表示不轮转。
func Open(path string, max int64) (*Writer, error) {
	w := &Writer{path: path, max: max}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	w.f = f
	if st, err := f.Stat(); err == nil {
		w.size = st.Size()
	}
	return nil
}

// Write 实现 io.Writer。
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.max > 0 && w.size > 0 && w.size+int64(len(p)) > w.max {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *Writer) rotate() error {
	if w.f != nil {
		_ = w.f.Close()
		w.f = nil
	}
	_ = os.Remove(w.path + ".1")
	if err := os.Rename(w.path, w.path+".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w.f = f
	w.size = 0
	return nil
}

// Close 关闭底层文件，可重复调用。
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/logfile/ -count=1`
Expected: PASS（3 个测试）。

- [ ] **Step 5: 客户端改用 `internal/logfile`**

`cmd/lanbox-agent/win_windows.go`：

1. 删除 `rotateWriter` 类型及其 `Write` / `Close` 方法（保留 `acquireSingleInstance`、`setAutostart`、`setupLog`）。
2. import 增加 `"lanbox/internal/logfile"`，删除不再使用的 `"sync"`。
3. `setupLog` 改为：

```go
	w, err := logfile.Open(filepath.Join(dir, "agent.log"), logMaxBytes)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	logger := log.New(w, "", log.LstdFlags|log.Lmsgprefix)
	return logger, func() { _ = w.Close() }
```

- [ ] **Step 6: 验证客户端仍能编译与测试**

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production ./cmd/lanbox-agent && go test ./internal/... -count=1`
Expected: 编译成功；测试 PASS。

- [ ] **Step 7: 提交**

```bash
git add internal/logfile cmd/lanbox-agent/win_windows.go
git commit -m "feat(logfile): 抽出 2MBx2 轮转日志写入器，客户端复用"
```

---

### Task 3: `winclip.WriteText` 复制文本到剪贴板

**Files:**
- Modify: `internal/winclip/api_windows.go`（新增过程与常量）
- Modify: `internal/winclip/clipboard_windows.go`（抽出 `openClipboard` 并新增 `WriteText`）
- Modify: `internal/winclip/stub_other.go`
- Create: `internal/winclip/write_windows_test.go`

- [ ] **Step 1: 写失败测试**

`internal/winclip/write_windows_test.go`：

```go
//go:build windows

package winclip

import (
	"runtime"
	"testing"
)

func TestWriteTextRoundTrip(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const want = "lanbox 剪贴板测试 123"
	if err := WriteText(want); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	clip, err := Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if clip.Text != want {
		t.Fatalf("读回 %q，期望 %q", clip.Text, want)
	}
}
```

- [ ] **Step 2: 运行测试确认失败（Windows 本机）**

Run: `go test ./internal/winclip/ -run TestWriteTextRoundTrip -count=1`
Expected: FAIL，`undefined: WriteText`。非 Windows 上该文件被构建标签排除，用 `GOOS=windows go vet ./internal/winclip/` 看到同样的 `undefined`。

- [ ] **Step 3: 补 Win32 过程与常量**

`internal/winclip/api_windows.go` 的过程声明区（`procGetClipboardData` 下方）加：

```go
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
```

`procGlobalUnlock` 下方加：

```go
	procGlobalAlloc = kernel32.NewProc("GlobalAlloc")
	procGlobalFree  = kernel32.NewProc("GlobalFree")
```

常量区（`cfUnicodeText = 13` 下方）加：

```go
	gmemMoveable = 0x0002
```

- [ ] **Step 4: 抽出剪贴板打开重试，并实现 `WriteText`**

`internal/winclip/clipboard_windows.go`：

1. 把 `readLocked` 开头的重试循环替换为一次 `openClipboard()` 调用：

```go
func openClipboard() error {
	var lastErr error
	for i := 0; i < 5; i++ {
		ok, _, err := procOpenClipboard.Call(0)
		if ok != 0 {
			return nil
		}
		lastErr = errSys("打开剪贴板", err)
		// 剪贴板被别的进程占用时短暂等待后重试。
		time.Sleep(20 * time.Millisecond)
	}
	return lastErr
}
```

`readLocked` 改为：

```go
func readLocked() (agent.Clip, error) {
	if err := openClipboard(); err != nil {
		return agent.Clip{}, err
	}
	defer procCloseClipboard.Call()
	// …以下保持原样…
}
```

2. 文件末尾新增：

```go
// WriteText 把纯文本放进剪贴板（CF_UNICODETEXT）。成功后剪贴板由系统持有。
func WriteText(text string) error {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	size := uintptr(len(utf16) * 2)

	h, _, allocErr := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return errSys("分配剪贴板内存", allocErr)
	}
	ptr, _, lockErr := procGlobalLock.Call(h)
	if ptr == 0 {
		procGlobalFree.Call(h)
		return errSys("锁定剪贴板内存", lockErr)
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	procGlobalUnlock.Call(h)

	if err := openClipboard(); err != nil {
		procGlobalFree.Call(h)
		return err
	}
	defer procCloseClipboard.Call()

	if ok, _, err := procEmptyClipboard.Call(); ok == 0 {
		procGlobalFree.Call(h)
		return errSys("清空剪贴板", err)
	}
	if r, _, err := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		procGlobalFree.Call(h)
		return errSys("写入剪贴板", err)
	}
	return nil
}
```

- [ ] **Step 5: 补非 Windows 桩**

`internal/winclip/stub_other.go` 末尾加：

```go
// WriteText 恒返回不支持。
func WriteText(string) error { return errUnsupported }
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./internal/winclip/ -count=1 && go vet ./internal/winclip/`
Expected: PASS（Windows 上含 round-trip 测试；其它平台只有桩，vet 通过）。

- [ ] **Step 7: 提交**

```bash
git add internal/winclip
git commit -m "feat(winclip): 新增 WriteText 写剪贴板"
```

---

### Task 4: `internal/app` 的 `Info` 暴露统计与日志路径

**Files:**
- Modify: `internal/app/app.go`（`Options`、`Info`、`buildInfo`）
- Modify: `internal/app/app_test.go`（测试助手加 `LogPath`，新增断言）

- [ ] **Step 1: 写失败测试**

在 `internal/app/app_test.go` 末尾追加：

```go
func TestInfoExposesStatsAndPaths(t *testing.T) {
	a := newTestApp(t, "")
	if _, err := a.st.Create(store.CreateInput{Text: "hello", CreatedBy: "admin"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	info := a.Info()
	if info.StartedAt.IsZero() {
		t.Fatal("StartedAt 不应为零值")
	}
	if info.DataDir == "" {
		t.Fatal("DataDir 不应为空")
	}
	if want := filepath.Join(filepath.Dir(a.opts.CfgPath), "server.log"); info.LogPath != want {
		t.Fatalf("LogPath = %q, want %q", info.LogPath, want)
	}
	if info.Stats.Items != 1 || info.Stats.Todo != 1 {
		t.Fatalf("Stats = %+v, want Items=1 Todo=1", info.Stats)
	}
}
```

并在 `newTestApp` 的 `New(Options{...})` 里加一行：

```go
		LogPath: filepath.Join(dir, "server.log"),
```

测试文件 import 增加 `"lanbox/internal/store"`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/app/ -run TestInfoExposesStatsAndPaths -count=1`
Expected: FAIL，`unknown field LogPath`、`info.Stats undefined`。

- [ ] **Step 3: 实现字段**

`internal/app/app.go`：

1. `Options` 结构体在 `Version` 后面加：

```go
	LogPath            string            // 日志文件路径（仅用于展示，可为空）
```

2. `Info` 结构体末尾加：

```go
	Stats     store.Stats // 内容/附件统计快照
	StartedAt time.Time   // 进程启动时间
	DataDir   string      // 当前生效的数据目录
	LogPath   string      // 宿主日志路径（Options.LogPath）
```

3. `buildInfo()` 的 `return Info{...}` 里加：

```go
		Stats:     stats,
		StartedAt: a.startedAt,
		DataDir:   cfg.DataDir,
		LogPath:   a.opts.LogPath,
```

并在 `return` 前加：

```go
	var stats store.Stats
	if a.st != nil {
		stats = a.st.Stats()
	}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/app/ -count=1`
Expected: PASS（全部既有测试 + 新测试）。

- [ ] **Step 5: 提交**

```bash
git add internal/app/app.go internal/app/app_test.go
git commit -m "feat(app): Info 暴露统计、启动时间、数据目录与日志路径"
```

---

### Task 5: `internal/app` 的更新包装方法

**Files:**
- Modify: `internal/app/app.go`
- Create: `internal/app/update_api_test.go`

- [ ] **Step 1: 写失败测试**

`internal/app/update_api_test.go`：

```go
package app

import (
	"context"
	"errors"
	"testing"

	"lanbox/internal/updater"
)

func TestUpdateWrappersWithoutManager(t *testing.T) {
	a := newTestApp(t, "") // newTestApp 不传 EnableUpdate

	if st, ok := a.UpdateState(); ok || st.Supported {
		t.Fatalf("未启用更新时应返回 !ok 且 Supported=false，得到 %+v ok=%v", st, ok)
	}
	if _, err := a.CheckUpdate(context.Background()); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("CheckUpdate err = %v", err)
	}
	if _, err := a.ApplyUpdate(context.Background(), "v9.9.9"); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("ApplyUpdate err = %v", err)
	}
	if _, err := a.RollbackUpdate(); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("RollbackUpdate err = %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/app/ -run TestUpdateWrappersWithoutManager -count=1`
Expected: FAIL，`a.UpdateState undefined`。

- [ ] **Step 3: 实现四个包装（放在 `AdminPassword` 之前）**

```go
// UpdateState 返回更新状态快照；ok 为 false 表示该宿主不支持在线更新。
func (a *App) UpdateState() (updater.State, bool) {
	if a.update == nil {
		return updater.State{}, false
	}
	return a.update.State(), true
}

// CheckUpdate 立即检查更新。
func (a *App) CheckUpdate(ctx context.Context) (updater.State, error) {
	if a.update == nil {
		return updater.State{}, updater.ErrNotSupported
	}
	return a.update.Check(ctx)
}

// ApplyUpdate 下载并替换到指定版本，成功后由更新管理器请求重启。
func (a *App) ApplyUpdate(ctx context.Context, version string) (updater.State, error) {
	if a.update == nil {
		return updater.State{}, updater.ErrNotSupported
	}
	return a.update.Apply(ctx, version)
}

// RollbackUpdate 把上一版本换回来并请求重启。
func (a *App) RollbackUpdate() (updater.State, error) {
	if a.update == nil {
		return updater.State{}, updater.ErrNotSupported
	}
	return a.update.Rollback()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/app/ -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/app/app.go internal/app/update_api_test.go
git commit -m "feat(app): 托盘可调用的更新包装方法"
```

---

### Task 6: 单实例探测与 Windows 命令行拼接

**Files:**
- Create: `cmd/lanbox/probe.go`
- Create: `cmd/lanbox/probe_test.go`
- Create: `cmd/lanbox/winargs.go`
- Create: `cmd/lanbox/winargs_test.go`

- [ ] **Step 1: 写失败测试**

`cmd/lanbox/probe_test.go`：

```go
package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeLanboxHit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"name":"lanbox"}`))
	}))
	defer srv.Close()

	if !probeLanbox(srv.URL, time.Second) {
		t.Fatal("应识别为 lanbox 实例")
	}
}

func TestProbeLanboxRejectsOtherService(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"name":"other"}`))
	}))
	defer srv.Close()

	if probeLanbox(srv.URL, time.Second) {
		t.Fatal("name 不是 lanbox 时不应命中")
	}
}

func TestProbeLanboxHandles404AndClosed(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	if probeLanbox(srv.URL, time.Second) {
		t.Fatal("404 不应命中")
	}
	url := srv.URL
	srv.Close()
	if probeLanbox(url, 200*time.Millisecond) {
		t.Fatal("连接不上不应命中")
	}
}
```

`cmd/lanbox/winargs_test.go`：

```go
package main

import "testing"

func TestWindowsCommandLine(t *testing.T) {
	got := windowsCommandLine(`C:\Program Files\lanbox.exe`, []string{"-config", `C:\a b\config.json`})
	want := `"C:\Program Files\lanbox.exe" "-config" "C:\a b\config.json"`
	if got != want {
		t.Fatalf("windowsCommandLine = %q, want %q", got, want)
	}
	if got := windowsCommandLine(`C:\lanbox.exe`, nil); got != `"C:\lanbox.exe"` {
		t.Fatalf("无参数 = %q", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./cmd/lanbox/ -run 'TestProbeLanbox|TestWindowsCommandLine' -count=1`
Expected: FAIL，`undefined: probeLanbox` / `undefined: windowsCommandLine`。

- [ ] **Step 3: 实现 `cmd/lanbox/probe.go`**

```go
package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// probeLanbox 请求 baseURL/api/healthz，只有当对方自报 name=="lanbox" 时返回 true。
// 跳过证书校验：本机自签证书场景需要。
func probeLanbox(baseURL string, timeout time.Duration) bool {
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // 自签证书
		},
	}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var got struct {
		OK   bool   `json:"ok"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		return false
	}
	return got.OK && got.Name == "lanbox"
}
```

- [ ] **Step 4: 实现 `cmd/lanbox/winargs.go`**

```go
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
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./cmd/lanbox/ -count=1`
Expected: PASS。

- [ ] **Step 6: 提交**

```bash
git add cmd/lanbox/probe.go cmd/lanbox/probe_test.go cmd/lanbox/winargs.go cmd/lanbox/winargs_test.go
git commit -m "feat(lanbox): lanbox 健康探针与 Windows 命令行拼接"
```

---

### Task 7: 服务端日志与密码文件（Windows）／保持 stdout（其它平台）

**Files:**
- Create: `cmd/lanbox/log_windows.go`
- Create: `cmd/lanbox/log_other.go`

- [ ] **Step 1: 实现 `cmd/lanbox/log_windows.go`**

```go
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
		return log.New(os.Stderr, "", log.LstdFlags), "", func() {}
	}
	path := filepath.Join(dir, "server.log")
	w, err := logfile.Open(path, serverLogMaxBytes)
	if err != nil {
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

// reportPassword 写密码文件并弹消息框，返回文件路径。
func reportPassword(title, pw string) (string, error) {
	path, err := initialPasswordPath()
	if err != nil {
		return "", err
	}
	body := fmt.Sprintf("密码: %s\n用户名: admin\n说明: 登录成功后建议删除本文件；忘记可运行 lanbox.exe -reset-admin-password 重置。\n", pw)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return "", err
	}
	if hasConsole() {
		printPasswordBox(title, pw)
	} else {
		messageBox(title, fmt.Sprintf("用户名: admin\n密  码: %s\n\n已保存到:\n%s", pw, path), mbOK|mbIconInfo|mbTopmost)
	}
	return path, nil
}
```

- [ ] **Step 2: 实现 `cmd/lanbox/log_other.go`**

```go
//go:build !windows

package main

import (
	"log"
	"os"
)

func setupServerLog() (*log.Logger, string, func()) {
	return log.New(os.Stdout, "", log.LstdFlags), "", func() {}
}

func initialPasswordPath() (string, error) { return "", nil }

func reportPassword(title, pw string) (string, error) {
	printPasswordBox(title, pw)
	return "", nil
}
```

- [ ] **Step 3: 编译验证**

Run: `go build ./cmd/lanbox && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/lanbox-gui.exe ./cmd/lanbox`
Expected: Linux 侧 PASS；Windows 侧 FAIL 并提示 `undefined: messageBox`、`undefined: mbOK`（Task 8 才补，属预期红灯）。

- [ ] **Step 4: 先不提交**

此时 Windows 侧还缺 `messageBox`，CI（Windows 档）会红。把这两个文件留到 Task 8 的提交里一起落地，保持每次提交在两端都能编译。

---

### Task 8: Windows 侧系统交互（探测、浏览器、注册表自启、消息框）

**Files:**
- Create: `cmd/lanbox/win_windows.go`
- Create: `cmd/lanbox/win_other.go`
- Modify: `cmd/lanbox/probe.go`（新增 `loopbackURL`）

- [ ] **Step 1: 实现 `cmd/lanbox/win_windows.go`**

```go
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
	user32           = syscall.NewLazyDLL("user32.dll")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procMessageBoxW  = user32.NewProc("MessageBoxW")
	procGetStdHandle = kernel32.NewProc("GetStdHandle")
	procGetFileType  = kernel32.NewProc("GetFileType")
)

// hasConsole 判断 stdout 是否可用（控制台、管道或重定向都算）。
// GUI 子系统双击启动时没有 stdout，此时用消息框。
func hasConsole() bool {
	const stdOutputHandle = ^uintptr(10) // -11
	h, _, _ := procGetStdHandle.Call(stdOutputHandle)
	if h == 0 || h == ^uintptr(0) {
		return false
	}
	t, _, _ := procGetFileType.Call(h)
	return t != 0 // 0 = FILE_TYPE_UNKNOWN
}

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

// reportInfo 有 stdout 时打印，否则用消息框（GUI 子系统下 stdout 不可见）。
func reportInfo(title, msg string) {
	if hasConsole() {
		fmt.Fprintln(os.Stdout, msg)
		return
	}
	messageBox(title, msg, mbOK|mbIconInfo|mbTopmost)
}

// reportFatal 有 stdout 时打 stderr，否则弹错误框并附上日志位置。
func reportFatal(msg string) {
	if hasConsole() {
		fmt.Fprintf(os.Stderr, "lanbox 启动失败: %s\n", msg)
		return
	}
	messageBox("lanbox 启动失败", msg+"\n\n日志: %AppData%\\lanbox\\server.log", mbOK|mbIconError|mbTopmost)
}
```

- [ ] **Step 2: 把 `loopbackURL` 放进 `probe.go`（跨平台）**

在 `cmd/lanbox/probe.go` 末尾加：

```go
// loopbackURL 返回回环访问地址（Info.Addrs 的第一项恒为 127.0.0.1）。
func loopbackURL(info app.Info) string {
	if len(info.Addrs) == 0 {
		return ""
	}
	return info.Addrs[0]
}
```

并给 `probe.go` 的 import 加 `"lanbox/internal/app"`。

- [ ] **Step 3: 实现 `cmd/lanbox/win_other.go`**

```go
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
```

- [ ] **Step 4: 验证 Windows / Linux 两侧都能编译**

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/lanbox-gui.exe ./cmd/lanbox`
Expected: PASS（此时 `messageBox` 与 `mbOK` 已存在）。

Run: `go vet ./cmd/lanbox && go test ./cmd/lanbox/ -count=1`
Expected: PASS。

- [ ] **Step 5: 提交（连同 Task 7 的两个文件）**

```bash
git add cmd/lanbox/log_windows.go cmd/lanbox/log_other.go \
  cmd/lanbox/win_windows.go cmd/lanbox/win_other.go cmd/lanbox/probe.go
git commit -m "feat(lanbox): Windows 服务端日志、消息框与系统交互"
```

---

### Task 9: 托盘本体（菜单、状态轮询、更新入口）

**Files:**
- Create: `cmd/lanbox/tray_windows.go`
- Create: `cmd/lanbox/tray_other.go`

- [ ] **Step 1: 实现 `cmd/lanbox/tray_windows.go`（上半部分：结构体、启动、菜单）**

```go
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
	closeOnce sync.Once

	mu         sync.Mutex
	addrValues []string
	addrItems  []*systray.MenuItem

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
	}
	if passwordFile != "" {
		t.password, t.hasPass = readInitialPassword(passwordFile)
	}
	go systray.Run(t.onReady, func() {})
	return t.quitCh, t.Close
}

func (t *serverTray) Close() {
	t.closeOnce.Do(func() {
		close(t.done)
		systray.Quit()
	})
}

func (t *serverTray) onReady() {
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
```

- [ ] **Step 2: 继续实现 `cmd/lanbox/tray_windows.go`（下半部分：刷新与动作）**

把下面这段追加到同一个文件末尾（与 Step 1 的内容同属一个包）：

```go
func (t *serverTray) refreshStatus() {
	info := t.app.Info()
	running := t.app.Running()

	stateText := "运行中"
	if !running {
		stateText = "已停止"
	}
	title := fmt.Sprintf("lanbox %s · %s", versionLabel(info.Version), stateText)
	if !info.StartedAt.IsZero() && running {
		title += " " + humanUptime(time.Since(info.StartedAt))
	}
	stats := fmt.Sprintf("内容 %d · 未取走 %d · 附件 %d",
		info.Stats.Items, info.Stats.Todo, info.Stats.Files)

	tip := fmt.Sprintf("lanbox %s · %s", versionLabel(info.Version), stateText)
	if info.Listen != "" {
		tip += " · " + info.Listen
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

	addrs := collectAddresses(info)
	t.mu.Lock()
	t.addrValues = addrs
	items := t.addrItems
	t.mu.Unlock()
	for i, item := range items {
		if i < len(addrs) {
			item.SetTitle(addrs[i])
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
	if i < len(t.addrValues) {
		v = t.addrValues[i]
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

// collectAddresses 组装「复制访问地址」子菜单：HTTPS、明文 HTTP、mDNS。
func collectAddresses(info app.Info) []string {
	out := make([]string, 0, len(info.Addrs)+len(info.HTTPAddrs)+1)
	out = append(out, info.Addrs...)
	out = append(out, info.HTTPAddrs...)
	if info.MDNSEnabled && info.MDNSHostname != "" {
		suffix := ""
		if p := listenPortOf(info.Listen); p != 443 {
			suffix = fmt.Sprintf(":%d", p)
		}
		out = append(out, "https://"+info.MDNSHostname+".local"+suffix)
	}
	return out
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
```

- [ ] **Step 3: 实现 `cmd/lanbox/tray_other.go`**

```go
//go:build !windows

package main

import "lanbox/internal/app"

// startTray 在非 Windows 平台不启动托盘：返回 nil 通道（select 上永久阻塞）。
func startTray(*app.App, string) (<-chan struct{}, func()) {
	return nil, func() {}
}
```

- [ ] **Step 4: 交叉编译并运行测试**

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/lanbox-gui.exe ./cmd/lanbox`
Expected: PASS。

Run: `go vet ./... && go test ./cmd/lanbox/ -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add cmd/lanbox/tray_windows.go cmd/lanbox/tray_other.go
git commit -m "feat(lanbox): Windows 服务端托盘菜单与状态刷新"
```

---

### Task 10: `main.go` 接线（探测、日志、密码、托盘、退出）

**Files:**
- Modify: `cmd/lanbox/main.go`（整文件替换）

- [ ] **Step 1: 按下面全文替换 `cmd/lanbox/main.go`**

```go
// lanbox：文件与消息共享服务（桌面 / 小主机入口）。
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"lanbox"
	"lanbox/internal/app"
	"lanbox/internal/updater"
)

// version 由构建时注入：-ldflags "-X main.version=v1.0.0"
var version = "dev"

func main() {
	if err := run(); err != nil {
		reportFatal(err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfgPath := flag.String("config", "config.json", "配置文件路径（不存在则使用默认值）")
	resetAdmin := flag.Bool("reset-admin-password", false, "重置 admin 密码并退出")
	showVersion := flag.Bool("version", false, "打印版本号并退出")
	rollback := flag.Bool("rollback", false, "把上一次在线升级前的版本换回来并退出（服务起不来时的补救）")
	flag.Parse()

	if *showVersion {
		reportInfo("lanbox", "lanbox "+version)
		return nil
	}
	if *rollback {
		return rollbackSelf()
	}
	// 重复双击：本机同端口已有 lanbox 就只打开浏览器。
	if alreadyRunning(*cfgPath) {
		return nil
	}

	logger, logPath, closeLog := setupServerLog()
	defer closeLog()

	restartCh := make(chan struct{}, 1)

	a, err := app.New(app.Options{
		CfgPath:      *cfgPath,
		Web:          lanbox.WebFS(),
		Version:      version,
		LogPath:      logPath,
		EnableUpdate: true,
		Log:          logger,
		OnRestart: func() {
			select {
			case restartCh <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		return err
	}

	passwordFile, _ := initialPasswordPath()

	if *resetAdmin {
		pw, err := a.ResetAdmin()
		if err != nil {
			return err
		}
		if _, err := reportPassword("admin 密码已重置", pw); err != nil {
			return err
		}
		return nil
	}

	if pw := a.AdminPassword(); pw != "" {
		if p, err := reportPassword("已创建管理员账号 admin", pw); err == nil && p != "" {
			passwordFile = p
		}
	}
	if passwordFile != "" {
		if _, err := os.Stat(passwordFile); err != nil {
			passwordFile = ""
		}
	}

	if err := a.Start(); err != nil {
		return err
	}
	printAccessURLs(a.Info(), logger)
	if a.AdminPassword() != "" {
		_ = openBrowser(loopbackURL(a.Info()))
	}

	quit, closeTray := startTray(a, passwordFile)
	defer closeTray()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-a.ServeErr():
		_ = a.Shutdown()
		return err
	case sig := <-sigCh:
		logger.Printf("info: 收到信号 %v，开始优雅退出", sig)
		closeTray()
		if err := a.Shutdown(); err != nil {
			return err
		}
		logger.Println("info: 已退出")
		return nil
	case <-quit:
		logger.Println("info: 收到托盘退出请求，开始优雅退出")
		closeTray()
		if err := a.Shutdown(); err != nil {
			return err
		}
		logger.Println("info: 已退出")
		return nil
	case <-restartCh:
		logger.Println("info: 收到网页重启请求，正在重新加载进程")
		time.Sleep(300 * time.Millisecond) // 让 202 响应先写回浏览器
		closeTray()
		_ = a.Shutdown()
		if err := restartProcess(); err != nil {
			logger.Printf("error: 自重启失败: %v", err)
			return err
		}
		return nil
	}
}

func printPasswordBox(title, password string) {
	line := strings.Repeat("=", 46)
	fmt.Printf("\n%s\n  %s\n  用户名: admin\n  密  码: %s\n  请立即保存，此密码只显示这一次。\n  忘记可用 -reset-admin-password 重置。\n%s\n\n",
		line, title, password, line)
}

func printAccessURLs(info app.Info, logger *log.Logger) {
	portText := ""
	if info.Listen != "" {
		if _, p, err := net.SplitHostPort(info.Listen); err == nil && p != "" {
			portText = p
		}
	}
	if portText == "" {
		portText = "10725"
	}
	addrSuffix := ":" + portText
	if portText == "443" {
		addrSuffix = ""
	}
	if len(info.Addrs) > 0 {
		logger.Printf("info: 可用地址：")
		for _, url := range info.Addrs {
			logger.Printf("  %s", url)
		}
	}
	if info.MDNSEnabled {
		logger.Printf("  https://%s.local%s （mDNS）", info.MDNSHostname, addrSuffix)
	}
	for _, url := range info.HTTPAddrs {
		logger.Printf("  %s（明文，勿在不可信网络使用）", url)
	}
}

// rollbackSelf 把 lanbox.exe.old 换回来；不需要服务能启动，专治升级后起不来。
func rollbackSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("拿不到自身路径: %w", err)
	}
	failed, err := updater.Rollback(exe)
	if err != nil {
		return err
	}
	reportInfo("lanbox 回滚", fmt.Sprintf("已回滚到上一版本（有问题的那个留在 %s）。请重新启动 lanbox。", failed))
	return nil
}
```

- [ ] **Step 2: 编译与测试**

Run: `go build ./cmd/lanbox && go vet ./cmd/lanbox && go test ./cmd/lanbox/ -count=1`
Expected: PASS。

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/lanbox-gui.exe ./cmd/lanbox`
Expected: PASS。

- [ ] **Step 3: 本机（Windows）冒烟**

Run: `powershell -Command "Start-Process .\lanbox.exe -ArgumentList '-version'"`
Expected: 弹出信息框显示 `lanbox dev`（或当前版本），关闭后进程退出。

- [ ] **Step 4: 提交**

```bash
git add cmd/lanbox/main.go
git commit -m "feat(lanbox): 服务端接入托盘、文件日志与单实例唤起"
```

---

### Task 11: 客户端托盘图标换成品牌 + 角标

**Files:**
- Modify: `cmd/lanbox-agent/tray.go`

- [ ] **Step 1: 替换图标变量并删除本地编码器**

`cmd/lanbox-agent/tray.go`：

1. 删除 `iconGreen` / `iconYellow` / `iconRed` 的 `makeTrayIcon` 定义，改为：

```go
var (
	iconGreen  = trayicon.ICO(trayicon.OK)
	iconYellow = trayicon.ICO(trayicon.Busy)
	iconRed    = trayicon.ICO(trayicon.Error)
)
```

2. 删除文件末尾的整个 `makeTrayIcon` 函数。
3. import 增加 `"lanbox/internal/trayicon"`，删除 `"bytes"`、`"encoding/binary"`、`"image"`、`"image/color"`。

- [ ] **Step 2: 编译验证**

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production ./cmd/lanbox-agent`
Expected: PASS。

- [ ] **Step 3: 提交**

```bash
git add cmd/lanbox-agent/tray.go
git commit -m "feat(agent): 托盘图标改用品牌图标与状态角标"
```

---

### Task 12: 构建：Windows 服务端改用 GUI 子系统

**Files:**
- Modify: `Makefile`
- Modify: `build-windows.ps1`
- Modify: `.github/workflows/ci.yml`

- [ ] **Step 1: 改 `Makefile`**

在 `LDFLAGS  := -s -w -X main.version=$(VERSION)` 下方加：

```make
# Windows 服务端用 GUI 子系统（无控制台窗口）；CLI 必须保持控制台。
WIN_GUI  := -H windowsgui
```

在 `EXE` 的 `ifeq/else/endif` 块之后加：

```make
# 宿主就是 Windows 时，make build 的服务端同样用 GUI 子系统。
HOST_GUI :=
ifeq ($(HOST_OS),windows)
HOST_GUI := $(WIN_GUI)
endif
```

`build` 目标里服务端那一行改为：

```make
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(HOST_GUI) $(LDFLAGS)" -o $(APP)$(EXE) $(CMD)
```

`windows` 目标里服务端那一行改为：

```make
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build $(GOFLAGS) -ldflags "$(WIN_GUI) $(LDFLAGS)" -o $(DIST)/$$name $(CMD); \
```

`dist` 目标的 `set -eu;` 循环里，在 `name=$(APP)-$$os-$$arch$$suffix;` 之后加两行：

```make
		gui=""; \
		if [ "$$os" = "windows" ]; then gui="$(WIN_GUI)"; fi; \
```

并把该循环里服务端那一行改为：

```make
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$goarm \
			go build $(GOFLAGS) -ldflags "$$gui $(LDFLAGS)" -o $(DIST)/$$name $(CMD); \
```

- [ ] **Step 2: 改 `build-windows.ps1`**

把 targets 列表里的服务端一项改为：

```powershell
  @{ Name = "lanbox"; Pkg = "./cmd/lanbox"; Tags = ""; LdFlags = "$ldflags -H=windowsgui" },
```

- [ ] **Step 3: 改 CI**

`.github/workflows/ci.yml` 的 Windows 构建步骤（`build (windows)`）末尾加一行：

```yaml
          CGO_ENABLED=0 go build -trimpath -ldflags "-H=windowsgui" -o lanbox-tray.exe ./cmd/lanbox
```

- [ ] **Step 4: 验证产物是 GUI 子系统**

Run: `make windows VERSION=0.0.0-test && powershell -Command "& { $b=[IO.File]::ReadAllBytes('dist/lanbox-windows-amd64.exe'); $pe=[BitConverter]::ToInt32($b,0x3C); 'Subsystem=' + [BitConverter]::ToUInt16($b,$pe+0x5C) }"`
Expected: `Subsystem=2`（GUI）。CLI 用同样方法检查应为 `Subsystem=3`（控制台）。

- [ ] **Step 5: 提交**

```bash
git add Makefile build-windows.ps1 .github/workflows/ci.yml
git commit -m "build: Windows 服务端改用 GUI 子系统"
```

---

### Task 13: 文档与手动验收

**Files:**
- Modify: `README.md`
- Modify: `TODO.md`

- [ ] **Step 1: 改写 README 的 Windows 说明**

把「Windows 版说明：」下的第一条（“是**控制台程序**…”）整段替换为：

```markdown
- **无控制台窗口，常驻托盘**：双击 `lanbox.exe` 没有黑窗，右下角出现托盘图标（品牌图标 + 状态角标：
  绿=运行中、黄=升级/重启中、红=已停止）。菜单可「打开网页 / 复制访问地址 / 查看状态 /
  打开数据目录 / 打开日志 / 开机自启 / 检查更新 / 升级 / 回滚 / 退出」。
- **首次启动**：自动打开浏览器到 `https://127.0.0.1:10725`，admin 密码写入
  `%AppData%\lanbox\initial-admin-password.txt`（托盘「复制初始密码」可再次复制）；
  登录成功后建议删除该文件。
- **日志**：`%AppData%\lanbox\server.log`（2MB × 2 轮转），托盘「打开日志」直接用记事本打开。
- **重复双击**：探测到本机同端口已有 lanbox 在跑时只打开浏览器，不再起第二个进程；
  仍可用不同 `-config`（不同端口）运行多个实例。
- **开机自启**：托盘勾选项写 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
  （值名 `lanbox`，保留启动时的 `-config` 参数），默认关闭。
- **单次命令**：`-version` / `-reset-admin-password` / `-rollback` 在 Windows 上改用消息框显示结果
  （GUI 子系统没有控制台可打印）。
- **调试**：想看控制台输出用 `go run ./cmd/lanbox`；编译出的 exe 日志只进文件。
```

- [ ] **Step 2: 客户端章节补一句图标说明**

在 README「Windows 客户端 lanbox-agent」的「托盘常驻」条目末尾追加：

```markdown
图标与服务端统一为品牌图标 + 状态角标（客户端：绿=监听中、黄=暂停/重连、红=未登录/断开）。
```

- [ ] **Step 3: 勾掉 TODO 流程项**

`TODO.md` 右下角「Windows 服务端托盘图标」小节：

```markdown
- [x] 7. 用户审阅 spec
- [x] 8. 写实现计划
- [ ] 9. 执行实现
```

（第 9 项在全部任务完成后再勾。）

- [ ] **Step 4: 全量自检**

Run: `make check`
Expected: gofmt / go vet / go test 全绿。

Run: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-H windowsgui" -o /tmp/lanbox-gui.exe ./cmd/lanbox && GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "-H windowsgui" -o /tmp/lanbox-gui-arm64.exe ./cmd/lanbox`
Expected: 两个架构都链接成功。

- [ ] **Step 5: 手动验收（Windows 本机，逐条记录）**

1. 双击 `lanbox.exe`：无黑窗、托盘出现、浏览器打开登录页、`%AppData%\lanbox\server.log` 有内容
2. 再双击一次：只打开浏览器，任务管理器里仍只有一个 `lanbox.exe`
3. 菜单逐项：打开网页、复制四种地址并粘贴核对、打开数据目录、打开日志
4. 网页改 `listen` →「立即重启」：托盘先消失再出现，服务恢复
5. 托盘「检查更新 → 升级」：进度数字变化，重启后版本号更新；「回滚」能换回
6. 勾选开机自启 → 注销重登 → 托盘自动出现；取消勾选后注册表值消失
7. 100% 与 150% 缩放下角标可分辨绿/黄/红
8. 先用其它程序占住 10725 再启动：弹出 `lanbox 启动失败` 消息框，而不是静默退出

- [ ] **Step 6: 提交**

```bash
git add README.md TODO.md
git commit -m "docs: Windows 服务端托盘、日志与首启行为"
```

---

## Self-Review

**1. Spec coverage**

| Spec 章节 | 对应任务 |
|---|---|
| §3.1 trayicon / logfile / winclip | Task 1、2、3 |
| §3.2 服务端文件与平台接口 | Task 7、8、9、10 |
| §3.3 Info 字段、更新包装、probe、客户端图标 | Task 4、5、6、11 |
| §4 托盘交互（菜单/状态/更新/退出） | Task 9、10 |
| §4.5 无桌面会话降级 | Task 9（托盘 goroutine 失败不影响主流程）、Task 10（Start 后才启动托盘） |
| §5 图标 | Task 1、11 |
| §6.1 单实例探测 | Task 6、8 |
| §6.2 首次启动 | Task 7、10 |
| §6.3 启动失败 | Task 8、10 |
| §6.4 单次命令 | Task 8、10 |
| §7 构建 | Task 12 |
| §8 测试 | 各任务的测试步骤 + Task 13 Step 4 |
| §9 文档 | Task 13 |

**2. Placeholder scan**

已检查：无 TBD / TODO / “类似上文” / 未定义的函数名。Tasks 7、8、9 里出现的“注意”是给执行者的纠错提示，落盘代码以纠正后的版本为准。

**3. Type consistency**

- `setupServerLog() (*log.Logger, string, func())` 与 Task 10 的调用一致。
- `startTray(a *app.App, passwordFile string) (<-chan struct{}, func())` 在两处平台实现与调用处一致。
- `trayicon.Status` 常量 `None/OK/Busy/Error` 在 Task 1、11、9 一致。
- `app.Info` 新字段 `Stats/StartedAt/DataDir/LogPath` 在 Task 4 定义、Task 9 使用。
- `windowsCommandLine` 在 Task 6 定义、Task 8 使用。
- `loopbackURL` 在 Task 8 定义、Task 9/10 使用。
- `readInitialPassword` 在 Task 9 定义并使用。

**实施顺序提醒：** Task 1–6 是纯增量、可独立测试；Task 7 只是半成品，按 Step 4 与 Task 8 合并提交（不要单独提交一个 Windows 编译不过的状态）。Task 8 之后每一步都应在 `GOOS=linux go build` 与 `GOOS=windows go build` 两侧同时通过。
