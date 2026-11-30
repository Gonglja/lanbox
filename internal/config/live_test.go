package config

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveUpdateHotAndRestartFields(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	writeFile(t, cfgPath, `{"data_dir":`+jsonPath(dir)+`}`)

	var gotPrev, gotNext Config
	applied := 0
	l, err := OpenLive(cfgPath, Hooks{Apply: func(prev, next Config) error {
		gotPrev, gotNext = prev, next
		applied++
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	desired := l.Current()
	desired.MaxTextBytes = 2048
	desired.Listen = ":9443"
	res, err := l.Update(desired)
	if err != nil {
		t.Fatalf("Update 失败: %v", err)
	}
	if applied != 1 || gotNext.MaxTextBytes != 2048 || gotPrev.MaxTextBytes == gotNext.MaxTextBytes {
		t.Fatalf("热更钩子未收到正确 prev/next: %+v -> %+v", gotPrev, gotNext)
	}
	if len(res.Applied) != 1 || res.Applied[0] != "max_text_bytes" {
		t.Fatalf("applied 不对: %+v", res.Applied)
	}
	if len(res.RestartRequired) != 1 || res.RestartRequired[0] != "listen" {
		t.Fatalf("restart_required 不对: %+v", res.RestartRequired)
	}
	if l.Current().Origins["listen"] != "web" || l.Current().Origins["max_text_bytes"] != "web" {
		t.Fatalf("来源应标为 web: %+v", l.Current().Origins)
	}

	// 清掉覆盖后应回到基线
	if _, err := l.DropWebOverride("listen"); err != nil {
		t.Fatal(err)
	}
	if l.Current().Listen != ":10725" {
		t.Fatalf("DropWebOverride 后 listen 应回到默认: %s", l.Current().Listen)
	}
}

func TestLiveRejectsInvalidValuesWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	writeFile(t, cfgPath, `{"data_dir":`+jsonPath(dir)+`}`)
	l, err := OpenLive(cfgPath, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	bad := l.Current()
	bad.MaxFilesPerItem = 0
	if _, err := l.Update(bad); err == nil {
		t.Fatal("非法值应报错")
	}
	if _, err := os.Stat(filepath.Join(dir, "webconfig.json")); !os.IsNotExist(err) {
		t.Fatal("校验失败不应落盘")
	}
}

func TestLiveRestartCooldown(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	writeFile(t, cfgPath, `{"data_dir":`+jsonPath(dir)+`}`)
	calls := 0
	now := time.Now()
	l, err := OpenLive(cfgPath, Hooks{Restart: func() { calls++ }})
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return now }
	l.cooldown = 10 * time.Second

	if !l.RequestRestart() {
		t.Fatal("首次重启应允许")
	}
	if l.RequestRestart() {
		t.Fatal("冷却期内应拒绝")
	}
	now = now.Add(11 * time.Second)
	if !l.RequestRestart() {
		t.Fatal("冷却结束后应允许")
	}
	if calls != 2 {
		t.Fatalf("Restart 钩子应调用 2 次，得到 %d", calls)
	}
}

func TestLiveLockedKeys(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	// 配置文件里写了别的 listen/data_dir，Lock 之后必须被覆盖。
	writeFile(t, cfgPath, `{"listen":":9443","data_dir":`+jsonPath(dir)+`}`)
	lockedData := filepath.Join(dir, "app-data")

	l, err := OpenLive(cfgPath, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	l.Lock(map[string]string{"listen": ":8443", "data_dir": lockedData, "max_file_size_mb": "512"})

	if got := l.Current().Listen; got != ":8443" {
		t.Fatalf("Lock 后当前 listen 未生效: %q", got)
	}
	if got := l.Current().DataDir; got != lockedData {
		t.Fatalf("Lock 后当前 data_dir 未生效: %q", got)
	}
	if got := l.BaselineConfig().Listen; got != ":8443" {
		t.Fatalf("基线也应被锁覆盖，得到 %q", got)
	}

	// 网页改被锁字段 → 明确报错且不生效
	desired := l.Current()
	desired.Listen = ":9443"
	if _, err := l.Update(desired); !errors.Is(err, ErrLocked) {
		t.Fatalf("期望 ErrLocked，得到 %v", err)
	}
	if got := l.Current().Listen; got != ":8443" {
		t.Fatalf("被拒的更新不应生效: %q", got)
	}

	// 未锁字段仍可改，且锁字段在热更后不漂移
	desired = l.Current()
	desired.MaxFilesPerItem = 42
	if _, err := l.Update(desired); err != nil {
		t.Fatalf("未锁字段应可更新: %v", err)
	}
	if got := l.Current().MaxFilesPerItem; got != 42 {
		t.Fatalf("max_files_per_item 未生效: %d", got)
	}
	if got := l.Current().Listen; got != ":8443" {
		t.Fatalf("热更后锁字段漂移: %q", got)
	}

	// 网页覆盖文件必须落在被锁的 data_dir 里（Android 上默认 ./data 不可写）
	if _, webPath := l.Paths(); webPath != filepath.Join(lockedData, "webconfig.json") {
		t.Fatalf("webPath 应跟随锁定的 data_dir，得到 %q", webPath)
	}

	// 恢复默认不能清掉锁字段
	if _, err := l.DropWebOverride("listen"); err != nil {
		t.Fatalf("DropWebOverride 失败: %v", err)
	}
	if got := l.Current().Listen; got != ":8443" {
		t.Fatalf("DropWebOverride 后锁字段丢失: %q", got)
	}
}

func TestHTTPListenOverrideAndRestart(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	writeFile(t, cfgPath, `{"data_dir":`+jsonPath(dir)+`}`)
	l, err := OpenLive(cfgPath, Hooks{})
	if err != nil {
		t.Fatalf("OpenLive 失败: %v", err)
	}

	desired := l.Current()
	desired.HTTPListen = "127.0.0.1:0"
	res, err := l.Update(desired)
	if err != nil {
		t.Fatalf("Update 失败: %v", err)
	}
	if len(res.RestartRequired) != 1 || res.RestartRequired[0] != "http_listen" {
		t.Fatalf("http_listen 应需要重启，得到 %+v", res)
	}
	if got := l.Current().HTTPListen; got != "127.0.0.1:0" {
		t.Fatalf("当前配置未更新: %q", got)
	}
	raw, err := os.ReadFile(WebConfigPath(l.Current()))
	if err != nil {
		t.Fatalf("读覆盖文件失败: %v", err)
	}
	if !strings.Contains(string(raw), `"http_listen": "127.0.0.1:0"`) {
		t.Fatalf("覆盖文件未写入 http_listen: %s", raw)
	}

	// 与 listen 同端口必须被拒绝（Validate 兜住）。
	bad := l.Current()
	bad.HTTPListen = bad.Listen
	if _, err := l.Update(bad); err == nil {
		t.Fatal("http_listen 与 listen 同端口应报错")
	}

	// 端口已被占用时返回 ErrListenUnavailable。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := l.Current()
	busy.HTTPListen = ln.Addr().String()
	if _, err := l.Update(busy); !errors.Is(err, ErrListenUnavailable) {
		t.Fatalf("端口被占用应返回 ErrListenUnavailable，得到 %v", err)
	}
}
