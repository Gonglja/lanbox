# 明文 HTTP 等价监听 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 服务端可选地再监听一个明文 HTTP 端口，与既有 HTTPS 端口功能等价（同一 handler），地址生成、mDNS、Cookie 安全属性按通道正确区分。

**Architecture:** `app.Start()` 用同一 `httpapi.Server` 起两个 `http.Server`（https 走 `ServeTLS`，http 走 `Serve`）。通道判定用 `r.TLS == nil`（明文）而不是代理头，因此不需要任何包装中间件。Cookie 名按通道分流：HTTPS 用 `__Host-sid`（`Secure`），明文用 `sid`（非 `Secure`），互不读取，明文侧注入影响不到 HTTPS 会话。

**Tech Stack:** Go 1.25（仅标准库）、`net/http`、现有 `internal/config`、`internal/httpapi`、`internal/app`、`internal/mdns`；前端为原生 ES module。

**对 spec 的两处实现层微调（本计划以此为准则）：**
1. spec §5 的「context 标记 scheme」改为直接读 `r.TLS != nil`：语义等价、少一个中间件、无法被伪造（代价：反代终止 TLS 时明文判定，属已知且可接受）。
2. spec §7 的状态页字段改为 `admin.http_listen`（配置值）、`admin.http_port`（实际端口）、`admin.http_listen_error`，比 `http_addrs` 更贴合现有状态页布局。

---

## 文件结构

| 文件 | 改动 |
|---|---|
| `internal/config/config.go` | 新增 `HTTPListen` 字段、`PortOf`/`HTTPPort`、环境变量、校验、`editableKeys` |
| `internal/config/overrides.go` | 网页覆盖结构/读写/diff/empty |
| `internal/config/live.go` | 重启字段、变更检测、端口可绑探测 |
| `internal/httpapi/middleware.go` | Cookie 名按 `r.TLS` 分流 |
| `internal/httpapi/auth_handlers.go` | 4 处 Set-Cookie 改走统一构造 |
| `internal/httpapi/server.go` | `Options.PlainHTTP` |
| `internal/httpapi/connect.go` | 按请求 scheme 还原地址、双协议列出 |
| `internal/httpapi/stats_handlers.go` | 管理员字段补明文端口与错误 |
| `internal/app/app.go` | 双监听、`Info.HTTPAddrs`、`PlainStatus`、`Shutdown`、`buildInfo` |
| `internal/app/mdns.go` | TXT 抽成 `txtFor`，附 `http` 端口 |
| `internal/mdns/browse.go` | `Service.HTTPPort`，从 TXT 派生 |
| `cmd/lanbox/main.go` | 启动日志打印明文地址 |
| `cmd/lanbox-cli/render.go` | `discover` 增加明文列 |
| `cmd/lanbox-agent/app.go` | `Found.PlainURL` |
| `cmd/lanbox-agent/frontend/dist/app.js` | 发现列表显示明文地址 |
| `web/settings.js`、`web/status.js`、`web/main.js`、`web/index.html` | 设置项、状态行、明文提示 |
| `README.md` | 功能与配置说明 |
| `docs/superpowers/specs/2026-11-30-http-equivalent-listener-design.md` | 同步上述两处微调 |

---

### Task 0: 同步 spec 的两处微调

**Files:**
- Modify: `docs/superpowers/specs/2026-11-30-http-equivalent-listener-design.md`

- [ ] **Step 1: 改 §5 的 scheme 判定**

把 `## 5. scheme 感知` 整节替换为：

```markdown
## 5. scheme 感知

不用 context 标记，直接按连接判断：

```go
// 明文 listener 上 r.TLS == nil；HTTPS listener 上非 nil。
func isPlain(r *http.Request) bool { return r.TLS == nil }
```

- 不读 `X-Forwarded-Proto`：明文端口是直连语义，避免被伪造头影响 Cookie 安全属性。
- 已知取舍：把明文端口放在 TLS 终止代理后面时，服务端会当成明文（Cookie 非 `Secure`，功能正常、安全性弱一档）。
```

- [ ] **Step 2: 改 §7 的状态页字段**

把 §7 里「状态页：`/api/status`（管理员）增加 `http_addrs` 与 `http_listen_error` 两个字段……」那段替换为：

```markdown
- 状态页：`GET /api/stats` 的管理员段增加 `http_listen`（配置值）、`http_port`（实际端口，0 表示未启用）、`http_listen_error`（绑定/运行错误）；前端在「监听地址」下补一行。
```

- [ ] **Step 3: 提交**

```bash
git add docs/superpowers/specs/2026-11-30-http-equivalent-listener-design.md
git commit -m "docs(spec): 明文 HTTP 判定改用 r.TLS，状态页字段对齐实现"
```

---

### Task 1: `config` 增加 `http_listen`

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: 写失败测试**

追加到 `internal/config/config_test.go`：

