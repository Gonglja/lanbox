package trayicon

import (
	"encoding/binary"
	"image"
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
