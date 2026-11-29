// Command buildfpk 把 Linux 版 lanbox 打包成飞牛 fnOS 的 .fpk 安装包。
//
// fpk 本质是两层 tar.gz：
//
//	lanbox.fpk            gzip(tar)
//	├── manifest          key=value 形式的应用元数据
//	├── ICON.PNG          64x64 包图标
//	├── ICON_256.PNG      256x256 包图标
//	├── app.tgz           gzip(tar)，解包后就是 target/ 的内容（二进制 + ui/）
//	├── cmd/              生命周期脚本（main / install_* / upgrade_* / …）
//	├── config/           privilege、resource
//	└── wizard/           安装向导（可选）
//
// 这里按官方 fnpack 1.2.3 的无签名格式生成，不依赖 fnpack、不需要证书，
// 产出的包可以在应用中心「手动安装」（适合本地/内网分发）。要上架应用中心
// 仍需官方 fnpack + 开发者证书重新签名。
//
// 用法：
//
//	go run ./tools/buildfpk -bin dist/lanbox-linux-amd64 -platform x86 \
//	    -version 1.2.3 -out dist/lanbox-fpk-x86.fpk
//	go run ./tools/buildfpk -icons deploy/fpk   # 重新生成模板里的图标
//
// 上架应用中心（需要官方 fnpack + 开发者证书）时，-stage 只准备暂存目录：
//
//	go run ./tools/buildfpk -stage dist/fpk-x86 -bin dist/lanbox-linux-amd64 \
//	    -platform x86 -version 1.2.3
//	fnpack build --directory dist/fpk-x86 --key developer.key --cert developer.crt
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// appName 是 fpk 里的应用标识；目录、用户组和入口 ID 都以它为前缀。
const appName = "lanbox"

// semverPrefix 只取版本号的前三段：fnOS 应用中心只接受 x.y.z。
var semverPrefix = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