```go
func TestHTTPListenDefaultsAndValidation(t *testing.T) {
	if got := Defaults().HTTPListen; got != "" {
		t.Fatalf("默认 http_listen 应为空，得到 %q", got)
	}
	for _, bad := range []string{"10726", ":abc", ":10725", "127.0.0.1:10725"} {
		c := Defaults()
		c.HTTPListen = bad
		if err := c.Validate(); err == nil {
			t.Fatalf("http_listen=%q 应校验失败", bad)
		}
	}
	c := Defaults()
	c.HTTPListen = ":10726"
	if err := c.Validate(); err != nil {
		t.Fatalf("合法 http_listen 不应报错: %v", err)
	}
	if got := c.HTTPPort(); got != 10726 {
		t.Fatalf("HTTPPort 应为 10726，得到 %d", got)
	}
	if got := (Config{}).HTTPPort(); got != 0 {
		t.Fatalf("未启用时 HTTPPort 应为 0，得到 %d", got)
	}
}

func TestHTTPListenEnv(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"mdns":{"enabled":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LANBOX_HTTP_LISTEN", ":10800")
	c, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if c.HTTPListen != ":10800" {
		t.Fatalf("环境变量未生效: %q", c.HTTPListen)
	}
	if c.Origins["http_listen"] != "env" {
		t.Fatalf("来源应标 env，得到 %q", c.Origins["http_listen"])
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/config -run 'TestHTTPListen' -v`
Expected: FAIL — `HTTPListen` 未定义（compile error）。

- [ ] **Step 3: 实现**

`internal/config/config.go`：

1. `Config` 结构体里 `Listen` 之后加字段：

```go
	Listen          string `json:"listen"`
	HTTPListen      string `json:"http_listen"` // 空 = 不开启明文端口
```

2. `editableKeys` 第一行改为：

```go
	"listen", "http_listen", "data_dir", "tls.cert_file", "tls.key_file",
```

3. `applyEnv` 里 `LANBOX_LISTEN` 那段后加：

```go
	if v, ok := os.LookupEnv("LANBOX_HTTP_LISTEN"); ok {
		c.HTTPListen = strings.TrimSpace(v)
		mark("http_listen")
	}
```

4. `Validate` 里 `listen` 非空检查之后加：

```go
	if c.HTTPListen != "" {
		n, err := PortOf(c.HTTPListen)
		if err != nil {
			return fmt.Errorf("http_listen %v", err)
		}
		if n != 0 && n == c.ListenPort() {
			return errors.New("http_listen 与 listen 不能使用同一端口")
		}
	}
```

5. 文件末尾 `ListenPort` 附近加：

```go
// PortOf 从 ":10726" / "127.0.0.1:10726" 解析端口；0 表示由系统分配。
func PortOf(addr string) (int, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, fmt.Errorf("必须是 host:port 形式，例如 \":10726\"")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return 0, fmt.Errorf("端口 %q 不合法", port)
	}
	return n, nil
}

// HTTPPort 是明文 HTTP 端口；未启用时返回 0。
func (c Config) HTTPPort() int {
	if c.HTTPListen == "" {
		return 0
	}
	n, err := PortOf(c.HTTPListen)
	if err != nil {
		return 0
	}
	return n
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/config -run 'TestHTTPListen' -v`
Expected: PASS。

- [ ] **Step 5: 全量配置包测试**

Run: `go test ./internal/config -count=1`
Expected: PASS。

