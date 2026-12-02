package trayicon

import (
	"encoding/binary"
	"testing"
)

func TestICOLayoutAndSizes(t *testing.T) {
	data := ICO()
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
		if got := int(int32(binary.LittleEndian.Uint32(data[offset:]))); got != 40 {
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

// 图标只用灰度（近黑方块 + 白线），不应出现彩色像素。
func TestRenderIsGrayscale(t *testing.T) {
	img := Render(32)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			if r != g || g != bl {
				t.Fatalf("(%d,%d) 出现彩色像素 r=%d g=%d b=%d", x, y, r, g, bl)
			}
		}
	}
}

func TestRenderSizes(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 64} {
		img := Render(size)
		if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("Render(%d) 尺寸 = %v", size, img.Bounds())
		}
	}
}
