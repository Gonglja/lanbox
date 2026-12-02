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