func main() {
	template := flag.String("template", filepath.Join("deploy", "fpk"), "fpk 模板目录")
	bin := flag.String("bin", "", "要打进包的 Linux 版 lanbox 可执行文件")
	platform := flag.String("platform", "x86", "manifest platform：x86、arm 或 all")
	version := flag.String("version", "", "版本号（只取 x.y.z，其余归一到 0.0.0）")
	out := flag.String("out", "", "输出 .fpk 路径")
	stage := flag.String("stage", "", "只把模板 + 二进制准备到该目录，不生成 fpk（供官方 fnpack 签名打包）")
	icons := flag.Bool("icons", false, "只重新生成模板里的图标后退出")
	flag.Parse()

	if *icons {
		if err := generateIcons(*template); err != nil {
			fmt.Fprintf(os.Stderr, "生成图标失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("已更新 %s 下的 ICON.PNG / ICON_256.PNG / app/ui/images/*.png\n", *template)
		return
	}

	if *stage != "" {
		if *bin == "" {
			fmt.Fprintln(os.Stderr, "用法: buildfpk -stage <目录> -bin <linux 二进制> -platform <x86|arm|all> -version <x.y.z>")
			os.Exit(2)
		}
		v, err := Stage(Options{Template: *template, Bin: *bin, Platform: *platform, Version: *version}, *stage)
		if err != nil {
			fmt.Fprintf(os.Stderr, "准备暂存目录失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("已准备 %s（manifest version %s），可交给 fnpack build --directory %s 签名打包\n", *stage, v, *stage)
		return
	}

	if *bin == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "用法: buildfpk -bin <linux 二进制> -platform <x86|arm|all> -version <x.y.z> -out <x.fpk>")
		flag.PrintDefaults()
		os.Exit(2)
	}

	res, err := Build(Options{
		Template: *template,
		Bin:      *bin,
		Platform: *platform,
		Version:  *version,
		Out:      *out,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "打包失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s（%s，manifest version %s，sha256 %s）\n",
		res.Path, humanBytes(res.Size), res.Version, res.SHA256[:16])
}

// Options 是 Build 的输入。
type Options struct {
	Template string    // 模板目录（含 manifest、cmd/、config/、app/ui/、图标）
	Bin      string    // Linux 二进制路径
	Platform string    // x86 / arm / all
	Version  string    // 任意版本字符串，会归一到 x.y.z
	Out      string    // 输出路径
	Epoch    time.Time // 归档时间戳；零值表示当前时间
}

// Result 是 Build 的产物摘要。
type Result struct {
	Path    string
	Size    int64
	SHA256  string
	Version string
}

// Build 校验模板与二进制，然后在临时目录里组装并写出 .fpk。
func Build(opt Options) (Result, error) {
	var res Result

	tmp, err := os.MkdirTemp("", "lanbox-fpk-")
	if err != nil {
		return res, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmp)

	stage := filepath.Join(tmp, "stage")
	version, err := prepare(opt, stage)
	if err != nil {
		return res, err
	}
	epoch := opt.Epoch
	if epoch.IsZero() {
		epoch = time.Now()
	}

	inner := filepath.Join(tmp, "app.tgz")
	if err := writeAppTGZ(tmp, inner, epoch); err != nil {
		return res, err
	}

	out := opt.Out
	if !filepath.IsAbs(out) {
		abs, err := filepath.Abs(out)
		if err != nil {
			return res, err
		}
		out = abs
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return res, fmt.Errorf("创建输出目录失败: %w", err)
	}
	if err := writeFPK(tmp, inner, out, epoch); err != nil {
		return res, err
	}

	data, err := os.ReadFile(out)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256(data)
	res = Result{Path: out, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Version: version}
	return res, nil
}

// Stage 只准备一个可以直接交给官方 fnpack 的目录（用于签名上架），不生成 fpk。
func Stage(opt Options, dir string) (string, error) {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return "", fmt.Errorf("暂存目录 %s 不是空的", dir)
	}
	return prepare(opt, dir)
}

// prepare 校验输入并把模板 + 二进制铺到 stage，返回归一后的版本号。
func prepare(opt Options, stage string) (string, error) {
	platform := strings.ToLower(strings.TrimSpace(opt.Platform))
	switch platform {
	case "x86", "arm", "all":
	default:
		return "", fmt.Errorf("platform 只能是 x86、arm 或 all，得到 %q", opt.Platform)
	}
	if err := validateTemplate(opt.Template); err != nil {
		return "", err
	}
	if err := checkBinary(opt.Bin, platform); err != nil {
		return "", err
	}

	version, changed := normalizeVersion(opt.Version)
	if changed {
		fmt.Fprintf(os.Stderr, "warn: 版本 %q 不是 x.y.z，manifest 用 %s\n", opt.Version, version)
	}
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return "", fmt.Errorf("创建暂存目录失败: %w", err)
	}
	if err := copyTemplate(opt.Template, stage); err != nil {
		return "", err
	}
	if err := replaceInFile(filepath.Join(stage, "manifest"), map[string]string{
		"@VERSION@":  version,
		"@PLATFORM@": platform,
		"@APPNAME@":  appName,
	}); err != nil {
		return "", err
	}
	if err := copyFile(opt.Bin, filepath.Join(stage, "app", appName), 0o755); err != nil {
		return "", fmt.Errorf("复制二进制失败: %w", err)
	}
	return version, nil
}

// validateTemplate 检查官方 fnpack 会卡住的那几项，提前给出可读的错误。
func validateTemplate(dir string) error {
	mustFile := []string{
		"manifest",
		"ICON.PNG",
		"ICON_256.PNG",
		"cmd/main",
		"config/privilege",
		"config/resource",
		"app/ui/config",
	}
	for _, rel := range mustFile {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("模板缺少文件 %s", filepath.Join(dir, filepath.FromSlash(rel)))
		}
	}
	for _, rel := range []string{"app", "cmd", "config"} {
		p := filepath.Join(dir, rel)
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			return fmt.Errorf("模板缺少目录 %s", p)
		}
	}
	return nil
}

// checkBinary 确认输入是 Linux ELF，且机器架构和 platform 对得上，
// 避免把 Windows 的 lanbox.exe 或 amd64 二进制打进 arm 包。
func checkBinary(path, platform string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开二进制失败: %w", err)
	}
	defer f.Close()
	var hdr [20]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return fmt.Errorf("读取二进制头失败: %w", err)
	}
	if !bytes.Equal(hdr[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return fmt.Errorf("%s 不是 Linux ELF（是不是打成了 Windows exe？）", path)
	}
	machine := binary.LittleEndian.Uint16(hdr[18:20])
	want := map[string]uint16{"x86": 0x3e, "arm": 0xb7} // x86-64 / aarch64
	if m, ok := want[platform]; ok && machine != m {
		return fmt.Errorf("%s 的 ELF 架构是 0x%x，与 platform=%s 不匹配", path, machine, platform)
	}
	return nil
}

// normalizeVersion 把 git describe 之类的版本归一到 x.y.z；解析不了用 0.0.0。
func normalizeVersion(s string) (version string, changed bool) {
	raw := strings.TrimSpace(s)
	m := semverPrefix.FindStringSubmatch(raw)
	if m == nil {
		return "0.0.0", raw != "0.0.0"
	}
	v := m[1] + "." + m[2] + "." + m[3]
	core := strings.TrimPrefix(strings.TrimPrefix(raw, "v"), "V")
	return v, core != v
}

// copyTemplate 把模板目录原样复制到 stage，并统一权限。
func copyTemplate(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		mode := os.FileMode(0o644)
		if isScript(rel) {
			mode = 0o755
		}
		return copyFile(p, target, mode)
	})
}

// isScript 判断模板里的文件安装后要不要保留可执行位。
func isScript(rel string) bool {
	slash := filepath.ToSlash(rel)
	return strings.HasPrefix(slash, "cmd/")
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

func replaceInFile(path string, pairs map[string]string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(b)
	for k, v := range pairs {
		s = strings.ReplaceAll(s, k, v)
	}
	return os.WriteFile(path, []byte(s), 0o644)
}

// attachChecksum 按官方 fnpack 的约定，把 app.tgz 的 MD5 写进 manifest 的
// checksum 字段（安装器会用它校验载荷）。
func attachChecksum(manifestPath, innerPath string) error {
	data, err := os.ReadFile(innerPath)
	if err != nil {
		return err
	}
	sum := md5.Sum(data)
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(string(manifest), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "checksum") {
			continue
		}
		kept = append(kept, line)
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	out += fmt.Sprintf("\nchecksum              = %s\n", hex.EncodeToString(sum[:]))
	return os.WriteFile(manifestPath, []byte(out), 0o644)
}

// writeAppTGZ 生成 app.tgz：app/ 的内容平铺到 target/，再把 config/ 附在后面
// （与 fnpack 的输出保持一致：config 在 fpk 根目录和 app.tgz 里各有一份）。
func writeAppTGZ(tmp, out string, epoch time.Time) error {
	stage := filepath.Join(tmp, "stage")
	var entries []entry
	appEntries, err := walkEntries(filepath.Join(stage, "app"), "")
	if err != nil {
		return err
	}
	entries = append(entries, appEntries...)
	entries = append(entries, entry{name: "config/", mode: 0o755, isDir: true})
	configEntries, err := walkEntries(filepath.Join(stage, "config"), "config")
	if err != nil {
		return err
	}
	entries = append(entries, configEntries...)
	// 同目录下可能混入 CONFIG 的大小写变体，统一排序保证可复现。
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	return writeTarGz(out, entries, epoch)
}

// writeFPK 生成外层 fpk：app.tgz + cmd/ + config/ + 图标 + manifest + wizard/。
func writeFPK(tmp, inner, out string, epoch time.Time) error {
	stage := filepath.Join(tmp, "stage")
	fi, err := os.Stat(inner)
	if err != nil {
		return err
	}
	if err := attachChecksum(filepath.Join(stage, "manifest"), inner); err != nil {
		return err
	}
	entries := []entry{{name: "app.tgz", mode: 0o644, size: fi.Size(), src: inner}}

	for _, part := range []struct{ dir, prefix string }{
		{"cmd", "cmd"},
		{"config", "config"},
	} {
		entries = append(entries, entry{name: part.prefix + "/", mode: 0o755, isDir: true})
		es, err := walkEntries(filepath.Join(stage, part.dir), part.prefix)
		if err != nil {
			return err
		}
		entries = append(entries, es...)
	}
	for _, name := range []string{"ICON.PNG", "ICON_256.PNG", "manifest"} {
		p := filepath.Join(stage, name)
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		entries = append(entries, entry{name: name, mode: 0o644, size: st.Size(), src: p})
	}
	wiz := filepath.Join(stage, "wizard")
	if st, err := os.Stat(wiz); err == nil && st.IsDir() {
		entries = append(entries, entry{name: "wizard/", mode: 0o755, isDir: true})
		es, err := walkEntries(wiz, "wizard")
		if err != nil {
			return err
		}
		entries = append(entries, es...)
	}

	// 先写临时文件再 rename，避免中断时留下半个 fpk。
	tmpOut := out + ".tmp"
	if err := writeTarGz(tmpOut, entries, epoch); err != nil {
		os.Remove(tmpOut)
		return err
	}
	if err := os.Chmod(tmpOut, 0o644); err != nil {
		os.Remove(tmpOut)
		return err
	}
	if err := os.Rename(tmpOut, out); err != nil {
		os.Remove(tmpOut)
		return err
	}
	return nil
}

type entry struct {
	name  string // 归档内路径，斜杠分隔
	mode  int64
	size  int64
	src   string // 普通文件来源；目录为空
	isDir bool
}

// walkEntries 把 dir 下的内容转成归档条目，prefix 非空时加在路径前面。
func walkEntries(dir, prefix string) ([]entry, error) {
	var out []entry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		name := rel
		if prefix != "" {
			name = prefix + "/" + rel
		}
		if d.IsDir() {
			out = append(out, entry{name: name + "/", mode: 0o755, isDir: true})
			return nil
		}
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if strings.HasPrefix(name, "cmd/") || name == appName {
			mode = 0o755
		}
		out = append(out, entry{name: name, mode: mode, size: st.Size(), src: p})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// writeTarGz 按条目顺序写出 gzip(tar)。
func writeTarGz(path string, entries []entry, epoch time.Time) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		f.Close()
		return err
	}
	gz.Name = filepath.Base(path)
	gz.ModTime = epoch
	tw := tar.NewWriter(gz)

	writeErr := func() error {
		for _, e := range entries {
			hdr := &tar.Header{
				Name:     strings.TrimSuffix(e.name, "/"),
				Mode:     e.mode,
				ModTime:  epoch,
				Typeflag: tar.TypeReg,
				Format:   tar.FormatGNU,
			}
			if e.isDir {
				hdr.Name = strings.TrimSuffix(e.name, "/") + "/"
				hdr.Typeflag = tar.TypeDir
				hdr.Size = 0
				if err := tw.WriteHeader(hdr); err != nil {
					return err
				}
				continue
			}
			hdr.Size = e.size
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			in, err := os.Open(e.src)
			if err != nil {
				return err
			}
			if _, err := io.CopyN(tw, in, e.size); err != nil {
				in.Close()
				if errors.Is(err, io.EOF) {
					return fmt.Errorf("%s 在打包期间变小了", e.src)
				}
				return err
			}
			if err := in.Close(); err != nil {
				return err
			}
		}
		return tw.Close()
	}()
	if writeErr != nil {
		gz.Close()
		f.Close()
		return writeErr
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ---------- 图标 ----------

// generateIcons 重新生成包图标和桌面入口图标。
//
// 设计与 web/favicon.svg 一致：近黑圆角方块 + 两条白色圆头横线。
// 256 和 64 分别用 4 倍超采样画，避免小尺寸锯齿。
func generateIcons(dir string) error {
	iconDir := filepath.Join(dir, "app", "ui", "images")
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		return err
	}
	pairs := []struct {
		pkgName   string
		entryName string
		size      int
	}{
		{"ICON.PNG", "icon_64.png", 64},
		{"ICON_256.PNG", "icon_256.png", 256},
	}
	for _, p := range pairs {
		img := renderIcon(p.size)
		if err := writePNG(filepath.Join(dir, p.pkgName), img); err != nil {
			return err
		}
		if err := writePNG(filepath.Join(iconDir, p.entryName), img); err != nil {
			return err
		}
	}
	return nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func renderIcon(size int) image.Image {
	const ss = 4
	n := size * ss
	buf := image.NewRGBA(image.Rect(0, 0, n, n))

	// 圆角方块：留 4% 外边距，圆角半径 23%。
	inset := float64(n) * 0.04
	radius := float64(n) * 0.23
	x0, y0, x1, y1 := inset, inset, float64(n)-inset, float64(n)-inset
	top := color.RGBA{0x22, 0x22, 0x22, 0xff}
	bottom := color.RGBA{0x0c, 0x0c, 0x0c, 0xff}
	fg := color.RGBA{0xf7, 0xf7, 0xf7, 0xff}

	// 两条横线：比例照搬 favicon.svg（32 视图里的 9→23 / 9→18、y 12.5 / 19.5、粗 2.4）。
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

	// 盒式降采样。
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					c := buf.RGBAAt(x*ss+dx, y*ss+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(r / (ss * ss)),
				G: uint8(g / (ss * ss)),
				B: uint8(b / (ss * ss)),
				A: uint8(a / (ss * ss)),
			})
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