- [ ] **Step 6: 提交**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "feat(config): 新增 http_listen 配置项与校验"
```

---

### Task 2: 网页覆盖与重启语义

**Files:**
- Modify: `internal/config/overrides.go`、`internal/config/live.go`
- Test: `internal/config/live_test.go`

- [ ] **Step 1: 写失败测试**

追加到 `internal/config/live_test.go`：

```go
func TestHTTPListenOverrideAndRestart(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	body := `{"data_dir":"` + filepath.ToSlash(dir) + `"}`
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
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
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/config -run TestHTTPListenOverrideAndRestart -v`
Expected: FAIL — `RestartRequired` 为空、覆盖文件里没有 `http_listen`。

- [ ] **Step 3: 实现**

`internal/config/overrides.go`：

1. `Overrides` 结构体 `Listen` 之后加：

```go
	Listen          *string `json:"listen,omitempty"`
	HTTPListen      *string `json:"http_listen,omitempty"`
```

2. `empty()` 加 `o.HTTPListen == nil &&`：

```go
	return o.Listen == nil && o.HTTPListen == nil && o.DataDir == nil && o.TLS == nil &&
		o.MaxFileSizeMB == nil && o.MaxItemSizeMB == nil && o.MinFreeDiskMB == nil &&
		o.MaxFilesPerItem == nil && o.MaxTextBytes == nil && o.SessionTTLHours == nil &&
		o.MDNS == nil && o.Update == nil
```

3. `apply()` 的 `o.Listen` 之后加：

```go
	if o.HTTPListen != nil {
		c.HTTPListen = *o.HTTPListen
		mark("http_listen")
	}
```

4. `diff()` 的 `c.Listen` 之后加：

```go
	if c.HTTPListen != baseline.HTTPListen {
		v := c.HTTPListen
		o.HTTPListen = &v
	}
```

`internal/config/live.go`：

1. `restartFields` 改为：

```go
var restartFields = []string{"listen", "http_listen", "data_dir", "tls.cert_file", "tls.key_file"}
```

2. `clearOverride` 的 `case "listen":` 之后加：

```go
	case "http_listen":
		if o.HTTPListen != nil {
			o.HTTPListen = nil
			return true
		}
```

3. `changedKeys` 里 `add("listen", ...)` 之后加：

```go
	add("http_listen", prev.HTTPListen != next.HTTPListen)
```

4. `Update` 里 `if desired.Listen != prev.Listen { ... }` 那段之后加端口可绑探测：

```go
	if desired.HTTPListen != prev.HTTPListen && desired.HTTPListen != "" {
		ln, err := net.Listen("tcp", desired.HTTPListen)
		if err != nil {
			return res, fmt.Errorf("%w: %v", ErrListenUnavailable, err)
		}
		_ = ln.Close()
	}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/config -count=1`
Expected: PASS（若 `live_test.go` 缺 `errors`/`net`/`strings` 导入，补上）。

- [ ] **Step 5: 提交**

```bash
git add internal/config/overrides.go internal/config/live.go internal/config/live_test.go
git commit -m "feat(config): http_listen 支持网页覆盖、重启提示与端口探测"
```

---

### Task 3: Cookie 按通道分流

**Files:**
- Modify: `internal/httpapi/middleware.go`、`internal/httpapi/auth_handlers.go`
- Test: `internal/httpapi/api_test.go`（新增用例）、`internal/httpapi/loopback_test.go`、`internal/httpapi/cors_bearer_test.go`（更新断言）

- [ ] **Step 1: 写失败测试**

追加到 `internal/httpapi/api_test.go`：

```go
func TestSessionCookiePerScheme(t *testing.T) {
	e := newEnv(t)
	body := `{"username":"admin","password":"` + e.adminPassword + `"}`

	// 明文：r.TLS == nil → sid，且没有 Secure。
	plain := httptest.NewServer(e.srv.Config.Handler)
	defer plain.Close()
	req, err := http.NewRequest(http.MethodPost, plain.URL+"/api/login", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := plain.Client().Do(req)
	if err != nil {
		t.Fatalf("明文登录失败: %v", err)
	}
	resp.Body.Close()
	var plainCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Value != "" {
			plainCookie = c
		}
	}
	if plainCookie == nil || plainCookie.Name != "sid" || plainCookie.Secure {
		t.Fatalf("明文应下发非 Secure 的 sid，得到 %+v", resp.Cookies())
	}

	// HTTPS：__Host-sid + Secure。
	respHTTPS, _ := e.do(t, e.newJSONReq(t, http.MethodPost, "/api/login",
		map[string]string{"username": "admin", "password": e.adminPassword}))
	var httpsCookie *http.Cookie
	for _, c := range respHTTPS.Cookies() {
		if c.Name == "__Host-sid" {
			httpsCookie = c
		}
	}
	if httpsCookie == nil || !httpsCookie.Secure || httpsCookie.Path != "/" {
		t.Fatalf("HTTPS 应下发 Secure 的 __Host-sid，得到 %+v", respHTTPS.Cookies())
	}

	// 隔离：两条通道互不认对方的 Cookie 名。
	cases := []struct{ name, base, cookie, token string }{
		{"明文 token 到 HTTPS", e.srv.URL, "sid", plainCookie.Value},
		{"HTTPS token 到明文", plain.URL, "__Host-sid", httpsCookie.Value},
	}
	for _, c := range cases {
		req, err := http.NewRequest(http.MethodGet, c.base+"/api/me", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", c.cookie+"="+c.token)
		resp, err := plain.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s 应 401，得到 %d", c.name, resp.StatusCode)
		}
	}
}
```

同时更新既有断言：

- `internal/httpapi/loopback_test.go`：`strings.Contains(w.Header().Get("Set-Cookie"), "sid=")` → `strings.Contains(w.Header().Get("Set-Cookie"), "__Host-sid=")`，错误信息同步改。
- `internal/httpapi/cors_bearer_test.go`：`if ck.Name == "sid" && ck.Value != ""` → `if ck.Name == "__Host-sid" && ck.Value != ""`；紧随的 `t.Fatal("同源登录应设置 sid cookie")` → `t.Fatal("同源登录应设置 __Host-sid cookie")`。

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/httpapi -run 'TestSessionCookiePerScheme|TestLoopbackLogin|TestCORSCredentials' -v`
Expected: FAIL — 明文登录没有 `sid`。

- [ ] **Step 3: 实现**

`internal/httpapi/middleware.go`：

1. 常量区改为：

```go
const (
	// sessionCookie 是明文 HTTP 通道的会话 Cookie 名（不带 Secure）。
	sessionCookie = "sid"
	// secureSessionCookie 是 HTTPS 通道的会话 Cookie 名。
	// __Host- 前缀要求 Secure + Path=/ + 无 Domain，浏览器拒绝非安全来源写入，
	// 所以明文端口注入的同名 Cookie 影响不到 HTTPS 会话。
	secureSessionCookie = "__Host-sid"
)
```

2. 常量之后加三个小函数：

```go
// isPlain 判断请求是否来自明文监听（不走代理头，直连语义）。
func isPlain(r *http.Request) bool { return r.TLS == nil }

// cookieNameFor 按通道选会话 Cookie 名；两侧互不读取对方的名字。
func cookieNameFor(r *http.Request) string {
	if isPlain(r) {
		return sessionCookie
	}
	return secureSessionCookie
}

// sessionCookieFor 构造会话 Cookie：零值 expires 表示会话 Cookie。
func sessionCookieFor(r *http.Request, value string, expires time.Time) *http.Cookie {
	c := &http.Cookie{
		Name: cookieNameFor(r), Value: value, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: !isPlain(r),
	}
	if !expires.IsZero() {
		c.Expires = expires
	}
	return c
}
```

3. `withAuth` 里那段 `http.SetCookie(w, &http.Cookie{...})` 换成：

```go
		if fromCookie {
			http.SetCookie(w, sessionCookieFor(r, token, time.Now().Add(s.current().SessionTTL())))
		}
```

4. `requestToken` 里 `r.Cookie(sessionCookie)` 改为：

```go
	if c, err := r.Cookie(cookieNameFor(r)); err == nil && c.Value != "" {
```

`internal/httpapi/auth_handlers.go`：把 4 处 `http.SetCookie(w, &http.Cookie{...})`（loopback 登录、`handleLogin`、`handleLogout`、`handleChangePassword`）分别换成：

```go
	http.SetCookie(w, sessionCookieFor(r, token, expires))          // loopback / login
	http.SetCookie(w, sessionCookieFor(r, "", time.Unix(0, 0)))     // logout / change-password
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/httpapi -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/httpapi/middleware.go internal/httpapi/auth_handlers.go internal/httpapi/api_test.go internal/httpapi/loopback_test.go internal/httpapi/cors_bearer_test.go
git commit -m "feat(httpapi): 会话 Cookie 按通道分流（__Host-sid / sid）"
```

---

### Task 4: app 双监听

**Files:**
- Modify: `internal/app/app.go`
- Test: `internal/app/app_test.go`

- [ ] **Step 1: 写失败测试**

追加到 `internal/app/app_test.go`：

```go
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
	htURL := info.Addrs[0] + "/api/login"
	resp3, err := plainDoHTTPS(htURL, body)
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
	req, err := http.NewRequest(http.MethodGet, info.Addrs[0]+"/api/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "sid="+cookies[0].Value)
	resp4, err := plainDoHTTPSReq(req)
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

// plainDoHTTPS 用跳过校验的客户端 POST 一个 JSON。
func plainDoHTTPS(url, body string) (*http.Response, error) {
	return plainDoHTTPSReq(mustReq(http.MethodPost, url, body))
}

func mustReq(method, url, body string) *http.Request {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

func plainDoHTTPSReq(req *http.Request) (*http.Response, error) {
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
```

`internal/app/app_test.go` 的导入补：`crypto/tls`、`fmt`、`net/http`（`net`、`strings` 已有）。

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/app -run 'TestPlainHTTP' -v`
Expected: FAIL — `PlainStatus`/`HTTPAddrs` 未定义。

- [ ] **Step 3: 实现**

`internal/app/app.go`：

1. `Info` 结构体加字段（放在 `Addrs` 之后）：

```go
	Addrs         []string // https://host:port，127.0.0.1 排最前
	HTTPAddrs     []string // http://host:port；未启用明文端口时为空
	HTTPListenErr string   // 明文端口绑定/运行失败的原因
```

2. `App` 结构体「以下字段在 Start 时创建」那组加：

```go
	httpSrv  *http.Server
	ln       net.Listener
	plainSrv *http.Server
	plainLn  net.Listener
```

3. `a.plainErr` 与端口，放在 `mu` 保护的状态里（`running` 附近）：

```go
	mu       sync.Mutex
	running  bool
	plainErr string
	serveErr chan error
	// plainMu 单独保护 plainErr：Start 持有 a.mu 期间也会写它，不能复用 a.mu。
	plainMu sync.Mutex
	// plainPort 存明文监听的实际端口（0 = 未启用），用原子量避免与 a.mu 嵌套。
	plainPort atomic.Int64
```

导入补 `"sync/atomic"`。

4. `New` 里 `a.mdns = &MDNSRunner{...}` 改为：

```go
	a.mdns = &MDNSRunner{Log: a.log, CertPath: certPath, PlainPort: a.plainPORT}
```

并在同一处之后（`a.srv = httpapi.New(...)` 的 Options 里）加：

```go
		PlainHTTP:          a.PlainStatus,
```

5. 新增方法（放在 `Start` 之前）：

```go
// plainPORT 返回明文监听的实际端口（0 = 未启用）；不取 a.mu，供 mDNS 回调使用。
func (a *App) plainPORT() int { return int(a.plainPort.Load()) }

// PlainStatus 返回明文监听的端口与错误文本（供状态页与连接信息使用）。
func (a *App) PlainStatus() (int, string) {
	a.plainMu.Lock()
	errMsg := a.plainErr
	a.plainMu.Unlock()
	return a.plainPORT(), errMsg
}

// startPlain 起明文 HTTP 监听；失败只记警告，不影响主 HTTPS 服务。
// 调用方持有 a.mu，所以这里只碰 plainMu / plainPort。
func (a *App) startPlain(cfg config.Config) {
	if cfg.HTTPListen == "" {
		return
	}
	ln, err := net.Listen("tcp", cfg.HTTPListen)
	if err != nil {
		a.plainMu.Lock()
		a.plainErr = err.Error()
		a.plainMu.Unlock()
		a.log.Printf("warn: 明文 HTTP 端口 %s 绑定失败：%v（HTTPS 继续服务）", cfg.HTTPListen, err)
		return
	}
	port := 0
	if _, p, perr := net.SplitHostPort(ln.Addr().String()); perr == nil {
		if n, cerr := strconv.Atoi(p); cerr == nil {
			port = n
		}
	}
	srv := &http.Server{
		Handler:           a.srv,
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	a.plainLn = ln
	a.plainSrv = srv
	a.plainPort.Store(int64(port))
	a.log.Printf("info: 监听 %s（明文 HTTP，勿在不可信网络使用）", cfg.HTTPListen)
	go func() {
		serr := srv.Serve(ln)
		if serr != nil && !errors.Is(serr, http.ErrServerClosed) && !errors.Is(serr, net.ErrClosed) {
			a.plainMu.Lock()
			a.plainErr = serr.Error()
			a.plainMu.Unlock()
			a.log.Printf("error: 明文 HTTP 服务异常退出: %v", serr)
		}
	}()
}
```

6. `Start` 里调整顺序：把原来的 `a.mdns.Apply(cfg)` 从最前面挪到「两个监听都建好之后」，并在建好 HTTPS listener 后调用 `a.startPlain(cfg)`：

```go
	cfg := a.live.Current()

	ln, err := net.Listen("tcp", cfg.Listen)
	// …（原有的失败回退逻辑不动，回退后 cfg = a.live.Current()）
	a.ln = ln
	a.startPlain(cfg)
	a.mdns.Apply(cfg)
```

`a.httpSrv = &http.Server{...}`、goroutine、日志等后续代码不动。

7. `Shutdown` 里捕获与关闭明文服务。开头捕获行改为：

```go
	a.mu.Lock()
	httpSrv, ln, mdnsRunner := a.httpSrv, a.ln, a.mdns
	plainSrv, plainLn := a.plainSrv, a.plainLn
	running := a.running
	a.running = false
	a.httpSrv, a.ln = nil, nil
	a.plainSrv, a.plainLn = nil, nil
	a.mu.Unlock()
	a.plainMu.Lock()
	a.plainErr = ""
	a.plainMu.Unlock()
	a.plainPort.Store(0)
```

在 `err := httpSrv.Shutdown(ctx)` 之后、`if ln != nil { _ = ln.Close() }` 前后加：

```go
	if plainSrv != nil {
		_ = plainSrv.Shutdown(ctx)
	}
	if plainLn != nil {
		_ = plainLn.Close()
	}
```

8. `buildInfo` 改为「先收集 host 列表，再拼两种 scheme」。把 `suffix` 之后到 `add("127.0.0.1")` 之前替换为：

```go
	hosts := a.addrHosts()
	addrs := make([]string, 0, len(hosts))
	for _, h := range hosts {
		addrs = append(addrs, "https://"+h+suffix)
	}

	httpAddrs := make([]string, 0, len(hosts))
	httpPort, httpErr := a.PlainStatus()
	if httpPort > 0 {
		httpSuffix := ""
		if httpPort != 80 {
			httpSuffix = fmt.Sprintf(":%d", httpPort)
		}
		for _, h := range hosts {
			httpAddrs = append(httpAddrs, "http://"+h+httpSuffix)
		}
	}
```

返回结构加两个字段：

```go
	return Info{
		Listen:        cfg.Listen,
		Addrs:         addrs,
		HTTPAddrs:     httpAddrs,
		HTTPListenErr: httpErr,
		CertPath:      a.certPath,
		...
```

9. 新增 `addrHosts`（把原 `add` 闭包逻辑抽出来，IPv6 加方括号、去重、`127.0.0.1` 最前）：

```go
// addrHosts 返回可访问本机的主机串（IPv6 已加方括号），127.0.0.1 最前。
func (a *App) addrHosts() []string {
	hosts := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(ip string) {
		host := ip
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		if host == "" || seen[host] {
			return
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	add("127.0.0.1")
	for _, ip := range a.opts.LanIPs {
		if ip != "" {
			add(ip)
		}
	}
	if ips, err := tlsutil.LocalIPs(); err == nil {
		for _, ip := range ips {
			if ip == "127.0.0.1" || ip == "::1" {
				continue
			}
			if parsed := net.ParseIP(ip); parsed != nil && parsed.IsLinkLocalUnicast() {
				continue
			}
			add(ip)
		}
	}
	return hosts
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/app -run 'TestPlainHTTP|TestStartStop|TestStartTwice' -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/app/app.go internal/app/app_test.go
git commit -m "feat(app): 同进程可选明文 HTTP 监听，与 HTTPS 等价"
```

---

### Task 5: 连接信息与状态页反映明文端口

**Files:**
- Modify: `internal/httpapi/server.go`、`internal/httpapi/connect.go`、`internal/httpapi/stats_handlers.go`
- Test: `internal/httpapi/connect_test.go`

- [ ] **Step 1: 写失败测试**

追加到 `internal/httpapi/connect_test.go`：

```go
func TestConnectInfoPlainHTTP(t *testing.T) {
	e := newEnvWith(t, func(o *httpapi.Options) {
		o.PlainHTTP = func() (int, string) { return 10726, "" }
	})
	e.loginAdmin(t)

	resp, body := e.do(t, e.newJSONReq(t, http.MethodGet, "/api/connect", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("应 200，得到 %d %s", resp.StatusCode, body)
	}
	var info httpapi.ConnectInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	var plain []string
	for _, u := range info.URLs {
		if strings.HasPrefix(u.URL, "http://") {
			plain = append(plain, u.URL)
			if !strings.Contains(u.Label, "明文") {
				t.Fatalf("明文地址的标签应注明明文: %+v", u)
			}
		}
	}
	if len(plain) == 0 {
		t.Fatalf("应列出明文地址: %+v", info.URLs)
	}
	if !strings.HasSuffix(plain[0], ":10726") {
		t.Fatalf("明文地址应带明文端口: %v", plain)
	}
	if !strings.HasPrefix(info.Preferred, "https://") {
		t.Fatalf("首选地址仍应是 https: %q", info.Preferred)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/httpapi -run TestConnectInfoPlainHTTP -v`
Expected: FAIL — `Options.PlainHTTP` 未定义。

- [ ] **Step 3: 实现**

`internal/httpapi/server.go`：

1. `Options` 结构体里（`IfaceAddrs` 附近）加：

```go
	// PlainHTTP 返回明文监听的实际端口（0 = 未启用）与错误文本。
	PlainHTTP func() (port int, errMsg string)
```

2. `Server` 结构体里加 `plainHTTP func() (int, string)`，构造函数里赋值：

```go
		plainHTTP:       opts.PlainHTTP,
```

`internal/httpapi/connect.go`：

1. `connectInfo` 开头 `suffix` 之后加：

```go
	plainPort, _ := 0, ""
	if s.plainHTTP != nil {
		plainPort, _ = s.plainHTTP()
	}
	plainSuffix := ""
	if plainPort > 0 && plainPort != 80 {
		plainSuffix = ":" + strconv.Itoa(plainPort)
	}
```

2. `add` 闭包之后加：

```go
	// addBoth 同时登记加密与明文地址；明文条目的标签带「明文」。
	addBoth := func(host, label, kind string) {
		add("https://"+host+suffix, label, kind)
		if plainPort > 0 {
			add("http://"+host+plainSuffix, label+"（明文）", kind)
		}
	}
```

3. 把三处地址登记改成 `addBoth`：

```go
	if cfg.MDNS.Enabled && cfg.MDNS.Hostname != "" {
		addBoth(cfg.MDNS.Hostname+".local", "局域网名称", kindMDNS)
	}
	// 网卡地址那两段循环体内：
	addBoth(host, "本机地址", kindInterface)
	// interfaceURLs(suffix) 循环改为：
	for _, iface := range interfaceURLs(suffix) {
		host := strings.TrimSuffix(strings.TrimPrefix(iface[1], "https://"), suffix)
		addBoth(host, iface[0], kindInterface)
	}
```

4. `requestURL` 按请求 scheme 还原，并新增 `trimScheme`：

```go
// requestURL 用请求的 Host 与连接协议还原外部访问地址。
func requestURL(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	if isPlain(r) {
		return "http://" + host
	}
	return "https://" + host
}

// trimScheme 去掉 http:// 或 https:// 前缀。
func trimScheme(url string) string {
	return strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")
}
```

5. 两处 `strings.TrimPrefix(url, "https://")` 改为 `trimScheme(url)`。

`internal/httpapi/stats_handlers.go`：

1. `statsAdmin` 加字段：

```go
	Listen         string      `json:"listen"`
	HTTPListen     string      `json:"http_listen,omitempty"`
	HTTPPort       int         `json:"http_port,omitempty"`
	HTTPListenErr  string      `json:"http_listen_error,omitempty"`
```

2. `handleStats` 的管理员分支里，`Listen: cfg.Listen,` 之后加：

```go
		if s.plainHTTP != nil {
			port, errMsg := s.plainHTTP()
			a.HTTPPort = port
			a.HTTPListenErr = errMsg
			a.HTTPListen = cfg.HTTPListen
		}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/httpapi -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/httpapi/server.go internal/httpapi/connect.go internal/httpapi/stats_handlers.go internal/httpapi/connect_test.go
git commit -m "feat(httpapi): 连接信息与状态页列出明文 HTTP 端口"
```

---

### Task 6: mDNS 通告与 CLI discover

**Files:**
- Modify: `internal/app/mdns.go`、`internal/mdns/browse.go`、`cmd/lanbox/main.go`、`cmd/lanbox-cli/render.go`
- Test: `internal/app/mdns_test.go`（新建）、`internal/mdns/browse_test.go`

- [ ] **Step 1: 写失败测试**

新建 `internal/app/mdns_test.go`：

```go
package app

import (
	"testing"

	"lanbox/internal/config"
)

func TestTXTForPlainPort(t *testing.T) {
	cfg := config.Defaults()
	cfg.MDNS.Hostname = "lanbox"
	cfg.MDNS.Instance = "书房"

	txt := txtFor(cfg, 0, "abc")
	if _, ok := txt["http"]; ok {
		t.Fatalf("未启用明文端口时不应有 http 键: %v", txt)
	}
	if txt["tls"] != "1" || txt["name"] != "书房" || txt["fp"] != "abc" {
		t.Fatalf("TXT 基线不对: %v", txt)
	}

	txt = txtFor(cfg, 10726, "")
	if txt["http"] != "10726" {
		t.Fatalf("应带明文端口: %v", txt)
	}
	if _, ok := txt["fp"]; ok {
		t.Fatalf("指纹为空时不应有 fp 键: %v", txt)
	}
}
```

`internal/mdns/browse_test.go` 追加：

```go
func TestServiceHTTPPortFromTXT(t *testing.T) {
	st := newBrowseState()
	st.instances["x"] = &Service{
		Instance: "x",
		TXT:      map[string]string{"http": "10726"},
	}
	svcs := st.services()
	if len(svcs) != 1 || svcs[0].HTTPPort != 10726 {
		t.Fatalf("应从 TXT 读出明文端口，得到 %+v", svcs)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/app ./internal/mdns -run 'TestTXTFor|TestServiceHTTPPort' -v`
Expected: FAIL — `txtFor` / `HTTPPort` 未定义。

- [ ] **Step 3: 实现**

`internal/app/mdns.go`：

1. `MDNSRunner` 结构体加字段：

```go
	PlainPort func() int // 明文 HTTP 端口（0 = 未启用）
```

2. 新增 `txtFor`（放在 `Apply` 之前）：

```go
// txtFor 构造 mDNS TXT 记录；plainPort > 0 时附明文 HTTP 端口。
func txtFor(cfg config.Config, plainPort int, fp string) map[string]string {
	name := cfg.MDNS.Instance
	if name == "" {
		name = cfg.MDNS.Hostname
	}
	txt := map[string]string{
		"v":    "1",
		"tls":  "1",
		"auth": "1",
		"name": name,
	}
	if plainPort > 0 {
		txt["http"] = strconv.Itoa(plainPort)
	}
	if fp != "" {
		txt["fp"] = fp
	}
	return txt
}
```

3. `Apply` 里原来的 TXT 构造（`TXT: map[string]string{...}`、`rec.TXT["name"] = rec.Instance`、`if fp := ...` 两块）整体替换为：

```go
	plainPort := 0
	if m.PlainPort != nil {
		plainPort = m.PlainPort()
	}
	rec := mdns.Records{
		Instance: cfg.MDNS.Instance,
		Host:     cfg.MDNS.Hostname,
		Port:     cfg.ListenPort(),
		TXT:      txtFor(cfg, plainPort, certFingerprint(m.CertPath)),
	}
	if rec.Instance == "" {
		rec.Instance = rec.Host
	}
```

导入补 `"strconv"`。

`internal/mdns/browse.go`：

1. `Service` 结构体加：

```go
	Port     int               `json:"port"`
	HTTPPort int               `json:"http_port,omitempty"` // 明文 HTTP 端口，0 = 未启用
```

2. `services()` 里 `if svc.TXT == nil {...}` 之后加：

```go
		if n, err := strconv.Atoi(strings.TrimSpace(svc.TXT["http"])); err == nil && n > 0 && n <= 65535 {
			svc.HTTPPort = n
		}
```

导入补 `"strconv"`。

`cmd/lanbox/main.go`：`printAccessURLs` 里 `if len(info.Addrs) > 0 {...}` 之后加：

```go
	for _, url := range info.HTTPAddrs {
		logger.Printf("  %s（明文，勿在不可信网络使用）", url)
	}
```

`cmd/lanbox-cli/render.go`：`renderServices` 的表头与行改为：

```go
	fmt.Fprintln(tw, "实例\t地址\t明文 HTTP\t版本\t主机名\t证书指纹")
```

循环里在 `fmt.Fprintf(tw, ...)` 之前加：

```go
		plain := "-"
		if s.HTTPPort > 0 {
			plain = fmt.Sprintf("http://%s:%d", pickHost(s.Addrs), s.HTTPPort)
		}
```

并把输出行改为：

```go
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Instance, urlOf(s), plain, version, host, fp)
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/app ./internal/mdns ./cmd/lanbox-cli -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/app/mdns.go internal/app/mdns_test.go internal/mdns/browse.go internal/mdns/browse_test.go cmd/lanbox/main.go cmd/lanbox-cli/render.go
git commit -m "feat(mdns): TXT 附明文 HTTP 端口，日志与 discover 一并展示"
```

---

### Task 7: Windows agent 显示明文地址

**Files:**
- Modify: `cmd/lanbox-agent/app.go`、`cmd/lanbox-agent/frontend/dist/app.js`
- Test: `cmd/lanbox-agent/discover_test.go`（新建）

- [ ] **Step 1: 写失败测试**

新建 `cmd/lanbox-agent/discover_test.go`：

```go
package main

import (
	"net"
	"testing"

	"lanbox/internal/mdns"
)

func TestPickPlainURL(t *testing.T) {
	s := mdns.Service{
		Addrs:    []net.IP{net.ParseIP("192.168.1.9")},
		Port:     10725,
		HTTPPort: 10726,
		TXT:      map[string]string{"http": "10726"},
	}
	if got := pickPlainURL(s); got != "http://192.168.1.9:10726" {
		t.Fatalf("明文地址不对: %q", got)
	}
	s.HTTPPort = 0
	if got := pickPlainURL(s); got != "" {
		t.Fatalf("未启用时应返回空，得到 %q", got)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./cmd/lanbox-agent -run TestPickPlainURL -v`
Expected: FAIL — `pickPlainURL` 未定义。

- [ ] **Step 3: 实现**

`cmd/lanbox-agent/app.go`：

1. `Found` 结构体加：

```go
	URL      string   `json:"url"`
	PlainURL string   `json:"plain_url"`
```

2. `Discover` 里 `URL: pickURL(s),` 之后加：

```go
			PlainURL: pickPlainURL(s),
```

3. `formatURL` 之后加：

```go
// pickPlainURL 拼出发现到的明文 HTTP 地址；未通告明文端口时返回空。
func pickPlainURL(s mdns.Service) string {
	if s.HTTPPort <= 0 {
		return ""
	}
	host := pickHostURL(s)
	if host == "" {
		return ""
	}
	return "http://" + host + ":" + strconv.Itoa(s.HTTPPort)
}

// pickHostURL 选一个不带协议的主机串（IPv6 保持发现时的方括号形式）。
func pickHostURL(s mdns.Service) string {
	for _, ip := range s.Addrs {
		if ip.IsLinkLocalUnicast() {
			continue
		}
		if ip.To4() != nil {
			return ip.String()
		}
	}
	for _, ip := range s.Addrs {
		if !ip.IsLinkLocalUnicast() {
			return "[" + ip.String() + "]"
		}
	}
	return s.Host
}
```

`cmd/lanbox-agent/frontend/dist/app.js`：`renderFound` 的模板里加一行明文地址：

```js
      <span class="url">${esc(f.url || f.host || '')}</span>
      ${f.plain_url ? `<span class="fp">${esc(f.plain_url)}</span>` : ''}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./cmd/lanbox-agent -run TestPickPlainURL -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add cmd/lanbox-agent/app.go cmd/lanbox-agent/discover_test.go cmd/lanbox-agent/frontend/dist/app.js
git commit -m "feat(agent): 发现列表显示明文 HTTP 地址"
```

---

### Task 8: 网页设置项、状态行与明文提示

**Files:**
- Modify: `web/settings.js`、`web/status.js`、`web/main.js`、`web/index.html`

- [ ] **Step 1: 设置页加字段**

`web/settings.js` 的「网络与证书」组，在 `listen` 那条之后加：

```js
      {
        key: 'http_listen',
        label: '明文 HTTP 端口',
        type: 'text',
        hint: '留空关闭；如 :10726（改后需重启；明文传输，勿在不可信网络使用）',
      },
```

- [ ] **Step 2: 状态页加一行**

`web/status.js` 的管理员卡片，在 `['监听地址', st.admin.listen || '未知', { mono: true }],` 之后加：

```js
        [
          '明文 HTTP',
          st.admin.http_listen
            ? (st.admin.http_port ? `${st.admin.http_listen}（实际 :${st.admin.http_port}）` : st.admin.http_listen)
            : '关闭',
          st.admin.http_listen_error ? { error: st.admin.http_listen_error } : { mono: true },
        ],
```

- [ ] **Step 3: 登录页明文提示**

`web/index.html` 的 `<p class="auth-foot">...` 之前插入：

```html
  <p id="login-plain-warn" class="field-hint auth-caps" hidden>
    当前为明文连接（http），密码与内容在网络上可见，勿在不可信网络使用。
  </p>
```

`web/main.js` 的 `showLogin` 里 `$('login-host').textContent = ...` 之后加：

```js
  $('login-plain-warn').hidden = location.protocol !== 'http:';
```

- [ ] **Step 4: 状态页明文提示**

`web/status.js` 里 `if (st.admin) { ... }` 之前加：

```js
  if (location.protocol === 'http:') {
    nodes.push(note('当前为明文连接（http）：内容与管理操作都不加密，勿在不可信网络使用。'));
  }
```

- [ ] **Step 5: 手动验证**

Run:

```bash
go build -o /tmp/lanbox ./cmd/lanbox && echo built
```

然后按 README 启动服务、在设置页填 `:10726`、重启，用 `http://127.0.0.1:10726` 打开登录页：
Expected: 登录页出现明文提示；登录后状态页「明文 HTTP」显示 `:10726（实际 :10726）`；扫码连接下拉里同时有 https 与 http 条目。

- [ ] **Step 6: 提交**

```bash
git add web/settings.js web/status.js web/main.js web/index.html
git commit -m "feat(web): 设置项、状态行与明文连接提示"
```

---

### Task 9: 文档与全量自检

**Files:**
- Modify: `README.md`

- [ ] **Step 1: 更新 README**

功能列表里 HTTPS 那一条之后加：

```markdown
- **可选明文 HTTP 端口**（`http_listen`，默认关闭）：与 HTTPS 端口功能等价，共享同一套接口与数据；明文端口用独立会话 Cookie（HTTPS 用 `__Host-sid`，明文用 `sid`），两侧各登录一次
```

「快速开始」之后补一段配置说明：

```markdown
### 明文 HTTP 端口（可选）

默认只开 HTTPS。要在信任的内网里免掉证书信任，可在 `config.json` 或网页「设置 → 网络与证书」填：

```json
{ "http_listen": ":10726" }
```

- 留空即关闭；不能与 `listen` 同端口；改后需重启。
- 管理操作在明文端口上同样开放，界面上会提示「当前为明文连接」。
- 升级到含此版本的版本后，会话 Cookie 改名为 `__Host-sid`（HTTPS），需要重新登录一次。
```

- [ ] **Step 2: 全量自检**

Run: `make check`
Expected: `gofmt` 无输出、`go vet` 通过、`go test ./...` 全 PASS。

- [ ] **Step 3: 提交**

```bash
git add README.md
git commit -m "docs(readme): 说明可选明文 HTTP 端口"
```

---

## 自检记录

- **spec 覆盖**：§3 配置 → Task 1/2；§4 双监听 → Task 4；§5 scheme → Task 3（r.TLS 判定，Task 0 同步文档）；§6 Cookie → Task 3；§7 地址生成 → Task 4/5；§8 mDNS/CLI/agent → Task 6/7；§9 客户端 → Task 6/7（`-s http://` 原生支持，无需改）；§10 安全提示 → Task 8；§11 测试 → 每个 Task 的 Step 1/2/4；§12 文档 → Task 9。§2 非目标未实现，符合预期。
- **类型一致性**：`PlainHTTP func() (int, string)`（app→httpapi）、`App.PlainStatus() (int, string)`、`mdns.Service.HTTPPort`、`Found.PlainURL`、`Info.HTTPAddrs/HTTPListenErr` 全计划统一。
- **无占位符**：每个改动步骤都给到函数级代码与精确锚点。
