package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeVersion(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		changed bool
	}{
		{"1.2.3", "1.2.3", false},
		{"v1.2.3", "1.2.3", false},
		{"v1.2.3-4-gabc123-dirty", "1.2.3", true},
		{"2.1.3-beta", "2.1.3", true},
		{"dev", "0.0.0", true},
		{"", "0.0.0", true},
	}
	for _, c := range cases {
		got, changed := normalizeVersion(c.in)
		if got != c.want || changed != c.changed {
			t.Errorf("normalizeVersion(%q) = (%q, %v)，期望 (%q, %v)", c.in, got, changed, c.want, c.changed)
		}
	}
}

func TestCheckBinary(t *testing.T) {
	dir := t.TempDir()
	x86 := filepath.Join(dir, "x86")
	arm := filepath.Join(dir, "arm")
	writeFakeELF(t, x86, 0x3e)
	writeFakeELF(t, arm, 0xb7)

	if err := checkBinary(x86, "x86"); err != nil {
		t.Fatalf("x86 二进制应通过: %v", err)
	}
	if err := checkBinary(arm, "arm"); err != nil {
		t.Fatalf("arm 二进制应通过: %v", err)
	}
	if err := checkBinary(x86, "arm"); err == nil {
		t.Fatal("把 amd64 二进制打进 arm 包应该报错")
	}
	if err := checkBinary(x86, "all"); err != nil {
		t.Fatalf("platform=all 不校验架构: %v", err)
	}

	exe := filepath.Join(dir, "lanbox.exe")
	if err := os.WriteFile(exe, []byte("MZ\x90\x00"+strings.Repeat("\x00", 60)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkBinary(exe, "x86"); err == nil {
		t.Fatal("Windows exe 应该被拒绝")
	}
}

func TestGenerateIcons(t *testing.T) {
	dir := t.TempDir()
	if err := generateIcons(dir); err != nil {
		t.Fatalf("generateIcons: %v", err)
	}
	for _, c := range []struct {
		name string
		size int
	}{
		{"ICON.PNG", 64},
		{"ICON_256.PNG", 256},
		{filepath.Join("app", "ui", "images", "icon_64.png"), 64},
		{filepath.Join("app", "ui", "images", "icon_256.png"), 256},
	} {
		f, err := os.Open(filepath.Join(dir, c.name))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatalf("%s 解码失败: %v", c.name, err)
		}
		if cfg.Width != c.size || cfg.Height != c.size {
			t.Errorf("%s 尺寸 %dx%d，期望 %dx%d", c.name, cfg.Width, cfg.Height, c.size, c.size)
		}
	}
}

func TestBuildLayout(t *testing.T) {
	tmpl := makeTemplate(t)
	bin := filepath.Join(t.TempDir(), "lanbox")
	writeFakeELF(t, bin, 0x3e)
	out := filepath.Join(t.TempDir(), "dist", "lanbox-fpk-x86.fpk")

	res, err := Build(Options{
		Template: tmpl,
		Bin:      bin,
		Platform: "x86",
		Version:  "v1.2.3-4-gabc123-dirty",
		Out:      out,
		Epoch:    time.Unix(1700000000, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if res.Version != "1.2.3" {
		t.Errorf("归一后的版本 = %q，期望 1.2.3", res.Version)
	}

	outer := readTarGz(t, out)
	for _, name := range []string{
		"app.tgz", "cmd/main", "config/privilege", "config/resource",
		"ICON.PNG", "ICON_256.PNG", "manifest", "wizard/install",
	} {
		if _, ok := outer[name]; !ok {
			t.Errorf("fpk 里缺少 %s（现有 %v）", name, keys(outer))
		}
	}
	if outer["ICON.PNG"].mode&0o111 != 0 {
		t.Error("ICON.PNG 不该有可执行位")
	}
	if outer["cmd/main"].mode&0o111 == 0 {
		t.Error("cmd/main 应该保留可执行位")
	}

	manifest := string(outer["manifest"].data)
	if !strings.Contains(manifest, "version = 1.2.3\n") {
		t.Errorf("manifest 版本没替换：\n%s", manifest)
	}
	if !strings.Contains(manifest, "platform = x86\n") {
		t.Errorf("manifest 平台没替换：\n%s", manifest)
	}
	if strings.Contains(manifest, "@VERSION@") || strings.Contains(manifest, "@PLATFORM@") {
		t.Errorf("manifest 还有未替换的占位符：\n%s", manifest)
	}

	appTGZ, ok := outer["app.tgz"].data, outer["app.tgz"].data != nil
	if !ok {
		t.Fatal("缺少 app.tgz")
	}
	inner := readTarGzBytes(t, appTGZ)
	for _, name := range []string{
		"lanbox", "ui/config", "ui/images/icon_64.png", "ui/images/icon_256.png",
		"config/privilege", "config/resource",
	} {
		if _, ok := inner[name]; !ok {
			t.Errorf("app.tgz 里缺少 %s（现有 %v）", name, keys(inner))
		}
	}
	if inner["lanbox"].mode&0o111 == 0 {
		t.Error("app.tgz 里的 lanbox 应该可执行")
	}
	if !bytes.HasPrefix(inner["lanbox"].data, []byte{0x7f, 'E', 'L', 'F'}) {
		t.Error("app.tgz 里的 lanbox 不是原始 ELF")
	}
	if inner["ui/config"].mode&0o111 != 0 {
		t.Error("ui/config 不该有可执行位")
	}

	sum := md5.Sum(appTGZ)
	want := "checksum              = " + hex.EncodeToString(sum[:])
	if !strings.Contains(manifest, want) {
		t.Errorf("manifest 缺少 app.tgz 的 MD5：期望 %q\n%s", want, manifest)
	}
}

func TestStageForFnpack(t *testing.T) {
	tmpl := makeTemplate(t)
	bin := filepath.Join(t.TempDir(), "lanbox")
	writeFakeELF(t, bin, 0x3e)
	stage := filepath.Join(t.TempDir(), "stage")

	v, err := Stage(Options{Template: tmpl, Bin: bin, Platform: "x86", Version: "1.2.3"}, stage)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if v != "1.2.3" {
		t.Errorf("版本 = %q", v)
	}
	for _, rel := range []string{"manifest", "cmd/main", "app/lanbox", "app/ui/config", "ICON.PNG"} {
		if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(rel))); err != nil {
			t.Errorf("暂存目录缺少 %s: %v", rel, err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(stage, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "version = 1.2.3") {
		t.Errorf("manifest 没替换版本：\n%s", manifest)
	}
	// 非空目录应拒绝，避免误把旧文件混进包。
	if _, err := Stage(Options{Template: tmpl, Bin: bin, Platform: "x86", Version: "1.2.3"}, stage); err == nil {
		t.Error("暂存到非空目录应该报错")
	}
}

func TestBuildRejectsArchMismatch(t *testing.T) {
	tmpl := makeTemplate(t)
	bin := filepath.Join(t.TempDir(), "lanbox-arm")
	writeFakeELF(t, bin, 0xb7)

	_, err := Build(Options{
		Template: tmpl,
		Bin:      bin,
		Platform: "x86",
		Version:  "1.2.3",
		Out:      filepath.Join(t.TempDir(), "x.fpk"),
	})
	if err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("期望架构不匹配错误，得到 %v", err)
	}
}

func TestBuildDevVersionFallsBack(t *testing.T) {
	tmpl := makeTemplate(t)
	bin := filepath.Join(t.TempDir(), "lanbox")
	writeFakeELF(t, bin, 0x3e)
	out := filepath.Join(t.TempDir(), "x.fpk")

	res, err := Build(Options{
		Template: tmpl, Bin: bin, Platform: "x86", Version: "dev", Out: out,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if res.Version != "0.0.0" {
		t.Errorf("dev 版本应归一到 0.0.0，得到 %q", res.Version)
	}
}

// ---------- 测试辅助 ----------

func makeTemplate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"manifest":         "appname = lanbox\nversion = @VERSION@\nplatform = @PLATFORM@\n",
		"config/privilege": `{"defaults":{"run-as":"package"}}` + "\n",
		"config/resource":  "{}\n",
		"cmd/main":         "#!/bin/bash\nexit 0\n",
		"app/ui/config":    "{}\n",
		"wizard/install":   "[]\n",
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := generateIcons(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFakeELF(t *testing.T, path string, machine uint16) {
	t.Helper()
	buf := make([]byte, 64)
	copy(buf, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(buf[18:20], machine)
	if err := os.WriteFile(path, buf, 0o755); err != nil {
		t.Fatal(err)
	}
}

type tarEntry struct {
	mode int64
	data []byte
}

func readTarGz(t *testing.T, path string) map[string]tarEntry {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return readTarGzFrom(t, f)
}

func readTarGzBytes(t *testing.T, b []byte) map[string]tarEntry {
	t.Helper()
	return readTarGzFrom(t, bytes.NewReader(b))
}

func readTarGzFrom(t *testing.T, r io.Reader) map[string]tarEntry {
	t.Helper()
	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]tarEntry{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(hdr.Name, "/")
		if hdr.Typeflag == tar.TypeDir {
			out[name] = tarEntry{mode: hdr.Mode}
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = tarEntry{mode: hdr.Mode, data: data}
	}
	return out
}

func keys(m map[string]tarEntry) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
