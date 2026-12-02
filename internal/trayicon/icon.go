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

// DefaultSizes 是托盘 ICO 默认包含的尺寸（100% / 125% / 150% / 200% DPI）。
func DefaultSizes() []int { return []int{16, 20, 24, 32} }

// Render 返回指定边长的品牌图标。
func Render(size int) image.Image {
	if size <= 0 {
		size = 16
	}
	const ss = 4
	n := size * ss
	buf := image.NewRGBA(image.Rect(0, 0, n, n))
	drawBase(buf, n)
	return downsample(buf, size, ss)
}

// ICO 把若干个尺寸渲染并打包成一个 ICO；sizes 为空时用 DefaultSizes。
func ICO(sizes ...int) []byte {
	if len(sizes) == 0 {
		sizes = DefaultSizes()
	}
	imgs := make([]*image.RGBA, len(sizes))
	for i, s := range sizes {
		imgs[i] = toRGBA(Render(s))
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
		buf.WriteByte(0)                                    // color count
		buf.WriteByte(0)                                    // reserved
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
