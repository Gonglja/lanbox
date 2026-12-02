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
