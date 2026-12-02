package app

import (
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"lanbox/internal/config"
	"lanbox/internal/store"
)

// newTestApp 在临时目录里装配一个只监听回环的实例。
func newTestApp(t *testing.T, cfgJSON string) *App {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if cfgJSON == "" {
		cfgJSON = `{"mdns":{"enabled":false}}`
	}
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	web := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>ok</html>")}}
	a, err := New(Options{
		CfgPath: cfgPath,
		Web:     web,
		Version: "test",
		LogPath: filepath.Join(dir, "server.log"),
		Log:     log.New(io.Discard, "", 0),
		Locked: map[string]string{
			"listen":   "127.0.0.1:0",
			"data_dir": filepath.Join(dir, "app-data"),
		},
		AllowLoopbackLogin: true,
	})
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	return a
}

func TestStartStopReleasesPort(t *testing.T) {
	a := newTestApp(t, "")
	if err := a.Start(); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	info := a.Info()
	if len(info.Addrs) == 0 || !strings.HasPrefix(info.Addrs[0], "https://127.0.0.1:") {
		t.Fatalf("Addrs 首行应是回环地址: %v", info.Addrs)
	}
	addr := strings.TrimPrefix(info.Addrs[0], "https://")
	if err := a.Shutdown(); err != nil {
		t.Fatalf("Shutdown 失败: %v", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("Shutdown 后端口仍被占用: %v", err)
	}
	_ = ln.Close()
	if a.Running() {
		t.Fatal("Shutdown 后 Running 应为 false")
	}
}

func TestStartTwiceIsIdempotent(t *testing.T) {
	a := newTestApp(t, "")
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	first := a.Info().Addrs
	if err := a.Start(); err != nil {
		t.Fatalf("重复 Start 不应报错: %v", err)
	}
	if got := a.Info().Addrs; len(got) != len(first) || got[0] != first[0] {
		t.Fatalf("重复 Start 不应换端口: %v -> %v", first, got)
	}
	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(); err != nil {
		t.Fatalf("重复 Shutdown 不应报错: %v", err)
	}
}

func TestLockedFieldsWin(t *testing.T) {
	a := newTestApp(t, `{"listen":":9443","data_dir":"./x","mdns":{"enabled":false}}`)
	info := a.Info()
	if info.Listen != "127.0.0.1:0" {
		t.Fatalf("listen 应被 Lock 覆盖，得到 %q", info.Listen)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.Info().Addrs[0], "https://127.0.0.1:") {
		t.Fatalf("实际监听地址不对: %v", a.Info().Addrs)
	}
}

func TestCertPinAndLogs(t *testing.T) {
	a := newTestApp(t, "")
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	info := a.Info()
	if len(info.CertPin) != 64 {
		t.Fatalf("CertPin 应是 64 位 hex: %q", info.CertPin)
	}
	if len(info.LoopbackToken) != 64 {
		t.Fatalf("引导令牌应是 64 位 hex: %q", info.LoopbackToken)
	}
	logs := a.Logs()
	if !strings.Contains(logs, "监听") {
		t.Fatalf("日志应包含启动信息:\n%s", logs)
	}
	if strings.Contains(logs, info.LoopbackToken) {
		t.Fatal("引导令牌不应出现在日志里")
	}
}

func TestAdminPasswordOnlyOnFirstRun(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"mdns":{"enabled":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		CfgPath: cfgPath,
		Web:     fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}},
		Log:     log.New(io.Discard, "", 0),
		Locked:  map[string]string{"data_dir": filepath.Join(dir, "data")},
	}
	a, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if a.AdminPassword() == "" {
		t.Fatal("首次装配应返回 admin 初始密码")
	}
	_ = a.Shutdown()

	b, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.AdminPassword(); got != "" {
		t.Fatalf("再次装配不应返回密码: %q", got)
	}
	_ = b.Shutdown()
}

func TestInitialAdminPasswordFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LANBOX_ADMIN_PASSWORD", "wizard-chosen-pass")
	opts := Options{
		CfgPath: filepath.Join(dir, "config.json"),
		Web:     fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}},
		Log:     log.New(io.Discard, "", 0),
		Locked:  map[string]string{"data_dir": filepath.Join(dir, "data")},
	}
	a, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	if got := a.AdminPassword(); got != "" {
		t.Fatalf("向导设置的密码不应回显到控制台，得到 %q", got)
	}
	if _, ok := a.am.Verify("admin", "wizard-chosen-pass"); !ok {
		t.Fatal("应能用 LANBOX_ADMIN_PASSWORD 指定的密码登录")
	}
}

