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