func TestRingKeepsLastLines(t *testing.T) {
	r := NewRing(3)
	for _, line := range []string{"a\n", "b\n", "c\n", "d\n"} {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.String(); got != "b\nc\nd" {
		t.Fatalf("环形缓冲不对: %q", got)
	}
}

func TestUpdateSource(t *testing.T) {
	cases := []struct {
		url      string
		manifest string
		base     string
	}{
		{"", "", ""},
		{"https://github.com/Gonglja/lanbox", "", "https://github.com/Gonglja/lanbox"},
		{"https://example.com/up/latest.json", "https://example.com/up/latest.json", ""},
		{" https://example.com/LATEST.JSON ", "https://example.com/LATEST.JSON", ""},
	}
	for _, c := range cases {
		src := updateSource(config.Update{URL: c.url, Token: "tok"})
		if src.Manifest != c.manifest || src.BaseURL != c.base || src.Token != "tok" {
			t.Fatalf("updateSource(%q) = %+v", c.url, src)
		}
	}
}

func TestBuildUpdater(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	m := buildUpdater("1.2.3", func() {}, logger, func() config.Update { return config.Update{} })
	if m == nil {
		t.Fatal("正常情况下应该能构造更新管理器")
	}
	st := m.State()
	if !st.Supported || st.Current != "1.2.3" {
		t.Fatalf("状态不对: %+v", st)
	}
}

func TestPlainHTTPListenerServes(t *testing.T) {
	a := newTestApp(t, `{"mdns":{"enabled":false},"http_listen":"127.0.0.1:0"}`)
	if err := a.Start(); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	port, errMsg := a.PlainStatus()
	if port == 0 || errMsg != "" {
		t.Fatalf("明文端口未启动: port=%d err=%q", port, errMsg)
	}
	info := a.Info()
	if len(info.HTTPAddrs) == 0 || !strings.HasPrefix(info.HTTPAddrs[0], "http://127.0.0.1:") {
		t.Fatalf("HTTPAddrs 应有回环地址: %v", info.HTTPAddrs)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/healthz", port))
	if err != nil {
		t.Fatalf("明文请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("明文 /api/healthz 应 200，得到 %d", resp.StatusCode)
	}

	// 明文登录：cookie 名 sid、无 Secure。
	body := fmt.Sprintf(`{"username":"admin","password":%q}`, a.AdminPassword())
	resp2, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/login", port), "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("明文登录失败: %v", err)
	}
	resp2.Body.Close()
	cookies := resp2.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Secure {
		t.Fatalf("明文应下发非 Secure 的 sid，得到 %+v", cookies)
	}

	// HTTPS 侧同时可用，且用 __Host-sid。
	resp3, err := doHTTPS(mustReq(http.MethodPost, info.Addrs[0]+"/api/login", body))
	if err != nil {
		t.Fatalf("HTTPS 登录失败: %v", err)
	}
	defer resp3.Body.Close()
	var secure *http.Cookie
	for _, c := range resp3.Cookies() {
		if c.Name == "__Host-sid" {
			secure = c
		}
	}
	if secure == nil || !secure.Secure {
		t.Fatalf("HTTPS 应下发 Secure 的 __Host-sid，得到 %+v", resp3.Cookies())
	}

	// 隔离：明文 token 在 HTTPS 上不认。
	req := mustReq(http.MethodGet, info.Addrs[0]+"/api/me", "")
	req.Header.Set("Cookie", "sid="+cookies[0].Value)
	resp4, err := doHTTPS(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp4.Body.Close()
	if resp4.StatusCode != http.StatusUnauthorized {
		t.Fatalf("明文 token 到 HTTPS 应 401，得到 %d", resp4.StatusCode)
	}

	// Shutdown 释放两个端口。
	if err := a.Shutdown(); err != nil {
		t.Fatalf("Shutdown 失败: %v", err)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("Shutdown 后明文端口仍被占用: %v", err)
	}
	_ = ln.Close()
}

func mustReq(method, url, body string) *http.Request {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

// doHTTPS 用跳过证书校验的客户端发请求（自签证书）。
func doHTTPS(req *http.Request) (*http.Response, error) {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	return (&http.Client{Transport: tr}).Do(req)
}

func TestPlainHTTPBindFailureKeepsHTTPS(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	a := newTestApp(t, fmt.Sprintf(`{"mdns":{"enabled":false},"http_listen":%q}`, busy.Addr().String()))
	if err := a.Start(); err != nil {
		t.Fatalf("明文端口被占用不应让 Start 失败: %v", err)
	}
	port, errMsg := a.PlainStatus()
	if port != 0 || errMsg == "" {
		t.Fatalf("应记录绑定失败: port=%d err=%q", port, errMsg)
	}
	if len(a.Info().Addrs) == 0 {
		t.Fatal("HTTPS 地址应仍然可用")
	}
}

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
